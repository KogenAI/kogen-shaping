package shape

import (
	"context"
	"testing"
	"time"

	"github.com/KogenAI/kogen-executor/executor"
)

// A checked package past the configured target can still be handed over as ready.
func TestBudgetTargetHandsOverUnderTheConfiguredBudget(t *testing.T) {
	parallel(t)
	f := newShpFx(t)
	f.useExternalShape()
	withBudgetEnv(f, budgetValue("25"))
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
			advance(20*time.Minute, result(bad)),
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

// TestExternalBriefStatesTheBudget: the external session brief carries the budget it is given.
func TestExternalBriefStatesTheBudget(t *testing.T) {
	parallel(t)
	if externalBriefFor(25*time.Minute) == externalBriefFor(shapingBudget) {
		t.Fatal("the external brief does not depend on the budget")
	}
	shpEq(t, "default brief", externalBrief(), externalBriefFor(shapingBudget))
	shpContains(t, "25 brief", externalBriefFor(25*time.Minute), "25")
}
