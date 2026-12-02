Feature: Qualify a pair of wrong witnesses after the reference passes
  This feature compares the same correct/add removed/sub removed overlays without model calls. The full reference passes Add keeps working and Sub keeps working. Each wrong witness fails only its named strict-equality assertion, from the Intent step file. Compare its setup and test interval, checkout, writable temp, report, SQLite contents, socket and listening port. Compare observed total wall time, peak tree RSS and remaining host resources, not a fixed speedup ratio. Retain the existing run count and total deadline.

  Scenario: Compare the same independent pair
    When shape-qualify-parallel-wrong-controls: the controller runs the comparison fixture
    Then shape-qualify-parallel-wrong-controls: the measurements qualify the independent pair

  Scenario: A failed reference
    When shape-qualify-parallel-wrong-controls: the controller runs the red fixture
    Then shape-qualify-parallel-wrong-controls: only the failed reference started and settled

  Scenario: One wrong arm exceeds the deadline
    This fixture starts the slow add witness first and lets the sub witness finish. Keep both the sub assertion and an explicit missing result for add rather than crediting it with a failure. The reference and both wrong commands must be settled when the controller returns.
    When shape-qualify-parallel-wrong-controls: the controller runs the deadline fixture
    Then shape-qualify-parallel-wrong-controls: the completed peer and missing arm are accounted for and settled

  Scenario: A shared database and socket
    When shape-qualify-parallel-wrong-controls: the controller runs the shared fixture
    Then shape-qualify-parallel-wrong-controls: the shared fixture ran serially

  Scenario: An exhausted fixture resource
    When shape-qualify-parallel-wrong-controls: the controller runs the limited fixture
    Then shape-qualify-parallel-wrong-controls: the limited fixture ran serially
