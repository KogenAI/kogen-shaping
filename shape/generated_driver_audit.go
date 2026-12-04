package shape

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/KogenAI/kogen-coordinator/project"
	"github.com/KogenAI/kogen-verification/verify"
)

// The generated-driver audit: a report-only classification of the acceptance drivers a fresh
// readiness observation ran on the untouched tree. A driver is accepted only when its setup and
// cleanup passed and its declared intended assertion failed for the declared reason, judged from
// the Cucumber Messages report. The audit adds evidence; it never changes the gate result.

type auditObj = map[string]any

func auditGet(m auditObj, k string) auditObj { v, _ := m[k].(map[string]any); return v }
func auditList(m auditObj, k string) []any   { v, _ := m[k].([]any); return v }
func auditText(m auditObj, k string) string  { v, _ := m[k].(string); return v }
func auditAs(v any) auditObj                 { m, _ := v.(map[string]any); return m }

// captureGeneratedDriverReport copies the readiness invocation's completed acceptance report to a
// temporary file before readiness accounting discards it. The configured command, its status and
// its report are preserved; the copy is scoped to this observation and the caller discards it.
func captureGeneratedDriverReport(rd *verify.Readiness) (*verify.Readiness, string, func()) {
	if rd.Config.Acceptance == nil || rd.Config.Acceptance.Run == "" {
		return rd, "", func() {}
	}
	dir, err := os.MkdirTemp("", "shape-driver-report-")
	if err != nil {
		return rd, "", func() {}
	}
	file := filepath.Join(dir, "report.ndjson")
	next := *rd
	cfg := *rd.Config
	cmd := *cfg.Acceptance
	cmd.Run = "/bin/sh -c " + ShellQuote(cmd.Run) + "\ncode=$?\nif [ -f \"$KOGEN_ACCEPTANCE_REPORT\" ]; then cp \"$KOGEN_ACCEPTANCE_REPORT\" " + ShellQuote(file) + " 2>/dev/null || :; fi\nexit \"$code\""
	cfg.Acceptance = &cmd
	next.Config = &cfg
	return &next, file, func() { _ = os.RemoveAll(dir) }
}

// reportGeneratedDriverAudit appends the generated_driver_audit event of one consumed observation
// to the evidence stream. added_check_ns is the monotonic elapsed local reading and classification
// time, excluding acceptance execution. Raw exceptions and report bodies are never logged.
func (sh *shaping) reportGeneratedDriverAudit(ev verify.Evidence, file string) {
	start := time.Now()
	scenarios, status := auditDrivers(file, project.FeaturePath(sh.slug))
	if ev != nil {
		ev.Record(map[string]any{"event": "generated_driver_audit", "mode": "report-only", "status": status, "scenarios": scenarios, "added_check_ns": time.Since(start).Nanoseconds()})
	}
}

// auditDrivers classifies every scenario of the feature in a completed Messages report. Without a
// usable report it returns no scenarios and report_unavailable; a scenario without a single
// declared nonempty baseline-red reason is never given an inferred intent.
func auditDrivers(file, feature string) ([]auditObj, string) {
	cases := []auditObj{}
	f, err := os.Open(file)
	if err != nil {
		return cases, "report_unavailable"
	}
	defer f.Close()
	d := json.NewDecoder(f)
	var messages []auditObj
	for {
		var m auditObj
		err := d.Decode(&m)
		if err == io.EOF {
			break
		}
		if err != nil || m == nil {
			return cases, "report_unavailable"
		}
		messages = append(messages, m)
	}
	var doc auditObj
	var finished int
	for _, m := range messages {
		if g := auditGet(m, "gherkinDocument"); filepath.Clean(auditText(g, "uri")) == feature {
			if doc != nil {
				return cases, "report_unavailable"
			}
			doc = g
		}
		if auditGet(m, "testRunFinished") != nil {
			finished++
		}
	}
	if doc == nil || auditGet(doc, "feature") == nil || finished != 1 {
		return cases, "report_unavailable"
	}
	children := auditList(auditGet(doc, "feature"), "children")
	var scenarios []any
	for _, child := range children {
		if rule := auditGet(auditAs(child), "rule"); rule != nil {
			scenarios = append(scenarios, auditList(rule, "children")...)
		} else {
			scenarios = append(scenarios, child)
		}
	}
	for _, child := range scenarios {
		sc := auditGet(auditAs(child), "scenario")
		if sc == nil {
			continue
		}
		id, reason := "", ""
		declarations := 0
		for _, step := range auditList(sc, "steps") {
			st := auditAs(step)
			line, _ := auditGet(st, "location")["line"].(float64)
			if auditText(st, "keywordType") != "Outcome" {
				continue
			}
			for _, comment := range auditList(doc, "comments") {
				c := auditAs(comment)
				cl, _ := auditGet(c, "location")["line"].(float64)
				if why, ok := strings.CutPrefix(strings.TrimSpace(auditText(c, "text")), "# baseline-red: "); ok && cl == line-1 {
					declarations++
					id = auditText(st, "id")
					reason = strings.TrimSpace(why)
				}
			}
		}
		if declarations != 1 {
			id, reason = "", ""
		}
		result := "rejected"
		why := auditCase(messages, auditText(sc, "id"), id, reason)
		if why == "intended_assertion_failed" {
			result = "accepted"
		}
		if why == "expectation_missing" || why == "report_unavailable" {
			result = "unclassified"
		}
		cases = append(cases, auditObj{"scenario": auditText(sc, "name"), "line": auditGet(sc, "location")["line"], "result": result, "reason": why})
	}
	return cases, "complete"
}

func auditHas(values []any, id string) bool {
	for _, v := range values {
		if v == id {
			return true
		}
	}
	return false
}

// auditCase judges one declared scenario by Messages identity: the intended step must be FAILED
// with the declared reason as the exact first exception message line, every pre-assertion step and
// setup hook must have passed, and cleanup hooks must have passed even when the assertion failed
// as intended. A skipped tail does not prove cleanup. A known setup failure takes precedence over
// cleanup failure, then assertion mismatch; missing or incomplete evidence is never accepted.
func auditCase(ms []auditObj, scenario, assertion, reason string) string {
	if assertion == "" || reason == "" {
		return "expectation_missing"
	}
	var pickle, tc, started, target string
	var steps []any
	pickleSteps := map[string]bool{}
	for _, m := range ms {
		if p := auditGet(m, "pickle"); auditHas(auditList(p, "astNodeIds"), scenario) {
			if pickle != "" {
				return "report_unavailable"
			}
			pickle = auditText(p, "id")
			for _, v := range auditList(p, "steps") {
				st := auditAs(v)
				stepID := auditText(st, "id")
				if stepID == "" || pickleSteps[stepID] {
					return "report_unavailable"
				}
				pickleSteps[stepID] = true
				if auditHas(auditList(st, "astNodeIds"), assertion) {
					if target != "" {
						return "report_unavailable"
					}
					target = auditText(st, "id")
				}
			}
		}
	}
	if pickle == "" || target == "" {
		return "report_unavailable"
	}
	for _, m := range ms {
		if t := auditGet(m, "testCase"); auditText(t, "pickleId") == pickle {
			if tc != "" {
				return "report_unavailable"
			}
			tc = auditText(t, "id")
			steps = auditList(t, "testSteps")
		}
	}
	if tc == "" {
		return "report_unavailable"
	}
	seenSteps := map[string]bool{}
	seenPickles := map[string]bool{}
	for _, v := range steps {
		st := auditAs(v)
		id, pid := auditText(st, "id"), auditText(st, "pickleStepId")
		if id == "" || seenSteps[id] || (pid != "" && (!pickleSteps[pid] || seenPickles[pid])) {
			return "report_unavailable"
		}
		seenSteps[id] = true
		if pid != "" {
			seenPickles[pid] = true
		}
	}
	if len(seenPickles) != len(pickleSteps) {
		return "report_unavailable"
	}
	for _, m := range ms {
		if s := auditGet(m, "testCaseStarted"); auditText(s, "testCaseId") == tc {
			if started != "" {
				return "report_unavailable"
			}
			started = auditText(s, "id")
		}
	}
	if started == "" {
		return "report_unavailable"
	}
	results := map[string]auditObj{}
	finished := false
	hooks := map[string]string{}
	for _, m := range ms {
		if f := auditGet(m, "testCaseFinished"); auditText(f, "testCaseStartedId") == started && f["willBeRetried"] != true {
			finished = true
		}
		if f := auditGet(m, "testStepFinished"); auditText(f, "testCaseStartedId") == started {
			id := auditText(f, "testStepId")
			if results[id] != nil {
				return "report_unavailable"
			}
			results[id] = auditGet(f, "testStepResult")
		}
		if h := auditGet(m, "hook"); h != nil {
			hooks[auditText(h, "id")] = auditText(h, "type")
		}
	}
	if !finished {
		return "report_unavailable"
	}
	setup, cleanup, wrong, reached, missing := false, false, false, false, false
	for _, v := range steps {
		st := auditAs(v)
		r := results[auditText(st, "id")]
		status := auditText(r, "status")
		if status == "" {
			missing = true
			continue
		}
		hookID := auditText(st, "hookId")
		if hookID != "" && hooks[hookID] != "BEFORE_TEST_CASE" && hooks[hookID] != "AFTER_TEST_CASE" && hooks[hookID] != "BEFORE_TEST_STEP" && hooks[hookID] != "AFTER_TEST_STEP" {
			return "report_unavailable"
		}
		switch {
		case hooks[hookID] == "AFTER_TEST_CASE" || hooks[hookID] == "AFTER_TEST_STEP":
			cleanup = cleanup || status != "PASSED"
		case auditText(st, "pickleStepId") == target:
			reached = true
			e := auditGet(r, "exception")
			first, _, _ := strings.Cut(auditText(e, "message"), "\n")
			wrong = status != "FAILED" || first != reason
		case !reached || hooks[auditText(st, "hookId")] == "BEFORE_TEST_CASE":
			setup = setup || status != "PASSED"
		default:
			wrong = wrong || (status != "PASSED" && status != "SKIPPED")
		}
	}
	switch {
	case setup:
		return "setup_not_passed"
	case cleanup:
		return "cleanup_not_passed"
	case missing:
		return "report_unavailable"
	case !reached || wrong:
		return "wrong_assertion_reason"
	default:
		return "intended_assertion_failed"
	}
}
