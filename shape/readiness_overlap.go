package shape

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/KogenAI/kogen-coordinator/project"
	"github.com/KogenAI/kogen-loop/sys"
	"github.com/KogenAI/kogen-verification/verify"
)

// certification is what one readiness observation of the package on disk leaves: the feedback and
// outcome it gives, and, for a fresh check, its result and observations.
type certification struct {
	text         string
	out          outcome
	ready        *verify.Ready // the fresh check's result; nil when the checked observations were reused
	path         string        // the observations file, relative to the checkout
	observations string        // the observations of a failing result
	fresh        bool          // the observations were written
	toolchain    string        // the toolchain identity the observation was recorded under
}

// gateEffects are the changes of shaping state that the readiness gates make while a readiness
// observation overlaps other checks. They are applied when the observation is used.
type gateEffects struct {
	unpassable    *completedUnpassable
	unpassableSet bool
	preparation   []preparationSignature
}

func (sh *shaping) applyGateEffects(fx *gateEffects) {
	if fx.unpassableSet {
		sh.unpassableResult = fx.unpassable
	}
	sh.preparationRefused = append(sh.preparationRefused, fx.preparation...)
}

// deferredEvidence is the evidence of an overlapped readiness observation: time and counts are
// accounted at once, events are held until the observation is used, so they are recorded in the
// fixed order of the checks and never in completion order.
type deferredEvidence struct {
	ev     *Evidence
	mu     sync.Mutex
	events []map[string]any
}

var _ verify.Evidence = (*deferredEvidence)(nil)

func (d *deferredEvidence) Count(kind string) { d.ev.Count(kind) }

func (d *deferredEvidence) Timed(phase string, fn func() error) error { return d.ev.Timed(phase, fn) }

func (d *deferredEvidence) Record(event map[string]any) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.events = append(d.events, event)
}

func (d *deferredEvidence) Probe(fn func() (verify.ProbeResult, error)) (verify.ProbeResult, error) {
	t := d.ev.Millis()
	r, err := fn()
	ended := d.ev.Millis()
	d.Record(probeEvent(t, ended, r, err))
	d.ev.Interval("probe", t, ended)
	return r, err
}

// flush records the held events in the order they happened.
func (d *deferredEvidence) flush() {
	d.mu.Lock()
	events := d.events
	d.events = nil
	d.mu.Unlock()
	for _, e := range events {
		d.ev.Record(e)
	}
}

// readinessRun is the readiness observation of a submitted package that runs together with the
// static checks and the model checks.
type readinessRun struct {
	cancel context.CancelFunc
	done   chan struct{}
	hash   string // the package the observation started on
	cert   certification
	err    error
	events *deferredEvidence
	fx     gateEffects

	// overlapped is set by the caller that ran static or model checks while the observation had
	// not ended.
	overlapped bool
	started    time.Time
	wallMS     atomic.Int64 // the wall time of the observation, set before done is closed
	endedMS    atomic.Int64 // when it ended, in the evidence's milliseconds, set before done is closed
	finished   atomic.Bool
}

// stop abandons the observation and waits for it to end; it does nothing for a nil run.
func (r *readinessRun) stop() {
	if r == nil {
		return
	}
	r.cancel()
	<-r.done
}

// lockedWriter makes the session's progress lines safe to write from concurrent checks.
type lockedWriter struct {
	mu sync.Mutex
	w  io.Writer
}

func (l *lockedWriter) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.w.Write(p)
}

// startReadiness starts the readiness observation of the package on disk, with the separate
// working copy readiness always uses. Nothing it observes changes shaping state or the events
// until joinReadiness uses it.
func (sh *shaping) startReadiness(ctx context.Context, files []string, hash string) *readinessRun {
	if _, ok := sh.s.Stderr.(*lockedWriter); !ok {
		sh.s.Stderr = &lockedWriter{w: sh.s.Stderr}
	}
	ctx, cancel := context.WithCancel(ctx)
	run := &readinessRun{cancel: cancel, done: make(chan struct{}), hash: hash, events: &deferredEvidence{ev: sh.ev}, started: time.Now()}
	// Computing the protected files writes the configuration's diagnostics: the observation gets
	// its own copy, as it runs while the shaping's package hash is computed.
	cfg := *sh.cfg
	rd := *sh.rd
	rd.Config, rd.Evidence = &cfg, run.events
	rd.Gate = func(ready *verify.Ready) error {
		if err := readinessGate(ready); err != nil {
			return err
		}
		if err := sh.preparationGateInto(ready, &run.fx); err != nil {
			return err
		}
		return sh.unpassableGateInto(ctx, ready, run.events.Record, &run.fx)
	}
	go func() {
		defer close(run.done)
		run.cert, run.err = sh.observeReadiness(ctx, files, &rd, &run.fx)
		run.wallMS.Store(time.Since(run.started).Milliseconds())
		run.endedMS.Store(sh.ev.Millis())
		run.finished.Store(true)
	}()
	return run
}

// readinessTimeoutRepeated is the last line of the refusal of a readiness that timed out twice.
const readinessTimeoutRepeated = "Readiness was repeated alone after the concurrent checks ended; both runs timed out."

// observeReadiness is one readiness observation of the package on disk: the test seam
// readinessObserver when set, otherwise certify.
func (sh *shaping) observeReadiness(ctx context.Context, files []string, rd *verify.Readiness, fx *gateEffects) (certification, error) {
	if sh.readinessObserver != nil {
		return sh.readinessObserver(ctx, files)
	}
	return sh.certify(ctx, files, rd, fx)
}

// isAcceptanceTimeout reports whether err is the refusal of an acceptance run that exceeded its time limit.
func isAcceptanceTimeout(err error) bool {
	e, ok := sys.AsError(err)
	return ok && e.Class == "intent" && e.Reason == "not_ready" && e.Detail == "acceptance timed out" &&
		len(e.Lines) > 0 && strings.HasPrefix(e.Lines[0], "acceptance timed out")
}

// phaseIntervals is how many intervals the evidence holds for phase.
func (sh *shaping) phaseIntervals(phase string) int {
	sh.ev.mu.Lock()
	defer sh.ev.mu.Unlock()
	return len(sh.ev.intervals[phase])
}

// overlapSince reports whether an interval of phase added since it held n of them began before the
// observation ended.
func (sh *shaping) overlapSince(run *readinessRun, phase string, n int) bool {
	sh.ev.mu.Lock()
	added := slices.Clone(sh.ev.intervals[phase][n:])
	sh.ev.mu.Unlock()
	for _, iv := range added {
		if !run.finished.Load() || iv[0] < run.endedMS.Load() {
			return true
		}
	}
	return false
}

// joinReadiness is the readiness observation of the package on disk, whose hash is given. The
// overlapped observation is used, with its held events and gate effects, when it ran on that
// package; otherwise readiness runs on it now. An acceptance timeout of an observation that
// shared the host with static or model checks is observed once more, alone, now that they ended.
func (sh *shaping) joinReadiness(ctx context.Context, files []string, run *readinessRun, hash string) (certification, error) {
	if run != nil {
		<-run.done
		if run.hash == hash {
			run.events.flush()
			if run.overlapped && isAcceptanceTimeout(run.err) {
				return sh.repeatReadiness(ctx, files, hash, run.wallMS.Load())
			}
			sh.applyGateEffects(&run.fx)
			return run.cert, run.err
		}
	}
	return sh.observeReadiness(ctx, files, sh.rd, nil)
}

// repeatReadiness observes the package again, alone, after its overlapped observation timed out.
// Its result replaces the timeout; a second timeout keeps its refusal and says so.
func (sh *shaping) repeatReadiness(ctx context.Context, files []string, hash string, firstWallMS int64) (certification, error) {
	sh.progress("kogen: readiness timed out while other checks ran; repeating it alone")
	sh.ev.Record(map[string]any{"event": "readiness_repeated", "package": hash, "first_wall_ms": firstWallMS})
	cert, err := sh.observeReadiness(ctx, files, sh.rd, nil)
	if isAcceptanceTimeout(err) {
		e, _ := sys.AsError(err)
		c := *e
		c.Lines = append(slices.Clone(e.Lines), readinessTimeoutRepeated)
		return cert, &c
	}
	return cert, err
}

// applyCertification makes the observation shaping's current one.
func (sh *shaping) applyCertification(c certification) {
	sh.lastFresh, sh.lastObservations = false, ""
	if c.ready == nil {
		return
	}
	sh.ready, sh.lastObservationsPath, sh.readyToolchain = c.ready, c.path, c.toolchain
	if c.fresh {
		sh.lastFresh = true
		sh.lastObservations = c.observations
	}
}

// observationKey identifies a candidate whose completed readiness observation this session can
// reuse: the candidate tree hash, the base head, the acceptance feature digest and the toolchain
// identity. A change of any one of the four is a miss.
type observationKey struct {
	tree      string
	head      string
	features  string
	toolchain string
}

// observedReadiness is a completed observation of this session: the Ready result, the retained
// observation path writeObservation wrote, and the submission number that recorded it.
type observedReadiness struct {
	ready *verify.Ready
	path  string
	round int
}

// reuseKey is the observation key of the package on disk. The toolchain identity is the go
// version output and the node version output.
func (sh *shaping) reuseKey(ctx context.Context) (observationKey, error) {
	head := sh.repo.Head()
	tree, err := sh.repo.Tree(head, nil)
	if err != nil {
		return observationKey{}, err
	}
	var toolchain strings.Builder
	for _, command := range []string{"go version", "node --version"} {
		res, err := sh.s.RunContext(ctx, command, sh.root, sys.Options{})
		if err != nil {
			return observationKey{}, err
		}
		fmt.Fprintf(&toolchain, "%s\n%s\n", command, res.Output)
	}
	return observationKey{tree: tree, head: head, features: project.Hash(sh.root, []string{project.FeaturePath(sh.slug)}), toolchain: toolchain.String()}, nil
}

// certify observes readiness of the package on disk with rd. It changes no shaping state: the
// caller applies the result. With effects, the gates leave their state changes there. A completed
// observation of an identical candidate earlier in this session is reused instead of checked
// again; only a fresh observation is recorded for reuse.
func (sh *shaping) certify(ctx context.Context, files []string, rd *verify.Readiness, fx *gateEffects) (certification, error) {
	if _, err := project.SourceComparison(sh.root, sh.slug); err != nil {
		return certification{}, err
	}
	// Fixers may change submitted declarations. The final formatted package must retain the
	// same executable artifacts before it can be certified.
	if intent, _, err := project.CheckIntent(sh.root, sh.slug, nil); err == nil {
		if problems := sh.retainedProblems(intent, files); len(problems) > 0 {
			e := sys.Fail("intent", "lint", "the Intent needs changes", 1)
			e.Lines = problems
			return certification{}, e
		}
	}
	key, err := sh.reuseKey(ctx)
	if err != nil {
		return certification{}, err
	}
	if sh.ready != nil && key.toolchain == sh.readyToolchain && rd.Current(sh.s, sh.slug, sh.ready) {
		return certification{text: "accepted: unchanged checked observations acknowledged", out: outcome{kind: outReady}}, nil
	}
	if obs, ok := sh.readinessObservations[key]; ok {
		sh.progress(fmt.Sprintf("kogen: reusing the readiness observation of round %d", obs.round))
		// The reused observation is the fresh one replayed: the same result, path, observations,
		// text and outcome, so the gates that follow a completed observation behave unchanged.
		// Only rd.Check and the observation write are skipped.
		c := certification{ready: obs.ready, path: obs.path, fresh: true, toolchain: key.toolchain}
		if obs.ready.Failures() {
			c.observations = verify.Observations(sh.slug, obs.ready, filepath.Join(sh.root, obs.path))
			c.text, c.out = verify.Acknowledgment(sh.slug, obs.ready, filepath.Join(sh.root, obs.path)), outcome{kind: outObservations}
		} else {
			c.text, c.out = "accepted: the Intent is ready", outcome{kind: outReady}
		}
		return c, nil
	}
	var ready *verify.Ready
	auditRD, auditFile, discardAudit := captureGeneratedDriverReport(rd)
	defer discardAudit()
	err = sh.ev.Timed("readiness", func() error {
		var err error
		ready, err = auditRD.Check(ctx, sh.s, sh.slug)
		return err
	})
	sh.reportGeneratedDriverAudit(rd.Evidence, auditFile)
	if err != nil {
		return certification{}, err
	}
	c := certification{ready: ready, toolchain: key.toolchain}
	path, observations, err := sh.writeObservation(ready, "")
	c.path = path
	if err != nil {
		return certification{}, err
	}
	c.fresh = true
	if sh.readinessObservations == nil {
		sh.readinessObservations = map[observationKey]observedReadiness{}
	}
	sh.readinessObservations[observationKey{tree: ready.CandidateTree, head: ready.Head, features: key.features, toolchain: key.toolchain}] = observedReadiness{ready: ready, path: path, round: sh.submissions}
	if ready.Failures() {
		c.observations = observations
		c.text, c.out = verify.Acknowledgment(sh.slug, ready, filepath.Join(sh.root, c.path)), outcome{kind: outObservations}
		return c, nil
	}
	c.text, c.out = "accepted: the Intent is ready", outcome{kind: outReady}
	return c, nil
}

// writeObservation retains a fresh observation under this evidence run and write identity.
func (sh *shaping) writeObservation(ready *verify.Ready, suffix string) (string, string, error) {
	for {
		sh.ev.mu.Lock()
		sh.ev.observationID++
		id := sh.ev.observationID
		sh.ev.mu.Unlock()
		path := fmt.Sprintf(".kogen/local/shaping/%s/observations-%d-%d-%d.txt", sh.slug, sh.ev.eventOffset, sh.submissions, id)
		reference := filepath.Join(sh.root, path)
		f, err := os.OpenFile(reference, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o666)
		if os.IsExist(err) {
			continue
		}
		if err != nil {
			return "", "", err
		}
		observations := verify.Observations(sh.slug, ready, reference)
		_, err = f.WriteString(observations + suffix)
		if closeErr := f.Close(); err == nil {
			err = closeErr
		}
		return path, observations, err
	}
}
