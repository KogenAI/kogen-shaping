Feature: Shape approves exact protected file replacements
  This feature checks the approval card and confirmation of an Intent that explicitly proposes a protected project.yaml replacement.

  Scenario: An explicit project.yaml replacement is shown in full and confirmed with its exact sidecar
    When shape-approve-exact-protected-file-replacements: the approval card is shown and then confirmed for the case "explicit"
    Then shape-approve-exact-protected-file-replacements: the card was shown with exit 5 naming the path ".kogen/project.yaml"
    And shape-approve-exact-protected-file-replacements: the card shows the new check name and command in the diff and again in the resulting checks
    And shape-approve-exact-protected-file-replacements: the original project.yaml is untouched and no replacement command ran
    And shape-approve-exact-protected-file-replacements: the confirmation approved and the approval stores the SHA-256 of the exact sidecar and the viewed card hash

  Scenario: A replacement without a final newline shows the complete bytes
    When shape-approve-exact-protected-file-replacements: the approval card is shown and then confirmed for the case "newline"
    Then shape-approve-exact-protected-file-replacements: the card differs from the card of the same replacement that ends with a final newline

  Scenario: A substituted proposal after viewing is refused
    When shape-approve-exact-protected-file-replacements: the approval card is shown and then confirmed for the case "substitute"
    Then shape-approve-exact-protected-file-replacements: the confirmation is refused and no approval is written

  Scenario: Original drift after viewing is refused
    When shape-approve-exact-protected-file-replacements: the approval card is shown and then confirmed for the case "drift"
    Then shape-approve-exact-protected-file-replacements: the confirmation is refused and no approval is written

  Scenario: A malformed proposal whose before bytes are not the original cannot gain a marker
    When shape-approve-exact-protected-file-replacements: the approval card is shown and then confirmed for the case "malformed"
    Then shape-approve-exact-protected-file-replacements: the confirmation is refused and no approval is written

  Scenario: An implicit protected edit without a sidecar cannot gain a marker
    When shape-approve-exact-protected-file-replacements: the approval card is shown and then confirmed for the case "implicit"
    Then shape-approve-exact-protected-file-replacements: no approval carries a protected_diff_sha256 marker

  Scenario: An ordinary Intent renders and approves as before
    When shape-approve-exact-protected-file-replacements: the approval card is shown and then confirmed for the case "ordinary"
    Then shape-approve-exact-protected-file-replacements: the card was shown with exit 5 and shows no replacement
    And shape-approve-exact-protected-file-replacements: the confirmation approved with no protected_diff_sha256 marker
