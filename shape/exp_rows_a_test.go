package shape

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/KogenAI/kogen-executor/executor"
)

func TestExpSH003SubmissionRetryLimit(t *testing.T) {
	shpEq(t, "unset", submissionRetryLimit(), 3)
	t.Setenv("KOGEN_EXP", "SH-003")
	shpEq(t, "SH-003", submissionRetryLimit(), 5)
	t.Setenv("KOGEN_EXP", "SH-009")
	shpEq(t, "other row", submissionRetryLimit(), 3)
}

func TestExpSH004SubmissionRetryLimit(t *testing.T) {
	t.Setenv("KOGEN_EXP", "SH-004")
	shpEq(t, "SH-004", submissionRetryLimit(), 8)
	t.Setenv("KOGEN_EXP", "SH-003,SH-004")
	shpEq(t, "both: SH-004 wins", submissionRetryLimit(), 8)
}

func TestExpSH005TotalCapRemoved(t *testing.T) {
	run := func() (stoppedAt int) {
		b := retryBudget{limit: 3}
		for i := 1; i <= 20; i++ {
			// alternating gates: never a consecutive repeat
			if b.refuse([]string{"readiness", "validation"}[i%2]) {
				return i
			}
		}
		return 0
	}
	shpEq(t, "unset stops at 2*limit", run(), 6)
	t.Setenv("KOGEN_EXP", "SH-005")
	shpEq(t, "SH-005 never stops on alternation", run(), 0)
	b := retryBudget{limit: 3}
	b.refuse("a")
	b.refuse("a")
	if !b.refuse("a") {
		t.Error("SH-005: consecutive repeats must still end the budget")
	}
}

func TestExpSH006SameGateNeedsSameFirstProblem(t *testing.T) {
	run := func() int {
		b := retryBudget{limit: 3}
		b.refuseSet([]gateProblems{{gate: "contract", problems: []string{"a"}}})
		b.refuseSet([]gateProblems{{gate: "contract", problems: []string{"b"}}})
		return b.consecutive
	}
	shpEq(t, "unset: same gate repeats", run(), 2)
	t.Setenv("KOGEN_EXP", "SH-006")
	shpEq(t, "SH-006: other first problem is progress", run(), 1)
	b := retryBudget{limit: 3}
	b.refuseSet([]gateProblems{{gate: "contract", problems: []string{"a", "x"}}})
	b.refuseSet([]gateProblems{{gate: "contract", problems: []string{"a", "y"}}})
	shpEq(t, "SH-006: identical first problem repeats", b.consecutive, 2)
}

func TestExpSH007EveryReferenceFailureGetsExtraRound(t *testing.T) {
	set := []gateProblems{{gate: contractGate, problems: []string{"a"}}}
	b := retryBudget{limit: 3}
	b.refuseReference(set, false)
	if !b.refuseReference(set, true) {
		t.Error("unset: the second reference failure must end the shaping")
	}
	t.Setenv("KOGEN_EXP", "SH-007")
	b = retryBudget{limit: 3}
	b.refuseReference(set, false)
	if b.refuseReference(set, true) {
		t.Error("SH-007: the second reference failure must get an extra round")
	}
	shpEq(t, "consecutive", b.consecutive, 1)
}

// expSerial keeps the fixtures of a test that sets KOGEN_EXP from running in parallel.
func expSerial(t *testing.T) { parallelTests.Store(t.Name(), true) }

// expOutside is a package the validation gate refuses.
var expOutside = map[string]any{"files": []any{map[string]any{"path": "calc.js", "content": "x"}}}

func expRefusedThenOK(t *testing.T) *shpFx {
	w := responsesWire
	return w.newShape(t, w.shapeSubmit("c1", expOutside), w.shapeSubmit("c2", expOutside), w.shapeSubmit("c3", expOutside), w.shapeSubmit("c4", shpFiles()))
}

func TestExpSH008RetryResetWithNote(t *testing.T) {
	expSerial(t)
	f := expRefusedThenOK(t)
	_, err := f.shape("Add calc.is_even(n).")
	shpWantError(t, err, "shape", "invalid_output", "not a valid Intent after 3 attempts", 1)
	shpEq(t, "unset requests", len(f.Prov.requests()), 3)

	t.Setenv("KOGEN_EXP", "SH-008")
	f = expRefusedThenOK(t)
	f.setReport("PASSED", 0)
	exit, err := f.shape("Add calc.is_even(n).")
	if err != nil || exit != 0 {
		t.Fatalf("exit %d: %v", exit, err)
	}
	reqs := f.Prov.requests()
	shpEq(t, "requests", len(reqs), 4)
	shpContains(t, "request 4", shpBody(reqs[3]), "change your approach")
	if strings.Contains(shpBody(reqs[2]), "change your approach") {
		t.Error("the note was sent before the budget ran out")
	}
}

func TestExpSH009ExternalRetryReset(t *testing.T) {
	expSerial(t)
	run := func() (*shapeExec, int, error) {
		f := newShpFx(t)
		f.useExternalShape()
		x := &shapeExec{t: t, rounds: []func(int, string) (executor.RoundResult, error){
			result(expOutside), result(expOutside), result(expOutside), result(shpFiles())}}
		exit, err := f.shapeWith(x, "Add calc.is_even(n).")
		return x, exit, err
	}
	x, _, err := run()
	shpWantError(t, err, "shape", "invalid_output", "not a valid Intent after 3 attempts", 1)
	shpEq(t, "unset rounds", len(x.inputs), 3)

	t.Setenv("KOGEN_EXP", "SH-009")
	x, exit, err := run()
	if err != nil || exit != 0 {
		t.Fatalf("exit %d: %v", exit, err)
	}
	if len(x.inputs) < 4 {
		t.Fatalf("%d rounds, want at least 4", len(x.inputs))
	}
	shpContains(t, "round 4 feedback", x.inputs[3].Feedback, "Unresolved refusals:")
	shpContains(t, "round 4 feedback", x.inputs[3].Feedback, "calc.js")
}

func TestExpSH010FreshConversationAfterRetryStop(t *testing.T) {
	expSerial(t)
	t.Setenv("KOGEN_EXP", "SH-010")
	f := expRefusedThenOK(t)
	f.setReport("PASSED", 0)
	exit, err := f.shape("Add calc.is_even(n).")
	if err != nil || exit != 0 {
		t.Fatalf("exit %d: %v", exit, err)
	}
	reqs := f.Prov.requests()
	shpEq(t, "requests", len(reqs), 4)
	shpContains(t, "request 4", shpBody(reqs[3]), "A new conversation starts")
	shpContains(t, "request 4", shpBody(reqs[3]), "Unresolved refusals:")
	in3, _ := reqs[2]["input"].([]any)
	in4, _ := reqs[3]["input"].([]any)
	if len(in4) >= len(in3) {
		t.Errorf("fresh conversation has %d input items, the old one %d", len(in4), len(in3))
	}
	if strings.Contains(shpBody(reqs[2]), "A new conversation starts") {
		t.Error("restarted before the budget ran out")
	}
}

func TestExpSH011ExtraRequestAfterRefusalAtBudget(t *testing.T) {
	expSerial(t)
	w := responsesWire
	steps := func() []shpStep {
		return []shpStep{w.shapeSubmit("first", expOutside), w.shapeSubmit("second", expOutside), w.shapeSubmit("third", shpFiles())}
	}
	f := budgetFx(t, 8*time.Minute, steps()...)
	_, err := f.shape("Bound shaping.")
	shpWantError(t, err, "shape", "invalid_output", "15-minute", 1)
	shpEq(t, "unset requests", len(f.Prov.requests()), 2)

	t.Setenv("KOGEN_EXP", "SH-011")
	f = budgetFx(t, 8*time.Minute, steps()...)
	f.setReport("PASSED", 0)
	exit, err := f.shape("Bound shaping.")
	if err != nil || exit != 0 {
		t.Fatalf("exit %d: %v", exit, err)
	}
	shpEq(t, "requests", len(f.Prov.requests()), 3)
}

func TestExpSH012ExternalFinalRoundAfterRefusalAtBudget(t *testing.T) {
	expSerial(t)
	run := func() (*shapeExec, int, error) {
		f := newShpFx(t)
		f.useExternalShape()
		clock := &shpClock{t: time.Unix(1_800_000_000, 0)}
		x := &shapeExec{t: t, rounds: []func(int, string) (executor.RoundResult, error){
			func(n int, root string) (executor.RoundResult, error) {
				clock.t = clock.t.Add(20 * time.Minute)
				return result(expOutside)(n, root)
			},
			result(shpFiles()),
		}}
		f.newSession()
		exit, err := Shape(context.Background(), f.S, ShapeInput{Project: f.Root, Tools: fixtureTools(f.S), Slug: shpSlug,
			Request: "Add calc.is_even(n).", Client: f.Client, External: x.external(), Now: clock.now})
		return x, exit, err
	}
	x, _, err := run()
	shpWantError(t, err, "shape", "invalid_output", "15-minute", 1)
	shpEq(t, "unset rounds", len(x.inputs), 1)

	t.Setenv("KOGEN_EXP", "SH-012")
	x, _, err = run()
	// The extra round runs; the package it submits may still end at the spent budget.
	shpEq(t, "rounds", len(x.inputs), 2)
	shpWantError(t, err, "shape", "invalid_output", "20 min elapsed, 2 requests", 1)
}

func TestExpSH013NoToolLimit(t *testing.T) {
	expSerial(t)
	shpEq(t, "unset", noToolLimit(), 3)
	w := responsesWire
	prose := func() *shpFx {
		return w.newShape(t, w.prose("one"), w.prose("two"), w.prose("three"), w.prose("four"), w.prose("five"), w.prose("six"), w.shapeSubmit("c1", shpFiles()))
	}
	f := prose()
	_, err := f.shape("Add calc.is_even(n).")
	shpWantError(t, err, "shape", "invalid_output", "3 consecutive times (no-tool limit)", 1)

	t.Setenv("KOGEN_EXP", "SH-013")
	shpEq(t, "SH-013", noToolLimit(), 6)
	f = w.newShape(t, w.prose("one"), w.prose("two"), w.prose("three"), w.prose("four"), w.prose("five"), w.prose("six"))
	_, err = f.shape("Add calc.is_even(n).")
	shpWantError(t, err, "shape", "invalid_output", "6 consecutive times (no-tool limit)", 1)
	shpEq(t, "requests", len(f.Prov.requests()), 6)
}

func TestExpSH014DemandSubmitInsteadOfNoToolStop(t *testing.T) {
	expSerial(t)
	w := responsesWire
	steps := func() []shpStep {
		return []shpStep{w.shapeSubmit("c1", expOutside), w.prose("one"), w.prose("two"), w.prose("three"), w.shapeSubmit("c2", shpFiles())}
	}
	f := w.newShape(t, steps()...)
	_, err := f.shape("Add calc.is_even(n).")
	shpWantError(t, err, "shape", "invalid_output", "no-tool limit", 1)

	t.Setenv("KOGEN_EXP", "SH-014")
	f = w.newShape(t, steps()...)
	f.setReport("PASSED", 0)
	exit, err := f.shape("Add calc.is_even(n).")
	if err != nil || exit != 0 {
		t.Fatalf("exit %d: %v", exit, err)
	}
	reqs := f.Prov.requests()
	shpEq(t, "requests", len(reqs), 5)
	shpContains(t, "request 5", shpBody(reqs[4]), "Call submit now")
	shpContains(t, "request 5", shpBody(reqs[4]), "was refused at gate")
}
