# Report every readiness problem on approval

Slug: kogen-shaping-show-all-problems
Model: not applicable — the change formats one error and holds no state
Acceptance:
- .kogen/intents/kogen-shaping-show-all-problems/acceptance.feature
- features/steps/kogen-shaping-show-all-problems__steps.js
- features/steps/kogen-shaping-show-all-problems__harness.js

When approval of an Intent finds readiness problems before running readiness (the explicit acceptance scenario boundary problems found in shape/approve.go), the `intent/not_ready` failure names how many problems there are in its detail and lists every problem, one per line, in the order found, in the failure's lines. With exactly one problem the detail is that problem itself, as before. Nothing else about approval changes.

## Decisions
- Approval refuses an Intent with several readiness problems with `intent/not_ready` whose lines list every problem, one per line, in the order found; no problem is dropped. (evidence: shape/approve.go; shape/request_check.go) (source: request)
- With several problems the detail names how many problems there are; with exactly one problem the detail is that problem's text, as today. (evidence: shape/approve.go) (source: request)
- The change stays inside the failure built at the `len(problems) > 0` branch of approval; Refine and Shape, which also call the same problem finder, are not changed. (evidence: shape/approve.go; shape/refine.go) (source: request)
- Approval's intent/not_ready failure lists every readiness problem, one per line in the order found, and names the count in the detail when there are two or more; with exactly one problem the detail is that problem unchanged. (decision: D1, round 1) (constraint: every problem is listed, none dropped) (constraint: one problem keeps today's detail) (evidence: shape/approve.go; shape/request_check.go) (assumption: The plural wording '<n> readiness problems' is the shaper's choice; the request fixes only that the detail names the count.) (source: request)

## Source comparison
- Addressed: Build 1, every problem listed with the count in the detail, by scenario "All problems listed" (three problems: detail names 3, three lines in the order found). Source: request Build 1 and Acceptance 1.
- Addressed: Build 2 and Acceptance 2, one problem keeps today's detail and lines, by scenario "One problem unchanged". Source: request.
- Addressed: Acceptance 3, the checks of `.kogen/project.yaml` pass unchanged, by scenario "Existing checks", which runs the format, compile and vet commands and one existing shape test; the full `go-test` check is left to Kogen's configured checks because it cannot finish inside one acceptance step.
- Omitted: no new setting, flag or output format; no change to any other `intent/not_ready` failure.

## Tests
- Several readiness problems are all reported with a count in the detail: approve an Intent whose request names three scenarios the feature does not declare and inspect the typed failure (scenario)
- One problem keeps today's detail and lines: same journey with one missing scenario (scenario)
- The checks in `.kogen/project.yaml` keep passing: format, compile, vet and the existing TestRequestScenarioNamesAreWhatTheBoundaryCheckRequires (existing)

## Feasibility
- none
