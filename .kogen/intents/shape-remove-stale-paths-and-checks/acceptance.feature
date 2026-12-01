Feature: Shape directs Build to remove retired paths and checks only when a request retires them
  This feature runs Shape on a synthetic fixture and reads the instructions it sends to the Shaper and the contract review.

  Scenario: A replacement that retires an old path directs Build to remove it and its tied checks
    When shape-remove-stale-paths-and-checks: Shape processes "Replace the legacy export route with the new export command and retire the old route."
    Then shape-remove-stale-paths-and-checks: the shaper instructions state "name the existing retired route (function, command or file) and the existing test or configured command that covers it"
    Then shape-remove-stale-paths-and-checks: the shaper instructions state "remove the retired route and the in-scope tests or checks tied only to it, or to update the exact existing check that should cover the replacement"
    Then shape-remove-stale-paths-and-checks: the shaper instructions state "Keep no unrequested fallback to the retired route and add no second check for the same behavior and inputs."

  Scenario: Supported compatibility paths and distinct negative controls are kept
    When shape-remove-stale-paths-and-checks: Shape processes "Add a new import command and keep the existing import alias working."
    Then shape-remove-stale-paths-and-checks: the shaper instructions state "Keep a still-supported compatibility path, and keep a negative regression control that distinguishes a wrong result, together with their useful coverage."
    Then shape-remove-stale-paths-and-checks: the shaper instructions state "Two tests using similar code are not equivalent when their assertions exercise different supported behavior, and a check that only appears to be covered by a different command or selection stays."

  Scenario: A small additive request gets no cleanup machinery
    When shape-remove-stale-paths-and-checks: Shape processes "Add a Reset button to the settings page."
    Then shape-remove-stale-paths-and-checks: the shaper instructions state "An accurately identified existing configured check covers an obligation when it runs the exact requested behavior and selection; add a focused scenario only for a distinct uncovered obligation."
    Then shape-remove-stale-paths-and-checks: the shaper instructions state "A small additive or routine request that retires nothing gets no cleanup section, no additional checklist, no separate review call and no new universal acceptance gate, and its existing checks continue to apply."
    Then shape-remove-stale-paths-and-checks: the contract review instructions state "A distinct uncovered obligation, a kept compatibility path and a negative regression control that distinguishes a wrong result still need their own evidence."
