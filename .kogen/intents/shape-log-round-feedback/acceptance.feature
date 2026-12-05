Feature: External Shape round feedback in the progress log
  This feature lets a maintainer see why Shape needs another round without opening the shaper transcript.
  The progress header is kogen: round N feedback: <first line>.

  Scenario: A maintainer runs a Shape whose first submission is refused by a gate
    When shape-log-round-feedback: a maintainer runs the "short" external Shape session
    Then shape-log-round-feedback: each refusal is shown before the next round as "invalid submission:" with up to 5 more lines and at most 300 bytes per line

  Scenario: A maintainer runs a Shape whose feedback is longer than 6 lines
    When shape-log-round-feedback: a maintainer runs the "long" external Shape session
    Then shape-log-round-feedback: each refusal is shown before the next round as "invalid submission:" with up to 5 more lines and at most 300 bytes per line

  Scenario: A maintainer runs a Shape whose first submission is ready
    When shape-log-round-feedback: a maintainer runs the "ready" external Shape session
    Then shape-log-round-feedback: a ready first submission produces no round 1 feedback line
