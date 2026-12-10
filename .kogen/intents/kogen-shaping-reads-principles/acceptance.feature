Feature: Shape reads the knowledge file for its phase
  This feature observes the input delivered to a fake provider through Shape's real entry point.

  Background:
    Given kogen-shaping-reads-principles: the request is
      """
      Add calc.is_even(n).
      """

  Scenario: Knowledge reaches the model
    Given kogen-shaping-reads-principles: the target repository has "shape.md" containing
      """
      Constitution: Keep the user in control.
      Roadmap: Ship the small calculator first.
      Brand: Clear, calm language — café.
      End of Shape knowledge.
      """
    When kogen-shaping-reads-principles: Shape runs with the fake provider
    Then kogen-shaping-reads-principles: the provider input contains the full Shape knowledge and request

  Scenario: No file means no heading
    Given kogen-shaping-reads-principles: the target repository has no Shape knowledge file
    When kogen-shaping-reads-principles: Shape runs with the fake provider
    Then kogen-shaping-reads-principles: Shape completes and the provider input has no knowledge heading

  Scenario: Only the Shape file is read
    Given kogen-shaping-reads-principles: the target repository has "shape.md" containing
      """
      Constitution: Keep the user in control.
      Roadmap: Ship the small calculator first.
      Brand: Clear, calm language — café.
      End of Shape knowledge.
      """
    And kogen-shaping-reads-principles: the target repository has "build.md" containing
      """
      BUILD-ONLY-KNOWLEDGE: compile the implementation.
      """
    And kogen-shaping-reads-principles: the target repository has "review.md" containing
      """
      REVIEW-ONLY-KNOWLEDGE: examine the final implementation.
      """
    When kogen-shaping-reads-principles: Shape runs with the fake provider
    Then kogen-shaping-reads-principles: the provider input contains Shape knowledge and none of the other phase texts

  Scenario: The heading names the phase
    Given kogen-shaping-reads-principles: the target repository has "shape.md" containing
      """
      Constitution: Keep the user in control.
      Roadmap: Ship the small calculator first.
      Brand: Clear, calm language — café.
      End of Shape knowledge.
      """
    When kogen-shaping-reads-principles: Shape runs with the fake provider
    Then kogen-shaping-reads-principles: the full file is directly under a heading naming knowledge for the Shape phase and the request is outside that section
