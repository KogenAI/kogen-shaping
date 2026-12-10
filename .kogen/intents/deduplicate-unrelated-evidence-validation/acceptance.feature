Feature: Deduplicate unrelated evidence validation during listed reads
  This feature keeps whole-bundle validation at the shared boundary and gives each
  listed read its own requested-file verification without unrelated file IO.

  Scenario: Validation path
    Given deduplicate-unrelated-evidence-validation: local file-open observations are available
    Then deduplicate-unrelated-evidence-validation: shared validation visits the unrelated entries and listed reads serve "requested content" without reopening them for counts 10 and 100
    And deduplicate-unrelated-evidence-validation: requested-file drift returns "evidence_file_digest" without serving "changed requested content"

  Scenario: Invalid bundle
    Given deduplicate-unrelated-evidence-validation: local file-open observations are available
    Then deduplicate-unrelated-evidence-validation: an unrelated digest mismatch at shared validation returns class "shape" reason "evidence_file_digest" exit 1

  Scenario: Existing checks
    Given deduplicate-unrelated-evidence-validation: local file-open observations are available
    Then deduplicate-unrelated-evidence-validation: the configured checks remain enabled for native verification and existing evidence regressions pass
      """
      [{"name":"format","run":"test -z \"$(gofmt -l .)\""},{"name":"compile","run":"go build ./..."},{"name":"vet","run":"go vet ./..."},{"name":"go-test","run":"GOFLAGS=-trimpath go test ./..."}]
      """
