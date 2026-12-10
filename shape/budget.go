package shape

import (
	"fmt"
	"math/big"
	"strings"
	"time"

	"github.com/KogenAI/kogen-loop/sys"
)

// shapingBudget is the default charged time target of one shaping, excluding cold runtime installation and
// the union of the readiness observation and static check wall time.
const shapingBudget = 15 * time.Minute

// upperEndMinutes is how many minutes past the usual target the upper end of the performance target lies.
const upperEndMinutes = 5

// budgetEnv names the environment variable that sets the budget of one shaping in minutes.
const budgetEnv = "KOGEN_SHAPE_BUDGET_MINUTES"

// budgetFromEnv is the budget of one shaping: the default when the variable is unset or empty,
// otherwise a positive whole number of minutes.
func budgetFromEnv(getenv func(string) string) (*big.Int, error) {
	v := getenv(budgetEnv)
	if v == "" {
		return big.NewInt(15), nil
	}
	for _, c := range v {
		if c < '0' || c > '9' {
			return nil, sys.Fail("environment", "shape_budget", "kogen: shape budget must be a positive whole number of minutes", 3)
		}
	}
	minutes, ok := new(big.Int).SetString(v, 10)
	if !ok || minutes.Sign() <= 0 {
		return nil, sys.Fail("environment", "shape_budget", "kogen: shape budget must be a positive whole number of minutes", 3)
	}
	return minutes, nil
}

// budgetText is a duration in whole minutes, with seconds when it has any.
func budgetText(d time.Duration) string {
	secs := int(d / time.Second)
	if secs%60 == 0 {
		return fmt.Sprintf("%d min", secs/60)
	}
	return fmt.Sprintf("%d min %d s", secs/60, secs%60)
}

// budgetLine tells the shaper how much of the budget is spent and how much is left.
// It states the default budget; budgetLineFor states the budget of one shaping.
func budgetLine(elapsed time.Duration) string { return budgetLineFor(shapingBudget, elapsed) }

// budgetLineFor is budgetLine for a shaping with the given budget.
func budgetLineFor(budget, elapsed time.Duration) string {
	return budgetLineMinutes(big.NewInt(int64(budget/time.Minute)), elapsed)
}

func budgetLineMinutes(minutes *big.Int, elapsed time.Duration) string {
	elapsed = max(elapsed, 0)
	seconds := new(big.Int).Mul(minutes, big.NewInt(60))
	elapsedSeconds := elapsed / time.Second
	if elapsed%time.Second != 0 {
		elapsedSeconds++
	}
	seconds.Sub(seconds, big.NewInt(int64(elapsedSeconds)))
	if seconds.Sign() < 0 {
		seconds.SetInt64(0)
	}
	mins, secs := new(big.Int), new(big.Int)
	mins.QuoRem(seconds, big.NewInt(60), secs)
	remaining := mins.String() + " min"
	if secs.Sign() != 0 {
		remaining += " " + secs.String() + " s"
	}
	return fmt.Sprintf("Time: %s elapsed, %s remaining of the %s-minute shaping budget.", budgetText(elapsed), remaining, minutes.String())
}

// externalBrief is the session note of an external Shape or Refine session: what the session
// has instead of the native tools, and how to use the time target.
// It states the default target; externalBriefFor states the target of one shaping.
func externalBrief() string { return externalBriefFor(shapingBudget) }

// externalBriefFor is externalBrief for a shaping with the given budget.
func externalBriefFor(budget time.Duration) string {
	return externalBriefMinutes(big.NewInt(int64(budget / time.Minute)))
}

func externalBriefMinutes(minutes *big.Int) string {
	guidance := strings.ReplaceAll(shaperPromptFile("external-guidance"), "{{budget}}", minutes.String())
	upper := new(big.Int).Add(minutes, big.NewInt(upperEndMinutes))
	guidance = strings.ReplaceAll(guidance, "{{upper}}", upper.String())
	return externalNote + "\n\n" + strings.TrimSuffix(guidance, "\n")
}
