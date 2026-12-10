package shape

import (
	"slices"
	"strings"
)

// gateProblems are the problems one gate refused a submission with.
type gateProblems struct {
	gate     string
	problems []string
}

type retryBudget struct {
	limit, consecutive, total int
	gate                      string
	// last is the refusal the previous submission got: every gate with its problems.
	last []gateProblems
}

// refuse preserves Refine's gate-based consecutive and total retry limits.
func (b *retryBudget) refuse(gate string) bool {
	if b.total > 0 && b.gate == gate {
		b.consecutive++
	} else {
		b.consecutive = 1
	}
	b.gate = gate
	b.total++
	return b.consecutive >= b.limit || b.total >= 2*b.limit
}

// refuseSet counts Shape submissions. Every previous refusal item must return
// unchanged for this submission to repeat; repairing any item is progress.
// There is no total refusal limit while progress continues.
func (b *retryBudget) refuseSet(set []gateProblems) bool {
	if b.total > 0 && len(b.last) > 0 && stillRefused(b.last, set) {
		b.consecutive++
	} else {
		b.consecutive = 1
	}
	if len(set) > 0 {
		b.gate = set[0].gate
	}
	b.last = set
	b.total++
	return b.consecutive >= b.limit
}

// refusalItems identifies a decision refusal by its statement and verdict, not
// the explanation, location-specific repair advice or reminders sent with it.
// Other gates identify each refusal by its problem line.
func refusalItems(p gateProblems) []string {
	var items []string
	for _, problem := range p.problems {
		if p.gate != "decision_check" {
			// Quint's execution diagnostic reports timing and throughput on this line.
			// Those measurements are not a change to the invariant refusal.
			if p.gate == "readiness" && strings.HasPrefix(problem, "[violation] Found an issue (") {
				problem = "[violation] Found an issue"
			}
			items = append(items, problem)
			continue
		}
		statement, rest, ok := strings.Cut(problem, " | request_quotes: ")
		if !ok || !strings.HasPrefix(statement, "statement: ") {
			continue
		}
		_, verdict, ok := strings.Cut(rest, " | verdict: ")
		if !ok {
			continue
		}
		verdict, _, _ = strings.Cut(verdict, " | ")
		items = append(items, statement+" | verdict: "+verdict)
	}
	return items
}

// stillRefused is whether every item of every previous gate is refused again.
func stillRefused(previous, now []gateProblems) bool {
	for _, p := range previous {
		i := slices.IndexFunc(now, func(n gateProblems) bool { return n.gate == p.gate })
		if i < 0 {
			return false
		}
		items := refusalItems(now[i])
		for _, problem := range refusalItems(p) {
			if !slices.Contains(items, problem) {
				return false
			}
		}
	}
	return true
}
