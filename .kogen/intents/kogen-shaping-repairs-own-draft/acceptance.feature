Feature: kogen-shaping-repairs-own-draft: Shape repairs its own draft instead of ending as not ready
  This feature checks that Shape feeds every refusal of its draft back at once, keeps repairing
  while the draft changes the refused statements, and ends as not ready only for a request that
  contradicts itself. Each case is a synthetic request shaped natively with a scripted shaper and
  a scripted decision-check model.

  Scenario: Refused statement repaired
    When kogen-shaping-repairs-own-draft: the "repaired" case is shaped
    Then kogen-shaping-repairs-own-draft: Shape finishes with a ready Intent
    And kogen-shaping-repairs-own-draft: the shaper was told about "- Upload limit is 10,000 rows (source: request)" after submission 1
    And kogen-shaping-repairs-own-draft: the shaper was told about "- Upload limit is 5,000 rows (source: request)" after submission 2
    And kogen-shaping-repairs-own-draft: the shaper was told about "- Upload limit is 2,000 rows (source: request)" after submission 3
    And kogen-shaping-repairs-own-draft: the published Intent carries the Decisions line "- Upload limit is 1,000 rows (source: request)"

  Scenario: All refusals fed back at once
    When kogen-shaping-repairs-own-draft: the "all-at-once" case is shaped
    Then kogen-shaping-repairs-own-draft: the feedback after submission 1 names "- Upload limit is 10,000 rows (source: request)"
    And kogen-shaping-repairs-own-draft: the feedback after submission 1 names "- Sort oldest first (source: request)"
    And kogen-shaping-repairs-own-draft: the feedback after submission 1 names "shape/not-in-the-repository.go"
    And kogen-shaping-repairs-own-draft: Shape finishes with a ready Intent

  Scenario: Contradiction ends with all contradictions
    When kogen-shaping-repairs-own-draft: the "contradiction" case is shaped
    Then kogen-shaping-repairs-own-draft: Shape ends with intent/not_ready and publishes no Intent
    And kogen-shaping-repairs-own-draft: one failure line names both "Uploads are limited to 1,000 rows." and "Uploads have no row limit."
    And kogen-shaping-repairs-own-draft: one failure line names both "Exports are sorted newest first." and "Exports are sorted oldest first."

  Scenario: Existing checks
    When kogen-shaping-repairs-own-draft: the existing project checks are considered
    Then kogen-shaping-repairs-own-draft: the format check passes
    And kogen-shaping-repairs-own-draft: the compile check passes
    And kogen-shaping-repairs-own-draft: the vet check passes
    And kogen-shaping-repairs-own-draft: the existing scenario-boundary test passes
