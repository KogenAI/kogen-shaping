# Use Shape revision in approval recovery advice

Slug: shape-revision-approval-advice
Model: not applicable — diagnostic copy changes no approval state or transitions
Acceptance:
- .kogen/intents/shape-revision-approval-advice/acceptance.feature
- features/steps/shape-revision-approval-advice__steps.js
- features/steps/shape-revision-approval-advice__driver/observe.js
- features/steps/shape-revision-approval-advice__driver/harness_test.go.txt
- features/steps/shape-revision-approval-advice__driver/qualify.js

Replace the retired standalone Refine advice in exactly four approval diagnostics in shape/approve.go and update their regression tests only in shape/approve_test.go. The request identifies verified kogen-shaping main 0cb07013534132aafc2b0e8270680982a7cfa78d and signed kogen-build f1eed99b as the recovery syntax source. The syntax is `kogen intent shape <slug> <correction-file> --revise <full-current-sha256>`. Preserve the fresh request alternative `kogen intent shape <slug> <request-file>` in the three branches that currently offer it. This Intent does not implement or qualify the linked assembled CLI migration: the existing linked CLI companion qualifies the assembled pair and owns all Kogen CLI source and release effects.

The cases are the unresolved Git index conflict (retain the existing full-current-sha256 placeholder and conflict paths), the moved-base changed package detected before readiness (use the actual full pre-readiness digest), the changed approval/package detected after readiness (use the actual full final digest), and the unchanged package whose scenarios already pass on the moved base (use that same actual full digest, retain the review card, and offer no fresh-Shape alternative). Keep the existing status, error namespace/reason, conditions, slug, and explanation in every branch. Do not change the approval or readiness mechanism, old original held attempt, protected files, dependencies, or unrelated text. Reuse existing approval fixtures or model-free fixture styling. Prove all four occurrences reject the old advice and accept the corrected advice, exercising branches directly where feasible and retaining existing safety assertions. Use full configured verification and independent Review, including the README's full verification before commit.

## Decisions
- Replace only the four retired recovery commands with Shape revision advice; keep the existing status, error namespace/reason, conditions, slug, and explanation in every branch. (decision: D1, round 1) (evidence: shape/approve.go; shape/approve_test.go) (source: request)
- Reuse the approval fixtures to exercise Approve directly for conflicts, pre-readiness changed packages and moved-base passing packages; independently evaluate the actual post-readiness diagnostic expression because the earlier changed-package guard shadows it on a stable checkout, without changing production control flow to reach it. (decision: D2, round 1) (evidence: shape/approve.go; shape/approve_test.go) (source: request)
- Keep full configured checks and independent Review; leave assembled CLI qualification and release effects to the linked companion. (decision: D3, round 1) (evidence: .kogen/project.yaml; README.md) (source: request)

## Source comparison
- Addressed: Request's four occurrences map to the four acceptance.feature scenarios and controls.json's four independently reverted advice mutations. The existing Refine recovery commands in shape/approve.go are superseded only at those occurrences; all remaining diagnostic wording and conditions stay unchanged.
- Addressed: Request's exact Shape revision syntax and fresh-request alternative are preserved in the outcome above and executable expected diagnostics in acceptance.feature. Runtime full digests come from the fixture's actual package hash; the conflict placeholder remains literal. The passing-contract scenario has no fresh-request alternative and its fixture retains the review card.
- Addressed: Request's direct-branch and regression requirements use shape/approve_test.go fixtures and protected observation helpers. The post-readiness expression is exercised separately because a stable changed package is refused earlier, not by bypassing either guard. Safety assertions preserve the prior marker, HEAD and index; early refusals do not run readiness.
- Addressed: Request's scope excludes approval/readiness changes, the old original held attempt, dependencies, protected files and unrelated text. Only shape/approve.go and shape/approve_test.go are implementation targets. README.md and .kogen/project.yaml supply full checks; independent Review remains required. The Request's pinned revisions and linked CLI companion ownership are retained above, not claimed as newly verified release evidence.
- Omitted: no requested behavior. No conflicting or superseded product requirement; only the four retired command forms are removed.

## Tests
- Conflict recovery advice: add or update a model-free approval regression exercising an unmerged Git index and asserting complete advice, unchanged conflict paths, structured refusal and safety (regression)
- Changed package before readiness: add or update an approval regression asserting the complete advice with the actual full pre-readiness digest, fresh-request alternative and unchanged refusal safety (regression)
- Changed package after readiness: pin and evaluate the actual final-guard diagnostic independently, asserting the complete advice with the full final digest and fresh-request alternative without weakening the earlier guard (regression)
- Passing obsolete contract on a moved base: update TestMovedApprovalPassingRefused and verify complete advice, actual full digest, unchanged review card and refusal safety with no fresh-request alternative (regression)
- Verification and review: run configured format, compile, vet, go-test and acceptance checks plus go build ./... && go vet ./... && go test -race -count=1 ./... and require independent Review (existing)

## Feasibility
- evidence: {"id":"advice-observer","kind":"observer","inputs":["shape/approve.go","shape/approve_test.go",".kogen/intents/shape-revision-approval-advice/acceptance.feature","features/steps/shape-revision-approval-advice__driver/qualify.js"],"observers":["features/steps/shape-revision-approval-advice__driver/observe.js","features/steps/shape-revision-approval-advice__driver/harness_test.go.txt"],"checks":[{"name":"good","command":"node features/steps/shape-revision-approval-advice__driver/qualify.js good","exit":0,"output":"observer accepted four corrected diagnostics\n"},{"name":"bad","command":"node features/steps/shape-revision-approval-advice__driver/qualify.js bad","exit":1,"output":"observer rejected four old diagnostics\n"}]}
