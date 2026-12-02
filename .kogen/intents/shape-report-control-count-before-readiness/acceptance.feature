Feature: Refuse an oversized Shape control set before readiness
  Studio Room source revision pins r1 submitted eight wrong implementations and one correct implementation on its third Shape submission. Static checks, decision checks, readiness and a repeated baseline observation preceded the deterministic 9-over-8 refusal. The terminal raw events SHA-256 was 4d014de10781be492fc32cd9f6f3603bb69e060d9954aa96b183345f8ed97ecc. Signed kogen-shaping main 19232b28 still reached the count check through wrongImplementationCheck after readiness and contract review. The scenarios exercise the same count on a local fixture, not a replay of private events.

  Scenario: Nine planned runs are refused without launching readiness or contract review
    When shape-report-control-count-before-readiness: Shape receives a valid manifest with 8 wrong implementations
    Then shape-report-control-count-before-readiness: the submission observations are:
      """
      {"wrong_in_manifest":8,"problems":["- run cap: this candidate needs 9 runs (the correct implementation and 8 wrong ones), above the cap of 8 runs per candidate; nothing was run. Supply at most 7 wrong implementations."],"readiness_launched":false,"contract_requested":false,"control_runs":0,"published":false}
      """

  Scenario: Eight planned runs still follow normal readiness
    When shape-report-control-count-before-readiness: Shape receives a valid manifest with 7 wrong implementations
    Then shape-report-control-count-before-readiness: the submission observations are:
      """
      {"wrong_in_manifest":7,"problems":[],"readiness_launched":true,"contract_requested":true,"control_runs":8,"published":true}
      """

  Scenario: An invalid manifest does not qualify for early count refusal
    When shape-report-control-count-before-readiness: Shape receives an invalid manifest with 8 wrong implementations
    Then shape-report-control-count-before-readiness: the submission observations are:
      """
      {"wrong_in_manifest":8,"problems":["- controls.json: wrong implementation \"add removed a\": step \"Then is-even: no such step\" is not a step of scenario \"Add keeps working\""],"readiness_launched":true,"contract_requested":true,"control_runs":0,"published":false}
      """
