Feature: Bind independent revision review to its original request
  This feature observes the public Shape revision reviewer packet, not custody prechecks.

  Scenario: Review the bound request rather than the correction
    When refine-reads-provenance-receipt: a valid source-bound current Shape revision reaches independent review
    Then refine-reads-provenance-receipt: the packet preserves the exact original request, earlier answers and diagnostic correction
      | request | "Add calc.is_even(n).\\n" |
      | answers | "Round 1:\\n1. What is the display limit?\\n   answer: 1: Preserve the current 400-byte limit." |
      | correction | "Clarify only the existing draft; preserve its executable contract." |
