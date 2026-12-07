package shape

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/KogenAI/kogen-coordinator/project"
)

// specReplaySectionText is a valid "## Spec replay" section binding one guarantee to a named
// path whose trace is traceContent, read in full. The caller writes traceContent to tracePath in
// the checkout. The configured check of the shaping fixtures is unit.
func specReplaySectionText(tracePath, traceContent, path, guarantee string) string {
	sum := sha256.Sum256([]byte(traceContent))
	var effects []string
	seen := map[string]bool{}
	for _, l := range strings.Split(traceContent, "\n") {
		if l != "" && !seen[l] {
			effects = append(effects, l)
			seen[l] = true
		}
	}
	entry := map[string]any{
		"path": path, "guarantee": guarantee, "check": "unit",
		"trace":   map[string]any{"name": tracePath, "sha256": hex.EncodeToString(sum[:])},
		"reads":   [][]int{{0, len(traceContent)}},
		"effects": effects,
	}
	j, err := json.Marshal(entry)
	if err != nil {
		panic(err)
	}
	return "## Spec replay\n- " + string(j) + "\n"
}

// TestSpecReplayProblems exercises the one validator directly: a stateful Intent needs a section
// whose entries cover every guarantee and bind the exact trace bytes; a stateless Intent needs none.
func TestSpecReplayProblems(t *testing.T) {
	const model = "module bank {\n  var x: int\n  val Safe = x == 0\n  val Live = x >= 0\n}\n"
	const trace = "deposit\nwithdraw\n"
	read := func(p string) (string, bool) {
		switch p {
		case "model.qnt":
			return model, true
		case "traces/safe.trace":
			return trace, true
		}
		return "", false
	}
	checks := []project.Check{{Name: "unit", Run: "true"}}
	sum := sha256.Sum256([]byte(trace))
	entry := func(path, guarantee string) map[string]any {
		return map[string]any{
			"path": path, "guarantee": guarantee, "check": "unit",
			"trace":   map[string]any{"name": "traces/safe.trace", "sha256": hex.EncodeToString(sum[:])},
			"reads":   [][]int{{0, 8}, {8, 17}},
			"effects": []string{"deposit", "withdraw"},
		}
	}
	line := func(e map[string]any) string {
		j, err := json.Marshal(e)
		if err != nil {
			t.Fatal(err)
		}
		return "- " + string(j) + "\n"
	}
	intent := func(entries string) string {
		return "Model: model.qnt invariants=Safe,Live seed=1 samples=5 steps=5\n\n## Spec replay\n" + entries + "\n## Tests\n- x (unit)\n"
	}
	valid := line(entry("safe-replay", "Safe")) + line(entry("live-replay", "Live"))

	cases := []struct {
		name   string
		intent string
		naming string // empty when the validator must find no problem
	}{
		{"valid", intent(valid), ""},
		{"stateless", "Model: not applicable — a pure function\n\n## Tests\n- x (unit)\n", ""},
		{"missing-section", "Model: model.qnt invariants=Safe,Live\n\n## Tests\n- x (unit)\n", "model.qnt"},
		{"omitted-path", intent(line(entry("safe-replay", "Safe"))), "Live"},
		{"absent-guarantee", intent(line(entry("safe-replay", "Nope")) + line(entry("live-replay", "Live"))), "Nope"},
		{"absent-check", func() string {
			e := entry("safe-replay", "Safe")
			e["check"] = "no-such-check"
			return intent(line(e) + line(entry("live-replay", "Live")))
		}(), "no-such-check"},
		{"scenario-as-check", func() string {
			e := entry("safe-replay", "Safe")
			e["check"] = "Even numbers"
			return intent(line(e) + line(entry("live-replay", "Live")))
		}(), "Even numbers"},
		{"empty-path", intent(line(entry("", "Safe")) + line(entry("live", "Live"))), "path"},
		{"backslash-path", intent(line(entry(`bad\path`, "Safe")) + line(entry("live", "Live"))), `bad\\path`},
		{"nul-path", intent(line(entry("bad\x00path", "Safe")) + line(entry("live", "Live"))), `bad\x00path`},
		{"absent-effect", func() string {
			e := entry("safe", "Safe")
			e["effects"] = []string{"missing"}
			return intent(line(e) + line(entry("live", "Live")))
		}(), "missing"},
		{"zero-reads", func() string {
			e := entry("safe", "Safe")
			e["reads"] = [][]int{}
			return intent(line(e) + line(entry("live", "Live")))
		}(), "safe"},
		{"invalid-digest", func() string {
			e := entry("safe", "Safe")
			e["trace"] = map[string]any{"name": "traces/safe.trace", "sha256": "BAD"}
			return intent(line(e) + line(entry("live", "Live")))
		}(), "BAD"},
		{"duplicate-effects", func() string {
			e := entry("safe-replay", "Safe")
			e["effects"] = []string{"deposit", "deposit"}
			return intent(line(e) + line(entry("live-replay", "Live")))
		}(), "deposit"},
		{"missing-effects", func() string {
			e := entry("safe-replay", "Safe")
			e["effects"] = []string{}
			return intent(line(e) + line(entry("live-replay", "Live")))
		}(), "safe-replay"},
		{"duplicate-obligation", intent(line(entry("safe-replay", "Safe")) + line(entry("safe-replay", "Live"))), "safe-replay"},
		{"path-not-a-name", intent(line(entry("traces/safe", "Safe")) + line(entry("live-replay", "Live"))), "traces/safe"},
		{"unknown-member", func() string {
			e := entry("safe-replay", "Safe")
			e["owner"] = "is-even"
			return intent(line(e) + line(entry("live-replay", "Live")))
		}(), "owner"},
		{"invalid-mapping", intent(valid + "- {\"path\": \"broken-replay\", \"guarantee\": \n"), "broken-replay"},
		{"newline-binding", func() string {
			e := entry("safe-replay", "Safe")
			bare := sha256.Sum256([]byte(strings.TrimSuffix(trace, "\n")))
			e["trace"] = map[string]any{"name": "traces/safe.trace", "sha256": hex.EncodeToString(bare[:])}
			return intent(line(e) + line(entry("live-replay", "Live")))
		}(), "safe-replay"},
		{"incomplete-reads", func() string {
			e := entry("safe-replay", "Safe")
			e["reads"] = [][]int{{0, 8}}
			return intent(line(e) + line(entry("live-replay", "Live")))
		}(), "safe-replay"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			problems := specReplayProblems(tc.intent, read, checks)
			if tc.naming == "" {
				if len(problems) != 0 {
					t.Fatalf("expected no problem, got %v", problems)
				}
				return
			}
			if len(problems) == 0 {
				t.Fatalf("expected a problem naming %q, got none", tc.naming)
			}
			joined := strings.Join(problems, "\n")
			if !strings.Contains(joined, tc.naming) || !strings.Contains(joined, "Spec replay") {
				t.Fatalf("problems do not name %q and Spec replay: %v", tc.naming, problems)
			}
		})
	}

	// Source drift after capture: the trace bytes no longer match trace.sha256.
	driftRead := func(p string) (string, bool) {
		if p == "traces/safe.trace" {
			return trace + "extra\n", true
		}
		return read(p)
	}
	problems := specReplayProblems(intent(valid), driftRead, checks)
	if len(problems) == 0 || !strings.Contains(strings.Join(problems, "\n"), "safe-replay") {
		t.Fatalf("drift must be refused naming the path: %v", problems)
	}

	// A referenced model that does not exist is refused naming it.
	noModelRead := func(p string) (string, bool) {
		if p == "model.qnt" {
			return "", false
		}
		return read(p)
	}
	problems = specReplayProblems(intent(valid), noModelRead, checks)
	if len(problems) == 0 || !strings.Contains(strings.Join(problems, "\n"), "model.qnt") {
		t.Fatalf("a missing model must be refused naming it: %v", problems)
	}
}

func TestSpecReplayStrictMappingsAndTraceCustody(t *testing.T) {
	const trace = "deposit\n"
	section := specReplaySectionText("trace", trace, "path", "Safe")
	intent := "Model: model.qnt invariants=Safe\n" + section
	read := func(p string) (string, bool) {
		if p == "model.qnt" {
			return "  val Safe = true\n", true
		}
		if p == "trace" {
			return trace, true
		}
		return "", false
	}
	checks := []project.Check{{Name: "unit"}}
	for _, tc := range []struct{ name, text string }{
		{"trailing bracket", strings.TrimSuffix(intent, "\n") + "]\n"},
		{"duplicate member", strings.Replace(intent, `"path":`, `"path":"other","path":`, 1)},
		{"case alias", strings.Replace(intent, `"path":`, `"Path":`, 1)},
		{"trace alias", strings.Replace(intent, `"sha256":`, `"SHA256":`, 1)},
		{"retired id", strings.Replace(intent, `"path":`, `"id":`, 1)},
		{"retired digest", strings.Replace(intent, `"sha256":`, `"trace_sha256":`, 1)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := specReplayProblems(tc.text, read, checks); len(got) == 0 || !strings.Contains(strings.Join(got, "\n"), "invalid mapping") {
				t.Fatalf("invalid mapping accepted: %v", got)
			}
		})
	}
}

func TestSpecReplayFileCustody(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "trace"), []byte("secret"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(outside, "trace"), filepath.Join(root, "escape")); err != nil {
		t.Fatal(err)
	}
	if _, ok := readSpecReplayFile(root, "escape"); ok {
		t.Fatal("outside trace accepted")
	}
	if _, ok := readSpecReplayFile(root, "."); ok {
		t.Fatal("directory accepted")
	}
	if err := os.WriteFile(filepath.Join(root, "trace"), []byte("line\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if got, ok := readSpecReplayFile(root, "trace"); !ok || got != "line\n" {
		t.Fatalf("regular trace: %q %v", got, ok)
	}
}
