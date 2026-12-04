Feature: Shape keeps the prepared static-check copy for the session and updates it by diff

  # Every scenario shapes a request through the real Shape entry point with a scripted shaper. The
  # configured setup is a stub that logs its working directory and sleeps, and its delay is the
  # stub delay; the configured check is a fake that passes. Round N is the Nth submission of a
  # session; a final acknowledgment of the unchanged last package follows the rounds.

  Scenario: The first round makes a fresh copy and runs setup
    When shape-static-prepared-copy-reused-by-diff: the project for diff is shaped
    Then shape-static-prepared-copy-reused-by-diff: the setup stub ran 1 before the checks of round 1
    And shape-static-prepared-copy-reused-by-diff: the static checks event 1 has a copy_ms of at least the stub delay
    And shape-static-prepared-copy-reused-by-diff: the progress shows the line "in a fresh copy:"

  Scenario: The second round updates the prepared copy by diff and does not run setup again
    When shape-static-prepared-copy-reused-by-diff: the project for diff is shaped
    Then shape-static-prepared-copy-reused-by-diff: the setup stub ran 1 before the checks of round 2
    And shape-static-prepared-copy-reused-by-diff: the static checks event 2 has a copy_ms below the stub delay
    And shape-static-prepared-copy-reused-by-diff: the progress has 1 lines containing "in a fresh copy:"
    And shape-static-prepared-copy-reused-by-diff: the progress shows the line "kogen: static checks: the prepared copy was updated by diff for 1 file"

  Scenario: A changed lockfile runs setup again and the progress says why
    When shape-static-prepared-copy-reused-by-diff: the project for lock is shaped
    Then shape-static-prepared-copy-reused-by-diff: the setup stub ran 2 before the checks of round 2
    And shape-static-prepared-copy-reused-by-diff: the progress shows the line "kogen: static checks: setup ran again because the lockfile digest changed"

  Scenario: The updated copy equals a fresh copy and a corrupted copy falls back to a fresh one
    When shape-static-prepared-copy-reused-by-diff: the project for equal is shaped
    Then shape-static-prepared-copy-reused-by-diff: in round 2 the copy of the check equals a fresh copy of the candidate tree
    And shape-static-prepared-copy-reused-by-diff: the progress shows the line "kogen: static checks: the prepared copy was updated by diff for"
    And shape-static-prepared-copy-reused-by-diff: the progress shows the line "kogen: static checks: the prepared copy could not be reused; using a fresh copy"
    And shape-static-prepared-copy-reused-by-diff: in round 3 the copy of the check equals a fresh copy of the candidate tree

  Scenario: The kept directory exists between rounds
    When shape-static-prepared-copy-reused-by-diff: the project for lifecycle is shaped
    Then shape-static-prepared-copy-reused-by-diff: when round 2 starts the directory of round 1 exists
    And shape-static-prepared-copy-reused-by-diff: when round 3 starts the directory of round 2 exists

  Scenario: The kept directory is gone after the session ends
    When shape-static-prepared-copy-reused-by-diff: the project for lifecycle is shaped
    Then shape-static-prepared-copy-reused-by-diff: after the session no static copy directory exists

  Scenario: The kept directory is gone after a session that errors
    When shape-static-prepared-copy-reused-by-diff: the project for lifecycle-error is shaped
    Then shape-static-prepared-copy-reused-by-diff: after the session no static copy directory exists

  Scenario: The kept directory is gone after a session that is cancelled
    When shape-static-prepared-copy-reused-by-diff: the project for lifecycle-cancel is shaped
    Then shape-static-prepared-copy-reused-by-diff: after the session no static copy directory exists
