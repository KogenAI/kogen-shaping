package shape

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/KogenAI/kogen-coordinator/project"
	"github.com/KogenAI/kogen-verification/verify"
)

// shapeAs runs `kogen intent shape <slug>` with a fresh session.
func (f *shpFx) shapeAs(slug, request string) (int, error) {
	f.t.Helper()
	f.newSession()
	return Shape(context.Background(), f.S, ShapeInput{Project: f.Root, Tools: fixtureTools(f.S), Slug: slug, Request: request, Client: f.Client})
}

func (f *shpFx) allToolOutputs() []string {
	var out []string
	for _, req := range f.Prov.requests() {
		input, _ := req["input"].([]any)
		for _, it := range input {
			m, _ := it.(map[string]any)
			if m["type"] == "function_call_output" {
				s, _ := m["output"].(string)
				out = append(out, s)
			}
		}
	}
	return out
}

func anyContains(texts []string, part string) bool {
	for _, s := range texts {
		if strings.Contains(s, part) {
			return true
		}
	}
	return false
}

func TestShapeInvalidQuestionOptionsGetCorrectionFeedbackAndAreNeverPersisted(t *testing.T) {
	parallel(t)
	// ExUnit: test/integration/contract_regressions_test.exs: SHP-4 invalid question options receive correction feedback and are never persisted
	malformed := []any{
		"malformed array",
		map[string]any{},
		nil,
		[]any{"option"},
		[]any{map[string]any{}},
		[]any{map[string]any{"label": 1}},
		[]any{map[string]any{"label": "One", "recommended": "yes"}},
	}
	valid := []any{
		shpQuestion("Any preference?"),
		shpQuestion("Which display?", "Wide", "Narrow"),
		map[string]any{"question": "Which order?", "options": []any{
			map[string]any{"label": "Newest", "recommended": false},
			map[string]any{"label": "Oldest", "recommended": false},
			map[string]any{"label": "Other"},
		}},
	}
	var steps []shpStep
	n := 0
	for _, options := range malformed {
		for i := 0; i < 3; i++ {
			n++
			steps = append(steps, shpSubmit("bad"+string(rune('a'+n)), map[string]any{"questions": []any{map[string]any{"question": "Which display?", "options": options}}}))
		}
	}
	steps = append(steps, shpSubmit("good", map[string]any{"questions": valid}), shpUI(len(valid)))
	f := newShpFx(t, steps...)
	const slug = "options"
	state := filepath.Join(f.Root, ".kogen/local/shaping/options/state.json")
	request := "Add a display choice."

	for range malformed {
		exit, err := f.shapeAs(slug, request)
		shpWantError(t, err, "shape", "invalid_output", "", 1)
		shpEq(t, "exit", exit, 1)
		if _, err := os.Stat(state); err == nil {
			t.Fatal("an invalid question list is never persisted")
		}
	}
	exit, err := f.shapeAs(slug, request)
	if err != nil || exit != 5 {
		t.Fatalf("exit %d, err %v", exit, err)
	}
	shpContains(t, "stdout", f.Stdout.String(), "Newest")

	b, err := os.ReadFile(state)
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Rounds []map[string]any `json:"rounds"`
	}
	if err := json.Unmarshal(b, &doc); err != nil {
		t.Fatal(err)
	}
	want := []map[string]any{{"questions": valid, "answers": map[string]any{}}}
	if !reflect.DeepEqual(doc.Rounds, want) {
		t.Fatalf("rounds = %v, want %v", doc.Rounds, want)
	}
	// Seven malformed lists, three attempts each, then the valid one.
	requests := len(f.Prov.requests())
	shpEq(t, "requests", requests, 23)
	if !anyContains(f.allToolOutputs(), "options") {
		t.Fatal("the correction feedback does not mention options")
	}
	// The request text again is no answer (SHP-6): refused without a model request.
	exit, err = f.shapeAs(slug, request)
	shpWantError(t, err, "intent", "answers_invalid", "", 2)
	shpEq(t, "exit", exit, 2)
	shpEq(t, "requests after the refusal", len(f.Prov.requests()), requests)
}

func TestShapeBlockedSubmissionsNeedAnActualProtectedPathAndAReason(t *testing.T) {
	parallel(t)
	// ExUnit: test/integration/contract_regressions_test.exs: SHP-4 blocked submissions require an actual protected path and a reason
	invalid := []any{
		map[string]any{"blocked": map[string]any{"paths": []any{}, "reason": "required edit"}},
		map[string]any{"blocked": map[string]any{"paths": []any{"README.md"}, "reason": "  "}},
		map[string]any{"blocked": map[string]any{"paths": []any{"app.txt"}, "reason": "required edit"}},
	}
	var steps []shpStep
	for i, submission := range invalid {
		id := string(rune('a' + i))
		steps = append(steps, shpSubmit("blocked-"+id, submission), shpSubmit("ask-"+id, map[string]any{"questions": []any{shpQuestion("Continue?")}}), shpUI(1))
	}
	f := newShpFx(t, steps...)
	for i, tc := range []struct{ slug, expected string }{
		{"bad-paths", "blocked.paths must be a non-empty list"},
		{"bad-reason", "blocked.reason must be non-empty text"},
		{"unprotected", "blocked path app.txt is not protected by the current contract: the builder may edit it, so it is no reason to block\n" +
			"protected paths under the current contract (configured protect patterns and automatic baseline): " + shpProtectedList(t, f.Root, "unprotected") + "\n" +
			"none of the reported paths is protected: withdraw the blocked report and submit the Intent files"},
	} {
		exit, err := f.shapeAs(tc.slug, "Make a protected change.")
		if err != nil || exit != 5 {
			t.Fatalf("%s: exit %d, err %v", tc.slug, exit, err)
		}
		shpContains(t, tc.slug+" stdout", f.Stdout.String(), "Continue?")
		id := string(rune('a' + i))
		reqs := shpShaperRequests(f.Prov.requests())
		shpContains(t, tc.slug+" feedback", shpOutputs(reqs[len(reqs)-1])["blocked-"+id], tc.expected)
		if f.exists(".kogen/intents/"+tc.slug+"/intent.md") || f.exists(".kogen/local/approvals/"+tc.slug+".json") {
			t.Fatalf("%s: a rejected blocked report leaves no Intent and no approval", tc.slug)
		}
	}
}

func TestShapeBlockedReportRecognizesProtectedPathsMatchedByAGlob(t *testing.T) {
	parallel(t)
	// ExUnit: test/integration/contract_regressions_test.exs: SHP-4 blocked reports recognize protected paths matched by a glob
	f := newShpFx(t, shpSubmit("c1", map[string]any{"blocked": map[string]any{
		"paths":  []any{"settings/check.cfg"},
		"reason": "the requested verification definition cannot be changed in Build",
	}}))
	f.write("settings/check.cfg", "strict=true\n")
	f.write(".kogen/project.yaml", "version: 1\ncommands:\n  checks: [{name: unit, run: 'true'}]\n  acceptance: {run: sh accept.sh, steps_dir: features/steps}\nprotect: ['settings/*.cfg']\n")
	f.git("add", "settings/check.cfg", ".kogen/project.yaml")
	f.git("commit", "-qm", "Configure protected glob")

	exit, err := f.shapeAs("glob-conflict", "Change the protected check definition.")
	if err != nil || exit != 1 {
		t.Fatalf("exit %d, err %v", exit, err)
	}
	shpEq(t, "stdout", f.Stdout.String(), "shape/protected_conflict: required edits touch protected files: settings/check.cfg\n"+
		"the requested verification definition cannot be changed in Build\n"+
		"Next: revise the request so it needs no edit to the files listed above, or review and commit those files outside Build, then shape again; preserve checks and actual check configuration. There is no protected-edit override.\n")
	shpEq(t, "requests", len(f.Prov.requests()), 1)
	if f.exists(".kogen/intents/glob-conflict/intent.md") || f.exists(".kogen/local/approvals/glob-conflict.json") || f.exists(".kogen/local/runs") {
		t.Fatal("a blocked report writes no Intent, no approval and starts no run")
	}
}

// ---- corrections keep what was already submitted (readiness observations) ----

const shpModel = "module is_even {\n var count: int\n action init = count' = 0\n action step = count' = count + 1\n val Safety = count >= 0\n}\n"

// realTools are Node, Quint and Cucumber from the repository's node_modules, or a skip.
func realQuintTools(t *testing.T) verify.Tools {
	t.Helper()
	root, err := filepath.Abs(filepath.Join(".."))
	if err != nil {
		t.Fatal(err)
	}
	node := os.Getenv("KOGEN_NODE")
	tools := verify.Tools{
		Node:     node,
		Quint:    filepath.Join(root, "testdata/tools/quint/node_modules/@informalsystems/quint/dist/src/cli.js"),
		Cucumber: filepath.Join(root, "testdata/tools/cucumber/node_modules"),
	}
	if _, err := os.Stat(tools.Quint); err != nil {
		t.Skip("run npm ci in testdata/tools/quint for the real Quint")
	}
	return tools
}

func TestShapeNarrowCorrectionsRetainTheModelAndStepFilesAlreadySubmitted(t *testing.T) {
	parallel(t)
	// ExUnit: test/integration/readiness_observations_test.exs: SHP-4 narrow shaping corrections retain the model and step files already submitted
	tools := realQuintTools(t)
	modelPath := project.ModelPath(shpSlug)
	intent := strings.Replace(shpScopedIntentMD, "Model: not applicable — a pure function without state",
		"Model: "+modelPath+" invariants=Safety seed=7 samples=2 steps=2", 1)
	const tracePath, traceBody = "traces/safety.trace", "deposit\n"
	intent = strings.Replace(intent, "## Tests", specReplaySectionText(tracePath, traceBody, "safety-replay", "Safety")+"\n## Tests", 1)
	files := shpFiles()["files"].([]any)
	files[0] = map[string]any{"path": ".kogen/intents/is-even/intent.md", "content": intent}
	proposed := append(files, map[string]any{"path": modelPath, "content": shpModel})
	narrow := map[string]any{"files": proposed[:2]}
	f := newShpFx(t, shpSubmit("c1", map[string]any{"files": proposed}), shpSubmit("c2", narrow), shpSubmit("c3", narrow), shpSubmit("c4", narrow))
	f.write(tracePath, traceBody)
	f.git("add", tracePath)
	f.git("commit", "-qm", "spec replay trace")
	f.newSession()
	exit, err := Shape(context.Background(), f.S, ShapeInput{Project: f.Root, Slug: shpSlug, Request: "Add calc.is_even(n).", Client: f.Client, Tools: tools})
	if err != nil || exit != 0 {
		t.Fatalf("exit %d, err %v\n%s\n%s", exit, err, f.Stdout, f.Stderr)
	}
	shpContains(t, "stdout", f.Stdout.String(), "2 fail now")
	shpEq(t, "model", f.read(modelPath), shpModel)
	shpEq(t, "step file", f.read("features/steps/is-even__steps.js"), shpSteps)
	shpEq(t, "acceptance executions (runner check plus one readiness run)", f.runs(), 2)
	if f.exists(".kogen/local/approvals/is-even.json") {
		t.Fatal("shaping approves nothing")
	}
}

func TestShapeLintCorrectionsKeepEarlierArtifactsAndMalformedMixedPayloadsContributeNothing(t *testing.T) {
	parallel(t)
	// ExUnit: test/integration/readiness_observations_test.exs: SHP-4 lint corrections keep earlier artifacts and malformed mixed payloads contribute nothing
	for _, kind := range []string{"unsafe", "duplicate"} {
		t.Run(kind, func(t *testing.T) {
			parallel(t)
			intentPath := ".kogen/intents/is-even/intent.md"
			stepPath := "features/steps/is-even__steps.js"
			unsourced := strings.Replace(shpScopedIntentMD, "- Non-integers raise TypeError. (source: request)\n", "- Non-integers raise TypeError.\n", 1)
			step := map[string]any{"path": stepPath, "content": shpSteps}
			poisoned := map[string]any{"path": stepPath, "content": shpSteps + "\nthrow new Error('unsafe payload leaked');\n"}
			var mixed []any
			if kind == "unsafe" {
				mixed = []any{poisoned, map[string]any{"path": "../outside", "content": "unsafe"}}
			} else {
				mixed = []any{poisoned, step}
			}
			first := shpFiles()
			first["files"].([]any)[0] = map[string]any{"path": intentPath, "content": unsourced}
			fixed := map[string]any{"files": []any{map[string]any{"path": intentPath, "content": shpScopedIntentMD}}}
			f := newShpFx(t, shpSubmit("c1", first), shpSubmit("c2", map[string]any{"files": mixed}), shpSubmit("c3", fixed))
			f.setReport("PASSED", 0)
			exit, err := f.shape("Add calc.is_even(n).")
			if err != nil || exit != 0 {
				t.Fatalf("exit %d, err %v\n%s", exit, err, f.Stderr)
			}
			shpContains(t, "stdout", f.Stdout.String(), "2 pass now")
			shpEq(t, "step", f.read(stepPath), shpSteps)
			shpEq(t, "intent", f.read(intentPath), shpScopedIntentMD)
			if _, err := os.Stat(filepath.Join(filepath.Dir(f.Root), "outside")); err == nil {
				t.Fatal("an unsafe path leaked outside the project")
			}
			returned := false
			for _, out := range f.allToolOutputs() {
				returned = returned || shpHasUnsourcedDecisionLine(out, "- Non-integers raise TypeError.")
			}
			if !returned {
				t.Fatal("the lint correction was not returned to the shaper")
			}
			// The runner check plus the one readiness execution for the final package.
			shpEq(t, "acceptance executions", f.runs(), 2)
		})
	}
}

func TestShapeAnEarlierStepCannotBeSilentlyAbandonedOutsideTheApprovalBaseline(t *testing.T) {
	parallel(t)
	// ExUnit: test/integration/readiness_observations_test.exs: SHP-4 an earlier step cannot be silently abandoned outside the approval baseline
	oldStep := "features/steps/is-even__steps.js"
	replacement := "features/steps/is-even__replacement.js"
	changedIntent := strings.Replace(shpScopedIntentMD, oldStep, replacement, 1)
	changed := map[string]any{"path": ".kogen/intents/is-even/intent.md", "content": changedIntent}
	bothFiles := map[string]any{"files": []any{changed, map[string]any{"path": replacement, "content": shpSteps}}}
	onlyIntent := map[string]any{"files": []any{changed}}
	f := newShpFx(t, shpSubmit("c1", shpFiles()), shpSubmit("c2", bothFiles), shpSubmit("c3", onlyIntent), shpSubmit("c4", onlyIntent))
	exit, err := f.shape("Add calc.is_even(n).")
	e := shpWantError(t, err, "intent", "not_ready", "", 1)
	shpEq(t, "exit", exit, 1)
	lines := strings.Join(e.Lines, "\n")
	shpContains(t, "problems", lines, "proposed artifacts must remain declared")
	shpContains(t, "problems", lines, "same slug or a new one")
	shpEq(t, "old step stays", f.read(oldStep), shpSteps)
	if f.exists(replacement) || f.exists(".kogen/local/approvals/is-even.json") {
		t.Fatal("the replacement step and an approval must not exist")
	}
	// The runner check plus the one readiness execution of the first package.
	shpEq(t, "acceptance executions", f.runs(), 2)
}

func TestShapeFormattingCannotAbandonARetainedExecutableStepOutsideTheBaseline(t *testing.T) {
	parallel(t)
	// ExUnit: test/integration/readiness_observations_test.exs: SHP-4 formatting cannot abandon a retained executable step outside the baseline
	f := newShpFx(t, shpSubmit("c1", shpFiles()), shpSubmit("c2", shpFiles()), shpSubmit("c3", shpFiles()))
	const intent = ".kogen/intents/is-even/intent.md"
	fixer := "grep -v '^- features/steps/is-even__steps.js$' " + intent + " > fix.tmp && mv fix.tmp " + intent
	f.write(".kogen/project.yaml", "version: 1\ncommands:\n  fix: ["+quoteYAML(fixer)+"]\n  acceptance: {run: sh accept.sh, steps_dir: features/steps}\n")
	f.git("add", "-A")
	f.git("commit", "-qm", "fixer abandons the step")
	exit, err := f.shape("Add calc.is_even(n).")
	e := shpWantError(t, err, "intent", "not_ready", "", 1)
	shpEq(t, "exit", exit, 1)
	shpContains(t, "problems", strings.Join(e.Lines, "\n"), "proposed artifacts must remain declared")
	shpEq(t, "step stays", f.read("features/steps/is-even__steps.js"), shpSteps)
	if f.exists(".kogen/local/readiness/is-even.json") || f.exists(".kogen/local/approvals/is-even.json") {
		t.Fatal("no readiness record and no approval")
	}
	// Only the runner check ran; no readiness execution happened for the broken package.
	shpEq(t, "acceptance executions", f.runs(), 1)
}

func quoteYAML(s string) string { return "'" + strings.ReplaceAll(s, "'", "''") + "'" }

func TestShapeReturnsMissingAndOversizedSourceComparisonsForCorrectionBeforeReadiness(t *testing.T) {
	parallel(t)
	// ExUnit: test/integration/readiness_observations_test.exs: native Shape returns missing and oversized source comparisons for correction before readiness
	intent := strings.Replace(shpScopedIntentMD, "- The request asks for is_even; the feature covers it.", "- addressed: source request is_even; contract Tests and acceptance.feature.", 1)
	files := shpFiles()["files"].([]any)
	intentFile := map[string]any{"path": ".kogen/intents/is-even/intent.md", "content": intent}
	missing := strings.Replace(intent, "## Source comparison\n- addressed: source request is_even; contract Tests and acceptance.feature.\n\n", "", 1)
	if missing == intent {
		t.Fatal("the fixture's comparison was not removed")
	}
	oversized := strings.Replace(intent, "## Source comparison\n", "## Source comparison\n"+strings.Repeat("x", 8193), 1)
	files[0] = map[string]any{"path": ".kogen/intents/is-even/intent.md", "content": missing}
	f := newShpFx(t,
		shpSubmit("c1", map[string]any{"files": files}),
		shpSubmit("c2", map[string]any{"files": []any{map[string]any{"path": ".kogen/intents/is-even/intent.md", "content": oversized}}}),
		shpSubmit("c3", map[string]any{"files": []any{intentFile}}))
	f.setReport("PASSED", 0)
	exit, err := f.shape("Add calc.is_even(n).")
	if err != nil || exit != 0 {
		t.Fatalf("exit %d, err %v\n%s", exit, err, f.Stderr)
	}
	shpContains(t, "stdout", f.Stdout.String(), "2 pass now")
	shpEq(t, "acceptance executions (runner check plus one readiness run)", f.runs(), 2)
	count := 0
	for _, s := range f.allToolOutputs() {
		if strings.Contains(s, "Source comparison") {
			count++
		}
	}
	if count < 2 {
		t.Fatalf("source comparison feedback returned %d times, want at least 2", count)
	}
	b, err := os.ReadFile(project.SourcePath(f.Root, shpSlug))
	if err != nil {
		t.Fatal(err)
	}
	var receipt map[string]any
	if err := json.Unmarshal(b, &receipt); err != nil {
		t.Fatal(err)
	}
	want, err := project.SourceComparison(f.Root, shpSlug)
	if err != nil {
		t.Fatal(err)
	}
	shpEq(t, "receipt comparison", receipt["comparison"], any(want))
	shpContains(t, "receipt comparison", want, "addressed:")
}

func TestShapeMixedBlockedReportNamesOnlyUnprotectedPathsAndTheCorrectedReportIsAccepted(t *testing.T) {
	parallel(t)
	f := newShpFx(t,
		shpSubmit("mixed", map[string]any{"blocked": map[string]any{"paths": []any{"calc.js", "config/deploy.cfg", "README.md"}, "reason": "deploy settings"}}),
		shpSubmit("fixed", map[string]any{"blocked": map[string]any{"paths": []any{"config/deploy.cfg"}, "reason": "deploy settings"}}))
	f.write("config/deploy.cfg", "a=1\n")
	f.write(".kogen/project.yaml", "version: 1\ncommands:\n  acceptance: {run: sh accept.sh, steps_dir: features/steps}\nprotect: ['config/*.cfg']\n")
	f.git("add", "-A")
	f.git("commit", "-qm", "protect")
	exit, err := f.shape("Change deploy.")
	if err != nil || exit != 1 {
		t.Fatalf("exit %d, err %v", exit, err)
	}
	reqs := shpShaperRequests(f.Prov.requests())
	shpEq(t, "requests", len(reqs), 2)
	shpEq(t, "feedback", shpOutputs(reqs[1])["mixed"], "invalid submission:\n"+
		"blocked path calc.js is not protected by the current contract: the builder may edit it, so it is no reason to block\n"+
		"blocked path README.md is not protected by the current contract: the builder may edit it, so it is no reason to block\n"+
		"protected paths under the current contract (configured protect patterns and automatic baseline): "+shpProtectedList(t, f.Root, shpSlug)+"\n"+
		"keep only the protected paths in the blocked report, with its reason, or withdraw the report and submit the Intent files if no protected edit is required\n"+
		"No proposals from this submission were retained; earlier proposals are unchanged.")
	shpContains(t, "stdout", f.Stdout.String(), "required edits touch protected files: config/deploy.cfg\ndeploy settings\n")
}

func TestRequiredControlsGrounding(t *testing.T) {
	request := "Supply and preflight controls for this package."
	intent := "Preflight the named control one."
	entry := func(path, quote string, names ...any) map[string]any {
		return map[string]any{"path": path, "quote": quote, "names": names}
	}
	for _, tc := range []struct {
		name    string
		raw     any
		want    [][]string
		dropped int
	}{
		{"request", []any{entry("<request>", request)}, [][]string{nil}, 0},
		{"intent", []any{entry("intent.md", intent, "one")}, [][]string{{"one"}}, 0},
		{"none", []any{}, nil, 0},
		{"whitespace differs", []any{entry("<request>", "Supply  and\npreflight controls")}, [][]string{nil}, 0},
		{"backticks differ", []any{entry("intent.md", "Preflight the `named` control one", "named")}, [][]string{{"named"}}, 0},
		{"ungrounded dropped, other kept", []any{entry("<request>", intent, "one"), entry("intent.md", intent, "one")}, [][]string{{"one"}}, 1},
		{"malformed names dropped", []any{map[string]any{"path": "<request>", "quote": request, "names": "one"}}, nil, 1},
		{"wrong keys dropped", []any{map[string]any{"path": "<request>", "quote": request}}, nil, 1},
		{"not an object dropped", []any{"x"}, nil, 1},
		{"name outside quote dropped with entry", []any{entry("intent.md", "Preflight the named control", "one")}, nil, 2},
		{"bad name dropped, good kept", []any{entry("intent.md", intent, "one", "", "zzz")}, [][]string{{"one"}}, 2},
		{"not a list", "x", nil, 0},
		{"null", nil, nil, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, dropped := parseRequiredControls(tc.raw, request, "intent.md", intent)
			if len(got) != len(tc.want) || len(dropped) != tc.dropped {
				t.Fatalf("got %v dropped %v", got, dropped)
			}
			for i := range got {
				if !slices.Equal(got[i].names, tc.want[i]) {
					t.Fatalf("entry %d: got %v want %v", i, got[i].names, tc.want[i])
				}
			}
		})
	}
}
