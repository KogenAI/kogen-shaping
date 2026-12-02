# Record native shaping inputs at dispatch

Slug: shape-context-inputs-local-receipt
Model: not applicable — the receipt observes existing assembly and dispatch without changing their states.
Acceptance:
- .kogen/intents/shape-context-inputs-local-receipt/acceptance.feature
- features/steps/shape-context-inputs-local-receipt__steps.js
- features/steps/shape-context-inputs-local-receipt__driver/observe.js
- features/steps/shape-context-inputs-local-receipt__driver/capture_test.go.txt

In kogen-shaping, retain one receipt when a native Shape or Refine invocation first hands its assembled main request to the provider transport. Use the run's events.ndjson, conversation identity and existing assembly, not a second selection pass. This describes what was supplied, not successful inference, later tool reads or model attention. Keep prompts, delivery, protection, continuation and publication behavior unchanged.

### Producer contract

Append `{event:"context_inputs",kind,invocation_id,input_manifest}`. `kind` is `shape` or `refine`; the invocation ID equals the first main request's prompt_cache_key. Retries, later turns and checkers are not separate invocations. No event for a request stopped before dispatch. `input_manifest` is `{version:1,request,entries}`. Bind `request:{revision,sha256,disposition:"selected",reason:"included"}` to the exact effective request bytes (original pinned request on answer, correction on Refine). Bind any request revision supplied through the component's optional ShapeInput.RequestRevision, including on Revise. Retain the original revision with its original request on continuation. Absent revision is null, not an inferred Git revision.

Keep the held producer's closed entry shape `{kind,id,revision,sha256,disposition,reason,supplied_sha256}`. Unique entries sort by kind then id. Hash exact bytes with lowercase SHA-256. For repository documents, id hashes `repo:` plus relative path, revision is capture HEAD when available (not proof of committed content); for staged documents hash `evidence:` plus bundle-relative name and use the verified digest. Unknown revision or digest is null. Preserve opaque rule IDs and scalar revisions without copying arbitrary metadata.

Record metadata for the document bodies actually selected (README, bundled testing rules, Refine's frozen owned originals), actual rendered advisory rules (`rule`, digest of the JSON line without its delimiter), and bounded Refine lists (`summary`). Use `selected/included` for full input. Use `skipped/reference_only` for a staged file named with digest but not supplied as body; `skipped/not_available` for an unavailable pinned body, without hashing its placeholder. Identify Refine summaries by the existing producer fixture IDs. Do not change how Refine displays its lists. For `truncated/display_limit`, hash the full bracketed rendering and put the hash of the actual displayed rendering including the omission marker in `supplied_sha256`; otherwise that field is null. Do not count navigation, tools, proposals or static policy as pinned documents. On replay measure the pinned input actually reused, not a fresh read of today's README.

Maintain the local producer contract inventory and hand off the closed receipt format with the synthetic Shape and Refine events in receipt-fixture.json beside this Intent. The receipt fixture is output for consumers, not an alternate event source. Compare fresh actual events to captured wire input and that fixture, substituting only invocation identity and fixture checkout revision. No coordinated CLI, external executor or export changes or acceptance dependencies.

## Decisions
- Keep raw prompts, document bodies, credentials and local paths out of the receipt. (source: request)
- Record what the existing assembly supplied, not everything a file index or manifest could make retrievable. (evidence: shape/context.go; shape/evidence_manifest.go; shape/refine.go) (source: request)
- The acceptance test must run entirely inside kogen-shaping with its existing harness. Preserve the current assembly and delivery behavior. (source: request)

## Source comparison
- Addressed: request paragraphs 1–2 map to Producer contract, native dispatch and the closed fixture. This Intent replaces only the producer work in held shape-context-inputs-receipt r1 (queue bb6be664) under the same Issue; preserve that prior attempt and any reusable candidate evidence. Its model-free capture and candidate producer changes were adapted into this Intent's own harness and controls, not imported as approved or delivered code.
- Addressed: paragraph 3 maps to the two local wire comparisons: selected README and frozen original, skipped verified attachment, and truncated protection list. Shape supplies a request revision; the older/default Refine invocation supplies none. Both run with the existing scripted provider, without a live service.
- Superseded scope: paragraph 4 leaves the CLI --request-revision option and intent export projection to follow-on consumers. Deliberately omitted here are consumer implementation, consumer checkout and assembled CLI proof; neither is needed to qualify the producer. No conflicting product requirement identified.

## Tests
- Wire correspondence, request binding, dispositions, entry order and privacy: both scenarios run the existing model-free Shape and Shape-with-Revise harness with a protected test overlay (scenario)
- Revision custody and pinned originals across a question continuation: extend the native conversation identity tests in shape/conversation_test.go with captured-request and event comparisons (integration)
- Missing README, safe rule metadata and full versus displayed summaries at the existing boundary: adapt the held producer projection and list-boundary tests for the local shape package (unit)
- Existing caller and optional request revision: extend contract/api_test.go and contract/README.md without requiring a revision from older callers (integration)
- none: the projection uses in-memory values from assembly and appends one event at first dispatch; it needs no external service calls per entry.

## Feasibility
- Scratch inspection found the held producer delta against 15a626a and its two local capture cases. The native portion applies to this tree; both model-free captures ran, and the correct witness produced the retained synthetic fixture. Historical green is not current delivery proof. Use Git, Go 1.27.2 with pinned modules available, and the configured Node and Cucumber. An isolated empty module cache did not complete; using a populated module cache exercised the real fixtures. No provider protocol change.
- evidence: {"id":"wire-receipt","kind":"observer","inputs":[".kogen/intents/shape-context-inputs-local-receipt/receipt-fixture.json","features/steps/shape-context-inputs-local-receipt__driver/capture_test.go.txt"],"observers":["features/steps/shape-context-inputs-local-receipt__driver/observe.js"],"checks":[{"name":"good","command":"node features/steps/shape-context-inputs-local-receipt__driver/observe.js good","exit":0,"output":"receipt observer accepted both captures\n"},{"name":"bad","command":"node features/steps/shape-context-inputs-local-receipt__driver/observe.js bad","exit":1,"output":"receipt observer rejected wrong supplied digest\n"}]}
