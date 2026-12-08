package shape

import (
	"testing"
	"time"
)

// luShaping binds a shaping to a fake-clock Evidence whose origin is the shaping start, so chargedTime
// measures the wall clock since the start less the install and the check union.
func luShaping(t *testing.T) (*shaping, *shpClock) {
	t.Helper()
	ev, clock, _ := newTestEvidence(t)
	sh := &shaping{ev: ev}
	sh.started = clock.now()
	sh.startedMS = ev.Millis()
	return sh, clock
}

// TestChargedTimeLocalUnion: the readiness observation, the static checks, the contract review and
// the model checks are excluded as a union, overlaps counted once, so only the shaper's own time is
// charged; LocalUnchargedTime stays the readiness and static union.
func TestChargedTimeLocalUnion(t *testing.T) {
	for _, tc := range []struct {
		name        string
		readiness   [2]int64 // offsets after the 100 s request, in ms
		static      [2]int64
		model       [2]int64
		contract    [2]int64
		advance     int64
		wantCharged time.Duration
		wantLocal   time.Duration
		wantCheck   time.Duration
	}{
		{name: "started together", readiness: [2]int64{0, 300000}, static: [2]int64{0, 120000}, advance: 300000,
			wantCharged: 100 * time.Second, wantLocal: 300 * time.Second, wantCheck: 300 * time.Second},
		{name: "staggered", readiness: [2]int64{0, 300000}, static: [2]int64{200000, 320000}, advance: 320000,
			wantCharged: 100 * time.Second, wantLocal: 320 * time.Second, wantCheck: 320 * time.Second},
		{name: "decision check alone", model: [2]int64{0, 60000}, advance: 60000,
			wantCharged: 100 * time.Second, wantLocal: 0, wantCheck: 60 * time.Second},
		{name: "contract review alone", contract: [2]int64{0, 200000}, advance: 200000,
			wantCharged: 100 * time.Second, wantLocal: 0, wantCheck: 200 * time.Second},
		{name: "model checks beside static then contract", static: [2]int64{0, 90000}, model: [2]int64{0, 150000}, contract: [2]int64{150000, 350000}, advance: 350000,
			wantCharged: 100 * time.Second, wantLocal: 90 * time.Second, wantCheck: 350 * time.Second},
		{name: "no local work", advance: 0, wantCharged: 100 * time.Second, wantLocal: 0, wantCheck: 0},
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
			if tc.contract != ([2]int64{}) {
				sh.ev.Interval("contract", b+tc.contract[0], b+tc.contract[1])
			}
			clock.advance(tc.advance)
			if got := sh.chargedTime(); got != tc.wantCharged {
				t.Fatalf("chargedTime = %v, want %v", got, tc.wantCharged)
			}
			if got := sh.ev.LocalUnchargedTime(sh.startedMS); got != tc.wantLocal {
				t.Fatalf("LocalUnchargedTime = %v, want %v", got, tc.wantLocal)
			}
			if got := sh.ev.CheckUnchargedTime(sh.startedMS); got != tc.wantCheck {
				t.Fatalf("CheckUnchargedTime = %v, want %v", got, tc.wantCheck)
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
	shpEq(t, "check_uncharged_ms", m["check_uncharged_ms"], any(float64(300000)))
}

// TestCheckUnchargedEventField: a decision check alone leaves local_uncharged_ms at 0 and reports
// its 60 s in check_uncharged_ms; contract review and model check spans join the union once.
func TestCheckUnchargedEventField(t *testing.T) {
	m := localCheckAccount(t, func(ev *Evidence, clock *shpClock) {
		localCheckRound(ev, clock, 100000)
		b := ev.Millis()
		clock.advance(60000)
		ev.Interval("model_checks", b, b+60000)
		ev.CheckSpan(b, b+60000)
	})
	shpEq(t, "local_uncharged_ms", m["local_uncharged_ms"], any(float64(0)))
	shpEq(t, "check_uncharged_ms", m["check_uncharged_ms"], any(float64(60000)))

	m = localCheckAccount(t, func(ev *Evidence, clock *shpClock) {
		localCheckRound(ev, clock, 200000)
		b := ev.Millis()
		clock.advance(350000)
		ev.Interval("static", b, b+90000)
		ev.Interval("model_checks", b, b+150000)
		ev.Interval("contract", b+150000, b+350000)
		ev.CheckSpan(b, b+350000)
	})
	shpEq(t, "local_uncharged_ms", m["local_uncharged_ms"], any(float64(90000)))
	shpEq(t, "check_uncharged_ms", m["check_uncharged_ms"], any(float64(350000)))
}

// TestWallCeilingBoundary: no request starts at or after 7200 s of wall clock; just below it still
// starts, and the ceiling stop carries its detail and the budget stop's problem lines.
func TestWallCeilingBoundary(t *testing.T) {
	shpEq(t, "ceiling", wallCeiling, 120*time.Minute)
	sh, clock := luShaping(t)
	clock.advance(7199000)
	if sh.sinceStart() >= wallCeiling {
		t.Fatal("the ceiling reached at 7199 s")
	}
	clock.advance(1000)
	if sh.sinceStart() < wallCeiling {
		t.Fatal("the ceiling not reached at 7200 s")
	}
	stop := ceilingStop(shapingBudget, lastSubmission{}, "", 0, nil, 0, 0)
	shpEq(t, "kind", stop.kind, outNoTool)
	shpEq(t, "detail", stop.detail, "the shaping reached its 120-minute wall-clock ceiling")
	shpEq(t, "budget line", stop.problems[len(stop.problems)-1], budgetFigureLine)

	// The charged budget boundary is unchanged: spent at exactly the budget, not just below it.
	shpEq(t, "below budget", budgetSpent(shapingBudget, 899*time.Second), false)
	shpEq(t, "at budget", budgetSpent(shapingBudget, 900*time.Second), true)
}

// The wall ceiling wins when both limits are reached by the same request.
func TestCeilingWinsWhenBudgetAlsoSpent(t *testing.T) {
	f := budgetFx(t, 120*time.Minute, responsesWire.readReadme("first"), responsesWire.readReadme("second"))
	exit, err := f.shape("Bound shaping.")
	e := shpWantError(t, err, "shape", "invalid_output", "the shaping reached its 120-minute wall-clock ceiling", 1)
	shpEq(t, "exit", exit, 1)
	shpEq(t, "requests", len(f.Prov.requests()), 1)
	shpEq(t, "detail", e.Detail, "the shaping reached its 120-minute wall-clock ceiling")
}

// TestDecisionOnlyBudgetLine: a 100 s shaper request followed only by a 60 s decision check is
// charged 100 s, and the time line states it.
func TestDecisionOnlyBudgetLine(t *testing.T) {
	sh, clock := luShaping(t)
	clock.advance(100000) // the shaper request
	b := sh.ev.Millis()
	clock.advance(60000) // the decision check
	sh.ev.Interval("model_checks", b, b+60000)
	shpEq(t, "charged", sh.chargedTime(), 100*time.Second)
	shpEq(t, "time line", budgetLineFor(shapingBudget, sh.chargedTime()), "Time: 1 min 40 s elapsed, 13 min 20 s remaining of the 15-minute shaping budget.")
}
