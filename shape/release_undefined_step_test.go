package shape

import (
	"context"
	"strings"
	"testing"
)

func TestReleaseUndefinedStepRetainsNotReadyDraft(t *testing.T) {
	const base = "Feature: calc.is_even\n  Scenario: Even numbers\n    Given is-even: the input is 4\n    When is-even: I check is_even\n    Then is-even: result is True\n  Scenario: Odd numbers\n    Given is-even: the input is 3\n    When is-even: I check is_even\n    Then is-even: result is False\n  Scenario: Undefined caller step\n    Given is-even: the input is 4\n    When is-even: the caller doubles 4\n    Then is-even: result is True\n"
	const steps = `const {Given, When, Then} = require('@cucumber/cucumber');
const assert = require('node:assert/strict');
Given('is-even: the input is {word}', function (value) { this.inputValue = value; });
When('is-even: I check is_even', function () { this.result = 'not implemented'; });
Then('is-even: result is {word}', function (value) { assert.strictEqual(this.result, value); });
`
	for _, tc := range []struct {
		name, line string
		mixed      bool
	}{
		{"mixed", "acceptance.feature line 14: undefined step: When is-even: the caller doubles 4", true},
		{"plain", "acceptance.feature line 12: undefined step: When is-even: the caller doubles 4", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			feature := base
			if tc.mixed {
				feature = strings.Replace(feature, "    When is-even: the caller doubles 4", "    When is-even: I check is_even\n    Then is-even: result is True\n    When is-even: the caller doubles 4", 1)
			}
			pkg := map[string]any{"files": []any{
				map[string]any{"path": ".kogen/intents/is-even/intent.md", "content": shpScopedIntentMD},
				map[string]any{"path": ".kogen/intents/is-even/acceptance.feature", "content": feature},
				map[string]any{"path": "features/steps/is-even__steps.js", "content": steps},
			}}
			f := uswFx(t, shpSubmit("c1", pkg), shpSubmit("c2", pkg), shpSubmit("c3", pkg))
			f.write("accept.sh", `#!/bin/sh
case "$KOGEN_ACCEPTANCE_FEATURES" in */check.feature) : > "$KOGEN_ACCEPTANCE_REPORT"; exit 0;; esac
export NODE_PATH="$KOGEN_CUCUMBER"
exec "$KOGEN_NODE" "$KOGEN_CUCUMBER/@cucumber/cucumber/bin/cucumber.js" --strict --require "features/steps/*.js" --format "message:$KOGEN_ACCEPTANCE_REPORT" "$KOGEN_ACCEPTANCE_FEATURES"
`)
			exit, err := f.shape("Add calc.is_even(n).")
			shpEq(t, "exit", exit, 1)
			e := shpWantError(t, err, "intent", "not_ready", "the Intent is not ready to build", 1)
			shpContains(t, "diagnostic", strings.Join(e.Lines, "\n"), tc.line)
			requests := shpShaperRequests(f.Prov.requests())
			shpEq(t, "submissions", len(requests), 3)
			shpContains(t, "feedback", shpOutputs(requests[1])["c1"], tc.line)
			if !f.exists(".kogen/intents/is-even/acceptance.feature") {
				t.Fatal("draft not retained")
			}
			f.newSession()
			exit, err = Approve(context.Background(), f.S, ApproveInput{Project: f.Root, Slug: shpSlug, Tools: fixtureTools(f.S)})
			shpEq(t, "approval exit", exit, 1)
			e = shpWantError(t, err, "intent", "not_ready", "Shape refused this draft; refusing check: step_selfcheck", 1)
			shpContains(t, "approval diagnostic", strings.Join(e.Lines, "\n"), tc.line)
			if f.exists(".kogen/local/approvals/is-even.json") {
				t.Fatal("refused draft approved")
			}
		})
	}
}
