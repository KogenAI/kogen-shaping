package intentscore

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCoverageAndModel(t *testing.T) {
	for _, tt := range []struct{ name, intent, feature, model, node, want string }{
		{"coverage", "## Requirements\n- R1: Something.\n", "Feature: F\n Scenario: Untagged\n  Then result is 0\n", "", "", "requirement-coverage,scenario-coverage"},
		{"out of scope", "## Requirements\n- R1: Use networking.\n## Out of scope\n- networking\n", "Feature: F\n @R1\n Scenario: Tagged\n  Then result is 0\n", "", "", "out-of-scope-requirement"},
		{"model failure", "## Requirements\n- R1: Something.\n", "Feature: F\n @R1\n Scenario: Tagged\n  Then result is 0\n", "broken", "/bin/false", "model-typecheck"},
		{"model success", "## Requirements\n- R1: Something.\n", "Feature: F\n @R1\n Scenario: Tagged\n  Then result is 0\n", "valid", "/bin/true", ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			root := t.TempDir()
			dir := filepath.Join(root, ".kogen/intents/demo")
			if err := os.MkdirAll(dir, 0755); err != nil {
				t.Fatal(err)
			}
			files := map[string]string{filepath.Join(root, ".kogen/project.yaml"): "version: 1\n", filepath.Join(dir, "intent.md"): tt.intent, filepath.Join(dir, "acceptance.feature"): tt.feature}
			if tt.model != "" {
				files[filepath.Join(dir, "model.qnt")] = tt.model
			}
			for p, s := range files {
				if err := os.WriteFile(p, []byte(s), 0644); err != nil {
					t.Fatal(err)
				}
			}
			got, err := Score(root, "demo", tt.node, "quint")
			if err != nil {
				t.Fatal(err)
			}
			var rules []string
			for _, m := range got {
				rules = append(rules, m.Rule)
			}
			if strings.Join(rules, ",") != tt.want {
				t.Fatalf("got %+v, want %s", got, tt.want)
			}
		})
	}
}
