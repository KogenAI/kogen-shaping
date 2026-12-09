# Pin the failing-invariant shaping outcome

Slug: fix-held-kogen-shaping-d4e7a6d
Model: not applicable — one fixed outcome of an existing check over a scripted shaping, no state machine
Acceptance:
- .kogen/intents/fix-held-kogen-shaping-d4e7a6d/acceptance.feature
- features/steps/fix-held-kogen-shaping-d4e7a6d__steps.js
- features/steps/fix-held-kogen-shaping-d4e7a6d__driver/run.js
- features/steps/fix-held-kogen-shaping-d4e7a6d__driver/observe_test.go.txt

The Kogen release loop held kogen-shaping at d4e7a6d because the scenario "A failing Quint invariant goes back to the shaper; after the third failure the Intent is not ready" failed. When a shaper submits a package whose Quint model has an invariant that fails (the invariant `NeverNegative` is `false`, seed 7), Shape sends the failure back to the shaper on each submission; after the third failed submission shaping ends with `intent/not_ready: the Intent is not ready to build`, exit code 1, the output has the line `model.qnt: invariant NeverNegative violated (seed 7)`, the shaper received 3 requests in all, and the model file `.kogen/intents/<slug>/model.qnt` stays in the checkout.

The outcome is a fixed one. No production behavior is added, changed or removed: the held failure was a refusal asking for a "## Spec replay" section, which the current `shape` package no longer has, so `shape/shape.go` stays as it is. The Build adds the regression test below and nothing else; if the Build finds the scenario failing in the current tree, it repairs `shape` until the outcome above holds, with no setting and no fallback.

## Decisions
- A failing Quint invariant goes back to the shaper on each submission and, after the third failed submission, shaping ends not ready with exit code 1 and the line `model.qnt: invariant NeverNegative violated (seed 7)`, with the model file kept. (decision: D1, round 1) (constraint: submissionRetryLimit stays 3 and the not-ready diagnostic keeps its text) (evidence: shape/shape.go; shape/shape_test.go) (source: request)
- The held failure is fixed by the current tree and no production edit is required; the Build adds a regression test in a new file shape/failing_invariant_test.go that reproduces the scenario through Shape's own test fixture. (decision: D2, round 1) (evidence: shape/shape.go; shape/helper_test.go; shape/shape_test.go) (assumption: the maintainer confirms the failure at d4e7a6d was the removed Spec replay refusal; a scratch run of the scenario against a build of d4e7a6d showed `shape/invalid_output` with a Spec replay line and against the current tree passed, but Kogen did not retain that run) (source: request)
- Acceptance observes the shaping through an owned scripted Go observer that drives Shape with the project's test fixture and real Quint, because the scenario's own entry point is the assembled kogen program, which is outside this repository. (decision: D3, round 1) (evidence: shape/helper_test.go; shape/shape_test.go) (assumption: the maintainer accepts the scripted observer as the in-repository stand-in for the kogen CLI scenario) (source: request)

## Source comparison
- Addressed: the request's single scenario, copied by name into acceptance.feature, with its observable outcome (not-ready after the third failure, exit code 1, 3 requests, the model line, the model file kept) as five steps.
- Omitted: the CLI wording of the original scenario (`stdout contains`, the fake ChatGPT server) is not reproduced; the observer reads the same diagnostic lines from Shape's returned error.
- Conflicting or superseded: none.

## Tests
- A failing Quint invariant goes back to the shaper three times and then ends not ready with the model line and the model file kept: add TestShapeFailingInvariantStaysNotReadyAfterTheThirdFailure in shape/failing_invariant_test.go (regression)
- The same outcome through Shape's submit path: the scenario in acceptance.feature (scenario)

## Feasibility
- The supplied observer built and ran against the current tree: three requests, intent/not_ready, exit 1, the model line present, model file kept. (scratch run: exit 0, 5 s)
- evidence: {"id":"failing-invariant-observer","kind":"observer","inputs":[".kogen/intents/fix-held-kogen-shaping-d4e7a6d/acceptance.feature",".kogen/intents/fix-held-kogen-shaping-d4e7a6d/controls.json","features/steps/fix-held-kogen-shaping-d4e7a6d__driver/observe_test.go.txt","features/steps/fix-held-kogen-shaping-d4e7a6d__driver/run.js"],"observers":["features/steps/fix-held-kogen-shaping-d4e7a6d__driver/run.js","features/steps/fix-held-kogen-shaping-d4e7a6d__driver/observe_test.go.txt"],"checks":[{"name":"good","command":"node features/steps/fix-held-kogen-shaping-d4e7a6d__driver/run.js good","exit":0,"output":"observer accepted the correct implementation\n"},{"name":"bad","command":"node features/steps/fix-held-kogen-shaping-d4e7a6d__driver/run.js bad","exit":1,"output":"observer rejected all three wrong implementations\n"}]}
