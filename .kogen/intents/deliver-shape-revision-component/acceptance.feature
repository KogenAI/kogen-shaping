Feature: Deliver the Shaping revision component
  This feature adds only the successor's API and signed dependency observation.
  The unchanged original installed acceptance remains a separate mandatory Verify gate.

  Scenario: Expose revision through Shape with the signed Build dependency
    When deliver-shape-revision-component: I observe the Shaping API and selected Build with Go tooling
    Then deliver-shape-revision-component: Build is pinned to "v0.0.0-20261130213054-f1eed99b19bf", ShapeInput.Revise is a string and exported Refine and RefineInput are absent
