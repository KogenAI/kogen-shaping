package shape

import (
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
		{"no outcome", request("1. A. Outcome: x is 1.", "2. B."), []string{"scenario 2 (request line 5) states no observable outcome"}},
		{"empty outcome", request("1. A. Outcome:"), []string{"scenario 1 (request line 4) states no observable outcome"}},
		{"wrapped item line", request("1. A.", "   Outcome: x is 1."), nil},
		{"notes after the list", request("1. A.", "2. B.", "3. C.", "", "Notes for item 1. Check: x. Outcome: a is 1.", "", "Notes for item 2. Outcome: b is 2."), []string{
			"scenario 1 (request line 4) states no observable outcome",
			"scenario 2 (request line 5) states no observable outcome",
			"request lines 8-10 were read as part of scenario 3 (request line 6): text after a blank line is not part of a numbered item; put it under its own heading, or on the item's own line",
		}},
		{"one line after the list", request("1. A. Outcome: x is 1.", "", "All scenarios run offline."), []string{"request line 6 was read as part of scenario 1 (request line 4)"}},
		{"long name", request("1. " + strings.Repeat("word ", 50) + "Outcome: x is 1."), []string{"scenario 1 (request line 4) has a 249-character name: a scenario name must be one short sentence because acceptance.feature must declare it exactly; put details under a separate heading"}},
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
