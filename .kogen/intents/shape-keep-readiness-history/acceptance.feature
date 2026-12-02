Feature: Keep readiness observations across Shape submissions
  This reproduces the same-run external Shape collision reported for Recovery Claim Scoped Shared Answer r2.
  Studio showed observations-0.txt change from 81169ac15d1a183180d247e06338bbcfdbab7cde5987a7a9e7b3dcd0c95dfd57 to c1521ff88b62214a0b0decde1444ef12002bbb9ee187340a519de385f51ed61e while refusal event 8d3b5a626c2e0bda397c34e3432f64430908ba8bf0a9983dcc421725ec82c87f survived.
  The existing local calculator fixture reproduces the collision without replaying private Studio evidence.

  Scenario: A correction keeps the refused candidate's evidence readable
    When shape-keep-readiness-history: one model-free external Shape run submits a refused candidate, a correction and its exact acknowledgment
    Then shape-keep-readiness-history: the observations for "Even numbers" and "Even integers" remain distinct and readable with no native requests
    And shape-keep-readiness-history: the gate uses and reuses the observation for "Even integers" when the correction is acknowledged
    And shape-keep-readiness-history: the original contract refusal still references the observation for "Even numbers"
