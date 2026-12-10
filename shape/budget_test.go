package shape

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/KogenAI/kogen-executor/executor"
)

// stepClock is a clock that moves by a fixed step on every provider request the fixture serves.
type stepClock struct {
	mu   sync.Mutex
	t    time.Time
	step time.Duration
}

func (c *stepClock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *stepClock) tick() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(c.step)
}

// budgetFx is a native fixture whose clock moves by step per shaping request.
func budgetFx(t *testing.T, step time.Duration, steps ...shpStep) *shpFx {
	t.Helper()
	w := responsesWire
	f := w.newShape(t, steps...)
	clock := &stepClock{t: time.Unix(1_800_000_000, 0), step: step}
	f.Now = clock.now
	f.Prov.route = func(req map[string]any) *shpStep {
		if !decisionRequest(req) && !literalRequest(req) {
			clock.tick()
		}
		return nil
	}
	return f
}

func TestBudgetLineOnEveryNativeRequest(t *testing.T) {
	w := responsesWire
	f := budgetFx(t, 4*time.Minute, w.readReadme("r1"), w.readReadme("r2"), w.shapeSubmit("ok", shpFiles()))
	f.setReport("PASSED", 0)
	if exit, err := f.shape("Add calc.is_even(n)."); err != nil || exit != 0 {
		t.Fatalf("exit %d: %v", exit, err)
	}
	reqs := f.Prov.requests()
	for i, want := range []string{
		"Time: 0 min elapsed, 15 min remaining of the 15-minute shaping budget.",
		"Time: 4 min elapsed, 11 min remaining of the 15-minute shaping budget.",
		"Time: 8 min elapsed, 7 min remaining of the 15-minute shaping budget.",
	} {
		shpContains(t, fmt.Sprint("request ", i+1), shpBody(reqs[i]), want)
	}
	counts := shpNamed(f.events(), "shaping_turn_counts")
	shpEq(t, "counts", len(counts), 1)
	shpEq(t, "budget", counts[0]["budget_seconds"], any(float64(900)))
	if got, _ := counts[0]["elapsed_seconds"].(float64); got < 12*60 || int(got)%(4*60) != 0 {
		t.Fatalf("elapsed_seconds = %v, want the clock of the run (at least 720, in steps of 240)", counts[0]["elapsed_seconds"])
	}
	if _, ok := counts[0]["request_cap"]; ok {
		t.Fatal("the request cap is gone")
	}
}

func TestBudgetTargetDoesNotStopNextRequest(t *testing.T) {
	for _, step := range []time.Duration{15 * time.Minute, 130 * time.Minute} {
		t.Run(step.String(), func(t *testing.T) {
			w := responsesWire
			f := budgetFx(t, step, w.readReadme("r1"), w.shapeSubmit("ok", shpFiles()))
			f.setReport("PASSED", 0)
			if exit, err := f.shape("Add calc.is_even(n)."); err != nil || exit != 0 {
				t.Fatalf("exit %d: %v", exit, err)
			}
			shpEq(t, "requests", len(f.Prov.requests()), 2)
			shpContains(t, "second request", shpBody(f.Prov.requests()[1]), budgetLine(step))
		})
	}
}

func TestBudgetLetsTheInFlightRequestFinish(t *testing.T) {
	w := responsesWire
	f := budgetFx(t, 20*time.Minute, w.shapeSubmit("ok", shpFiles()))
	f.setReport("PASSED", 0)
	if exit, err := f.shape("Add calc.is_even(n)."); err != nil || exit != 0 {
		t.Fatalf("a submission in flight when the budget ran out is kept: exit %d: %v", exit, err)
	}
}

// A checked package with open observations can still be handed to Build past the target.
func TestBudgetTargetHandsOverTheLastCheckedPackage(t *testing.T) {
	parallel(t)
	f := newShpFx(t)
	f.useExternalShape()
	clock := &shpClock{t: time.Unix(1_800_000_000, 0)}
	bad := map[string]any{"questions": []any{shpQuestion("Q?")}, "files": shpFiles()["files"]}
	advance := func(d time.Duration, next func(int, string) (executor.RoundResult, error)) func(int, string) (executor.RoundResult, error) {
		return func(n int, root string) (executor.RoundResult, error) {
			clock.t = clock.t.Add(d)
			return next(n, root)
		}
	}
	contractCalls := 0
	review := result(map[string]any{"findings": []any{}, "environment": []any{}})
	x := &shapeExec{t: t,
		rounds: []func(int, string) (executor.RoundResult, error){
			advance(10*time.Minute, result(bad)),
			advance(6*time.Minute, result(shpFiles())),
		},
		contract: []func(int, string) (executor.RoundResult, error){
			func(n int, root string) (executor.RoundResult, error) {
				contractCalls++
				if contractCalls == 1 {
					clock.t = clock.t.Add(2 * time.Minute)
				}
				return review(n, root)
			},
		},
	}
	f.newSession()
	exit, err := Shape(context.Background(), f.S, ShapeInput{Project: f.Root, Tools: fixtureTools(f.S), Slug: shpSlug,
		Request: "Add calc.is_even(n).", Client: f.Client, External: x.external(), Now: clock.now})
	if err != nil || exit != 0 {
		t.Fatalf("exit %d, err %v\nstderr: %s", exit, err, f.Stderr)
	}
	if !f.exists(".kogen/local/provenance/is-even/current.json") {
		t.Fatal("the handed-over package has no provenance")
	}
}

// withBudgetEnv sets KOGEN_SHAPE_BUDGET_MINUTES in the fixture's session environment; nil unsets it.
func withBudgetEnv(f *shpFx, value *string) {
	var env []string
	for _, kv := range f.Env {
		if !strings.HasPrefix(kv, budgetEnv+"=") {
			env = append(env, kv)
		}
	}
	if value != nil {
		env = append(env, budgetEnv+"="+*value)
	}
	f.Env = env
}

func budgetValue(s string) *string { return &s }

// budgetRun is a passing shaping whose clock moves 10 s per request.
func budgetRun(t *testing.T, value *string) (f *shpFx, exit int, err error) {
	t.Helper()
	w := responsesWire
	f = budgetFx(t, 10*time.Second, w.readReadme("r1"), w.readReadme("r2"), w.shapeSubmit("ok", shpFiles()))
	f.setReport("PASSED", 0)
	withBudgetEnv(f, value)
	exit, err = f.shape("Add calc.is_even(n).")
	return f, exit, err
}

func budgetSecondLine(f *shpFx) string {
	line := ""
	for _, l := range strings.Split(shpBody(f.Prov.requests()[1]), "\n") {
		if strings.HasPrefix(l, "Time: ") {
			line = l
		}
	}
	return line
}

func TestBudgetEnvSetsTimeLineAndEvent(t *testing.T) {
	parallel(t)
	for _, c := range []struct {
		name    string
		value   *string
		minutes int
	}{{"unset", nil, 15}, {"empty", budgetValue(""), 15}, {"1", budgetValue("1"), 1}, {"2", budgetValue("2"), 2}, {"25", budgetValue("25"), 25}, {"4", budgetValue("4"), 4}, {"5", budgetValue("5"), 5}, {"45", budgetValue("45"), 45}, {"46", budgetValue("46"), 46}, {"90", budgetValue("90"), 90}} {
		t.Run(c.name, func(t *testing.T) {
			f, exit, err := budgetRun(t, c.value)
			if err != nil || exit != 0 {
				t.Fatalf("exit %d: %v", exit, err)
			}
			want := fmt.Sprintf("Time: 0 min 10 s elapsed, %d min 50 s remaining of the %d-minute shaping budget.", c.minutes-1, c.minutes)
			shpEq(t, "time line", budgetSecondLine(f), want)
			counts := shpNamed(f.events(), "shaping_turn_counts")
			shpEq(t, "events", len(counts), 1)
			shpEq[any](t, "budget_seconds", counts[0]["budget_seconds"], float64(c.minutes*60))
		})
	}
}

func TestBudgetEnvRefusesBadValuesBeforeAnyRequest(t *testing.T) {
	parallel(t)
	for _, v := range []string{"0", "-5", "abc", "25.5", " 25", "25 ", "+25"} {
		t.Run(v, func(t *testing.T) {
			f, exit, err := budgetRun(t, budgetValue(v))
			e := shpWantError(t, err, "environment", "shape_budget", "shape budget must be a positive whole number of minutes", 3)
			shpEq(t, "exit", exit, 3)
			shpEq(t, "class", e.Class, "environment")
			shpEq(t, "requests", len(f.Prov.requests()), 0)
		})
	}
}

func TestBudgetEnvIsNotSharedBetweenShapings(t *testing.T) {
	parallel(t)
	f, _, err := budgetRun(t, budgetValue("25"))
	if err != nil {
		t.Fatal(err)
	}
	shpContains(t, "25", budgetSecondLine(f), "of the 25-minute shaping budget.")
	g, _, err := budgetRun(t, nil)
	if err != nil {
		t.Fatal(err)
	}
	shpContains(t, "unset", budgetSecondLine(g), "of the 15-minute shaping budget.")
}

func TestBudgetEnvAcceptsArbitraryPositiveMinutes(t *testing.T) {
	f, exit, err := budgetRun(t, budgetValue("1000000000000000000000"))
	if err != nil || exit != 0 {
		t.Fatalf("exit %d: %v", exit, err)
	}
	shpEq(t, "time line", budgetSecondLine(f), "Time: 0 min 10 s elapsed, 999999999999999999999 min 50 s remaining of the 1000000000000000000000-minute shaping budget.")
}
