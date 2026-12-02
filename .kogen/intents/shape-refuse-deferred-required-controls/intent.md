# Refuse deferral of required Shape controls

Slug: shape-refuse-deferred-required-controls
Model: not applicable — an eligibility rule within the existing package check, with no new state or transitions
Acceptance:
- .kogen/intents/shape-refuse-deferred-required-controls/acceptance.feature
- features/steps/shape-refuse-deferred-required-controls__steps.js
- features/steps/shape-refuse-deferred-required-controls__driver/observe_test.go.txt

Before Shape can publish a ready package, enforce any explicit requirement in the exact request or the Intent under contract review to supply and preflight executable wrong-implementation controls for that package. A requirement from either source is binding: permission or silence in the other does not cancel it. Suggestions and product wording about a different package do not establish a requirement. Replace the unconditional deferral shortcut only where that requirement applies. A permitted deferral keeps its reason, zero runs and normal readiness path. A complete executable package still uses the existing qualification rules.

Use the existing native `Shape(ctx, session, ShapeInput)` contract review and wrong-implementation check on the exact candidate (`shape/helper_test.go`, `shape/contract.go`, `shape/controls.go`). Ground the obligation in exact source text, separately from counted product properties, including when the requirement names no individual controls. Malformed or ungrounded obligation data must not act as permission to defer. Do not add a model call, flag, or new ready-state authority. This change enforces obligations established against the exact inputs during native contract review, without changing general policy for unrelated incomplete reviews.

Refuse missing or deferred controls when required, and refuse a partial set even when a remaining control covers the same product property. Check completeness before running overlays when the named gap is already evident. Reject a listed required control that was not preflighted or did not fail its declared assertion under the existing witness rules. For an unnamed execution requirement, require a nonempty qualifying wrong set. Keep the existing overlay isolation, patch rules, run and time caps, assertion provenance, and correct-reference qualification. A planned or claimed run is not evidence of a witness failure.

Use the existing `contract_review` refusal path: name the required executable gate or the missing or unsuccessful controls in the submission diagnostic, wrong-implementation event, and retained refusal evidence. The `wrong_implementation_check` record retains the candidate package, result, problems, actual run count and available witnesses; deferral is not execution. Refusal leaves no ready marker or approval card; the native not-ready result is exit 1 (`intent/not_ready` on the exercised path). Acknowledging baseline red cannot override this refusal. Permitted deferral and successful execution proceed to native qualification, not approval.

Acceptance uses the maintained `newShpFx` model-free route, exact request and Intent, a reply through the native `submit_contract_review` tool, fresh Git fixtures, real overlay application and Cucumber. Go's test overlay compiles the observer into `./shape` with `go test -c -vet=off -overlay <mapping> -o <temp>/shape.test ./shape`. Run that binary once per case with `-test.run '^TestObserveRequiredShapeControls$' -test.count=1 -test.timeout=30s` from `shape/`. The helper writes actual outcomes to a per-run JSON observation file, whose absence fails regardless of process status. The shell runner records completed control Cucumber processes and their exits and feature selectors independently of native counts. The initially wrong calculator also exercises the existing readiness acknowledgment for qualifying packages. Use the configured setup and checks and installed local Git, Node and Go; no live provider.

## Decisions
- Refuse deferred or incomplete required execution inside the existing gate before issuing a ready Shape; preserve ready-state authority and exact acknowledgment for eligible packages. (evidence: shape/shape.go; shape/controls.go) (source: request)
- Use `required_controls` as the internal agreement field in `submit_contract_review`: entries carry `path`, exact `quote` and `names` (empty for an unnamed obligation); the source path is `<request>` or the candidate Intent path. An empty field array conveys no explicit obligation. This is a Shaper wire choice used to script the reviewer, not an asserted user-facing requirement. (evidence: shape/contract.go) (source: request)
- Keep the native run cap, overlay restrictions and witness semantics; compare completed process evidence independently of the event tally. (evidence: shape/controls.go; shape/helper_test.go) (source: request)

## Source comparison
Addressed: the Issue's Studio r8 report of a ready package with mandatory patches and preflight, a deferred reason, and zero runs is reproduced by both authority rows of “A required control set cannot be deferred.” The exact request and accepted Intent variants go through native Shape without replaying private Studio artifacts. Addressed: the missing and ineffective named-patch cases protect completeness and actual preflight; the permitted and complete cases preserve readiness and existing witness semantics. The refusal and execution paragraphs preserve the package gate, no-ready outcome and actual run evidence. Superseded: only the existing unconditional deferral shortcut where execution is explicitly required. Omitted: live Studio operation and unrelated workflows or review policies, which the request does not ask to change. No conflicting scope is adopted.

## Tests
- Required deferral cannot publish from either exact source: A required control set cannot be deferred (regression)
- A subset cannot replace a named required patch: A smaller set cannot stand in for a named required patch (integration)
- A listed patch must fail the intended assertion in a real run: A named patch that passes its witness cannot qualify as a required wrong control (integration)
- Permitted deferral retains its zero-run route: A permitted deferral follows the existing acknowledgment route (integration)
- Required executed controls retain native qualification: Preflighted required patches follow normal qualification (integration)

## Feasibility
- The Go fixture, Git patches and Cucumber produced clean qualification with three completed processes and a malformed-deferral refusal with zero. The same observer rejected loss of independent execution evidence despite a clean native record (good: exit 0; bad: exit 1).
- evidence: {"id":"native-controls-observer","kind":"observer","inputs":["shape/helper_test.go","shape/controls.go"],"observers":["features/steps/shape-refuse-deferred-required-controls__steps.js","features/steps/shape-refuse-deferred-required-controls__driver/observe_test.go.txt"],"checks":[{"name":"good","command":"node features/steps/shape-refuse-deferred-required-controls__steps.js good","exit":0,"output":"Observer accepted real qualification and refusal evidence.\n"},{"name":"bad","command":"node features/steps/shape-refuse-deferred-required-controls__steps.js bad","exit":1,"output":"Observer rejected a run count unsupported by execution evidence.\n"}]}
