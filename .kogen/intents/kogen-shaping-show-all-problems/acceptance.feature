Feature: kogen-shaping-show-all-problems: Report every readiness problem when approval refuses an Intent
  This feature checks that approval names the number of readiness problems and lists each one.

  Scenario: All problems listed
    Given kogen-shaping-show-all-problems: the approval journey is prepared
    When kogen-shaping-show-all-problems: approval is run on an Intent with 3 readiness problems
    Then kogen-shaping-show-all-problems: approval fails with intent/not_ready and publishes no approval marker
    And kogen-shaping-show-all-problems: the failure detail says 3 problems
    And kogen-shaping-show-all-problems: the failure lines list all 3 problems one per line in the order found

  Scenario: One problem unchanged
    Given kogen-shaping-show-all-problems: the approval journey is prepared
    When kogen-shaping-show-all-problems: approval is run on an Intent with 1 readiness problem
    Then kogen-shaping-show-all-problems: approval fails with intent/not_ready and publishes no approval marker
    And kogen-shaping-show-all-problems: the failure detail is that one problem unchanged
    And kogen-shaping-show-all-problems: the failure lines hold only that problem

  Scenario: Existing checks
    When kogen-shaping-show-all-problems: the existing project checks are considered
    Then kogen-shaping-show-all-problems: the format check passes
    And kogen-shaping-show-all-problems: the compile check passes
    And kogen-shaping-show-all-problems: the vet check passes
    And kogen-shaping-show-all-problems: the existing scenario-boundary test passes
