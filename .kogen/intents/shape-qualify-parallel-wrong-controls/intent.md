# Qualify two concurrent wrong witnesses

Slug: shape-qualify-parallel-wrong-controls
Model: .kogen/intents/shape-qualify-parallel-wrong-controls/model.qnt invariants=Safe seed=5 samples=50 steps=8
Acceptance:
- .kogen/intents/shape-qualify-parallel-wrong-controls/acceptance.feature
- features/steps/shape-qualify-parallel-wrong-controls__steps.js
- features/steps/shape-qualify-parallel-wrong-controls__driver/observe_test.go.txt
- features/steps/shape-qualify-parallel-wrong-controls__driver/run.js
- features/steps/shape-qualify-parallel-wrong-controls__driver/arm.py
- features/steps/shape-qualify-parallel-wrong-controls__driver/judge.js
- features/steps/shape-qualify-parallel-wrong-controls__driver/qualify.js

Depends-on: shape-report-control-count-before-readiness. Replace serial waiting only for the qualified pair. Measure width one versus width two on the same deterministic fixture, with the existing run cap and overall time bound. This is a bounded trial of the existing controller, not general parallel execution of project-supplied commands. A checkout alone does not isolate a command's host writes or dependencies.

## Decisions
- Run the correct reference and the same wrong witnesses under both schedules without model calls. (decision: D1, round 1) (evidence: shape/controls.go; shape/controls_test.go) (source: request)
- The failed correct reference starts zero wrong arms; a timed-out wrong arm ends with attributable evidence or an explicit missing result and all started commands settled. (decision: D2, round 1) (evidence: shape/controls.go) (source: request)
- Use width two only where it demonstrably helps under the current limits. Keep the current serial execution for shared-state or resource-bound fixtures. (decision: D3, round 1) (evidence: shape/controls.go; shape/controls_test.go) (source: request)

## Source comparison
- Addressed — r1 and the linked shape/controls.go loop: D1 and Compare the same independent pair preserve the one full correct run and the same two narrowed wrong overlays, named step, original assertion, source location and judgement. The previous dependency's over-cap preflight still wins before any work. Neither parallel batches nor individual arms get a new budget.
- Addressed — r1 isolation and clarification: the fixture controls both setup and acceptance, with separate checkout-local writable temp, report, SQLite file, Unix socket and leased loopback listener, and only per-arm observations exported. The two negative fixture scenarios deliberately share state or have just one available resource. Unqualified callers stay serial. Fixture inputs may select the trial in trusted local test setup, not through an arbitrary candidate manifest, project command or public switch.
- Addressed — r1 failure paths and clarification: A failed reference and One wrong arm exceeds the deadline observe actual launches and their reports, not just an aggregate count. Keep the finished peer's original verdict even when the earlier-listed arm times out. Attribute the absent report without claiming that an assertion failed. Stop launching, settle commands including children, then return the evidence. No new diagnostic field or internal signature is prescribed.
- Addressed — r1 gain and headroom: compare whole controller elapsed time (excluding compilation), setup and test intervals per arm, sampled peak resident bytes of the controller process tree, available memory and host CPU idle over the measurement window. Keep the fresh measurements with the qualification result. Overlap alone is not a gain. An inconclusive or resource-constrained result is not an authorization to use width two. No fixed speedup or memory multiplier; no omitted scope or change to other fixture schedules.

## Tests
- Preserve positive and negative results, isolation, attribution and measure real gain/headroom: Compare the same independent pair through the local calculator controller fixture (integration)
- Fail closed on reference failure: A failed reference checks its report and all launches (integration)
- Keep completed peer evidence and settle the timed-out peer: One wrong arm exceeds the deadline, using the controller clock to consume the unused part of the same deadline (integration)
- Retain width one with a shared writable dependency or unavailable capacity: A shared database and socket; An exhausted fixture resource uses a single exclusive execution lease (integration)
- Preserve earlier count refusal, witness selection and assertion-origin checks: TestWrongImplementationCaps, TestWrongImplementationRunsOnlyWitnesses and TestWrongImplementationRealRuns (existing)

## Feasibility
- The supplied Go test overlay calls the tracked controlsCheck through controlsReal in ./shape, with the local installed Node/Cucumber, Go 1.27.2, Git, POSIX ps and Python 3 with sqlite3 and sockets. No model endpoint is used. The observer compiles once, runs only TestTwoWitnessQualification once per schedule and refuses a skipped/absent observation. The project setup and strict Cucumber runner remain unchanged. Test process inputs distinguish the serial comparison, independently eligible trial, failed reference, shortened remaining budget, shared dependency and limited capacity; these are not shipping settings.
- Probes: the named existing real calculator removal test passed (1.38 s). A baseline serial instrumented run completed in 4.26 s. With the bounded reference overlay, serial took 4.263 s, paired 2.944 s: 1.319 s saved with the same evidence. Sampled process-tree peak rose from 134025216 to 248156160 bytes; minimum observed available memory during the paired check was 6875238400 bytes, with 4 available CPUs and about 78% host idle. These are measurements of this fixture on this host, not hardware requirements. The pair merits width two here; the data do not qualify arbitrary commands. Deadline probe: correct passed and settled, sub removed failed its declared assertion and settled, add removed had no report at cutoff and settled. trial.json retains the observations for the observer controls only; acceptance always runs fresh. Small host capability probes established ps, Python sqlite3, available memory sampling and installed runtime paths. Quint typecheck and seeded run succeeded. The final judge accepted the measured schedules and rejected corrupted observations.
- evidence: {"id":"measured-outcomes","kind":"observer","inputs":[".kogen/intents/shape-qualify-parallel-wrong-controls/trial.json","features/steps/shape-qualify-parallel-wrong-controls__driver/qualify.js"],"observers":["features/steps/shape-qualify-parallel-wrong-controls__driver/judge.js"],"checks":[{"name":"good","command":"node features/steps/shape-qualify-parallel-wrong-controls__driver/qualify.js good","exit":0,"output":"accepted measured schedules and deadline evidence\n"},{"name":"bad","command":"node features/steps/shape-qualify-parallel-wrong-controls__driver/qualify.js bad","exit":23,"output":"rejected collisions, unmeasured headroom, no gain, live commands and lost arm outcomes\n"}]}
