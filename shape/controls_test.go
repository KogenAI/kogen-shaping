package shape

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/KogenAI/kogen-coordinator/project"
	"github.com/KogenAI/kogen-verification/verify"
)

// ---- controls.json ----

const controlsFeatureText = "Feature: Calc\n  Scenario: Add keeps working\n    Then is-even: add of 2 and 3 is 5\n    And is-even: sub of 5 and 3 is 2\n  Scenario Outline: Mul <a> times <b>\n    Then is-even: mul of <a> and <b> is <c>\n    Examples:\n      | a | b | c |\n      | 2 | 3 | 6 |\n      | 3 | 3 | 9 |\n"

func controlsParseFixture(t *testing.T) ([]project.Scenario, []string) {
	t.Helper()
	scenarios, err := project.ParseGherkin(controlsFeatureText)
	if err != nil {
		t.Fatal(err)
	}
	return scenarios, strings.Split(controlsFeatureText, "\n")
}

func controlsJSON(correct, wrong string) []byte {
	return []byte(`{"correct":{"files":` + correct + `},"wrong":[` + wrong + `]}`)
}

func TestParseControls(t *testing.T) {
	scenarios, feature := controlsParseFixture(t)
	rules := controlsRules{steps: "features/steps", acceptance: []string{".kogen/intents/is-even/acceptance.feature", "features/steps/is-even__steps.js"}, protect: []string{"guard.txt", "docs/**/*.md", "lib/"}}
	ok := `{"name":"add removed","scenario":"Add keeps working","step":"Then is-even: add of 2 and 3 is 5","files":{"calc.js":"x"}}`
	wrong := func(name, scenario, step, files string) string {
		return fmt.Sprintf(`{"name":%q,"scenario":%q,"step":%q,"files":%s}`, name, scenario, step, files)
	}
	big := strings.Repeat("x", controlsMaxBytes+1)
	many := `{"a":"1","b":"1","c":"1","d":"1","e":"1","f":"1","g":"1","h":"1","i":"1"}`
	tests := []struct {
		name string
		raw  []byte
		want []string
	}{
		{"valid", controlsJSON(`{"calc.js":"y"}`, ok), nil},
		{"an outline's example step with the outline's name", controlsJSON(`{"calc.js":"y"}`, wrong("m", " Mul <a>  times <b>", "Then is-even: mul of <a> and <b> is <c>", `{"calc.js":"z"}`)), nil},
		{"keywordless same scenario", controlsJSON(`{"a":"b"}`, wrong("n", "Add keeps working", "is-even: add of 2 and 3 is 5", `{"a":"b"}`)), []string{`- controls.json: wrong implementation "n": step "is-even: add of 2 and 3 is 5" is not a step of scenario "Add keeps working"; write the step line as acceptance.feature writes it, keyword included: "Then is-even: add of 2 and 3 is 5"`}},
		{"keywordless other scenario", controlsJSON(`{"a":"b"}`, wrong("n", "Add keeps working", "is-even: mul of 2 and 3 is 6", `{"a":"b"}`)), []string{`- controls.json: wrong implementation "n": step "is-even: mul of 2 and 3 is 6" is not a step of scenario "Add keeps working"`}},
		{"a patch entry", controlsJSON(`{"calc.js":{"patch":"@@"}}`, ""), nil},
		{"a patch entry that is not a string", controlsJSON(`{"calc.js":{"patch":1}}`, ""), []string{`- controls.json: the correct implementation: "files" must map at least one path to its whole content or to {"patch":"<unified diff>"}`}},
		{"a patch entry with another field", controlsJSON(`{"calc.js":{"patch":"@@","x":1}}`, ""), []string{`- controls.json: the correct implementation: "files" must map at least one path to its whole content or to {"patch":"<unified diff>"}`}},
		{"the correct implementation alone", controlsJSON(`{"calc.js":"y"}`, ""), nil},
		{"not json", []byte("{"), []string{"- controls.json: it is not valid JSON"}},
		{"not an object", []byte("[]"), []string{`- controls.json: it must be an object with exactly the fields "correct" and "wrong"`}},
		{"an extra field", []byte(`{"correct":{"files":{"a":"b"}},"wrong":[],"x":1}`), []string{`- controls.json: it must be an object with exactly the fields "correct" and "wrong"`}},
		{"deferred with a reason", []byte(`{"deferred":"too large"}`), nil},
		{"deferred with a blank reason", []byte(`{"deferred":"  "}`), []string{deferredProblem}},
		{"deferred with an empty reason", []byte(`{"deferred":""}`), []string{deferredProblem}},
		{"deferred that is not text", []byte(`{"deferred":true}`), []string{deferredProblem}},
		{"deferred beside the overlays", []byte(`{"deferred":"x","correct":{"files":{"a":"b"}},"wrong":[]}`), []string{deferredProblem}},
		{"a placeholder is still refused", []byte(`{"correct":{"files":{}},"wrong":[]}`), []string{`- controls.json: the correct implementation: "files" must map at least one path to its whole content or to {"patch":"<unified diff>"}`}},
		{"wrong is not a list", []byte(`{"correct":{"files":{"a":"b"}},"wrong":{}}`), []string{`- controls.json: it must be an object with exactly the fields "correct" and "wrong"`}},
		{"correct with another field", []byte(`{"correct":{"files":{"a":"b"},"x":1},"wrong":[]}`), []string{`- controls.json: "correct" must be an object with exactly the field "files"`}},
		{"a wrong implementation without a field", controlsJSON(`{"a":"b"}`, `{"name":"n","scenario":"s","files":{"a":"b"}}`),
			[]string{`- controls.json: wrong implementation 1 must be an object with exactly the fields "name", "scenario", "step" and "files"`}},
		{"a blank and a repeated name", controlsJSON(`{"a":"b"}`, strings.Join([]string{
			wrong("  ", "Add keeps working", "Then is-even: add of 2 and 3 is 5", `{"a":"b"}`),
			wrong("same  name", "Add keeps working", "Then is-even: add of 2 and 3 is 5", `{"a":"b"}`),
			wrong("same name", "Add keeps working", "Then is-even: add of 2 and 3 is 5", `{"a":"b"}`)}, ",")), []string{
			"- controls.json: wrong implementation 1 needs a name that is not blank and differs from the others",
			"- controls.json: wrong implementation 2 needs a name that is not blank and differs from the others",
			"- controls.json: wrong implementation 3 needs a name that is not blank and differs from the others"}},
		{"no files", controlsJSON(`{}`, wrong("n", "Add keeps working", "Then is-even: add of 2 and 3 is 5", `{"a":1}`)), []string{
			`- controls.json: the correct implementation: "files" must map at least one path to its whole content or to {"patch":"<unified diff>"}`,
			`- controls.json: wrong implementation "n": "files" must map at least one path to its whole content or to {"patch":"<unified diff>"}`}},
		{"paths", controlsJSON(`{"/abs.js":"x","../up.js":"x","a/../b.js":"x"}`, ""), []string{
			"- controls.json: the correct implementation: ../up.js: a replacement path must be relative and normal",
			"- controls.json: the correct implementation: /abs.js: a replacement path must be relative and normal",
			"- controls.json: the correct implementation: a/../b.js: a replacement path must be relative and normal"}},
		{"machinery", controlsJSON(`{".kogen/x":"1","features/steps/y.js":"1","features/steps":"1",".kogen/intents/is-even/acceptance.feature":"1","guard.txt":"1","docs/a/b.md":"1","lib/x.js":"1","a/.git/c":"1","node_modules/m.js":"1","w/node_modules":"1","cucumber.js":"1","cucumber.yml":"1","sub/cucumber.js":"1","fine.js":"1"}`, ""), func() []string {
			var out []string
			for _, p := range []string{".kogen/intents/is-even/acceptance.feature", ".kogen/x", "a/.git/c", "cucumber.js", "cucumber.yml", "docs/a/b.md", "features/steps", "features/steps/y.js", "guard.txt", "lib/x.js", "node_modules/m.js", "w/node_modules"} {
				out = append(out, "- controls.json: the correct implementation: "+p+": a replacement may not write acceptance machinery (the .kogen/ and steps directories, the Acceptance: files, protected files, .git, node_modules or a Cucumber configuration file)")
			}
			return append(out, "- controls.json: the correct implementation: it has more than 8 files or 65536 bytes")
		}()},
		{"too many files", controlsJSON(many, ""), []string{"- controls.json: the correct implementation: it has more than 8 files or 65536 bytes"}},
		{"too many bytes", controlsJSON(`{"a.js":"`+big+`"}`, ""), []string{"- controls.json: the correct implementation: it has more than 8 files or 65536 bytes"}},
		{"the byte limit itself", controlsJSON(`{"a.js":"`+strings.Repeat("x", controlsMaxBytes)+`"}`, ""), nil},
		{"unknown scenario and step", controlsJSON(`{"a":"b"}`, strings.Join([]string{
			wrong("n1", "Missing", "Then is-even: add of 2 and 3 is 5", `{"a":"b"}`),
			wrong("n2", "Add keeps working", "Then is-even: mul of 2 and 3 is 6", `{"a":"b"}`)}, ",")), []string{
			`- controls.json: wrong implementation "n1": scenario "Missing" is not a scenario of acceptance.feature`,
			`- controls.json: wrong implementation "n2": step "Then is-even: mul of 2 and 3 is 6" is not a step of scenario "Add keeps working"`}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cf, got := parseControls(tt.raw, scenarios, feature, rules)
			if strings.Join(got, "\n") != strings.Join(tt.want, "\n") {
				t.Fatalf("problems:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(tt.want, "\n"))
			}
			if (cf != nil) != (len(tt.want) == 0) {
				t.Fatalf("controls = %+v with problems %v", cf, got)
			}
		})
	}
}

// ---- the evidence rules ----

func controlsFailed(line int, kind, message, stack string) *controlsCase {
	return &controlsCase{steps: []controlsStep{{line: 3, status: "PASSED"}, {line: line, status: "FAILED", kind: kind, message: message, stack: stack}}}
}

func TestControlsJudge(t *testing.T) {
	scenarios, feature := controlsParseFixture(t)
	add := scenarios[0]
	w := controlsImpl{name: "add removed", scenario: "Add keeps working", step: "And is-even: sub of 5 and 3 is 2"}
	stepFiles := []string{"features/steps/is-even__steps.js"}
	atLine := controlsStepLines(add, w.step, feature)
	if len(atLine) != 1 || atLine[0] != 4 {
		t.Fatalf("step lines = %v", atLine)
	}
	const message = "Expected values to be strictly equal:\n\n3 !== 2\n"
	run := controlsRunResult{roots: []string{"/tmp/copy", "/private/tmp/copy"}}
	frame := func(path string) string {
		return "AssertionError: x\n    at World.<anonymous> (" + path + ":4:10)\n    at run (node:internal/x:1:1)"
	}
	tests := []struct {
		name     string
		c        *controlsCase
		wantRule int
		want     string
	}{
		{"an assertion in a step file", controlsFailed(4, "AssertionError", message, frame("/tmp/copy/features/steps/is-even__steps.js")), 0, ""},
		{"the resolved copy path", controlsFailed(4, "AssertionError", message, frame("/private/tmp/copy/features/steps/is-even__steps.js")), 0, ""},
		{"a file URL", controlsFailed(4, "AssertionError", message, "AssertionError: x\n  at file:///tmp/copy/features/steps/is-even__steps.js:4:10"), 0, ""},
		{"a frame without a function", controlsFailed(4, "AssertionError", message, "AssertionError: x\n    at /tmp/copy/features/steps/is-even__steps.js:4:10"), 0, ""},
		{"a passing scenario", &controlsCase{steps: []controlsStep{{line: 3, status: "PASSED"}, {line: 4, status: "PASSED"}}}, 2,
			`wrong implementation "add removed" passes scenario "Add keeps working"`},
		{"an earlier step", controlsFailed(3, "AssertionError", message, frame("/tmp/copy/features/steps/is-even__steps.js")), 3,
			`wrong implementation "add removed" fails scenario "Add keeps working" at "Then is-even: add of 2 and 3 is 5", not at "And is-even: sub of 5 and 3 is 2"`},
		{"an Error", controlsFailed(4, "Error", "boom\nmore", "Error: boom\n    at x (/tmp/copy/calc.js:1:1)"), 4,
			`wrong implementation "add removed" fails scenario "Add keeps working" without an assertion: Error: boom | more`},
		{"a step timeout", controlsFailed(4, "Error", "function timed out, ensure the promise resolves within 5000 milliseconds", ""), 4,
			`wrong implementation "add removed" fails scenario "Add keeps working" without an assertion: Error: function timed out, ensure the promise resolves within 5000 milliseconds`},
		{"a missing module", controlsFailed(4, "Error", "Cannot find module '../../calc'\nRequire stack:", "Error: Cannot find module"), 4,
			`wrong implementation "add removed" fails scenario "Add keeps working" without an assertion: Error: Cannot find module '../../calc' | Require stack:`},
		{"an assertion thrown by implementation code", controlsFailed(4, "AssertionError", message, frame("/tmp/copy/calc.js")), 5,
			`wrong implementation "add removed" fails scenario "Add keeps working" with an assertion thrown outside the Intent's step files, at calc.js:4:10`},
		{"an AssertionError constructed in a step file", controlsFailed(4, "AssertionError", message, "AssertionError: x\n    at new AssertionError (node:internal/assert/assertion_error:380:5)\n    at World.<anonymous> (/tmp/copy/features/steps/is-even__steps.js:4:10)"), 0, ""},
		{"node:assert called from implementation code", controlsFailed(4, "AssertionError", message, "AssertionError: x\n    at assert (node:assert:1:1)\n    at add (/tmp/copy/calc.js:4:10)"), 5,
			`wrong implementation "add removed" fails scenario "Add keeps working" with an assertion thrown outside the Intent's step files, at calc.js:4:10`},
		{"an assertion thrown outside the copy", controlsFailed(4, "AssertionError", message, "AssertionError: x\n    at assert (node:assert:1:1)"), 5,
			`wrong implementation "add removed" fails scenario "Add keeps working" with an assertion thrown outside the Intent's step files, at node:assert:1:1`},
		{"an assertion without a stack", controlsFailed(4, "AssertionError", message, ""), 5,
			`wrong implementation "add removed" fails scenario "Add keeps working" with an assertion thrown outside the Intent's step files, at an unknown location`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rule, reason := controlsJudge(w, add, tt.c, atLine, feature, run, stepFiles)
			if rule != tt.wantRule || reason != tt.want {
				t.Fatalf("rule %d, %q; want %d, %q", rule, reason, tt.wantRule, tt.want)
			}
		})
	}
}

func passedCase(lines ...int) *controlsCase {
	c := &controlsCase{}
	for _, l := range lines {
		c.steps = append(c.steps, controlsStep{line: l, status: "PASSED"})
	}
	return c
}

func TestControlsJudgeAll(t *testing.T) {
	scenarios, feature := controlsParseFixture(t)
	// Add is scenario 0, the two examples of Mul are 1 and 2.
	props := []controlsProp{
		{report: propertyReport{property: "add", kind: "kept", request: "add"}, scenarios: []int{0}},
		{report: propertyReport{property: "mul", kind: "new", request: "mul"}, scenarios: []int{1, 2}},
	}
	cf := &controlsFile{wrong: []controlsImpl{
		{name: "w1", scenario: "Add keeps working", step: "Then is-even: add of 2 and 3 is 5"},
		{name: "w2", scenario: "Mul <a> times <b>", step: "Then is-even: mul of <a> and <b> is <c>"},
	}}
	step := "/tmp/c/features/steps/is-even__steps.js"
	failFirst := func(line int) *controlsCase {
		return &controlsCase{steps: []controlsStep{{line: line, status: "FAILED", kind: "AssertionError", message: "no", stack: "AssertionError: no\n    at W (" + step + ":1:1)"}}}
	}
	run := func(cases map[int]*controlsCase) controlsRunResult {
		return controlsRunResult{cases: cases, complete: true, roots: []string{"/tmp/c"}}
	}
	correct := run(map[int]*controlsCase{2: passedCase(3, 4), 9: passedCase(6), 10: passedCase(6)})
	stepFiles := []string{"features/steps/is-even__steps.js"}
	// w1 fails add at its first step; w2 fails both examples of mul at the outline's step.
	w1 := run(map[int]*controlsCase{2: failFirst(3), 9: passedCase(6), 10: passedCase(6)})
	w2 := run(map[int]*controlsCase{2: passedCase(3, 4), 9: failFirst(6), 10: failFirst(6)})
	if lines := controlsJudgeAll(props, cf, scenarios, feature, []controlsRunResult{correct, w1, w2}, stepFiles); len(lines) != 0 {
		t.Fatalf("lines = %v", lines)
	}
	t.Run("a wrong implementation is judged on its witness alone", func(t *testing.T) {
		// w1 ran only the add scenario, so the examples of mul are not in its run.
		witnessOnly := run(map[int]*controlsCase{2: failFirst(3)})
		if lines := controlsJudgeAll(props, cf, scenarios, feature, []controlsRunResult{correct, witnessOnly, w2}, stepFiles); len(lines) != 0 {
			t.Fatalf("lines = %v", lines)
		}
		// A scenario of another property that fails in its run is not a reason to refuse it.
		both := run(map[int]*controlsCase{2: failFirst(3), 9: passedCase(6), 10: failFirst(6)})
		if lines := controlsJudgeAll(props, cf, scenarios, feature, []controlsRunResult{correct, both, w2}, stepFiles); len(lines) != 0 {
			t.Fatalf("lines = %v", lines)
		}
	})
	t.Run("an incomplete wrong run and a property no wrong implementation names", func(t *testing.T) {
		incomplete := controlsRunResult{complete: false}
		lines := controlsJudgeAll(props, cf, scenarios, feature, []controlsRunResult{correct, incomplete, w2}, stepFiles)
		want := `- add (kept) | request: add | problem: wrong implementation "w1": its run did not report every scenario as passed or failed`
		if len(lines) != 1 || lines[0] != want {
			t.Fatalf("lines = %q, want %q", lines, want)
		}
		lines = controlsJudgeAll(props, &controlsFile{wrong: cf.wrong[:1]}, scenarios, feature, []controlsRunResult{correct, w1}, stepFiles)
		want = "- mul (new) | request: mul | problem: no wrong implementation in controls.json names a scenario of it. Add a wrong implementation to controls.json that gets this property wrong and names a scenario of it and the step line that must reject it."
		wantFix := `- fix for property mul: add a wrong implementation to controls.json whose scenario is one of "Mul 2 times 3" and "Mul 3 times 3" and whose step is the Then step that fails when the behaviour is broken`
		if len(lines) != 2 || lines[0] != want || lines[1] != wantFix {
			t.Fatalf("lines = %q, want %q and %q", lines, want, wantFix)
		}
		if got, want := wrongHeadline(countProblemLines(lines), "x", 1), wrongHeadline(1, "x", 1); got != want {
			t.Errorf("the headline counts the fix lines: %q", got)
		}
	})
	t.Run("one example is enough for an outline", func(t *testing.T) {
		one := run(map[int]*controlsCase{2: passedCase(3, 4), 9: passedCase(6), 10: failFirst(6)})
		if lines := controlsJudgeAll(props, cf, scenarios, feature, []controlsRunResult{correct, w1, one}, stepFiles); len(lines) != 0 {
			t.Fatalf("lines = %v", lines)
		}
	})
}

func TestControlsUnreachable(t *testing.T) {
	scenarios, feature := controlsParseFixture(t)
	props := []controlsProp{
		{report: propertyReport{property: "add", kind: "kept", request: "add"}, scenarios: []int{0}},
		{report: propertyReport{property: "mul", kind: "new", request: "mul"}, scenarios: []int{1, 2}},
	}
	passed := map[int]*controlsCase{2: passedCase(3, 4), 9: passedCase(6), 10: passedCase(6)}
	if lines := controlsUnreachable(props, scenarios, feature, controlsRunResult{cases: passed, complete: true}); len(lines) != 0 {
		t.Fatalf("lines = %v", lines)
	}
	failing := map[int]*controlsCase{2: passedCase(3, 4), 9: passedCase(6),
		10: {steps: []controlsStep{{line: 6, status: "FAILED", kind: "Error", message: "boom\n    at x"}}}}
	lines := controlsUnreachable(props, scenarios, feature, controlsRunResult{cases: failing, complete: true})
	want := `- mul (new) | request: mul | problem: no pass is reachable: with the correct implementation in place, scenario "Mul 3 times 3" fails at "Then is-even: mul of <a> and <b> is <c>": boom | at x`
	if len(lines) != 1 || lines[0] != want {
		t.Fatalf("lines = %q, want %q", lines, want)
	}
	lines = controlsUnreachable(props, scenarios, feature, controlsRunResult{complete: false})
	if len(lines) != 2 || !strings.HasSuffix(lines[0], "problem: no pass is reachable: with the correct implementation in place, the run did not report every scenario as passed or failed") {
		t.Fatalf("lines = %q", lines)
	}
}

func TestControlsRefusalJoinsContractRefusal(t *testing.T) {
	c := contractConfirmed{contradictions: []string{"- c"}, environment: []string{"- e"}, properties: []string{"- p"}, wrong: []string{"- w1", "- w2"}, wrongHeadline: wrongHeadline(2, "is-even", 300)}
	if got := strings.Join(c.all(), ","); got != "- c,- e,- p,- w1,- w2" {
		t.Fatalf("all = %s", got)
	}
	text := contractFeedback(c)
	i := strings.Index(text, "Wrong-implementation check: 2 problem(s) with whether acceptance rejects a wrong implementation of each property the request asks for; nothing was published. ")
	if i < strings.Index(text, "Property check: ") || !strings.HasSuffix(text, "refused again.\n- w1\n- w2") {
		t.Fatalf("feedback = %s", text)
	}
	for _, want := range []string{" .kogen/intents/is-even/controls.json supplies"[1:], "at most 8 runs and 300 seconds per candidate"} {
		if !strings.Contains(text, want) {
			t.Errorf("feedback lacks %q", want)
		}
	}
	if (contractConfirmed{wrong: []string{"- w"}}).empty() {
		t.Error("a wrong-implementation refusal is empty")
	}
}

func TestControlsPreloadFreezesAssert(t *testing.T) {
	node := os.Getenv("KOGEN_NODE")
	if node == "" {
		var err error
		if node, err = exec.LookPath("node"); err != nil {
			t.Skip("no node")
		}
	}
	dir := t.TempDir()
	preload, script := filepath.Join(dir, "preload.js"), filepath.Join(dir, "main.js")
	os.WriteFile(preload, []byte(controlsPreload), 0o644)
	os.WriteFile(script, []byte("const strict = require('node:assert/strict');\nconst loose = require('node:assert');\n"+
		"for (const m of [strict, loose]) { m.strictEqual = () => {}; m.ok = () => {}; m.AssertionError.prototype.name = 'x'; }\n"+
		"try { strict.strictEqual(1, 2); console.log('tampered'); } catch (e) { console.log(e.name); }\n"+
		"try { loose.ok(false); console.log('tampered'); } catch (e) { console.log(e.name); }\n"), 0o644)
	out, err := exec.Command(node, "--require", preload, script).CombinedOutput()
	if err != nil || string(out) != "AssertionError\nAssertionError\n" {
		t.Fatalf("with the preload: %q, %v", out, err)
	}
	out, _ = exec.Command(node, script).CombinedOutput()
	if string(out) != "tampered\ntampered\n" {
		t.Fatalf("without the preload: %q", out)
	}
}

// ---- real runs ----

const controlsStepsHeader = "const {Then} = require('@cucumber/cucumber');\nconst assert = require('node:assert/strict');\n"

const controlsExactDef = "Then('is-even: {word} of {int} and {int} is {int}', function (op, a, b, want) {\n  assert.strictEqual(require('../../calc').calc(op, a, b), want);\n});\n"
const controlsLooseDef = "Then('is-even: add of {int} and {int} gives an answer', function (a, b) {\n  const answer = require('../../calc').calc('add', a, b);\n  assert.notStrictEqual(answer, null);\n});\n"

// controlsHeadDef reads the committed calc.js: Verify commits the candidate, so it sees the
// implementation there, and the correct-implementation run must see the same.
const controlsHeadDef = "Then('is-even: the committed calc has no mul', function () {\n  const head = require('node:child_process').execFileSync('git', ['show', 'HEAD:calc.js'], {encoding: 'utf8'});\n  assert.ok(!head.includes('mul'), 'HEAD has mul');\n});\n"

// controlsParentDef passes only when HEAD has a parent: Verify's copy is one parentless commit, so
// it can never pass there, and the correct-implementation run must not pass it either.
const controlsParentDef = "Then('is-even: the commit has a parent', function () {\n  let parent = true;\n  try { require('node:child_process').execFileSync('git', ['rev-parse', '--verify', '-q', 'HEAD~1'], {stdio: 'ignore'}); } catch (e) { parent = false; }\n  assert.ok(parent, 'HEAD has no parent');\n});\n"
const controlsArityDef = "Then('is-even: calc takes {int} arguments', function (n) {\n  assert.strictEqual(require('../../calc').calc.length, n);\n});\n"

func controlsCalc(ops ...string) string {
	body := ""
	for _, op := range ops {
		switch op {
		case "add":
			body += "  if (op === 'add') return a + b;\n"
		case "sub":
			body += "  if (op === 'sub') return a - b;\n"
		}
	}
	return "exports.calc = (op, a, b) => {\n" + body + "  return undefined;\n};\n"
}

const controlsIntentText = "# Shape a synthetic change\n\nSlug: is-even\nModel: not applicable — a synthetic change without state\nAcceptance:\n- .kogen/intents/is-even/acceptance.feature\n- features/steps/is-even__steps.js\n\n" +
	"A synthetic change.\n\n## Decisions\n- Results are compared exactly. (source: request)\n\n## Source comparison\n- The request is covered by the feature.\n\n## Tests\n- The requested behaviour: the acceptance scenarios (scenario)\n\n## Feasibility\n- none\n"

type controlsWrong struct {
	Name     string            `json:"name"`
	Scenario string            `json:"scenario"`
	Step     string            `json:"step"`
	Files    map[string]string `json:"files"`
}

type controlsCandidate struct {
	feature, steps string
	correct        map[string]string
	wrong          []controlsWrong
	base           map[string]string // extra files committed before the check
	raw            string            // controls.json as written, instead of correct and wrong
}

// controlsReal is a shaping with a candidate on disk whose acceptance runs for real, with the
// properties "add keeps working" and "sub keeps working" reviewed.
func controlsReal(t *testing.T, c controlsCandidate) (*shpFx, *shaping) {
	t.Helper()
	modules := os.Getenv("KOGEN_CUCUMBER")
	if modules == "" {
		t.Skip("KOGEN_CUCUMBER is unset")
	}
	node := os.Getenv("KOGEN_NODE")
	if node == "" {
		node = "node"
	}
	if t.Name() != "TestTwoWitnessQualification" {
		prev := runtime.GOMAXPROCS(1)
		t.Cleanup(func() { runtime.GOMAXPROCS(prev) })
	}
	f := newShpFx(t)
	f.write("calc.js", controlsCalc("add", "sub"))
	f.write("features/steps/calc_steps.js", "// existing steps\n")
	f.write("accept.sh", fmt.Sprintf("#!/bin/sh\necho run >> '%s/trace'\nNODE_PATH='%s' '%s' '%s' --strict --require 'features/steps/*.js' --format \"message:$KOGEN_ACCEPTANCE_REPORT\" \"$KOGEN_ACCEPTANCE_FEATURES\"\n",
		f.Aux, modules, node, filepath.Join(modules, "@cucumber/cucumber/bin/cucumber.js")))
	for p, content := range c.base {
		f.write(p, content)
	}
	f.git("add", "-A")
	f.git("commit", "-qm", "real acceptance")
	f.write(project.IntentMDPath(shpSlug), controlsIntentText)
	f.write(project.FeaturePath(shpSlug), c.feature)
	f.write("features/steps/is-even__steps.js", controlsStepsHeader+c.steps)
	raw, err := json.Marshal(map[string]any{"correct": map[string]any{"files": c.correct}, "wrong": append([]controlsWrong{}, c.wrong...)})
	if err != nil {
		t.Fatal(err)
	}
	if c.raw != "" {
		raw = []byte(c.raw)
	}
	f.write(project.IntentDir(shpSlug)+"/controls.json", string(raw))
	intent, _, err := project.CheckIntent(f.Root, shpSlug, nil)
	if err != nil {
		t.Fatal(err)
	}
	tree, err := f.Repo.Tree(f.Repo.Head(), nil)
	if err != nil {
		t.Fatal(err)
	}
	sh := f.shaping()
	sh.rd = &verify.Readiness{}
	sh.ready = &verify.Ready{Intent: intent, CandidateTree: tree}
	sh.request = "Keep add and sub answering as they do now."
	prop := func(name, request, scenario string) propertyReport {
		return propertyReport{property: name, request: request, kind: "kept", observable: true, scenarios: []string{scenario}}
	}
	sh.reviewProps = []propertyReport{prop("add keeps working", "add", "Add keeps working"), prop("sub keeps working", "sub", "Sub keeps working")}
	// The qualification overlay owns both commands and their resources. Never
	// derive isolation or capacity for other candidates from these test inputs.
	if t.Name() == "TestTwoWitnessQualification" {
		switch os.Getenv("PQ_CASE") {
		case "pair", "red", "deadline":
			sh.trialWrongPair = true
			// Session debug writes can come from both arms; use a concurrent-safe writer.
			sh.s.Stderr = os.Stderr
		}
	}
	return f, sh
}

func controlsCalcFeature(addSteps ...string) string {
	return "Feature: Calc\n  Scenario: Add keeps working\n    " + strings.Join(addSteps, "\n    ") + "\n  Scenario: Sub keeps working\n    Then is-even: sub of 5 and 3 is 2\n"
}

func controlsWrongs(addStep, addCalc string) []controlsWrong {
	return []controlsWrong{
		{"add removed", "Add keeps working", addStep, map[string]string{"calc.js": addCalc}},
		{"sub removed", "Sub keeps working", "Then is-even: sub of 5 and 3 is 2", map[string]string{"calc.js": controlsCalc("add")}},
	}
}

func TestWrongImplementationRealRuns(t *testing.T) {
	correct := map[string]string{"calc.js": controlsCalc("add", "sub")}
	const exact, loose = "Then is-even: add of 2 and 3 is 5", "Then is-even: add of 2 and 3 gives an answer"
	both := func(addCalc string) controlsCandidate {
		return controlsCandidate{feature: controlsCalcFeature(loose), steps: controlsExactDef + controlsLooseDef, correct: correct, wrong: controlsWrongs(loose, addCalc)}
	}
	subOnly := controlsCalc("sub")
	tests := []struct {
		name string
		c    controlsCandidate
		want []string // the refusal lines; nil: a clean check
		runs int
	}{
		{"acceptance that fails on each removal", controlsCandidate{feature: controlsCalcFeature(exact), steps: controlsExactDef, correct: correct, wrong: controlsWrongs(exact, subOnly)}, nil, 3},
		{"an add step that passes whatever calc returns", both(subOnly),
			[]string{`- add keeps working (kept) | request: add | problem: wrong implementation "add removed" passes scenario "Add keeps working"`}, 3},
		{"a wrong implementation that throws its own AssertionError", both("const assert = require('node:assert');\nexports.calc = (op, a, b) => {\n  if (op === 'add') assert.fail('add was removed');\n  if (op === 'sub') return a - b;\n};\n"),
			[]string{`- add keeps working (kept) | request: add | problem: wrong implementation "add removed" fails scenario "Add keeps working" with an assertion thrown outside the Intent's step files, at calc.js:3:28`}, 3},
		{"a wrong implementation that overwrites an assertion", both("const strict = require('node:assert/strict');\nstrict.notStrictEqual = strict.fail;\n" + subOnly),
			[]string{`- add keeps working (kept) | request: add | problem: wrong implementation "add removed" passes scenario "Add keeps working"`}, 3},
		{"a failure at an earlier unrelated step", controlsCandidate{
			feature: controlsCalcFeature("Then is-even: calc takes 3 arguments", "And is-even: add of 2 and 3 gives an answer"),
			steps:   controlsExactDef + controlsLooseDef + controlsArityDef, correct: correct,
			wrong: controlsWrongs("And is-even: add of 2 and 3 gives an answer", "exports.calc = (op, ...args) => {\n  const [a, b] = args;\n  if (op === 'sub') return a - b;\n};\n")},
			[]string{`- add keeps working (kept) | request: add | problem: wrong implementation "add removed" fails scenario "Add keeps working" at "Then is-even: calc takes 3 arguments", not at "And is-even: add of 2 and 3 gives an answer"`}, 3},
		{"a correct implementation that disables assertions", controlsCandidate{feature: controlsCalcFeature(exact), steps: controlsExactDef,
			correct: map[string]string{"calc.js": "const m = require('node:assert/strict');\nm.strictEqual = () => {};\nexports.calc = (op, a, b) => undefined;\n"},
			wrong:   controlsWrongs(exact, subOnly)},
			[]string{
				`- add keeps working (kept) | request: add | problem: no pass is reachable: with the correct implementation in place, scenario "Add keeps working" fails at "Then is-even: add of 2 and 3 is 5": Expected values to be strictly equal:`,
				`- sub keeps working (kept) | request: sub | problem: no pass is reachable: with the correct implementation in place, scenario "Sub keeps working" fails at "Then is-even: sub of 5 and 3 is 2": Expected values to be strictly equal:`}, 1},
		{"a step that passes only while HEAD holds the old code", controlsCandidate{
			feature: controlsCalcFeature(exact, "And is-even: the committed calc has no mul"), steps: controlsExactDef + controlsHeadDef,
			correct: map[string]string{"calc.js": "exports.calc = (op, a, b) => {\n  if (op === 'add') return a + b;\n  if (op === 'sub') return a - b;\n  if (op === 'mul') return a * b;\n  return undefined;\n};\n"},
			wrong:   controlsWrongs(exact, subOnly)},
			[]string{`- add keeps working (kept) | request: add | problem: no pass is reachable: with the correct implementation in place, scenario "Add keeps working" fails at "And is-even: the committed calc has no mul": `}, 1},
		{"a step that passes only while HEAD has a parent", controlsCandidate{
			feature: controlsCalcFeature(exact, "And is-even: the commit has a parent"), steps: controlsExactDef + controlsParentDef,
			correct: correct, wrong: controlsWrongs(exact, subOnly)},
			[]string{`- add keeps working (kept) | request: add | problem: no pass is reachable: with the correct implementation in place, scenario "Add keeps working" fails at "And is-even: the commit has a parent": `}, 1},
		{"no wrong implementation", controlsCandidate{feature: controlsCalcFeature(exact), steps: controlsExactDef, correct: correct},
			[]string{
				"- add keeps working (kept) | request: add | problem: no wrong implementation in controls.json names a scenario of it or a configured check that witnesses it. Add a wrong implementation to controls.json that breaks this unchanged behaviour and names a scenario of it and the step line that must reject it, or a configured check that fails with it in place.",
				`- fix for property add keeps working: add a wrong implementation to controls.json whose scenario is "Add keeps working" and whose step is the Then step that fails when the behaviour is broken; the wrong implementation must break the kept behaviour` + controlsKeptCheckFix,
				"- sub keeps working (kept) | request: sub | problem: no wrong implementation in controls.json names a scenario of it or a configured check that witnesses it. Add a wrong implementation to controls.json that breaks this unchanged behaviour and names a scenario of it and the step line that must reject it, or a configured check that fails with it in place.",
				`- fix for property sub keeps working: add a wrong implementation to controls.json whose scenario is "Sub keeps working" and whose step is the Then step that fails when the behaviour is broken; the wrong implementation must break the kept behaviour` + controlsKeptCheckFix}, 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f, sh := controlsReal(t, tt.c)
			status, head := f.git("status", "--porcelain", "--ignored"), f.git("rev-parse", "HEAD")
			index := f.git("ls-files", "-s")
			started := 0
			lines, _, err := sh.controlsLines(context.Background(), sh.ready.Intent, mustScenarios(t, tt.c.feature), strings.Split(tt.c.feature, "\n"), sh.ready.Intent.StepFiles(),
				sh.checkedControlProps(mustScenarios(t, tt.c.feature)), 120*time.Second, &started)
			if err != nil {
				t.Fatal(err)
			}
			if strings.Join(lines, "\n") != strings.Join(tt.want, "\n") && !prefixLines(lines, tt.want) {
				t.Fatalf("lines:\n%s\nwant:\n%s", strings.Join(lines, "\n"), strings.Join(tt.want, "\n"))
			}
			if started != tt.runs {
				t.Errorf("%d runs started, want %d", started, tt.runs)
			}
			if strings.Count(f.Stderr.String(), "kogen: wrong-implementation check: run ") != tt.runs ||
				!strings.Contains(f.Stderr.String(), fmt.Sprintf("kogen: wrong-implementation check: run 1 of %d (correct implementation)", 1+len(tt.c.wrong))) ||
				(len(tt.c.wrong) > 0 && tt.runs > 1 && !strings.Contains(f.Stderr.String(), fmt.Sprintf("kogen: wrong-implementation check: run 2 of %d (wrong implementation %q)", 1+len(tt.c.wrong), tt.c.wrong[0].Name))) {
				t.Errorf("progress:\n%s", f.Stderr.String())
			}
			if f.git("status", "--porcelain", "--ignored") != status || f.git("rev-parse", "HEAD") != head || f.git("ls-files", "-s") != index {
				t.Errorf("the checkout changed:\n%s", f.git("status", "--porcelain", "--ignored"))
			}
			if got := f.read("calc.js"); got != controlsCalc("add", "sub") {
				t.Errorf("calc.js = %q", got)
			}
		})
	}
}

// prefixLines reports whether each line of got starts with the line of want at its index (the
// failure messages carry a varying tail).
func prefixLines(got, want []string) bool {
	if len(got) != len(want) {
		return false
	}
	for i := range got {
		if !strings.HasPrefix(got[i], want[i]) {
			return false
		}
	}
	return true
}

func mustScenarios(t *testing.T, feature string) []project.Scenario {
	t.Helper()
	scenarios, err := project.ParseGherkin(feature)
	if err != nil {
		t.Fatal(err)
	}
	return scenarios
}

func TestWrongImplementationCaps(t *testing.T) {
	exact := "Then is-even: add of 2 and 3 is 5"
	candidate := controlsCandidate{feature: controlsCalcFeature(exact), steps: controlsExactDef, correct: map[string]string{"calc.js": controlsCalc("add", "sub")}, wrong: controlsWrongs(exact, controlsCalc("sub"))}
	t.Run("Shape refuses a valid over-cap submission before readiness and contract review", func(t *testing.T) {
		many := candidate
		many.wrong = nil
		for i := 0; i < 8; i++ {
			many.wrong = append(many.wrong, controlsWrong{fmt.Sprintf("w%d", i), "Add keeps working", exact, map[string]string{"calc.js": controlsCalc("sub")}})
		}
		f, _ := controlsReal(t, many)
		script := f.read("accept.sh")
		f.write("accept.sh", strings.Replace(script, "echo run >>", `if [ "${KOGEN_ACCEPTANCE_FEATURES##*/}" != check.feature ]; then
  echo run >>`, 1))
		f.write("accept.sh", strings.Replace(f.read("accept.sh"), "\nNODE_PATH=", "\nfi\nNODE_PATH=", 1))
		f.git("add", "accept.sh")
		f.git("commit", "--amend", "--no-edit")
		manifest := project.IntentDir(shpSlug) + "/controls.json"
		files := []any{}
		for _, p := range []string{project.IntentMDPath(shpSlug), project.FeaturePath(shpSlug), "features/steps/is-even__steps.js", manifest} {
			files = append(files, map[string]any{"path": p, "content": f.read(p)})
			if err := os.Remove(filepath.Join(f.Root, p)); err != nil {
				t.Fatal(err)
			}
		}
		f.Prov.seq = []shpStep{shpSubmit("submit-controls", map[string]any{"files": files})}
		status, _ := f.shape("Keep add and sub answering as they do now.")
		want := "- run cap: this candidate needs 9 runs (the correct implementation and 8 wrong ones), above the cap of 8 runs per candidate; nothing was run. Supply at most 7 wrong implementations."
		events := shpNamed(f.events(), "submission_refused")
		if len(events) != 1 || !slices.Equal(events[0]["problems"].([]any), []any{want}) || f.runs() != 0 || len(f.Prov.contractRequests()) != 0 || status == 0 {
			t.Fatalf("status %d, refusals %v, runs %d, contract requests %d", status, events, f.runs(), len(f.Prov.contractRequests()))
		}
	})
	t.Run("the time cap ends the check before the run it would start past the cap", func(t *testing.T) {
		f, sh := controlsReal(t, candidate)
		controlsFakeClock(t, f, sh, 400)
		started := 0
		lines, _, err := sh.controlsLines(context.Background(), sh.ready.Intent, mustScenarios(t, candidate.feature), strings.Split(candidate.feature, "\n"), sh.ready.Intent.StepFiles(),
			sh.checkedControlProps(mustScenarios(t, candidate.feature)), controlsTimeCap, &started)
		if err != nil {
			t.Fatal(err)
		}
		want := "- time cap: the runs exceeded the total time cap of 300 seconds per candidate (3 planned runs; the cap is the larger of 300 seconds and 60 seconds per planned run) after 1 of 3 runs completed; the check stopped. The completed runs took 400 seconds on average. The project's own run is the slow part: the correct implementation's run alone took 400 seconds, more than half of the cap. Make the project's setup or acceptance command faster, or supply fewer wrong implementations."
		if len(lines) != 1 || lines[0] != want || started != 1 {
			t.Fatalf("lines = %q, %d runs started", lines, started)
		}
		if n := strings.Count(f.Stderr.String(), "wrong-implementation check: run "); n != 1 {
			t.Errorf("%d progress lines", n)
		}
	})
	t.Run("more runs than the cap are refused before anything runs", func(t *testing.T) {
		many := candidate
		many.correct = map[string]string{"calc.js": controlsCalc("add", "sub")}
		many.wrong = nil
		for i := 0; i < 8; i++ {
			many.wrong = append(many.wrong, controlsWrong{fmt.Sprintf("w%d", i), "Add keeps working", exact, map[string]string{"calc.js": controlsCalc("sub")}})
		}
		f, sh := controlsReal(t, many)
		started := 0
		lines, _, err := sh.controlsLines(context.Background(), sh.ready.Intent, mustScenarios(t, many.feature), strings.Split(many.feature, "\n"), sh.ready.Intent.StepFiles(),
			sh.checkedControlProps(mustScenarios(t, many.feature)), time.Minute, &started)
		want := "- run cap: this candidate needs 9 runs (the correct implementation and 8 wrong ones), above the cap of 8 runs per candidate; nothing was run. Supply at most 7 wrong implementations."
		if err != nil || len(lines) != 1 || lines[0] != want || started != 0 || strings.Contains(f.Stderr.String(), "wrong-implementation check") {
			t.Fatalf("lines = %q, %d runs started, err %v", lines, started, err)
		}
	})
}

// controlsWitnessProbe wraps the fake acceptance runner so that each run keeps the feature
// selector it was given and its Cucumber report.
func controlsWitnessProbe(f *shpFx, sh *shaping) {
	sh.cfg.Acceptance.Run = fmt.Sprintf("echo \"$KOGEN_ACCEPTANCE_FEATURES\" >> '%[1]s/selectors'; sh accept.sh; s=$?; n=$(wc -l < '%[1]s/selectors' | tr -d ' '); cp \"$KOGEN_ACCEPTANCE_REPORT\" '%[1]s/report-'$n'.ndjson' 2>/dev/null; exit $s", f.Aux)
}

// controlsExecuted are the names of the scenarios each run started, from the kept reports.
func controlsExecuted(t *testing.T, f *shpFx) [][]string {
	t.Helper()
	var out [][]string
	for n := 1; ; n++ {
		raw, err := os.ReadFile(filepath.Join(f.Aux, fmt.Sprintf("report-%d.ndjson", n)))
		if err != nil {
			return out
		}
		names := map[string]string{}
		started := []string{}
		for _, line := range strings.Split(string(raw), "\n") {
			var m struct {
				Pickle   *struct{ ID, Name string }
				TestCase *struct{ ID, PickleID string }
				Started  *struct{ TestCaseID string }
			}
			m.Started = nil
			var doc map[string]json.RawMessage
			if json.Unmarshal([]byte(line), &doc) != nil {
				continue
			}
			json.Unmarshal(doc["pickle"], &m.Pickle)
			json.Unmarshal(doc["testCase"], &m.TestCase)
			json.Unmarshal(doc["testCaseStarted"], &m.Started)
			switch {
			case m.Pickle != nil:
				names["pickle:"+m.Pickle.ID] = m.Pickle.Name
			case m.TestCase != nil:
				names["case:"+m.TestCase.ID] = names["pickle:"+m.TestCase.PickleID]
			case m.Started != nil:
				started = append(started, names["case:"+m.Started.TestCaseID])
			}
		}
		out = append(out, started)
	}
}

func TestWrongImplementationRunsOnlyWitnesses(t *testing.T) {
	exact, subStep := "Then is-even: add of 2 and 3 is 5", "Then is-even: sub of 5 and 3 is 2"
	correct := map[string]string{"calc.js": controlsCalc("add", "sub")}
	t.Run("the whole feature once, then each witness", func(t *testing.T) {
		f, sh := controlsReal(t, controlsCandidate{feature: controlsCalcFeature(exact), steps: controlsExactDef, correct: correct, wrong: controlsWrongs(exact, controlsCalc("sub"))})
		controlsWitnessProbe(f, sh)
		confirmed, err := sh.wrongImplementationCheck(context.Background(), "h1")
		if err != nil || !confirmed.empty() {
			t.Fatalf("confirmed = %+v, err %v", confirmed, err)
		}
		want := [][]string{{"Add keeps working", "Sub keeps working"}, {"Add keeps working"}, {"Sub keeps working"}}
		if got := controlsExecuted(t, f); fmt.Sprint(got) != fmt.Sprint(want) {
			t.Fatalf("executed %v, want %v", got, want)
		}
		selectors, _ := os.ReadFile(filepath.Join(f.Aux, "selectors"))
		feature := project.FeaturePath(shpSlug)
		if got, want := string(selectors), feature+"\n"+feature+":2\n"+feature+":4\n"; got != want {
			t.Fatalf("selectors %q, want %q", got, want)
		}
	})
	t.Run("every example of an outline", func(t *testing.T) {
		feature := "Feature: Calc\n  Scenario: Add keeps working\n    " + exact + "\n  Scenario Outline: Sub keeps working\n    Then is-even: sub of <a> and <b> is <c>\n    Examples:\n      | a | b | c |\n      | 5 | 3 | 2 |\n      | 9 | 4 | 5 |\n"
		f, sh := controlsReal(t, controlsCandidate{feature: feature, steps: controlsExactDef, correct: correct, wrong: []controlsWrong{
			{"add removed", "Add keeps working", exact, map[string]string{"calc.js": controlsCalc("sub")}},
			{"sub removed", "Sub keeps working", "Then is-even: sub of <a> and <b> is <c>", map[string]string{"calc.js": controlsCalc("add")}}}})
		controlsWitnessProbe(f, sh)
		confirmed, err := sh.wrongImplementationCheck(context.Background(), "h1")
		if err != nil || !confirmed.empty() {
			t.Fatalf("confirmed = %+v, err %v", confirmed, err)
		}
		want := [][]string{{"Add keeps working", "Sub keeps working", "Sub keeps working"}, {"Add keeps working"}, {"Sub keeps working", "Sub keeps working"}}
		if got := controlsExecuted(t, f); fmt.Sprint(got) != fmt.Sprint(want) {
			t.Fatalf("executed %v, want %v", got, want)
		}
	})
	t.Run("a wrong witness that does not fail its target step is refused", func(t *testing.T) {
		loose := "Then is-even: add of 2 and 3 gives an answer"
		f, sh := controlsReal(t, controlsCandidate{feature: controlsCalcFeature(loose), steps: controlsExactDef + controlsLooseDef, correct: correct, wrong: controlsWrongs(loose, controlsCalc("sub"))})
		controlsWitnessProbe(f, sh)
		confirmed, err := sh.wrongImplementationCheck(context.Background(), "h1")
		want := `- add keeps working (kept) | request: add | problem: wrong implementation "add removed" passes scenario "Add keeps working"`
		if err != nil || len(confirmed.wrong) != 1 || confirmed.wrong[0] != want {
			t.Fatalf("confirmed = %+v, err %v", confirmed, err)
		}
	})
	t.Run("a wrong implementation that also breaks another property is not refused for it", func(t *testing.T) {
		f, sh := controlsReal(t, controlsCandidate{feature: controlsCalcFeature(exact), steps: controlsExactDef, correct: correct, wrong: controlsWrongs(exact, "exports.calc = () => undefined;\n")})
		confirmed, err := sh.wrongImplementationCheck(context.Background(), "h1")
		if err != nil || !confirmed.empty() {
			t.Fatalf("confirmed = %+v, err %v", confirmed, err)
		}
		_ = f
	})
	t.Run("the event records the evidence of each control", func(t *testing.T) {
		loose := "Then is-even: add of 2 and 3 gives an answer"
		f, sh := controlsReal(t, controlsCandidate{feature: controlsCalcFeature(loose), steps: controlsExactDef + controlsLooseDef, correct: correct, wrong: controlsWrongs(loose, controlsCalc("sub"))})
		sh.wrongImplementationCheck(context.Background(), "h1")
		events := shpNamed(f.events(), "wrong_implementation_check")
		if len(events) != 1 {
			t.Fatalf("events = %v", events)
		}
		var got, want any
		got = events[0]["controls"]
		json.Unmarshal([]byte(`[{"name":"add removed","scenario":"Add keeps working","step":"`+loose+`","failed_step":"","assertion":"","location":""},`+
			`{"name":"sub removed","scenario":"Sub keeps working","step":"`+subStep+`","failed_step":"`+subStep+`","assertion":"Expected values to be strictly equal:","location":"features/steps/is-even__steps.js:4:10"}]`), &want)
		if fmt.Sprint(got) != fmt.Sprint(want) {
			t.Fatalf("controls\n%v\nwant\n%v", got, want)
		}
	})
	t.Run("no control is recorded when none ran", func(t *testing.T) {
		f, sh := controlsReal(t, controlsCandidate{feature: controlsCalcFeature(exact), steps: controlsExactDef, correct: map[string]string{"calc.js": controlsCalc("sub")}, wrong: controlsWrongs(exact, controlsCalc("sub"))})
		sh.wrongImplementationCheck(context.Background(), "h1")
		events := shpNamed(f.events(), "wrong_implementation_check")
		if len(events) != 1 || fmt.Sprint(events[0]["controls"]) != "[]" || events[0]["runs"] != float64(1) {
			t.Fatalf("events = %v", events)
		}
	})
}

const deferredProblem = `- controls.json: to defer the controls write exactly {"deferred":"<reason>"} with a reason that is not blank`

func TestDeferredControlsSkipTheControlRuns(t *testing.T) {
	exact := "Then is-even: add of 2 and 3 is 5"
	base := controlsCandidate{feature: controlsCalcFeature(exact), steps: controlsExactDef, correct: map[string]string{"calc.js": controlsCalc("add", "sub")}, wrong: controlsWrongs(exact, controlsCalc("sub"))}
	with := func(raw string) controlsCandidate { c := base; c.raw = raw; return c }
	t.Run("a deferral with a reason passes and records it", func(t *testing.T) {
		f, sh := controlsReal(t, with(`{"deferred":"too large"}`))
		confirmed, err := sh.wrongImplementationCheck(context.Background(), "h1")
		if err != nil || !confirmed.empty() {
			t.Fatalf("confirmed = %+v, err %v", confirmed, err)
		}
		events := shpNamed(f.events(), "wrong_implementation_check")
		if len(events) != 1 || events[0]["controls"] != "deferred" || events[0]["controls_reason"] != "too large" || events[0]["result"] != "deferred" || events[0]["runs"] != float64(0) {
			t.Fatalf("events = %v", events)
		}
		if strings.Contains(f.Stderr.String(), "wrong-implementation check: run") {
			t.Errorf("a control ran:\n%s", f.Stderr.String())
		}
	})
	t.Run("an empty reason is refused", func(t *testing.T) {
		_, sh := controlsReal(t, with(`{"deferred":""}`))
		confirmed, err := sh.wrongImplementationCheck(context.Background(), "h1")
		if err != nil || len(confirmed.wrong) != 1 || confirmed.wrong[0] != deferredProblem {
			t.Fatalf("confirmed = %+v, err %v", confirmed, err)
		}
	})
	t.Run("a placeholder is refused", func(t *testing.T) {
		_, sh := controlsReal(t, with(`{"correct":{"files":{}},"wrong":[]}`))
		confirmed, err := sh.wrongImplementationCheck(context.Background(), "h1")
		if err != nil || len(confirmed.wrong) == 0 || !strings.Contains(confirmed.wrong[0], `"files" must map at least one path`) {
			t.Fatalf("confirmed = %+v, err %v", confirmed, err)
		}
	})
	t.Run("a normal controls.json still runs", func(t *testing.T) {
		f, sh := controlsReal(t, base)
		confirmed, err := sh.wrongImplementationCheck(context.Background(), "h1")
		if err != nil || !confirmed.empty() {
			t.Fatalf("confirmed = %+v, err %v", confirmed, err)
		}
		events := shpNamed(f.events(), "wrong_implementation_check")
		if len(events) != 1 || events[0]["result"] != "clean" || events[0]["runs"] != float64(3) {
			t.Fatalf("events = %v", events)
		}
	})
}

func TestWrongImplementationCheckRecordsAndSkips(t *testing.T) {
	exact := "Then is-even: add of 2 and 3 is 5"
	candidate := controlsCandidate{feature: controlsCalcFeature(exact), steps: controlsExactDef, correct: map[string]string{"calc.js": controlsCalc("add", "sub")}, wrong: controlsWrongs(exact, controlsCalc("sub"))}
	t.Run("a clean check records one event", func(t *testing.T) {
		f, sh := controlsReal(t, candidate)
		confirmed, err := sh.wrongImplementationCheck(context.Background(), "h1")
		if err != nil || !confirmed.empty() {
			t.Fatalf("confirmed = %+v, err %v", confirmed, err)
		}
		events := shpNamed(f.events(), "wrong_implementation_check")
		if len(events) != 1 || events[0]["package"] != "h1" || events[0]["result"] != "clean" || events[0]["runs"] != float64(3) || len(events[0]["problems"].([]any)) != 0 {
			t.Fatalf("events = %v", events)
		}
	})
	t.Run("a missing controls.json is refused with the form", func(t *testing.T) {
		f, sh := controlsReal(t, candidate)
		if err := os.Remove(filepath.Join(f.Root, project.IntentDir(shpSlug), "controls.json")); err != nil {
			t.Fatal(err)
		}
		confirmed, err := sh.wrongImplementationCheck(context.Background(), "h2")
		if err != nil || len(confirmed.wrong) != 1 || !strings.HasPrefix(confirmed.wrong[0], "- controls.json: .kogen/intents/is-even/controls.json does not exist; write it as {") {
			t.Fatalf("confirmed = %+v, err %v", confirmed, err)
		}
		if !strings.HasPrefix(confirmed.wrongHeadline, "Wrong-implementation check: 1 problem(s)") || !strings.Contains(confirmed.wrongHeadline, "at most 8 runs and 300 seconds per candidate") {
			t.Errorf("headline = %s", confirmed.wrongHeadline)
		}
		events := shpNamed(f.events(), "wrong_implementation_check")
		if len(events) != 1 || events[0]["result"] != "refused" || events[0]["runs"] != float64(0) {
			t.Fatalf("events = %v", events)
		}
	})
	t.Run("nothing is read, run or recorded without a checked property", func(t *testing.T) {
		f, sh := controlsReal(t, candidate)
		os.Remove(filepath.Join(f.Root, project.IntentDir(shpSlug), "controls.json"))
		for name, props := range map[string][]propertyReport{
			"no property":    nil,
			"human only":     {{property: "p", request: "add", kind: "new", observable: false, scenarios: []string{"Add keeps working"}}},
			"not requested":  {{property: "p", request: "something else", kind: "new", observable: true, scenarios: []string{"Add keeps working"}}},
			"no scenario":    {{property: "p", request: "add", kind: "new", observable: true, scenarios: []string{"Not declared"}}},
			"blank property": {{property: " ", request: "add", kind: "new", observable: true, scenarios: []string{"Add keeps working"}}},
		} {
			sh.reviewProps = props
			confirmed, err := sh.wrongImplementationCheck(context.Background(), "h3")
			if err != nil || !confirmed.empty() {
				t.Errorf("%s: confirmed = %+v, err %v", name, confirmed, err)
			}
		}
		if events := shpNamed(f.events(), "wrong_implementation_check"); len(events) != 0 || strings.Contains(f.Stderr.String(), "wrong-implementation check") {
			t.Fatalf("events = %v, progress %s", events, f.Stderr.String())
		}
	})
}

func controlsInfraCandidate() controlsCandidate {
	exact := "Then is-even: add of 2 and 3 is 5"
	return controlsCandidate{feature: controlsCalcFeature(exact), steps: controlsExactDef, correct: map[string]string{"calc.js": controlsCalc("add", "sub")}, wrong: controlsWrongs(exact, controlsCalc("sub"))}
}

// controlsInfraStops requires the check to stop with an error, refuse nothing, start one run
// and record no event.
func controlsInfraStops(t *testing.T, f *shpFx, sh *shaping) error {
	t.Helper()
	confirmed, err := sh.wrongImplementationCheck(context.Background(), "h1")
	if err == nil {
		t.Fatalf("no error; confirmed = %+v", confirmed)
	}
	if len(confirmed.wrong) != 0 || strings.Contains(f.Stderr.String(), "no pass is reachable") || strings.Count(f.Stderr.String(), "wrong-implementation check: run ") != 1 {
		t.Fatalf("confirmed = %+v, progress %s", confirmed, f.Stderr.String())
	}
	if events := shpNamed(f.events(), "wrong_implementation_check"); len(events) != 0 {
		t.Fatalf("events = %v", events)
	}
	return err
}

func TestWrongImplementationCheckReturnsAnErrorWhenTheCandidateTreeCannotBeMaterialized(t *testing.T) {
	f, sh := controlsReal(t, controlsInfraCandidate())
	sh.ready.CandidateTree = strings.Repeat("0", 40)
	controlsInfraStops(t, f, sh)
}

func TestWrongImplementationCheckReturnsAnErrorWhenTheKitCannotBeCreated(t *testing.T) {
	if !isolatedTmp(t) {
		return
	}
	f, sh := controlsReal(t, controlsInfraCandidate())
	file := filepath.Join(t.TempDir(), "not-a-directory")
	if err := os.WriteFile(file, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TMPDIR", file)
	controlsInfraStops(t, f, sh)
}

func TestWrongImplementationCheckReturnsAnErrorWhenSetupFails(t *testing.T) {
	f, sh := controlsReal(t, controlsInfraCandidate())
	sh.cfg.Setup = []string{"exit 3"}
	err := controlsInfraStops(t, f, sh)
	if want := `setup command "exit 3" exited with status 3`; !strings.Contains(err.Error(), want) {
		t.Fatalf("err = %v, want %s", err, want)
	}
}

func TestWrongImplementationCheckRefusesAWrongImplementationWhoseSetupFails(t *testing.T) {
	f, sh := controlsReal(t, controlsInfraCandidate())
	// Only the "add removed" calc.js lacks the add case, so only its setup fails.
	setup := `grep -q "'add'" calc.js || { echo "fetching idna 7.1.0"; echo "could not resolve idna 7.1.0"; exit 1; }`
	sh.cfg.Setup = []string{setup}
	confirmed, err := sh.wrongImplementationCheck(context.Background(), "h1")
	if err != nil {
		t.Fatalf("err = %v", err)
	}
	want := fmt.Sprintf(`- controls.json: wrong implementation "add removed" could not be set up: setup command %q exited with status 1 (fetching idna 7.1.0 / could not resolve idna 7.1.0); choose a wrong implementation that installs and runs, so the acceptance itself rejects it`, setup)
	if len(confirmed.wrong) != 1 || confirmed.wrong[0] != want {
		t.Fatalf("wrong = %q, want %q", confirmed.wrong, want)
	}
	if strings.Contains(f.Stderr.String(), "internal_error") || strings.Count(f.Stderr.String(), "wrong-implementation check: run ") != 2 {
		t.Fatalf("progress %s", f.Stderr.String())
	}
	events := shpNamed(f.events(), "wrong_implementation_check")
	if len(events) != 1 || events[0]["result"] != "refused" {
		t.Fatalf("events = %v", events)
	}
}

func TestControlsSetupLineQuotesTheLastLinesOfOutput(t *testing.T) {
	impl := `wrong implementation "w"`
	got := controlsSetupLine(impl, &controlsSetupError{command: "mix deps.get", status: 1, output: "a\n\nb\nc\nd\ne\nf\n"})
	want := `- controls.json: wrong implementation "w" could not be set up: setup command "mix deps.get" exited with status 1 (b / c / d / e / f); choose a wrong implementation that installs and runs, so the acceptance itself rejects it`
	if got != want {
		t.Fatalf("got %q\nwant %q", got, want)
	}
	if got := controlsSetupLine(impl, &controlsSetupError{command: "x", status: 2}); strings.Contains(got, "(") {
		t.Fatalf("no output quoted: %q", got)
	}
	got = controlsSetupLine(impl, &controlsSetupError{command: "x", status: 2, output: strings.Repeat("é", 1000)})
	if !strings.Contains(got, "(...é") || !utf8.ValidString(got) {
		t.Fatalf("long output not cut on a rune boundary: %q", got)
	}
}

func TestContractCheckClearsReviewPropertiesWhenItReturnsEarly(t *testing.T) {
	f, sh := controlsReal(t, controlsInfraCandidate())
	if err := os.Remove(filepath.Join(f.Root, project.IntentMDPath(shpSlug))); err != nil {
		t.Fatal(err)
	}
	if len(sh.reviewProps) == 0 {
		t.Fatal("no review properties to clear")
	}
	if _, err := sh.contractCheck(context.Background(), "h1", ""); err == nil {
		t.Fatal("contractCheck did not fail")
	}
	if sh.reviewProps != nil {
		t.Fatalf("reviewProps = %v", sh.reviewProps)
	}
	confirmed, err := sh.wrongImplementationCheck(context.Background(), "h1")
	if err != nil || !confirmed.empty() {
		t.Fatalf("confirmed = %+v, err %v", confirmed, err)
	}
	if events := shpNamed(f.events(), "wrong_implementation_check"); len(events) != 0 || strings.Contains(f.Stderr.String(), "wrong-implementation check") {
		t.Fatalf("events = %v, progress %s", events, f.Stderr.String())
	}
}

func TestControlsBuildDiagnosticReasons(t *testing.T) {
	scenarios, feature := controlsParseFixture(t)
	message := "go build -o /x/driver ./features/steps/s__driver/main.go:\n# github.com/KogenAI/kogen-review/review\nreview/independent.go:771:6: undefined: required"
	formatted := "go build -o /x/driver ./features/steps/s__driver/main.go: | review/independent.go:771:6: undefined: required | # github.com/KogenAI/kogen-review/review"
	c := controlsFailed(4, "Error", message, "")
	run := controlsRunResult{complete: true, cases: map[int]*controlsCase{scenarios[0].Line: c}}
	props := []controlsProp{{report: propertyReport{property: "add", kind: "kept", request: "add"}, scenarios: []int{0}}}
	lines := controlsUnreachable(props, scenarios, feature, run)
	want := `- add (kept) | request: add | problem: no pass is reachable: with the correct implementation in place, scenario "Add keeps working" fails at "And is-even: sub of 5 and 3 is 2": ` + formatted
	if len(lines) != 1 || lines[0] != want {
		t.Errorf("unreachable = %q, want %q", lines, want)
	}
	_, reason := controlsJudge(controlsImpl{name: "broken", step: "And is-even: sub of 5 and 3 is 2"}, scenarios[0], c, []int{4}, feature, run, nil)
	want = `wrong implementation "broken" fails scenario "Add keeps working" without an assertion: Error: ` + formatted
	if reason != want {
		t.Errorf("wrong = %q, want %q", reason, want)
	}
}

func TestControlsFailureEvidencePreservesFirstLine(t *testing.T) {
	scenarios, feature := controlsParseFixture(t)
	w := controlsImpl{name: "broken", scenario: "Add keeps working", step: "And is-even: sub of 5 and 3 is 2"}
	for _, tt := range []struct{ message, want string }{
		{"expected true", "expected true"},
		{"go build -o /x/driver ./features/steps/s__driver/main.go:\n# github.com/KogenAI/kogen-review/review\nreview/independent.go:771:6: undefined: required", "go build -o /x/driver ./features/steps/s__driver/main.go:"},
	} {
		c := controlsFailed(4, "AssertionError", tt.message, "")
		run := controlsRunResult{complete: true, cases: map[int]*controlsCase{scenarios[0].Line: c}}
		if got := controlsEvidenceOf(w, scenarios, feature, run, nil).Assertion; got != tt.want {
			t.Errorf("assertion = %q, want %q", got, tt.want)
		}
		if got := controlsUnreachable([]controlsProp{{report: propertyReport{property: "add", kind: "kept", request: "add"}, scenarios: []int{0}}}, scenarios, feature, run); len(got) != 1 || !strings.HasSuffix(got[0], controlsFailureMessage(tt.message)) {
			t.Errorf("unreachable = %q", got)
		}
	}
}

// ---- patch overlays for large files ----

// controlsBigFile is a 60 KB file whose first line is the one the feature's implementation changes.
func controlsBigFile(offset int) string {
	var b strings.Builder
	fmt.Fprintf(&b, "exports.offset = %d;\n", offset)
	for i := 0; b.Len() < 60000; i++ {
		fmt.Fprintf(&b, "// padding line %05d of a large existing file\n", i)
	}
	return b.String()
}

func controlsOffsetPatch(path string, from, to int) string {
	return fmt.Sprintf("--- a/%[1]s\n+++ b/%[1]s\n@@ -1,3 +1,3 @@\n-exports.offset = %d;\n+exports.offset = %d;\n // padding line 00000 of a large existing file\n // padding line 00001 of a large existing file\n", path, from, to)
}

// controlsLargeCandidate is an Intent whose correct implementation changes one line in each of two
// 60 KB files; calc adds the offsets to every answer.
func controlsLargeCandidate(t *testing.T, correct, wrongAdd, wrongSub any) (controlsCandidate, string) {
	t.Helper()
	const exact = "Then is-even: add of 2 and 3 is 5"
	doc := map[string]any{
		"correct": map[string]any{"files": correct},
		"wrong": []any{
			map[string]any{"name": "add removed", "scenario": "Add keeps working", "step": exact, "files": wrongAdd},
			map[string]any{"name": "sub removed", "scenario": "Sub keeps working", "step": "Then is-even: sub of 5 and 3 is 2", "files": wrongSub},
		},
	}
	raw, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	return controlsCandidate{
		feature: controlsCalcFeature(exact), steps: controlsExactDef, raw: string(raw),
		base: map[string]string{"big_a.js": controlsBigFile(1), "big_b.js": controlsBigFile(1),
			"calc.js": "const a = require('./big_a'), b = require('./big_b');\nexports.calc = (op, x, y) => {\n  if (op === 'add') return x + y + a.offset + b.offset;\n  if (op === 'sub') return x - y + a.offset + b.offset;\n};\n"},
	}, exact
}

func controlsLargeLines(t *testing.T, c controlsCandidate) []string {
	t.Helper()
	_, sh := controlsReal(t, c)
	started := 0
	lines, _, err := sh.controlsLines(context.Background(), sh.ready.Intent, mustScenarios(t, c.feature), strings.Split(c.feature, "\n"), sh.ready.Intent.StepFiles(),
		sh.checkedControlProps(mustScenarios(t, c.feature)), 120*time.Second, &started)
	if err != nil {
		t.Fatal(err)
	}
	return lines
}

func TestControlsPatchOverlaysForLargeFiles(t *testing.T) {
	pa, pb := controlsOffsetPatch("big_a.js", 1, 0), controlsOffsetPatch("big_b.js", 1, 0)
	patch := func(p string) map[string]any { return map[string]any{"patch": p} }
	t.Run("whole-file replacements of large files are over the limit", func(t *testing.T) {
		c, _ := controlsLargeCandidate(t, map[string]string{"big_a.js": controlsBigFile(0), "big_b.js": controlsBigFile(0)},
			map[string]string{"big_a.js": controlsBigFile(7)}, map[string]string{"big_a.js": controlsBigFile(7)})
		lines := controlsLargeLines(t, c)
		if len(lines) == 0 || !strings.Contains(lines[0], "the correct implementation: it has more than 8 files or 65536 bytes") {
			t.Fatalf("lines = %q", lines)
		}
	})
	t.Run("patches are applied and a wrong patch rejects", func(t *testing.T) {
		c, _ := controlsLargeCandidate(t, map[string]any{"big_a.js": patch(pa), "big_b.js": patch(pb)},
			map[string]any{"big_a.js": patch(controlsOffsetPatch("big_a.js", 0, 7))}, map[string]any{"big_b.js": patch(controlsOffsetPatch("big_b.js", 0, 7))})
		lines := controlsLargeLines(t, c)
		if len(lines) != 0 {
			t.Fatalf("lines = %q", lines)
		}
	})
	t.Run("a patch that does not apply names the file", func(t *testing.T) {
		c, _ := controlsLargeCandidate(t, map[string]any{"big_a.js": patch(pa), "big_b.js": patch(controlsOffsetPatch("big_b.js", 5, 0))},
			map[string]any{"big_a.js": patch(controlsOffsetPatch("big_a.js", 0, 7))}, map[string]any{"big_a.js": patch(controlsOffsetPatch("big_a.js", 0, 7))})
		lines := controlsLargeLines(t, c)
		if len(lines) != 1 || !strings.HasPrefix(lines[0], "- controls.json: the correct implementation: big_b.js: the patch does not apply to the candidate tree") {
			t.Fatalf("lines = %q", lines)
		}
	})
	t.Run("a patch that names another file is refused", func(t *testing.T) {
		c, _ := controlsLargeCandidate(t, map[string]any{"big_a.js": patch(controlsOffsetPatch("big_b.js", 1, 0))},
			map[string]any{"big_a.js": patch(pa)}, map[string]any{"big_a.js": patch(pa)})
		lines := controlsLargeLines(t, c)
		if len(lines) != 1 || !strings.HasPrefix(lines[0], "- controls.json: the correct implementation: big_a.js: the patch does not apply to the candidate tree") {
			t.Fatalf("lines = %q", lines)
		}
	})
}

func TestControlsProblemsJoinARefusalWithFindings(t *testing.T) {
	exact := "Then is-even: add of 2 and 3 is 5"
	candidate := controlsCandidate{feature: controlsCalcFeature(exact), steps: controlsExactDef, correct: map[string]string{"calc.js": controlsCalc("add", "sub")}, wrong: controlsWrongs(exact, controlsCalc("sub"))}
	finding := contractConfirmed{contradictions: []string{"- finding"}, fixes: []string{"- fix"}}
	controls := func(f *shpFx) string { return filepath.Join(f.Root, project.IntentDir(shpSlug), "controls.json") }
	t.Run("a missing controls.json follows the findings under the wrong-implementation headline", func(t *testing.T) {
		f, sh := controlsReal(t, candidate)
		os.Remove(controls(f))
		got, err := sh.withControlsProblems(finding)
		if err != nil || len(got.wrong) != 1 || !strings.HasPrefix(got.wrong[0], "- controls.json: .kogen/intents/is-even/controls.json does not exist; write it as {") {
			t.Fatalf("got = %+v, err %v", got, err)
		}
		if lines := got.all(); len(lines) != 3 || lines[0] != "- finding" || lines[1] != "- fix" || lines[2] != got.wrong[0] {
			t.Errorf("all = %q", lines)
		}
		if !strings.HasPrefix(got.wrongHeadline, "Wrong-implementation check: 1 problem(s)") {
			t.Errorf("headline = %s", got.wrongHeadline)
		}
		if runs := controlsExecuted(t, f); len(runs) != 0 {
			t.Errorf("runs = %v", runs)
		}
	})
	t.Run("a controls.json that violates the schema is listed", func(t *testing.T) {
		f, sh := controlsReal(t, candidate)
		if err := os.WriteFile(controls(f), controlsJSON(`{"files":{"calc.js":"x"}}`, `[{"name":"w","scenario":"No such scenario","step":"Then x","files":{"calc.js":"y"}}]`), 0o644); err != nil {
			t.Fatal(err)
		}
		got, err := sh.withControlsProblems(finding)
		if err != nil || len(got.wrong) == 0 || !strings.HasPrefix(got.wrong[0], "- controls.json: ") {
			t.Fatalf("got = %+v, err %v", got, err)
		}
	})
	t.Run("a valid or deferred controls.json, no counted property and a clean review add nothing", func(t *testing.T) {
		f, sh := controlsReal(t, candidate)
		if got, err := sh.withControlsProblems(finding); err != nil || len(got.wrong) != 0 {
			t.Errorf("valid: got = %+v, err %v", got, err)
		}
		if err := os.WriteFile(controls(f), []byte(`{"deferred":"too large"}`), 0o644); err != nil {
			t.Fatal(err)
		}
		if got, err := sh.withControlsProblems(finding); err != nil || len(got.wrong) != 0 {
			t.Errorf("deferred: got = %+v, err %v", got, err)
		}
		os.Remove(controls(f))
		if got, err := sh.withControlsProblems(contractConfirmed{}); err != nil || !got.empty() {
			t.Errorf("clean: got = %+v, err %v", got, err)
		}
		sh.reviewProps = nil
		if got, err := sh.withControlsProblems(finding); err != nil || len(got.wrong) != 0 {
			t.Errorf("no property: got = %+v, err %v", got, err)
		}
	})
}

func TestControlsInapplicablePatchShowsFailedHunk(t *testing.T) {
	patch := func(p string) map[string]any { return map[string]any{"patch": p} }
	twenty := ""
	for _, w := range strings.Fields("apple birch cedar dune elm fern grove heath iris juniper kelp larch maple nettle oak pine quince reed spruce thistle") {
		twenty += w + "\n"
	}
	bad := "--- a/notes.txt\n+++ b/notes.txt\n@@ -1,3 +1,3 @@\n apple\n-birch\n+BIRCH\n cedar\n@@ -10,5 +10,5 @@\n juniper\n kelp\n DIFFERENT\n-maple\n+MAPLE\n nettle\n"
	run := func(t *testing.T, base map[string]string, correct, wrongAdd any) []string {
		c, _ := controlsLargeCandidate(t, correct, wrongAdd, map[string]any{"big_b.js": patch(controlsOffsetPatch("big_b.js", 0, 7))})
		for k, v := range base {
			c.base[k] = v
		}
		return controlsLargeLines(t, c)
	}
	ok := map[string]any{"big_a.js": patch(controlsOffsetPatch("big_a.js", 1, 0)), "big_b.js": patch(controlsOffsetPatch("big_b.js", 1, 0))}
	addWrong := map[string]any{"big_a.js": patch(controlsOffsetPatch("big_a.js", 0, 7))}
	with := func(m map[string]any, k string, v any) map[string]any {
		n := map[string]any{}
		for a, b := range m {
			n[a] = b
		}
		n[k] = v
		return n
	}
	t.Run("the correct implementation shows the reported hunk and eight lines", func(t *testing.T) {
		lines := run(t, map[string]string{"notes.txt": twenty}, with(ok, "notes.txt", patch(bad)), addWrong)
		want := "- controls.json: the correct implementation: notes.txt: the patch does not apply to the candidate tree: error: patch failed: notes.txt:10: @@ -10,5 +10,5 @@: notes.txt from line 10 is: [10] juniper [11] kelp [12] larch [13] maple [14] nettle [15] oak [16] pine [17] quince"
		if len(lines) != 1 || lines[0] != want {
			t.Fatalf("lines = %q", lines)
		}
	})
	t.Run("a wrong implementation keeps its wording and sees the correct tree", func(t *testing.T) {
		good := "--- a/notes.txt\n+++ b/notes.txt\n@@ -1,3 +1,3 @@\n apple\n-birch\n+BIRCH\n cedar\n"
		lines := run(t, map[string]string{"notes.txt": twenty}, with(ok, "notes.txt", patch(good)), with(addWrong, "notes.txt", patch("--- a/notes.txt\n+++ b/notes.txt\n@@ -1,3 +1,3 @@\n apple\n-birch\n+X\n cedar\n")))
		want := "- controls.json: wrong implementation \"add removed\": notes.txt: the patch does not apply to the candidate tree with the correct implementation applied: error: patch failed: notes.txt:1: @@ -1,3 +1,3 @@: notes.txt from line 1 is: [1] apple [2] BIRCH [3] cedar [4] dune [5] elm [6] fern [7] grove [8] heath"
		if len(lines) != 1 || lines[0] != want {
			t.Fatalf("lines = %q", lines)
		}
	})
	t.Run("a missing file is named and a short file is not padded", func(t *testing.T) {
		miss := "--- a/missing.txt\n+++ b/missing.txt\n@@ -2,3 +2,3 @@\n birch\n-cedar\n+CEDAR\n dune\n"
		lines := run(t, nil, with(ok, "missing.txt", patch(miss)), addWrong)
		if len(lines) != 1 || !strings.HasSuffix(lines[0], "error: missing.txt: No such file or directory: @@ -2,3 +2,3 @@: missing.txt does not exist in the candidate tree") {
			t.Fatalf("lines = %q", lines)
		}
		short := "--- a/short.txt\n+++ b/short.txt\n@@ -3,3 +3,3 @@\n cedar\n DIFFERENT\n-elm\n+ELM\n"
		lines = run(t, map[string]string{"short.txt": "apple\nbirch\ncedar\ndune\nelm\n"}, with(ok, "short.txt", patch(short)), addWrong)
		if len(lines) != 1 || !strings.HasSuffix(lines[0], "@@ -3,3 +3,3 @@: short.txt from line 3 is: [3] cedar [4] dune [5] elm") {
			t.Fatalf("lines = %q", lines)
		}
	})
	t.Run("a patch with no change to its file names no failed hunk", func(t *testing.T) {
		other := "--- a/other.txt\n+++ b/other.txt\n@@ -3,3 +3,3 @@\n cedar\n-dune\n+DUNE\n elm\n"
		lines := run(t, map[string]string{"notes.txt": twenty}, with(ok, "notes.txt", patch(other)), addWrong)
		want := "- controls.json: the correct implementation: notes.txt: the patch does not apply to the candidate tree: the patch has no change to that file"
		if len(lines) != 1 || lines[0] != want {
			t.Fatalf("lines = %q", lines)
		}
	})
	t.Run("a patch without a hunk header adds nothing", func(t *testing.T) {
		if got := controlsFailedHunk(t.TempDir(), "notes.txt", "garbage\n", "error: x"); got != "" {
			t.Fatalf("got %q", got)
		}
	})
}

// A patch whose hunk header counts are one too small applies with git apply --recount; a patch
// whose context line does not match the tree is still refused with the failed-hunk display.
func TestControlsPatchWithWrongHunkCountsApplies(t *testing.T) {
	patch := func(p string) map[string]any { return map[string]any{"patch": p} }
	twenty := ""
	for _, w := range strings.Fields("apple birch cedar dune elm fern grove heath iris juniper kelp larch maple nettle oak pine quince reed spruce thistle") {
		twenty += w + "\n"
	}
	miscounted := "--- a/notes.txt\n+++ b/notes.txt\n@@ -1,2 +1,2 @@\n apple\n-birch\n+BIRCH\n cedar\n"
	changed := "--- a/notes.txt\n+++ b/notes.txt\n@@ -1,3 +1,3 @@\n apple\n-birch\n+BIRCH\n CEDAR\n"
	ok := map[string]any{"big_a.js": patch(controlsOffsetPatch("big_a.js", 1, 0)), "big_b.js": patch(controlsOffsetPatch("big_b.js", 1, 0))}
	addWrong := map[string]any{"big_a.js": patch(controlsOffsetPatch("big_a.js", 0, 7))}
	run := func(p string) []string {
		correct := map[string]any{"notes.txt": patch(p)}
		for k, v := range ok {
			correct[k] = v
		}
		c, _ := controlsLargeCandidate(t, correct, addWrong, map[string]any{"big_b.js": patch(controlsOffsetPatch("big_b.js", 0, 7))})
		c.base["notes.txt"] = twenty
		return controlsLargeLines(t, c)
	}
	t.Run("hunk counts one too small apply", func(t *testing.T) {
		if lines := run(miscounted); len(lines) != 0 {
			t.Fatalf("lines = %q", lines)
		}
	})
	t.Run("a changed context line is still refused with the failed hunk", func(t *testing.T) {
		want := "- controls.json: the correct implementation: notes.txt: the patch does not apply to the candidate tree: error: patch failed: notes.txt:1: @@ -1,3 +1,3 @@: notes.txt from line 1 is: [1] apple [2] birch [3] cedar [4] dune [5] elm [6] fern [7] grove [8] heath"
		if lines := run(changed); len(lines) != 1 || lines[0] != want {
			t.Fatalf("lines = %q", lines)
		}
	})
}

// ---- a scenario field that repeats the Gherkin keyword ----

func TestParseControlsScenarioKeyword(t *testing.T) {
	const text = "Feature: Calc\n  Scenario: Add keeps working\n    Then k: add\n  Scenario Outline: Mul <a> times <b>\n    Then k: mul <a>\n    Examples:\n      | a | b |\n      | 2 | 3 |\n      | 3 | 3 |\n  Scenario: Scenario: odd\n    Then k: odd\n  Scenario: odd\n    Then k: odd\n"
	scenarios, err := project.ParseGherkin(text)
	if err != nil {
		t.Fatal(err)
	}
	feature := strings.Split(text, "\n")
	rules := controlsRules{steps: "features/steps"}
	tests := []struct {
		field, step string
		scenario    string
		witness     []int
		problem     string
	}{
		{"Add keeps working", "Then k: add", "Add keeps working", []int{0}, ""},
		{"Scenario: Add keeps working", "Then k: add", "Add keeps working", []int{0}, ""},
		{"Scenario:   Add keeps working", "Then k: add", "Add keeps working", []int{0}, ""},
		{"Mul <a> times <b>", "Then k: mul <a>", "Mul <a> times <b>", []int{1, 2}, ""},
		{"Scenario Outline: Mul <a> times <b>", "Then k: mul <a>", "Mul <a> times <b>", []int{1, 2}, ""},
		{"Scenario Template: Mul <a> times <b>", "Then k: mul <a>", "Mul <a> times <b>", []int{1, 2}, ""},
		{"Scenario: odd", "Then k: odd", "Scenario: odd", []int{3}, ""},
		{"odd", "Then k: odd", "odd", []int{4}, ""},
		{"Scenario: Scenario: odd", "Then k: odd", "Scenario: odd", []int{3}, ""},
		{"Missing", "Then k: add", "", nil, `scenario "Missing" is not a scenario of acceptance.feature`},
		{"Scenario: Missing", "Then k: add", "", nil, `scenario "Scenario: Missing" is not a scenario of acceptance.feature`},
		{"Scenario: Scenario: Add keeps working", "Then k: add", "", nil, `scenario "Scenario: Scenario: Add keeps working" is not a scenario of acceptance.feature`},
		{"Scenario:Add keeps working", "Then k: add", "", nil, `scenario "Scenario:Add keeps working" is not a scenario of acceptance.feature`},
	}
	for _, tt := range tests {
		t.Run(tt.field, func(t *testing.T) {
			raw := controlsJSON(`{"c.js":"y"}`, fmt.Sprintf(`{"name":"n1","scenario":%q,"step":%q,"files":{"c.js":"x"}}`, tt.field, tt.step))
			cf, got := parseControls(raw, scenarios, feature, rules)
			if tt.problem != "" {
				want := `- controls.json: wrong implementation "n1": ` + tt.problem
				if cf != nil || len(got) != 1 || got[0] != want {
					t.Fatalf("controls %+v, problems %q, want %q", cf, got, want)
				}
				return
			}
			if len(got) != 0 || cf == nil || len(cf.wrong) != 1 {
				t.Fatalf("controls %+v, problems %q", cf, got)
			}
			if cf.wrong[0].scenario != tt.scenario {
				t.Fatalf("scenario = %q, want %q", cf.wrong[0].scenario, tt.scenario)
			}
			if w := controlsWitness(scenarios, cf.wrong[0], feature); !slices.Equal(w, tt.witness) {
				t.Fatalf("witness = %v, want %v", w, tt.witness)
			}
		})
	}
}

func TestControlsUnnamedFix(t *testing.T) {
	parallel(t)
	scenarios := mustScenarios(t, "Feature: F\n  Scenario: A\n    Then s: a\n  Scenario: B\n    Then s: b\n  Scenario: C\n    Then s: c\n  Scenario: D\n    Then s: d\n  Scenario: E\n    Then s: e\n")
	const step = "whose step is the Then step that fails when the behaviour is broken"
	tests := []struct {
		name, kind string
		declared   []int
		want       string
	}{
		{"one", "new", []int{0}, `- fix for property p: add a wrong implementation to controls.json whose scenario is "A" and ` + step},
		{"one kept", "kept", []int{1}, `- fix for property p: add a wrong implementation to controls.json whose scenario is "B" and ` + step + "; the wrong implementation must break the kept behaviour" + controlsKeptCheckFix},
		{"two", "new", []int{0, 1}, `- fix for property p: add a wrong implementation to controls.json whose scenario is one of "A" and "B" and ` + step},
		{"three", "new", []int{0, 1, 2}, `- fix for property p: add a wrong implementation to controls.json whose scenario is one of "A", "B" and "C" and ` + step},
		{"five", "kept", []int{0, 1, 2, 3, 4}, `- fix for property p: add a wrong implementation to controls.json whose scenario is one of "A", "B", "C" and 2 more and ` + step + "; the wrong implementation must break the kept behaviour" + controlsKeptCheckFix},
		{"none", "kept", nil, "- fix for property p: add a scenario for it to acceptance.feature, then add a wrong implementation to controls.json whose scenario is that scenario and " + step + controlsKeptCheckFix},
		{"none new", "new", nil, "- fix for property p: add a scenario for it to acceptance.feature, then add a wrong implementation to controls.json whose scenario is that scenario and " + step},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := controlsProp{report: propertyReport{property: "p", kind: tt.kind, request: "p"}, scenarios: tt.declared}
			if got := controlsUnnamedFix(p, scenarios); got != tt.want {
				t.Errorf("fix = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestRequiredControlsWithoutCountedProperties(t *testing.T) {
	exact := "Then is-even: add of 2 and 3 is 5"
	base := controlsCandidate{feature: controlsCalcFeature(exact), steps: controlsExactDef, correct: map[string]string{"calc.js": controlsCalc("add", "sub")}, wrong: controlsWrongs(exact, controlsCalc("sub"))}
	t.Run("required deferral is refused", func(t *testing.T) {
		c := base
		c.raw = `{"deferred":"too large"}`
		f, sh := controlsReal(t, c)
		sh.reviewProps = nil
		sh.requiredControls = []requiredControl{{}}
		result, err := sh.wrongImplementationCheck(context.Background(), "h")
		if err != nil || !strings.Contains(strings.Join(result.wrong, " "), "required executable controls") {
			t.Fatalf("result %+v: %v", result, err)
		}
		events := shpNamed(f.events(), "wrong_implementation_check")
		if len(events) != 1 || events[0]["runs"] != float64(0) {
			t.Fatalf("events %v", events)
		}
	})
	t.Run("unnamed requirement refuses an empty wrong set", func(t *testing.T) {
		c := base
		c.wrong = nil
		_, sh := controlsReal(t, c)
		sh.reviewProps = nil
		sh.requiredControls = []requiredControl{{}}
		result, err := sh.wrongImplementationCheck(context.Background(), "h")
		if err != nil || result.empty() {
			t.Fatalf("empty wrong set accepted: %+v: %v", result, err)
		}
	})
	t.Run("unnamed requirement accepts qualified witnesses", func(t *testing.T) {
		_, sh := controlsReal(t, base)
		sh.reviewProps = nil
		sh.requiredControls = []requiredControl{{}}
		result, err := sh.wrongImplementationCheck(context.Background(), "h")
		if err != nil || !result.empty() {
			t.Fatalf("result %+v: %v", result, err)
		}
	})
	t.Run("no obligation left after ungrounded ones are dropped", func(t *testing.T) {
		c := base
		c.raw = `{"deferred":"too large"}`
		_, sh := controlsReal(t, c)
		sh.reviewProps = nil
		sh.requiredControls, _ = parseRequiredControls([]any{map[string]any{"path": "<request>", "quote": "nowhere", "names": []any{}}}, "request", "intent.md", "intent")
		result, err := sh.wrongImplementationCheck(context.Background(), "h")
		if err != nil || strings.Contains(strings.Join(result.wrong, " "), "malformed or ungrounded") {
			t.Fatalf("result %+v: %v", result, err)
		}
	})
}
