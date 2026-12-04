package shape

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/KogenAI/kogen-verification/verify"
)

// reuseSession drives certify and applyCertification of a fixture shaping session round by round.
// The fixture acceptance runner (accept.sh) is the readiness stub and counts its starts in the
// trace file; a start in a round means that round ran readiness. A go stub first on the session
// PATH lets a round change the go version output without touching the tree.
type reuseSession struct {
	t    *testing.T
	f    *shpFx
	sh   *shaping
	stub string
}

type reuseRound struct {
	cert     certification
	err      error
	ran      bool
	stderr   string
	obsFiles int
}

func newReuseSession(t *testing.T) *reuseSession {
	t.Helper()
	f := newShpFx(t)
	stub := t.TempDir()
	for name, body := range map[string]string{
		"go":        "#!/bin/sh\ncat \"$(dirname \"$0\")/goversion\"\n",
		"goversion": "go version go1.0.0 linux/amd64\n",
	} {
		mode := os.FileMode(0o755)
		if name == "goversion" {
			mode = 0o644
		}
		if err := os.WriteFile(filepath.Join(stub, name), []byte(body), mode); err != nil {
			t.Fatal(err)
		}
	}
	f.Env = append(f.Env, "PATH="+stub+":"+f.S.Getenv("PATH"))
	f.newSession()
	sh := f.shaping()
	sh.request = "Add calc.is_even(n)."
	sh.role = sh.cfg.Models["shape"]
	sh.rd = &verify.Readiness{Root: f.Root, Repo: f.Repo, Config: sh.cfg, Tools: fixtureTools(f.S), Evidence: sh.ev, BoundShapeAcceptance: true}
	return &reuseSession{t: t, f: f, sh: sh, stub: stub}
}

func (r *reuseSession) observationFiles() int {
	m, _ := filepath.Glob(filepath.Join(r.f.Root, ".kogen/local/shaping", shpSlug, "observations-*.txt"))
	return len(m)
}

// round writes the package, certifies it as the next submission and records what it ran and printed.
func (r *reuseSession) round(step, feature, goVersion string) reuseRound {
	r.t.Helper()
	r.f.write(".kogen/intents/"+shpSlug+"/intent.md", shpScopedIntentMD)
	r.f.write(".kogen/intents/"+shpSlug+"/acceptance.feature", shpFeature+feature)
	r.f.write("features/steps/is-even__steps.js", shpSteps+step)
	if goVersion == "" {
		goVersion = "go version go1.0.0 linux/amd64"
	}
	if err := os.WriteFile(filepath.Join(r.stub, "goversion"), []byte(goVersion+"\n"), 0o644); err != nil {
		r.t.Fatal(err)
	}
	traceBefore, stderrBefore := r.f.runs(), r.f.Stderr.Len()
	r.sh.submissions++
	c, err := r.sh.certify(context.Background(), nil, r.sh.rd, nil)
	r.sh.applyCertification(c)
	return reuseRound{
		cert:     c,
		err:      err,
		ran:      r.f.runs() > traceBefore,
		stderr:   r.f.Stderr.String()[stderrBefore:],
		obsFiles: r.observationFiles(),
	}
}

func reuseLines(stderr string) []string {
	var out []string
	for _, l := range strings.Split(stderr, "\n") {
		if strings.Contains(strings.ToLower(l), "reus") {
			out = append(out, l)
		}
	}
	return out
}

// TestCertifyReusesObservationOfEarlierCandidate: A, then B, then A again byte-identical. The
// return to A reuses round 1's observation: readiness does not run, one progress line names round
// 1, and the acknowledgment text and observations path are round 1's.
func TestCertifyReusesObservationOfEarlierCandidate(t *testing.T) {
	r := newReuseSession(t)
	first := r.round("", "", "")
	if !first.ran || first.err != nil {
		t.Fatalf("round 1: ran=%v err=%v", first.ran, first.err)
	}
	if mid := r.round("// package B\n", "", ""); !mid.ran {
		t.Fatalf("round 2 did not run readiness")
	}
	again := r.round("", "", "")
	if again.err != nil {
		t.Fatalf("round 3 errored: %v", again.err)
	}
	if again.ran {
		t.Fatalf("round 3 ran readiness; want the observation of round 1 reused")
	}
	lines := reuseLines(again.stderr)
	if len(lines) != 1 || !strings.Contains(lines[0], "round 1") {
		t.Fatalf("round 3 reuse line %v, want one line naming round 1", lines)
	}
	if again.cert.text != first.cert.text || again.cert.path != first.cert.path {
		t.Fatalf("round 3 text/path %q/%q differ from round 1 %q/%q", again.cert.text, again.cert.path, first.cert.text, first.cert.path)
	}
	if r.sh.lastObservationsPath != first.cert.path {
		t.Fatalf("current observations path %q, want round 1's %q", r.sh.lastObservationsPath, first.cert.path)
	}
	if again.obsFiles != first.obsFiles+1 {
		t.Fatalf("%d observation files after round 3, want only round 2's added (%d)", again.obsFiles, first.obsFiles+1)
	}
}

// TestCertifyReusedRedStaysRefused: a reused red observation is refused with its findings, the
// same acknowledgment text and observations path as the fresh one, and no observation file is
// written for the reuse.
func TestCertifyReusedRedStaysRefused(t *testing.T) {
	r := newReuseSession(t)
	first := r.round("", "", "")
	if first.err != nil || first.cert.out.kind != outObservations {
		t.Fatalf("round 1: err=%v out=%v", first.err, first.cert.out.kind)
	}
	r.round("// package B\n", "", "")
	before := r.observationFiles()
	again := r.round("", "", "")
	if again.err != nil {
		t.Fatalf("round 3 errored: %v", again.err)
	}
	if again.cert.out.kind != outObservations || again.cert.ready == nil || !again.cert.ready.Failures() {
		t.Fatalf("round 3 out=%v ready=%v, want a refused red observation", again.cert.out.kind, again.cert.ready)
	}
	if strings.Contains(again.cert.text, "accepted:") {
		t.Fatalf("round 3 gave a ready acknowledgment: %q", again.cert.text)
	}
	if again.cert.text != first.cert.text || again.cert.path != first.cert.path {
		t.Fatalf("round 3 text/path differ from round 1")
	}
	body, err := os.ReadFile(filepath.Join(r.f.Root, again.cert.path))
	if err != nil || !strings.Contains(string(body), "Even numbers") {
		t.Fatalf("round 3 observations do not name the failing scenario: %v", err)
	}
	if r.observationFiles() != before {
		t.Fatalf("round 3 wrote an observation file: %d -> %d", before, r.observationFiles())
	}
}

// TestCertifyObservationReuseMisses: a changed tree, acceptance feature or go version output, and
// a timed-out or unavailable observation, are all misses that run readiness again and print no
// reuse line. The go version case changes the toolchain while the previous observation is still
// the current one on the unchanged tree.
func TestCertifyObservationReuseMisses(t *testing.T) {
	if !isolatedTmp(t) {
		return
	}
	for _, tc := range []struct {
		name                 string
		step, feature, goVer string
		incomplete           string // "timeout" or "unavailable" for a first round that records nothing
	}{
		{name: "changed tree", step: "// x\n"},
		{name: "changed feature", feature: "# changed feature\n"},
		{name: "changed toolchain", goVer: "go version go9.9.9 linux/amd64"},
		{name: "timed out then same package", incomplete: "timeout"},
		{name: "unavailable then same package", incomplete: "unavailable"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := newReuseSession(t)
			if tc.incomplete == "" {
				first := r.round("", "", "")
				if !first.ran || first.err != nil {
					t.Fatalf("round 1: ran=%v err=%v", first.ran, first.err)
				}
				second := r.round(tc.step, tc.feature, tc.goVer)
				if second.err != nil {
					t.Fatalf("round 2 errored: %v", second.err)
				}
				if !second.ran {
					t.Fatalf("round 2 did not run readiness; a changed input must miss")
				}
				if lines := reuseLines(second.stderr); len(lines) != 0 {
					t.Fatalf("round 2 printed a reuse line: %v", lines)
				}
				return
			}
			// The first observation is incomplete and records nothing; the same package after it
			// must run readiness again.
			report := filepath.Join(r.f.Aux, "report")
			if tc.incomplete == "timeout" {
				original := r.f.read("accept.sh")
				r.f.write("accept.sh", "#!/bin/sh\necho run >> '"+r.f.Aux+"/trace'\nsleep 30\n")
				_, restore := verify.ContractShapeAcceptanceDeadline(500 * time.Millisecond)
				first := r.round("", "", "")
				restore()
				r.f.write("accept.sh", original)
				if !isAcceptanceTimeout(first.err) {
					t.Fatalf("round 1 err=%v, want an acceptance timeout", first.err)
				}
			} else {
				if err := os.Rename(report, report+".off"); err != nil {
					t.Fatal(err)
				}
				first := r.round("", "", "")
				if err := os.Rename(report+".off", report); err != nil {
					t.Fatal(err)
				}
				if first.err == nil {
					t.Fatalf("round 1 completed an observation without a report")
				}
			}
			second := r.round("", "", "")
			if second.err != nil {
				t.Fatalf("round 2 errored: %v", second.err)
			}
			if !second.ran {
				t.Fatalf("round 2 did not run readiness; an incomplete observation is never reused")
			}
			if lines := reuseLines(second.stderr); len(lines) != 0 {
				t.Fatalf("round 2 printed a reuse line: %v", lines)
			}
		})
	}
}

// A failed observation write must not become current or suppress the next check.
func TestCertifyObservationWriteFailureIsNotReused(t *testing.T) {
	r := newReuseSession(t)
	dir := filepath.Join(r.f.Root, ".kogen/local/shaping", shpSlug)
	moved := dir + "-moved"
	if err := os.Rename(dir, moved); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dir, []byte("not a directory"), 0o600); err != nil {
		t.Fatal(err)
	}
	first := r.round("", "", "")
	if first.err == nil || !first.ran {
		t.Fatalf("first round: ran=%v err=%v", first.ran, first.err)
	}
	if err := os.Remove(dir); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(moved, dir); err != nil {
		t.Fatal(err)
	}
	second := r.round("", "", "")
	if second.err != nil || !second.ran || len(reuseLines(second.stderr)) != 0 {
		t.Fatalf("second round: ran=%v err=%v stderr=%s", second.ran, second.err, second.stderr)
	}
}
