Feature: Preserve explicit acceptance boundaries through approval
  Scenario: A grouped draft cannot satisfy four required cases
    Given shape-preserve-explicit-scenario-boundaries: the native journey "grouped" has run
    Then shape-preserve-explicit-scenario-boundaries: the complete journey observation is
      """
      {
        "shape": {"exit": 1, "error": "intent/not_ready"}, "shapePass": false, "sourceReceipt": false,
        "draftIsGrouped": true,
        "latchProblem": "Explicit acceptance scenario count: request requires at least 4 independent declarations; acceptance.feature declares 3.",
        "latchProblems": [
          "Explicit acceptance scenario count: request requires at least 4 independent declarations; acceptance.feature declares 3.",
          "Explicit acceptance scenario boundary: \"Exact link and evidence\" needs its own declaration in acceptance.feature (found 0 exact matches).",
          "Explicit acceptance scenario boundary: \"Product isolation\" needs its own declaration in acceptance.feature (found 0 exact matches)."
        ],
        "card": {"exit": 1, "error": "intent/not_ready"}, "cardMarker": "absent", "offeredHash": false, "labels": [],
        "cardProblem": "Explicit acceptance scenario count: request requires at least 4 independent declarations; acceptance.feature declares 3.",
        "hash": {"exit": 1, "error": "intent/not_ready"}, "hashMarker": "absent",
        "hashProblem": "Explicit acceptance scenario count: request requires at least 4 independent declarations; acceptance.feature declares 3."
      }
      """

  Scenario: Four independent corrected cases pass and can be approved
    Given shape-preserve-explicit-scenario-boundaries: the native journey "corrected" has run
    Then shape-preserve-explicit-scenario-boundaries: the complete journey observation is
      """
      {
        "shape": {"exit": 0, "error": ""}, "shapePass": true, "sourceReceipt": true,
        "draftIsGrouped": false, "finalSplit": true, "sawRed": false, "reviewReuses": 0,
        "groupFeedback": [
          "Explicit acceptance scenario count: request requires at least 4 independent declarations; acceptance.feature declares 3.",
          "Explicit acceptance scenario boundary: \"Exact link and evidence\" needs its own declaration in acceptance.feature (found 0 exact matches).",
          "Explicit acceptance scenario boundary: \"Product isolation\" needs its own declaration in acceptance.feature (found 0 exact matches)."
        ],
        "refusals": [{"attempt": 1, "problems": [
          "Explicit acceptance scenario count: request requires at least 4 independent declarations; acceptance.feature declares 3.",
          "Explicit acceptance scenario boundary: \"Exact link and evidence\" needs its own declaration in acceptance.feature (found 0 exact matches).",
          "Explicit acceptance scenario boundary: \"Product isolation\" needs its own declaration in acceptance.feature (found 0 exact matches)."
        ]}],
        "card": {"exit": 5, "error": ""}, "cardMarker": "absent", "offeredHash": true,
        "labels": ["Release handoff (passes now)", "Accepted version (passes now)", "Exact link and evidence (passes now)", "Product isolation (passes now)"],
        "hash": {"exit": 0, "error": ""}, "hashMarker": "exact hash"
      }
      """

  Scenario: An extra declaration does not replace a named boundary
    Given shape-preserve-explicit-scenario-boundaries: the native journey "named" has run
    Then shape-preserve-explicit-scenario-boundaries: the complete journey observation is
      """
      {
        "shape": {"exit": 1, "error": "intent/not_ready"}, "shapePass": false, "sourceReceipt": false,
        "draftIsGrouped": false,
        "latchProblem": "Explicit acceptance scenario boundary: \"Exact link and evidence\" needs its own declaration in acceptance.feature (found 0 exact matches).",
        "latchProblems": [
          "Explicit acceptance scenario boundary: \"Exact link and evidence\" needs its own declaration in acceptance.feature (found 0 exact matches).",
          "Explicit acceptance scenario boundary: \"Product isolation\" needs its own declaration in acceptance.feature (found 0 exact matches)."
        ],
        "card": {"exit": 1, "error": "intent/not_ready"}, "cardMarker": "absent", "offeredHash": false, "labels": [],
        "cardProblem": "Explicit acceptance scenario boundary: \"Exact link and evidence\" needs its own declaration in acceptance.feature (found 0 exact matches).",
        "hash": {"exit": 1, "error": "intent/not_ready"}, "hashMarker": "absent",
        "hashProblem": "Explicit acceptance scenario boundary: \"Exact link and evidence\" needs its own declaration in acceptance.feature (found 0 exact matches)."
      }
      """

  Scenario: An outcome-only request may combine cases
    Given shape-preserve-explicit-scenario-boundaries: the native journey "outcomes" has run
    Then shape-preserve-explicit-scenario-boundaries: the complete journey observation is
      """
      {
        "shape": {"exit": 0, "error": ""}, "shapePass": true, "sourceReceipt": true,
        "draftIsGrouped": true,
        "card": {"exit": 5, "error": ""}, "cardMarker": "absent", "offeredHash": true,
        "labels": ["Release handoff (passes now)", "Accepted version (passes now)", "Exact link and evidence with product isolation (passes now)"],
        "hash": {"exit": 0, "error": ""}, "hashMarker": "exact hash"
      }
      """

  Scenario: Old readiness does not authorize a counted mismatch
    Given shape-preserve-explicit-scenario-boundaries: the native journey "legacy" has run
    Then shape-preserve-explicit-scenario-boundaries: the complete journey observation is
      """
      {
        "card": {"exit": 1, "error": "intent/not_ready"}, "cardMarker": "absent", "offeredHash": false, "labels": [],
        "cardProblem": "Explicit acceptance scenario count: request requires at least 4 independent declarations; acceptance.feature declares 3.",
        "hash": {"exit": 1, "error": "intent/not_ready"}, "hashMarker": "absent",
        "hashProblem": "Explicit acceptance scenario count: request requires at least 4 independent declarations; acceptance.feature declares 3."
      }
      """

  Scenario: An invalid retry cannot borrow checked observations
    Given shape-preserve-explicit-scenario-boundaries: the native journey "retry" has run
    Then shape-preserve-explicit-scenario-boundaries: the complete journey observation is
      """
      {
        "shape": {"exit": 0, "error": ""}, "shapePass": true, "sourceReceipt": true,
        "draftIsGrouped": false, "finalSplit": true, "sawRed": true, "reviewReuses": 1,
        "groupFeedback": [
          "Explicit acceptance scenario count: request requires at least 4 independent declarations; acceptance.feature declares 3.",
          "Explicit acceptance scenario boundary: \"Exact link and evidence\" needs its own declaration in acceptance.feature (found 0 exact matches).",
          "Explicit acceptance scenario boundary: \"Product isolation\" needs its own declaration in acceptance.feature (found 0 exact matches)."
        ],
        "refusals": [{"attempt": 2, "problems": [
          "Explicit acceptance scenario count: request requires at least 4 independent declarations; acceptance.feature declares 3.",
          "Explicit acceptance scenario boundary: \"Exact link and evidence\" needs its own declaration in acceptance.feature (found 0 exact matches).",
          "Explicit acceptance scenario boundary: \"Product isolation\" needs its own declaration in acceptance.feature (found 0 exact matches)."
        ]}],
        "card": {"exit": 5, "error": ""}, "cardMarker": "absent", "offeredHash": true,
        "labels": ["Release handoff (passes now)", "Accepted version (passes now)", "Exact link and evidence (passes now)", "Product isolation (fails now)"],
        "hash": {"exit": 0, "error": ""}, "hashMarker": "exact hash"
      }
      """
