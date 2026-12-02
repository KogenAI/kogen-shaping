Feature: Identify the pinned inputs supplied to the native provider
  This producer fixture compares retained metadata with captured requests, not configured context.

  Scenario: A named pinned document was not supplied as body text
    Given shape-context-inputs-local-receipt: the model-free shape fixture has completed and captured its provider input
    Then shape-context-inputs-local-receipt: the retained shape receipt matches the wire including skipped with reason reference_only

  Scenario: The retained Refine receipt distinguishes truncated input from full originals
    Given shape-context-inputs-local-receipt: the model-free refine fixture has completed and captured its provider input
    Then shape-context-inputs-local-receipt: the retained refine receipt matches the wire including truncated with reason display_limit
