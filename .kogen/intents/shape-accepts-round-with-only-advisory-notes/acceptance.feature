Feature: Shape accepts a round that carries only advisory notes
  This feature drives Shape's submission check with scripted rounds whose readiness shows red scenarios
  and whose contract check passes. A round whose only pending items are advisory notes is accepted as
  ready without an identical resubmit, and its reply still lists the notes. A red round with no notes
  keeps the identical-resubmit rule. The note used is the one Shape adds when it shortens a title longer
  than 50 characters.

  Scenario: A maintainer submits a package with red readiness scenarios, a passed contract check and only advisory notes, edited from the previous round
    Given shape-accepts-round-with-only-advisory-notes: the supplied scripted Shape observer is available
    When shape-accepts-round-with-only-advisory-notes: the scripted shapings run
    Then shape-accepts-round-with-only-advisory-notes: the "notes" case round 2 is accepted as ready

  Scenario: A maintainer submits a package with red readiness scenarios and no notes, edited from the previous round
    Given shape-accepts-round-with-only-advisory-notes: the supplied scripted Shape observer is available
    When shape-accepts-round-with-only-advisory-notes: the scripted shapings run
    Then shape-accepts-round-with-only-advisory-notes: the "plain" case round 2 is not accepted and returns the readiness observations
    And shape-accepts-round-with-only-advisory-notes: the "plain" case round 3 is accepted as ready

  Scenario: A maintainer reads the reply to a round that was accepted with only advisory notes
    Given shape-accepts-round-with-only-advisory-notes: the supplied scripted Shape observer is available
    When shape-accepts-round-with-only-advisory-notes: the scripted shapings run
    Then shape-accepts-round-with-only-advisory-notes: the "notes" case round 2 reply starts with
      """
      note:
      the title was shortened to 50 characters: Add an is-even check for integers and also reject; keep this title in later submissions
      accepted: the Intent is ready
      """
