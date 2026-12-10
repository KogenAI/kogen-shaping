package shape

import (
	"context"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/KogenAI/kogen-executor/executor"
	"github.com/KogenAI/kogen-loop/provider"
	"github.com/KogenAI/kogen-loop/sys"
	"github.com/KogenAI/kogen-loop/tools"
)

// SubmitDecisionCheckTool is the one tool of the decision check call.
const SubmitDecisionCheckTool = "submit_decision_check"

const decisionInstructions = `You check the stated decisions of one candidate Intent against the feature request that it answers. You see the request, earlier questions and answers, and the candidate intent.md. Consider recorded answers and assumptions as support for decisions absent from the initial request, but still report genuine conflicts with the request. Read-only: do not use any tool except ` + SubmitDecisionCheckTool + `.

Give one item for every line of the candidate's "## Decisions" section and for every explicit result the intent states for a concrete input in its prose or examples. For each item give:
- statement: text copied exactly from intent.md (for a Decisions line, the whole line);
- request_quotes: the passages of the request that support or contradict it, each copied exactly from the request (none when the request is silent);
- verdict: follows (the request, a recorded answer, or an evidenced or assumed Decision supports the value), contradicts (the request states a different value), overrides (the Decision sets request text aside in one of the two cases defined below), consequence (no quote states it, but it follows from quoted request text and contradicts nothing in the request) or unsupported (none supports it);
- intent_value, request_value and difference: the two values and what makes them differ, for contradicts only;
- alternatives: for overrides case (b) only, the short labels (a few words each, in the request's own terms) of the alternatives the request leaves to the owner; the empty list otherwise;
- why: one short reason.
Every item carries every field, including why; a field with nothing to say is the empty string (an empty list for request_quotes and alternatives), never omitted.
Give consequence, with the request quote it follows from, for a statement that is a plausible consequence of request text (what the request implies, such as a refusal status or a label for something the request asks for), a testable restatement of a request instruction (a marker, example or measurement that checks what the request asks), or a detail the request leaves to the builder and does not decide otherwise. Never give consequence when the statement differs from any value the request gives, narrows, removes or adds scope the request does not ask for, or has no request passage to quote; give contradicts or unsupported then.
Compare values, not notation: before comparing, normalise digit grouping (1,000 and 1000), percentages and fractions (50% and 0.5), units of the same quantity (2 minutes and 120 seconds), date layouts, the order of a list whose order does not matter, and letter case where case does not matter.
A statement that restates the request's value in another notation follows the request.
Feasibility records are observed evidence, not product decisions requiring request quotes. Their measurements, probe results and observer-control outputs are checked by the feasibility machinery, separately from this check. The candidate view below omits that section; the full Intent remains available to the other checks.
Give contradicts only when the values still differ after that normalisation, such as a different number, a wrongly converted unit or a different order where order matters; then give intent_value (the value as the statement writes it), request_value (the value as a request quote writes it) and difference (what makes them differ). For follows and unsupported give these three as empty strings.
An explicit requirement to cover a named set conflicts with a decision that leaves out any member of that set. Copy each conflicting value verbatim. If only the whole Decision line expresses the choice, copy that line as intent_value.
A Decision line may be marked as an assumption with (assumption: <what the user must confirm>) placed before its trailing tag; a marked line keeps its trailing (source: request) or (source: answer N). A recorded assumption is acceptable when the request is silent, but does not override an explicit request conflict.
For a concrete result in prose or examples, read the corresponding Decisions before judging support. A consistent restatement of an evidenced or assumed Decision follows; it does not need a second copy of the marker on every prose line. Existing repository formats and access messages supported by those Decisions do not need to be specified again by the user. Still report explicit request conflicts, including a Decision narrowing a required set of outcomes, even when that Decision has evidence or an assumption.
For a Decision that preserves an existing repository value, use the observed repository evidence below: if it shows the stated current value, give follows without requiring a request quote. A citation name alone is not proof. Give unsupported when the observed evidence does not establish the claimed value, including a keep-unchanged claim with a different value. A new choice with neither evidence nor a recorded assumption remains unsupported. Explicit request conflicts still contradict even when the repository currently differs.
A request may state an absolute guarantee (for example "exactly once", "never", "always", "nothing left behind" or "every"). Give contradicts for a Decision that restates such a guarantee as only its weaker half, such as at-most-once, at-least-once or best-effort, or for a concrete result in prose or examples that does the same, even when the Decision carries an assumption marker; give intent_value the weaker reading and request_value the quoted guarantee. A Decision that keeps the full guarantee, or that states how the interrupted case is covered so that the item is neither lost nor repeated, is not affected. When the full guarantee is not achievable, the Intent must state that limit as an open question for the owner instead of silently picking the weak half.
Give overrides in exactly two cases. (a) The request contains explicit statements that cannot all hold together (for example a rule, an expected result, an exit status or a scenario that contradict each other), and the Decision resolves that by keeping some and setting the others aside; quote every conflicting request passage in request_quotes, so the owner can rewrite them. (b) The request presents alternatives (either/or, option A or option B, "the owner decides", "has not said which", "to be decided by <person>"), states that the choice is not made, and does NOT delegate it to Kogen or the implementer, and the Decision picks one alternative, or leaves the choice open (for example "Shape does not choose; the owner chooses at approval and Build implements that choice": approval approves an exact Intent and nobody chooses there); give the alternatives labels; quote in request_quotes the request passage that leaves the choice open. Wording that delegates the choice ("Kogen must pick one", "choose either", "the implementer decides", "record the choice") is not case (b): picking one then follows or is consequence. In both cases the Decision's reason, an (assumption: ...) or an (evidence: ...) does not make it acceptable; leave intent_value, request_value and difference empty if no single pair of values captures it. These are NOT overrides: changing files, tests, fixtures, generated files or golden files outside a stated scope list when the requested change requires it (give consequence, with the quote of the change that requires it); choosing wording, values or names the request leaves open; anything the request delegates; a Decision consistent with the request. An assumption is only for a detail the request does not fix (wording, a field value, a name); an assumption does not make an override acceptable.
Report every contradiction within the request itself in request_contradictions. Each entry has request_quotes (exactly two complete request lines copied verbatim) and why (why those lines cannot both hold). Report only mutually contradictory request requirements, not conflicts introduced by the draft, missing information, or an open owner choice. Give an empty list or null when the request does not contradict itself.
Answer by calling ` + SubmitDecisionCheckTool + `.`

// assumptionRule is the feedback line that says exactly how to mark an assumption.
const assumptionRule = "Mark an assumption with (assumption: <what the user must confirm>) before the required trailing tag, e.g. - <decision> (assumption: <what the user must confirm>) (source: request); every Decision line keeps its trailing (source: request) or (source: answer N)."

func decisionSchema() map[string]any {
	s := map[string]any{"type": "string"}
	item := map[string]any{
		"type": "object",
		"properties": map[string]any{
			"statement":      s,
			"request_quotes": map[string]any{"type": "array", "items": s},
			"verdict":        map[string]any{"type": "string", "enum": []any{"follows", "contradicts", "overrides", "consequence", "unsupported"}},
			"intent_value":   s,
			"request_value":  s,
			"difference":     s,
			"alternatives":   map[string]any{"type": "array", "items": s},
			"why":            map[string]any{"type": "string", "description": "Present on every item, never omitted; the empty string when there is nothing to say."},
		},
		"required":             []any{"statement", "request_quotes", "verdict", "intent_value", "request_value", "difference", "alternatives", "why"},
		"additionalProperties": false,
	}
	return map[string]any{
		"type": "object",
		"properties": map[string]any{"items": map[string]any{"type": "array", "items": item}, "request_contradictions": map[string]any{
			"type": []any{"array", "null"}, "items": map[string]any{
				"type": "object", "properties": map[string]any{
					"request_quotes": map[string]any{"type": "array", "items": s, "minItems": 2, "maxItems": 2}, "why": s,
				}, "required": []any{"request_quotes", "why"}, "additionalProperties": false,
			},
		}},
		"required":             []any{"items", "request_contradictions"},
		"additionalProperties": false,
	}
}

func decisionToolDef() map[string]any {
	return map[string]any{
		"type": "function", "name": SubmitDecisionCheckTool, "strict": true,
		"description": "Submit the decision check: one item per stated decision with its request quotes, verdict and, for a contradiction, the two values.",
		"parameters":  decisionSchema(),
	}
}

func decisionInvalid(why string) error {
	return sys.Fail("shape", "decision_check_invalid", "the decision check answer is not a valid "+SubmitDecisionCheckTool+" payload ("+why+"); nothing was published", 1)
}

type decisionItem struct {
	statement    string
	quotes       []string
	verdict      string
	intentValue  string
	requestValue string
	difference   string
	alternatives []string
	why          string
}

func parseDecisionCheck(args map[string]any) ([]decisionItem, error) {
	list, ok := args["items"].([]any)
	if !ok {
		return nil, decisionInvalid("items must be a list")
	}
	items := []decisionItem{}
	malformed := 0
	firstProblem := ""
	for i, raw := range list {
		var it decisionItem
		problem := ""
		m, ok := raw.(map[string]any)
		if !ok {
			problem = "must be an object"
		} else {
			fields := []string{"statement", "request_quotes", "verdict", "intent_value", "request_value", "difference", "why"}
			// alternatives is optional for the parser: an answer without it has no owner choice to put.
			if value, exists := m["alternatives"]; exists {
				list, ok := value.([]any)
				if !ok {
					problem = "alternatives must be a list"
				}
				for _, a := range list {
					text, ok := a.(string)
					if !ok {
						problem = "alternatives must contain only strings"
						break
					}
					it.alternatives = append(it.alternatives, text)
				}
			}
			for _, field := range fields {
				if problem != "" {
					break
				}
				value, exists := m[field]
				if !exists {
					problem = field + " is missing"
					break
				}
				if field == "request_quotes" {
					quotes, ok := value.([]any)
					if !ok {
						problem = "request_quotes must be a list"
						break
					}
					it.quotes = []string{}
					for _, quote := range quotes {
						text, ok := quote.(string)
						if !ok {
							problem = "request_quotes must contain only strings"
							break
						}
						it.quotes = append(it.quotes, text)
					}
					if problem != "" {
						break
					}
					continue
				}
				text, ok := value.(string)
				if !ok {
					problem = field + " must be a string"
					break
				}
				switch field {
				case "statement":
					it.statement = text
				case "verdict":
					it.verdict = text
				case "intent_value":
					it.intentValue = text
				case "request_value":
					it.requestValue = text
				case "difference":
					it.difference = text
				case "why":
					it.why = text
				}
			}
			if problem == "" {
				var unknown []string
				for field := range m {
					if !slices.Contains(fields, field) && field != "alternatives" {
						unknown = append(unknown, field)
					}
				}
				if len(unknown) > 0 {
					slices.Sort(unknown)
					problem = "unknown field " + unknown[0]
				}
			}
			if problem == "" && !slices.Contains([]string{"follows", "contradicts", "overrides", "consequence", "unsupported"}, it.verdict) {
				problem = "verdict must be one of follows, contradicts, overrides, consequence, unsupported"
			}
		}
		if problem != "" {
			malformed++
			if firstProblem == "" {
				firstProblem = fmt.Sprintf("item %d is malformed: %s", i+1, problem)
			}
			continue
		}
		items = append(items, it)
	}
	if malformed > 0 {
		if malformed > 1 {
			firstProblem += fmt.Sprintf(" (%d malformed items)", malformed)
		}
		return nil, decisionInvalid(firstProblem)
	}
	for field := range args {
		if field != "items" && field != "request_contradictions" {
			return nil, decisionInvalid("the payload has fields other than items")
		}
	}
	return items, nil
}

// normalizeNotation is normalizeWhitespace followed by removing every comma that has a digit
// just before it and exactly three digits just after it, the third not followed by another
// digit. Case is kept.
func normalizeNotation(s string) string {
	s = normalizeWhitespace(s)
	isDigit := func(i int) bool { return i >= 0 && i < len(s) && s[i] >= '0' && s[i] <= '9' }
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == ',' && isDigit(i-1) && isDigit(i+1) && isDigit(i+2) && isDigit(i+3) && !isDigit(i+4) {
			continue
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

// decisionOutcome applies the mechanical rules: final items (verdicts replaced where a
// statement, quote or value is not found, or where two named values are the same value), the
// event, and the feedback lines (nil when no problem).
func decisionOutcome(items []decisionItem, request, intent string) (map[string]any, []string) {
	event, lines, _ := decisionResolve(items, request, intent, nil)
	return event, lines
}

// assumptionMark is one Decisions line that Kogen rewrites itself: an unsupported line the
// request is silent on gets the assumption marker the checker's own statement fills.
type assumptionMark struct {
	line, marked, assumption string
}

// markAssumption is the line with (assumption: ...) put before its trailing source tag, or false
// when the line has no such tag or already carries an assumption.
func markAssumption(line, why string) (string, string, bool) {
	assumption := strings.NewReplacer("(", "[", ")", "]").Replace(normalizeWhitespace(why))
	loc := sourceTagRe.FindStringIndex(line)
	if assumption == "" || loc == nil || strings.Contains(line, "(assumption:") {
		return "", "", false
	}
	tag := strings.TrimSpace(line[loc[0]:])
	return strings.TrimRight(line[:loc[0]], " \t") + " (assumption: " + assumption + ") " + tag, assumption, true
}

// decisionResolve is decisionOutcome that also returns the lines Kogen rewrites into the
// assumption form instead of refusing them. A line whose decisionLineKey is locked (a recorded
// decision, kept exactly) is never rewritten.
func decisionResolve(items []decisionItem, request, intent string, locked map[string]bool) (map[string]any, []string, []assumptionMark) {
	event, lines, marks, _ := decisionResolveNotes(items, request, intent, locked)
	return event, lines, marks
}

// decisionGuaranteeRe matches the words of a guarantee of the Request that a Decision must not weaken.
var decisionGuaranteeRe = regexp.MustCompile(`(?i)\b(exactly[- ]once|never|always|at[- ]most[- ]once|at[- ]least[- ]once|every|no)\b`)

// decisionResolveNotes is decisionResolve that also returns the advisory notes: an unsupported
// statement that carries (evidence: ...) is recorded and passed to the shaper, not refused.
// Only a contradiction, or an unsupported statement with neither evidence nor an assumption,
// refuses.
func decisionResolveNotes(items []decisionItem, request, intent string, locked map[string]bool) (map[string]any, []string, []assumptionMark, []string) {
	return decisionResolveKeep(items, request, intent, locked, nil)
}

// decisionResolveKeep is decisionResolveNotes with the keep-existing rule: for an item the model
// judged unsupported, keep says whether the statement is a keep-existing Decision and whether the
// cited HEAD bytes show its values. A shown one follows; one that is not shown is refused as
// unsupported, never marked as an assumption nor passed on as advisory. A nil keep applies no rule.
func decisionResolveKeep(items []decisionItem, request, intent string, locked map[string]bool, keep func(statement string) (bool, bool)) (map[string]any, []string, []assumptionMark, []string) {
	return decisionResolveRepeated(items, request, intent, locked, keep, nil)
}

func decisionResolveRepeated(items []decisionItem, request, intent string, locked map[string]bool, keep func(string) (bool, bool), refusalNote func(string) string) (map[string]any, []string, []assumptionMark, []string) {
	var marks []assumptionMark
	var notes []string
	counts := map[string]int{}
	events := make([]any, len(items))
	var problems []string
	refused, conflicts, overridden, unsupported, malformed := 0, 0, 0, false, false
	for i := range items {
		it := &items[i]
		rawVerdict := it.verdict
		reported := it.statement
		if !containsNormalized(intent, it.statement) {
			if line := referencedDecision(intent, it.statement); line != "" {
				it.statement = line
			}
		}
		supported := containsNormalized(intent, it.statement)
		for _, q := range it.quotes {
			supported = supported && containsNormalized(request, q)
		}
		if !supported {
			it.verdict = "unsupported"
		}
		// An override must quote the request text it sets aside; without a grounded quote it is
		// judged as unsupported, as any ungrounded finding is.
		if it.verdict == "overrides" && !requestSpeaks(request, it.quotes) {
			it.verdict = "unsupported"
		}
		modelVerdict := it.verdict
		// A consequence of quoted request text that contradicts nothing is advisory. It needs
		// a grounded request quote; otherwise it is judged as unsupported.
		consequence := it.verdict == "consequence" && requestSpeaks(request, it.quotes) && supported
		if it.verdict == "consequence" && !consequence {
			it.verdict = "unsupported"
		}
		if it.verdict == "unsupported" && requestStates(request, it.statement, it.quotes) && containsNormalized(intent, it.statement) {
			// The request says the statement literally: it is supported whatever the model judged.
			it.verdict = "follows"
		}
		keepRefused := false
		if keep != nil && rawVerdict == "unsupported" && it.verdict == "unsupported" && containsNormalized(intent, it.statement) {
			if isKeep, shown := keep(it.statement); shown {
				it.verdict = "follows"
			} else {
				keepRefused = isKeep
			}
		}
		paraphrasedConflict := false
		if it.verdict == "contradicts" {
			draftValue, requestValue := normalizeNotation(it.intentValue), normalizeNotation(it.requestValue)
			draftNamed := draftValue != "" && containsNormalized(it.statement, it.intentValue)
			requestNamed := false
			for _, q := range it.quotes {
				requestNamed = requestNamed || containsNormalized(q, it.requestValue)
			}
			requestNamed = requestValue != "" && requestNamed
			switch {
			case !draftNamed || !requestNamed:
				it.verdict = "unsupported"
				// The whole statement and the requirement are grounded. A paraphrase
				// weakens the finding's evidence, but cannot turn it into user permission.
				paraphrasedConflict = !draftNamed && requestNamed && draftValue != "" && draftValue != requestValue
			case draftValue == requestValue:
				it.verdict = "follows"
			}
		}
		counts[it.verdict]++
		events[i] = map[string]any{"statement": it.statement, "request_quotes": it.quotes, "verdict": it.verdict,
			"intent_value": it.intentValue, "request_value": it.requestValue, "difference": it.difference, "why": it.why}
		if it.verdict == "overrides" && len(it.alternatives) > 0 {
			events[i].(map[string]any)["alternatives"] = it.alternatives
		}
		if modelVerdict != it.verdict {
			events[i].(map[string]any)["advisory"] = true
			events[i].(map[string]any)["model_verdict"] = modelVerdict
		}
		if reported != it.statement {
			events[i].(map[string]any)["reported_statement"] = reported
		}
		marked := it.verdict == "unsupported" && markedStatement(intent, it.statement)
		overrides := it.verdict == "overrides"
		if overrides {
			// An assumption or evidence marker is no way out: the request itself is in the way.
			refused++
			overridden++
			malformed = malformed || malformedAssumption(statementLine(intent, it.statement))
			quoted := make([]string, len(it.quotes))
			for j, q := range it.quotes {
				quoted[j] = `"` + q + `"`
			}
			where := "the quoted statement"
			if at := strings.Index(intent, it.statement); at >= 0 {
				where = fmt.Sprintf("intent.md line %d", 1+strings.Count(intent[:at], "\n"))
			}
			problems = append(problems, fmt.Sprintf("statement: %s | request_quotes: %s | verdict: overrides | why: %s", it.statement, strings.Join(quoted, ", "), it.why),
				fmt.Sprintf("fix for %s: this decision either keeps some of the quoted request statements that cannot all hold together and sets the others aside, or picks one of the alternatives the quoted request passage says are not chosen and does not delegate the choice; an assumption does not make that acceptable. Follow the quoted request lines. If they cannot all hold together, or the request leaves the choice open without delegating it, the request needs rewriting or an owner decision: state that and name the quoted lines instead of picking a side.", where))
			if refusalNote != nil {
				if note := refusalNote(it.statement); note != "" {
					problems = append(problems, note)
				}
			}
			continue
		}
		if it.verdict == "follows" || (marked && !paraphrasedConflict) {
			continue
		}
		if consequence {
			events[i].(map[string]any)["advisory"] = true
			events[i].(map[string]any)["consequence"] = true
			notes = append(notes, "Decision check (advisory, not refused): "+strings.TrimSpace(it.statement)+" | "+it.why)
			continue
		}
		if it.verdict == "unsupported" && !paraphrasedConflict && !marked && !keepRefused && (!requestSpeaks(request, it.quotes) || silentOnDetail(it.statement, it.why)) {
			if mark, ok := decisionMark(intent, it, locked); ok {
				marks = append(marks, mark)
				events[i].(map[string]any)["marked_assumption"] = mark.assumption
				continue
			}
		}
		if it.verdict == "unsupported" && supported && !keepRefused && !paraphrasedConflict && evidenceRe.MatchString(it.statement) {
			events[i].(map[string]any)["advisory"] = true
			notes = append(notes, "Decision check (advisory, not refused): "+strings.TrimSpace(it.statement)+" | "+it.why)
			continue
		}
		uncertifiedConflict := marked && paraphrasedConflict
		if uncertifiedConflict {
			events[i].(map[string]any)["reported_verdict"] = "contradicts"
		}
		refused++
		note := ""
		if refusalNote != nil {
			note = refusalNote(it.statement)
		}
		malformed = malformed || malformedAssumption(statementLine(intent, it.statement))
		quoted := make([]string, len(it.quotes))
		for j, q := range it.quotes {
			quoted[j] = `"` + q + `"`
		}
		if it.verdict == "contradicts" || uncertifiedConflict {
			conflicts++
			problems = append(problems, fmt.Sprintf("statement: %s | request_quotes: %s | verdict: %s | intent_value: %s | request_value: %s | difference: %s | why: %s",
				it.statement, strings.Join(quoted, ", "), it.verdict, it.intentValue, it.requestValue, it.difference, it.why))
			where := "the quoted statement"
			if at := strings.Index(intent, it.statement); at >= 0 {
				where = fmt.Sprintf("intent.md line %d", 1+strings.Count(intent[:at], "\n"))
			}
			if uncertifiedConflict {
				problems = append(problems, fmt.Sprintf("fix for %s: Preserve the request's requirement %q in the quoted line and its acceptance expectations. If the draft already follows the requirement, cite the exact matching text. The check reported a conflict but paraphrased the draft value.", where, it.requestValue))
			} else if decisionGuaranteeRe.MatchString(it.requestValue) {
				problems = append(problems, fmt.Sprintf("fix for %s: restate the guarantee in the Request's own words, %q, in place of %q, and align the acceptance expectations with it. Put any limit of the repository or the receiver as a separate open limit beside the guarantee, never in place of it.", where, it.requestValue, it.intentValue))
			} else {
				problems = append(problems, fmt.Sprintf("fix for %s: Replace %q with the request's requirement %q. Align the acceptance expectations with that requirement.", where, it.intentValue, it.requestValue))
			}
			if note != "" {
				problems = append(problems, note)
			}
			continue
		}
		grounded := false
		for _, q := range it.quotes {
			if strings.TrimSpace(q) != "" && containsNormalized(request, q) {
				grounded = true
			}
		}
		problems = append(problems, fmt.Sprintf("statement: %s | request_quotes: %s | verdict: unsupported | why: %s", it.statement, strings.Join(quoted, ", "), it.why))
		if grounded {
			where := "the quoted statement"
			if at := strings.Index(intent, it.statement); at >= 0 {
				where = fmt.Sprintf("intent.md line %d", 1+strings.Count(intent[:at], "\n"))
			}
			problems = append(problems, fmt.Sprintf("fix for %s: the request speaks to this in the quoted passages; make the statement follow them or remove it; an assumption does not override request text.", where))
		} else {
			unsupported = true
		}
		if note != "" {
			problems = append(problems, note)
		}
	}
	event := map[string]any{"event": "decision_check", "follows": counts["follows"], "contradicts": counts["contradicts"], "unsupported": counts["unsupported"], "consequence": counts["consequence"], "items": events}
	if overridden > 0 {
		event["overrides"] = counts["overrides"]
	}
	if len(problems) == 0 {
		return event, nil, marks, notes
	}
	head := fmt.Sprintf("Decision check: %d stated decisions are not supported by the request; follow the request, cite the repository evidence that decides it with (evidence: ...), or mark the decision as an assumption the user must confirm:", refused)
	if !unsupported {
		head = fmt.Sprintf("Decision check: %d stated decisions are not supported by the request; follow the quoted request passages:", refused)
	}
	if conflicts > 0 {
		head = fmt.Sprintf("Decision check: %d stated decisions are not supported by the request; resolve each explicit conflict using the requirement below:", refused)
	}
	if overridden > 0 && conflicts == 0 && !unsupported {
		head = fmt.Sprintf("Decision check: %d stated decisions set aside request statements that conflict with each other, or pick one alternative the request leaves open without delegating the choice; an assumption is not accepted for that; follow the quoted request passages, or have the request rewritten or the owner decide:", refused)
	}
	feedback := []string{head}
	if malformed {
		feedback = append(feedback, assumptionRule)
	}
	return event, append(feedback, problems...), marks, notes
}

// silentOnDetail is whether the checker itself says the request does not decide the detail the
// statement fills in (a status, label, name or parameter), so the quote it gave only names the
// topic. A statement that removes, replaces or folds away something existing is never such a
// detail: it narrows scope, and the quote then still counts.
var (
	silentWhyRe    = regexp.MustCompile(`(?i)\b(does not|doesn't|do not|did not|never|no)\s+(\w+\s+){0,2}(name|specify|state|give|say|mention|cover|define|decide|list)\b|\b(gives?|names?|specif(y|ies)|states?|mentions?|says?|decides?)\s+(no|nothing|not)\b|\bbut not\b|\bnot (covered|named|specified|stated|given|decided|mentioned)\b|\bno (request quote|evidence)\b|\bsilent\b`)
	changesExistRe = regexp.MustCompile(`(?i)\b(remov\w*|replac\w*|fold(ed|s)? (in|into)|no longer|nothing remains|delet\w*|drop(s|ped)?|deprecat\w*|retir\w*)\b`)
)

var codeSpanRe = regexp.MustCompile("`[^`]*`")

func silentOnDetail(statement, why string) bool {
	return !evidenceRe.MatchString(statement) && silentWhyRe.MatchString(why) && !changesExistRe.MatchString(codeSpanRe.ReplaceAllString(statement+" "+why, " "))
}

// requestSpeaks is whether one of the quotes is a passage of the request.
func requestSpeaks(request string, quotes []string) bool {
	for _, q := range quotes {
		if strings.TrimSpace(q) != "" && containsNormalized(request, q) {
			return true
		}
	}
	return false
}

// decisionMark finds the single Decisions line the item's statement is and its marked form.
func decisionMark(intent string, it *decisionItem, locked map[string]bool) (assumptionMark, bool) {
	var found string
	for _, line := range decisionLines(intent) {
		if normalizeWhitespace(line) == normalizeWhitespace(it.statement) {
			if found != "" && found != line {
				return assumptionMark{}, false
			}
			found = line
		}
	}
	if found == "" {
		// The checker may name one sentence of a longer line. It identifies the line only
		// when exactly one Decisions line holds it.
		for _, line := range decisionLines(intent) {
			if containsNormalized(line, it.statement) {
				if found != "" && found != line {
					return assumptionMark{}, false
				}
				found = line
			}
		}
	}
	if found == "" || locked[decisionLineKey(found)] {
		return assumptionMark{}, false
	}
	marked, assumption, ok := markAssumption(found, it.why)
	return assumptionMark{line: found, marked: marked, assumption: assumption}, ok
}

// A finding can paraphrase a Decision despite the exact-copy
// instruction. Its unique ledger identity and complete annotation suffix still
// identify the choice. Ground the finding in the actual line before checking
// values, quotes or markers; retain the reported text separately in the event.
func referencedDecision(intent, statement string) string {
	refs := decisionRoundRe.FindAllStringIndex(statement, -1)
	if len(refs) != 1 || !strings.HasPrefix(statement, "- ") {
		return ""
	}
	suffix := statement[refs[0][0]:]
	var found string
	for _, line := range decisionLines(intent) {
		if strings.Contains(line, statement[refs[0][0]:refs[0][1]]) {
			if found != "" {
				return ""
			}
			found = line
		}
	}
	if found != "" && strings.HasSuffix(found, suffix) {
		return found
	}
	// The checker can render an omitted constraint as "(constraint: none)".
	// Accept this placeholder only when the rest of the reported line is exact.
	end := refs[0][1]
	if tail, ok := strings.CutPrefix(statement[end:], " (constraint: none)"); ok && found == statement[:end]+tail {
		return found
	}
	return ""
}

// decisionCheck makes one fresh read-only call on the candidate intent.md and returns the
// feedback lines, nil when the candidate may go on.
func (sh *shaping) decisionCheck(ctx context.Context, intent string) ([]string, error) {
	evidence, err := sh.decisionEvidence(intent)
	if err != nil {
		return nil, err
	}
	return sh.decisionCheckWithEvidence(ctx, intent, evidence)
}

func (sh *shaping) decisionCheckWithEvidence(ctx context.Context, intent, evidence string) ([]string, error) {
	intent, normalizedMarks := sh.normalizedAssumptions(intent)
	earlier := sh.earlier
	if earlier == "" {
		earlier = "none"
	}
	input := "Slug: " + sh.slug + "\n\n# Request\n\n" + sh.request + "\n\n# Earlier questions and answers\n\n" + earlier + "\n\n# Candidate intent.md\n\n" + decisionIntent(intent) + evidence
	// The model's answer for a byte-identical input is reused within this run: no new model or
	// executor call. Everything computed from the answer still runs per submission.
	key := ContentHash([]byte(input))
	args, reused := sh.decisionAnswers.get(key)
	if !reused {
		var err error
		if args, err = sh.askDecisionCheck(ctx, input); err != nil {
			return nil, err
		}
	}
	if problems := requestContradictions(args, sh.request); len(problems) > 0 {
		var files []string
		for p := range sh.originals {
			files = append(files, p)
		}
		return nil, requestContradictionDiagnostic(sh.root, sh.slug, problems, files)
	}
	items, err := parseDecisionCheck(args)
	if err != nil {
		return nil, err
	}
	if !reused {
		sh.decisionAnswers.put(key, args)
	}
	locked := map[string]bool{}
	if sh.ledger != nil {
		for _, d := range sh.ledger.standing() {
			locked[decisionLineKey(d.intentLine())] = true
		}
	}
	refusedStatements := maps.Clone(sh.refusedStatements)
	event, lines, marks, notes := decisionResolveRepeated(items, sh.request, intent, locked, sh.keepExisting, func(statement string) string {
		key := normalizeWhitespace(statement)
		if first, ok := refusedStatements[key]; ok {
			if first < sh.submissions {
				return fmt.Sprintf("note: this statement is unchanged since submission %d and was refused for the same reason; change the statement itself, not the text around it", first)
			}
			return ""
		}
		if refusedStatements == nil {
			refusedStatements = map[string]int{}
		}
		refusedStatements[key] = sh.submissions
		return ""
	})
	publishModelCheck(ctx, func() {
		sh.refusedStatements = refusedStatements
		sh.pendingMarks = normalizedMarks
		sh.ev.Record(event)
		sh.noteGuaranteeConflicts(items)
		sh.noteOwnerChoice(event)
		sh.pendingMarks = append(sh.pendingMarks, marks...)
		sh.notes = append(sh.notes, notes...)
	})
	return lines, nil
}

// decisionCrashRe matches a statement that says what happens after a crash.
var decisionCrashRe = regexp.MustCompile(`(?i)\bcrash`)

// guaranteeConflict is a contradiction between an explicit guarantee of the request and a draft
// Decision about a crash that two submissions of one run reported.
type guaranteeConflict struct {
	requestValue, intentValue string
}

// noteGuaranteeConflicts counts, once per submission, each contradicts item of the decision check
// whose request_value is an explicit guarantee and whose statement mentions a crash. The same
// guarantee value reported by a second submission of the run is the repeated conflict: the
// shaper is not asked to rewrite it again, the caller is asked (guaranteeConflict.question).
func (sh *shaping) noteGuaranteeConflicts(items []decisionItem) {
	for _, it := range items {
		if it.verdict != "contradicts" || !decisionGuaranteeRe.MatchString(it.requestValue) || !decisionCrashRe.MatchString(it.statement) {
			continue
		}
		key := strings.ToLower(normalizeNotation(it.requestValue))
		first, seen := sh.guaranteeReports[key]
		if !seen {
			if sh.guaranteeReports == nil {
				sh.guaranteeReports = map[string]int{}
			}
			sh.guaranteeReports[key] = sh.submissions
			continue
		}
		if first != sh.submissions && sh.guaranteeAsk == nil {
			sh.guaranteeAsk = &guaranteeConflict{requestValue: normalizeNotation(it.requestValue), intentValue: normalizeNotation(it.intentValue)}
			sh.ev.Record(map[string]any{"event": "guarantee_conflict_escalated", "request_value": it.requestValue, "intent_value": it.intentValue,
				"first_submission": first, "submission": sh.submissions})
		}
	}
}

// question is the one question for the caller after a repeated guarantee conflict: which
// crash behavior is required. Neither option is recommended.
func (c *guaranteeConflict) question() map[string]any {
	text := fmt.Sprintf("The request requires the guarantee %q, but the draft states %q for what happens after a crash. After a crash during a delivery that was not confirmed, which behavior is required?", c.requestValue, c.intentValue)
	if c.intentValue == "" {
		text = fmt.Sprintf("The request requires the guarantee %q, but the draft states a weaker behavior for what happens after a crash. After a crash during a delivery that was not confirmed, which behavior is required?", c.requestValue)
	}
	return map[string]any{
		"question": text,
		"kind":     "product",
		"options": []any{
			map[string]any{"label": "Retry the unconfirmed delivery (it may then arrive more than once)", "recommended": false},
			map[string]any{"label": "Leave the unconfirmed delivery unresent (it may then not arrive at all)", "recommended": false},
		},
	}
}

// ownerChoice is a product choice the request reserves for the owner that a Decision picked or
// left open: the shaper cannot settle it by rewriting.
type ownerChoice struct {
	alternatives []string
	quote        string
}

// noteOwnerChoice sets the caller question for the first grounded overrides item of case (b),
// one that names at least two alternatives: the event's final verdict is overrides only for an
// item whose statement and request quote are grounded.
func (sh *shaping) noteOwnerChoice(event map[string]any) {
	if sh.ownerAsk != nil {
		return
	}
	items, _ := event["items"].([]any)
	for _, raw := range items {
		m, _ := raw.(map[string]any)
		alts, _ := m["alternatives"].([]string)
		if m["verdict"] != "overrides" || len(alts) == 0 {
			continue
		}
		var labels []string
		for _, a := range alts {
			if a = normalizeWhitespace(a); a != "" && !slices.Contains(labels, a) {
				labels = append(labels, a)
			}
		}
		if len(labels) < 2 {
			continue
		}
		quotes, _ := m["request_quotes"].([]string)
		quote := ""
		if len(quotes) > 0 {
			quote = quotes[0]
		}
		sh.ownerAsk = &ownerChoice{alternatives: labels, quote: quote}
		sh.ev.Record(map[string]any{"event": "owner_choice_escalated", "alternatives": labels, "request_quote": quote, "submission": sh.submissions})
		return
	}
}

// question is the one question for the caller: which alternative the owner wants. No option is
// recommended.
func (c *ownerChoice) question() map[string]any {
	options := make([]any, len(c.alternatives))
	for i, a := range c.alternatives {
		options[i] = map[string]any{"label": a, "recommended": false}
	}
	text := "The request leaves a product choice to the owner and does not delegate it to Kogen. Which behavior is wanted?"
	if c.quote != "" {
		text = fmt.Sprintf("The request leaves a product choice to the owner and does not delegate it to Kogen (%q). Which behavior is wanted?", c.quote)
	}
	return map[string]any{"question": text, "kind": "product", "options": options}
}

// askDecisionCheck gives the decision check's input to the model, or to the external executor, and
// returns the arguments of its answer.
func (sh *shaping) askDecisionCheck(ctx context.Context, input string) (map[string]any, error) {
	var args map[string]any
	sh.decisionChecks++
	if sh.ext != nil {
		x, err := startExternal(ctx, sh.ext, sh.extMax, sh.repo, sh.root, sh.s.Getenv("HOME"),
			fmt.Sprintf("%s/executor-decision-%d", sh.ev.Dir, sh.decisionChecks), sh.slug, sh.role, sh.withRules(decisionInstructions)+"\n\n"+input, "", mustJSON(decisionSchema()), sh.ev, sh.evidence, nil)
		if err != nil {
			return nil, err
		}
		defer x.close()
		sh.progress("kogen: checking the stated decisions")
		started := time.Now()
		res, err := x.round(ctx, "")
		sh.bareProgress(fmt.Sprintf("kogen: decision check finished (%d s)", int64(time.Since(started)/time.Second)))
		sh.decisionRounds += x.rounds
		if err != nil {
			return nil, err
		}
		if res.Ending != executor.EndFinish {
			return nil, decisionInvalid("the session ended without a result")
		}
		if args, err = submissionArgs(res.Structured); err != nil {
			return nil, decisionInvalid("not a JSON object")
		}
	} else {
		sh.progress("kogen: checking the stated decisions")
		revision, err := CurrentRevision(sh.repo)
		if err != nil {
			return nil, err
		}
		cacheID := startConversation(sh.ev, "decision-check")
		req := conversationRequest(provider.Request{
			Role: ProviderRole(sh.role), Instructions: sh.withRules(decisionInstructions),
			Input: []any{map[string]any{"role": "user", "content": input}}, Tools: []any{decisionToolDef()},
			Scope: sh.ev.Dir, Context: map[string]any{"phase": "shape", "role": "shape", "slug": sh.slug},
		}, cacheID)
		call := sh.ev.BeginCall("shape", "", revision.Map(), "decision check", sh.role).Sized(sh.client, req)
		t0 := time.Now()
		resp, err := sh.client.Respond(ctx, sh.s, req, call)
		call.End(resp, err)
		if err != nil {
			if e, ok := sys.AsError(err); ok && e.Class == "provider" {
				return nil, sh.providerFailed(e)
			}
			return nil, err
		}
		sh.progress(fmt.Sprintf("kogen: decision check response %s wall_ms=%d", resp.Usage.Line(), time.Since(t0).Milliseconds()))
		sh.decisionUsage = sh.decisionUsage.Add(resp.Usage)
		calls := tools.Calls(resp.Items)
		if len(calls) != 1 || calls[0].Name != SubmitDecisionCheckTool {
			return nil, decisionInvalid("expected one " + SubmitDecisionCheckTool + " call")
		}
		args = calls[0].Args()
	}
	return args, nil
}

// decisionAnswerCache remembers the model's answer to each decision-check input of one Shape run.
type decisionAnswerCache struct {
	mu      sync.Mutex
	answers map[string]map[string]any
}

func (c *decisionAnswerCache) get(key string) (map[string]any, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	args, ok := c.answers[key]
	return args, ok
}

func (c *decisionAnswerCache) put(key string, args map[string]any) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.answers == nil {
		c.answers = map[string]map[string]any{}
	}
	c.answers[key] = args
}

// markedStatement reports whether every occurrence of the statement in intent.md (compared
// after whitespace normalisation) has an assumption or settled-answer marker on every intent.md line
// it spans: the decision check does not count such a statement as a problem. A statement that
// does not occur in intent.md is not marked.
func markedStatement(intent, statement string) bool {
	needle := normalizeWhitespace(statement)
	if needle == "" {
		return false
	}
	lines := strings.Split(intent, "\n")
	marked := make([]bool, len(lines))
	var text []byte
	var lineOf []int
	pendingSpace := false
	for i, line := range lines {
		marked[i] = strings.Contains(line, "(assumption:") || strings.Contains(line, "(source: answer ")
		for j := 0; j < len(line); j++ {
			if c := line[j]; c == ' ' || c == '\t' || c == '\r' {
				pendingSpace = true
				continue
			}
			if pendingSpace && len(text) > 0 {
				text = append(text, ' ')
				lineOf = append(lineOf, i)
			}
			pendingSpace = false
			text = append(text, line[j])
			lineOf = append(lineOf, i)
		}
		pendingSpace = true
	}
	found := false
	hay := string(text)
	for from := 0; ; {
		k := strings.Index(hay[from:], needle)
		if k < 0 {
			return found
		}
		found = true
		start, end := from+k, from+k+len(needle)-1
		for l := lineOf[start]; l <= lineOf[end]; l++ {
			if !marked[l] {
				return false
			}
		}
		from = start + 1
	}
}

// decisionIntent projects only this check's scope. Feasibility remains in the
// published package and is still read by readiness and the contract reviewer.
// Respect fenced examples: a heading inside one is contract text, not a section.
func decisionIntent(intent string) string {
	var out []string
	evidence := false
	var fence byte
	width := 0
	for _, line := range strings.Split(intent, "\n") {
		text := strings.TrimSpace(line)
		if fence == 0 && strings.HasPrefix(text, "## ") {
			evidence = strings.TrimSpace(strings.TrimPrefix(text, "## ")) == "Feasibility"
			if evidence {
				out = append(out, "## Feasibility", "[Evidence checked separately.]")
			}
		}
		if !evidence {
			out = append(out, line)
		}
		if len(text) >= 3 && (text[0] == '`' || text[0] == '~') {
			n := 0
			for n < len(text) && text[n] == text[0] {
				n++
			}
			if fence == 0 && n >= 3 {
				fence, width = text[0], n
			} else if fence == text[0] && n >= width && strings.TrimSpace(text[n:]) == "" {
				fence, width = 0, 0
			}
		}
	}
	return strings.Join(out, "\n")
}

var evidenceRe = regexp.MustCompile(`\(evidence: [^)]*\S[^)]*\)`)

var (
	assumptionVariantRe = regexp.MustCompile(`(?i)[(\[](?:assumption|assumed|assuming)\s*[:\-\x{2013}\x{2014}]\s*([^()\[\]]*\S)\s*[)\]]`)
)

// normalizeAssumptionForm rewrites a recognisable assumption stated in a wrong place or wording
// ([assumption: x], (Assumed: x), (assumption - x), or after the source tag) into
// (assumption: x) before the trailing source tag. It reports false when the line is already
// canonical, states no assumption, or states more than one.
func normalizeAssumptionForm(line string) (string, bool) {
	matches := assumptionVariantRe.FindAllStringSubmatchIndex(line, -1)
	if len(matches) != 1 {
		return "", false
	}
	m := matches[0]
	text := strings.TrimSpace(line[m[2]:m[3]])
	canonical := "(assumption: " + text + ")"
	body := strings.TrimRight(line[:m[0]]+line[m[1]:], " \t\r")
	loc := sourceTagRe.FindStringIndex(body)
	if loc == nil {
		return "", false
	}
	tag := strings.TrimSpace(body[loc[0]:])
	out := strings.TrimRight(body[:loc[0]], " \t") + " " + canonical + " " + tag
	if out == line {
		return "", false
	}
	return out, true
}

// normalizedAssumptions is the intent with every Decisions line's assumption put in its
// canonical form, and the rewrites to apply to intent.md. A recorded decision's line is kept.
func (sh *shaping) normalizedAssumptions(intent string) (string, []assumptionMark) {
	locked := map[string]bool{}
	if sh.ledger != nil {
		for _, d := range sh.ledger.standing() {
			locked[decisionLineKey(d.intentLine())] = true
		}
	}
	var marks []assumptionMark
	for _, line := range decisionLines(intent) {
		if locked[decisionLineKey(line)] {
			continue
		}
		if fixed, ok := normalizeAssumptionForm(line); ok && strings.Contains(intent, line) {
			intent = strings.Replace(intent, line, fixed, 1)
			marks = append(marks, assumptionMark{line: line, marked: fixed, assumption: assumptionVariantRe.FindStringSubmatch(line)[1]})
		}
	}
	return intent, marks
}

var (
	assumptionMarkerRe  = regexp.MustCompile(`(?i)[(\[]\s*assum`)
	canonicalAssumption = regexp.MustCompile(`\(assumption: [^()]*\S[^()]*\) \(source: (?:request|answer \d+)\)\s*$`)
	quoteNotation       = strings.NewReplacer("`", "", `"`, "", "'", "", "\u201c", "", "\u201d", "", "\u2018", "", "\u2019", "")
)

// malformedAssumption is whether the line carries an assumption marker that is not the
// canonical (assumption: ...) before the trailing source tag.
func malformedAssumption(line string) bool {
	return assumptionMarkerRe.MatchString(line) && !canonicalAssumption.MatchString(line)
}

// statementLine is the intent.md line the statement occurs in, or the statement itself.
func statementLine(intent, statement string) string {
	for _, line := range strings.Split(intent, "\n") {
		if containsNormalized(line, statement) {
			return line
		}
	}
	return statement
}

// literalForm is the text compared by the literal check: leading list dash and trailing source
// tag removed, whitespace normalised, quotes and backticks dropped.
func literalForm(s string) string {
	s = sourceTagRe.ReplaceAllString(strings.TrimSpace(s), "")
	s = strings.TrimPrefix(strings.TrimSpace(s), "- ")
	return normalizeWhitespace(quoteNotation.Replace(s))
}

// requestStates is whether the request says the statement literally: its normalised text
// occurs in the request or equals one of its own request quotes.
func requestStates(request, statement string, quotes []string) bool {
	text := literalForm(statement)
	if text == "" {
		return false
	}
	if strings.Contains(literalForm(request), text) {
		return true
	}
	for _, q := range quotes {
		if literalForm(q) == text && containsNormalized(request, q) {
			return true
		}
	}
	return false
}
