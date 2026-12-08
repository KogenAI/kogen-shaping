# Accept Shape rounds with only advisory notes

Slug: shape-accepts-round-with-only-advisory-notes
Model: not applicable — one end-of-check outcome rule over existing readiness results, no state machine
Acceptance:
- .kogen/intents/shape-accepts-round-with-only-advisory-notes/acceptance.feature
- features/steps/shape-accepts-round-with-only-advisory-notes__steps.js
- features/steps/shape-accepts-round-with-only-advisory-notes__driver/run.js
- features/steps/shape-accepts-round-with-only-advisory-notes__driver/observe_test.go.txt

At the end of the submission check in `shape/shape.go` (`checkSubmission`), when readiness still shows red scenarios, the contract check passed and the only pending items are advisory notes, Shape accepts the round as ready in that round, without an identical resubmit. The notes still reach the shaper: the reply to that round lists them (the `note:` block ahead of `accepted: the Intent is ready`). A round with red scenarios and no notes keeps the identical-resubmit rule: it returns the readiness observations and is accepted only when the identical package is submitted again.

The condition is `result.kind == outObservations && sh.contractChecked[hash] && len(sh.notes) > 0`, returning `accepted: the Intent is ready` with outcome kind `outReady`, placed before the readiness review is recorded for an identical resubmit. Where `shape/shape.go` already holds that condition, the Build keeps it and only adds a short comment above it stating the rule, plus the regression tests below; where it does not, the Build adds it. The change touches no gate, refusal, note text, readiness or acknowledgment behavior, adds no setting, and removes nothing.

## Decisions
- Red scenarios, a passed contract check and only advisory notes pending: accept the round as ready in that round, without an identical resubmit. (decision: D1, round 1) (constraint: the condition stays at the end of checkSubmission in shape/shape.go) (evidence: shape/shape.go) (source: request)
- A round with red scenarios and no notes is not accepted; it returns the readiness observations and keeps the identical-resubmit rule as today. (decision: D2, round 1) (evidence: shape/shape.go; shape/shape_test.go) (source: request)
- The reply to a round accepted with only advisory notes still lists those notes, as the `note:` block ahead of `accepted: the Intent is ready`. (decision: D3, round 1) (evidence: shape/shape.go) (source: request)
- Acceptance observes Shape's submission reply through an owned scripted Go observer that builds the shaping the way Shape does and calls its submit method, because an accepted round's reply is not sent to any later model request; the advisory note used is the one Shape adds when it shortens a title longer than 50 characters. (decision: D4, round 1) (evidence: shape/shape.go; shape/helper_test.go; shape/shape_test.go) (assumption: the maintainer accepts the shortened-title note as the advisory note of the scripted round) (source: request)

## Source comparison
- Addressed: Acceptance 1 (red readiness, passed contract check, only advisory notes, edited from the previous round, accepted as ready) by the first scenario; Acceptance 2 (red readiness, no notes, edited, not accepted, identical resubmit as today) by the second scenario, which also resubmits the identical package and sees it accepted; Acceptance 3 (the reply still lists the notes) by the third scenario. The three scenario names are copied exactly from the request.
- Addressed: the request's location, the end of the submission check in `shape/shape.go`, is where the condition and its comment live.
- Omitted: nothing in the request is deliberately omitted, conflicting or superseded.

## Tests
- A red round with a passed contract check and only advisory notes is accepted as ready and its reply lists the notes: add a subtest in shape/shape_test.go using a title longer than 50 characters for the note and checking the submit reply (regression)
- A red round with no notes is not accepted and the identical resubmit is: keep TestShapeAChangedPackageAfterRedGetsFreshChecks and TestShapeRedReadinessReturnsObservationsAndAcknowledgmentReusesThem (existing)
- The three outcomes through Shape's submit reply: the scenarios in acceptance.feature (scenario)

## Feasibility
- The scratch overlay of the correct implementation (the rule comment only) and the supplied observer built and ran: round 2 of the notes case is accepted as ready with the reply `note:` plus the shortened-title note plus `accepted: the Intent is ready`; round 2 of the plain case returns the readiness observations and its identical round 3 is acknowledged. (probes: exit 0, 3 s)
- evidence: {"id":"advisory-round-observer","kind":"observer","inputs":[".kogen/intents/shape-accepts-round-with-only-advisory-notes/acceptance.feature",".kogen/intents/shape-accepts-round-with-only-advisory-notes/controls.json","features/steps/shape-accepts-round-with-only-advisory-notes__driver/observe_test.go.txt","features/steps/shape-accepts-round-with-only-advisory-notes__driver/run.js"],"observers":["features/steps/shape-accepts-round-with-only-advisory-notes__driver/run.js","features/steps/shape-accepts-round-with-only-advisory-notes__driver/observe_test.go.txt"],"checks":[{"name":"good","command":"node features/steps/shape-accepts-round-with-only-advisory-notes__driver/run.js good","exit":0,"output":"observer accepted the correct implementation\n"},{"name":"bad","command":"node features/steps/shape-accepts-round-with-only-advisory-notes__driver/run.js bad","exit":1,"output":"observer rejected all three wrong implementations\n"}]}
