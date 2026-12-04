Feature: The approval card reuses current Shape receipts
  This feature checks that the no-hash approval card does not run the live step-binding scan when the recorded readiness, static and source evidence is current, and that the exact approval stays the path that scans. Each scenario runs the real approve entry point in scratch Git repositories with two Intents and a Node wrapper that counts the scan's loader processes.

  Scenario: Preview then exact approval scans once across the two calls
    Given shape-reuse-current-approval-card-receipts: two Intents whose Shape readiness and static receipts are current
    Then shape-reuse-current-approval-card-receipts: the no-hash card exits 5 with the card facts, writes no approval and runs 0 live step-binding scans
    And shape-reuse-current-approval-card-receipts: the exact approval with the returned digest exits 0 after exactly 1 live step-binding scan

  Scenario: A collision introduced after the preview is caught by the exact approval
    Given shape-reuse-current-approval-card-receipts: two Intents whose Shape readiness and static receipts are current
    Then shape-reuse-current-approval-card-receipts: the exact approval after the preview is refused with the same collision paths as without a preview and writes no approval

  Scenario: The exact approval keeps its output, marker and provenance
    Given shape-reuse-current-approval-card-receipts: two Intents whose Shape readiness and static receipts are current
    Then shape-reuse-current-approval-card-receipts: the exact approval after a card writes the same output, marker and provenance as one without a card

  Scenario: Wrong digest and mismatched source binding stay refused
    Given shape-reuse-current-approval-card-receipts: two Intents whose Shape readiness and static receipts are current
    Then shape-reuse-current-approval-card-receipts: a wrong digest after a card is refused as without a card and writes no approval
    And shape-reuse-current-approval-card-receipts: a mismatched source binding after a card is refused as without a card and writes no approval

  Scenario Outline: Stale, malformed and missing evidence keep the checked path
    Given shape-reuse-current-approval-card-receipts: two Intents whose Shape readiness and static receipts are current
    Then shape-reuse-current-approval-card-receipts: the <kind> evidence takes the checked path and renders no current-looking card from it

    Examples:
      | kind                |
      | stale_readiness     |
      | malformed_readiness |
      | missing_readiness   |
      | malformed_static    |
      | missing_static      |
