Feature: Restore release shaping acceptance
  This feature checks both released undefined-step fixtures and the unchanged-refusal counterexample.

  Scenario: An assertion failure followed by an undefined step returns the not-ready refusal. Reproduce the case covered by `02-shaping.feature` at line 383 and correct the shaping behavior so it returns `intent/not_ready: the Intent is not ready to build`, rather than `intent/no_progress`, for this case. Outcome: the release acceptance scenario passes with the expected refusal, and an unchanged repeated refusal still returns `intent/no_progress`; this rejects implementations that globally replace no-progress refusals with not-ready refusals.
    Given release-acceptance-passes-shaping: the local scripted Shape observer is available
    When release-acceptance-passes-shaping: the release fixture and an unchanged contradictory decision are shaped
    Then release-acceptance-passes-shaping: the mixed fixture returns not ready with "acceptance.feature line 14: undefined step: When is-even: the caller doubles 4"
    Then release-acceptance-passes-shaping: approval of the mixed draft is refused with "acceptance.feature line 14: undefined step: When is-even: the caller doubles 4"
    Then release-acceptance-passes-shaping: the plain undefined fixture returns not ready with "acceptance.feature line 12: undefined step: When is-even: the caller doubles 4"
    Then release-acceptance-passes-shaping: approval of the plain draft is refused with "acceptance.feature line 12: undefined step: When is-even: the caller doubles 4"
    Then release-acceptance-passes-shaping: the unchanged contradictory decision returns no progress
