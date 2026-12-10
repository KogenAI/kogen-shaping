package shape

import (
	"strings"
	"testing"
)

func TestRetryBudgetReferenceFailureFollowsProgressRule(t *testing.T) {
	b := retryBudget{limit: submissionRetryLimit}
	a := []gateProblems{{gate: contractGate, problems: []string{"a"}}}
	changed := []gateProblems{{gate: contractGate, problems: []string{"b"}}}
	if b.refuseSet(a) || b.refuseSet(changed) || b.refuseSet(changed) || !b.refuseSet(changed) {
		t.Fatal("reference failures must stop only after two unchanged repeats")
	}
}

func TestReferenceFailureLinesNameCommandExitCodeAndAssertion(t *testing.T) {
	scenarios, feature := controlsParseFixture(t)
	c := controlsFailed(4, "AssertionError", "new range is not implemented\n+ actual - expected", "")
	props := []controlsProp{{report: propertyReport{property: "add", kind: "kept", request: "add"}, scenarios: []int{0}}}
	run := controlsRunResult{complete: true, cases: map[int]*controlsCase{scenarios[0].Line: c}, accept: "sh accept.sh", acceptStatus: 1}
	got := strings.ToLower(strings.Join(referenceFailureLines(props, scenarios, feature, run), "\n"))
	for _, want := range []string{"`sh accept.sh`", "exit code 1", "new range is not implemented", "reference", "at fault"} {
		if !strings.Contains(got, want) {
			t.Errorf("lines lack %q: %s", want, got)
		}
	}
	incomplete := controlsRunResult{accept: "sh accept.sh", acceptStatus: 2, acceptOutput: "SyntaxError: boom\n"}
	got = strings.Join(referenceFailureLines(props, scenarios, feature, incomplete), "\n")
	if !strings.Contains(got, "exit code 2") || !strings.Contains(got, "SyntaxError: boom") {
		t.Errorf("incomplete run lines = %s", got)
	}
	passed := controlsRunResult{complete: true, cases: map[int]*controlsCase{scenarios[0].Line: &controlsCase{steps: []controlsStep{{line: 3, status: "PASSED"}}}}, accept: "sh accept.sh"}
	if lines := referenceFailureLines(props, scenarios, feature, passed); lines != nil {
		t.Errorf("a passing reference got lines %q", lines)
	}
}
