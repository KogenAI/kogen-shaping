# Bound evidence reads before allocation

Slug: bound-evidence-reads-before-allocation
Model: not applicable — this changes bounded input consumption, not meaningful application state
Acceptance:
- .kogen/intents/bound-evidence-reads-before-allocation/acceptance.feature
- features/steps/bound-evidence-reads-before-allocation__steps.js
- features/steps/bound-evidence-reads-before-allocation__driver/probe_test.go

Use bounded reads for manifests and listed evidence files in `shape/evidence_manifest.go`. Replace the whole-input reads before length checks; preserve the existing typed oversize refusals, size limits, and other supported verification behavior. Actual reads must be bounded, not merely preceded by a metadata size check. No new option, dependency, or public interface is needed.

## Decisions
- Preserve the existing manifest and listed-file limits and typed shape/evidence_oversized_manifest and shape/evidence_oversized_file refusals with exit 1. (decision: D1, round 1) (evidence: shape/evidence_manifest.go; shape/evidence_manifest_test.go) (source: request)
- Observe unread excess payload through Linux process read-byte counters around the real verifyEvidenceManifest entry point, including its listed-file verification path; keep this instrumentation in acceptance, not production. (decision: D2, round 1) (evidence: shape/evidence_manifest.go; features/steps/shape-keep-existing-decisions-supported__steps.js) (source: request)
- The checks in .kogen/project.yaml must pass in full through the configured-check gate; the Existing checks scenario preserves their exact definitions and invokes the existing focused evidence regressions without duplicating a whole-suite command inside a step. (decision: D3, round 1) (evidence: .kogen/project.yaml; shape/evidence_manifest_test.go) (source: request)

## Source comparison
- Addressed: Request Background identifies whole reads at shape/evidence_manifest.go:98–103 and :185–190. The outcome paragraph replaces both with bounded input consumption before typed oversize refusal; no verification route is retired.
- Addressed: Request Build item 1 and Acceptance items 1–2 are exercised by the exact Oversized manifest and Oversized listed file scenarios through verifyEvidenceManifest, using real local regular files and byte-consumption observations. Both preserve the typed refusal and require excess payload to remain unread.
- Addressed: Request Acceptance item 3 is mandatory through all four unchanged .kogen/project.yaml configured checks. The exact Existing checks scenario additionally runs existing focused size-boundary, bad-shape, empty-bundle and custody-drift regressions, and checks the configured commands byte for byte. It does not replace full configured verification with that subset.
- Addressed: the required slug, three exact scenario names, namespaced steps, helper location and Acceptance ownership are preserved in this complete package. README testing conventions and the supplied testing rules remain applicable; production must gain useful regression coverage for premature whole reads while keeping the existing evidence boundary checks.
- Omitted: no requested behavior. Conflicting: none. Superseded: only the read-entire-input-before-length-check implementation, not its error contract or supported callers.

## Tests
- Oversized manifest refusal leaves excess payload unread: Oversized manifest scenario measures actual read consumption and checks the typed error through verifyEvidenceManifest; add corresponding focused regression coverage during Build (regression)
- Oversized listed-file refusal leaves excess payload unread: Oversized listed file scenario measures actual read consumption through a valid manifest and checks the typed error; add corresponding focused regression coverage during Build (regression)
- Existing checks pass: the configured format, compile, vet and go-test checks must all pass; Existing checks additionally preserves their definitions and calls TestVerifyEvidenceManifestBoundaries, TestVerifyEvidenceManifestRejectsBadShape and TestEvidenceEmptyAndBundleLinkDrift (existing)

## Feasibility
- The environment has Linux /proc/self/io rchar counters; the existing focused evidence tests passed. A first full configured-check probe passed format, compile and vet but timed out during go-test, so it does not establish a passing full suite. Early observer compilation also exceeded its scratch timeout before unrelated tests were excluded from the temporary acceptance binary; this was not feature red.
- evidence: {"id":"read-observer","kind":"observer","inputs":["features/steps/bound-evidence-reads-before-allocation__steps.js","features/steps/bound-evidence-reads-before-allocation__driver/probe_test.go"],"observers":["features/steps/bound-evidence-reads-before-allocation__steps.js","features/steps/bound-evidence-reads-before-allocation__driver/probe_test.go"],"checks":[{"name":"good","command":"node features/steps/bound-evidence-reads-before-allocation__steps.js good","exit":0,"output":"observer accepted bounded reads\n"},{"name":"bad","command":"node features/steps/bound-evidence-reads-before-allocation__steps.js bad","exit":1,"output":"observer rejected full reads and wrong typed refusals\n"}]}
