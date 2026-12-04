# Approve exact protected file replacements

Slug: shape-approve-exact-protected-file-replacements
Model: not applicable — the change is a card rendering and a one-step binding of an approval to fixed bytes, with no state machine
Acceptance:
- .kogen/intents/shape-approve-exact-protected-file-replacements/acceptance.feature
- features/steps/shape-approve-exact-protected-file-replacements__steps.js
- features/steps/shape-approve-exact-protected-file-replacements__harness.js

Shape consumes Coordinator's exact protected replacement contract (https://github.com/KogenAI/kogen-coordinator/blob/f7d4ab4c9fc163df5702487826a31755b9bb1dfb/contract/README.md#exact-protected-replacement-contract). When the user explicitly requests a protected replacement as part of an Intent, the Intent carries the sidecar `.kogen/intents/<slug>/protected-changes.json` and the target is never edited during Shape. The sidecar uses the Coordinator ordered path/before/after format: a nonempty JSON array in card order of objects with exactly `path` (canonical existing protected repository-relative path), `before` and `after` (standard padded base64 of the complete bytes). `(*project.Intent).ProtectedDiff()` validates it against the original checkout and Intent and returns the exact proposal bytes, or nil for an absent sidecar.

Build must:
- Update the existing `github.com/KogenAI/kogen-coordinator` requirement and its checksums in go.mod/go.sum to `v0.0.0-20261202160150-f7d4ab4c9fc1` (GitHub Verified commit f7d4ab4c9fc163df5702487826a31755b9bb1dfb) with the Go tool (and any dependency requirement the module graph then needs); do not edit `.kogen/project.yaml` or its check definitions.
- In the approval card (`approveCard` in `shape/approve.go`), for an Intent whose `ProtectedDiff()` returns bytes, show on the same card as the rest of the Intent, for each entry, the decoded path and the full exact old-to-new diff, so that the complete bytes, including whether a side ends with a final newline, are visible. For a replacement of `.kogen/project.yaml` also show the resulting configured checks with name and command, parsed from the proposed bytes only, running none of them. A `ProtectedDiff()` error refuses the card and the approval with a `sys.Error`; no marker is produced.
- On confirmation with a hash, under the existing Build lock, source receipt and hash checks, call `ProtectedDiff()` again against the original base and Intent, and write the approval through the existing publication using `project.WriteApproval`/`EncodeApproval` with `Approval.ProtectedDiffSHA256` (protected_diff_sha256) set to the lowercase hex SHA-256 of the exact sidecar bytes. The viewed card hash already covers the sidecar and the original protected inputs, so a substituted sidecar or drift of the original or the base after viewing changes the hash or fails validation, is refused, and writes no approval. Without a sidecar the field stays empty and the approval JSON and hashes are as before.
- Keep the existing refusal for an implicit, unsupported or invalid protected edit; add no command, flag, override, second approval, Build implementation or CLI pin/release change.

## Decisions
- The sidecar is the only way to request a protected replacement; request text or the presence of other files cannot opt an Intent in, and an Intent without it renders and approves exactly as before. (decision: D1, round 1) (evidence: shape/approve.go) (source: request)
- The card's display form of the diff and its section heading are left to the implementation; acceptance asserts only that the path, the replacement content, the resulting checks and the presence or absence of a final newline are visible. (decision: D2, round 1) (evidence: shape/approve.go) (source: request)
- The resulting checks of a proposed project.yaml replacement are read from the proposed bytes with the existing project configuration parser and are only displayed; no replacement command runs in Shape. (decision: D3, round 1) (evidence: .kogen/project.yaml; shape/approve.go) (source: request)
- Confirmation revalidates the same original base, card hash, protected inputs and proposal through `ProtectedDiff()` and then stores the SHA-256 of the exact sidecar bytes in `protected_diff_sha256`, keeping the full original baseline hash and source receipt. (decision: D4, round 1) (evidence: shape/approve.go; shape/approve_test.go) (source: request)
- Malformed or implicit edits cannot gain a marker: acceptance runs the real Approve entry point on the existing model-free approve fixture through a Go overlay harness, with cases for an explicit replacement, a missing final newline, substitution and drift after viewing, a malformed proposal, an implicit edit without a sidecar, and an ordinary Intent. (decision: D5, round 1) (evidence: features/steps/k-approve-binding-check-batched__steps.js; shape/approve_test.go) (source: request)

## Source comparison
- Explicit project.yaml replacement shown with exact path, diff and resulting checks, original untouched: addressed by the first and second scenarios (request; Coordinator contract f7d4ab4).
- Ordinary confirmation binds the exact sidecar via `protected_diff_sha256`: addressed by the first scenario.
- Substitution or original/base drift after viewing refuses and writes no approval; malformed or implicit edits gain no marker: addressed by the third to sixth scenarios.
- Ordinary Intent renders and approves as before: addressed by the last scenario.
- Coordinator module bump in go.mod/go.sum, final independent Review and the report of the signed SHA to the existing Issue: Build and delivery work outside the acceptance; the module bump is a stated Build input. The implicit-edit refusal is existing behavior left unchanged.

## Tests
- An explicit replacement shows its path, full diff and resulting checks and leaves the original untouched, and confirmation stores the exact sidecar SHA-256: the first scenario of acceptance.feature through the existing Approve entry point (scenario)
- A missing final newline is shown in the diff: the second scenario (scenario)
- Substitution, drift or a malformed proposal is refused and writes no approval: the third to fifth scenarios (scenario)
- An implicit edit gains no marker: the sixth scenario (scenario)
- An ordinary Intent renders and approves with no marker: the last scenario (scenario)

## Feasibility
- none
