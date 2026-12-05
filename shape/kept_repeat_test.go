package shape

import (
	"testing"

	"github.com/KogenAI/kogen-verification/verify"
)

// Distinct example rows can share a name; a red moving between rows is not persistent.
func TestKeptRepeatDistinguishesRows(t *testing.T) {
	detail := "AssertionError: expected wrong observed right"
	first := &verify.Ready{Scenarios: []verify.ScenarioResult{{Name: "same", Line: 7, Status: "failed", Detail: &detail}}}
	second := &verify.Ready{Scenarios: []verify.ScenarioResult{{Name: "same", Line: 8, Status: "failed", Detail: &detail}}}
	a, b := keptAssertionFailures(first, map[string]bool{"same": true}), keptAssertionFailures(second, map[string]bool{"same": true})
	for key := range a {
		if _, ok := b[key]; ok {
			t.Fatal("different example rows treated as persistent")
		}
	}
}

func TestKeptAssertionFailureText(t *testing.T) {
	detail := "assertion failed: expected wrong-A observed observed-A"
	ready := &verify.Ready{Scenarios: []verify.ScenarioResult{{Name: "pin", Line: 2, Status: "failed", Detail: &detail}}}
	if got := keptAssertionFailures(ready, map[string]bool{"pin": true}); len(got) != 1 {
		t.Fatalf("assertion failure not selected: %v", got)
	}
	missing := "Error: ENOENT absent-fixture.txt"
	ready.Scenarios[0].Detail = &missing
	if got := keptAssertionFailures(ready, map[string]bool{"pin": true}); len(got) != 0 {
		t.Fatalf("missing fixture treated as assertion: %v", got)
	}
}
