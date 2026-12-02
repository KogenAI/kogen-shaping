# Reject over-limit controls before readiness

Slug: shape-report-control-count-before-readiness
Model: not applicable — the change places an existing deterministic count check earlier; it adds no state or policy.
Acceptance:
- .kogen/intents/shape-report-control-count-before-readiness/acceptance.feature
- features/steps/shape-report-control-count-before-readiness__steps.js
- features/steps/shape-report-control-count-before-readiness__driver/run.js
- features/steps/shape-report-control-count-before-readiness__driver/observe_test.go.txt
- features/steps/shape-report-control-count-before-readiness__driver/qualify.js

In Shape's submission path, validate the candidate control manifest against the submitted Intent and feature using the existing manifest rules. Once those rules establish a valid executable manifest, refuse an over-limit total before starting candidate readiness (including any repeated baseline observation) or requesting contract review. Reuse the existing run-count check and refusal text. An invalid, absent, or deferred manifest does not qualify for this early refusal. An in-cap manifest continues through the normal gates. Do not change startup preparation, acceptance requirements, Shape policy, review-dependent control checks, or existing time limits. The change is in the Shaping component; it does not change Refine's routing.

## Decisions
- A validated over-limit Shape submission launches no candidate readiness subprocess and no paid contract check; it is refused and not published. (evidence: shape/shape.go; shape/controls.go) (source: request)
- The cap still counts the correct implementation plus the wrong implementations. Keep the existing validation and run-cap message; use the same count rule for the early admission check and the existing execution guard. (evidence: shape/controls.go; shape/controls_test.go) (source: request)
- Preserve normal readiness and control execution at the cap, the normal handling of a manifest that cannot be validated, and the existing time limits. (evidence: shape/shape.go; shape/controls.go; shape/controls_time_cap_test.go) (source: request)

## Source comparison
- Addressed: the request's Studio Room r1 third-submission evidence, raw events SHA-256 and signed main revision are identified in the feature description. The local regression exercises the requested eight wrong implementations plus the correct one, checks the exact existing nine-over-eight refusal, and distinguishes a refusal after readiness and contract review from the required early refusal. The historical event stream is evidence, not a replay input.
- Addressed: the request's seven-wrong boundary reaches normal readiness in the second scenario. The third scenario distinguishes a manifest that is invalid under existing rules from a validated over-limit set. The prose and Decisions preserve valid-control behavior, time limits, policy, and request acceptance.
- Superseded: the requested over-cap case no longer first reports the count through `wrongImplementationCheck` after readiness and contract review. That function still serves the normal review-dependent control path; only the over-cap refusal timing changes for validated Shape submissions. No other requested behavior is omitted or changed.

## Tests
- Refuse a validated over-cap candidate before readiness or contract review, with the existing diagnostic: extend the driver-level coverage of `TestWrongImplementationCaps` to Shape submission, reusing the existing cap fixture helpers and keeping its direct execution-guard test (regression)
- Preserve normal readiness and execution at the inclusive cap, and do not use an invalid manifest for early refusal: the boundary and invalid-manifest acceptance scenarios through Shape submission (integration)
- Preserve control time limits: `TestWrongImplementationCaps` and the existing `shape/controls_time_cap_test.go` tests (existing)

## Feasibility
- The configured Cucumber runner uses the Intent feature and the owned bindings. With the project's Go toolchain, Git, `KOGEN_NODE` and `KOGEN_CUCUMBER`, the bindings compile the owned observer into `./shape` through a temporary Go overlay, then execute just that test via the built binary. The observer submits through `Shape` with the existing real-Cucumber fixture and scripted local provider. It reads the wrong-entry count from the serialized `controls.json` before submitting those bytes, collects the refusal lines from Shape events, and reports JSON with candidate-run launches, contract requests, control run count and publication. The separate empty-feature startup runner check is not a candidate readiness launch. No live provider is contacted.
- The unchanged tree emitted the exact cap line after a candidate readiness launch and a contract request. The existing cap test passed. A focused scratch reference run showed the same line, zero control runs and neither launch; the boundary and invalid-manifest observations reached the relevant assertions on the unchanged tree. The observer source had no `gofmt` diff.
- evidence: {"id":"submission-observer","kind":"observer","inputs":[".kogen/intents/shape-report-control-count-before-readiness/acceptance.feature","shape/controls_test.go","shape/controls_time_cap_test.go","shape/helper_test.go","features/steps/shape-report-control-count-before-readiness__driver/qualify.js"],"observers":["features/steps/shape-report-control-count-before-readiness__driver/run.js","features/steps/shape-report-control-count-before-readiness__driver/observe_test.go.txt"],"checks":[{"name":"good","command":"\"$KOGEN_NODE\" features/steps/shape-report-control-count-before-readiness__driver/qualify.js good","exit":0,"output":"observer accepted the boundary and invalid-manifest observations\n"},{"name":"bad","command":"\"$KOGEN_NODE\" features/steps/shape-report-control-count-before-readiness__driver/qualify.js bad","exit":23,"output":"observer rejected the recorded late refusal\n"}]}
