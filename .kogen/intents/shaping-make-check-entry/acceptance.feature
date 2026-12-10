Feature: One make check entry point
  This feature covers the Makefile check target that runs the repository's checks in order.

  Scenario: `make check` runs the listed checks in order
    Given shaping-make-check-entry: the repository root
    When shaping-make-check-entry: I run make -n check in the repository root
    Then shaping-make-check-entry: make exits zero and prints exactly these commands:
      """
      test -z "$(gofmt -l .)"
      go build ./...
      go vet ./...
      GOFLAGS=-trimpath go test ./...
      """
    And shaping-make-check-entry: in a scratch copy containing a file named check, make -n check still prints exactly these commands:
      """
      test -z "$(gofmt -l .)"
      go build ./...
      go vet ./...
      GOFLAGS=-trimpath go test ./...
      """
    And shaping-make-check-entry: in a scratch copy where every tool succeeds, make check runs exactly these tool calls in order:
      """
      gofmt -l .
      GOFLAGS= go build ./...
      GOFLAGS= go vet ./...
      GOFLAGS=-trimpath go test ./...
      """

  Scenario: It stops at the first failure
    Given shaping-make-check-entry: the repository root
    When shaping-make-check-entry: I run make check in a scratch copy where gofmt lists a file
    Then shaping-make-check-entry: make exits non-zero
    And shaping-make-check-entry: the only tool call made was:
      """
      gofmt -l .
      """

  Scenario: The README names it
    Given shaping-make-check-entry: the repository root
    Then shaping-make-check-entry: README.md tells the reader to run make check before finishing a change

  Scenario: Nothing else changes
    Given shaping-make-check-entry: the repository root
    Then shaping-make-check-entry: the project configuration file has SHA-256 "ab94ec39453926eacfc8fada8af56ee668858ba0877d92572ef510d78b42c8b8"
    And shaping-make-check-entry: the repository root has a Makefile
