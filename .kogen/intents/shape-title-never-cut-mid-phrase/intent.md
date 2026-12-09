# Send a bad title back to the planner uncut

Slug: shape-title-never-cut-mid-phrase
Model: not applicable — a title check on one submission, no state beyond the existing retry count
Acceptance:
- .kogen/intents/shape-title-never-cut-mid-phrase/acceptance.feature
- features/steps/shape-title-never-cut-mid-phrase__steps.js
- features/steps/shape-title-never-cut-mid-phrase__driver/run.js
- features/steps/shape-title-never-cut-mid-phrase__driver/observe_test.go.txt

Commit subjects come from the Intent title, and Shape used to cut a title longer than 50 characters after the last whole word that fits, which left endings such as "the". Shape no longer cuts a title. A submitted title is accepted only when it is at most 50 characters and its last word is not an article, a preposition or a conjunction; any other title goes back to the planner as a repairable problem that asks for a complete imperative phrase of at most 50 characters, through the path other invalid submissions already use. The shaper prompt states the same two conditions. The retry count, every other field of a submission and titles already stored are unchanged.

## Decisions
- A submitted title is accepted only when it is at most 50 characters and its last word is not an article, a preposition or a conjunction (the, a, an, of, in, on, to, for, with, and, or, but). (constraint: a title that fails either condition is never accepted and never altered) (evidence: shape/shape.go; shape/prompts/shaper.md) (source: request)
- The `shortenTitle` cut, its call block in the submit path that records `title_shortened` and prints the shortened-title progress line and note, and the helper `titleOnlyLint` that only guarded that block are deleted, with no fallback to a cut. (constraint: submissionRetryLimit stays 3) (evidence: shape/shape.go; shape/shape_test.go; shape/submission_retry_test.go) (source: request)
- A refused title is returned through the existing invalid-submission refusal (`sh.refused("intent", …)` and the "invalid submission:" reply) before the Intent is checked, with a line that begins `title:`, names the 50-character limit and asks for a complete imperative phrase of at most 50 characters; the dangling-ending line also names the ending word. (evidence: shape/shape.go) (source: request)
- The ending words are one fixed list in shape/shape.go: the request's examples (the, a, an, of, in, on, to, for, with, and, or, but) plus at, by, from, into, about, as, over, under, between, through, without, within, against, nor, so, yet, if, while, because; the last word is compared in lower case after trailing punctuation is removed. (evidence: shape/shape.go) (assumption: the user confirms the words beyond the request's examples are acceptable endings to refuse) (source: request)
- The tests tied only to the cut are removed: `TestShortenTitle` and `TestShapeShortensATooLongTitleAtOnce` in shape/shape_test.go and `TestRetryTotalCapPreservesTitleFallback` in shape/submission_retry_test.go; a unit test of the two title conditions replaces them. (evidence: shape/shape_test.go; shape/submission_retry_test.go) (source: request)
- Line 64 of shape/prompts/shaper.md states the same two conditions, and the policy goldens under shape/testdata that record the prompt bytes are regenerated for this deliberate prompt change. (evidence: shape/prompts/shaper.md; README.md) (source: request)
- Acceptance replays recorded planner replies through Shape's own scripted provider with a supplied Go observer, as no live model call or network is allowed; one observation run covers all three scenarios. (evidence: shape/helper_test.go; features/steps/fix-held-kogen-shaping-d4e7a6d__steps.js; features/steps/fix-held-kogen-shaping-d4e7a6d__driver/run.js) (source: request)
- A submitted title is accepted only when it is at most 50 characters and its last word is not an article, a preposition or a conjunction. (decision: D1, round 1) (constraint: a title that fails either condition is never accepted and never altered) (evidence: shape/shape.go; shape/prompts/shaper.md) (source: request)
- The shortenTitle cut, its call block and titleOnlyLint are deleted, with no fallback to a cut. (decision: D2, round 1) (constraint: submissionRetryLimit stays 3) (evidence: shape/shape.go; shape/shape_test.go; shape/submission_retry_test.go) (source: request)
- A refused title is returned through the existing invalid-submission refusal before the Intent is checked. (decision: D3, round 1) (evidence: shape/shape.go) (source: request)
- The ending words are one fixed list: the request's examples plus at, by, from, into, about, as, over, under, between, through, without, within, against, nor, so, yet, if, while, because. (decision: D4, round 1) (evidence: shape/shape.go) (assumption: the user confirms the words beyond the request's examples are acceptable endings to refuse) (source: request)
- Tests tied only to the cut are removed and a unit test of the two title conditions replaces them. (decision: D5, round 1) (evidence: shape/shape_test.go; shape/submission_retry_test.go) (source: request)
- Line 64 of shape/prompts/shaper.md states the same two conditions and the policy goldens are regenerated. (decision: D6, round 1) (evidence: shape/prompts/shaper.md; README.md) (source: request)
- Acceptance replays recorded planner replies through Shape's scripted provider with a supplied Go observer. (decision: D7, round 1) (evidence: shape/helper_test.go; features/steps/fix-held-kogen-shaping-d4e7a6d__steps.js; features/steps/fix-held-kogen-shaping-d4e7a6d__driver/run.js) (source: request)

## Source comparison
- Addressed: "Long title" (80-character reply returned with the 50-character limit, never cut, repair stored), "Dangling ending" (the, of, and returned; "Explain the already-shaped Intent refusal" accepted unchanged) and "Repair succeeds" (shape completes, stored title exactly the valid one); scenario names are copied exactly.
- Addressed: build items 1 to 3 (cut deleted, two-condition rule, prompt line) are covered by the three scenarios and the prompt step.
- Omitted: the retry count, other submission fields and stored titles, which the request puts out of scope.
- Conflicting or superseded: the title-shortening behavior, its progress line, note and event, and its three tests are removed on purpose.

## Tests
- A title over 50 characters is returned to the planner, never cut, and the repaired title is stored: the scenarios "Long title" and "Repair succeeds" in acceptance.feature (scenario)
- A title ending in the, of or and is returned the same way and a noun ending is accepted unchanged: the scenario "Dangling ending" in acceptance.feature (scenario)
- The two title conditions at their boundaries, including exactly 50 characters accepted: add TestTitleProblems in shape/shape_test.go (unit)
- The retired cut: delete TestShortenTitle, TestShapeShortensATooLongTitleAtOnce and TestRetryTotalCapPreservesTitleFallback (regression)
- The prompt states both conditions: the "Dangling ending" scenario reads shape/prompts/shaper.md, and the policy goldens are regenerated (existing)

## Feasibility
- evidence: {"id":"title-replay-observer","kind":"observer","inputs":[".kogen/intents/shape-title-never-cut-mid-phrase/acceptance.feature",".kogen/intents/shape-title-never-cut-mid-phrase/controls.json","features/steps/shape-title-never-cut-mid-phrase__driver/observe_test.go.txt","features/steps/shape-title-never-cut-mid-phrase__driver/run.js"],"observers":["features/steps/shape-title-never-cut-mid-phrase__driver/run.js","features/steps/shape-title-never-cut-mid-phrase__driver/observe_test.go.txt"],"checks":[{"name":"good","command":"node features/steps/shape-title-never-cut-mid-phrase__driver/run.js good","exit":0,"output":"observer accepted the correct implementation\n"},{"name":"bad","command":"node features/steps/shape-title-never-cut-mid-phrase__driver/run.js bad","exit":1,"output":"observer rejected all five wrong implementations\n"}]}
