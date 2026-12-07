package shape

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/KogenAI/kogen-coordinator/project"
)

// expDecisionSoften is SH-057: a contradicts or overrides item of the decision check becomes an
// advisory note, and its Decision line is marked as an assumption when it can be.
func expDecisionSoften(intent string, it *decisionItem, locked map[string]bool, event map[string]any, marks *[]assumptionMark, notes *[]string) {
	event["advisory"] = true
	if mark, ok := decisionMark(intent, it, locked); ok {
		*marks = append(*marks, mark)
		event["marked_assumption"] = mark.assumption
	}
	*notes = append(*notes, "Decision check (advisory, not refused, "+it.verdict+"): "+strings.TrimSpace(it.statement)+" | "+it.why)
}

var featureScenarioLineRe = regexp.MustCompile(`^(\s*(?:Scenario(?: Outline| Template)?|Example):\s*).*$`)

// renameScenariosToRequest is SH-041: when the feature declares as many scenarios as the request
// names, in order, each scenario that carries another name is renamed to the request's name. It
// returns the new feature text and whether it changed anything.
func renameScenariosToRequest(request, feature string) (string, bool) {
	names := requestScenarioNames(request)
	scenarios, err := project.ParseGherkin(feature)
	if err != nil || len(names) == 0 {
		return feature, false
	}
	var lineNos []int
	seen := map[int]bool{}
	for _, sc := range scenarios {
		line := sc.Line
		if sc.Outline != nil {
			line = sc.Outline.Line
		}
		if !seen[line] {
			seen[line] = true
			lineNos = append(lineNos, line)
		}
	}
	if len(lineNos) != len(names) {
		return feature, false
	}
	lines := strings.Split(feature, "\n")
	changed := false
	for i, no := range lineNos {
		if no < 1 || no > len(lines) {
			return feature, false
		}
		m := featureScenarioLineRe.FindStringSubmatch(strings.TrimRight(lines[no-1], "\r"))
		if m == nil {
			return feature, false
		}
		if want := m[1] + names[i]; lines[no-1] != want {
			lines[no-1], changed = want, true
		}
	}
	return strings.Join(lines, "\n"), changed
}

// softenBoundary is SH-041: boundary problems of the submission become notes. The scenarios of
// acceptance.feature are first renamed to the names the request requires, when that is possible.
func (sh *shaping) softenBoundary(problems []string) ([]string, error) {
	path := project.FeaturePath(sh.slug)
	b, err := os.ReadFile(filepath.Join(sh.root, path))
	if err != nil {
		return problems, nil
	}
	if renamed, ok := renameScenariosToRequest(sh.request, string(b)); ok {
		if err := os.WriteFile(filepath.Join(sh.root, path), []byte(renamed), 0o644); err != nil {
			return nil, err
		}
		if _, held := sh.proposed[path]; held {
			sh.proposed[path] = renamed
			if err := sh.keepProposals(); err != nil {
				return nil, err
			}
		}
		sh.notes = append(sh.notes, "acceptance.feature scenarios were renamed to the names the request requires; keep these names in later submissions")
		if problems, err = boundaryProblemsAt(sh.root, sh.slug, sh.request); err != nil {
			return nil, err
		}
	}
	for _, p := range problems {
		sh.notes = append(sh.notes, "boundary (advisory, not refused): "+p)
	}
	return nil, nil
}
