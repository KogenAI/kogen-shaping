package shape

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/KogenAI/kogen-loop/sys"
	"github.com/KogenAI/kogen-verification/verify"
)

func budgetFiles(good, bad string) map[string]any {
	files := shpFiles()
	declaration := fmt.Sprintf(`- evidence: {"id":"observer","kind":"observer","inputs":[],"observers":["features/steps/is-even__steps.js"],"checks":[{"name":"good","command":%q,"exit":0,"output":""},{"name":"bad","command":%q,"exit":143,"output":""}]}`, good, bad)
	entries := files["files"].([]any)
	entries[0].(map[string]any)["content"] = strings.Replace(shpScopedIntentMD, "- none\n", declaration+"\n", 1)
	return files
}

func assertNoReadyOnRetry(t *testing.T, f *shpFx) {
	t.Helper()
	var calls atomic.Int32
	f.Prov.route = func(_ map[string]any) *shpStep {
		n := calls.Add(1)
		if n == 2 && f.exists(".kogen/local/readiness/is-even.json") {
			t.Error("timed-out submission recorded reusable readiness")
		}
		return nil
	}
}

// probeHang is the command the fake probe runner reports as stopped at its deadline, as a
// command that never ends would be, without the test waiting for the deadline.
const probeHang = "kogen-fake-probe-hang"

// disableProbeRaceExitDelay keeps the Linux reaper's race runtime exit pause
// outside the test's contracted probe deadline. The reaper remains race-instrumented.
// A probe of probeHang is not run: the runner reports it timed out at the deadline.
func disableProbeRaceExitDelay(t *testing.T) {
	t.Helper()
	restore := verify.ContractProbeRun(func(s *sys.Session, command, dir string, options sys.Options) (sys.Result, error) {
		if strings.Contains(command, probeHang) {
			return sys.Result{Status: -1, TimedOut: true}, nil
		}
		if runtime.GOOS == "linux" {
			options.Env["GORACE"] = "atexit_sleep_ms=0"
		}
		return s.RunContext(options.Context, command, dir, options)
	})
	t.Cleanup(restore)
}

func TestShapeFeasibilityFitsLimit(t *testing.T) {
	if !isolatedTmp(t) {
		return
	}
	disableProbeRaceExitDelay(t)
	production, restore := verify.ContractProbeDeadline(time.Second, nil)
	defer restore()
	if production != 300*time.Second {
		t.Fatalf("probe limit %v", production)
	}
	for _, which := range []string{"good", "bad"} {
		t.Run(which, func(t *testing.T) {
			good, bad := "true", "exit 143"
			if which == "good" {
				good = probeHang
			} else {
				bad = probeHang
			}
			f := newShpFx(t, shpSubmit("slow", budgetFiles(good, bad)), shpAck("waive"), shpSubmit("fixed", budgetFiles("true", "exit 143")), shpAck("ack"))
			assertNoReadyOnRetry(t, f)
			exit, err := f.shape("Add calc.is_even(n).")
			if err != nil || exit != 0 {
				t.Fatalf("exit %d err %v stderr %s req %v", exit, err, f.Stderr, []any{shpOutputs(f.Prov.requests()[1]), shpOutputs(f.Prov.requests()[2])})
			}
			req := f.Prov.requests()
			for _, i := range []int{1, 2} {
				output := fmt.Sprint(shpOutputs(req[i]))
				shpContains(t, "timeout feedback", output, "observer/"+which)
				shpContains(t, "limit", output, "300-second")
			}
			if !f.exists(".kogen/local/readiness/is-even.json") {
				t.Fatal("corrected candidate did not publish readiness")
			}
		})
	}
}

func TestShapeTimelyEvidenceFitsLimit(t *testing.T) {
	if !isolatedTmp(t) {
		return
	}
	disableProbeRaceExitDelay(t)
	_, restore := verify.ContractProbeDeadline(2*time.Second, nil)
	defer restore()
	f := newShpFx(t, shpSubmit("timely", budgetFiles("sleep 0.2", "sleep 0.2; exit 143")), shpAck("ack"))
	exit, err := f.shape("Add calc.is_even(n).")
	if err != nil || exit != 0 {
		t.Fatalf("exit %d err %v stderr %s req %v", exit, err, f.Stderr, []any{shpOutputs(f.Prov.requests()[1]), shpOutputs(f.Prov.requests()[2])})
	}
	if !f.exists(".kogen/local/readiness/is-even.json") {
		t.Fatal("no readiness")
	}
}

func TestShapeAcceptanceFitsLimit(t *testing.T) {
	if !isolatedTmp(t) {
		return
	}
	// The acceptance command never ends until the submission is refused and is stopped at a short
	// deadline, also in the repeat of the overlapped observation; the deadline is lifted and the
	// command released before the corrected run, which is not meant to race it. The deadline runs
	// from the start of the command, which under load can precede the start of the static and model
	// checks by half a second: with less than that margin the first observation ends before any of
	// them began, is not overlapped and is not repeated, and the scripted replies run out.
	production, restore := verify.ContractShapeAcceptanceDeadline(2 * time.Second)
	defer restore()
	if production != 120*time.Second {
		t.Fatalf("acceptance limit %v", production)
	}
	f := newShpFx(t, shpSubmit("slow", shpFiles()), shpAck("retry"), shpAck("ack"))
	script := f.read("accept.sh")
	script = strings.Replace(script, "if [ -f '", fmt.Sprintf("if [ ! -f '%s/released' ]; then while :; do sleep 0.1; done; fi\nif [ -f '", f.Aux), 1)
	f.write("accept.sh", script)
	var released atomic.Bool
	f.Prov.route = func(req map[string]any) *shpStep {
		// The shaper's request that carries the refusal: nothing runs beside it.
		if strings.Contains(fmt.Sprint(req), readinessTimeoutRepeated) && released.CompareAndSwap(false, true) {
			if f.exists(".kogen/local/readiness/is-even.json") {
				t.Error("timed-out submission recorded reusable readiness")
			}
			verify.ContractShapeAcceptanceDeadline(time.Minute)
			if err := os.WriteFile(filepath.Join(f.Aux, "released"), nil, 0o644); err != nil {
				t.Error(err)
			}
		}
		return nil
	}
	exit, err := f.shape("Add calc.is_even(n).")
	if err != nil || exit != 0 {
		t.Fatalf("exit %d err %v stderr %s req %v", exit, err, f.Stderr, []any{shpOutputs(f.Prov.requests()[1]), shpOutputs(f.Prov.requests()[2])})
	}
	feedback := shpOutputs(f.Prov.requests()[1])["slow"]
	shpContains(t, "acceptance", feedback, "acceptance timed out")
	shpContains(t, "repeat", feedback, readinessTimeoutRepeated)
	shpContains(t, "limit", feedback, "120-second")
	if !f.exists(".kogen/local/readiness/is-even.json") {
		t.Fatal("corrected acceptance did not publish readiness")
	}
}

func TestShapeTimelyAcceptanceFitsLimit(t *testing.T) {
	if !isolatedTmp(t) {
		return
	}
	_, restore := verify.ContractShapeAcceptanceDeadline(30 * time.Second)
	defer restore()
	for _, status := range []string{"PASSED", "FAILED"} {
		t.Run(status, func(t *testing.T) {
			f := newShpFx(t, shpSubmit("submit", shpFiles()), shpAck("ack"))
			if status == "PASSED" {
				f.setReport(status, 0)
			}
			exit, err := f.shape("Add calc.is_even(n).")
			if err != nil || exit != 0 {
				t.Fatalf("exit %d err %v stderr %s req %v", exit, err, f.Stderr, []any{shpOutputs(f.Prov.requests()[1]), shpOutputs(f.Prov.requests()[2])})
			}
			if !f.exists(".kogen/local/readiness/is-even.json") {
				t.Fatal("no readiness")
			}
		})
	}
}
