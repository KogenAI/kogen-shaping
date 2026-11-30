Feature: Revise Intents through Shape
  Use the same scenarios for component verification and for the release gate with the normal assembled CLI. The assembled run is required before retiring Refine.

  Scenario: Continue the saved conversation once after a complete answer
    Given revise-intents-through-shape: the Shape fixture is ready
    When revise-intents-through-shape: the user answers the two pending questions in separate invocations
    Then revise-intents-through-shape: the incomplete answer makes zero calls and the next request replays the transcript with one complete answer

  Scenario: Explain missing question custody before inference
    Given revise-intents-through-shape: the Shape fixture is ready
    When revise-intents-through-shape: the pending transcript is missing
    Then revise-intents-through-shape: Shape explains the custody fault without a model call

  Scenario: Revise and then replace an owned package in place
    Given revise-intents-through-shape: the Shape fixture is ready
    When revise-intents-through-shape: the user revises a ready package and then requests a complete replacement
    Then revise-intents-through-shape: only the requested owned files survive under the same slug and the old approval cannot authorize Build

  Scenario Outline: Refused revisions preserve the current package and approval
    Given revise-intents-through-shape: the Shape fixture is ready
    When revise-intents-through-shape: the user attempts a revision with <fault>
    Then revise-intents-through-shape: the revision is refused without changing the existing package or approval

    Examples:
      | fault                 |
      | a stale hash          |
      | unexpected change     |
      | a protected edit      |
      | a shared edit         |
      | failed readiness      |
      | a constraint refusal  |
      | interruption          |

  Scenario: Do not strand a stopped native Build
    Given revise-intents-through-shape: the Shape fixture is ready
    When revise-intents-through-shape: the user requests revision while a native Build has outstanding custody
    Then revise-intents-through-shape: Shape directs the user to existing Build recovery without changing custody

  Scenario: Remove the old assembled command only with the replacement
    Given revise-intents-through-shape: the Shape fixture is ready
    When revise-intents-through-shape: the user inspects the Shape help
    Then revise-intents-through-shape: Shape documents explicit revision and the assembled CLI has no separate Refine entry
