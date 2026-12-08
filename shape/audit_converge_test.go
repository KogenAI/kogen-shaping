package shape

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/KogenAI/kogen-coordinator/project"
	"github.com/KogenAI/kogen-loop/sys"
	"github.com/KogenAI/kogen-verification/verify"
)

// The replay cases under testdata/replay are the six cells in which the contract review refused
// an invented literal again and again: each file is one cell's literals, or its Decision.

type replayLiteral struct {
	Kind    string `json:"kind"` // "step": driven by the step file; "intent": a sentence of intent.md
	Literal string `json:"literal"`
}

type replayCase struct {
	Cell      string          `json:"cell"`
	Request   string          `json:"request"`
	First     []replayLiteral `json:"first"`
	Second    []replayLiteral `json:"second"`
	Weak      string          `json:"weak"`
	WeakValue string          `json:"weak_value"`
	Full      string          `json:"full"`
}

func replayCases(t *testing.T) []replayCase {
	t.Helper()
	paths, err := filepath.Glob("testdata/replay/*.json")
	if err != nil || len(paths) != 6 {
		t.Fatalf("replay cases %v: %v", paths, err)
	}
	var out []replayCase
	for _, p := range paths {
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		var c replayCase
		if err := json.Unmarshal(b, &c); err != nil {
			t.Fatalf("%s: %v", p, err)
		}
		out = append(out, c)
	}
	return out
}

func TestReplayWeakenedGuaranteeIsRefusedWithTheRequestsWords(t *testing.T) {
	parallel(t)
	for _, c := range replayCases(t) {
		if c.Weak == "" {
			continue
		}
		t.Run(c.Cell, func(t *testing.T) {
			run := func(statement, verdict, intentValue string) string {
				it := decisionItem{statement: statement, quotes: []string{c.Request}, verdict: verdict, intentValue: intentValue, requestValue: c.Request, difference: "d", why: "w"}
				_, refusal, _, _ := decisionResolveNotes([]decisionItem{it}, c.Request, "## Decisions\n"+statement+"\n", nil)
				return strings.Join(refusal, "\n")
			}
			weak := run(c.Weak, "contradicts", c.WeakValue)
			if !strings.Contains(weak, `"`+c.Request+`"`) || !strings.Contains(weak, "restate the guarantee in the Request's own words") ||
				!strings.Contains(weak, "separate open limit") {
				t.Errorf("the weakened Decision's refusal:\n%s", weak)
			}
			if full := run(c.Full, "follows", ""); full != "" {
				t.Errorf("the full Decision was refused:\n%s", full)
			}
		})
	}
}

// A request conflict that states no guarantee keeps its general fix line.
func TestDecisionFixLineWithoutGuaranteeIsUnchanged(t *testing.T) {
	parallel(t)
	it := decisionItem{statement: "- Use red. (source: request)", quotes: []string{"Use blue."}, verdict: "contradicts", intentValue: "red", requestValue: "Use blue.", difference: "d", why: "w"}
	_, refusal, _, _ := decisionResolveNotes([]decisionItem{it}, "Use blue.", "## Decisions\n- Use red. (source: request)\n", nil)
	if got := strings.Join(refusal, "\n"); !strings.Contains(got, `Replace "red" with the request's requirement "Use blue."`) {
		t.Errorf("refusal:\n%s", got)
	}
}

func TestApproveCardListsDroppedLiteralsOnlyWhenThereAreAny(t *testing.T) {
	parallel(t)
	root := t.TempDir()
	dir := filepath.Join(root, ".kogen/local/shaping/demo")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	rec := filepath.Join(dir, inventedDroppedFile)
	os.WriteFile(rec, []byte(`[{"scenario":"Even numbers","literal":"bound = 40","submission":2}]`), 0o644)
	card := func(lines []string) string {
		s := sys.NewWith(nil, "")
		var out strings.Builder
		s.Stdout = &out
		ready := &verify.Ready{Intent: &project.Intent{Title: "T", Text: "# T\n"}}
		approveCard(s, "demo", strings.Repeat("a", 64), "Me", ready, []string{"x.md"}, nil, lines, nil)
		return out.String()
	}
	got := card(inventedDroppedLines(root, "demo"))
	want := "Literals chosen by the Shaper\n  The Request does not state them; check that each is acceptable:\n  - scenario: Even numbers | literal: \"bound = 40\"\nFiles\n"
	if !strings.Contains(got, want) {
		t.Fatalf("card:\n%s", got)
	}
	os.WriteFile(rec, []byte(`[]`), 0o644)
	if got := card(inventedDroppedLines(root, "demo")); strings.Contains(got, "Literals chosen by the Shaper") {
		t.Fatalf("a run without dropped literals shows the heading:\n%s", got)
	}
}
