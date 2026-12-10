Feature: Serve verified evidence bytes
  This feature exercises listed reads through Shape's checked native tool boundary.
  The filesystem scheduler changes real files without altering read buffers.

  Background:
    Given kogen-shaping-serve-verified-evidence-bytes: the local evidence tool boundary is available

  Scenario: Byte provenance
    Then kogen-shaping-serve-verified-evidence-bytes: a swap during a listed read serves "2\tverified evidence" or a typed evidence refusal without "unverified substitute"

  Scenario: Replaced file
    Then kogen-shaping-serve-verified-evidence-bytes: a distinct identical-content file is refused before reading and when swapped at opening without serving "verified evidence" with verified slice "2\tverified evidence"

  Scenario: Existing checks
    Then kogen-shaping-serve-verified-evidence-bytes: the configured checks remain enabled for native verification and existing evidence regressions pass
      """
      [{"name":"format","run":"test -z \"$(gofmt -l .)\""},{"name":"compile","run":"go build ./..."},{"name":"vet","run":"go vet ./..."},{"name":"go-test","run":"GOFLAGS=-trimpath go test ./..."}]
      """
