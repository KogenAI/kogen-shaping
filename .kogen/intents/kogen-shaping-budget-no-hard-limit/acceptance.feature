Feature: Shape's time budget is a target, not a hard limit
  This feature checks real shapings run with a fake clock and a fake provider or a fake external session, with the budget used up, the clock past 120 minutes and KOGEN_SHAPE_BUDGET_MINUTES set in the session environment.

  Scenario: Past the target
    Given kogen-shaping-budget-no-hard-limit: shapings have run past their 15-minute budget and past 120 minutes with fake providers
    Then kogen-shaping-budget-no-hard-limit: the native shaping whose requests used up the 15-minute budget finishes with a passed Intent
    And kogen-shaping-budget-no-hard-limit: the external shaping whose first round used up the 15-minute budget finishes with a passed Intent

  Scenario: Repeated failure after the target
    Given kogen-shaping-budget-no-hard-limit: shapings have run past their 15-minute budget and past 120 minutes with fake providers
    Then kogen-shaping-budget-no-hard-limit: the shaping that keeps returning the same failing draft after the budget is used up stops after 3 provider requests with exit code 1
    And kogen-shaping-budget-no-hard-limit: that stop names the repeated failure "bad.go: shaping may write only files under .kogen/intents/is-even/ and step files under features/steps/"
    And kogen-shaping-budget-no-hard-limit: that stop does not say the budget was used

  Scenario: Any budget accepted
    Given kogen-shaping-budget-no-hard-limit: shapings have run past their 15-minute budget and past 120 minutes with fake providers
    Then kogen-shaping-budget-no-hard-limit: with the budget variable "2" Shape runs without refusal and its time line says "of the 2-minute shaping budget"
    And kogen-shaping-budget-no-hard-limit: with the budget variable "90" Shape runs without refusal and its time line says "of the 90-minute shaping budget"
    And kogen-shaping-budget-no-hard-limit: with the budget variable "2" the output does not say "from 5 to 45"
    And kogen-shaping-budget-no-hard-limit: with the budget variable "90" the output does not say "from 5 to 45"
    And kogen-shaping-budget-no-hard-limit: with the budget variable "0" Shape is refused with exit code 3 and class environment before any provider request
    And kogen-shaping-budget-no-hard-limit: with the budget variable "abc" Shape is refused with exit code 3 and class environment before any provider request

  Scenario: Wall clock ignored
    Given kogen-shaping-budget-no-hard-limit: shapings have run past their 15-minute budget and past 120 minutes with fake providers
    Then kogen-shaping-budget-no-hard-limit: the native shaping whose clock ran 130 minutes by its second request finishes with a passed Intent
    And kogen-shaping-budget-no-hard-limit: that shaping does not say a wall-clock ceiling was reached
