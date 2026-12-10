Feature: Bound evidence reads before allocation
  This feature prevents whole-input reads before oversize refusal, preserving typed errors.
  The existing configured checks also run in full through Kogen's configured-check gate.

  Scenario: Oversized manifest
    Given bound-evidence-reads-before-allocation: Linux process read counters are available
    Then bound-evidence-reads-before-allocation: the manifest reader returns "evidence_oversized_manifest" with excess payload unread

  Scenario: Oversized listed file
    Given bound-evidence-reads-before-allocation: Linux process read counters are available
    Then bound-evidence-reads-before-allocation: the file reader returns "evidence_oversized_file" with excess payload unread

  Scenario: Existing checks
    Then bound-evidence-reads-before-allocation: the configured checks remain intact and existing evidence regressions pass
      """
      [{"name":"format","run":"test -z \"$(gofmt -l .)\""},{"name":"compile","run":"go build ./..."},{"name":"vet","run":"go vet ./..."},{"name":"go-test","run":"GOFLAGS=-trimpath go test ./..."}]
      """
