# Add a make check entry point

Slug: shaping-make-check-entry
Model: not applicable — a static Makefile and a README sentence hold no state
Acceptance:
- .kogen/intents/shaping-make-check-entry/acceptance.feature
- features/steps/shaping-make-check-entry__steps.js

Add a `Makefile` at the repository root with a `check` target, declared `.PHONY`, that runs exactly the four commands of `.kogen/project.yaml`'s checks, in order, and stops at the first failure: make runs no later command and itself exits non-zero (make's own status, not the failing command's code). Mention `make check` in README.md as the one command to run before a change is finished. `.kogen/project.yaml` stays as it is: no checks added, no commands changed, no tests touched.

The four recipe lines, in order:

1. `test -z "$(gofmt -l .)"` (written `$$(gofmt -l .)` in the Makefile so make passes it to the shell)
2. `go build ./...`
3. `go vet ./...`
4. `GOFLAGS=-trimpath go test ./...`

## Decisions
- The Makefile has `.PHONY: check` and one `check` recipe of exactly the four commands above, one recipe line each, in that order, with no extra commands. (evidence: .kogen/project.yaml) (source: request)
- The first command is written with `$$` in the Makefile so that `make -n check` prints `test -z "$(gofmt -l .)"`; an unescaped `$(` would be expanded by make itself. (constraint: the printed command text must equal the project.yaml command text) (evidence: .kogen/project.yaml) (source: request)
- It stops at the first failure: make runs no later command and itself exits non-zero. The recipe lines carry no `-` prefix and are not joined with `;`, so make's default stop-on-error applies and make's own status is the exit status; the exact non-zero value is not checked. (constraint: no later command runs after a failing one) (assumption: relies on GNU make's default stop-on-error recipe behavior, observed only through acceptance) (source: request)
- README.md gets one paragraph at the start of its `## Testing` section that tells the reader to run `make check` before finishing a change; the existing README text is otherwise kept. (evidence: README.md) (source: request)
- `.kogen/project.yaml` is untouched; acceptance pins its SHA-256 as at the base commit. No test, Go file or other configuration is touched. (evidence: .kogen/project.yaml) (source: request)
- Acceptance runs make against stub `gofmt` and `go` programs in scratch directories that only log their calls, so it neither modifies the checkout nor runs the real checks. (assumption: stub behavior is verified only through Kogen readiness) (source: request)
- Makefile has .PHONY: check and one check recipe of exactly the four commands in order, one recipe line each (decision: D1, round 1) (constraint: no extra commands) (evidence: .kogen/project.yaml) (source: request)
- First command written with $$ in the Makefile so make -n check prints test -z "$(gofmt -l .)" (decision: D2, round 1) (constraint: printed command text must equal the project.yaml command text) (evidence: .kogen/project.yaml) (source: request)
- It stops at the first failure: make runs no later command and itself exits non-zero; no - prefix, no ; joining (decision: D3, round 1) (constraint: no later command runs after a failing one) (assumption: Relies on GNU make's default stop-on-error recipe behavior, observed only through acceptance.) (source: request)
- README.md gets one paragraph at the start of its Testing section telling the reader to run make check before finishing a change (decision: D4, round 1) (evidence: README.md) (source: request)
- .kogen/project.yaml untouched; acceptance pins its SHA-256; no tests touched (decision: D5, round 1) (evidence: .kogen/project.yaml) (source: request)
- Acceptance runs make against stub gofmt and go programs in scratch directories that only log their calls (decision: D6, round 1) (assumption: Stub behavior and the step file were exercised only through Kogen readiness; no local acceptance run was done in this session.) (source: request)

## Source comparison
- Request item 1 (`make -n check` prints the 4 commands in order): addressed by scenario "`make check` runs the listed checks in order"; the `.PHONY` declaration is observed by running `make -n check` where a file named `check` exists.
- Request item 2 (stops at the first failure, make exits non-zero, later commands not run): addressed by scenario "It stops at the first failure"; the all-succeed run in scenario 1 shows the commands run in order with `GOFLAGS=-trimpath` only for `go test`.
- Request item 3 (README names it): addressed by scenario "The README names it".
- Request item 4 (`.kogen/project.yaml` unchanged): addressed by scenario "Nothing else changes".

## Tests
- `make check` lists the four commands in order and is phony: scenario "`make check` runs the listed checks in order" (scenario)
- It stops at the first failure with a non-zero make exit: scenario "It stops at the first failure" (scenario)
- README names `make check` as the command to run before finishing a change: scenario "The README names it" (scenario)
- `.kogen/project.yaml` is unchanged: scenario "Nothing else changes" (scenario)

## Feasibility
- none
