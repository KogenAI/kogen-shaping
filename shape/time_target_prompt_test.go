package shape

import (
	"encoding/json"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/KogenAI/kogen-verification/verify"
)

const (
	timeTargetLate = "submit the best complete package you have and spend later rounds only on the refusals Kogen names, with no new exploration of files you have not read."
	timeTargetGate = "A late package is still checked by every ordinary gate."
)

// TestTimeTargetPromptTellsShaperToConverge pins the submit-early instruction in both prompts.
func TestTimeTargetPromptTellsShaperToConverge(t *testing.T) {
	native := shaperPrompt("shaper")
	for _, want := range []string{
		"Crossing the target is never a stop, but converge inside it",
		"submit a complete package in the first rounds",
		"Once the elapsed time stated in the turn is within about 3 minutes of the usual target or past it, " + timeTargetLate,
		timeTargetGate,
	} {
		if !strings.Contains(native, want) {
			t.Errorf("native shaper prompt lacks %q", want)
		}
	}
	if strings.Contains(native, "The target is advice, not a stop") {
		t.Error("native shaper prompt keeps the old advice sentence")
	}
	for _, minutes := range []int{15, 25} {
		ext := externalBriefFor(time.Duration(minutes) * time.Minute)
		for _, want := range []string{
			"Crossing the target is never a stop, but converge inside it",
			"submit a complete package in the first rounds",
			"Once the elapsed time stated in the round is within about 3 minutes of the usual target of " + itoa(minutes) + " minutes or past it, " + timeTargetLate,
			timeTargetGate,
		} {
			if !strings.Contains(ext, want) {
				t.Errorf("external guidance for %d minutes lacks %q", minutes, want)
			}
		}
		if strings.Contains(ext, "The target is advice, not a stop") || strings.Contains(ext, "{{") {
			t.Errorf("external guidance for %d minutes keeps the old sentence or an unfilled placeholder", minutes)
		}
	}
}

// TestTimeTargetPromptBudgetStop: three 500 s rounds of refused submissions spend the charged budget
// before a third request; the time line states the remaining budget.
func TestTimeTargetPromptBudgetStop(t *testing.T) {
	w := responsesWire
	bad := func(p string) shpStep {
		return w.shapeSubmit(p, map[string]any{"files": []any{map[string]any{"path": p, "content": "x\n"}}})
	}
	f := w.newShape(t, bad("a.go"), bad("b.go"), w.readReadme("r3"), w.readReadme("r4"))
	clock := &shpClock{t: time.Unix(1_800_000_000, 0)}
	f.Now = clock.now
	f.Prov.route = func(req map[string]any) *shpStep {
		if !decisionRequest(req) && !literalRequest(req) {
			clock.t = clock.t.Add(500 * time.Second)
		}
		return nil
	}
	_, err := f.shape("Bound shaping.")
	shpWantError(t, err, "shape", "invalid_output", "the shaper used its 15-minute shaping budget", 1)
	shpEq(t, "requests", len(f.Prov.requests()), 2)
	var lines []string
	for _, r := range f.Prov.requests() {
		all := timeLineRE.FindAllString(shpBody(r), -1)
		if len(all) > 0 {
			lines = append(lines, all[len(all)-1])
		}
	}
	want := []string{
		"Time: 0 min elapsed, 15 min remaining of the 15-minute shaping budget.",
		"Time: 8 min 20 s elapsed, 6 min 40 s remaining of the 15-minute shaping budget.",
	}
	if !slices.Equal(lines, want) {
		t.Errorf("time lines = %q, want %q", lines, want)
	}
}

// TestTimeTargetPromptLiteralStillRefusedLate: the literal check has no time input.
func TestTimeTargetPromptLiteralStillRefusedLate(t *testing.T) {
	req := "The build must finish in under 120 seconds."
	model := []literalItem{litItem("under 120 seconds", "request", "under 120 seconds", "required", "")}
	status := func(pkg string) string {
		items := withRequestLiterals(req, model)
		ev, _ := literalOutcome(items, map[string]string{"request": req}, []packageFile{{"intent.md", pkg}}, verify.NewRedactor(nil, ""))
		for _, raw := range ev["items"].([]any) {
			m := raw.(map[string]any)
			if m["literal"] == "under 120 seconds" {
				return m["status"].(string)
			}
		}
		return "absent"
	}
	if got := status("The build finishes in under 120 seconds."); got != "present" {
		t.Errorf("kept literal status = %q, want present", got)
	}
	if got := status("The build finishes in under 125 seconds."); got != "missing" {
		t.Errorf("weakened literal status = %q, want missing", got)
	}
}

// TestTimeTargetPromptShapeTimeEventUnchanged pins every field of shape_time as recorded before the change.
func TestTimeTargetPromptShapeTimeEventUnchanged(t *testing.T) {
	account := func(build func(ev *Evidence, clock *shpClock)) string {
		ev, clock, dir := newTestEvidence(t)
		ev.AccountTime()
		build(ev, clock)
		if err := ev.Finish(); err != nil {
			t.Fatal(err)
		}
		got := shpNamed(readEvents(t, dir), "shape_time")
		if len(got) != 1 {
			t.Fatalf("shape_time events: %d", len(got))
		}
		b, err := json.Marshal(got[0])
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	round := func(ev *Evidence, clock *shpClock, ms int64) {
		a := ev.Millis()
		clock.advance(ms)
		ev.ShaperRound(a, ev.Millis(), nil)
	}
	decisionOnly := account(func(ev *Evidence, clock *shpClock) {
		round(ev, clock, 100000)
		b := ev.Millis()
		clock.advance(60000)
		ev.Interval("model_checks", b, b+60000)
		ev.CheckSpan(b, b+60000)
	})
	if want := `{"acceptance timeout":[],"check_uncharged_ms":60000,"checks_ms":60000,"contract_ms":0,"elapsed_ms":160000,"event":"shape_time","gap_ms":0,"install_ms":0,"local_check_ms":0,"local_uncharged_ms":0,"model_checks_ms":60000,"own check seconds":60,"readiness_ms":0,"setup_ms":0,"shaper_model_ms":null,"shaper_ms":100000,"shaper_tools_ms":null,"static_ms":0,"static_uncharged_ms":0}`; decisionOnly != want {
		t.Errorf("decision-only shape_time =\n%s\nwant\n%s", decisionOnly, want)
	}
	readinessStatic := account(func(ev *Evidence, clock *shpClock) {
		round(ev, clock, 100000)
		b := ev.Millis()
		clock.advance(320000)
		ev.Interval("readiness", b, b+300000)
		ev.Interval("static", b+200000, b+320000)
		ev.CheckSpan(b, b+320000)
	})
	if want := `{"acceptance timeout":[],"check_uncharged_ms":320000,"checks_ms":320000,"contract_ms":0,"elapsed_ms":420000,"event":"shape_time","gap_ms":0,"install_ms":0,"local_check_ms":320000,"local_uncharged_ms":320000,"model_checks_ms":0,"own check seconds":320,"readiness_ms":300000,"setup_ms":0,"shaper_model_ms":null,"shaper_ms":100000,"shaper_tools_ms":null,"static_ms":120000,"static_uncharged_ms":0}`; readinessStatic != want {
		t.Errorf("readiness and static shape_time =\n%s\nwant\n%s", readinessStatic, want)
	}
}

var timeLineRE = regexp.MustCompile(`Time: [^"\\]*\.`)
