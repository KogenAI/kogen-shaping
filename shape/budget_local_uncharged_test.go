package shape

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/KogenAI/kogen-loop/sys"
)

// luShaping binds a shaping to a fake-clock Evidence whose origin is the shaping start, so chargedTime
// measures the wall clock since the start less the install and the check union.
func luShaping(t *testing.T) (*shaping, *shpClock) {
	t.Helper()
	ev, clock, _ := newTestEvidence(t)
	sh := &shaping{ev: ev}
	sh.started = clock.now()
	sh.startedMS = ev.Millis()
	return sh, clock
}

// TestChargedTimeLocalUnion: the readiness observation, the static checks, the contract review and
// the model checks are excluded as a union, overlaps counted once, so only the shaper's own time is
// charged; LocalUnchargedTime stays the readiness and static union.
func TestChargedTimeLocalUnion(t *testing.T) {
	for _, tc := range []struct {
		name        string
		readiness   [2]int64 // offsets after the 100 s request, in ms
		static      [2]int64
		model       [2]int64
		contract    [2]int64
		advance     int64
		wantCharged time.Duration
		wantLocal   time.Duration
		wantCheck   time.Duration
	}{
		{name: "started together", readiness: [2]int64{0, 300000}, static: [2]int64{0, 120000}, advance: 300000,
			wantCharged: 100 * time.Second, wantLocal: 300 * time.Second, wantCheck: 300 * time.Second},
		{name: "staggered", readiness: [2]int64{0, 300000}, static: [2]int64{200000, 320000}, advance: 320000,
			wantCharged: 100 * time.Second, wantLocal: 320 * time.Second, wantCheck: 320 * time.Second},
		{name: "decision check alone", model: [2]int64{0, 60000}, advance: 60000,
			wantCharged: 100 * time.Second, wantLocal: 0, wantCheck: 60 * time.Second},
		{name: "contract review alone", contract: [2]int64{0, 200000}, advance: 200000,
			wantCharged: 100 * time.Second, wantLocal: 0, wantCheck: 200 * time.Second},
		{name: "model checks beside static then contract", static: [2]int64{0, 90000}, model: [2]int64{0, 150000}, contract: [2]int64{150000, 350000}, advance: 350000,
			wantCharged: 100 * time.Second, wantLocal: 90 * time.Second, wantCheck: 350 * time.Second},
		{name: "no local work", advance: 0, wantCharged: 100 * time.Second, wantLocal: 0, wantCheck: 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sh, clock := luShaping(t)
			clock.advance(100000) // the shaper request
			b := sh.ev.Millis()
			if tc.readiness != ([2]int64{}) {
				sh.ev.Interval("readiness", b+tc.readiness[0], b+tc.readiness[1])
			}
			if tc.static != ([2]int64{}) {
				sh.ev.Interval("static", b+tc.static[0], b+tc.static[1])
			}
			if tc.model != ([2]int64{}) {
				sh.ev.Interval("model_checks", b+tc.model[0], b+tc.model[1])
			}
			if tc.contract != ([2]int64{}) {
				sh.ev.Interval("contract", b+tc.contract[0], b+tc.contract[1])
			}
			clock.advance(tc.advance)
			if got := sh.chargedTime(); got != tc.wantCharged {
				t.Fatalf("chargedTime = %v, want %v", got, tc.wantCharged)
			}
			if got := sh.ev.LocalUnchargedTime(sh.startedMS); got != tc.wantLocal {
				t.Fatalf("LocalUnchargedTime = %v, want %v", got, tc.wantLocal)
			}
			if got := sh.ev.CheckUnchargedTime(sh.startedMS); got != tc.wantCheck {
				t.Fatalf("CheckUnchargedTime = %v, want %v", got, tc.wantCheck)
			}
		})
	}
}

// TestChargedTimeExcludesInstall: the cold runtime installation time stays excluded beside the local
// check time, and the charged time never goes below zero.
func TestChargedTimeExcludesInstall(t *testing.T) {
	sh, clock := luShaping(t)
	clock.advance(200000)
	sh.ev.RuntimeInstall(0, 30000)
	if got := sh.chargedTime(); got != 170*time.Second {
		t.Fatalf("chargedTime = %v, want 170s", got)
	}
	sh.ev.Interval("static", 0, 300000) // more local time than the wall clock: clamped at zero
	if got := sh.chargedTime(); got != 0 {
		t.Fatalf("chargedTime = %v, want 0", got)
	}
}

// TestChargedTimeOnlyCompletedIntervalsAfterStart: an interval that ended before the shaping started is
// not excluded, and an in-progress observation (no completed interval yet) is not excluded.
func TestChargedTimeOnlyCompletedIntervalsAfterStart(t *testing.T) {
	ev, clock, _ := newTestEvidence(t)
	clock.advance(50000) // 50 s before the shaping starts
	ev.Interval("readiness", 0, 40000)
	sh := &shaping{ev: ev}
	sh.started = clock.now()
	sh.startedMS = ev.Millis()
	clock.advance(100000)
	if got := sh.chargedTime(); got != 100*time.Second {
		t.Fatalf("chargedTime = %v, want the whole 100 s since the start", got)
	}
	// A readiness observation still running has recorded no interval, so it stays charged.
	if got := sh.ev.LocalUnchargedTime(sh.startedMS); got != 0 {
		t.Fatalf("LocalUnchargedTime = %v, want 0 while the observation is in progress", got)
	}
}

// TestLocalUnchargedEventField: the shape_time event reports the union as local_uncharged_ms.
func TestLocalUnchargedEventField(t *testing.T) {
	m := localCheckAccount(t, func(ev *Evidence, clock *shpClock) {
		localCheckRound(ev, clock, 100000)
		b := ev.Millis()
		clock.advance(300000)
		ev.Interval("readiness", b, b+300000)
		ev.Interval("static", b, b+120000)
		ev.CheckSpan(b, b+300000)
	})
	shpEq(t, "local_uncharged_ms", m["local_uncharged_ms"], any(float64(300000)))
	shpEq(t, "local_check_ms", m["local_check_ms"], any(float64(300000)))
	shpEq(t, "static_uncharged_ms", m["static_uncharged_ms"], any(float64(0)))
	shpEq(t, "check_uncharged_ms", m["check_uncharged_ms"], any(float64(300000)))
}

// TestCheckUnchargedEventField: a decision check alone leaves local_uncharged_ms at 0 and reports
// its 60 s in check_uncharged_ms; contract review and model check spans join the union once.
func TestCheckUnchargedEventField(t *testing.T) {
	m := localCheckAccount(t, func(ev *Evidence, clock *shpClock) {
		localCheckRound(ev, clock, 100000)
		b := ev.Millis()
		clock.advance(60000)
		ev.Interval("model_checks", b, b+60000)
		ev.CheckSpan(b, b+60000)
	})
	shpEq(t, "local_uncharged_ms", m["local_uncharged_ms"], any(float64(0)))
	shpEq(t, "check_uncharged_ms", m["check_uncharged_ms"], any(float64(60000)))

	m = localCheckAccount(t, func(ev *Evidence, clock *shpClock) {
		localCheckRound(ev, clock, 200000)
		b := ev.Millis()
		clock.advance(350000)
		ev.Interval("static", b, b+90000)
		ev.Interval("model_checks", b, b+150000)
		ev.Interval("contract", b+150000, b+350000)
		ev.CheckSpan(b, b+350000)
	})
	shpEq(t, "local_uncharged_ms", m["local_uncharged_ms"], any(float64(90000)))
	shpEq(t, "check_uncharged_ms", m["check_uncharged_ms"], any(float64(350000)))
}

// TestWallCeilingBoundary: no request starts at or after 7200 s of wall clock; just below it still
// starts, and the ceiling stop carries its detail and the budget stop's problem lines.
func TestWallCeilingBoundary(t *testing.T) {
	shpEq(t, "ceiling", wallCeiling, 120*time.Minute)
	sh, clock := luShaping(t)
	clock.advance(7199000)
	if sh.sinceStart() >= wallCeiling {
		t.Fatal("the ceiling reached at 7199 s")
	}
	clock.advance(1000)
	if sh.sinceStart() < wallCeiling {
		t.Fatal("the ceiling not reached at 7200 s")
	}
	stop := ceilingStop(shapingBudget, lastSubmission{}, "", 0, nil, 0, 0)
	shpEq(t, "kind", stop.kind, outNoTool)
	shpEq(t, "detail", stop.detail, "the shaping reached its 120-minute wall-clock ceiling")
	shpEq(t, "budget line", stop.problems[len(stop.problems)-1], budgetFigureLine)

	// The charged budget boundary is unchanged: spent at exactly the budget, not just below it.
	shpEq(t, "below budget", budgetSpent(shapingBudget, 899*time.Second), false)
	shpEq(t, "at budget", budgetSpent(shapingBudget, 900*time.Second), true)
}

// The wall ceiling wins when both limits are reached by the same request.
func TestCeilingWinsWhenBudgetAlsoSpent(t *testing.T) {
	f := budgetFx(t, 120*time.Minute, responsesWire.readReadme("first"), responsesWire.readReadme("second"))
	exit, err := f.shape("Bound shaping.")
	e := shpWantError(t, err, "shape", "invalid_output", "the shaping reached its 120-minute wall-clock ceiling", 1)
	shpEq(t, "exit", exit, 1)
	shpEq(t, "requests", len(f.Prov.requests()), 1)
	shpEq(t, "detail", e.Detail, "the shaping reached its 120-minute wall-clock ceiling")
}

// TestDecisionOnlyBudgetLine: a 100 s shaper request followed only by a 60 s decision check is
// charged 100 s, and the time line states it.
func TestDecisionOnlyBudgetLine(t *testing.T) {
	sh, clock := luShaping(t)
	clock.advance(100000) // the shaper request
	b := sh.ev.Millis()
	clock.advance(60000) // the decision check
	sh.ev.Interval("model_checks", b, b+60000)
	shpEq(t, "charged", sh.chargedTime(), 100*time.Second)
	shpEq(t, "time line", budgetLineFor(shapingBudget, sh.chargedTime()), "Time: 1 min 40 s elapsed, 13 min 20 s remaining of the 15-minute shaping budget.")
}

// TestBudgetChargesOnlyTheShaper: three rounds, each a 200 s shaper request, a 150 s model check and
// a 200 s contract review, reach 1650 s of wall clock but are charged 600 s: no budget stop, and a
// fourth shaper request is made with the charged time on its time line. Rounds 1 and 3 are refused
// by the contract review; round 2 passes it and is asked to acknowledge failing observations, since
// three consecutive contract refusals would end the shaping on the unchanged retry limit.
func TestBudgetChargesOnlyTheShaper(t *testing.T) {
	parallel(t)
	finding := ccFindingArgs("Even numbers", "Given  is-even: the number\t4", "calc.is_even(n) returns True")
	corrected := shpRevision(map[string]any{"files": []any{
		map[string]any{"path": ccIntentPath, "content": shpScopedIntentMD},
		map[string]any{"path": ccFeaturePath, "content": ccCorrectedFeature},
	}}, 2)
	f := newShpFx(t, shpSubmit("c1", shpRevision(shpFiles(), 1)), shpSubmit("c2", corrected),
		shpSubmit("c3", shpRevision(shpFiles(), 3)), responsesWire.readReadme("r4"))
	f.setFeatureReport("corrected-report", ccCorrectedFeature, "FAILED", 1)
	f.Prov.contract = []shpStep{
		ccReview("r1", finding), ccConfirm("v1", ccVerdict(1, "confirmed", "four is even")),
		ccReview("r2"),
		ccReview("r3", finding), ccConfirm("v3", ccVerdict(1, "confirmed", "four is even")),
	}
	start := time.Unix(1_800_000_000, 0)
	clock := &stepClock{t: start}
	add := func(d time.Duration) {
		clock.mu.Lock()
		clock.t = clock.t.Add(d)
		clock.mu.Unlock()
	}
	f.Now = clock.now
	shaper := 0
	f.Prov.route = func(req map[string]any) *shpStep {
		switch {
		case decisionRequest(req):
			add(150 * time.Second)
		case contractKind(req) == SubmitContractReviewTool:
			add(200 * time.Second)
		case contractKind(req) == "" && !literalRequest(req) && !slices.Contains(shpToolNames(req), exampleTool):
			if shaper < 3 {
				add(200 * time.Second)
			}
			shaper++
		}
		return nil
	}
	_, err := f.shape("Add calc.is_even(n).")
	if e, ok := sys.AsError(err); ok && strings.Contains(e.Detail, "shaping budget") {
		t.Fatalf("the budget stopped the shaping: %v", e)
	}
	kinds := strings.Join(ccKinds(f), ",")
	if !strings.HasPrefix(kinds, "shaper,review,confirmation,shaper,review,shaper,review,confirmation,shaper") {
		t.Fatalf("requests %s; err %v\n%s", kinds, err, f.Stderr)
	}
	shpEq(t, "contract refusals", len(ccRefused(f)), 2)
	shpEq(t, "decision checks", len(f.Prov.decisionRequests()), 3)
	reqs := f.Prov.requests()
	shpEq(t, "wall clock before the fourth request", clock.now().Sub(start), 1650*time.Second)
	shpContains(t, "round 2 feedback", shpOutputs(reqs[2])["c2"], "Readiness observations")
	shpContains(t, "fourth request", shpBody(reqs[3]), "Time: 10 min elapsed, 5 min remaining of the 15-minute shaping budget.")
}
