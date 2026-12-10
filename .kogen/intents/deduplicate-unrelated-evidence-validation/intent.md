# Deduplicate unrelated evidence validation

Slug: deduplicate-unrelated-evidence-validation
Model: not applicable — this is a validation-work refactor, with no new persistent state or state transitions.
Acceptance:
- .kogen/intents/deduplicate-unrelated-evidence-validation/acceptance.feature
- features/steps/deduplicate-unrelated-evidence-validation__steps.js
- features/steps/deduplicate-unrelated-evidence-validation__driver/run.js
- features/steps/deduplicate-unrelated-evidence-validation__driver/probe_test.go

In kogen-shaping, validate unrelated evidence entries at the shared bundle validation step, with the requested file handled through its own verified read. Replace the whole-bundle pre-read and post-read passes in the listed-read path, not the shared bundle validation. An unrelated entry that fails shared bundle validation must still produce a typed refusal. The configured checks in `.kogen/project.yaml` must pass.

The reported origin/main locations were `shape/evidence_manifest.go:199–201` and `shape/evidence_manifest.go:278–285`; on this checkout the duplicated calls are the two `a.reverify()` calls in `evidenceAttachment.run`. Keep whole-bundle validation at the existing shared boundaries and preserve requested-file custody checks, listed-read output, and unrelated tool behavior. No public options, settings, dependencies, or fallback to per-read whole-bundle validation are added. Keep useful existing evidence tests, including `TestEvidenceEmptyAndBundleLinkDrift`; they protect still-supported behavior, not an obsolete validation schedule. Update the listed-read comment to describe the replacement.

## Decisions
- Validate unrelated entries at the shared bundle validation step, with the requested file handled through its own verified read. (decision: D1, round 1) (constraint: Do not retain separate whole-bundle pre-read and post-read passes for listed reads.) (evidence: shape/evidence_manifest.go; shape/external.go; shape/shape.go) (source: request)
- Preserve typed evidence refusals for invalid unrelated entries at shared validation and preserve requested-file custody verification at read time. (decision: D2, round 1) (evidence: README.md; shape/evidence_manifest.go; shape/evidence_manifest_test.go) (source: request)
- Keep the configured format, compile, vet and go-test checks unchanged and require them to pass through native verification. (decision: D3, round 1) (evidence: .kogen/project.yaml; Makefile) (source: request)

## Source comparison
- Addressed — Request Background and Build 1: the replacement removes repeated unrelated payload validation from listed reads. The prose, D1 and the exact `Validation path` scenario cover shared validation plus real listed reads through `shaping.runChecked`, using local file-open observations rather than private helper-call assertions.
- Addressed — Request Acceptance 1: `Validation path` exercises two different bundle sizes; shared validation visits all unrelated entries while the subsequent listed read does not reopen them. Requested content is returned and requested-file digest drift is refused. The existing shared boundary is `evidenceAttachment.reverify`, used by `extSession.round` in `shape/external.go`; the implementation is not required to adopt the private helper layout of the control implementation.
- Addressed — Request Acceptance 2: the exact `Invalid bundle` scenario changes an unrelated entry after initial attachment verification and checks the typed shared-validation refusal. D2 and the existing evidence regressions preserve the documented refusal and custody contract.
- Addressed — Request Acceptance 3 and configured commands: the exact `Existing checks` scenario checks the unchanged command selection and executes the focused existing evidence regressions. Native verification executes `test -z "$(gofmt -l .)"`, `go build ./...`, `go vet ./...`, and `GOFLAGS=-trimpath go test ./...`; the scenario does not duplicate the whole suite in a step.
- Addressed — Request packaging: the slug is `deduplicate-unrelated-evidence-validation`; exactly the three supplied scenario names are retained; all sentences and bindings use its required prefix. The JavaScript binding and its local Go/JavaScript helpers live under the supplied `features/steps/` naming convention and are all listed in Acceptance. No other Intent's bindings are consumed.
- Superseded — the two per-read whole-bundle passes and their description in `shape/evidence_manifest.go` are replaced by requested-file verification. Whole-bundle verification at shared boundaries and useful existing checks remain supported. No requested outcome or settled non-secret literal is omitted or conflicts with this contract.

## Tests
- Validation path: add focused local-file integration coverage through the actual listed-read tool wrapper, observing shared validation and listed-read work with two bundle sizes (integration)
- Invalid bundle: verify that shared validation of an unrelated changed entry still returns the typed evidence refusal (integration)
- Requested-file custody: retain the existing evidence regressions and verify that requested digest drift is refused without serving changed content (regression)
- Existing checks: preserve the configured command selection; native verification runs the commands and the scenario runs the existing evidence boundary, malformed-bundle and link-drift regressions (existing)

## Feasibility
- Local dependency exploration found Go 1.27.2 on Linux and the existing evidence link-drift test passed. The first dependency-source lookup used an empty module cache and failed; resolving the pinned module with `go list` succeeded. A local inotify probe observed separate open/close pairs for repeated cached reads. No external protocol or provider integration changes are needed.
- evidence: {"id":"file-open-observer","kind":"observer","inputs":[".kogen/intents/deduplicate-unrelated-evidence-validation/controls.json","features/steps/deduplicate-unrelated-evidence-validation__driver/probe_test.go","features/steps/deduplicate-unrelated-evidence-validation__driver/run.js"],"observers":["features/steps/deduplicate-unrelated-evidence-validation__driver/probe_test.go","features/steps/deduplicate-unrelated-evidence-validation__driver/run.js"],"checks":[{"name":"good","command":"\"$KOGEN_NODE\" features/steps/deduplicate-unrelated-evidence-validation__driver/run.js good","exit":0,"output":"observer accepted shared validation, typed refusal and requested-file protection\n"},{"name":"bad","command":"\"$KOGEN_NODE\" features/steps/deduplicate-unrelated-evidence-validation__driver/run.js bad","exit":1,"output":"observer rejected duplicate visits, wrong typed refusals and leaked requested bytes\n"}]}
