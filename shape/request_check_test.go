package shape

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestRequestFindingsOutcomes(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "calc.js"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "executor", "claudecode"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "executor", "claudecode", "session.go"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	request := func(items ...string) string {
		return "Add it to `calc.js`.\n\n## Acceptance\n" + strings.Join(items, "\n") + "\n"
	}
	cases := []struct {
		name, request string
		want          []string // substrings, one per finding line
	}{
		{"clean", request("1. A. Outcome: is_even(4) returns true.", "2. B. Outcome: is_even(3) returns false."), nil},
		{"same words", request("1. A. Outcome: is_even(4) returns true.", "2. B. Outcome: is_even(4) returns true."), []string{"scenarios 1 (request line 4) and 2 (request line 5) have the same observable outcome"}},
		{"other words", request("1. A. Outcome: is_even(4) returns true.", "2. B. Outcome: true is returned by is_even(4)."), []string{"scenarios 1 (request line 4) and 2 (request line 5)"}},
		{"no outcome is a note to the shaper, not a refusal", request("1. A. Outcome: x is 1.", "2. B."), nil},
		{"empty outcome is a note to the shaper, not a refusal", request("1. A. Outcome:"), nil},
		{"wrapped item line", request("1. A.", "   Outcome: x is 1."), nil},
		{"notes after the list", request("1. A.", "2. B.", "3. C.", "", "Notes for item 1. Check: x. Outcome: a is 1.", "", "Notes for item 2. Outcome: b is 2."), nil},
		{"one line after the list is a note, not part of the item", request("1. A. Outcome: x is 1.", "", "All scenarios run offline."), nil},
		{"long name", request("1. " + strings.Repeat("word ", 50) + "Outcome: x is 1."), []string{"scenario 1 (request line 4) has a 249-character name: a scenario name must be one short sentence because acceptance.feature must declare it exactly; put details under a separate heading"}},
		{"long name with a short first sentence", request("1. Short first sentence. " + strings.Repeat("More context words. ", 20) + "Outcome: x is 1."), nil},
		{"first sentence over the limit", request("1. " + strings.Repeat("word ", 45) + "ends here. Another sentence. Outcome: x is 1."), []string{"scenario 1 (request line 4) has a 234-character name"}},
		{"name at the limit", request("1. " + strings.Repeat("a", 200) + ". Outcome: x is 1."), nil},
		{"details under their own heading", request("1. Name one. Outcome: a is 1.", "2. Name two. Outcome: b is 2.", "", "## Check details", "", "For scenario 1: "+strings.Repeat("detail ", 40)+"Outcome: a is 1."), nil},
		{"routes and code are not paths", "Serve `/api/users`, call `calc.add(1)` and `1.5`, see `calc.js`.\n", nil},
		{"bare file name below the root and a qualified identifier", "Change `session.go` so `executor.Input` carries it.\n", nil},
		{"outside the acceptance section", "## Notes\n1. one\n2. two\n", nil},
	}
	for _, c := range cases {
		got := requestFindings(root, c.request)
		if len(got) != len(c.want) {
			t.Errorf("%s: findings %q, want %d", c.name, got, len(c.want))
			continue
		}
		for i, w := range c.want {
			if !strings.Contains(got[i], w) {
				t.Errorf("%s: finding %q lacks %q", c.name, got[i], w)
			}
		}
	}
}

func TestRequestNamingAFileNotInTheCheckoutIsNotRefused(t *testing.T) {
	root := t.TempDir()
	for name, request := range map[string]string{
		"fixture file the test creates": "Add a test that writes `a.txt` into a temporary checkout and reads it back.\n",
		"file the change creates":       "Create `pkg/new/created.go` and `docs/new.md`, then update `./missing.go`.\n",
		"outcome code":                  "The run ends with `candidate/executor_round_limit`.\n",
		"bare name nowhere":             "Change `nothere.go`.\n",
	} {
		if got := requestFindings(root, request); len(got) != 0 {
			t.Errorf("%s: refused: %q", name, got)
		}
	}
}

func TestRepairProtectedDemands(t *testing.T) {
	protected := []string{"guard.txt"}
	got, files := repairProtectedDemands("Add x to `calc.js`. Then edit `guard.txt` to record it.\nSee `guard.txt`.\nDo not edit `guard.txt`.\n", protected)
	want := "Add x to `calc.js`.\n`guard.txt` is protected: the change must not touch it.\nSee `guard.txt`.\nDo not edit `guard.txt`.\n"
	if got != want || len(files) != 1 {
		t.Errorf("repaired %q (%v), want %q", got, files, want)
	}
	if got, files := repairProtectedDemands("Edit `other.txt`.\n", protected); got != "Edit `other.txt`.\n" || files != nil {
		t.Errorf("unprotected file changed: %q %v", got, files)
	}
}

func TestExplicitBoundaryProblems(t *testing.T) {
	feature := "Feature: x\n Scenario: Alpha\n  Then a\n Scenario Outline: Beta\n  Then <x>\n  Examples:\n   | x |\n   | a |\n   | b |\n"
	cases := []struct {
		name, request string
		want          int
	}{
		{"names and count", "Keep two original acceptance scenarios.\n## Acceptance\n1. Alpha. Outcome: a\n2. Beta. Outcome: b", 0},
		{"duplicate required name", "## Acceptance\n1. Alpha. Outcome: a\n2. alpha. Outcome: b", 1},
		{"missing name", "## Acceptance\n1. Alpha. Outcome: a\n2. Gamma. Outcome: b", 1},
		{"wrapped name", "## Acceptance\n1. Alpha.\n   Outcome: a\n2. Beta. Outcome: b", 0},
		{"minimum", "Keep three scenarios.", 1},
		{"exact", "Provide exactly one scenario.", 1},
		{"exact zero", "Provide exactly 0 scenarios.", 1},
		{"all distinct", "Keep all three distinct scenarios.", 1},
		{"historical have", "Earlier drafts have four scenarios.", 0},
		{"history and outcomes", "The previous draft had four acceptance scenarios. Check alpha and beta.", 0},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := explicitBoundaryProblems(c.request, feature); len(got) != c.want {
				t.Fatalf("got %q, want %d problems", got, c.want)
			}
		})
	}
}

func TestRequestFindingsUnlandedPrerequisite(t *testing.T) {
	root := t.TempDir()
	git := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", root}, args...)...)
		cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_NOSYSTEM=1", "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t.invalid", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t.invalid")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	git("init", "-q")
	git("remote", "add", "origin", "https://github.com/KogenAI/demo.git")
	git("commit", "-q", "--allow-empty", "-m", "Add search", "-m", "Kogen-Intent: knowledge-search")
	body := "\n\n## Acceptance\n1. A. Outcome: x is 1.\n"
	cases := []struct {
		name, request string
		want          []string
	}{
		{"landed", "Depends-on: knowledge-search" + body, nil},
		{"not landed", "Depends-on: knowledge-search\nDepends-on: product-index" + body, []string{"`Depends-on: product-index` names a prerequisite that is not in this checkout's history"}},
		{"slug only as a prefix of a trailer", "Depends-on: knowledge" + body, []string{"`Depends-on: knowledge` names a prerequisite"}},
		{"repo/slug in this repository, landed", "Depends-on: demo/knowledge-search" + body, nil},
		{"repo/slug in this repository, not landed", "Depends-on: demo/product-index" + body, []string{"`Depends-on: product-index`"}},
		{"repo/slug in another repository", "Depends-on: other/product-index" + body, nil},
		{"named twice", "Depends-on: product-index\nDepends-on: product-index" + body, []string{"`Depends-on: product-index`"}},
		{"not a line of its own", "This row Depends-on: product-index" + body, nil},
	}
	for _, c := range cases {
		got := requestFindings(root, c.request)
		if len(got) != len(c.want) {
			t.Errorf("%s: findings %q, want %d", c.name, got, len(c.want))
			continue
		}
		for i, w := range c.want {
			if !strings.Contains(got[i], w) {
				t.Errorf("%s: finding %q lacks %q", c.name, got[i], w)
			}
		}
	}
	if got := requestFindings(t.TempDir(), "Depends-on: product-index"+body); len(got) != 0 {
		t.Errorf("a checkout without history: findings %q, want none", got)
	}
}

func TestRequestParagraphAfterBlankLineEndsTheList(t *testing.T) {
	root := t.TempDir()
	req := func(body string) string { return "Fix it.\n\n## Acceptance\n" + body }
	note := "Revised on 5 Dec 2026: the request expected candidate/no_progress, which no kogen-build version reports.\n"

	// (a) the kogen-f4f2b832-r3-shape acceptance text.
	f4 := req("\n1. Identical red passes from the external executor end the Build. Outcome: `kogen intent build` exits with code 1 and its stdout contains `candidate/executor_round_limit`, and the scenario passes in the model-free acceptance run.\n\n" + note)
	if got := requestFindings(root, f4); len(got) != 0 {
		t.Errorf("f4f2b832 text refused: %q", got)
	}
	sc := requestScenarios(f4)
	if len(sc) != 1 || strings.Contains(sc[0].text, "Revised") || strings.Contains(sc[0].outcome, "Revised") || !strings.HasSuffix(sc[0].outcome, "acceptance run.") {
		t.Errorf("note read into the scenario: %+v", sc)
	}

	// (b) an indented continuation after a blank line is still part of the item.
	for _, indent := range []string{"   ", "\t"} {
		sc = requestScenarios(req("1. A.\n\n" + indent + "Outcome: x is 1.\n"))
		if got := requestFindings(root, req("1. A.\n\n"+indent+"Outcome: x is 1.\n")); len(got) != 0 || len(sc) != 1 || sc[0].outcome != "x is 1." {
			t.Errorf("indent %q: findings %q, scenarios %+v", indent, got, sc)
		}
	}

	// (c) a note after the list is not read into the last item, and later items still start scenarios.
	base := "1. A. Outcome: x is 1.\n2. B. Outcome: y is 2.\n"
	without := requestScenarios(req(base))
	with := requestScenarios(req(base + "\n" + note))
	if len(with) != 2 || with[1].text != without[1].text || with[1].outcome != without[1].outcome {
		t.Errorf("note changed the last scenario: %+v vs %+v", with, without)
	}
	later := requestScenarios(req("1. A. Outcome: x is 1.\n\n" + note + "\n2. B. Outcome: y is 2.\n"))
	if len(later) != 2 || later[0].outcome != "x is 1." || later[1].outcome != "y is 2." {
		t.Errorf("item after a note: %+v", later)
	}

	// (d) a scenario with no outcome is not refused; the shaper is told in a note.
	if got := requestFindings(root, req("1. A.\n\n"+note)); len(got) != 0 {
		t.Errorf("findings %q, want none", got)
	}
	if got := requestScenarioNotes(req("1. A.\n\n" + note)); len(got) != 1 || !strings.Contains(got[0], "scenario 1 states no outcome in the request") {
		t.Errorf("notes %q", got)
	}

	// Without a blank line the text is a lazy continuation and is appended.
	sc = requestScenarios(req("1. A.\nOutcome: x is 1.\n"))
	if len(sc) != 1 || sc[0].outcome != "x is 1." {
		t.Errorf("lazy continuation: %+v", sc)
	}
}

// An unindented line right after an indented continuation (no blank line between) is a lazy
// continuation of that paragraph, so it stays in the item, as Markdown reads it.
func TestRequestLazyLineAfterIndentedContinuation(t *testing.T) {
	request := "## Acceptance\n\n1. Totals. Outcome: the report prints the total.\n\n   It also prints the count\nof skipped rows.\n"
	sc := requestScenarios(request)
	if len(sc) != 1 || !strings.Contains(sc[0].text, "of skipped rows.") {
		t.Fatalf("lazy line after an indented continuation left the item: %+v", sc)
	}
	if f := requestFindings(t.TempDir(), request); len(f) != 0 {
		t.Fatalf("findings: %v", f)
	}
}

func TestRequestFindingsImplicitOutcomes(t *testing.T) {
	root := t.TempDir()
	accept := func(items ...string) string {
		return "Change the shape package.\n\n## Acceptance\n" + strings.Join(items, "\n") + "\n"
	}
	passing := map[string]string{
		"reference repair": accept(
			"1. A scripted shaper round ends at 1300 seconds and the contract review reports a failing reference with a named command and exit code. The refusal given to the shaper contains that command, the exit code and the first failing assertion lines, and a second shaper request is made. Wrong-implementation: a build that refuses on the first red reference makes no second request.",
			"2. The second request fixes the reference and the draft passes. The result is a passing Intent. Wrong-implementation: a build that refuses on the first red reference returns the refusal.",
			"3. The second request does not fix it. The refusal text equals today's text plus the line `reference and test were not repaired in the extra round`, and the client saw two requests. Wrong-implementation: a build that keeps repairing sees more than two requests.",
			"4. A refusal that is not about the reference (a contradicting scenario) gets no extra round. Wrong-implementation: a build that grants the extra round makes a second request here."),
		"request check": accept(
			"1. A request that demands an edit to a protected file is repaired: the edit demand is gone, a limit line states the file, `request repaired:` is printed, and the fake client receives the repaired text. Wrong-implementation: a build that passes the original text fails.",
			"2. A request with two scenarios that have the same observable outcome is refused with a `request/needs_rewrite:` line naming both scenario numbers, and the fake client records zero calls.",
			"3. A request with a scenario that has no observable outcome is refused with a `request/needs_rewrite:` line naming that scenario number, and the fake client records zero calls.",
			"4. A request that names a path which does not exist is refused with a `request/needs_rewrite:` line that contains that path, and the fake client records zero calls.",
			"5. A clean request produces the same events and text as the golden recorded from today's behaviour, and the repaired line is not printed."),
	}
	for name, request := range passing {
		if got := requestFindings(root, request); len(got) != 0 {
			t.Errorf("%s: refused: %q", name, got)
		}
	}
	missing := accept("1. Handle the edge case.", "2. Make it faster.", "3. Handle it. Wrong-implementation: a build that returns nothing.")
	if got := requestFindings(root, missing); len(got) != 0 {
		t.Fatalf("a scenario with no outcome is refused: %q", got)
	}
	notes := requestScenarioNotes(missing)
	if len(notes) != 3 {
		t.Fatalf("notes %q, want 3", notes)
	}
	for i, line := range notes {
		want := fmt.Sprintf("scenario %d states no outcome in the request; the acceptance must state what a user can observe", i+1)
		if line != want {
			t.Errorf("note %q, want %q", line, want)
		}
	}
}

func TestRequestLongNameIsItsFirstSentence(t *testing.T) {
	first := "Retry stops after three attempts"
	rest := strings.Repeat("The scheduler keeps its backoff state between attempts. ", 7)
	request := "Change it.\n\n## Acceptance\n1. " + first + ". " + rest + "Outcome: the third failure is reported.\n2. Other. Outcome: it is logged.\n"
	if n := len(requestScenarios(request)[0].text) - len("Outcome: the third failure is reported."); n < 380 {
		t.Fatalf("test text before Outcome is %d bytes, want a long one", n)
	}
	if got := requestFindings(t.TempDir(), request); len(got) != 0 {
		t.Fatalf("refused: %q", got)
	}
	names := requestScenarioNames(request)
	if want := []string{first, "Other"}; strings.Join(names, "|") != strings.Join(want, "|") {
		t.Fatalf("names %q, want %q", names, want)
	}
	if sc := requestScenarios(request); !sc[0].shortened || sc[1].shortened {
		t.Errorf("shortened flags %v %v, want true false", sc[0].shortened, sc[1].shortened)
	}
	feature := "Feature: x\n Scenario: " + first + "\n  Then ok\n Scenario: Other\n  Then ok\n"
	if got := explicitBoundaryProblems(request, feature); len(got) != 0 {
		t.Errorf("a feature declaring the short names is refused: %q", got)
	}
	if got := explicitBoundaryProblems(request, strings.Replace(feature, first, first+" and more", 1)); len(got) == 0 {
		t.Error("a feature that does not declare the short name exactly is accepted")
	}
}
