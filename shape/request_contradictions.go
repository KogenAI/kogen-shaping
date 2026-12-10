package shape

import (
	"fmt"
	"slices"
	"strings"

	"github.com/KogenAI/kogen-loop/sys"
)

// requestContradictions keeps only pairs of complete, verbatim request lines.
func requestContradictions(args map[string]any, request string) []string {
	entries, _ := args["request_contradictions"].([]any)
	var problems []string
	lines := strings.Split(request, "\n")
	for _, entry := range entries {
		m, _ := entry.(map[string]any)
		quotes, ok := m["request_quotes"].([]any)
		if !ok || len(quotes) != 2 {
			continue
		}
		first, firstOK := quotes[0].(string)
		second, secondOK := quotes[1].(string)
		if firstOK && secondOK && first != "" && second != "" && slices.Contains(lines, first) && slices.Contains(lines, second) {
			problems = append(problems, fmt.Sprintf("Request contradiction: %q and %q | why: %s", first, second, textOf(m["why"])))
		}
	}
	return problems
}

func requestContradictionDiagnostic(root, slug string, problems, files []string) error {
	e := sys.Fail("intent", "not_ready", "the request contradicts itself", 1)
	e.Lines = append(e.Lines, problems...)
	e.Lines = append(e.Lines, "Retained draft files:")
	e.Lines = append(e.Lines, draftFiles(root, slug, files)...)
	e.Lines = append(e.Lines, draftRecovery(slug)...)
	return e
}
