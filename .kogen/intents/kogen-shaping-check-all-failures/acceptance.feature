Feature: make check reports every failing check in one run
  This feature covers the check runner that make check calls. It runs every
  command it is given, keeps going after a failure, shows the output of each
  failed command and ends with one summary block.

  Scenario: All pass
    Given kogen-shaping-check-all-failures: a temporary directory
    When kogen-shaping-check-all-failures: I run the runner script found under scripts with these commands:
      """
      true
      echo hello
      test -z "$(printf '')"
      """
    Then kogen-shaping-check-all-failures: the runner exits zero
    And kogen-shaping-check-all-failures: the summary block lists exactly:
      """
      PASS true
      PASS echo hello
      PASS test -z "$(printf '')"
      """
    And kogen-shaping-check-all-failures: the Makefile check target passes these commands in order to the runner script:
      """
      test -z "$(gofmt -l .)"
      go build ./...
      go vet ./...
      GOFLAGS=-trimpath go test ./...
      """

  Scenario: Two failures shown together
    Given kogen-shaping-check-all-failures: a temporary directory
    When kogen-shaping-check-all-failures: I run the runner script found under scripts with these commands:
      """
      echo first-failure-output; exit 3
      true
      echo second-failure-output >&2; exit 4
      """
    Then kogen-shaping-check-all-failures: the runner exits non-zero
    And kogen-shaping-check-all-failures: the failed command "echo first-failure-output; exit 3" shows the output line "first-failure-output" above the summary
    And kogen-shaping-check-all-failures: the failed command "echo second-failure-output >&2; exit 4" shows the output line "second-failure-output" above the summary
    And kogen-shaping-check-all-failures: the summary block lists exactly:
      """
      FAIL echo first-failure-output; exit 3
      PASS true
      FAIL echo second-failure-output >&2; exit 4
      """

  Scenario: Later commands still run
    Given kogen-shaping-check-all-failures: a temporary directory
    When kogen-shaping-check-all-failures: I run the runner script found under scripts with these commands:
      """
      echo first-output; exit 1
      touch ran-second
      test -d does-not-exist
      touch ran-fourth
      """
    Then kogen-shaping-check-all-failures: the runner exits non-zero
    And kogen-shaping-check-all-failures: the temporary directory contains the file "ran-second"
    And kogen-shaping-check-all-failures: the temporary directory contains the file "ran-fourth"
    And kogen-shaping-check-all-failures: the summary block lists exactly:
      """
      FAIL echo first-output; exit 1
      PASS touch ran-second
      FAIL test -d does-not-exist
      PASS touch ran-fourth
      """
