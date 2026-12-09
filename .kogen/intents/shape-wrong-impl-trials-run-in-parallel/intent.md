# Run wrong-implementation trials in parallel

Slug: shape-wrong-impl-trials-run-in-parallel
Model: not applicable — the change only schedules independent control runs; it keeps no state across them.
Acceptance:
- .kogen/intents/shape-wrong-impl-trials-run-in-parallel/acceptance.feature
- features/steps/shape-wrong-impl-trials-run-in-parallel__steps.js
- features/steps/shape-wrong-impl-trials-run-in-parallel__driver/run.js
- features/steps/shape-wrong-impl-trials-run-in-parallel__driver/wrap.sh
- features/steps/shape-wrong-impl-trials-run-in-parallel__driver/observe_test.go.txt

The wrong-implementation trials of the controls check in `shape/controls.go` ran one at a time, which made contract review and these trials cost 130 to 730 s per Shape on the Studio lane. After the correct run, the wrong implementations run in batches of up to the number of CPUs available to the process. Each run keeps its own fresh working tree, all runs share the original deadline, and a batch is joined before its results are used. The time-cap message leaves out the average seconds per run whenever trials can overlap. The existing tests in `shape/controls_test.go` that rely on strict order pin the processor count to 1. Nothing is retired and no setting is added: the batch width is the process's own CPU count.

The checkout at HEAD already contains this scheduling and the pin in `shape/controls_test.go`; the Build must keep both unchanged and needs no further edit. The acceptance observes the behavior through the real controls check, so it fails for any implementation that deviates.

## Decisions
- After the correct run, the wrong implementations run in batches of up to the number of CPUs available to the process; the width is the process's processor count, with no new setting, flag or environment variable. (evidence: shape/controls.go) (source: request)
- Each run keeps its own fresh working tree, all runs share the original deadline, and a batch is joined before its results are used. (constraint: no batch gets a new deadline; a batch whose deadline passes is still reported as the controls time cap) (evidence: shape/controls.go) (source: request)
- The time-cap message leaves out the average seconds per run whenever trials can overlap; it keeps today's wording otherwise. (evidence: shape/controls.go; shape/controls_test.go) (source: request)
- With a process allowed 1 CPU the trials run one after another in order, and the existing tests in `shape/controls_test.go` that rely on strict order pin the processor count to 1. (evidence: shape/controls_test.go) (source: request)
- The acceptance sets the processor count of a test process with runtime.GOMAXPROCS and times each trial with timestamps its own fixture acceptance command logs, not with a fixed speedup ratio; the 2 s trial time and the four wrong implementations are fixture inputs. (evidence: shape/controls_test.go; shape/controls_time_cap_test.go) (assumption: a shared deadline passing during a batch is simulated by advancing the controller clock after the correct run, as shape/controls_time_cap_test.go simulates time) (source: request)
- After the correct run, wrong implementations run in batches of up to the CPUs available to the process, with no new setting. (decision: D1, round 1) (constraint: width is the process's own processor count) (evidence: shape/controls.go) (assumption: The checkout at HEAD already contains this behavior; the Build has nothing to change.) (source: request)
- Each run keeps its own fresh tree, all runs share the original deadline, and a batch is joined before its results are used. (decision: D2, round 1) (constraint: no batch gets a new deadline) (evidence: shape/controls.go) (source: request)
- The time-cap message omits the average seconds per run whenever trials can overlap. (decision: D3, round 1) (evidence: shape/controls.go; shape/controls_test.go) (source: request)
- On 1 CPU the trials run in order; order-dependent tests pin the processor count to 1. (decision: D4, round 1) (evidence: shape/controls_test.go) (source: request)
- Acceptance sets the CPU count with runtime.GOMAXPROCS in an overlay Go test and times trials with timestamps logged by the fixture's own acceptance command. (decision: D5, round 1) (evidence: shape/controls_test.go; shape/controls_time_cap_test.go) (assumption: The deadline passing during a batch is simulated by advancing the controller clock after the correct run.) (source: request)

## Source comparison
- Addressed — request paragraph on `shape/controls.go`: batches up to the CPU count, own fresh working tree per run, shared original deadline, join before use, covered by the first, second and fourth scenarios and by the controls.json wrong implementations for width, deadline and join.
- Addressed — request on the time-cap message: no average seconds per run whenever trials can overlap; covered by the third scenario.
- Addressed — request on `shape/controls_test.go`: processor count pinned to 1 for the order-dependent tests; kept by the existing tests (TestWrongImplementationCaps, TestWrongImplementationRunsOnlyWitnesses and TestWrongImplementationRealRuns).
- Addressed — Acceptance 1 to 4 of the request: the four scenario names are copied exactly into acceptance.feature.
- Omitted by request — no setting, no retired path, no change to the run cap or the time cap value.

## Tests
- Four 2 s wrong implementations on 4 CPUs finish in less than the sum of their times: the first scenario of acceptance.feature (scenario)
- A deadline that passes during a batch reports the controls time cap: the second scenario of acceptance.feature (scenario)
- The time-cap message has no average seconds per run on 4 CPUs: the third scenario of acceptance.feature (scenario)
- On 1 CPU the trials run one after another in order: the fourth scenario of acceptance.feature (scenario)
- Strict-order behavior, cap refusals and witness selection keep working: TestWrongImplementationCaps, TestWrongImplementationRunsOnlyWitnesses and TestWrongImplementationRealRuns (existing)

## Feasibility
- Probes in a scratch copy of the checkout: the observer test compiled with go test -c -overlay and ran against the unchanged tree; 4 CPUs finished the four 2 s trials in about 3 s of wall time against about 9 s serially on 1 CPU, the shifted-clock fixture produced the time-cap line without an average, and each of the five controls.json wrong implementations failed its named scenario. (probe 1: exit 0, about 36 s for the four scenarios)
