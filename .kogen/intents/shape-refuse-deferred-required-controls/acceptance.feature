Feature: Refuse deferred or incomplete required controls
  This feature reproduces the Studio r8 failure pattern using a disposable calculator project and a scripted provider. Only the provider is scripted; native Shape reviews the exact inputs and runs its real package gate.

  Scenario Outline: A required control set cannot be deferred
    When shape-refuse-deferred-required-controls: native Shape checks "deferred" controls under the "<authority>" contract
    Then shape-refuse-deferred-required-controls: the exact request and Intent reach contract agreement
    And shape-refuse-deferred-required-controls: the package is "not ready"
    And shape-refuse-deferred-required-controls: the refusal names "required executable controls"
    And shape-refuse-deferred-required-controls: the native "refused" record agrees with these finished control runs
      """
      []
      """
    Examples:
      | authority |
      | request   |
      | intent    |

  Scenario: A smaller set cannot stand in for a named required patch
    When shape-refuse-deferred-required-controls: native Shape checks "missing" controls under the "request" contract
    Then shape-refuse-deferred-required-controls: the exact request and Intent reach contract agreement
    And shape-refuse-deferred-required-controls: the package is "not ready"
    And shape-refuse-deferred-required-controls: the refusal names "always-odd"
    And shape-refuse-deferred-required-controls: the native "refused" record agrees with these finished control runs
      """
      []
      """

  Scenario: A named patch that passes its witness cannot qualify as a required wrong control
    When shape-refuse-deferred-required-controls: native Shape checks "ineffective" controls under the "request" contract
    Then shape-refuse-deferred-required-controls: the exact request and Intent reach contract agreement
    And shape-refuse-deferred-required-controls: the package is "not ready"
    And shape-refuse-deferred-required-controls: the refusal names "always-odd"
    And shape-refuse-deferred-required-controls: the native "refused" record agrees with these finished control runs
      """
      ["0 .kogen/intents/is-even/acceptance.feature", "1 .kogen/intents/is-even/acceptance.feature:5", "0 .kogen/intents/is-even/acceptance.feature:2"]
      """

  Scenario: A permitted deferral follows the existing acknowledgment route
    When shape-refuse-deferred-required-controls: native Shape checks "deferred" controls under the "permitted" contract
    Then shape-refuse-deferred-required-controls: the exact request and Intent reach contract agreement
    And shape-refuse-deferred-required-controls: the package is "ready"
    And shape-refuse-deferred-required-controls: the native "deferred" record agrees with these finished control runs
      """
      []
      """
    And shape-refuse-deferred-required-controls: the deferral retains "reference exceeds the shaping budget"

  Scenario: Preflighted required patches follow normal qualification
    When shape-refuse-deferred-required-controls: native Shape checks "complete" controls under the "request" contract
    Then shape-refuse-deferred-required-controls: the exact request and Intent reach contract agreement
    And shape-refuse-deferred-required-controls: the package is "ready"
    And shape-refuse-deferred-required-controls: the native "clean" record agrees with these finished control runs
      """
      ["0 .kogen/intents/is-even/acceptance.feature", "1 .kogen/intents/is-even/acceptance.feature:5", "1 .kogen/intents/is-even/acceptance.feature:2"]
      """
    And shape-refuse-deferred-required-controls: each named wrong patch fails its declared assertion
      """
      [
        ["always-even", "Odd numbers", "Then is-even: it is not even", "Then is-even: it is not even"],
        ["always-odd", "Even numbers", "Then is-even: it is even", "Then is-even: it is even"]
      ]
      """
