package shape

import (
	"strings"
	"testing"
)

// TestDecisionOverridesRequest: a Decision that overrides explicit request text, or settles a
// choice the request leaves to the owner, is refused even with an assumption, naming the quoted
// request lines; an assumption on a detail the request leaves open, and an unsupported
// statement, keep their behaviour.
func TestDecisionOverridesRequest(t *testing.T) {
	parallel(t)
	for _, want := range []string{"overrides (the Decision sets request text aside in one of the two cases defined below)", "Give overrides in exactly two cases.", "(a) The request contains explicit statements that cannot all hold together", "keeping some and setting the others aside", "(b) The request presents alternatives", "does NOT delegate it to Kogen or the implementer", "the Decision picks one alternative", "quote in request_quotes the request passage that leaves the choice open", "has not said which", "\"Kogen must pick one\"", "\"choose either\"", "is not case (b)", "These are NOT overrides", "golden files outside a stated scope list when the requested change requires it (give consequence", "anything the request delegates", "an assumption does not make an override acceptable", "An assumption is only for a detail the request does not fix"} {
		if !strings.Contains(decisionInstructions, want) {
			t.Errorf("instructions lack %q", want)
		}
	}
	for _, gone := range []string{"drops or narrows", "overrides, supersedes", "settles a choice the request explicitly leaves to the owner", "whatever it says about assumptions, purpose or reversibility"} {
		if strings.Contains(decisionInstructions, gone) {
			t.Errorf("instructions still contain %q", gone)
		}
	}
	const request = "A lone --help exits 0 and lists the commands.\nA lone --help is refused with exit 2.\nThe owner decides between json and text output."
	const q1, q2, q3 = "A lone --help exits 0 and lists the commands.", "A lone --help is refused with exit 2.", "The owner decides between json and text output."
	const override = "- A lone --help succeeds; this contradicts rule 1, the stated purpose wins. (assumption: the user must confirm that a lone --help succeeds) (source: request)"
	const owner = "- Output is json. (assumption: the user must confirm json) (source: request)"
	const open = "- The error text says unknown command. (assumption: the user must confirm the wording) (source: request)"
	const plain = "- Retries use jitter. (source: request)"
	intent := "## Decisions\n" + override + "\n" + owner + "\n" + open + "\n" + plain + "\n"
	run := func(statement, verdict string, quotes ...string) (map[string]any, []string) {
		return decisionOutcome([]decisionItem{{statement: statement, quotes: quotes, verdict: verdict, why: "w"}}, request, intent)
	}

	// (a) overriding or owner-reserved: refused with an assumption present, naming the lines.
	for _, c := range []struct {
		statement string
		quotes    []string
	}{{override, []string{q1, q2}}, {owner, []string{q3}}} {
		event, lines := run(c.statement, "overrides", c.quotes...)
		got := strings.Join(lines, "\n")
		if event["overrides"] != 1 || len(lines) == 0 {
			t.Fatalf("not refused: event %v lines %q", event, lines)
		}
		for _, want := range append([]string{"set aside request statements that conflict", "pick one alternative the request leaves open without delegating", "an assumption is not accepted", "verdict: overrides", "fix for intent.md line ", "keeps some of the quoted request statements that cannot all hold together", "does not delegate the choice", "an assumption does not make that acceptable"}, c.quotes...) {
			if !strings.Contains(got, want) {
				t.Errorf("feedback lacks %q:\n%s", want, got)
			}
		}
	}
	// An override that quotes nothing of the request is only unsupported: nothing new refuses it.
	if event, lines := run(open, "overrides", "not in the request"); event["overrides"] != nil || lines != nil {
		t.Errorf("ungrounded override: event %v lines %q", event, lines)
	}

	// (b) an assumption on a detail the request leaves open still passes.
	if event, lines := run(open, "unsupported"); lines != nil || event["overrides"] != nil {
		t.Errorf("open detail refused: %q", lines)
	}
	if _, lines := run(open, "follows"); lines != nil {
		t.Errorf("follows refused: %q", lines)
	}

	// (c) unsupported statements keep the existing refusal and wording.
	_, lines := run(plain, "unsupported", q3)
	if len(lines) == 0 || lines[0] != "Decision check: 1 stated decisions are not supported by the request; follow the quoted request passages:" || strings.Contains(strings.Join(lines, "\n"), "overrides") {
		t.Errorf("unsupported feedback changed: %q", lines)
	}
	if event, lines := run(plain, "unsupported"); lines != nil || event["unsupported"] != 1 {
		t.Errorf("silent statement no longer marked by Kogen: %q", lines)
	}
}

// TestDecisionOverridesOwnerChoice: a Decision that picks one of the alternatives the request
// says the owner has not chosen is refused when the check marks it overrides, whatever the
// Decision says about assumptions or purpose.
func TestDecisionOverridesOwnerChoice(t *testing.T) {
	parallel(t)
	const q = "Almir has not said which product behaviour he wants."
	const request = "Expected: either (A) the quoted request text is shortened first or (B) the quoted request text stays whole and the problem is shortened. " + q + "\n1. Check: follows whichever of behaviour A or B the owner chooses."
	const chosen = "- Behaviour A is chosen: for a kept-step refusal line over 300 characters the quoted request text is shortened first. (decision: D1, round 1) (source: request)"
	const assumed = "- Behaviour A is chosen, which is reversible. (assumption: the user must confirm behaviour A) (source: request)"
	for _, statement := range []string{chosen, assumed} {
		intent := "## Decisions\n" + statement + "\n"
		event, lines := decisionOutcome([]decisionItem{{statement: statement, quotes: []string{q}, verdict: "overrides", why: "w"}}, request, intent)
		got := strings.Join(lines, "\n")
		if event["overrides"] != 1 || len(lines) == 0 {
			t.Fatalf("owner choice not refused: event %v lines %q", event, lines)
		}
		for _, want := range []string{"verdict: overrides", q} {
			if !strings.Contains(got, want) {
				t.Errorf("feedback lacks %q:\n%s", want, got)
			}
		}
	}
}
