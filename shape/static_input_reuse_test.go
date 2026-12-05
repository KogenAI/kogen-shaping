package shape

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/KogenAI/kogen-coordinator/git"
	"github.com/KogenAI/kogen-loop/sys"
)

// Unit tests of the recognized-command scope and the input digest, and an integration test of
// pass reuse and toolchain-identity misses through the real Shape entry point.

func TestStaticInputScope(t *testing.T) {
	parallel(t)
	for _, tc := range []struct {
		command string
		root    string
		version string
	}{
		{"go vet ./...", ".", "go version"},
		{"go build ./...", ".", "go version"},
		{"gofmt -l .", ".", "go version"},
		{"(cd cli && go vet ./...)", "cli", "go version"},
		{"(cd a/b && go build ./...)", "a/b", "go version"},
		{"(cd beam && mix format --check-formatted)", "beam", "elixir --version"},
		{"mix compile", ".", "elixir --version"},
		{"  go vet ./...  ", ".", "go version"},
		// Compound, ambiguous or unknown commands are never recognized.
		{"sh custom.sh", "", ""},
		{"go test ./...", "", ""},
		{"mix test", "", ""},
		{"go vet ./... && go build ./...", "", ""},
		{"go vet ./...; true", "", ""},
		{"go vet ./... | tee out", "", ""},
		{"echo go vet", "", ""},
		{"(cd cli && go vet ./...); true", "", ""},
		{"(cd ../outside && go vet ./...)", "", ""},
		{"(cd -x && go vet ./...)", "", ""},
		{"GOFLAGS=-trimpath go vet ./...", "", ""},
		{"go vet ./...\ntrue", "", ""},
		{"", "", ""},
	} {
		root, version := staticInputScope(tc.command)
		if root != tc.root || version != tc.version {
			t.Errorf("%q: scope (%q, %q), want (%q, %q)", tc.command, root, version, tc.root, tc.version)
		}
	}
}

// sirTree commits the current checkout and returns its tree entries.
func sirTree(t *testing.T, f *approveFx) []git.TreeEntry {
	t.Helper()
	f.git("add", "-A")
	f.git("commit", "--allow-empty", "-qm", "inputs")
	tree, err := f.Repo.Tree(f.Repo.Head(), nil)
	if err != nil {
		t.Fatal(err)
	}
	entries, err := f.Repo.TreeEntries(tree)
	if err != nil {
		t.Fatal(err)
	}
	return entries
}

func TestStaticScopeHash(t *testing.T) {
	parallel(t)
	f := newApproveFx(t)
	g := &staticGateRunner{repo: f.Repo}
	f.write("cli/main.go", "package main\n")
	f.write("cli/notes.txt", "notes\n")
	f.write("cli/go.sum", "sum\n")
	f.write("beam/lib/example.ex", "defmodule Example do\nend\n")
	f.write("beam/mix.lock", "%{}\n")
	const command = "(cd cli && go vet ./...)"
	hash := func(entries []git.TreeEntry, root, command string) string {
		t.Helper()
		sum, ok := g.staticScopeHash(context.Background(), entries, root, command)
		if !ok || sum == "" {
			t.Fatalf("scope %q of %q: no digest", root, command)
		}
		return sum
	}
	entries := sirTree(t, f)
	// An empty project scope still has a deterministic, command-bound digest.
	empty := hash(nil, "empty", command)
	if empty != hash(nil, "empty", command) || empty == hash(nil, "empty", "go build ./...") {
		t.Fatal("empty scope digest is not deterministic and command-bound")
	}
	base := hash(entries, "cli", command)

	// Deterministic order: the same entries in another order give the same digest.
	reversed := slices.Clone(entries)
	slices.Reverse(reversed)
	if got := hash(reversed, "cli", command); got != base {
		t.Errorf("reordered entries: digest %s, want %s", got, base)
	}
	// The exact command text is part of the digest.
	if got := hash(entries, "cli", "(cd cli && go build ./...)"); got == base {
		t.Error("another command over the same scope has the same digest")
	}
	// An ordinary file outside the project root cannot affect the digest.
	f.write("beam/lib/example.ex", "defmodule Example do\n  def value, do: 2\nend\n")
	if got := hash(sirTree(t, f), "cli", command); got != base {
		t.Errorf("an outside-root edit changed the digest: %s, want %s", got, base)
	}
	// Every file under the root counts, irrespective of extension.
	f.write("cli/notes.txt", "changed notes\n")
	notes := hash(sirTree(t, f), "cli", command)
	if notes == base {
		t.Error("a non-Go edit under the root did not change the digest")
	}
	// A lockfile outside the root counts too.
	f.write("beam/mix.lock", "%{\"dep\" => 1}\n")
	lock := hash(sirTree(t, f), "cli", command)
	if lock == notes {
		t.Error("an outside-root lockfile edit did not change the digest")
	}
	// Path framing: the same bytes at another path are other inputs.
	f.write("cli/p.txt", "payload\n")
	atP := hash(sirTree(t, f), "cli", command)
	if err := os.Remove(filepath.Join(f.Root, "cli", "p.txt")); err != nil {
		t.Fatal(err)
	}
	f.write("cli/q.txt", "payload\n")
	if atQ := hash(sirTree(t, f), "cli", command); atP == atQ {
		t.Error("moving bytes to another path did not change the digest")
	}
	// Byte framing: the same total bytes split differently between files are other inputs.
	f.write("cli/x.txt", "ab")
	f.write("cli/y.txt", "c")
	split1 := hash(sirTree(t, f), "cli", command)
	f.write("cli/x.txt", "a")
	f.write("cli/y.txt", "bc")
	if split2 := hash(sirTree(t, f), "cli", command); split1 == split2 {
		t.Error("a different byte split between the same paths has the same digest")
	}
	// The repository root scope includes every file.
	root := hash(sirTree(t, f), ".", "go vet ./...")
	f.write("beam/lib/example.ex", "defmodule Example do\n  def value, do: 3\nend\n")
	if got := hash(sirTree(t, f), ".", "go vet ./..."); got == root {
		t.Error("a root-scope edit outside cli did not change the digest")
	}
}

func TestStaticScopeHashUncomputable(t *testing.T) {
	parallel(t)
	f := newApproveFx(t)
	g := &staticGateRunner{repo: f.Repo}
	f.write("cli/main.go", "package main\n")
	entries := sirTree(t, f)
	if sum, ok := g.staticScopeHash(context.Background(), entries, "cli", "(cd cli && go vet ./...)"); !ok || sum == "" {
		t.Fatalf("ordinary inputs: no digest (%q, %v)", sum, ok)
	}
	// A link to bytes that do not exist in the candidate: the scope cannot be read reliably.
	if err := os.Symlink("missing-source", filepath.Join(f.Root, "cli", "unreadable")); err != nil {
		t.Fatal(err)
	}
	entries = sirTree(t, f)
	if sum, ok := g.staticScopeHash(context.Background(), entries, "cli", "(cd cli && go vet ./...)"); ok || sum != "" {
		t.Fatalf("a symlinked input gave a digest: %q", sum)
	}
	// The same link outside the project root and not a lockfile is not an input at all.
	f.write("beam/keep.ex", "keep\n")
	if err := os.Symlink("missing-source", filepath.Join(f.Root, "beam", "unreadable")); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(f.Root, "cli", "unreadable")); err != nil {
		t.Fatal(err)
	}
	entries = sirTree(t, f)
	if sum, ok := g.staticScopeHash(context.Background(), entries, "cli", "(cd cli && go vet ./...)"); !ok || sum == "" {
		t.Fatalf("an outside-root link blocked the cli digest: %q", sum)
	}
}

// A wrapper root reached through a Git symlink cannot be scoped by prefix:
// the command reads the target subtree rather than paths beneath the link.
func TestStaticScopeHashSymlinkRoot(t *testing.T) {
	parallel(t)
	f := newApproveFx(t)
	f.write("target/main.go", "package main\n")
	if err := os.Symlink("target", filepath.Join(f.Root, "cli")); err != nil {
		t.Fatal(err)
	}
	entries := sirTree(t, f)
	g := &staticGateRunner{repo: f.Repo}
	for _, root := range []string{"cli", "cli/nested"} {
		if sum, ok := g.staticScopeHash(context.Background(), entries, root, "(cd "+root+" && go vet ./...)"); ok || sum != "" {
			t.Errorf("symlinked root %q gave digest %q", root, sum)
		}
	}
}

// TestStaticPassReuseIdentity shapes two identical submissions with a recognized check whose
// toolchain identity probe is controlled locally: a stable identity reuses the round-one pass;
// a failed or empty probe is a miss and the check runs again.
func TestStaticPassReuseIdentity(t *testing.T) {
	for _, tc := range []struct {
		name   string
		probe  string
		reused bool
	}{
		{"stable", "printf 'go version go1.27.2 linux/amd64\\n'", true},
		{"failed", "exit 127", false},
		{"empty", "exit 0", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newShpFx(t, shpSubmit("c1", shpFiles()), shpSubmit("c2", shpFiles()))
			command := "go vet -kogen-identity-" + nonWord.ReplaceAllString(t.Name(), "-") + " ./..."
			var calls atomic.Int32
			fakeStaticChecks.Store(command, func(context.Context) (sys.Result, error) {
				calls.Add(1)
				stmWork()
				return sys.Result{}, nil
			})
			t.Cleanup(func() { fakeStaticChecks.Delete(command) })
			f.write(".kogen/project.yaml", "version: 1\ncommands:\n  checks:\n    - name: vet\n      run: '"+command+"'\n  acceptance: {run: sh accept.sh, steps_dir: features/steps}\n")
			f.git("add", "-A")
			f.git("commit", "-qm", "identity fixture")
			if err := os.WriteFile(filepath.Join(f.Aux, "go"), []byte("#!/bin/sh\ncase \"$1\" in version) "+tc.probe+";; esac\n"), 0o755); err != nil {
				t.Fatal(err)
			}
			f.Env = append(f.Env, "PATH="+f.Aux+string(os.PathListSeparator)+os.Getenv("PATH"))
			literal := orderLiteralRefusal()
			f.Prov.route = func(req map[string]any) *shpStep {
				if literalRequest(req) {
					return &literal
				}
				return nil
			}
			_, _ = f.shape(orderCodeRequest)
			events := shpNamed(f.events(), "static_checks")
			if len(events) != 2 {
				t.Fatalf("need two static gate rounds, got %d\n%s", len(events), f.Stderr.String())
			}
			first, second := stmEntry(t, events, 1, "vet"), stmEntry(t, events, 2, "vet")
			if first["status"] != "passed" || first["reused"] != false || first["wall_ms"].(float64) <= 0 {
				t.Fatalf("round 1 entry: %v", first)
			}
			if second["status"] != "passed" || second["reused"] != tc.reused {
				t.Fatalf("round 2 entry: %v (want reused %v)", second, tc.reused)
			}
			if tc.reused {
				if second["wall_ms"].(float64) != 0 || calls.Load() != 1 || events[1]["copy_ms"].(float64) != 0 || events[1]["reused"] != true {
					t.Fatalf("round 2 did not reuse the pass: %v calls %d copy_ms %v", second, calls.Load(), events[1]["copy_ms"])
				}
				if !strings.Contains(f.Stderr.String(), "kogen: static check vet reused from round 1") {
					t.Fatalf("missing reuse progress:\n%s", f.Stderr.String())
				}
			} else {
				if second["wall_ms"].(float64) <= 0 || calls.Load() != 2 {
					t.Fatalf("round 2 did not run again: %v calls %d", second, calls.Load())
				}
			}
		})
	}
}
