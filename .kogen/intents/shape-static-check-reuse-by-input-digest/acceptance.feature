Feature: Reuse static checks by input digest

  Scenario: An Elixir-only edit reuses the Go checks
    When shape-static-check-reuse-by-input-digest: Shape receives two rounds with an Elixir edit
    Then shape-static-check-reuse-by-input-digest: round two reuses go-vet and go-build from round one
    And shape-static-check-reuse-by-input-digest: round two runs format and compile

  Scenario: A change inside a check's project root reruns it
    When shape-static-check-reuse-by-input-digest: Shape receives two rounds with a Go edit
    Then shape-static-check-reuse-by-input-digest: round two runs the Go checks and reuses the Mix passes

  Scenario: Lockfile and toolchain changes rerun the checks
    When shape-static-check-reuse-by-input-digest: Shape receives separate lockfile and Go version changes
    Then shape-static-check-reuse-by-input-digest: both projects rerun their checks after the go.sum edit
    And shape-static-check-reuse-by-input-digest: both Go checks rerun after the Go version change

  Scenario: Only a pass is reused, and an all-reused round skips the copy
    When shape-static-check-reuse-by-input-digest: Shape receives unchanged rounds after a failure or unavailability or all passes
    Then shape-static-check-reuse-by-input-digest: the failed and unavailable check each run again
    And shape-static-check-reuse-by-input-digest: the mixed round keeps the full run refusal and attribution
    And shape-static-check-reuse-by-input-digest: the all reused round has copy_ms 0 and zero setup invocations
    And shape-static-check-reuse-by-input-digest: the all reused record preserves the full run verdicts with wall_ms 0
    And shape-static-check-reuse-by-input-digest: a changed name or command and a fresh session cannot reuse the original pass
    And shape-static-check-reuse-by-input-digest: the Go checks run again when input bytes cannot be read

  Scenario: Unrecognized commands always run
    When shape-static-check-reuse-by-input-digest: Shape receives unchanged rounds with a custom script
    Then shape-static-check-reuse-by-input-digest: custom-script runs with reused false and positive wall_ms in both rounds
