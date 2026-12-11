# Add deterministic intent scorer

Slug: shaping-intent-score-script
Model: not applicable — the scorer is a stateless function of the files it reads
Acceptance:
- .kogen/intents/shaping-intent-score-script/acceptance.feature
- features/steps/shaping-intent-score-script__steps.js

Add a deterministic, model-free intent scorer to `kogen-shaping`: a Go function `intentscore.Score(root, slug, node, quint string) ([]intentscore.Miss, error)` in a new package `intentscore` (`intentscore/score.go`) and a CLI entrypoint in one new command directory under `cmd/` (`cmd/kogen-intent-score/main.go`, the only command directory added besides the existing `cmd/kogen-shape` and `cmd/shapebench`), run as `kogen-intent-score --project <checkout> --slug <intent slug>`. It reads `<checkout>/.kogen/intents/<slug>/intent.md`, `acceptance.feature`, the optional `model.qnt` beside them and `<checkout>/.kogen/project.yaml`, and returns the complete list of misses; an empty list is a perfect score. A `Miss` has a short kebab-case `rule` code naming the broken rule and a `detail` that quotes the offending name or text (see each rule). Every miss is returned in one pass, so Shape can repair until none remain.

CLI contract: stdout is exactly one JSON object and a newline, `{"misses":[...]}`, where an empty list is the array `[]` (never null) and each element carries `rule` and `detail`. Exit status 0 when the list is empty, 1 when it holds at least one miss, 2 for a usage error or when `intent.md`, `acceptance.feature` or `.kogen/project.yaml` cannot be read or parsed (message on stderr, nothing on stdout). `node` and `quint` are the values of `KOGEN_NODE` and `KOGEN_QUINT`.

Intent format the scorer reads (sections are `## <Name>` headings, matched case-insensitively; list items are `- ` lines):
- `## Requirements`: items `- R<n>: <text>`.
- `## Scope` and `## Out of scope`: one conceptual area per item; the area is the item text before the first `:`, compared lowercased with whitespace collapsed and surrounding `.` and backticks removed.
- `## Follow-ups`: one line per item `- <repository>: <text>` with the repository a lowercase name of letters, digits and dashes.
- `## Assumptions`: one sentence per item.
- `## Forbidden`: items that name a command or check in backticks.
- `## To create`: items that name in backticks the paths the intent creates.

Rules; each miss's `detail` quotes the item named in parentheses. Groups are reported in this order, and within a group in file order:
1. Coverage: a scenario in `acceptance.feature` that carries no tag `@R<n>` for a requirement declared in `intent.md` is a miss (the scenario name); a declared requirement with no scenario tagged `@R<n>` is a miss (the requirement ID).
2. Scope: a Scope or Out of scope item containing a `/` or a file extension (.go .js .md .json .yaml .yml .feature .qnt) is a miss (the item); an area in both Scope and Out of scope is a miss (the area); a requirement whose text mentions an Out of scope area (case-insensitive substring) needs a forbidden area and is a miss (the requirement ID and the area).
3. Sections: a `## Follow-ups` line not of the stated form is a miss (the line); an `## Assumptions` item that is not exactly one sentence (it must end in `.`, `!` or `?` and hold no sentence break inside) is a miss (the line). These sections are optional and are checked only when present.
4. Steps and text: a `Then` step (including its `And`/`But` continuations) with no double-quoted value, backticked value or digit is not observable and is a miss (the step text); a word of the fixed list (appropriate, appropriately, properly, reasonable, reasonably, gracefully, robust, efficiently, quickly, fast, sensible, user-friendly, as expected, works, nice, good, etc), whole-word and case-insensitive, in a requirement text or a `Then` step is a miss (the word); a backticked span without whitespace and without `*`, `$`, `:` or `...`, starting with a letter, digit, `.` or `_`, that contains a `/` or ends in one of the file extensions above, found in `intent.md` outside `## To create` or in `acceptance.feature`, and that neither exists under the checkout root nor is listed under `## To create`, is a miss (the path, once per path); a backticked span in `## Forbidden` equal (whitespace-normalised) to a `commands.checks[].run` or `commands.checks[].name` of `.kogen/project.yaml` contradicts a configured check and is a miss (the command); a line of `intent.md` or `acceptance.feature` holding both an action word (measure, report, record, log, print, benchmark, profile, output, emit) and a timing subject (timing, duration, elapsed, latency, wall-clock, runtime, run time, execution time, how long, milliseconds) and none of no/not/never/without/don't asks to measure or report timings and is a miss (the line); when `model.qnt` exists, `"$KOGEN_NODE" "$KOGEN_QUINT" typecheck model.qnt` exiting nonzero is a miss (it mentions `model.qnt` and carries the command output).
5. The scorer makes zero model calls and has zero provider API access: `intentscore` and the entrypoint import only the standard library (excluding `net`, `net/http` and `crypto/tls`) and `github.com/KogenAI/kogen-coordinator/project` (used for `project.ParseConfig` and `project.ParseGherkin`), never `kogen-executor`.

Out of scope: editing `.kogen/project.yaml` (protected; the scorer only reads it) and wiring the scorer into Shape's repair loop. No comments or docstrings in the code, no fallbacks, no flags beyond `--project` and `--slug`.

## Decisions
- An intent is scored by a script with no model; a score below perfect goes back to the model to fix. Every miss is returned in one pass; an empty list is a perfect score. (decision: D1, round 1) (evidence: cmd/kogen-shape/main.go) (source: request)
- The scorer has zero model calls and zero provider API access anywhere in it: it imports only the standard library (no `net`, `net/http`, `crypto/tls`) and kogen-coordinator `project`, never kogen-executor. (decision: D2, round 1) (constraint: the CLI's dependency list contains no kogen-executor, net, net/http or crypto/tls) (evidence: go.mod) (source: request)
- The entrypoint is a separate command `cmd/kogen-intent-score` beside `cmd/kogen-shape`, with flags `--project` and `--slug`, a single JSON object `{"misses":[...]}` on stdout and exit codes 0, 1 and 2 as described above; acceptance finds the command as the one directory added under `cmd/`. (decision: D3, round 1) (evidence: cmd/kogen-shape/main.go) (assumption: confirm a separate command named kogen-intent-score and the JSON output shape suit the callers) (source: request)
- Requirement IDs are `R<n>` lines under `## Requirements` and scenarios cite them with `@R<n>` tags; Scope, Out of scope, Follow-ups, Assumptions, Forbidden and To create are the section names and item forms stated above, a requirement needs a forbidden area when its text mentions an Out of scope area, and the vague-word, action and timing lists are the fixed constants stated above. (decision: D4, round 1) (assumption: confirm these section names and the fixed word lists as the owner's intent format) (source: request)
- Scope and Out of scope hold concepts, not file lists, so an item with a slash or a file extension is a miss, and no requirement may need an Out of scope area. (decision: D5, round 1) (source: request)
- Follow-ups and Assumptions sections are optional and are checked for form only when present. (decision: D6, round 1) (assumption: confirm the sections are not mandatory) (source: request)
- The configured checks come from reading `.kogen/project.yaml` through `project.ParseConfig`; the file is never edited. (decision: D7, round 1) (evidence: .kogen/project.yaml; go.mod) (source: request)
- A declared Quint model is type-checked with the tools named by `KOGEN_NODE` and `KOGEN_QUINT`, the same way Shape's checks run Quint. (decision: D8, round 1) (assumption: confirm a model is declared by the presence of model.qnt beside intent.md) (source: request)

## Source comparison
- Addressed: request Build items 1, 2, 3 and 4 map to rule groups 1, 2, 3 and 4 above, each exercised by an executable scenario in acceptance.feature; item 5 maps to rule 5 and the `Scoring needs no model` scenario.
- Addressed: request Acceptance 1 (valid intent, exit 0, empty list), 2 (four defects: uncovered R2, overlapping area, vague Then, missing path, all four in one pass) and 3 (forbidden configured check command reported) are the scenarios `A valid intent scores perfectly`, `Four defects are all returned in one pass` and `Forbidding a configured check command is a contradiction`.
- Addressed: owner decisions (scored by a script with no model, scope as concepts, no AGENTS.md or GEMINI.md, no hard limits) are honoured; the scorer adds no limit, no comments, no fallback and no config knob.
- Omitted: editing `.kogen/project.yaml` (out of scope, protected) and any use of Shape's repair loop. Conflicting: none. Superseded: none.

## Tests
- A valid intent returns an empty list and exit 0: scenario `A valid intent scores perfectly` (scenario)
- Scoring makes no model or provider access: scenario `Scoring needs no model` checks the CLI dependency list (scenario)
- Several defects are all returned in one pass: scenario `Four defects are all returned in one pass` (scenario)
- A forbidden configured check command is a contradiction: scenario `Forbidding a configured check command is a contradiction` (scenario)
- Citation, scope, section, observability and timing rules: scenario `Scenario citations, scope areas, sections, observability and timing instructions are checked` (scenario)
- A declared model must type-check: scenarios `A declared model that type-checks scores perfectly` and `A declared model that does not type-check is a miss` (scenario)
- Each rule, including the boundary of one-sentence assumptions and the no-timing negation exemption: add table-driven tests of `intentscore.Score` in `intentscore/score_test.go` (unit)
- The configured format, compile, vet and go-test checks keep passing: the checks in `.kogen/project.yaml` (existing)

## Feasibility
- none
