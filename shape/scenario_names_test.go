package shape

import (
	"strings"
	"testing"

	"github.com/KogenAI/kogen-coordinator/project"
)

const scenarioNamesRequest = "Add the derived field.\n\n## Acceptance\n1. Derived, not stored. Outcome: it is computed.\n2. Omitted and owners. Outcome: it is left out.\n\nScenario: Extra boundary\n"

func TestRequestScenarioNamesAreWhatTheBoundaryCheckRequires(t *testing.T) {
	parallel(t)
	names := requestScenarioNames(scenarioNamesRequest)
	want := []string{"Derived, not stored", "Omitted and owners", "Extra boundary"}
	if strings.Join(names, "|") != strings.Join(want, "|") {
		t.Fatalf("names %q, want %q", names, want)
	}
	var feature strings.Builder
	feature.WriteString("Feature: x\n")
	for _, n := range names {
		feature.WriteString(" Scenario: " + n + "\n  Then ok\n")
	}
	if got := explicitBoundaryProblems(scenarioNamesRequest, feature.String()); len(got) != 0 {
		t.Fatalf("a feature declaring exactly the names is refused: %q", got)
	}
	for _, n := range names {
		short := strings.Replace(feature.String(), " Scenario: "+n+"\n", " Scenario: other\n", 1)
		got := explicitBoundaryProblems(scenarioNamesRequest, short)
		if len(got) == 0 || !strings.Contains(strings.Join(got, "\n"), n) {
			t.Fatalf("dropping %q: problems %q do not name it", n, got)
		}
	}
}

func TestContextBlocksTellTheShaperTheScenarioNames(t *testing.T) {
	parallel(t)
	f, sh := newGuardedShaping(t)
	protected, _ := project.Protected(f.Root, sh.cfg)
	first := func(request string) string {
		blocks, err := contextBlocks(promptInput{root: f.Root, slug: shpSlug, cfg: sh.cfg, state: &state{Request: request}, protected: protected, selected: "x"})
		if err != nil {
			t.Fatal(err)
		}
		return blocks[0].(map[string]any)["text"].(string)
	}
	const lead = "acceptance.feature declares one Scenario for each of these names, copied exactly:"
	text := first(scenarioNamesRequest)
	shpContains(t, "block", text, lead+"\n\"Derived, not stored\"\n\"Omitted and owners\"\n\"Extra boundary\"\n")
	if i, j := strings.Index(text, "# Request"), strings.Index(text, lead); i < 0 || j < i {
		t.Fatalf("block must follow the request: %d %d", i, j)
	}
	if got := first("Add calc.is_even(n)."); strings.Contains(got, "copied exactly") {
		t.Fatalf("a request without names got the block")
	}
}
