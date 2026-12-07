package shape

import (
	"fmt"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/KogenAI/kogen-coordinator/project"
	"github.com/KogenAI/kogen-loop/sys"
)

// The request check is the model-free first step of a new `kogen intent shape`: it reads the
// request text and the checkout, and spends no provider request, shaper round or Kogen check.
// It has five findings, each with one treatment. Shape never refuses what it can handle itself:
//
//   - the request names a protected file as something to edit: the demand is removed, a line says
//     the change must not touch the file, and the repaired text replaces the request;
//   - a scenario name (the text before `Outcome:`) is longer than requestNameLimit characters: the
//     name is its first sentence, the rest stays in the request as context, and a line says so;
//     only a first sentence that is itself longer than requestNameLimit is refused;
//   - a scenario states no observable outcome: not refused; the shaper is told in the scenario
//     notes (requestScenarioNotes) that the acceptance must state what a user can observe, because
//     project.CheckIntent refuses a scenario of acceptance.feature that has no Then step;
//   - two scenarios have the same observable outcome, or a `Depends-on:` line names an Intent no
//     commit of HEAD carries as `Kogen-Intent:`: the request is refused, naming the request line
//     of each scenario.
//
// Scenarios are the numbered items under an `## Acceptance` heading, each stating its observable
// outcome after `Outcome:` or in a sentence that states a result; a paragraph after the list is a
// note, not part of the last scenario (see requestScenarios); the text before `Outcome:` is the
// scenario's name, which
// acceptance.feature must declare exactly (explicitBoundaryProblems). Referenced paths are
// backticked tokens with a `/` or a file extension, except a qualified identifier such as
// `executor.Input`; they are used only to find protected files. Whether a referenced path
// exists is not checked: the change may create it, a test may create it in a fixture, or the
// token may not be a path; Shape's model gates see a wrong path.

var (
	requestHeadingRe = regexp.MustCompile(`^\s{0,3}#{1,6}\s+(.*?)\s*#*\s*$`)
	requestItemRe    = regexp.MustCompile(`^\s*(\d+)[.)]\s+(.*)$`)
	requestOutcomeRe = regexp.MustCompile(`(?is)\boutcome:\s*(.*)$`)
	// requestObservableRe recognises a sentence that states a result a user can observe, for a
	// scenario that does not say `Outcome:`: a result sentence, a passive observable verb, or an
	// active one such as returns, prints, records, exits, equals, shows, reports, writes.
	requestObservableRe = regexp.MustCompile(`(?i)\b(?:the\s+results?\s+(?:is|are)|results?\s+in|(?:is|are|was|were|be)\s+(?:not\s+)?(?:printed|refused|rejected|returned|recorded|written|shown|reported|logged|displayed|made|stored|exited)|(?:returns?|prints?|records?|exits?|equals?|shows?|reports?|writes?|outputs?|refuses?|rejects?|logs?|displays?|emits?|contains?|produces?|gets|receives?|sees?)\b)`)
	requestWrongImplRe  = regexp.MustCompile(`(?i)\bwrong-implementation\b.*$`)
	requestBacktickRe   = regexp.MustCompile("`([^`\n]+)`")
	requestPathRe       = regexp.MustCompile(`^(?:\./)?[A-Za-z0-9_@+-][A-Za-z0-9_@+./-]*$`)
	requestExtRe        = regexp.MustCompile(`\.[A-Za-z][A-Za-z0-9]*$`)
	requestIdentRe      = regexp.MustCompile(`^[a-z][A-Za-z0-9_]*\.[A-Z][A-Za-z0-9_]*$`)
	requestNegationRe   = regexp.MustCompile(`(?i)\b(?:not|never|without|avoid|no)\b|n't\b`)
	requestWordRe       = regexp.MustCompile(`[\p{L}\p{N}_]+`)
	requestSentenceRe   = regexp.MustCompile(`[.!?]+(?:\s+|$)`)
)

const (
	requestNameLimit   = 200
	requestEditVerbs   = `edit|modify|change|update|rewrite|overwrite|replace|delete|remove|append|patch|alter|write|create|add|fix|adjust|extend`
	requestEditedForms = `edited|modified|changed|updated|rewritten|overwritten|replaced|deleted|removed|appended|patched|altered|written|created|added|fixed|adjusted|extended`
)

// requestOutcomeNoise are the words that carry no observable outcome of their own: the same
// outcome reads "x returns true" and "true is returned by x".
var requestOutcomeNoise = map[string]bool{}

func init() {
	for _, w := range strings.Fields(`a an the is are was were be been being am it its this that these those and or of to by in on at for
		with as from into then than so shall should must will would can could does do did has have had there which who whom
		return returns returned returning give gives given giving yield yields yielded produce produces produced
		result results resulted show shows shown showing print prints printed printing output outputs outputted
		get gets got gotten value values`) {
		requestOutcomeNoise[w] = true
	}
}

// requestScenario is one numbered item under the acceptance heading.
type requestScenario struct {
	number string
	line   int // request line of the item, from 1
	text   string
	name   string // the text before `Outcome:`, or its first sentence when that is over requestNameLimit
	// shortened is set when name is the first sentence of a longer text before `Outcome:`.
	shortened bool
	outcome   string
	// implicit is set when outcome is the sentence that states a result without `Outcome:`.
	implicit bool
}

// at names the scenario and its request line in a finding.
func (sc requestScenario) at() string {
	return fmt.Sprintf("%s (request line %d)", sc.number, sc.line)
}

// requestScenarios reads the numbered items under the `Acceptance` heading, up to the next heading.
// Text is attached to the previous item as Markdown does: a line with no blank line before it
// continues the item, and so does an indented line (a tab or three spaces) after a blank line. An
// unindented line after a blank line is a paragraph that ends the item and the list; it belongs to
// no scenario until the next numbered item.
func requestScenarios(request string) []requestScenario {
	var out []requestScenario
	inAcceptance, blank, ended := false, false, false
	for i, line := range strings.Split(request, "\n") {
		if m := requestHeadingRe.FindStringSubmatch(line); m != nil {
			inAcceptance = strings.EqualFold(strings.TrimSpace(m[1]), "acceptance")
			continue
		}
		if !inAcceptance {
			continue
		}
		if m := requestItemRe.FindStringSubmatch(line); m != nil {
			out = append(out, requestScenario{number: m[1], line: i + 1, text: m[2]})
			blank, ended = false, false
		} else if strings.TrimSpace(line) == "" {
			blank = true
		} else if blank && !strings.HasPrefix(line, "\t") && !strings.HasPrefix(line, "   ") {
			ended, blank = true, false
		} else {
			if len(out) > 0 && !ended {
				out[len(out)-1].text += " " + strings.TrimSpace(line)
			}
			blank = false
		}
	}
	for i := range out {
		if m := requestOutcomeRe.FindStringSubmatchIndex(out[i].text); m != nil {
			out[i].outcome = strings.TrimSpace(out[i].text[m[2]:m[3]])
			out[i].name = requestTrimName(out[i].text[:m[0]])
			if utf8.RuneCountInString(out[i].name) > requestNameLimit {
				// The remainder stays in the request as context; it is not part of the name.
				if first := requestTrimName(requestSentenceRe.Split(out[i].name, 2)[0]); first != "" && first != out[i].name {
					out[i].name, out[i].shortened = first, true
				}
			}
			continue
		}
		// No `Outcome:`: a sentence that states a result a user can observe still counts. The
		// wrong-implementation note is not an outcome of the scenario.
		for _, sentence := range requestSentenceRe.Split(requestWrongImplRe.ReplaceAllString(out[i].text, ""), -1) {
			if requestObservableRe.MatchString(sentence) {
				out[i].outcome, out[i].implicit = strings.TrimSpace(sentence), true
				break
			}
		}
	}
	return out
}

// requestTrimName is the name a scenario has for the text before `Outcome:`.
func requestTrimName(text string) string {
	return strings.TrimSpace(strings.TrimRight(strings.TrimSpace(text), ".:;- "))
}

// outcomeKey is what two outcomes are compared by: their words without the words that only
// connect them, in sorted order. An outcome of only such words is compared by all its words.
func outcomeKey(outcome string) string {
	words := requestWordRe.FindAllString(strings.ToLower(outcome), -1)
	var kept []string
	for _, w := range words {
		if !requestOutcomeNoise[w] {
			kept = append(kept, w)
		}
	}
	if len(kept) == 0 {
		kept = words
	}
	sort.Strings(kept)
	return strings.Join(kept, " ")
}

// requestPaths are the backticked tokens of the request that name a path, in order of first use.
func requestPaths(request string) []string {
	var out []string
	seen := map[string]bool{}
	for _, m := range requestBacktickRe.FindAllStringSubmatch(request, -1) {
		token := m[1]
		if !requestPathRe.MatchString(token) || !(strings.Contains(token, "/") || requestExtRe.MatchString(token)) || requestIdentRe.MatchString(token) {
			continue
		}
		if !seen[token] {
			seen[token] = true
			out = append(out, token)
		}
	}
	return out
}

// editDemandRe matches a sentence that demands an edit of the path: an edit verb with the path as
// its object, or the path followed by what must be done to it.
func editDemandRe(path string) *regexp.Regexp {
	p := "`" + regexp.QuoteMeta(path) + "`"
	return regexp.MustCompile(`(?i)\b(?:` + requestEditVerbs + `)\b[^` + "`" + `\n]{0,40}` + p +
		`|` + p + `[^` + "`" + `\n.]{0,40}\b(?:` + requestEditedForms + `)\b`)
}

// repairProtectedDemands removes the sentences that demand an edit of a protected file and puts a
// line that says the change must not touch it where the first of them stood. It returns the
// repaired request and the protected files it repaired for, which are empty when nothing changed.
func repairProtectedDemands(request string, protected []string) (string, []string) {
	protectedSet := map[string]bool{}
	for _, p := range protected {
		protectedSet[p] = true
	}
	var named []string
	for _, token := range requestPaths(request) {
		if p := strings.TrimPrefix(token, "./"); protectedSet[p] {
			named = append(named, token)
		}
	}
	var repaired []string
	lines := strings.Split(request, "\n")
	var out []string
	for _, line := range lines {
		var keep strings.Builder
		var limits []string
		rest := line
		for rest != "" {
			end := len(rest)
			if loc := requestSentenceRe.FindStringIndex(rest); loc != nil {
				end = loc[1]
			}
			sentence := rest[:end]
			rest = rest[end:]
			demand := ""
			if !requestNegationRe.MatchString(sentence) {
				for _, token := range named {
					if editDemandRe(token).MatchString(sentence) {
						demand = token
						break
					}
				}
			}
			if demand == "" {
				keep.WriteString(sentence)
				continue
			}
			if !slices.Contains(repaired, demand) {
				repaired = append(repaired, demand)
				limits = append(limits, "`"+demand+"` is protected: the change must not touch it.")
			}
		}
		if len(limits) == 0 && keep.String() == line {
			out = append(out, line)
			continue
		}
		if strings.TrimSpace(keep.String()) != "" {
			out = append(out, strings.TrimRight(keep.String(), " \t"))
		}
		out = append(out, limits...)
	}
	if len(repaired) == 0 {
		return request, nil
	}
	return strings.Join(out, "\n"), repaired
}

// requestFindings are the rewrite lines of the refusing findings of the request, one per finding.
func requestFindings(root, request string) []string {
	var lines []string
	scenarios := requestScenarios(request)
	first := map[string]requestScenario{}
	for _, sc := range scenarios {
		if n := utf8.RuneCountInString(sc.name); n > requestNameLimit {
			lines = append(lines, fmt.Sprintf("scenario %s has a %d-character name: a scenario name must be one short sentence because acceptance.feature must declare it exactly; put details under a separate heading", sc.at(), n))
		}
		if sc.outcome == "" {
			continue // requestScenarioNotes tells the shaper; project.CheckIntent refuses a scenario with no Then step
		}
		if sc.implicit {
			continue
		}
		key := outcomeKey(sc.outcome)
		if other, ok := first[key]; ok {
			lines = append(lines, fmt.Sprintf("scenarios %s and %s have the same observable outcome: merge them into one scenario or give one of them a different outcome", other.at(), sc.at()))
			continue
		}
		first[key] = sc
	}
	for _, slug := range unlandedPrerequisites(root, request) {
		lines = append(lines, fmt.Sprintf("`Depends-on: %s` names a prerequisite that is not in this checkout's history (no commit carries `Kogen-Intent: %s`): land it first, or remove the line", slug, slug))
	}
	return lines
}

// requestDependsOn matches a request line naming a prerequisite Intent by its slug, alone or as
// repo/slug (the form Studio's queue import writes).
var requestDependsOn = regexp.MustCompile(`(?mi)^Depends-on:\s*(?:([A-Za-z0-9][\w.-]*)/)?([A-Za-z0-9][\w.-]*)\s*$`)

// unlandedPrerequisites are the slugs of the request's `Depends-on:` lines for which no commit of
// the checkout's HEAD has the whole trailer line `Kogen-Intent: <slug>`, the trailer Kogen writes
// on the commit of a built Intent. A request that depends on an Intent which has not landed
// cannot pass Verify or Review; without this check that was found one to two hours later, in
// Review. A prerequisite named in another repository, and a checkout whose history cannot be
// read, are not judged.
func unlandedPrerequisites(root, request string) []string {
	git := func(args ...string) (string, error) {
		cmd := exec.Command("git", append([]string{"-C", root}, args...)...)
		cmd.Env = append(os.Environ(), "GIT_CEILING_DIRECTORIES="+filepath.Dir(root))
		out, err := cmd.Output()
		return strings.TrimSpace(string(out)), err
	}
	var missing []string
	seen := map[string]bool{}
	for _, m := range requestDependsOn.FindAllStringSubmatch(request, -1) {
		repo, slug := m[1], m[2]
		if repo != "" {
			url, _ := git("config", "--get", "remote.origin.url")
			if !strings.EqualFold(strings.TrimSuffix(path.Base(url), ".git"), repo) {
				continue
			}
		}
		if seen[slug] {
			continue
		}
		seen[slug] = true
		out, err := git("log", "-1", "--format=%H", "--extended-regexp", "--grep", "^Kogen-Intent: "+regexp.QuoteMeta(slug)+"$", "HEAD")
		if err != nil {
			return nil
		}
		if out == "" {
			missing = append(missing, slug)
		}
	}
	return missing
}

// checkRequest is the request check of a new shaping. It returns the request Shape continues
// with, and prints the repair it made; a refusal is request/needs_rewrite, returned before any
// provider request.
func checkRequest(s *sys.Session, root string, cfg *project.Config, request string) (string, error) {
	if lines := requestFindings(root, request); len(lines) > 0 {
		e := sys.Fail("request", "needs_rewrite", "rewrite the request before Shape spends a model call", 1)
		e.Lines = lines
		return "", e
	}
	for _, sc := range requestScenarios(request) {
		if sc.shortened {
			s.Progress("request: scenario " + sc.number + " name shortened to its first sentence")
		}
	}
	protected, err := project.Protected(root, cfg)
	if err != nil {
		return "", err
	}
	repaired, files := repairProtectedDemands(request, protected)
	if len(files) > 0 {
		quoted := make([]string, len(files))
		for i, f := range files {
			quoted[i] = "`" + f + "`"
		}
		s.Progress("request repaired: removed the instruction to edit " + strings.Join(quoted, ", ") +
			", which is protected, and added a line saying the change must not touch it")
	}
	return repaired, nil
}

// requestScenarioNames are the scenario names the request declares: each numbered acceptance item
// with an `Outcome:` (not an implicit outcome), and each Gherkin-style Scenario line. explicitBoundaryProblems requires exactly
// these, and the shaper is told them up front.
func requestScenarioNames(request string) []string {
	var names []string
	for _, sc := range requestScenarios(request) {
		if sc.outcome != "" && sc.name != "" && !sc.implicit {
			names = append(names, sc.name)
		}
	}
	// Explicit Gherkin-style scenario headings in the request also name boundaries.
	nameRe := regexp.MustCompile(`(?i)^\s*(?:[-*]\s*)?scenario(?: outline)?:\s*(.+?)\s*$`)
	for _, line := range strings.Split(request, "\n") {
		if m := nameRe.FindStringSubmatch(line); m != nil {
			names = append(names, m[1])
		}
	}
	return names
}

// requestScenarioNotes are what the shaper is told about scenarios whose request text is
// incomplete: a scenario that states no outcome. The request check does not refuse it because
// project.CheckIntent refuses an acceptance.feature scenario with no Then step.
func requestScenarioNotes(request string) []string {
	var notes []string
	for _, sc := range requestScenarios(request) {
		if sc.outcome == "" {
			notes = append(notes, fmt.Sprintf("scenario %s states no outcome in the request; the acceptance must state what a user can observe", sc.number))
		}
	}
	return notes
}

// explicitBoundaryProblems compares only boundaries declared by the request with parsed declarations.
func explicitBoundaryProblems(request, feature string) []string {
	countRe := regexp.MustCompile(`(?i)\b(?:keep|retain|preserve|supply|provide|require|include|write|use)\s+(?:(exactly|at least)\s+)?(?:all\s+)?(\d+|one|two|three|four|five|six|seven|eight|nine|ten)\s+(?:(?:original|independent|separate|distinct|named|acceptance|required)\s+)*scenarios?\b`)
	count, exact := 0, false
	var countMatch []string
	for _, sentence := range requestSentenceRe.Split(request, -1) {
		if !requestNegationRe.MatchString(sentence) {
			if m := countRe.FindStringSubmatch(sentence); m != nil {
				countMatch = m
				break
			}
		}
	}
	if m := countMatch; m != nil {
		words := map[string]int{"one": 1, "two": 2, "three": 3, "four": 4, "five": 5, "six": 6, "seven": 7, "eight": 8, "nine": 9, "ten": 10}
		count = words[strings.ToLower(m[2])]
		if count == 0 {
			count, _ = strconv.Atoi(m[2])
		}
		exact = strings.EqualFold(m[1], "exactly")
	}
	names := requestScenarioNames(request)
	if countMatch == nil && len(names) == 0 {
		return nil
	}
	scenarios, err := project.ParseGherkin(feature)
	if err != nil {
		return nil
	}
	normalize := func(s string) string { return strings.ToLower(strings.Join(strings.Fields(s), " ")) }
	matches := map[string]int{}
	seen := map[int]bool{}
	total := 0
	for _, sc := range scenarios {
		name, line := sc.Name, sc.Line
		if sc.Outline != nil {
			name, line = sc.Outline.Name, sc.Outline.Line
		}
		if seen[line] {
			continue
		}
		seen[line] = true
		total++
		matches[normalize(name)]++
	}
	var problems []string
	if countMatch != nil && (total < count || exact && total != count) {
		qualifier := "at least"
		if exact {
			qualifier = "exactly"
		}
		problems = append(problems, fmt.Sprintf("Explicit acceptance scenario count: request requires %s %d independent declarations; acceptance.feature declares %d.", qualifier, count, total))
	}
	requiredSeen := map[string]bool{}
	for _, name := range names {
		key := normalize(name)
		n := matches[key]
		if requiredSeen[key] && n == 1 {
			n = 0 // The one declaration is already matched to a required case.
		}
		requiredSeen[key] = true
		if n != 1 {
			problems = append(problems, fmt.Sprintf("Explicit acceptance scenario boundary: %q needs its own declaration in acceptance.feature (found %d exact matches).", name, n))
		}
	}
	return problems
}

func boundaryProblemsAt(root, slug, request string) ([]string, error) {
	b, err := os.ReadFile(filepath.Join(root, project.FeaturePath(slug)))
	if os.IsNotExist(err) {
		return nil, nil // Readiness reports a missing feature.
	}
	if err != nil {
		return nil, err
	}
	return explicitBoundaryProblems(request, string(b)), nil
}
