package shape

import (
	"strings"
	"testing"

	"github.com/KogenAI/kogen-executor/executor"
)

func TestShapeQuestionCheckpointRefusesRouteAndCheckoutChangesBeforeInference(t *testing.T) {
	f := newShpFx(t, shpSubmit("q", map[string]any{
		"questions": []any{shpQuestion("Which wording?", "short", "full")},
	}), shpUI(1))
	if code, err := f.shape("Add calc.is_even(n)."); code != 5 || err != nil {
		t.Fatalf("initial Shape: %d, %v", code, err)
	}
	const statePath = ".kogen/local/shaping/is-even/state.json"
	const questions = ".kogen/local/shaping/is-even/questions.json"
	state, pending, calls := f.read(statePath), f.read(questions), len(f.Prov.requests())
	lineup := f.read(".kogen/models.yaml")
	if updated := strings.Replace(lineup, "effort: high", "effort: low", 1); updated != lineup {
		f.write(".kogen/models.yaml", updated)
	} else {
		t.Fatal("fixture has no editable model effort")
	}
	code, err := f.shape("1: a")
	shpWantError(t, err, "shape", "question_custody_route_changed", "Restore", 1)
	shpEq(t, "route refusal exit", code, 1)
	f.write(".kogen/models.yaml", lineup)

	f.write(".kogen/intents/is-even/notes.md", "unexpected local package change\n")
	code, err = f.shape("1: a")
	shpWantError(t, err, "shape", "question_custody_checkout_changed", "Restore", 1)
	shpEq(t, "checkout refusal exit", code, 1)
	shpEq(t, "model requests", len(f.Prov.requests()), calls)
	refText(t, "saved checkpoint", f.read(statePath), state)
	refText(t, "saved questions", f.read(questions), pending)
}

func TestExternalShapeQuestionCheckpointRefusesStartOnContinuation(t *testing.T) {
	f := newShpFx(t)
	f.useExternalShape()
	x := &shapeExec{t: t, rounds: []func(int, string) (executor.RoundResult, error){
		result(map[string]any{"questions": []any{shpQuestion("Which wording?", "short", "full")}}),
		result(map[string]any{"items": []any{map[string]any{"number": 1, "class": "ui_ux", "why": "Wording"}}}),
	}}
	if code, err := f.shapeWith(x, "Add calc.is_even(n)."); code != 5 || err != nil {
		t.Fatalf("new external Shape: %d, %v", code, err)
	}
	const statePath = ".kogen/local/shaping/is-even/state.json"
	const questions = ".kogen/local/shaping/is-even/questions.json"
	state, pending, starts, rounds := f.read(statePath), f.read(questions), len(x.starts), x.calls
	code, err := f.shapeWith(x, "1: a")
	shpWantError(t, err, "shape", "question_custody_external_unresumable", "Keep this checkpoint", 1)
	shpEq(t, "continuation exit", code, 1)
	shpEq(t, "executor starts", len(x.starts), starts)
	shpEq(t, "executor model rounds", x.calls, rounds)
	noNativeRequests(t, f)
	refText(t, "saved checkpoint", f.read(statePath), state)
	refText(t, "saved questions", f.read(questions), pending)
}
