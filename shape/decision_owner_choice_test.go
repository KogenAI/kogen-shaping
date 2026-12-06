package shape

import (
	"encoding/json"
	"strings"
	"testing"
)

const (
	ownerRequest = "Add calc.is_even(n). Non-integers raise TypeError. Either (A) zero is even or (B) zero is refused. The owner has not said which behaviour he wants; the choice is his to make."
	ownerQuote   = "The owner has not said which behaviour he wants; the choice is his to make."
	ownerLine    = "- Non-integers raise TypeError. (source: request)"
)

// ownerChoiceRun shapes ownerRequest while the scripted decision check answers with one item.
func ownerChoiceRun(t *testing.T, request, decision string, item map[string]any) (*shpFx, int, error) {
	t.Helper()
	files := shpFiles()
	for _, file := range files["files"].([]any) {
		if m := file.(map[string]any); strings.HasSuffix(m["path"].(string), "/intent.md") {
			m["content"] = strings.Replace(m["content"].(string), ownerLine, decision, 1)
		}
	}
	f := newShpFx(t, shpSubmit("c1", files), shpSubmit("c2", files), shpSubmit("c3", files))
	answer := shpAnswer(shpCall("d", SubmitDecisionCheckTool, map[string]any{"items": []any{item}}))
	f.Prov.route = func(req map[string]any) *shpStep {
		if decisionRequest(req) {
			return &answer
		}
		return nil
	}
	exit, err := f.shape(request)
	return f, exit, err
}

func ownerItem(statement, verdict string, quotes []any, alternatives []any) map[string]any {
	return map[string]any{"statement": statement, "request_quotes": quotes, "verdict": verdict, "intent_value": "", "request_value": "", "difference": "", "alternatives": alternatives, "why": "w"}
}

// TestOwnerChoiceEscalatesToTheCaller: a Decision that picks (or leaves open) a choice the request
// reserves for the owner ends the shaping in one product question with the request's alternatives
// as options, on the first grounded report; nothing is published or approvable.
func TestOwnerChoiceEscalatesToTheCaller(t *testing.T) {
	parallel(t)
	for _, c := range []struct{ name, decision string }{
		{"pick", "- Zero is even. (source: request)"},
		{"defer", "- Shape does not choose between A and B; the owner chooses at approval and Build implements that choice. (source: request)"},
	} {
		t.Run(c.name, func(t *testing.T) {
			f, exit, err := ownerChoiceRun(t, ownerRequest, c.decision, ownerItem(c.decision, "overrides", []any{ownerQuote}, []any{"Zero is even", "Zero is refused"}))
			if err != nil || exit != 5 {
				t.Fatalf("exit %d, err %v\nstderr %s", exit, err, f.Stderr)
			}
			if n := len(shpNamed(f.events(), "owner_choice_escalated")); n != 1 {
				t.Fatalf("%d escalations", n)
			}
			if n := len(shpNamed(f.events(), "submission_refused")); n != 0 {
				t.Fatalf("%d refusal rounds, want none", n)
			}
			out := f.Stdout.String()
			for _, want := range []string{"Questions for is-even:", "1. The request leaves a product choice to the owner", "   a) Zero is even\n", "   b) Zero is refused\n"} {
				shpContains(t, "stdout", out, want)
			}
			if strings.Contains(out, "(recommended)") || strings.Contains(out, "2. ") {
				t.Fatalf("one question, nothing recommended:\n%s", out)
			}
			var state struct {
				Rounds []struct {
					Questions []map[string]any `json:"questions"`
					Answers   map[string]any   `json:"answers"`
				} `json:"rounds"`
			}
			if err := json.Unmarshal([]byte(f.read(".kogen/local/shaping/is-even/state.json")), &state); err != nil {
				t.Fatal(err)
			}
			if len(state.Rounds) != 1 || len(state.Rounds[0].Questions) != 1 || len(state.Rounds[0].Answers) != 0 || state.Rounds[0].Questions[0]["kind"] != "product" {
				t.Fatalf("saved rounds %v", state.Rounds)
			}
			if f.exists(".kogen/intents/is-even/intent.md") {
				t.Fatal("the Intent was published while the owner's question is open")
			}
		})
	}
}

// TestOwnerChoiceUngroundedDoesNotEscalate: a report whose quote is not in the request is only
// unsupported; a delegated choice (follows) and a request without alternatives are unaffected.
func TestOwnerChoiceUngroundedDoesNotEscalate(t *testing.T) {
	parallel(t)
	for _, c := range []struct {
		name string
		item map[string]any
	}{
		{"ungrounded quote", ownerItem(ownerLine, "overrides", []any{"not in the request"}, []any{"Zero is even", "Zero is refused"})},
		{"delegated choice", ownerItem(ownerLine, "follows", []any{"Add calc.is_even(n)."}, []any{"Zero is even", "Zero is refused"})},
		{"no alternatives", ownerItem(ownerLine, "follows", []any{"Non-integers raise TypeError."}, []any{})},
	} {
		t.Run(c.name, func(t *testing.T) {
			f, exit, err := ownerChoiceRun(t, ownerRequest, ownerLine, c.item)
			if n := len(shpNamed(f.events(), "owner_choice_escalated")); n != 0 {
				t.Fatalf("escalated: exit %d err %v", exit, err)
			}
			if strings.Contains(f.Stdout.String(), "Questions for") {
				t.Fatalf("asked a question:\n%s", f.Stdout.String())
			}
		})
	}
}

func TestOwnerChoiceParsesAlternatives(t *testing.T) {
	parallel(t)
	items, err := parseDecisionCheck(map[string]any{"items": []any{ownerItem(ownerLine, "overrides", []any{ownerQuote}, []any{"A", "B"}), ownerItem(ownerLine, "follows", []any{}, []any{})}})
	if err != nil || len(items[0].alternatives) != 2 || len(items[1].alternatives) != 0 {
		t.Fatalf("items %v err %v", items, err)
	}
	bad := ownerItem(ownerLine, "overrides", []any{ownerQuote}, nil)
	bad["alternatives"] = "A"
	if _, err := parseDecisionCheck(map[string]any{"items": []any{bad}}); err == nil {
		t.Fatal("alternatives must be a list")
	}
	for _, want := range []string{"alternatives:", "leaves the choice open"} {
		shpContains(t, "instructions", decisionInstructions, want)
	}
}
