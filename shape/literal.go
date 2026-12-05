package shape

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/KogenAI/kogen-coordinator/project"
	"github.com/KogenAI/kogen-executor/executor"
	"github.com/KogenAI/kogen-loop/provider"
	"github.com/KogenAI/kogen-loop/sys"
	"github.com/KogenAI/kogen-loop/tools"
	"github.com/KogenAI/kogen-verification/verify"
)

// SubmitLiteralCheckTool is the one tool of the literal check call.
const SubmitLiteralCheckTool = "submit_literal_check"

const literalInstructions = `You check that one candidate Intent package carries the exact literal values that the feature request and the settled answers require. You see the request, the settled answers and the complete candidate package (intent.md, acceptance.feature, its model and its step files). Read-only: do not use any tool except ` + SubmitLiteralCheckTool + `.

List every literal value that the request or a settled answer explicitly requires. Give one item for each, with:
- literal: the value, copied exactly;
- source: request, answer <n> (question n of the latest round of answers) or round <r> answer <n> (question n of an earlier round r);
- source_quote: the passage of that source that requires it, copied exactly;
- status: required, superseded, informal or secret;
- package_value: the value that the package uses in its place, empty when there is none;
- why: one short reason.
Every item carries every field, including status; a field with nothing to say is the empty string, never omitted.
A required literal is a value that the request or a settled answer explicitly requires the implementation or an example to use exactly, such as a path, command, name, identifier, number or example input; descriptive text that may be paraphrased is not a literal.
Give status superseded for a value that the request or a later answer explicitly replaces, and status secret for secret material such as a password, token, key or credential; for secret material leave literal, source_quote, package_value and why empty.
Copy each literal exactly as its source writes it, with source_quote copied exactly from that source and containing the literal; Kogen itself compares each literal with the package byte for byte.
Give status informal for a value that appears only in informal background, an aside or an example the source marks optional; Kogen never demands an informal value.
This check covers the requested product behavior and examples, not the procedure used to shape the Intent. A command, tool name, parameter or artifact handle mentioned only in instructions to the shaper (inspect, probe, generate, retain or submit) is not a product literal: give it status informal. Those process instructions can still be mandatory for Shape to execute; they do not require the Intent to describe or prove Shape's tool calls. If the requested product itself exposes that same name or value, it remains required. For example, "use a probe with capture_output=true and propose_files from_probe to prepare the proof" imposes no such product literals, while "add a probe parameter named capture_output" requires capture_output in the product contract.
An executable command may be represented by an equivalent argv or process API. When the product must execute a command, list its required executable and argument values separately; do not require one contiguous shell spelling, shell quotes or spacing when the package uses the same argument values in an array. For example, executing git status --porcelain through an argv array preserves git, status and --porcelain. A missing or changed required argument still fails. If the product must display a specified literal command or text, preserve that complete requested display exactly; a correct execution elsewhere does not supply missing display text.
Answer by calling ` + SubmitLiteralCheckTool + `.`

// literalUnknownReason is the reason of the literal check event and progress line of a shaping
// whose original request is not available.
const literalUnknownReason = "the original request is not available"

func literalSchema() map[string]any {
	s := map[string]any{"type": "string"}
	item := map[string]any{
		"type": "object",
		"properties": map[string]any{
			"literal":       s,
			"source":        s,
			"source_quote":  s,
			"package_value": s,
			"why":           map[string]any{"type": "string", "description": "Present on every item, never omitted; the empty string when there is nothing to say."},
			"status": map[string]any{"type": "string", "enum": []any{"required", "superseded", "informal", "secret"},
				"description": "Present on every item, never omitted."},
		},
		"required":             []any{"literal", "source", "source_quote", "package_value", "why", "status"},
		"additionalProperties": false,
	}
	return map[string]any{
		"type":                 "object",
		"properties":           map[string]any{"items": map[string]any{"type": "array", "items": item}},
		"required":             []any{"items"},
		"additionalProperties": false,
	}
}

func literalToolDef() map[string]any {
	return map[string]any{
		"type": "function", "name": SubmitLiteralCheckTool, "strict": true,
		"description": "Submit the literal check: one item per literal value that the request or a settled answer requires, with its source, quote, status and the value the package uses in its place.",
		"parameters":  literalSchema(),
	}
}

func literalInvalid(why string) error {
	return sys.Fail("shape", "literal_check_invalid", "the literal check answer is not a valid "+SubmitLiteralCheckTool+" payload ("+why+"); nothing was published", 1)
}

type literalItem struct {
	literal, source, quote, packageValue, why, status string
}

func parseLiteralCheck(args map[string]any) ([]literalItem, error) {
	list, ok := args["items"].([]any)
	if !ok {
		return nil, literalInvalid("items must be a list")
	}
	if len(args) != 1 {
		return nil, literalInvalid("the payload has fields other than items")
	}
	items := []literalItem{}
	malformed := 0
	firstProblem := ""
	for i, raw := range list {
		var it literalItem
		problem := ""
		m, ok := raw.(map[string]any)
		if !ok {
			problem = "must be an object"
		} else {
			fields := []string{"literal", "source", "source_quote", "package_value", "why", "status"}
			for _, field := range fields {
				value, exists := m[field]
				if !exists {
					problem = field + " is missing"
					break
				}
				text, ok := value.(string)
				if !ok {
					problem = field + " must be a string"
					break
				}
				switch field {
				case "literal":
					it.literal = text
				case "source":
					it.source = text
				case "source_quote":
					it.quote = text
				case "package_value":
					it.packageValue = text
				case "why":
					it.why = text
				case "status":
					it.status = text
				}
			}
			if problem == "" {
				var unknown []string
				for field := range m {
					if !slices.Contains(fields, field) {
						unknown = append(unknown, field)
					}
				}
				if len(unknown) > 0 {
					slices.Sort(unknown)
					problem = "unknown field " + unknown[0]
				}
			}
			if problem == "" && !slices.Contains([]string{"required", "superseded", "informal", "secret"}, it.status) {
				problem = "status must be one of required, superseded, informal, secret"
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
		return nil, literalInvalid(firstProblem)
	}
	return items, nil
}

// literalSources are the texts the literal check's sources name: "request", "answer <n>" for
// question n of the latest round and "round <r> answer <n>" for question n of an earlier round
// r. An answer's text is its resolved answer; an unanswered question has no entry.
func literalSources(request string, rounds []map[string]any) map[string]string {
	sources := map[string]string{"request": request}
	for r, round := range rounds {
		answers := answersOf(round)
		for i, q := range questionsOf(round) {
			text, ok := resolvedAnswer(q, answers[strconv.Itoa(i+1)])
			if !ok {
				continue
			}
			if r == len(rounds)-1 {
				sources[fmt.Sprintf("answer %d", i+1)] = text
			} else {
				sources[fmt.Sprintf("round %d answer %d", r+1, i+1)] = text
			}
		}
	}
	return sources
}

// resolvedAnswer is an answer's text: the label of the option that a single letter a-z selects,
// else the text as given; false when the question is unanswered.
func resolvedAnswer(question map[string]any, answer any) (string, bool) {
	text, ok := answer.(string)
	if !ok || text == "" {
		return "", false
	}
	if letterAnswer.MatchString(text) {
		if opts := optionsOf(question); int(text[0]-'a') < len(opts) {
			return textOf(opts[text[0]-'a']["label"]), true
		}
	}
	return text, true
}

// literalAnswersText is the answers section of the literal check input.
func literalAnswersText(rounds []map[string]any) string {
	var lines []string
	for r, round := range rounds {
		answers := answersOf(round)
		for i, q := range questionsOf(round) {
			text, ok := resolvedAnswer(q, answers[strconv.Itoa(i+1)])
			if !ok {
				continue
			}
			if r == len(rounds)-1 {
				lines = append(lines, fmt.Sprintf("answer %d: %s", i+1, text))
			} else {
				lines = append(lines, fmt.Sprintf("round %d answer %d: %s", r+1, i+1, text))
			}
		}
	}
	if len(lines) == 0 {
		return "(none)"
	}
	return strings.Join(lines, "\n")
}

type packageFile struct{ path, content string }

// literalInput is the user input of the literal check.
func literalInput(slug, request string, rounds []map[string]any, files []packageFile) string {
	var b strings.Builder
	b.WriteString("Slug: " + slug + "\n\n# Request\n\n" + request + "\n\n# Answers\n\n" + literalAnswersText(rounds) + "\n\n# Candidate package\n\n")
	for _, f := range files {
		b.WriteString("## " + f.path + "\n\n" + f.content + "\n\n")
	}
	return b.String()
}

// candidatePackage reads the files of the candidate package as written to the checkout: the
// Intent's intent.md, its acceptance.feature, its model file when Model: names one, then every
// other Acceptance: path in its listed order, each once.
func (sh *shaping) candidatePackage() ([]packageFile, error) {
	intent, err := project.LoadIntent(sh.root, sh.slug)
	if err != nil {
		return nil, err
	}
	paths := []string{project.IntentMDPath(sh.slug), project.FeaturePath(sh.slug)}
	if intent.Model != nil && !intent.Model.None && intent.Model.Path != "" {
		paths = append(paths, intent.Model.Path)
	}
	paths = append(paths, intent.Acceptance...)
	var files []packageFile
	seen := map[string]bool{}
	for _, p := range paths {
		if seen[p] {
			continue
		}
		seen[p] = true
		b, err := os.ReadFile(filepath.Join(sh.root, p))
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return nil, err
		}
		files = append(files, packageFile{p, string(b)})
	}
	return files, nil
}

// provenanceParagraph is a request paragraph that is only a provenance statement: one line that
// starts with the kind of record it names (a Studio issue, ticket, blueprint or plan) and has no
// code span, so it shows no output and asks for nothing to be displayed.
var provenanceParagraph = regexp.MustCompile("(?i)^(studio\\s+)?(issue|ticket|blueprint|plan)\\s+[^\\s`]+[^`\\n]*$")

var blankLines = regexp.MustCompile(`\n\s*\n`)

var softWrapBreak = regexp.MustCompile(`[ \t]*\r?\n[ \t]*`)

// softWrapVariant is literal with each soft-wrapped line break and its surrounding spaces
// replaced by one space; false when the literal has no line break or has a blank line (a real
// paragraph break).
func softWrapVariant(literal string) (string, bool) {
	if !strings.Contains(literal, "\n") || blankLines.MatchString(literal) {
		return "", false
	}
	return softWrapBreak.ReplaceAllString(literal, " "), true
}

// provenanceOnly is whether literal is an id (it has a digit) that the request gives only in
// provenance paragraphs: every request paragraph that contains it is one. An id that a request
// line also shows as output, in a code span or in any other sentence, is a product literal.
func provenanceOnly(request, literal string) bool {
	if !strings.ContainsAny(literal, "0123456789") {
		return false
	}
	found := false
	for _, p := range blankLines.Split(request, -1) {
		if !strings.Contains(p, literal) {
			continue
		}
		if !provenanceParagraph.MatchString(strings.TrimSpace(p)) {
			return false
		}
		found = true
	}
	return found
}

func literalProblemLine(it literalItem, red *verify.Redactor) string {
	r := red.Redact
	if it.status == "changed" {
		return fmt.Sprintf("literal: %s | source: %s | source_quote: \"%s\" | status: changed | package_value: %s | why: %s",
			r(it.literal), r(it.source), r(it.quote), r(it.packageValue), r(it.why))
	}
	if strings.TrimSpace(it.packageValue) != "" {
		return fmt.Sprintf("literal: %s | source: %s | source_quote: \"%s\" | status: missing | package_value: %s | why: %s",
			r(it.literal), r(it.source), r(it.quote), r(it.packageValue), r(it.why))
	}
	return fmt.Sprintf("literal: %s | source: %s | source_quote: \"%s\" | status: missing | why: %s",
		r(it.literal), r(it.source), r(it.quote), r(it.why))
}

// literalOutcome applies Kogen's rules to the model's items: the final status of each, the
// event, and the feedback lines (nil when no problem).
func literalOutcome(items []literalItem, sources map[string]string, files []packageFile, red *verify.Redactor) (map[string]any, []string) {
	inPackage := func(s string) bool {
		for _, f := range files {
			if strings.Contains(f.content, s) {
				return true
			}
		}
		return false
	}
	softWrapped := func(s string) bool {
		v, ok := softWrapVariant(s)
		return ok && inPackage(v)
	}
	counts := map[string]int{}
	events := make([]any, len(items))
	var problems []string
	for i := range items {
		it := &items[i]
		src, hasSource := sources[it.source]
		switch {
		case it.status == "secret" || red.Redact(it.literal) != it.literal ||
			(hasSource && strings.Contains(src, it.literal) && !strings.Contains(red.Redact(src), it.literal)):
			it.status = "secret"
		case strings.TrimSpace(it.literal) == "" || !hasSource || !strings.Contains(src, it.quote) || !strings.Contains(it.quote, it.literal):
			it.status = "unverified"
		case it.status == "superseded" || it.status == "informal":
		case it.status == "required" && it.source == "request" && provenanceOnly(src, it.literal):
			// An id that the request gives only to say which Studio record it comes from.
			it.status = "informal"
		case inPackage(it.literal):
			it.status = "present"
		case softWrapped(it.literal):
			it.status = "present"
		case strings.TrimSpace(it.packageValue) != "" && it.packageValue != it.literal && inPackage(it.packageValue):
			it.status = "changed"
		default:
			it.status = "missing"
		}
		counts[it.status]++
		if it.status == "secret" {
			events[i] = map[string]any{"source": red.Redact(it.source), "status": "secret"}
			continue
		}
		events[i] = map[string]any{"literal": red.Redact(it.literal), "source": red.Redact(it.source), "source_quote": red.Redact(it.quote),
			"status": it.status, "package_value": red.Redact(it.packageValue), "why": red.Redact(it.why)}
		if it.status == "missing" || it.status == "changed" {
			problems = append(problems, literalProblemLine(*it, red))
		}
	}
	event := map[string]any{"event": "literal_check", "status": "compared", "present": counts["present"], "missing": counts["missing"],
		"changed": counts["changed"], "superseded": counts["superseded"], "informal": counts["informal"], "secret": counts["secret"],
		"unverified": counts["unverified"], "items": events}
	if len(problems) == 0 {
		return event, nil
	}
	head := fmt.Sprintf("Literal check: %d required literal values are not carried exactly by the package; copy each value byte for byte into the Intent or its acceptance where the Intent uses it (descriptive text may stay paraphrased), or restore the substituted value:", len(problems))
	return event, append([]string{head}, problems...)
}

// literalCheck makes one fresh read-only call on the request, the settled answers and the
// complete candidate package, and returns the feedback lines, nil when the candidate may go on.
// With no original request it compares nothing and records unknown.
func (sh *shaping) literalCheck(ctx context.Context) ([]string, error) {
	if strings.TrimSpace(sh.request) == "" {
		publishModelCheck(ctx, func() {
			sh.ev.Record(map[string]any{"event": "literal_check", "status": "unknown", "reason": literalUnknownReason})
			sh.progress("kogen: request literal check unknown: " + literalUnknownReason + "; required literals were not compared")
		})
		return nil, nil
	}
	files, err := sh.candidatePackage()
	if err != nil {
		return nil, err
	}
	input := literalInput(sh.slug, sh.request, sh.rounds, files)
	var args map[string]any
	sh.literalChecks++
	if sh.ext != nil {
		x, err := startExternal(ctx, sh.ext, sh.extMax, sh.repo, sh.root, sh.s.Getenv("HOME"),
			fmt.Sprintf("%s/executor-literal-%d", sh.ev.Dir, sh.literalChecks), sh.slug, sh.role, sh.withRules(literalInstructions)+"\n\n"+input, "", mustJSON(literalSchema()), sh.ev, sh.evidence, nil)
		if err != nil {
			return nil, err
		}
		defer x.close()
		sh.progress("kogen: checking the required literals")
		started := time.Now()
		res, err := x.round(ctx, "")
		sh.bareProgress(fmt.Sprintf("kogen: literal check finished (%d s)", int64(time.Since(started)/time.Second)))
		sh.literalRounds += x.rounds
		if err != nil {
			return nil, err
		}
		if res.Ending != executor.EndFinish {
			return nil, literalInvalid("the session ended without a result")
		}
		if args, err = submissionArgs(res.Structured); err != nil {
			return nil, literalInvalid("not a JSON object")
		}
	} else {
		sh.progress("kogen: checking the required literals")
		revision, err := CurrentRevision(sh.repo)
		if err != nil {
			return nil, err
		}
		cacheID := startConversation(sh.ev, "literal-check")
		req := conversationRequest(provider.Request{
			Role: ProviderRole(sh.role), Instructions: sh.withRules(literalInstructions),
			Input: []any{map[string]any{"role": "user", "content": input}}, Tools: []any{literalToolDef()},
			Scope: sh.ev.Dir, Context: map[string]any{"phase": "shape", "role": "shape", "slug": sh.slug},
		}, cacheID)
		call := sh.ev.BeginCall("shape", "", revision.Map(), "literal check", sh.role).Sized(sh.client, req)
		t0 := time.Now()
		resp, err := sh.client.Respond(ctx, sh.s, req, call)
		call.End(resp, err)
		if err != nil {
			if e, ok := sys.AsError(err); ok && e.Class == "provider" {
				return nil, sh.providerFailed(e)
			}
			return nil, err
		}
		sh.progress(fmt.Sprintf("kogen: literal check response %s wall_ms=%d", resp.Usage.Line(), time.Since(t0).Milliseconds()))
		sh.literalUsage = sh.literalUsage.Add(resp.Usage)
		calls := tools.Calls(resp.Items)
		if len(calls) != 1 || calls[0].Name != SubmitLiteralCheckTool {
			return nil, literalInvalid("expected one " + SubmitLiteralCheckTool + " call")
		}
		args = calls[0].Args()
	}
	items, err := parseLiteralCheck(args)
	if err != nil {
		return nil, err
	}
	items = withRequestLiterals(sh.request, items)
	home := sh.s.Getenv("HOME")
	if home == "" {
		home, _ = os.UserHomeDir()
	}
	red := verify.NewRedactor(sh.s.Env, home)
	sources := literalSources(sh.request, sh.rounds)
	event, noted := literalOutcome(items, sources, files, red)
	// Only a literal the request itself writes as code refuses. A literal the model alone lists
	// is compared and recorded but never refuses: judged on 3-5 Dec, the model's own items were
	// wrong in 5 of the 6 Shapes they ended (a signature written as a declaration, a renamed
	// helper, the repository name, a package prefix, names the request only forbids).
	code := map[string]bool{}
	for _, d := range requestLiterals(sh.request) {
		code[d.literal] = true
	}
	var refusing []literalItem
	for _, it := range items {
		if code[it.literal] {
			refusing = append(refusing, it)
		}
	}
	_, lines := literalOutcome(refusing, sources, files, red)
	event["refusing"] = max(len(lines)-1, 0)
	publishModelCheck(ctx, func() {
		sh.ev.Record(event)
		if n := max(len(noted)-1, 0) - max(len(lines)-1, 0); n > 0 {
			sh.progress(fmt.Sprintf("kogen: literal check noted %d literal(s) the model listed and the package does not carry exactly; recorded, not refused", n))
		}
	})
	return lines, nil
}
