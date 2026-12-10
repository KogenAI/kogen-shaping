# Report every failing check in one run

Slug: kogen-shaping-check-all-failures
Model: not applicable — a stateless shell runner that runs a command list once and prints a result
Acceptance:
- .kogen/intents/kogen-shaping-check-all-failures/acceptance.feature
- features/steps/kogen-shaping-check-all-failures__steps.js

`make check` currently runs its four commands in one recipe, so it stops at the first failing command and hides later failures. After this change `make check` runs every command it runs today, in the same order, and keeps going after a command fails. After the last command it prints one summary block, and it exits non-zero when any command failed and zero when all passed. The runner is a POSIX shell script in this repository, the only file under `scripts/`, called from the Makefile; no new dependency is added.

Interface. The runner is invoked as `sh <runner-script> <command>...`: every argument is one shell command, run in order with `sh -c` from the current directory, with its stdout and stderr captured together and stdin closed. For a failed command the runner prints the line `== FAIL <command>` followed by the command's full output. After the last command it prints the line `check summary:` followed by one line per command, in argument order: `PASS <command>` or `FAIL <command>`. The runner exits non-zero when any command failed and zero otherwise. The Makefile `check` target has one recipe, a call of the runner script that passes, as separate arguments in this order, `test -z "$(gofmt -l .)"`, `go build ./...`, `go vet ./...` and `GOFLAGS=-trimpath go test ./...`; the four commands are no longer separate recipe lines.

Acceptance finds the runner at run time as the single regular file under `scripts/` and runs it on its own command list in a temporary directory; it does not run the repository's own Go tests.

## Decisions
- `make check` runs every command it runs today, in the same order, and keeps going after a command fails. (decision: D1, round 1) (evidence: Makefile; .kogen/project.yaml) (source: request)
- After the last command one summary block starts with the line `check summary:` and has one line per command, `PASS <command>` or `FAIL <command>`; the full output of each failed command appears above the summary, under a line `== FAIL <command>`. (decision: D2, round 1) (source: request)
- `make check` exits non-zero when any command failed and zero when all passed. (decision: D3, round 1) (source: request)
- The runner lives in this repository as a script under `scripts/` called from the Makefile, with no new dependency; it is plain POSIX `sh`. (decision: D4, round 1) (constraint: no new dependency) (evidence: Makefile) (source: request)
- The runner takes its commands as arguments, one command per argument, and the Makefile recipe passes the four existing commands to it, so acceptance can run the runner on a replaced command list without the repository's own tests. The script file name is the Build's choice; the script is the only file under `scripts/`. (decision: D5, round 1)  (evidence: Makefile) (assumption: the runner interface is arguments, one command each; the request names only a script under scripts/) (source: request)
- Output of a passing command is not printed; only failed commands print their output. (decision: D6, round 1) (assumption: passing commands' output may be hidden) (source: request)
- The checks in `.kogen/project.yaml` stay unchanged and are not edited. (decision: D7, round 1) (evidence: .kogen/project.yaml) (source: request)

## Source comparison
- Build 1 (every command, same order, keeps going after a failure): addressed by the Makefile argument list (scenario "All pass") and the scenario "Later commands still run".
- Build 2 (summary block, `== FAIL <command>` output above it): addressed by the scenarios "Two failures shown together" and "All pass".
- Build 3 (exit status): addressed by the exit steps of all three scenarios.
- Build 4 (script under scripts/, called from the Makefile, no dependency): addressed by the Makefile wiring step in "All pass".
- Acceptance 1-3: scenarios "All pass", "Two failures shown together", "Later commands still run", run on the runner with replaced command lists in a temporary directory; the real command list is checked through `make -n check`, which prints without running the Go tests.
- Check notes: `.kogen/project.yaml` is unchanged.

## Tests
- All commands pass: exit zero and every command listed as PASS, and the Makefile calls the runner with the four commands in order: acceptance scenario "All pass" (scenario)
- Two failing commands are both shown with their output above the summary and the run exits non-zero: acceptance scenario "Two failures shown together" (scenario)
- A failing first command does not stop later commands: acceptance scenario "Later commands still run" (scenario)
- The existing go checks still pass unchanged: configured checks in `.kogen/project.yaml` (existing)

## Feasibility
- none
