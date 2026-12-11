Feature: Deterministic intent scoring
  This feature scores an intent directory with plain code, without a model, and returns every miss in one pass.

  Scenario: A valid intent scores perfectly
    Given shaping-intent-score-script: the intent fixture "valid"
    When shaping-intent-score-script: the scorer runs on the fixture
    Then shaping-intent-score-script: the scorer exits with status 0
    And shaping-intent-score-script: the miss list is empty

  Scenario: Scoring needs no model
    Given shaping-intent-score-script: the intent fixture "valid"
    When shaping-intent-score-script: the scorer runs on the fixture
    Then shaping-intent-score-script: the scorer package imports no model or network package

  Scenario: Four defects are all returned in one pass
    Given shaping-intent-score-script: the intent fixture "four defects"
    When shaping-intent-score-script: the scorer runs on the fixture
    Then shaping-intent-score-script: the miss list holds 4 misses
    And shaping-intent-score-script: the scorer exits with status 1
    And shaping-intent-score-script: some miss mentions "R2"
    And shaping-intent-score-script: some miss mentions "storage"
    And shaping-intent-score-script: some miss mentions "appropriate"
    And shaping-intent-score-script: some miss mentions "src/missing.go"

  Scenario: Forbidding a configured check command is a contradiction
    Given shaping-intent-score-script: the intent fixture "forbidden check"
    When shaping-intent-score-script: the scorer runs on the fixture
    Then shaping-intent-score-script: the miss list holds 1 miss
    And shaping-intent-score-script: some miss mentions "go vet ./..."

  Scenario: Scenario citations, scope areas, sections, observability and timing instructions are checked
    Given shaping-intent-score-script: the intent fixture "remaining rules"
    When shaping-intent-score-script: the scorer runs on the fixture
    Then shaping-intent-score-script: the miss list holds 7 misses
    And shaping-intent-score-script: some miss mentions "Untagged"
    And shaping-intent-score-script: some miss mentions "src/hello.go"
    And shaping-intent-score-script: some miss mentions "networking"
    And shaping-intent-score-script: some miss mentions "someone should look"
    And shaping-intent-score-script: some miss mentions "The exit status is 0"
    And shaping-intent-score-script: some miss mentions "the tool is done"
    And shaping-intent-score-script: some miss mentions "duration of each run"

  Scenario: A declared model that type-checks scores perfectly
    Given shaping-intent-score-script: the intent fixture "valid with a model"
    When shaping-intent-score-script: the scorer runs on the fixture
    Then shaping-intent-score-script: the miss list is empty

  Scenario: A declared model that does not type-check is a miss
    Given shaping-intent-score-script: the intent fixture "broken model"
    When shaping-intent-score-script: the scorer runs on the fixture
    Then shaping-intent-score-script: the miss list holds 1 miss
    And shaping-intent-score-script: some miss mentions "model.qnt"
