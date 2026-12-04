Feature: A readiness observation is reused for an identical candidate in the same Shape session

  # Every scenario observes certify of a fixture shaping session, round by round. Round N is the Nth
  # certification of the flat sequence of the scenario. The readiness stub is the fixture acceptance
  # runner, which counts its starts. Package A is the fixture package; package B differs from it in
  # the steps file.

  Scenario: Returning to an earlier candidate reuses its observation
    When shape-readiness-observation-reused-by-candidate: the project for return is observed
    Then shape-readiness-observation-reused-by-candidate: round 3 printed a line reusing the observation of round 1
    And shape-readiness-observation-reused-by-candidate: the readiness stub ran 2 times in total
    And shape-readiness-observation-reused-by-candidate: the readiness stub did not run in round 3
    And shape-readiness-observation-reused-by-candidate: round 3 gave the same acknowledgment text and observations path as round 1

  Scenario: A changed source byte misses
    When shape-readiness-observation-reused-by-candidate: the project for miss-source is observed
    Then shape-readiness-observation-reused-by-candidate: round 2 printed no reuse line
    And shape-readiness-observation-reused-by-candidate: the readiness stub ran in round 2
    And shape-readiness-observation-reused-by-candidate: the readiness stub ran 2 times in total

  Scenario: A changed acceptance feature file misses
    When shape-readiness-observation-reused-by-candidate: the project for miss-feature is observed
    Then shape-readiness-observation-reused-by-candidate: round 2 printed no reuse line
    And shape-readiness-observation-reused-by-candidate: the readiness stub ran in round 2
    And shape-readiness-observation-reused-by-candidate: the readiness stub ran 2 times in total

  Scenario: A changed go version output misses
    When shape-readiness-observation-reused-by-candidate: the project for miss-toolchain is observed
    Then shape-readiness-observation-reused-by-candidate: round 2 printed no reuse line
    And shape-readiness-observation-reused-by-candidate: the readiness stub ran in round 2
    And shape-readiness-observation-reused-by-candidate: the readiness stub ran 2 times in total

  Scenario: A timed-out and an unavailable observation of the same package are not reused
    When shape-readiness-observation-reused-by-candidate: the project for incomplete is observed
    Then shape-readiness-observation-reused-by-candidate: round 1 ended with an acceptance timeout
    And shape-readiness-observation-reused-by-candidate: round 2 ended without a completed observation
    And shape-readiness-observation-reused-by-candidate: round 2 printed no reuse line
    And shape-readiness-observation-reused-by-candidate: the readiness stub ran in round 2
    And shape-readiness-observation-reused-by-candidate: the readiness stub ran in round 3
    And shape-readiness-observation-reused-by-candidate: round 3 printed no reuse line

  Scenario: A red observation is refused with its findings
    When shape-readiness-observation-reused-by-candidate: the project for red-once is observed
    Then shape-readiness-observation-reused-by-candidate: round 1 was refused with the findings of its observation
    And shape-readiness-observation-reused-by-candidate: round 1 gave no ready acknowledgment

  Scenario: A reused red stays refused
    When shape-readiness-observation-reused-by-candidate: the project for return is observed
    Then shape-readiness-observation-reused-by-candidate: round 3 printed a line reusing the observation of round 1
    And shape-readiness-observation-reused-by-candidate: the readiness stub ran 2 times in total
    And shape-readiness-observation-reused-by-candidate: round 3 was refused with the findings of its observation
    And shape-readiness-observation-reused-by-candidate: round 3 gave the same acknowledgment text and observations path as round 1
    And shape-readiness-observation-reused-by-candidate: round 3 gave no ready acknowledgment

  Scenario: Nothing is written outside the session and nothing crosses sessions
    When shape-readiness-observation-reused-by-candidate: the project for sessions is observed
    Then shape-readiness-observation-reused-by-candidate: round 3 printed a line reusing the observation of round 1
    And shape-readiness-observation-reused-by-candidate: round 3 wrote no file
    And shape-readiness-observation-reused-by-candidate: there are 2 observation files in total before round 4
    And shape-readiness-observation-reused-by-candidate: round 4 printed no reuse line
    And shape-readiness-observation-reused-by-candidate: the readiness stub ran 3 times in total
    And shape-readiness-observation-reused-by-candidate: round 4 wrote only observation files
