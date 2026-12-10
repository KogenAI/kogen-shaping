# Make Shape's time budget a target only

Slug: kogen-shaping-budget-no-hard-limit
Model: not applicable — the change removes two time checks and a range check; there is no state to model
Acceptance:
- .kogen/intents/kogen-shaping-budget-no-hard-limit/acceptance.feature
- features/steps/kogen-shaping-budget-no-hard-limit__steps.js
- features/steps/kogen-shaping-budget-no-hard-limit__driver/harness_test.go.txt

Shape's time budget (15 minutes by default) stays a target: the model is still shown the elapsed time and the remaining time against it, as today. Reaching it, or the 120-minute wall clock, no longer ends Shape. Shape ends only when it has passed its checks, when the same failure repeats without progress (the existing retry budget of shape/retrybudget.go, unchanged), or when it reports a contradiction in the request.

Removed: the budget stop and the wall-clock ceiling check at the top of both provider-request loops in shape/shape.go (the native `converse` and the external `converseExternal`); in shape/budget.go the outcomes they produced (`budgetStop`, `ceilingStop` and their shared `stopLines`), the `wallCeiling` constant, the `budgetSpent` check, the `minBudgetMinutes` and `maxBudgetMinutes` constants, and whatever the removal leaves unused (for example the `timedAttempt` records and `attemptLines`). The tests tied only to those stops are deleted or rewritten: shape/budget_test.go, shape/budget_stop_test.go, shape/budget_local_uncharged_test.go, shape/time_target_prompt_test.go and shape/runtime_install_test.go (its two refusing cases).

The environment variable `KOGEN_SHAPE_BUDGET_MINUTES` keeps its meaning (the budget of one shaping in minutes, unset or empty meaning 15) but accepts any positive whole number of minutes. Zero or text that is not a whole number is still refused before any provider request with class environment, reason shape_budget and exit code 3.

## Decisions
- The budget is a target only: no request loop of Shape ends because the budget is spent. (decision: D1, round 1) (constraint: the time line shown to the model after each request is unchanged) (evidence: shape/shape.go; shape/budget.go) (source: request)
- The 120-minute wall ceiling no longer ends Shape in either request loop, however far the clock has run. (decision: D2, round 1) (evidence: shape/shape.go; shape/budget.go) (source: request)
- Shape still ends when the same failure repeats without progress; this is the existing retry budget and is not changed, so a draft refused by the same gate three times in a row still ends Shape with the existing invalid_output message that lists the refusal. (decision: D3, round 1) (evidence: shape/retrybudget.go; shape/shape.go) (source: request)
- Any positive whole number of minutes is accepted for the budget; zero and non-numeric text are refused as before. (decision: D4, round 1) (source: request)
- The refusal text changes from `kogen: shape budget must be a whole number of minutes from 5 to 45` to `kogen: shape budget must be a positive whole number of minutes`, because the old range no longer exists; class, reason and exit code stay. (decision: D5, round 1) (evidence: shape/budget.go) (assumption: the new refusal wording is the Shaper's choice; the request only says zero or non-numeric text is still refused) (source: request)
- No hard limit is replaced by another one: there is no new ceiling, no new setting and no compatibility path to the removed stops. (decision: D6, round 1) (source: request)

## Source comparison
- Addressed Build 1: both stop checks removed from both loops and the stop outcomes removed from shape/budget.go (Past the target, Wall clock ignored).
- Addressed Build 2: minimum and maximum removed; any positive whole number accepted, zero and non-numeric text refused (Any budget accepted).
- Addressed Build 3: Shape ends on passed checks, a repeated failure or a contradiction (Repeated failure after the target).
- Addressed Acceptance 1 to 4 through the scenarios "Past the target", "Repeated failure after the target", "Any budget accepted" and "Wall clock ignored", copied by name from the request.
- Superseded by this request: the earlier intents shape-budget-env-configurable (range 5 to 45) and the budget and ceiling stops of shape-budget-excludes-local-check-time; their stop behavior is removed here.

## Tests
- Past the budget a native shaping still finishes with a passed Intent: native scenario in acceptance "Past the target" and a rewritten shape/budget_test.go case (scenario)
- Past the budget an external shaping still finishes with a passed Intent: external scenario in acceptance "Past the target" (scenario)
- The same failing draft after the budget ends Shape with the repeated-failure message and no budget message: acceptance "Repeated failure after the target" (scenario)
- Any positive number of minutes is accepted, zero and non-numeric text refused: acceptance "Any budget accepted", and shape/budget_test.go TestBudgetEnvRefusesBadValuesBeforeAnyRequest updated to the new range and text (integration)
- The 120-minute wall clock no longer stops Shape: acceptance "Wall clock ignored"; delete TestWallCeilingBoundary and TestCeilingWinsWhenBudgetAlsoSpent (scenario)
- Tests of the removed stops are deleted: shape/budget_stop_test.go TestBudgetStopNoSubmitLine, shape/time_target_prompt_test.go TestTimeTargetPromptBudgetStop, shape/budget_test.go TestBudgetEndsBeforeTheNextRequest, TestBudgetStopNamesTheLastRefusal, TestBudgetEndsTheExternalShapingBeforeTheNextRound and TestBudgetEnvSpentBoundary, and the two refusing cases of shape/runtime_install_test.go (existing)
- Everything else in the shape package, including the budget time line and the retry budget, is unchanged: go test ./shape (existing)

## Feasibility
- none
