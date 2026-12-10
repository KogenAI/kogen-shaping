package shape

import (
	"strings"
	"testing"
)

func TestShapeFailingInvariantStopsWithoutProgress(t *testing.T) {
	parallel(t)
	const modelPath = ".kogen/intents/is-even/model.qnt"
	const model = "module counter {\n  var count: int\n  action init = all { count' = 0 }\n  action step = any { init, all { count' = count + 1 } }\n  val NeverNegative = false\n}\n"
	const problem = "model.qnt: invariant NeverNegative violated (seed 7)"
	intent := strings.Replace(shpScopedIntentMD, "Model: not applicable — a pure function without state", "Model: "+modelPath+" invariants=NeverNegative seed=7 samples=500 steps=30", 1)
	pkg := map[string]any{"files": []any{
		map[string]any{"path": ".kogen/intents/is-even/intent.md", "content": intent},
		map[string]any{"path": ".kogen/intents/is-even/acceptance.feature", "content": shpFeature},
		map[string]any{"path": modelPath, "content": model},
		map[string]any{"path": "features/steps/is-even__steps.js", "content": shpSteps},
	}}
	f := newShpFx(t, shpSubmit("c1", pkg), shpSubmit("c2", pkg), shpSubmit("c3", pkg))
	f.setReport("PASSED", 0)
	exit, err := f.shape("Add a bounded counter.")
	e := shpWantError(t, err, "intent", "no_progress", "", 1)
	shpEq(t, "exit", exit, 1)
	shpContains(t, "detail", e.Detail, problem)
	shpContains(t, "problem", strings.Join(e.Lines, "\n"), problem)
	reqs := f.Prov.requests()
	shpEq(t, "shaper requests", len(reqs), 3)
	shpContains(t, "first failure feedback", shpOutputs(reqs[1])["c1"], problem)
	shpContains(t, "second failure feedback", shpOutputs(reqs[2])["c2"], problem)
	shpEq(t, "retained model", f.read(modelPath), model)
}
