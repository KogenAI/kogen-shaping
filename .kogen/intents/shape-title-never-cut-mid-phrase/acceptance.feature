Feature: A title over 50 characters goes back to the planner instead of being cut
  This feature replays recorded planner replies through Shape. A title that is too long or ends in an article, a preposition or a conjunction is returned to the planner as a repairable problem, never cut.

  Scenario: Long title
    Given shape-title-never-cut-mid-phrase: the supplied recorded-reply Shape observer is available
    When shape-title-never-cut-mid-phrase: the planner replies with an 80-character title and then a valid title
    Then shape-title-never-cut-mid-phrase: the planner is asked again with a problem naming the 50-character limit and asking for a complete imperative phrase
    And shape-title-never-cut-mid-phrase: no stored title is a cut of the long title

  Scenario: Dangling ending
    Given shape-title-never-cut-mid-phrase: the supplied recorded-reply Shape observer is available
    When shape-title-never-cut-mid-phrase: the planner replies with titles ending in "the", "of" and "and", each followed by a valid title
    Then shape-title-never-cut-mid-phrase: each of those titles is returned to the planner with the same problem
    And shape-title-never-cut-mid-phrase: the title "Explain the already-shaped Intent refusal" is accepted unchanged without any problem
    And shape-title-never-cut-mid-phrase: the planner prompt states the 50-character limit and the article, preposition and conjunction ending rule

  Scenario: Repair succeeds
    Given shape-title-never-cut-mid-phrase: the supplied recorded-reply Shape observer is available
    When shape-title-never-cut-mid-phrase: the planner answers the title problem with a valid title
    Then shape-title-never-cut-mid-phrase: the shape completes
    And shape-title-never-cut-mid-phrase: the stored title, which is the commit subject, is exactly "Add an is-even check"
