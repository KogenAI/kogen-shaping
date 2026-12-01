package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestCommandInput(t *testing.T) {
	binary := filepath.Join(t.TempDir(), "kogen-shape")
	if out, err := exec.Command("go", "build", "-o", binary, ".").CombinedOutput(); err != nil {
		t.Fatalf("build: %v: %s", err, out)
	}
	for _, tc := range []struct {
		slug, input string
		code        int
	}{
		{"ab", "request", 2}, {strings.Repeat("a", 49), "request", 2}, {"Abc", "request", 2}, {"abc_", "request", 2},
		{"abc", "", 2}, {"abc", "  \n", 2}, {"abc", "request", 3}, {strings.Repeat("a", 48), "request", 3},
	} {
		t.Run(tc.slug+"/"+tc.input, func(t *testing.T) {
			cmd := exec.Command(binary, "--project", t.TempDir(), "--slug", tc.slug, "--request", "-")
			cmd.Stdin = strings.NewReader(tc.input)
			var out, stderr bytes.Buffer
			cmd.Stdout = &out
			cmd.Stderr = &stderr
			err := cmd.Run()
			code := 0
			if err != nil {
				if e, ok := err.(*exec.ExitError); ok {
					code = e.ExitCode()
				} else {
					t.Fatal(err)
				}
			}
			var doc struct {
				ExitCode int     `json:"exit_code"`
				Intent   any     `json:"intent"`
				Error    *string `json:"error"`
			}
			if err := json.Unmarshal(out.Bytes(), &doc); err != nil {
				t.Fatalf("stdout %q: %v", out.String(), err)
			}
			if code != tc.code || doc.ExitCode != code || doc.Intent != nil || doc.Error == nil || *doc.Error == "" || !bytes.HasSuffix(out.Bytes(), []byte("\n")) {
				t.Fatalf("code %d doc %+v stderr %s", code, doc, &stderr)
			}
		})
	}
}

func TestCommandInvalidUTF8(t *testing.T) {
	binary := filepath.Join(t.TempDir(), "kogen-shape")
	if out, err := exec.Command("go", "build", "-o", binary, ".").CombinedOutput(); err != nil {
		t.Fatalf("build: %v: %s", err, out)
	}
	for _, source := range []string{"file", "stdin"} {
		t.Run(source, func(t *testing.T) {
			request := "-"
			wantError := "request from stdin must be UTF-8 text"
			if source == "file" {
				request = filepath.Join(t.TempDir(), "invalid request.txt")
				if err := os.WriteFile(request, []byte{0xff}, 0600); err != nil {
					t.Fatal(err)
				}
				wantError = "request file " + request + " must be UTF-8 text"
			}
			cmd := exec.Command(binary, "--project", t.TempDir(), "--slug", "abc", "--request", request)
			if source == "stdin" {
				cmd.Stdin = bytes.NewReader([]byte{0xff})
			}
			var out, stderr bytes.Buffer
			cmd.Stdout = &out
			cmd.Stderr = &stderr
			err := cmd.Run()
			exit, ok := err.(*exec.ExitError)
			if !ok || exit.ExitCode() != 2 {
				t.Fatalf("expected exit 2, got %v; stderr %s", err, &stderr)
			}
			var doc result
			if err := json.Unmarshal(out.Bytes(), &doc); err != nil {
				t.Fatalf("stdout %q: %v", out.String(), err)
			}
			if doc.ExitCode != 2 || doc.Intent != nil || doc.Error == nil || *doc.Error != wantError {
				t.Fatalf("unexpected refusal: %s", &out)
			}
			if !bytes.HasSuffix(out.Bytes(), []byte("\n")) || bytes.Count(out.Bytes(), []byte("\n")) != 1 {
				t.Fatalf("expected one JSON line, got %q", out.String())
			}
		})
	}
}

// TestCommandEvidenceManifest drives the standalone command's evidence-manifest flags with a
// synthetic bundle and no provider: only a refusal before any model call can name an
// attachment problem.
func TestCommandEvidenceManifest(t *testing.T) {
	binary := filepath.Join(t.TempDir(), "kogen-shape")
	if out, err := exec.Command("go", "build", "-o", binary, ".").CombinedOutput(); err != nil {
		t.Fatalf("build: %v: %s", err, out)
	}
	project, home := t.TempDir(), t.TempDir()
	mkdir := func(rel string) {
		if err := os.MkdirAll(filepath.Join(project, rel), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	write := func(rel, content string) {
		mkdir(filepath.Dir(rel))
		if err := os.WriteFile(filepath.Join(project, rel), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	sha := func(s string) string {
		h := sha256.Sum256([]byte(s))
		return hex.EncodeToString(h[:])
	}
	mkdir(".kogen/local/evidence/run-1/learner")
	write(".gitignore", ".kogen/local/\n")
	write("README.md", "# Calc\n")
	write(".kogen/project.yaml", "version: 1\ncommands:\n  checks: [{name: unit, run: 'true'}]\n  acceptance: {run: 'true', steps_dir: features/steps}\n")
	write(".kogen/models.yaml", "models:\n  shape: {provider: chatgpt, model: gpt-6.1-sol, effort: high}\n")
	git := func(args ...string) {
		cmd := exec.Command("git", append([]string{"-c", "user.name=Fixture", "-c", "user.email=fixture@example.invalid", "-c", "commit.gpgsign=false"}, args...)...)
		cmd.Dir = project
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
	}
	git("init", "-q")
	git("add", "-A")
	git("commit", "-qm", "fixture project")
	answers := "learner answer: 42\n"
	write(".kogen/local/evidence/run-1/learner/answers.txt", answers)
	manifestRel := ".kogen/local/evidence/run-1/manifest.json"
	writeManifest := func(files map[string]string) string {
		doc, err := json.Marshal(map[string]any{"row": "row-synthetic", "files": files})
		if err != nil {
			t.Fatal(err)
		}
		write(manifestRel, string(doc))
		return sha(string(doc))
	}
	var env []string
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(kv, "KOGEN_PROVIDER_URL=") && !strings.HasPrefix(kv, "KOGEN_ACCEPTANCE_") {
			env = append(env, kv)
		}
	}
	env = append(env, "HOME="+home)
	run := func(extra ...string) (int, result, int) {
		cmd := exec.Command(binary, append([]string{"--project", project, "--slug", "abc", "--request", "-"}, extra...)...)
		cmd.Stdin = strings.NewReader("Add calc.is_even(n).\n")
		cmd.Env = env
		var out, stderr bytes.Buffer
		cmd.Stdout, cmd.Stderr = &out, &stderr
		err := cmd.Run()
		code := 0
		if err != nil {
			e, ok := err.(*exec.ExitError)
			if !ok {
				t.Fatalf("run: %v; stderr %s", err, &stderr)
			}
			code = e.ExitCode()
		}
		var doc result
		if err := json.Unmarshal(out.Bytes(), &doc); err != nil {
			t.Fatalf("stdout %q: %v", out.String(), err)
		}
		return code, doc, bytes.Count(out.Bytes(), []byte("\n"))
	}
	good := writeManifest(map[string]string{"learner/answers.txt": sha(answers)})
	usage := func(code int, doc result, lines int, flags ...string) {
		t.Helper()
		if code != 2 || doc.ExitCode != 2 || doc.Intent != nil || doc.Error == nil || lines != 1 {
			t.Fatalf("want exit 2 with one JSON line, got %d %+v (%d lines)", code, doc, lines)
		}
		for _, f := range flags {
			if !strings.Contains(*doc.Error, f) {
				t.Fatalf("usage error %q does not name %s", *doc.Error, f)
			}
		}
	}
	code, doc, lines := run("--evidence-manifest", manifestRel)
	usage(code, doc, lines, "--evidence-manifest", "--evidence-manifest-sha256")
	code, doc, lines = run("--evidence-manifest-sha256", good)
	usage(code, doc, lines, "--evidence-manifest", "--evidence-manifest-sha256")
	code, doc, lines = run("--evidence-manifest", manifestRel, "--evidence-manifest-sha256", "ABC")
	usage(code, doc, lines, "--evidence-manifest-sha256")
	code, doc, lines = run("--evidence-manifest", manifestRel, "--evidence-manifest-sha256", strings.Repeat("0", 64))
	if code != 1 || doc.ExitCode != 1 || doc.Intent != nil || doc.Error == nil || lines != 1 ||
		!strings.Contains(*doc.Error, "shape/evidence_") || !strings.Contains(*doc.Error, manifestRel) {
		t.Fatalf("wrong digest: %d %+v (%d lines)", code, doc, lines)
	}
	gone := writeManifest(map[string]string{"learner/answers.txt": sha(answers), "learner/gone.txt": sha("gone")})
	code, doc, lines = run("--evidence-manifest", manifestRel, "--evidence-manifest-sha256", gone)
	if code != 1 || doc.ExitCode != 1 || doc.Intent != nil || doc.Error == nil || lines != 1 ||
		!strings.Contains(*doc.Error, "shape/evidence_") || !strings.Contains(*doc.Error, "learner/gone.txt") {
		t.Fatalf("missing file: %d %+v (%d lines)", code, doc, lines)
	}
}
