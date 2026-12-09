Feature: The contract review result is reused when only a step file changes

  # Every scenario runs a whole native Shape session of the fixture project with a scripted
  # provider, one submission per round. Round N is the Nth submission. The contract review is the
  # request that offers submit_contract_review; the ones the provider received after the Nth shaper
  # request and before the next belong to round N. Each round is a fresh package of the fixture
  # session; the fixture acceptance runner is the readiness stub.

  Scenario: A maintainer submits a second round that changes only a step file
    When shape-contract-review-reused-on-step-edit: the session for step-edit is observed
    Then shape-contract-review-reused-on-step-edit: round 1 ran a contract review
    And shape-contract-review-reused-on-step-edit: round 2 gave fresh readiness observations
    And shape-contract-review-reused-on-step-edit: round 2 ran no contract review
    And shape-contract-review-reused-on-step-edit: the contract review ran 1 time in total

  Scenario: A maintainer submits a second round that changes the Intent text
    When shape-contract-review-reused-on-step-edit: the session for intent-edit is observed
    Then shape-contract-review-reused-on-step-edit: round 1 ran a contract review
    And shape-contract-review-reused-on-step-edit: round 2 gave fresh readiness observations
    And shape-contract-review-reused-on-step-edit: round 2 ran a contract review
    And shape-contract-review-reused-on-step-edit: the contract review ran 2 times in total

  Scenario: A maintainer submits a package identical to one the contract gate refused
    When shape-contract-review-reused-on-step-edit: the session for refused-identical is observed
    Then shape-contract-review-reused-on-step-edit: round 1 was refused by the contract check
    And shape-contract-review-reused-on-step-edit: round 2 was refused as identical to the package refused in round 1
    And shape-contract-review-reused-on-step-edit: round 2 ran no contract review
    And shape-contract-review-reused-on-step-edit: the contract review ran 1 time in total
