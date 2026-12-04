package consumes

import (
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/KogenAI/kogen-coordinator/project"
)

// TestIntentProtectedDiff pins the exact protected replacement proposal Shape reads for the
// approval card and binds at confirmation: the exact sidecar bytes for a valid proposal, nil
// for an absent one, and an error when the proposal is malformed or its before bytes are not
// the original file. Reading the proposal never changes the target.
func TestIntentProtectedDiff(t *testing.T) {
	dir, _ := newProject(t)
	i := &project.Intent{Root: dir, Slug: slug}
	if b, err := i.ProtectedDiff(); b != nil || err != nil {
		t.Fatalf("ProtectedDiff without a sidecar = %q, %v, want nil, nil", b, err)
	}
	orig, err := os.ReadFile(filepath.Join(dir, project.ConfigPath))
	if err != nil {
		t.Fatal(err)
	}
	sidecar := project.IntentDir(slug) + "/protected-changes.json"
	row := func(before, after string) string {
		b, err := json.Marshal([]map[string]string{{
			"path":   project.ConfigPath,
			"before": base64.StdEncoding.EncodeToString([]byte(before)),
			"after":  base64.StdEncoding.EncodeToString([]byte(after)),
		}})
		if err != nil {
			t.Fatal(err)
		}
		return string(b) + "\n"
	}
	valid := row(string(orig), string(orig)+"# replaced\n")
	write(t, dir, sidecar, valid)
	commitAll(t, dir, "proposal")
	b, err := i.ProtectedDiff()
	if err != nil || string(b) != valid {
		t.Fatalf("ProtectedDiff = %q, %v, want the exact sidecar bytes %q", b, err, valid)
	}
	if now, err := os.ReadFile(filepath.Join(dir, project.ConfigPath)); err != nil || string(now) != string(orig) {
		t.Fatalf("reading the proposal changed the target: %q, %v", now, err)
	}
	for _, c := range []struct{ name, text string }{
		{"before not the original", row(string(orig)+"# drift\n", string(orig)+"# replaced\n")},
		{"empty array", "[]\n"},
		{"no-op replacement", row(string(orig), string(orig))},
	} {
		write(t, dir, sidecar, c.text)
		if b, err := i.ProtectedDiff(); b != nil || err == nil {
			t.Errorf("%s: ProtectedDiff = %q, %v, want nil and an error", c.name, b, err)
		}
	}
}

// TestParseConfig pins the parser Shape uses for the proposed bytes of a project.yaml
// replacement: the configured checks with name and command, and an error for invalid text.
func TestParseConfig(t *testing.T) {
	cfg, err := project.ParseConfig(projectYAML, project.ConfigPath)
	if err != nil {
		t.Fatalf("project.ParseConfig: %v", err)
	}
	if len(cfg.Checks) != 2 || cfg.Checks[0].Name != "format" || cfg.Checks[0].Run != `test -z "$(gofmt -l .)"` ||
		cfg.Checks[1].Name != "go-test" || cfg.Checks[1].Run != "go test ./..." {
		t.Errorf("ParseConfig checks = %+v, want format and go-test with their commands", cfg.Checks)
	}
	if _, err := project.ParseConfig("commands: {}\n", project.ConfigPath); err == nil {
		t.Error("ParseConfig of text without a version must fail")
	}
}
