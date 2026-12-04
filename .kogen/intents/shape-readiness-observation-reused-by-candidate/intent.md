# Reuse a readiness observation by candidate

Slug: shape-readiness-observation-reused-by-candidate
Model: not applicable — the change keeps one in-memory lookup table inside a single Shape session, with no durable state
Acceptance:
- .kogen/intents/shape-readiness-observation-reused-by-candidate/acceptance.feature
- features/steps/shape-readiness-observation-reused-by-candidate__steps.js
- features/steps/shape-readiness-observation-reused-by-candidate__driver/harness_test.go.txt

Within one Shape session, a readiness observation that completed is reused when a later round returns to a candidate whose tree hash, base head, acceptance feature digests and toolchain identity (the go version and node version output) are identical to those of an earlier completed observation. Today certify (shape/readiness_overlap.go) skips readiness only when the in-session current observation is still current; a round that returns to an earlier candidate runs a full observation.

After each completed observation certify records, in memory for the session, the Ready result of the verify package and the retained observation path written by writeObservation under that key. On a lookup hit certify makes that Ready result and path the current observation through applyCertification, prints one progress line that names the earlier round and says the observation is reused, and does not call rd.Check; the observation file is not rewritten. The text and outcome of a reused observation are those the fresh observation gave: a red observation is refused with its findings and the same acknowledgment text and observations path, a green one is ready. A timed-out, unavailable, errored or partial observation is never recorded or reused. A changed tree, acceptance feature or toolchain misses and runs readiness again, including when the changed round directly follows the round whose observation is the current one: the existing skip for the still-current observation does not apply when the toolchain identity differs from the one that observation was recorded under. Nothing is written outside the session and nothing crosses sessions: no file, flag, setting or environment variable is added, and a new session starts with an empty table. Existing readiness refusals, acknowledgments and Failures handling are unchanged for a reused observation.

## Decisions
- The table is a field of the shaping session that certify reads and writes; it is never persisted and nothing is written for it under the checkout or .kogen/local. (decision: D1, round 1) (constraint: nothing is written outside the session; nothing crosses sessions) (evidence: shape/readiness_overlap.go; shape/shaping_fixture_test.go) (source: request)
- The key is the candidate tree hash, the base head, a digest of the acceptance feature files and the toolchain identity; the entry holds the Ready result and the observation path. A change of any one of the four is a miss. (decision: D2, round 1) (constraint: a key on the package hash alone is wrong) (evidence: shape/readiness_overlap.go) (source: request)
- The toolchain identity is the go version output and the node version output. The acceptance fixture changes the go version output by putting a stub go first on PATH, for the process and for the fixture session. (decision: D3, round 1) (evidence: shape/helper_test.go) (source: request)
- Only an observation for which rd.Check returned a Ready result and writeObservation succeeded is recorded; any error from rd.Check, including a timeout or an unavailable runner, records nothing. (decision: D4, round 1) (constraint: a timed-out, unavailable, errored or partial observation is never recorded or reused) (evidence: shape/readiness_overlap.go) (source: request)
- The reuse progress line is of the form "kogen: reusing the readiness observation of round N", with N the submission number of the round that recorded it; acceptance looks for a line that contains reus and round N. (decision: D5, round 1) (evidence: shape/readiness_overlap.go) (source: request)
- A timed-out observation and an unavailable one for package A are followed by A again, and each of those runs readiness again. Acceptance drives certify and applyCertification of a fixture shaping session with the existing fixture project, whose accept.sh counts its starts in the trace file (the readiness stub), through one overlay-only test file that never exists in the repository. Every completed observation in it is red, as in the existing fixture; a stub start in a round means that round ran readiness. The timed-out observation uses verify.ContractShapeAcceptanceDeadline to shorten the Shape acceptance deadline and a stub cp on PATH that sleeps past it; the unavailable one leaves no report. (decision: D6, round 1) (evidence: shape/readiness_repeat_test.go; shape/helper_test.go; shape/feasibility_fits_limit_test.go; features/steps/shape-static-checks-overlap-model-checks__driver/observe_test.go) (source: request)
- A changed go version output runs readiness again even when the previous round's observation is still the current one: on the unchanged tree certify's skip for a still-current observation returns without readiness for that round, so the Build makes that skip require an unchanged toolchain identity as well. (decision: D7, round 2) (constraint: each of a changed tree, feature or toolchain runs readiness again and prints no reuse line) (evidence: shape/readiness_overlap.go) (source: request)

## Source comparison
- Scenario 1 (return to an earlier candidate reuses it; stub ran twice; same text and path): addressed by acceptance scenario 1.
- Scenario 2 (changed source byte, feature file or go version output misses): addressed by acceptance scenario 2, three cases; the go version case needs D7.
- Scenario 3 (a timed-out and an unavailable observation of A are followed by A again): addressed by acceptance scenario 3.
- Scenario 4 (a red observation is refused with findings; holds on the unchanged tree): addressed by acceptance scenario 4.
- Scenario 5 (a reused red stays refused): addressed by acceptance scenario 5.
- Scenario 6 (nothing written outside the session, nothing crosses sessions): addressed by acceptance scenario 6.
- Collection scaling: not applicable, one observation per round and no operation over a growing collection of records.
- The independent item shape-kept-repeat-skipped-when-observation-proven-identical is not touched.

## Tests
- A return to an earlier identical candidate reuses its observation and does not call readiness: TestCertifyReusesObservationOfEarlierCandidate (integration)
- A changed tree, feature digest or toolchain output, and a timed-out or unavailable observation, are misses: TestCertifyObservationReuseMisses (integration)
- A reused red observation is refused with the same acknowledgment and no observation file is written: TestCertifyReusedRedStaysRefused (integration)
- The five behaviors and the cross-session boundary through certify of a fixture session: the scenarios of acceptance.feature (scenario)

## Feasibility
- none
