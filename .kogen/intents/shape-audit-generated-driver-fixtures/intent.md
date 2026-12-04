# Audit generated acceptance drivers

Slug: shape-audit-generated-driver-fixtures
Model: not applicable — classification of a completed run has no state machine
Acceptance:
- .kogen/intents/shape-audit-generated-driver-fixtures/acceptance.feature
- features/steps/shape-audit-generated-driver-fixtures__steps.js
- features/steps/shape-audit-generated-driver-fixtures__driver/session_test.go.txt

Report whether generated drivers reach the intended failure on the untouched application tree. This release adds evidence only; it does not change prompts, the replay gate, readiness, approval or Build behavior.

## Decisions
- Reuse Shaping's existing run on the untouched tree (no second full pass); run the audit with no model calls. Observe fresh readiness, including the overlapped route; do not rerun cached observations (evidence: shape/readiness_overlap.go; go.mod) (source: request)
- A driver is accepted only if setup and cleanup passed and the intended assertion failed for the intended reason. Judge this using the Cucumber Messages report rather than the command exit or the first failure alone (evidence: .kogen/project.yaml; shape/preparation.go) (source: request)
- Shaper choice for declaring intent independently of the failure: a `# baseline-red: <reason>` comment immediately above the intended Gherkin outcome step, using the existing formatter's comments and step locations. This is audit evidence, not required for readiness (evidence: .kogen/project.yaml) (source: request)
- Shaper choice for the local audit schema: `generated_driver_audit` on the existing evidence stream; the verdict codes distinguish `wrong_assertion_reason`, `setup_not_passed`, `cleanup_not_passed`, `intended_assertion_failed`, `expectation_missing` and `report_unavailable` (source: request)
- Shaper choice for the fixture report fields: `driver_caused_build_blocks` counts counterfactual refusals of known-broken drivers, `false_refusals` counts refusals of known-good drivers, and `added_check_ns` is measured elapsed audit time in nanoseconds, summed for the fixtures. These are not measurements of actual Build stops (source: request)
- The acceptance step creates three tiny drivers and their run output in a temporary directory. Do not look for or require any saved archive or any pre-existing driver files (source: request)
- Ship in report-only mode; enforcement is a separate decision after the proof (source: request)

## Audit contract

Consume the completed `KOGEN_ACCEPTANCE_REPORT` from the existing readiness invocation before it disappears. Preserve the configured command, its status and report for existing accounting; do not run it again. Scope any temporary copy to that observation and discard it after checking.

Use the single declared nonempty reason and match the intended step by Messages identity, not stdout. Require `FAILED` on that step and exact equality of the first exception message line to the declared reason. Check all pre-assertion steps and applicable setup hooks passed, and that cleanup hooks passed even when the assertion failed as intended. A skipped tail does not prove cleanup. Do not accept missing, ambiguous or incomplete evidence. Never infer intent for undeclared scenarios. When known, a setup failure takes precedence over cleanup failure, then assertion mismatch.

For each consumed fresh observation append `generated_driver_audit` to `.kogen/local/shaping/<slug>/events.ndjson`. Include `mode: "report-only"`, ordered `scenarios` (objects with `scenario`, `line`, `result`, `reason`), and nonnegative integer `added_check_ns` from monotonic elapsed local reading and classification time, excluding acceptance execution. `result` is `accepted` for the intended failure, `rejected` for a classified setup, cleanup or assertion failure, or `unclassified` if the intended reason or observation is not available. With no usable run report emit `status: "report_unavailable"` and an empty scenarios array; otherwise emit `status: "complete"`. Do not log raw exceptions or report bodies. This evidence never changes the existing gate result or receipt.

The protected fixture step builds a Go harness around actual Shape readiness without a provider client. It uses Git, the Go toolchain in `go.mod` and configured Node and Cucumber. It verifies each fixture's generated Messages against its independent ground truth, the readiness receipt and accounted-red outcome, and one acceptance run per fixture. Attach computed counts and summed timing as JSON in the acceptance report, including `acceptance_runs` and `provider_calls`.

## Source comparison
- Addressed: the request opening and item 1 map to Decisions and Audit contract: inspect the one existing untouched-tree run with no model and require setup, cleanup and exact intended assertion evidence.
- Addressed: items 2–3 map to the scenario's locally generated Billing-style wrong assertion, Export-style cleanup error and known-good intended red, and to the attached fixture counts and timing in Audit contract.
- Addressed: item 4 and Out of scope map to the report-only decision and existing outcomes checked by the scenario. Enforcement, prompt changes and replay-gate changes are omitted by request. The synthetic cases do not require the saved failure-climb-20261123 drivers and do not establish any historical regression claim.

## Tests
- Setup and cleanup must pass and the intended assertion must fail for the declared reason: focused verdict tests over Messages results for wrong reason, failed setup, failed cleanup, intended red and insufficient evidence (unit)
- Fresh readiness audits the existing execution without changing readiness or calling a model: Catch two broken drivers without refusing a good driver (integration)
- Fixture report counts counterfactual driver-caused Build blocks and false refusals and sums audit time: Catch two broken drivers without refusing a good driver (scenario)
- none: audit consumes one local run report and does no data-store or external-service work per record

## Feasibility
- Pinned verification readiness removes the NDJSON after accounting; the proof overlay retains it during the same invocation without a second run. The untouched fixture probe observed complete reports and accounted red for all three fixtures before any audit existed.
- The installed Cucumber formatter emitted `gherkinDocument.comments` with line numbers, case steps referring to pickle steps and hooks, and separate `testStepFinished.testStepResult` values with `exception.message`; cleanup after assertion failure was emitted separately. Message identity reference: retrieved https://raw.githubusercontent.com/cucumber/messages/main/jsonschema/relations.md.
- evidence: {"id":"driver-observer","kind":"observer","inputs":[".kogen/intents/shape-audit-generated-driver-fixtures/acceptance.feature",".kogen/intents/shape-audit-generated-driver-fixtures/controls.json","shape/readiness_overlap.go"],"observers":["features/steps/shape-audit-generated-driver-fixtures__steps.js","features/steps/shape-audit-generated-driver-fixtures__driver/session_test.go.txt"],"checks":[{"name":"good","command":"\"$KOGEN_NODE\" features/steps/shape-audit-generated-driver-fixtures__steps.js good","exit":0,"output":"observer accepted fixture audit\n"},{"name":"bad","command":"\"$KOGEN_NODE\" features/steps/shape-audit-generated-driver-fixtures__steps.js bad","exit":1,"output":"observer rejected missed cleanup failure\n"}]}
