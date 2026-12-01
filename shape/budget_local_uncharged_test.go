package shape

import (
	"testing"
	"time"
)

// luShaping binds a shaping to a fake-clock Evidence whose origin is the shaping start, so chargedTime
// measures the wall clock since the start less the install and the local check union.
func luShaping(t *testing.T) (*shaping, *shpClock) {
	t.Helper()
	ev, clock, _ := newTestEvidence(t)
	sh := &shaping{ev: ev}
	sh.started = clock.now()
	sh.startedMS = ev.Millis()
	return sh, clock
}

// TestChargedTimeLocalUnion: the readiness observation and the static checks are excluded as a union,
// the overlap counted once, while a decision check alone stays charged.
func TestChargedTimeLocalUnion(t *testing.T) {
	for _, tc := range []struct {
		name        string
		readiness   [2]int64 // offsets after the 100 s request, in ms
		static      [2]int64
		model       [2]int64
		advance     int64
		wantCharged time.Duration
		wantLocal   time.Duration
	}{
		{name: "started together", readiness: [2]int64{0, 300000}, static: [2]int64{0, 120000}, advance: 300000,
			wantCharged: 100 * time.Second, wantLocal: 300 * time.Second},
		{name: "staggered", readiness: [2]int64{0, 300000}, static: [2]int64{200000, 320000}, advance: 320000,
			wantCharged: 100 * time.Second, wantLocal: 320 * time.Second},
		{name: "decision check alone", model: [2]int64{0, 60000}, advance: 60000,
			wantCharged: 160 * time.Second, wantLocal: 0},
		{name: "no local work", advance: 0, wantCharged: 100 * time.Second, wantLocal: 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sh, clock := luShaping(t)
			clock.advance(100000) // the shaper request
			b := sh.ev.Millis()
			if tc.readiness != ([2]int64{}) {
				sh.ev.Interval("readiness", b+tc.readiness[0], b+tc.readiness[1])
			}
			if tc.static != ([2]int64{}) {
				sh.ev.Interval("static", b+tc.static[0], b+tc.static[1])
			}
			if tc.model != ([2]int64{}) {
				sh.ev.Interval("model_checks", b+tc.model[0], b+tc.model[1])
			}
			clock.advance(tc.advance)
			if got := sh.chargedTime(); got != tc.wantCharged {
				t.Fatalf("chargedTime = %v, want %v", got, tc.wantCharged)
			}
			if got := sh.ev.LocalUnchargedTime(sh.startedMS); got != tc.wantLocal {
				t.Fatalf("LocalUnchargedTime = %v, want %v", got, tc.wantLocal)
			}
		})
	}
}

// TestChargedTimeExcludesInstall: the cold runtime installation time stays excluded beside the local
// check time, and the charged time never goes below zero.
func TestChargedTimeExcludesInstall(t *testing.T) {
	sh, clock := luShaping(t)
	clock.advance(200000)
	sh.ev.RuntimeInstall(0, 30000)
	if got := sh.chargedTime(); got != 170*time.Second {
		t.Fatalf("chargedTime = %v, want 170s", got)
	}
	sh.ev.Interval("static", 0, 300000) // more local time than the wall clock: clamped at zero
	if got := sh.chargedTime(); got != 0 {
		t.Fatalf("chargedTime = %v, want 0", got)
	}
}

// TestChargedTimeOnlyCompletedIntervalsAfterStart: an interval that ended before the shaping started is
// not excluded, and an in-progress observation (no completed interval yet) is not excluded.
func TestChargedTimeOnlyCompletedIntervalsAfterStart(t *testing.T) {
	ev, clock, _ := newTestEvidence(t)
	clock.advance(50000) // 50 s before the shaping starts
	ev.Interval("readiness", 0, 40000)
	sh := &shaping{ev: ev}
	sh.started = clock.now()
	sh.startedMS = ev.Millis()
	clock.advance(100000)
	if got := sh.chargedTime(); got != 100*time.Second {
		t.Fatalf("chargedTime = %v, want the whole 100 s since the start", got)
	}
	// A readiness observation still running has recorded no interval, so it stays charged.
	if got := sh.ev.LocalUnchargedTime(sh.startedMS); got != 0 {
		t.Fatalf("LocalUnchargedTime = %v, want 0 while the observation is in progress", got)
	}
}

// TestLocalUnchargedEventField: the shape_time event reports the union as local_uncharged_ms.
func TestLocalUnchargedEventField(t *testing.T) {
	m := localCheckAccount(t, func(ev *Evidence, clock *shpClock) {
		localCheckRound(ev, clock, 100000)
		b := ev.Millis()
		clock.advance(300000)
		ev.Interval("readiness", b, b+300000)
		ev.Interval("static", b, b+120000)
		ev.CheckSpan(b, b+300000)
	})
	shpEq(t, "local_uncharged_ms", m["local_uncharged_ms"], any(float64(300000)))
	shpEq(t, "local_check_ms", m["local_check_ms"], any(float64(300000)))
	shpEq(t, "static_uncharged_ms", m["static_uncharged_ms"], any(float64(0)))
}

// TestWallCeilingBoundary: no request starts at or after 2700 s of wall clock; just below it still
// starts, and the ceiling stop carries its detail and the budget stop's problem lines.
func TestWallCeilingBoundary(t *testing.T) {
	shpEq(t, "ceiling", wallCeiling, 45*time.Minute)
	sh, clock := luShaping(t)
	clock.advance(2699000)
	if sh.sinceStart() >= wallCeiling {
		t.Fatal("the ceiling reached at 2699 s")
	}
	clock.advance(1000)
	if sh.sinceStart() < wallCeiling {
		t.Fatal("the ceiling not reached at 2700 s")
	}
	stop := ceilingStop(shapingBudget, lastSubmission{}, "", 0, nil, 0, 0)
	shpEq(t, "kind", stop.kind, outNoTool)
	shpEq(t, "detail", stop.detail, "the shaping reached its 45-minute wall-clock ceiling")
	shpEq(t, "budget line", stop.problems[len(stop.problems)-1], budgetFigureLine)

	// The charged budget boundary is unchanged: spent at exactly the budget, not just below it.
	shpEq(t, "below budget", budgetSpent(shapingBudget, 899*time.Second), false)
	shpEq(t, "at budget", budgetSpent(shapingBudget, 900*time.Second), true)
}

// The wall ceiling wins when both limits are reached by the same request.
func TestCeilingWinsWhenBudgetAlsoSpent(t *testing.T) {
	f := budgetFx(t, 45*time.Minute, responsesWire.readReadme("first"), responsesWire.readReadme("second"))
	exit, err := f.shape("Bound shaping.")
	e := shpWantError(t, err, "shape", "invalid_output", "the shaping reached its 45-minute wall-clock ceiling", 1)
	shpEq(t, "exit", exit, 1)
	shpEq(t, "requests", len(f.Prov.requests()), 1)
	shpEq(t, "detail", e.Detail, "the shaping reached its 45-minute wall-clock ceiling")
}

func TestDecisionOnlyBudgetLine(t *testing.T) {
	shpEq(t, "time line", budgetLineFor(shapingBudget, 160*time.Second), "Time: 2 min 40 s elapsed, 12 min 20 s remaining of the 15-minute shaping budget.")
}
