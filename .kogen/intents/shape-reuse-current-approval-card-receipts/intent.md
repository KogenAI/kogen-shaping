# Render the approval card from current receipts

Slug: shape-reuse-current-approval-card-receipts
Model: not applicable — the change decides, per call, whether one stateless scan runs before the card; no state evolves across calls beyond the receipts Shape already records
Acceptance:
- .kogen/intents/shape-reuse-current-approval-card-receipts/acceptance.feature
- features/steps/shape-reuse-current-approval-card-receipts__steps.js
- features/steps/shape-reuse-current-approval-card-receipts__driver/harness_test.go.txt

The no-hash `kogen intent approve <slug>` card (`approveLocked` in `shape/approve.go`, exit 5) is rendered from the readiness and static receipts Shape already recorded when they are exactly current, without running the live step-binding scan (`bindingCollision` in `shape/stepownership.go`). The exact-hash approval (`kogen intent approve <slug> <digest>`) stays the path that validates the package, runs that live scan exactly once, checks the digest and source binding, and writes the approval. The live step-binding scan count is observed per call: the no-hash card call runs 0 live scans and the exact approval call runs exactly 1 live step-binding scan in that call (1 across the two calls) and exits 0, so exactly one live scan occurs across the two calls. When another Intent's step bindings change after the preview so that they collide, the exact approval runs the live scan, catches the collision, names the same collision paths as before, exits non-zero and publishes no approval.

What the code does now: both forms call `bindingCollision` before looking up readiness (`rd.Cached`), so a card with every receipt current still starts the scan's Node loaders. What changes: a no-hash call whose evidence is an exact hit skips only that scan. An exact hit is `rd.Cached` returning a result that `rd.Current` confirms (same checkout, same base `HEAD`, same exact package digest and candidate tree) together with a recorded static result that `approveStaticChecks` would reuse (same head, tree and digest, a known outcome) and the same bound source, so the readiness the card shows is current. When any of these is stale, missing or invalid the call takes the existing checked path unchanged: it scans and checks as today and runs readiness and static checks as needed. A card is never rendered from receipts that do not match.

Nothing else changes: the card text, the `Approve with:` line, exit codes, the existing refusals (digest mismatch, source binding, collision, questions pending, shared steps), the approval marker, its provenance and the output of the exact approval, preflight and Refine (which keep their scan), and the receipts themselves. No flag, setting or compatibility path is added. The scope is this repository (Kogen Shaping); adoption is through ordinary delivery.

## Decisions
- Only the no-hash card may skip the live step-binding scan, and only on an exact hit of the recorded readiness (current per `rd.Current`), static record (`approveStaticChecks` reuse rule) and bound source; every other call, including every exact-hash approval, runs the scan once as today. (decision: D1, round 1) (evidence: shape/approve.go; shape/static.go; shape/stepownership.go) (source: request)
- The exact-hash approval always runs the live scan, so a collision introduced after a preview is caught and refused with the same `step_ownership_collision` text and files, exits non-zero and publishes no approval; an approval never trusts a preview. (decision: D2, round 1) (evidence: shape/approve.go; shape/stepownership.go) (source: request)
- Stale, malformed or missing receipts are a normal miss that takes the existing checked path, with its scan and its readiness and static runs, and never renders a card claiming stale readiness is current. (decision: D3, round 1) (evidence: shape/approve.go; shape/static.go) (source: request)
- Source authority, marker handling, digest and source-binding refusals, card text and exit codes are unchanged; nothing is added to the approval marker. (decision: D4, round 1) (evidence: shape/approve.go) (source: request)
- A live scan is observed as a Node invocation of the step-binding loader; in the fixture (one pair of step files) one scan is exactly one Node invocation counted by a `KOGEN_NODE` wrapper, and the cached card and static reuse start no other Node process. (decision: D5, round 1) (evidence: shape/stepownership.go; shape/approve_test.go) (assumption: the wrapper count equals the scan count in the two-Intent fixture because readiness is cached and the acceptance command is a shell script) (source: request)
- The harness is a Go test copied into the `shape` package by a Go build overlay because an unwritten test cannot be run by name, and it reuses `newApproveFx` of `shape/approve_test.go`. (decision: D6, round 1) (evidence: shape/approve_test.go; features/steps/approve-static-reuse-line-explains-unknown__steps.js) (source: request)
- Shaper choice for the acceptance harness only: the environment variable `RCARR_OUT` names the file the Go harness writes its JSON observation to for the step file to read; it is private to the harness, is not product behavior, and no assertion depends on its name. Observations replace each fixture's own root path by `<root>` so refusals of two separate fixture repositories compare equal. (decision: D7, round 1) (evidence: features/steps/approve-static-reuse-line-explains-unknown__steps.js) (source: request)

## Source comparison
- Addressed: request, no-hash card from current receipts on an exact hit (same checkout, base, package, candidate tree, bound source) — Intent prose and scenario 1.
- Addressed: exact approval keeps the validation, the live scan and the approval write — scenarios 1 and 2.
- Addressed: acceptance 1, 0 scans for the card call, exactly 1 for the exact approval (1 across the two calls, exactly one live scan across the two calls), exit 5 and exit 0 — scenario "Preview then exact approval scans once across the two calls".
- Addressed: acceptance 2, collision after preview with the same paths, exits non-zero, no approval — scenario 2.
- Addressed: acceptance 3, same output, marker (compared without the base and approval time, which differ between two fixture repositories) and provenance — scenario 3.
- Addressed: acceptance 4, wrong digest and mismatched source binding keep their existing refusals, compared with the same call without a preceding card — scenario 4.
- Addressed: acceptance 5, stale, malformed and missing evidence, each by an Examples row (readiness stale by a new HEAD, malformed, missing; static malformed, missing) — scenario outline.
- Omitted: the Studio timings and the installed-revision log (79.55 s and 83.47 s); evidence, not executable here. The scan-alone timing was unavailable and no wall-clock assertion is added.
- Omitted: the Studio queue URL and the `a752369ecbff` approve.go reference; context only, read at HEAD instead.

## Tests
- The no-hash card runs no live scan on an exact hit and the exact approval runs exactly one: scenario "Preview then exact approval scans once across the two calls" (scenario)
- A collision after the preview is refused by the exact approval with the same paths and no approval: scenario 2 (scenario)
- The exact approval keeps its output, marker and provenance after a card: scenario 3 (scenario)
- Wrong digest and mismatched source binding stay refused: scenario 4 (scenario)
- Stale, malformed and missing evidence take the checked path: the scenario outline (scenario)
- Existing approve behavior (card output, repeated cards reuse readiness, static reuse, collisions) keeps passing: `TestApproveCardOutput`, `TestApproveRepeatedCardsReuseReadinessWithoutExecution`, `TestApproveStaticChecks` (existing)
- Step-ownership verdicts and preflight/Refine scans are unchanged: the tests of `shape/stepownership_test.go` (existing)

## Feasibility
- none
