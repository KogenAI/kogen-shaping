package intentscore

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestScore(t *testing.T) {
	tests := []struct {
		name, extra, step string
		rules             []string
	}{
		{"file ordering", "## Forbidden\n- `go vet ./...`\n## Assumptions\n- Bad. Two.\n## Follow-ups\nbad line\n## Other\nPlease report duration.\n", "Then works", []string{"assumption", "follow-up", "forbidden-check", "timing", "unobservable-step", "vague-word"}},
		{"valid", "", "Then output is 0", nil},
		{"scope", "## Scope\n- networking\n## Out of scope\n- networking\n", "Then output is 0", []string{"scope-overlap"}},
		{"path", "## Scope\n- src/missing.go\n", "Then output is 0", []string{"scope-path"}},
		{"followup non-list", "## Follow-ups\nsomeone should look\n", "Then output is 0", []string{"follow-up"}},
		{"outside checkout", "See `../outside.go`.\n", "Then output is 0", []string{"missing-path"}},
		{"not a path extension", "See `file.go.bak`.\n", "Then output is 0", nil},
		{"followup", "## Follow-ups\n- someone should look\n", "Then output is 0", []string{"follow-up"}},
		{"assumption", "## Assumptions\n- One. Two.\n", "Then output is 0", []string{"assumption"}},
		{"one sentence no punctuation", "## Assumptions\n- One sentence\n", "Then output is 0", []string{"assumption"}},
		{"sentence question", "## Assumptions\n- One sentence?\n", "Then output is 0", nil},
		{"followup valid", "## Follow-ups\n- repo-2: later\n", "Then output is 0", nil},
		{"created path", "## To create\n- `src/new.go`\n## Other\nSee `src/new.go`.\n", "Then output is 0", nil},
		{"existing path", "See `README.md`.\n", "Then output is 0", nil},
		{"forbidden name", "## Forbidden\n- `vet`\n", "Then output is 0", []string{"forbidden-check"}},
		{"continuation", "", "Then output is 0\n    And it works\n    But it ends", []string{"unobservable-step", "vague-word", "unobservable-step"}},
		{"sentence valid", "## Assumptions\n- One sentence!\n", "Then output is 0", nil},
		{"step", "", "Then done", []string{"unobservable-step"}},
		{"vague", "", "Then output is good 0", []string{"vague-word"}},
		{"timing", "Please report duration.\n", "Then output is 0", []string{"timing"}},
		{"negation", "Do not report duration.\n", "Then output is 0", nil},
		{"missing", "See `src/missing.go`.\n", "Then output is 0", []string{"missing-path"}},
		{"forbidden", "## Forbidden\n- `go vet ./...`\n", "Then output is 0", []string{"forbidden-check"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root := t.TempDir()
			dir := filepath.Join(root, ".kogen", "intents", "demo")
			if err := os.MkdirAll(dir, 0755); err != nil {
				t.Fatal(err)
			}
			files := map[string]string{filepath.Join(root, "README.md"): "present", filepath.Join(root, ".kogen", "project.yaml"): "version: 1\ncommands:\n  checks:\n    - name: vet\n      run: 'go vet ./...'\n", filepath.Join(dir, "intent.md"): "## Requirements\n- R1: Print output.\n" + tt.extra, filepath.Join(dir, "acceptance.feature"): "Feature: Demo\n  @R1\n  Scenario: Test\n    " + tt.step + "\n"}
			for p, s := range files {
				if err := os.WriteFile(p, []byte(s), 0644); err != nil {
					t.Fatal(err)
				}
			}
			misses, err := Score(root, "demo", "", "")
			if err != nil {
				t.Fatal(err)
			}
			var rules []string
			for _, m := range misses {
				rules = append(rules, m.Rule)
			}
			if strings.Join(rules, ",") != strings.Join(tt.rules, ",") {
				t.Fatalf("got %+v, want %v", misses, tt.rules)
			}
		})
	}
}
