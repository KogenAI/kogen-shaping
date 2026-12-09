Feature: A failing Quint invariant ends shaping not ready after the third failure
  This feature drives Shape with a scripted shaper whose package carries a Quint model with an invariant that always fails.
  Each failure goes back to the shaper; after the third failure the Intent is not ready.

  Scenario: 1) A failing Quint invariant goes back to the shaper; after the third failure the Intent is not ready # ../../spec/features/02-shaping.feature:386
    Given fix-held-kogen-shaping-d4e7a6d: the supplied scripted Shape observer is available
    When fix-held-kogen-shaping-d4e7a6d: a shaper whose Quint invariant always fails submits three times
    Then fix-held-kogen-shaping-d4e7a6d: the shaping exit code is 1
    And fix-held-kogen-shaping-d4e7a6d: the shaper received 3 requests
    And fix-held-kogen-shaping-d4e7a6d: the shaping ends with intent/not_ready: "the Intent is not ready to build"
    And fix-held-kogen-shaping-d4e7a6d: the not-ready output has the line "model.qnt: invariant NeverNegative violated (seed 7)"
    And fix-held-kogen-shaping-d4e7a6d: the model file of the attempt still exists
