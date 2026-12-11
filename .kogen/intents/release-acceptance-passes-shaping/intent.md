# Restore release shaping acceptance

Slug: release-acceptance-passes-shaping
Model: not applicable — this changes the diagnostic classification of an existing bounded shaping outcome, not a meaningful state machine
Acceptance:
- .kogen/intents/release-acceptance-passes-shaping/acceptance.feature
- features/steps/release-acceptance-passes-shaping__steps.js
- features/steps/release-acceptance-passes-shaping__driver/run.js
- features/steps/release-acceptance-passes-shaping__driver/observe_test.go.txt

Fix intent shaping in kogen-shaping main so the Kogen release acceptance passes, including the is-even fixture build and review, and the release can adopt it. The release job on 11 Dec 2026 00:27Z reported two failures out of 271 scenarios with only kogen-shaping swapped in. The release evidence names `02-shaping.feature` line 383, the diagnostic `intent/no_progress: the draft repeats the same refusal for an unchanged statement or problem: Refusing check: step_selfcheck; acceptance.feature line 14: undefined step: When is-even: the caller doubles 4`, and the expected `intent/not_ready: the Intent is not ready to build`. The logs were `/home/lanes/work.noindex/kogen-release/runs/20261211T002717Z/only-kogen-shaping.checks.log`, lines 65 and 83, and `/home/lanes/work.noindex/kogen-release/runs/20261211T002717Z/only-kogen-shaping.log`. Correct the refusal without globally replacing no-progress outcomes or weakening shaping, approval, Build or review. Keep the existing fixture build and review journeys functional; no change to the separately assembled release repository or its pins is part of this repository change.

## Decisions
- An assertion failure followed by an undefined step returns the not-ready refusal, while an unchanged repeated refusal still returns `intent/no_progress`; this rejects implementations that globally replace no-progress refusals with not-ready refusals. (decision: D1, round 1) (evidence: shape/retry_progress_test.go; shape/stepcheck.go) (source: request)
- Exercise the release-shaped fixtures through the component's Shape and Approve entry points with a scripted provider and real Cucumber; the separate Kogen release validates the assembled CLI and fixture build and review. (decision: D3, round 1) (evidence: README.md; shape/helper_test.go; shape/approve.go) (source: request)

- An unchanged repeated refusal still returns `intent/no_progress`. (decision: D4, round 1) (evidence: shape/draft_refusal.go; shape/retry_progress_test.go) (revises: D2 because The request preserves no-progress for an unchanged repeated refusal.) (source: request)

## Source comparison
- Addressed: the Request's full single scenario name is preserved in acceptance.feature; it checks the exact line 14 undefined caller step after an assertion and the not-ready refusal, as well as an unchanged repeated contradictory refusal that remains no-progress. The local release log also showed the companion line 12 example failing in the same outline; acceptance covers that example and both retained drafts' approval refusal. The release acceptance and adoption objective includes keeping the existing is-even build and review functional, not changing their semantics.
- Superseded: the current unconditional conversion of exhausted draft `not_ready` to `no_progress` for the release's undefined-step self-check is replaced by the requested diagnostic. The counterexample preserves no-progress for a distinct unchanged repeated refusal rather than turning every refusal into not-ready.
- Omitted: no requested outcome is deliberately omitted. The assembled release acceptance is outside this component checkout; the supplied local observer uses the component's real entry points and actual Cucumber with the release-shaped input rather than pretending to run the external release job. Release adoption and external full-suite results remain to be verified by the release process.
- Conflicting: none intended; the exact reported release case and the unchanged repeated refusal are both required by the Request and acceptance.feature.

## Tests
- An undefined step following an assertion is reported as not-ready and still blocks approval: add a regression through Shape using the release-shaped is-even fixture and its exact line 14 diagnostic (regression)
- An unchanged repeated contradictory decision remains no-progress: retain the existing retry regression and exercise the counterexample through Shape (regression)
- Release fixture build and review and other existing behavior remain supported: run the existing configured checks and relevant release acceptance when assembled (existing)

## Feasibility
- evidence: {"id":"release-observer","kind":"observer","inputs":[".kogen/intents/release-acceptance-passes-shaping/acceptance.feature",".kogen/intents/release-acceptance-passes-shaping/controls.json","features/steps/release-acceptance-passes-shaping__driver/observe_test.go.txt","features/steps/release-acceptance-passes-shaping__driver/run.js"],"observers":["features/steps/release-acceptance-passes-shaping__driver/observe_test.go.txt","features/steps/release-acceptance-passes-shaping__driver/run.js"],"checks":[{"name":"good","command":"node features/steps/release-acceptance-passes-shaping__driver/run.js good","exit":0,"output":"observer accepted correct behavior\n"},{"name":"bad","command":"node features/steps/release-acceptance-passes-shaping__driver/run.js bad","exit":1,"output":"observer rejected both wrong behaviors\n"}]}
