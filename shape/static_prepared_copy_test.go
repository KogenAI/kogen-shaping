package shape

// Integration tests of the prepared static-check copy a Shape session keeps between rounds
// (shape-static-prepared-copy-reused-by-diff). Each test shapes a request through the real Shape
// entry point with a scripted shaper, a setup stub that logs its working directory and sleeps,
// and one fake check through the fakeStaticChecks seam.

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/KogenAI/kogen-loop/sys"
)

// pcRun observes one shaped session: the directories the setup stub ran in, the directory each
// round's check ran in, and (when compare) whether that directory equals a fresh Materialize.
type pcRun struct {
	f       *shpFx
	log     string
	compare bool
	mutate  func(round int, dir string)
	mu      sync.Mutex
	round   int
	cur     map[int]string
	prevOK  map[int]bool
	equal   map[int]string
}

func (r *pcRun) setupDirs() []string {
	b, _ := os.ReadFile(r.log)
	var out []string
	for _, l := range strings.Split(string(b), "\n") {
		if strings.HasPrefix(filepath.Base(l), "kogen-static-") {
			out = append(out, l)
		}
	}
	return out
}

func (r *pcRun) eventDirs() []string {
	var out []string
	for _, e := range shpNamed(r.f.events(), "static_checks") {
		if d, ok := e["dir"].(string); ok && d != "" {
			out = append(out, d)
		}
	}
	return out
}

// pcList is path -> kind, mode and bytes of dir, without .git and .kogen/local.
func pcList(dir string) (map[string]string, error) {
	out := map[string]string{}
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(dir, p)
		rel = filepath.ToSlash(rel)
		if rel == ".git" || rel == ".kogen/local" {
			return filepath.SkipDir
		}
		switch {
		case d.Type()&fs.ModeSymlink != 0:
			t, _ := os.Readlink(p)
			out[rel] = "link " + t
		case d.Type().IsRegular():
			b, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			fi, err := d.Info()
			if err != nil {
				return err
			}
			out[rel] = "file " + fi.Mode().Perm().String() + " " + strconv.Itoa(len(b)) + " " + string(b)
		}
		return nil
	})
	return out, err
}

// freshDiff compares dir with a fresh Materialize of the current candidate tree; "" means equal.
func (r *pcRun) freshDiff(dir string, n int) string {
	if dir == "" {
		return "no static copy directory in the setup log"
	}
	tree, err := r.f.Repo.Tree(r.f.Repo.Head(), nil)
	if err != nil {
		return "tree: " + err.Error()
	}
	fresh := filepath.Join(r.f.Aux, "pc-fresh-"+strconv.Itoa(n))
	if _, err := r.f.Repo.Materialize(tree, fresh); err != nil {
		return "materialize: " + err.Error()
	}
	want, err1 := pcList(fresh)
	got, err2 := pcList(dir)
	if err1 != nil || err2 != nil {
		return "list error"
	}
	var diffs []string
	for p, v := range want {
		if g, ok := got[p]; !ok {
			diffs = append(diffs, "missing "+p)
		} else if g != v {
			diffs = append(diffs, "differs "+p)
		}
	}
	for p := range got {
		if _, ok := want[p]; !ok {
			diffs = append(diffs, "extra "+p)
		}
	}
	sort.Strings(diffs)
	return strings.Join(diffs, ", ")
}

func (r *pcRun) observe() {
	r.mu.Lock()
	r.round++
	n := r.round
	r.mu.Unlock()
	dirs := r.setupDirs()
	dir := ""
	if len(dirs) > 0 {
		dir = dirs[len(dirs)-1]
	}
	r.cur[n] = dir
	if n >= 2 {
		if ed := r.eventDirs(); len(ed) > 0 {
			_, err := os.Stat(ed[len(ed)-1])
			r.prevOK[n] = err == nil
		}
	}
	if r.compare {
		r.equal[n] = r.freshDiff(dir, n)
	}
	if r.mutate != nil {
		r.mutate(n, dir)
	}
}

// pcSetup builds the fixture: a setup stub that logs its working directory and sleeps 0.3 s, and
// one fake check that observes the copy it runs in.
func pcSetup(t *testing.T, compare bool, mutate func(round int, dir string), steps ...shpStep) *pcRun {
	t.Helper()
	f := newShpFx(t, steps...)
	r := &pcRun{f: f, compare: compare, mutate: mutate, cur: map[int]string{}, prevOK: map[int]bool{}, equal: map[int]string{}}
	r.log = filepath.Join(f.Aux, "pc-setup-log")
	command := "true kogen-pc-" + nonWord.ReplaceAllString(t.Name(), "-")
	fakeStaticChecks.Store(command, func(ctx context.Context) (sys.Result, error) {
		r.observe()
		return sys.Result{}, nil
	})
	t.Cleanup(func() { fakeStaticChecks.Delete(command) })
	f.write(".kogen/project.yaml", "version: 1\ncommands:\n  setup:\n    - 'pwd >> "+r.log+"; sleep 0.3'\n  checks:\n    - name: probe\n      run: '"+command+"'\n  acceptance: {run: sh accept.sh, steps_dir: features/steps}\n")
	f.write("mix.lock", "%{}\n")
	f.git("add", "-A")
	f.git("commit", "-qm", "pc fixture")
	return r
}

// pcPackages are different packages of one session, one per id (they differ in the step file),
// optionally followed by an acknowledgment of the unchanged last package.
func pcPackages(ack bool, ids ...string) []shpStep {
	var steps []shpStep
	for i, id := range ids {
		files := shpFiles()
		if i > 0 {
			files["files"].([]any)[2] = map[string]any{"path": "features/steps/is-even__steps.js", "content": shpSteps + "// round " + id + "\n"}
		}
		steps = append(steps, shpSubmit(id, files))
	}
	if ack {
		steps = append(steps, shpAck(ids[len(ids)-1]+"-ack"))
	}
	return steps
}

func pcCountLines(stderr, text string) int {
	n := 0
	for _, l := range strings.Split(stderr, "\n") {
		if strings.Contains(l, text) {
			n++
		}
	}
	return n
}

// TestStaticPreparedCopyReusedByDiff: round 2 changes the step file only; the kept copy is updated
// by diff, setup does not run again, and the round's copy_ms is near 0.
func TestStaticPreparedCopyReusedByDiff(t *testing.T) {
	r := pcSetup(t, false, nil, pcPackages(true, "c1", "c2")...)
	if exit, err := r.f.shape("Add calc.is_even(n)."); err != nil || exit != 0 {
		t.Fatalf("shape exit %d, err %v", exit, err)
	}
	if got := len(r.setupDirs()); got != 1 {
		t.Errorf("the setup stub ran %d times, want 1", got)
	}
	events := shpNamed(r.f.events(), "static_checks")
	if len(events) < 2 {
		t.Fatalf("static_checks events %d, want at least 2", len(events))
	}
	if ms, _ := events[0]["copy_ms"].(float64); ms < 300 {
		t.Errorf("round 1 copy_ms %v, want at least the stub delay 300", events[0]["copy_ms"])
	}
	if ms, _ := events[1]["copy_ms"].(float64); ms >= 300 {
		t.Errorf("round 2 copy_ms %v, want below the stub delay 300", events[1]["copy_ms"])
	}
	stderr := r.f.Stderr.String()
	if got := pcCountLines(stderr, "in a fresh copy:"); got != 1 {
		t.Errorf("%d progress lines contain \"in a fresh copy:\", want 1", got)
	}
	if !strings.Contains(stderr, "kogen: static checks: the prepared copy was updated by diff for 1 file\n") &&
		!strings.Contains(stderr, "kogen: static checks: the prepared copy was updated by diff for 1 file (") {
		t.Errorf("the progress does not show the diff line for 1 file:\n%s", stderr)
	}
	if strings.Contains(stderr, "could not be reused") {
		t.Errorf("the progress shows a fallback:\n%s", stderr)
	}
}

// TestStaticPreparedCopyLockChangeRerunsSetup: the check of round 1 rewrites mix.lock in the
// checkout, so round 2's candidate has a changed lockfile; setup runs again and the progress says why.
func TestStaticPreparedCopyLockChangeRerunsSetup(t *testing.T) {
	r := pcSetup(t, false, nil, pcPackages(true, "c1", "c2")...)
	r.mutate = func(round int, dir string) {
		if round == 1 {
			if err := os.WriteFile(filepath.Join(r.f.Root, "mix.lock"), []byte("%{\"dep\" => 2}\n"), 0o644); err != nil {
				t.Error(err)
			}
		}
	}
	if exit, err := r.f.shape("Add calc.is_even(n)."); err != nil || exit != 0 {
		t.Fatalf("shape exit %d, err %v", exit, err)
	}
	if got := len(r.setupDirs()); got != 2 {
		t.Errorf("the setup stub ran %d times, want 2", got)
	}
	stderr := r.f.Stderr.String()
	if !strings.Contains(stderr, "kogen: static checks: setup ran again because the lockfile digest changed") {
		t.Errorf("the progress does not say the lockfile digest changed:\n%s", stderr)
	}
	if got := pcCountLines(stderr, "in a fresh copy:"); got != 1 {
		t.Errorf("%d progress lines contain \"in a fresh copy:\", want 1 (round 2 reuses the copy)", got)
	}
}

// TestStaticPreparedCopyEqualsFresh: the updated copy equals a fresh Materialize (added, removed
// and mode-changed files), and a copy a check corrupted falls back to a fresh one.
func TestStaticPreparedCopyEqualsFresh(t *testing.T) {
	r := pcSetup(t, true, nil, pcPackages(true, "c1", "c2", "c3")...)
	r.mutate = func(round int, dir string) {
		switch round {
		case 1:
			if err := os.Remove(filepath.Join(r.f.Root, "app.txt")); err != nil {
				t.Error(err)
			}
			if err := os.Chmod(filepath.Join(r.f.Root, "calc.js"), 0o755); err != nil {
				t.Error(err)
			}
			if err := os.WriteFile(filepath.Join(r.f.Root, "added.txt"), []byte("added\n"), 0o644); err != nil {
				t.Error(err)
			}
		case 2:
			if err := os.WriteFile(filepath.Join(dir, "calc.js"), []byte("corrupt\n"), 0o755); err != nil {
				t.Error(err)
			}
		}
	}
	if exit, err := r.f.shape("Add calc.is_even(n)."); err != nil || exit != 0 {
		t.Fatalf("shape exit %d, err %v", exit, err)
	}
	if got := r.equal[2]; got != "" {
		t.Errorf("round 2 copy differs from a fresh Materialize: %s", got)
	}
	if got := r.equal[3]; got != "" {
		t.Errorf("round 3 copy differs from a fresh Materialize: %s", got)
	}
	stderr := r.f.Stderr.String()
	if !strings.Contains(stderr, "kogen: static checks: the prepared copy was updated by diff for") {
		t.Errorf("the progress does not show the diff line:\n%s", stderr)
	}
	if !strings.Contains(stderr, "kogen: static checks: the prepared copy could not be reused; using a fresh copy") {
		t.Errorf("the progress does not show the fallback line:\n%s", stderr)
	}
	if got := len(r.setupDirs()); got != 2 {
		t.Errorf("the setup stub ran %d times, want 2 (round 1 and the round 3 fallback)", got)
	}
}

// TestStaticPreparedCopyLifecycle: the kept directory exists between rounds and is removed when
// the session ends, errors or is cancelled.
func TestStaticPreparedCopyLifecycle(t *testing.T) {
	// goneAfterShape asserts every observed static copy directory is removed once Shape returned.
	goneAfterShape := func(t *testing.T, r *pcRun) {
		t.Helper()
		seen := map[string]bool{}
		for _, d := range append(r.setupDirs(), r.eventDirs()...) {
			seen[d] = true
		}
		if len(seen) == 0 {
			t.Fatal("no static copy directory was observed")
		}
		for d := range seen {
			if _, err := os.Stat(d); err == nil {
				t.Errorf("static copy directory %s still exists after the session", d)
			}
		}
	}

	t.Run("end", func(t *testing.T) {
		r := pcSetup(t, false, nil, pcPackages(true, "c1", "c2", "c3")...)
		if exit, err := r.f.shape("Add calc.is_even(n)."); err != nil || exit != 0 {
			t.Fatalf("shape exit %d, err %v", exit, err)
		}
		if !r.prevOK[2] || !r.prevOK[3] {
			t.Errorf("the kept directory did not exist between rounds: %v", r.prevOK)
		}
		goneAfterShape(t, r)
	})

	t.Run("error", func(t *testing.T) {
		steps := append(pcPackages(false, "c1", "c2"), shpStep{status: 400, code: "invalid_request_error"})
		r := pcSetup(t, false, nil, steps...)
		_, _ = r.f.shape("Add calc.is_even(n).")
		goneAfterShape(t, r)
	})

	t.Run("cancel", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		r := pcSetup(t, false, func(round int, dir string) {
			if round == 2 {
				cancel()
			}
		}, pcPackages(true, "c1", "c2", "c3")...)
		f := r.f
		f.newSession()
		_, _ = Shape(ctx, f.S, ShapeInput{Project: f.Root, Tools: fixtureTools(f.S), Slug: shpSlug, Request: "Add calc.is_even(n).", Client: f.Client, Now: f.Now})
		goneAfterShape(t, r)
	})
}

// A check touching a file that the next diff replaces must still force a fresh copy.
func TestStaticPreparedCopyChangedFileCorruptionFallsBack(t *testing.T) {
	r := pcSetup(t, false, nil, pcPackages(true, "c1", "c2")...)
	r.mutate = func(round int, dir string) {
		if round == 1 {
			if err := os.WriteFile(filepath.Join(dir, "features/steps/is-even__steps.js"), []byte("corrupt"), 0644); err != nil {
				t.Error(err)
			}
		}
	}
	if exit, err := r.f.shape("Add calc.is_even(n)."); err != nil || exit != 0 {
		t.Fatalf("shape exit %d: %v", exit, err)
	}
	if len(r.setupDirs()) != 2 || !strings.Contains(r.f.Stderr.String(), "the prepared copy could not be reused; using a fresh copy") {
		t.Fatalf("expected fallback: setups %v\n%s", r.setupDirs(), r.f.Stderr.String())
	}
}

// A check error after the first setup must not orphan the as-yet-unowned copy.
func TestStaticPreparedCopyFirstCheckErrorCleansUp(t *testing.T) {
	r := pcSetup(t, false, nil, pcPackages(false, "c1")...)
	command := "true kogen-pc-" + nonWord.ReplaceAllString(t.Name(), "-")
	fakeStaticChecks.Store(command, func(context.Context) (sys.Result, error) { return sys.Result{}, fmt.Errorf("check error") })
	_, _ = r.f.shape("Add calc.is_even(n).")
	dirs := r.setupDirs()
	if len(dirs) != 1 {
		t.Fatalf("expected one copy: %v", dirs)
	}
	if _, err := os.Stat(dirs[0]); !os.IsNotExist(err) {
		t.Fatalf("copy remains after error: %v", err)
	}
}

func TestStaticPreparedCopyGoSumAndHead(t *testing.T) {
	for _, tc := range []struct {
		name string
		head bool
	}{{"go.sum", false}, {"head", true}} {
		t.Run(tc.name, func(t *testing.T) {
			r := pcSetup(t, false, nil, pcPackages(true, "c1", "c2")...)
			r.mutate = func(round int, dir string) {
				if round != 1 {
					return
				}
				if err := os.WriteFile(filepath.Join(r.f.Root, "go.sum"), []byte("example v1 h1:abc\n"), 0644); err != nil {
					t.Error(err)
				}
				if tc.head {
					r.f.git("add", "go.sum")
					r.f.git("commit", "-qm", "new head")
				}
			}
			if exit, err := r.f.shape("Add calc.is_even(n)."); err != nil || exit != 0 {
				t.Fatalf("shape exit %d: %v", exit, err)
			}
			if len(r.setupDirs()) != 2 {
				t.Fatalf("setup directories: %v", r.setupDirs())
			}
			want := "setup ran again because the lockfile digest changed"
			if tc.head {
				want = "the prepared copy could not be reused; using a fresh copy"
			}
			if !strings.Contains(r.f.Stderr.String(), want) {
				t.Fatalf("missing %q: %s", want, r.f.Stderr.String())
			}
		})
	}
}

func TestStaticPreparedCopyZeroDiff(t *testing.T) {
	r := pcSetup(t, false, nil)
	tree, err := r.f.Repo.Tree(r.f.Repo.Head(), nil)
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(r.f.Aux, "zero-copy")
	if _, err := r.f.Repo.Materialize(tree, dir); err != nil {
		t.Fatal(err)
	}
	g := &staticGateRunner{repo: r.f.Repo, kept: &staticPreparedCopy{dir: dir, tree: tree}}
	n, _, err := g.updateKeptCopy(tree)
	if err != nil || n != 0 {
		t.Fatalf("zero diff: %d, %v", n, err)
	}
}
