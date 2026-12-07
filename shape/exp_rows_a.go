package shape

import (
	"fmt"
	"strings"
)

// submissionRetryLimit is the budget of invalid submissions: 3, or 5 with SH-003 and 8 with SH-004
// (SH-004 wins when both are on).
func submissionRetryLimit() int {
	switch {
	case expOn("SH-004"):
		return 8
	case expOn("SH-003"):
		return 5
	}
	return 3
}

// noToolLimit is the finite protection against repeated prose: a native shaping conversation
// stops at this many tool-free answers since submission (Refine retains its
// cumulative bound). It is separate from the invalid-submission budget. SH-013 makes it 6.
func noToolLimit() int {
	if expOn("SH-013") {
		return 6
	}
	return 3
}

// firstProblem is the first problem line of the first gate of set, empty when there is none.
func firstProblem(set []gateProblems) string {
	if len(set) == 0 || len(set[0].problems) == 0 {
		return ""
	}
	return set[0].problems[0]
}

const changeApproachNote = "The retry budget for refused submissions ran out and was reset once. Your repeated attempts were refused: change your approach instead of repeating the same fix, then call submit with a repaired package."

// restartRetry gives the shaper a new retry budget after the budget ended the shaping.
func (sh *shaping) restartRetry() {
	sh.retry.consecutive, sh.retry.total = 0, 0
	sh.retryStopped = false
}

// refusalListText lists the unresolved refusals of the shaping.
func (sh *shaping) refusalListText() string {
	var b strings.Builder
	b.WriteString("Unresolved refusals:")
	for _, r := range sh.unresolved {
		fmt.Fprintf(&b, "\nattempt %d, gate %s:", r.attempt, r.gate)
		for _, p := range r.problems {
			b.WriteString("\n  " + p)
		}
	}
	return b.String()
}

// freshSeed is the input of a fresh conversation: the original first message, then only the
// current proposed package and the unresolved refusals.
func (sh *shaping) freshSeed(first any) []any {
	var b strings.Builder
	b.WriteString("A new conversation starts because the retry budget ran out. Current package:")
	if len(sh.proposed) == 0 {
		b.WriteString("\n(no proposed files)")
	}
	for _, p := range sortedKeys(sh.proposed) {
		fmt.Fprintf(&b, "\n--- %s ---\n%s", p, sh.proposed[p])
	}
	b.WriteString("\n\n" + sh.refusalListText() + "\n\nRepair the package and call submit.")
	return []any{first, map[string]any{"role": "user", "content": b.String()}}
}

// demandSubmitMessage restates the last refusal and demands a submit call after repeated prose.
func demandSubmitMessage(last lastSubmission) string {
	msg := "You answered without calling a tool too many times. Call submit now with a complete package."
	if last.kind == outInvalid {
		msg += fmt.Sprintf(" Your last submission (attempt %d) was refused at gate %s:\n%s", last.attempt, last.gate, strings.Join(last.problems, "\n"))
	}
	return msg
}
