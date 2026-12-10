'use strict';
// The Go source of the kogen-shaping-repairs-own-draft acceptance harness, which
// kogen-shaping-repairs-own-draft__steps.js compiles into the shape package's tests through a Go
// overlay as shape/k_repairs_own_draft_acceptance_test.go; that path never exists in the repository.
// The source holds no backquote and no dollar-brace, so this raw template keeps it byte for byte.
module.exports = String.raw`package shape

import (
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/KogenAI/kogen-loop/sys"
)

// The acceptance harness of kogen-shaping-repairs-own-draft: one native Shape run per case, with a
// scripted shaper and a scripted decision-check model. KRD_CASE names the case; what the run
// showed is written as JSON to KRD_OUT for the acceptance steps to judge.

const krdTool = "submit_decision_check"

type krdCase struct {
	request string
	drafts  []string           // the replacement Decisions lines of each submission, in order
	checks  [][]map[string]any // the decision check's items for each decision check request, in order
	pairs   [][]string         // the request contradictions the first decision check reports
}

func krdItem(statement, quote, verdict, intentValue, requestValue, difference string) map[string]any {
	return map[string]any{"statement": statement, "request_quotes": []any{quote}, "verdict": verdict,
		"intent_value": intentValue, "request_value": requestValue, "difference": difference, "why": "synthetic scripted item"}
}

const (
	krdUploads = "limit uploads to 1,000 rows"
	krdSort    = "sort newest first"
	krdRetry   = "retry after 2 minutes"

	krdU10k = "- Upload limit is 10,000 rows (source: request)"
	krdU5k  = "- Upload limit is 5,000 rows (source: request)"
	krdU2k  = "- Upload limit is 2,000 rows (source: request)"
	krdU1k  = "- Upload limit is 1,000 rows (source: request)"
	krdOld  = "- Sort oldest first (source: request)"
	krdNew  = "- Sort newest first (source: request)"
	krdR120 = "- Retry delay is 120 seconds (source: request)"
	krdRBad = "- Retry delay is 120 seconds (evidence: shape/not-in-the-repository.go) (source: request)"
)

var krdPairs = [][]string{
	{"Uploads are limited to 1,000 rows.", "Uploads have no row limit."},
	{"Exports are sorted newest first.", "Exports are sorted oldest first."},
}

var krdCases = map[string]krdCase{
	"repaired": {request: krdUploads, drafts: []string{krdU10k, krdU5k, krdU2k, krdU1k},
		checks: [][]map[string]any{
			{krdItem(krdU10k, krdUploads, "contradicts", "10,000", "1,000", "10,000 is ten times 1,000")},
			{krdItem(krdU5k, krdUploads, "contradicts", "5,000", "1,000", "5,000 is five times 1,000")},
			{krdItem(krdU2k, krdUploads, "contradicts", "2,000", "1,000", "2,000 is twice 1,000")},
			{krdItem(krdU1k, krdUploads, "follows", "", "", "")}}},
	"all-at-once": {request: krdUploads + "\n" + krdSort + "\n" + krdRetry,
		drafts: []string{krdU10k + "\n" + krdOld + "\n" + krdRBad, krdU1k + "\n" + krdNew + "\n" + krdR120},
		checks: [][]map[string]any{
			{krdItem(krdU10k, krdUploads, "contradicts", "10,000", "1,000", "10,000 is ten times 1,000"),
				krdItem(krdOld, krdSort, "contradicts", "oldest first", "newest first", "the order is reversed and the order matters"),
				krdItem(krdRBad, krdRetry, "follows", "", "", "")},
			{krdItem(krdU1k, krdUploads, "follows", "", "", ""), krdItem(krdNew, krdSort, "follows", "", "", ""), krdItem(krdR120, krdRetry, "follows", "", "", "")}}},
	"contradiction": {request: strings.Join([]string{krdPairs[0][0], krdPairs[0][1], krdPairs[1][0], krdPairs[1][1]}, "\n"),
		drafts: []string{krdU1k}, pairs: krdPairs,
		checks: [][]map[string]any{{krdItem(krdU1k, krdPairs[0][0], "follows", "", "", "")}}},
}

func TestKRepairsOwnDraftAcceptance(t *testing.T) {
	name, out := os.Getenv("KRD_CASE"), os.Getenv("KRD_OUT")
	c, ok := krdCases[name]
	if !ok || out == "" {
		t.Fatalf("kogen-shaping-repairs-own-draft: KRD_CASE %q is not a case of the harness, or KRD_OUT is empty", name)
	}
	files := func(line string) map[string]any {
		intent := strings.Replace(shpScopedIntentMD, "- Non-integers raise TypeError. (source: request)", line, 1)
		return map[string]any{"files": []any{
			map[string]any{"path": ".kogen/intents/is-even/intent.md", "content": intent},
			map[string]any{"path": ".kogen/intents/is-even/acceptance.feature", "content": shpFeature},
			map[string]any{"path": "features/steps/is-even__steps.js", "content": shpSteps},
		}}
	}
	var steps []shpStep
	ids := []string{}
	for i, d := range c.drafts {
		id := fmt.Sprintf("c%d", i+1)
		ids = append(ids, id)
		steps = append(steps, shpSubmit(id, files(d)))
	}
	f := newShpFx(t, steps...)
	f.setReport("PASSED", 0)
	var mu sync.Mutex
	answered := 0
	f.Prov.route = func(req map[string]any) *shpStep {
		if !slices.Contains(shpToolNames(req), krdTool) {
			return nil
		}
		mu.Lock()
		n := answered
		answered++
		mu.Unlock()
		items := []any{}
		if n < len(c.checks) {
			for _, it := range c.checks[n] {
				items = append(items, it)
			}
		}
		args := map[string]any{"items": items}
		if n == 0 && len(c.pairs) > 0 {
			list := []any{}
			for _, p := range c.pairs {
				list = append(list, map[string]any{"request_quotes": []any{p[0], p[1]}, "why": "the two request lines cannot both hold"})
			}
			args["request_contradictions"] = list
		}
		st := shpAnswer(shpCall(fmt.Sprintf("decision-%d", n+1), krdTool, args))
		return &st
	}
	exit, err := f.shape(c.request)
	seen := map[string]any{"case": name, "request": c.request, "exit": exit, "err": fmt.Sprint(err),
		"stdout": f.Stdout.String(), "stderr": f.Stderr.String()}
	seen["published"] = exit == 0 && err == nil && strings.Contains(f.Stdout.String(), "Next: kogen intent approve is-even")
	seen["failure"] = nil
	if e, ok := sys.AsError(err); ok {
		seen["failure"] = map[string]any{"class": e.Class, "reason": e.Reason, "detail": e.Detail, "lines": e.Lines}
	}
	seen["intent"] = ""
	if f.exists(".kogen/intents/is-even/intent.md") {
		seen["intent"] = f.read(".kogen/intents/is-even/intent.md")
	}
	shaper := 0
	feedback := map[string]any{}
	for _, r := range f.Prov.allRequests() {
		if slices.Contains(shpToolNames(r), krdTool) || contractKind(r) != "" {
			continue
		}
		shaper++
		outs := shpOutputs(r)
		for _, id := range ids {
			if o, ok := outs[id]; ok {
				if _, had := feedback[id]; !had {
					feedback[id] = o
				}
			}
		}
	}
	seen["shaper"], seen["feedback"], seen["decision_checks"] = shaper, feedback, answered
	b, err := json.MarshalIndent(seen, "", "  ")
	if err == nil {
		err = os.WriteFile(out, b, 0o644)
	}
	if err != nil {
		t.Fatalf("kogen-shaping-repairs-own-draft: writing the observations of case %s to %s: %v", name, out, err)
	}
}
`;
