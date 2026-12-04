Feature: Audit generated drivers without enforcing a gate
  This feature proves the report on local synthetic examples, not on saved Billing or Export drivers.

  Scenario: Catch two broken drivers without refusing a good driver
    Then shape-audit-generated-driver-fixtures: the local driver audit matches the fixture proof
      """
      {
        "scenarios": [
          {"scenario":"Billing-style seed error", "line":2, "result":"rejected", "reason":"wrong_assertion_reason"},
          {"scenario":"Export-style cleanup error", "line":2, "result":"rejected", "reason":"cleanup_not_passed"},
          {"scenario":"Intended missing result", "line":2, "result":"accepted", "reason":"intended_assertion_failed"}
        ],
        "summary": {"driver_caused_build_blocks":2, "false_refusals":0, "acceptance_runs":3, "provider_calls":0}
      }
      """
