# Reuse the static-check copy by diff in Shape

Slug: shape-static-prepared-copy-reused-by-diff
Model: not applicable — the change keeps one directory per running session and compares it with a candidate tree, with no durable state
Acceptance:
- .kogen/intents/shape-static-prepared-copy-reused-by-diff/acceptance.feature
- features/steps/shape-static-prepared-copy-reused-by-diff__steps.js
- features/steps/shape-static-prepared-copy-reused-by-diff__driver/harness_test.go.txt

Within one Shape session the static-check copy is prepared once and kept. The first round that runs any static check makes the fresh copy (g.repo.Materialize, SeedIgnored, SeedBuild, rd.Setup) exactly as today. A later round reuses the kept directory only when the head is unchanged and the checks of the earlier rounds left it untouched outside ignored paths. It applies the added, changed, removed and mode-changed files of the diff between the earlier candidate tree and the new one, then verifies that the directory equals the new candidate tree (same file list, bytes and modes as a fresh Materialize). It runs rd.Setup again only when lockDigest of the new candidate differs from the digest at the last setup, for example when only go.sum or mix.lock changed in the next round. Any doubt (an unreadable path, a mode change that cannot be applied, a digest or tree mismatch, a changed head, a directory touched by a check outside ignored paths) falls back to a fresh copy and a fresh setup. Checks run unchanged on the exact candidate bytes.

The kept directory is removed when the Shape session ends, errors or is cancelled, as the fresh copy is removed today. A round that makes a fresh copy still removes the directory it replaces. approveStaticChecks keeps its own fresh copy per call and is unchanged. No flag, setting or environment variable is added.

Progress lines (exact text): a fresh copy keeps the existing line that contains "in a fresh copy:" and a round that reuses the directory does not print that line; a reusing round prints "kogen: static checks: the prepared copy was updated by diff for N file" followed by "s" when N is not 1 and "" otherwise (so "for 1 file", "for 2 files"); a reusing round whose lockDigest differs prints "kogen: static checks: setup ran again because the lockfile digest changed"; a fallback prints "kogen: static checks: the prepared copy could not be reused; using a fresh copy". The static_checks event copy_ms of a reusing round without setup is near 0.

## Decisions
- The kept directory, the digest at the last setup and the candidate tree it holds are fields of the Shape session handed to every round's static gate runner; Shape's end, error and cancellation release it, and nothing is persisted. (constraint: Approve passes no kept state and keeps its fresh copy and its defer RemoveAll) (evidence: shape/static.go; shape/shape.go) (source: request)
- After applying the diff the directory is verified against the candidate tree (file list, bytes, modes outside .git and ignored paths); a mismatch falls back to a fresh copy and fresh setup, which is the only repair. (decision: D2, round 1) (constraint: any doubt falls back; checks never run on a copy that did not verify) (evidence: shape/static.go) (source: request)
- Setup reruns only when lockDigest of the candidate differs from the digest at the last setup; the first round and every fallback run it. A change of go.sum and a change of mix.lock are both covered by lockDigest, and the acceptance exercises mix.lock. (decision: D3, round 1) (evidence: shape/static.go) (source: request)
- Acceptance drives the real Shape entry point with a scripted shaper, a configured setup stub that logs its working directory and sleeps 0.3 s, and one fake check through the existing fakeStaticChecks seam, in an overlay-only test file that never exists in the repository; the progress texts above are chosen by this Intent, not by the request. (decision: D4, round 1)  (evidence: shape/clock_bound_test.go; shape/helper_test.go; features/steps/shape-static-timeout-not-repeated-in-session__steps.js) (assumption: the exact progress wording above is acceptable to the user) (source: request)
- The kept static-check directory, digest at last setup and held candidate tree live on the Shape session, are released at session end, error or cancel, and nothing is persisted; Approve is unchanged. (decision: D1, round 1) (evidence: shape/static.go; shape/shape.go) (assumption: The harness was not compiled or run here: a scratch write hit the disk quota, so its Go compiles and the fixture seams are unverified. Controls are deferred.) (source: request)

## Source comparison
- Round 1 makes a fresh copy and runs setup, as now: addressed by scenarios 1 and 2.
- Round 2 uses the diff, copy_ms near 0, setup count unchanged: scenario 1.
- A lockfile change (go.sum or mix.lock) reruns setup and says so: scenario 2 exercises mix.lock; go.sum is covered by the same lockDigest.
- The updated copy equals a fresh Materialize, added, removed and mode-changed files, corrupted directory falls back with a progress line: scenario 3.
- The kept directory exists between rounds and is gone after the session ends, errors or is cancelled: scenarios 4 to 7.
- Approve out of scope and unchanged: not changed by any scenario.
- Collection scaling: not applicable, one copy per round of a fixed candidate; no operation over a growing record collection is added.

## Tests
- Round 2 reuses the copy by diff without setup: TestStaticPreparedCopyReusedByDiff in shape/static_prepared_copy_test.go (integration)
- A changed lockfile digest reruns setup: TestStaticPreparedCopyLockChangeRerunsSetup (integration)
- The updated copy equals a fresh Materialize and a corrupted copy falls back: TestStaticPreparedCopyEqualsFresh (integration)
- The kept directory exists between rounds and is removed on end, error and cancel: TestStaticPreparedCopyLifecycle (integration)
- The four behaviours through the real Shape entry point: the scenarios of acceptance.feature (scenario)

## Feasibility
- none
