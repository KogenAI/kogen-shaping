package shape

import (
	"fmt"
	"strings"
	"testing"
)

func TestRequestGroundedUnsupportedFeedback(t *testing.T) {
	for _, tc := range []struct{ draft, where string }{{"heading\nReport the initialized directory.", "intent.md line 2"}, {"heading", "the quoted statement"}} {
		_, lines := decisionOutcome([]decisionItem{{statement: "Report the initialized directory.", verdict: "unsupported", quotes: []string{"Initialized Kogen in <path>"}}}, "Initialized Kogen in <path>", tc.draft)
		text := strings.Join(lines, "\n")
		fix := "fix for " + tc.where + ": the request speaks to this in the quoted passages; make the statement follow them or remove it; an assumption does not override request text."
		if !strings.Contains(text, fix) || strings.Contains(text, assumptionRule) {
			t.Fatalf("feedback: %s", text)
		}
	}
	_, lines := decisionOutcome([]decisionItem{{statement: "silent", verdict: "unsupported"}, {statement: "grounded", verdict: "unsupported", quotes: []string{"Initialized Kogen in <path>"}}}, "Initialized Kogen in <path>", "silent\ngrounded")
	text := strings.Join(lines, "\n")
	if strings.Contains(text, assumptionRule) || !strings.Contains(text, "fix for intent.md line 2:") {
		t.Fatal(text)
	}
}

func TestRetryBudgetProgress(t *testing.T) {
	decision := func(statement, verdict, why string) gateProblems {
		return gateProblems{"decision_check", []string{
			fmt.Sprintf("statement: %s | request_quotes: \"request\" | verdict: %s | why: %s", statement, verdict, why),
			"fix for intent.md line " + why,
			"note: this statement is unchanged since submission " + why,
		}}
	}
	a := gateProblems{"a", []string{"one", "two"}}
	b := gateProblems{"b", []string{"three"}}
	d := decision("- Limit 10 (source: request)", "contradicts", "1")
	for _, tc := range []struct {
		name string
		sets [][]gateProblems
		want []int
		stop int
	}{
		{"unchanged", [][]gateProblems{{a}, {a}, {a}}, []int{1, 2, 3}, 2},
		{"gate order and new item", [][]gateProblems{{a, b}, {b, a, {"c", []string{"four"}}}, {a, b}}, []int{1, 2, 1}, -1},
		{"fix one item", [][]gateProblems{{a}, {{"a", []string{"one"}}}, {{"a", []string{"one"}}}}, []int{1, 1, 2}, -1},
		{"fix later gate", [][]gateProblems{{a, b}, {a}, {a}}, []int{1, 1, 2}, -1},
		{"change problem", [][]gateProblems{{a}, {{"a", []string{"one", "changed"}}}}, []int{1, 1}, -1},
		{"decision notes and explanation are not progress", [][]gateProblems{{d}, {decision("- Limit 10 (source: request)", "contradicts", "2")}, {decision("- Limit 10 (source: request)", "contradicts", "3")}}, []int{1, 2, 3}, 2},
		{"changed decision is progress", [][]gateProblems{{d}, {decision("- Limit 5 (source: request)", "contradicts", "2")}}, []int{1, 1}, -1},
		{"changed verdict is progress", [][]gateProblems{{d}, {decision("- Limit 10 (source: request)", "unsupported", "2")}}, []int{1, 1}, -1},
		{"no total cap", [][]gateProblems{{a}, {b}, {a}, {b}, {a}, {b}, {a}}, []int{1, 1, 1, 1, 1, 1, 1}, -1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			budget := retryBudget{limit: 3}
			for i, set := range tc.sets {
				stop := budget.refuseSet(set)
				if budget.consecutive != tc.want[i] || budget.total != i+1 || stop != (i == tc.stop) {
					t.Fatalf("step %d: %+v stop %v", i, budget, stop)
				}
			}
		})
	}
}

func TestShapeUnchangedDecisionStopsWithoutProgress(t *testing.T) {
	const statement = "- Non-integers raise TypeError. (source: request)"
	const request = "Non-integers return false."
	f := newShpFx(t, shpSubmit("one", shpFiles()), shpSubmit("two", shpFiles()), shpSubmit("three", shpFiles()))
	f.Prov.route = func(req map[string]any) *shpStep {
		if !decisionRequest(req) {
			return nil
		}
		step := shpAnswer(shpCall("check", SubmitDecisionCheckTool, map[string]any{"items": []any{map[string]any{
			"statement": statement, "request_quotes": []any{request}, "verdict": "contradicts", "intent_value": "raise TypeError", "request_value": "return false", "difference": "different result", "why": "The result differs.",
		}}}))
		return &step
	}
	exit, err := f.shape(request)
	e := shpWantError(t, err, "intent", "no_progress", statement, 1)
	shpEq(t, "exit", exit, 1)
	shpContains(t, "detail", e.Detail, "contradicts")
	text := strings.Join(e.Lines, "\n")
	for _, want := range []string{statement, "verdict: contradicts", "Retained draft files:", refIntentPath, "Next: kogen intent shape " + shpSlug} {
		shpContains(t, "diagnostic", text, want)
	}
	shpEq(t, "retained draft", f.read(refIntentPath), shpScopedIntentMD)
	requests := f.Prov.requests()
	shpEq(t, "submissions", len(requests), 3)
	feedback := fmt.Sprint(requests[2]["input"])
	shpContains(t, "second feedback", feedback, statement)
	shpContains(t, "second feedback", feedback, "unchanged since submission 1")
	events := shpNamed(f.events(), "submission_refused")
	shpEq(t, "refusals", len(events), 3)
	for i, event := range events {
		shpEq(t, "consecutive", event["consecutive"], any(float64(i+1)))
	}
}

func TestRetryProgressUsesUncutRefusals(t *testing.T) {
	b := retryBudget{limit: 3}
	prefix := strings.Repeat("x", 310)
	a := []gateProblems{{gate: "validation", problems: []string{prefix + "a"}}}
	c := []gateProblems{{gate: "validation", problems: []string{prefix + "b"}}}
	if b.refuseSet(a) || b.refuseSet(a) || b.refuseSet(c) {
		t.Fatal("a changed long refusal must be progress")
	}
}
