package shape

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"
)

// ---- a kept property witnessed by a configured check ----

func TestParseControlsCheckWitness(t *testing.T) {
	scenarios, feature := controlsParseFixture(t)
	rules := controlsRules{steps: "features/steps", checks: []string{"unit", "lint"}}
	entry := func(fields string) []byte {
		return controlsJSON(`{"calc.js":"y"}`, `{"name":"add removed",`+fields+`,"files":{"calc.js":"x"}}`)
	}
	tests := []struct {
		name  string
		raw   []byte
		rules controlsRules
		want  []string
	}{
		{"a check and a property", entry(`"check":"unit","property":" add  keeps working"`), rules, nil},
		{"a check beside a scenario entry", controlsJSON(`{"calc.js":"y"}`, strings.Join([]string{
			`{"name":"add removed","check":"unit","property":"add keeps working","files":{"calc.js":"x"}}`,
			`{"name":"mul removed","scenario":"Mul <a> times <b>","step":"Then is-even: mul of <a> and <b> is <c>","files":{"calc.js":"z"}}`}, ",")), rules, nil},
		{"both a check and a scenario", entry(`"check":"unit","property":"add keeps working","scenario":"Add keeps working","step":"Then is-even: add of 2 and 3 is 5"`), rules, []string{
			`- controls.json: wrong implementation 1 gives both "check" and "scenario"; give either "scenario" and "step", or, for a kept property, "check" and "property"`}},
		{"a check without a property", entry(`"check":"unit"`), rules, []string{
			`- controls.json: wrong implementation 1 gives "check" without "property"; name in "property" the kept property the configured check witnesses, as the contract review names it`}},
		{"a check with a blank property", entry(`"check":"unit","property":"  "`), rules, []string{
			`- controls.json: wrong implementation 1 gives "check" without "property"; name in "property" the kept property the configured check witnesses, as the contract review names it`}},
		{"a check with another field", entry(`"check":"unit","property":"add keeps working","x":1`), rules, []string{
			`- controls.json: wrong implementation 1 must be an object with exactly the fields "name", "check", "property" and "files"`}},
		{"a check that is not text", entry(`"check":1,"property":"add keeps working"`), rules, []string{
			`- controls.json: wrong implementation 1 must be an object with exactly the fields "name", "check", "property" and "files"`}},
		{"an unknown check", entry(`"check":"go-test","property":"add keeps working"`), rules, []string{
			`- controls.json: wrong implementation "add removed": check "go-test" is not a configured check; the configured checks of .kogen/project.yaml are "unit", "lint"`}},
		{"no configured checks", entry(`"check":"unit","property":"add keeps working"`), controlsRules{steps: "features/steps"}, []string{
			`- controls.json: wrong implementation "add removed": check "unit" is not a configured check; .kogen/project.yaml configures no checks`}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cf, got := parseControls(tt.raw, scenarios, feature, tt.rules)
			if strings.Join(got, "\n") != strings.Join(tt.want, "\n") {
				t.Fatalf("problems:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(tt.want, "\n"))
			}
			if (cf != nil) != (len(tt.want) == 0) {
				t.Fatalf("controls = %+v with problems %v", cf, got)
			}
			if cf != nil {
				w := cf.wrong[0]
				if w.name != "add removed" || w.check != "unit" || w.property != "add keeps working" || w.scenario != "" || w.step != "" || w.overlay.files["calc.js"] != "x" {
					t.Fatalf("wrong implementation = %+v", w)
				}
				if len(controlsWitness(scenarios, w, feature)) != 0 {
					t.Fatal("a check entry has a scenario witness")
				}
			}
		})
	}
}

func TestControlsJudgeAllCheckWitness(t *testing.T) {
	scenarios, feature := controlsParseFixture(t)
	props := []controlsProp{
		{report: propertyReport{property: "add", kind: "kept", request: "add"}, scenarios: []int{0}},
		{report: propertyReport{property: "mul", kind: "new", request: "mul"}, scenarios: []int{1, 2}},
	}
	cf := &controlsFile{wrong: []controlsImpl{{name: "w", check: "unit", property: "add"}, {name: "m", check: "unit", property: "mul"}}}
	correct := controlsRunResult{complete: true, cases: map[int]*controlsCase{2: passedCase(3, 4), 9: passedCase(6), 10: passedCase(6)}}
	failed := controlsRunResult{checkRan: true, checkStatus: 1}
	passed := controlsRunResult{checkRan: true}
	unnamedMul := "- mul (new) | request: mul | problem: no wrong implementation in controls.json names a scenario of it. Add a wrong implementation to controls.json that gets this property wrong and names a scenario of it and the step line that must reject it."
	lines := controlsJudgeAll(props, cf, scenarios, feature, []controlsRunResult{correct, failed, failed}, nil)
	// The kept property is witnessed; the check cannot witness the new one.
	if len(lines) != 2 || lines[0] != unnamedMul || !strings.HasPrefix(lines[1], "- fix for property mul:") {
		t.Fatalf("lines = %q", lines)
	}
	lines = controlsJudgeAll(props[:1], cf, scenarios, feature, []controlsRunResult{correct, passed, failed}, nil)
	want := `- add (kept) | request: add | problem: wrong implementation "w" passes configured check "unit"`
	if len(lines) != 1 || lines[0] != want {
		t.Fatalf("lines = %q, want %q", lines, want)
	}
	if got := controlsFinishedRejected(props[:1], cf, scenarios, feature, []controlsRunResult{correct, passed}, nil); len(got) != 1 || got[0] != want {
		t.Fatalf("finished rejected = %q", got)
	}
	ev := controlsEvidenceOf(cf.wrong[0], scenarios, feature, controlsRunResult{checkRan: true, checkStatus: 1, checkOutput: "\n  add is   broken\nmore\n"}, nil)
	if ev.Check != "unit" || ev.Property != "add" || ev.Assertion != "add is broken" || ev.Scenario != "" {
		t.Fatalf("evidence = %+v", ev)
	}
}

func TestKeptBaselineSkipsCheckWitnessedProperties(t *testing.T) {
	red := keptTestReady("failed", "AssertionError: expected=a observed=b", 5)
	props := []propertyReport{{property: "P", kind: "kept", keptSteps: []int{4}}}
	st := keptStepStates(red, map[string][]int{"S": {4}})
	if got := keptBaselineRefusals(st, st, props, nil); len(got) != 1 {
		t.Fatalf("unwitnessed kept step: %v", got)
	}
	if got := keptBaselineRefusals(st, st, props, map[string]bool{"P": true}); len(got) != 0 {
		t.Fatalf("a kept property witnessed by a configured check was refused: %v", got)
	}
}

// controlsUnitCandidate is a calc candidate whose project configures the check "unit": a node
// script that exits 1 unless add of 2 and 3 is 5.
func controlsUnitCandidate(t *testing.T, feature, steps string, correct map[string]string, wrong ...map[string]any) controlsCandidate {
	t.Helper()
	node := os.Getenv("KOGEN_NODE")
	if node == "" {
		node = "node"
	}
	raw, err := json.Marshal(map[string]any{"correct": map[string]any{"files": correct}, "wrong": append([]map[string]any{}, wrong...)})
	if err != nil {
		t.Fatal(err)
	}
	return controlsCandidate{feature: feature, steps: steps, raw: string(raw), base: map[string]string{
		".kogen/project.yaml": "version: 1\ncommands:\n  checks: [{name: unit, run: sh unit.sh}]\n  acceptance: {run: sh accept.sh, steps_dir: features/steps}\n",
		"unit.sh":             fmt.Sprintf("#!/bin/sh\nexec '%s' unit.js\n", node),
		"unit.js":             "if (require('./calc').calc('add', 2, 3) !== 5) {\n  console.log('add of 2 and 3 is not 5');\n  process.exit(1);\n}\n",
	}}
}

func TestWrongImplementationCheckWitnessRealRuns(t *testing.T) {
	const exact, loose = "Then is-even: add of 2 and 3 is 5", "Then is-even: add of 2 and 3 gives an answer"
	correct := map[string]string{"calc.js": controlsCalc("add", "sub")}
	sub := map[string]any{"name": "sub removed", "scenario": "Sub keeps working", "step": "Then is-even: sub of 5 and 3 is 2", "files": map[string]string{"calc.js": controlsCalc("add")}}
	add := func(property, check, calc string) map[string]any {
		return map[string]any{"name": "add removed", "check": check, "property": property, "files": map[string]string{"calc.js": calc}}
	}
	// The loose add step passes whatever add answers, so only the configured check protects add.
	feature := controlsCalcFeature(loose)
	steps := controlsExactDef + controlsLooseDef
	tests := []struct {
		name     string
		c        controlsCandidate
		newSub   bool     // the review reports "sub keeps working" as new behaviour
		want     []string // the refusal lines; nil: a clean check
		runs     int
		progress []string
	}{
		{"a kept property witnessed by a configured check", controlsUnitCandidate(t, feature, steps, correct, add("add keeps working", "unit", controlsCalc("sub")), sub), false, nil, 4, []string{
			"kogen: wrong-implementation check: run 1 of 4 (correct implementation)",
			`kogen: wrong-implementation check: run 2 of 4 (correct implementation, configured check "unit")`,
			`kogen: wrong-implementation check: run 3 of 4 (wrong implementation "add removed", configured check "unit")`,
			`kogen: wrong-implementation check: run 4 of 4 (wrong implementation "sub removed")`}},
		{"a wrong implementation that keeps add", controlsUnitCandidate(t, feature, steps, correct, add("add keeps working", "unit", controlsCalc("add")), sub), false,
			[]string{`- add keeps working (kept) | request: add | problem: wrong implementation "add removed" passes configured check "unit"`}, 4, nil},
		{"a correct implementation that breaks add", controlsUnitCandidate(t, feature, steps,
			map[string]string{"calc.js": "exports.calc = (op, a, b) => {\n  if (op === 'add') return a + b + 1;\n  if (op === 'sub') return a - b;\n};\n"},
			add("add keeps working", "unit", controlsCalc("sub")), sub), false,
			[]string{`- add keeps working (kept) | request: add | problem: no pass is reachable: with the correct implementation in place, configured check "unit" fails: add of 2 and 3 is not 5`}, 2, nil},
		{"a configured check naming a new property", controlsUnitCandidate(t, controlsCalcFeature(exact), controlsExactDef, correct,
			map[string]any{"name": "add removed", "scenario": "Add keeps working", "step": exact, "files": map[string]string{"calc.js": controlsCalc("sub")}},
			map[string]any{"name": "sub removed", "check": "unit", "property": "sub keeps working", "files": map[string]string{"calc.js": controlsCalc("add")}}), true,
			[]string{`- sub keeps working (new) | request: sub | problem: wrong implementation "sub removed" names configured check "unit" as its witness, but a configured check may witness only a kept property; name a scenario of this property and the step line that must reject the wrong implementation instead`}, 0, nil},
		{"a configured check naming no property of the review", controlsUnitCandidate(t, feature, steps, correct, add("add works", "unit", controlsCalc("sub")), sub), false,
			[]string{`- controls.json: wrong implementation "add removed": property "add works" is not a property of the contract review; name the kept property the configured check witnesses exactly as the review names it (the kept properties of the review are "add keeps working", "sub keeps working")`}, 0, nil},
		{"an unknown check", controlsUnitCandidate(t, feature, steps, correct, add("add keeps working", "lint", controlsCalc("sub")), sub), false,
			[]string{`- controls.json: wrong implementation "add removed": check "lint" is not a configured check; the configured checks of .kogen/project.yaml are "unit"`}, 0, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f, sh := controlsReal(t, tt.c)
			if tt.newSub {
				sh.reviewProps[1].kind = "new"
			}
			status, head := f.git("status", "--porcelain", "--ignored"), f.git("rev-parse", "HEAD")
			started := 0
			scenarios := mustScenarios(t, tt.c.feature)
			lines, evidence, err := sh.controlsLines(context.Background(), sh.ready.Intent, scenarios, strings.Split(tt.c.feature, "\n"), sh.ready.Intent.StepFiles(),
				sh.checkedControlProps(scenarios), 120*time.Second, &started)
			if err != nil {
				t.Fatal(err)
			}
			if strings.Join(lines, "\n") != strings.Join(tt.want, "\n") {
				t.Fatalf("lines:\n%s\nwant:\n%s\nprogress:\n%s", strings.Join(lines, "\n"), strings.Join(tt.want, "\n"), f.Stderr.String())
			}
			if started != tt.runs || strings.Count(f.Stderr.String(), "kogen: wrong-implementation check: run ") != tt.runs {
				t.Errorf("%d runs started, want %d; progress:\n%s", started, tt.runs, f.Stderr.String())
			}
			for _, p := range tt.progress {
				if !strings.Contains(f.Stderr.String(), p) {
					t.Errorf("progress lacks %q:\n%s", p, f.Stderr.String())
				}
			}
			if tt.want == nil && (len(evidence) != 2 || evidence[0].Check != "unit" || evidence[0].Property != "add keeps working" || evidence[0].Assertion != "add of 2 and 3 is not 5") {
				t.Errorf("evidence = %+v", evidence)
			}
			if f.git("status", "--porcelain", "--ignored") != status || f.git("rev-parse", "HEAD") != head {
				t.Errorf("the checkout changed:\n%s", f.git("status", "--porcelain", "--ignored"))
			}
			if got := f.read("calc.js"); got != controlsCalc("add", "sub") {
				t.Errorf("calc.js = %q", got)
			}
		})
	}
	t.Run("a kept property witnessed by a check needs no kept step", func(t *testing.T) {
		_, sh := controlsReal(t, controlsUnitCandidate(t, feature, steps, correct, add("add keeps working", "unit", controlsCalc("sub")), sub))
		if got := sh.controlsCheckWitnessed(); len(got) != 1 || !got["add keeps working"] {
			t.Fatalf("witnessed = %v", got)
		}
	})
}

func TestControlsCandidateCapAddsCheckRuns(t *testing.T) {
	scenario := controlsImpl{name: "sub removed", scenario: "Sub keeps working"}
	check := controlsImpl{name: "add removed", check: "unit", property: "add keeps working"}
	tests := []struct {
		name  string
		wrong []controlsImpl
		want  time.Duration
	}{
		{"scenario witnesses only", []controlsImpl{scenario, scenario}, 300 * time.Second},
		// 4 planned runs: correct, unit alone, two wrong; unit runs twice.
		{"one check witness", []controlsImpl{check, scenario}, 300*time.Second + 2*900*time.Second},
		{"two witnesses of one check", []controlsImpl{check, check}, 300*time.Second + 3*900*time.Second},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := controlsCandidateCap(controlsTimeCap, &controlsFile{wrong: tt.wrong}); got != tt.want {
				t.Errorf("cap = %s, want %s", got, tt.want)
			}
		})
	}
}
