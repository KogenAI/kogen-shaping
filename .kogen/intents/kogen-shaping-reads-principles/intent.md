# Read Shape phase knowledge into model input

Slug: kogen-shaping-reads-principles
Model: not applicable — optional file-to-prompt wiring has no meaningful state machine
Acceptance:
- .kogen/intents/kogen-shaping-reads-principles/acceptance.feature
- features/steps/kogen-shaping-reads-principles__steps.js
- features/steps/kogen-shaping-reads-principles__driver/run.js
- features/steps/kogen-shaping-reads-principles__driver/observe_test.go.txt
- features/steps/kogen-shaping-reads-principles__driver/observe.js

Read `.kogen/local/knowledge/shape.md` from the target repository when preparing Shape's model input. Hand its full text to the Shape model together with the request, directly under a heading whose words name it as the knowledge for the Shape phase. Keep the request outside that section. When the file does not exist, carry no knowledge heading and let Shape run normally. Read no other file from `.kogen/local/knowledge/`.

The Factory lane writes one untracked file per phase before each attempt. For Shape, that file holds the constitution principles from Studio's Room, the roadmap, and the brand only when the item touches UI or copy; Shape decides what enters the plan. Shape gets no kogen-canon rules. Nothing tracked is added to any repository for this knowledge: consume the local file, without generating a tracked knowledge copy, adding a canon source, or changing the Factory writer. This is additive prompt wiring, not a replacement of the request, existing instructions, or the Studio rules integration.

## Decisions
- When `.kogen/local/knowledge/shape.md` exists in the target repository, hand its full text to the Shape model together with the request, directly under a heading naming knowledge for the Shape phase, with the request outside that section. (decision: D1, round 1) (evidence: shape/context.go) (source: request)
- When the file does not exist, the instructions carry no such heading and Shape runs. (decision: D2, round 1) (evidence: shape/context.go) (source: request)
- Shape reads no other file from `.kogen/local/knowledge/`. Shape gets no kogen-canon rules; the knowledge stays untracked and Shape decides what enters the plan. (decision: D3, round 1) (evidence: .gitignore; shape/context.go) (source: request)
- Exercise the real `Shape` entry point using the existing local scripted-provider and temporary-Git-repository fixtures, capturing the provider's decoded input rather than asserting private helper calls or requiring live provider access. (decision: D4, round 1) (evidence: shape/shape.go; shape/helper_test.go; shape/shape_test.go) (source: request)

## Source comparison
- Addressed: Background's Factory-owned untracked `.kogen/local/knowledge/shape.md`, constitution principles from Studio's Room, roadmap, UI/copy-conditional brand, Shape's planning discretion, no kogen-canon rules, and no tracked knowledge additions are preserved in the scope above and Decisions D1/D3. The Factory writer is not changed by this consumer request.
- Addressed: Build 1 and Acceptance 1 map to D1 and the exact scenario `Knowledge reaches the model`; the fixture's multiline Unicode text is compared in full along with the request received at the fake-provider boundary.
- Addressed: Build 2 and Acceptance 2 map to D2 and the exact scenario `No file means no heading`; acceptance observes both absence of a knowledge heading and successful Shape publication with no knowledge file.
- Addressed: Build 3 and Acceptance 3 map to D3 and the exact scenario `Only the Shape file is read`; `build.md` and `review.md` are present beside `shape.md`, with distinct texts excluded from provider input. Shape must not read other files from that directory, including reading them and then filtering their text from the prompt.
- Addressed: Acceptance 4 maps to D1 and the exact scenario `The heading names the phase`; it observes a heading semantically naming knowledge, Shape, and phase, the full file directly below it, and the request outside its section. No exact heading wording is imposed.
- Addressed: The requested slug and four verbatim Scenario names appear in acceptance.feature; every binding uses the requested slug prefix and only this Intent's supplied step/helper artifacts. No requested behavior is omitted, conflicting, or superseded. The earlier proposal's extra prohibition on directory enumeration is removed: listing entries without reading other file bodies does not violate the request.

## Tests
- Deliver the full file and request to the Shape model: supplied `Knowledge reaches the model` fake-provider integration scenario through `Shape` (integration)
- Omit the heading and complete Shape without the file: supplied `No file means no heading` fake-provider integration scenario through `Shape` (integration)
- Exclude neighboring phase knowledge: supplied `Only the Shape file is read` integration scenario with all three local files (integration)
- Label and delimit the knowledge section: supplied `The heading names the phase` integration scenario observing the provider input (integration)

## Feasibility
- The first harness compilation in the probe's isolated HOME timed out while attempting uncached module downloads; this was an environment failure, not missing-feature red. Repeating the focused no-file fixture using the available local Go module/build caches and GOPROXY=off succeeded: Shape returned exit 0, no error, publication true, and an actual provider input array (probe: exit 0, 60.2 s). The helper itself inherits the execution environment and adds no cache-location contract or download mechanism.
- Final observer controls accepted the known-good section, contents, isolation and absence fixtures, and independently rejected truncated contents, missing request, each neighboring phase leak, an unwanted heading, wrong phase, intervening prose, and a request swallowed into the knowledge section (probes: exits 0 and 1, 0.2 s and 0.3 s). These controls qualify the observer, not the unimplemented feature.
- evidence: {"id":"knowledge-observer","kind":"observer","inputs":["features/steps/kogen-shaping-reads-principles__driver/observe.js"],"observers":["features/steps/kogen-shaping-reads-principles__driver/observe.js"],"checks":[{"name":"good","command":"node features/steps/kogen-shaping-reads-principles__driver/observe.js good","exit":0,"output":"accepted\n"},{"name":"bad","command":"node features/steps/kogen-shaping-reads-principles__driver/observe.js bad","exit":1,"output":"rejected\n"}]}
