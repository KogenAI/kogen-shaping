# Serve verified evidence bytes

Slug: kogen-shaping-serve-verified-evidence-bytes
Model: .kogen/intents/kogen-shaping-serve-verified-evidence-bytes/model.qnt invariants=VerifiedBytesOnly,BoundIdentityOnly seed=1 samples=100 steps=12
Acceptance:
- .kogen/intents/kogen-shaping-serve-verified-evidence-bytes/acceptance.feature
- features/steps/kogen-shaping-serve-verified-evidence-bytes__steps.js
- features/steps/kogen-shaping-serve-verified-evidence-bytes__driver/run.js
- features/steps/kogen-shaping-serve-verified-evidence-bytes__driver/probe_test.go
- features/steps/kogen-shaping-serve-verified-evidence-bytes__driver/os_hook.go.txt

Serve listed evidence read_file slices from the bytes that were verified, not a separate path read. Validate the opened file's identity against the verified attachment, independently of its digest. This fixes the verification/delegation race and identical-content file replacement in shape/evidence_manifest.go. Keep the existing evidence limits, containment, presentation and non-evidence tool behavior; add no configuration or production mocking interface.

## Decisions
- A swap during a listed read yields either the verified bytes or a typed evidence refusal; serve slices derived from the verified bytes rather than a separate delegated read. (decision: D1, round 1) (evidence: shape/evidence_manifest.go) (source: request)
- A different file at a listed path is refused even if its bytes match the digest; bind the verified attachment to filesystem identity and compare the opened file, not just path metadata or digest. (decision: D2, round 1) (evidence: shape/evidence_manifest.go) (source: request)
- The checks in .kogen/project.yaml pass; preserve their configuration and let native verification execute all four, while the Existing checks scenario also runs the existing focused evidence regressions. (decision: D3, round 1) (evidence: .kogen/project.yaml; shape/evidence_manifest_test.go) (source: request)

## Source comparison
- Addressed: Request Build 1 and Acceptance 1, Byte provenance, map to Decision D1, the Byte provenance scenario and VerifiedBytesOnly. The original origin/main references shape/evidence_manifest.go:273–288 describe the split verification/delegated read; on this checkout that branch is evidenceAttachment.run at lines 308–318. Replace only that listed-read delegation with presentation derived from verified bytes.
- Addressed: Request Build 1 and Acceptance 2, Replaced file, map to Decision D2, the Replaced file scenario and BoundIdentityOnly. The original digest-only comparison reference shape/evidence_manifest.go:195–201 is now verifyEvidenceFile at lines 197–207. Distinct identical-content replacements are checked both before a listed read and between path inspection and opening.
- Addressed: Request Acceptance 3 maps to Decision D3, the Existing checks scenario and native format, compile, vet and go-test gates from .kogen/project.yaml. The scenario names Byte provenance, Replaced file and Existing checks are preserved exactly, one Scenario each.
- Addressed: Request artifact paths, the slug kogen-shaping-serve-verified-evidence-bytes and binding prefix are preserved in Acceptance and acceptance.feature; helpers remain directly under this slug's features/steps driver directory, not another Intent's bindings.
- Superseded: the listed-read verify/delegate/reverify branch of evidenceAttachment.run, not the ordinary read_file route for non-evidence files. Keep useful existing checks including TestEvidenceEmptyAndBundleLinkDrift; extend in-scope regression coverage for the replacement instead of keeping a fallback or adding duplicate checks of existing unchanged inputs. No requested behavior is omitted or conflicting.

## Tests
- Byte provenance: add a local filesystem regression through shaping.runChecked and the real read_file boundary, with a deterministic swap after verified bytes are read and restoration after a delegated read copies substitute bytes; assert the selected verified slice or a typed body-free evidence refusal (regression)
- Replaced file: add local filesystem regression coverage for a distinct identical-content replacement before the read and at opening after path inspection; require a typed evidence refusal without serving the body (regression)
- Existing checks: keep the configured format, compile, vet and go-test gates, plus TestVerifyEvidenceManifestBoundaries, TestVerifyEvidenceManifestRejectsBadShape and TestEvidenceEmptyAndBundleLinkDrift unchanged; the scenario invokes these focused evidence regressions through a supplied overlay test (existing)

## Feasibility
- The protected fixture overlays os.File.Read and os.OpenFile only in its compiled acceptance test binary to schedule real filesystem renames, without modifying read buffers. It exercises shaping.runChecked with an attached manifest and enabled native read_file. The normal read must succeed before each mutation. Known-good and known-bad implementation overlays qualify its deeper output assertions independently of baseline feature red. This is test-only scheduling, not a required production implementation structure.
- The Go os documentation was discovered via a search result for https://go.dev/ and fetched at https://go.dev/pkg/os/ (retrieved, untrusted). Its SameFile section describes Unix device/inode identity and notes platform-dependent identity semantics. The local Go 1.27.2 fixture independently exercises identity comparison. This model and local fixture do not prove every filesystem's identity semantics, inode reuse behavior or every possible race schedule.
- evidence: {"id":"listed-read-observer","kind":"observer","inputs":[".kogen/intents/kogen-shaping-serve-verified-evidence-bytes/controls.json"],"observers":["features/steps/kogen-shaping-serve-verified-evidence-bytes__steps.js","features/steps/kogen-shaping-serve-verified-evidence-bytes__driver/run.js","features/steps/kogen-shaping-serve-verified-evidence-bytes__driver/probe_test.go","features/steps/kogen-shaping-serve-verified-evidence-bytes__driver/os_hook.go.txt"],"checks":[{"name":"good","command":"node features/steps/kogen-shaping-serve-verified-evidence-bytes__driver/run.js good","exit":0,"output":"observer accepted verified slices and identity refusals\n"},{"name":"bad","command":"node features/steps/kogen-shaping-serve-verified-evidence-bytes__driver/run.js bad","exit":1,"output":"observer rejected delegated bytes, identical replacements and refusal leaks\n"}]}
