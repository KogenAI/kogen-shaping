package shape

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// auditScenario is one synthetic scenario of a generated Messages report: the declared
// baseline-red reason ("" declares none) and the lifecycle results the runner emitted.
type auditScenario struct {
	name             string
	reason           string
	setup            string // the Given step's status
	assertion        string // the intended outcome step's status
	exceptionType    string
	exceptionMessage string
	cleanup          string // the After hook's status
	omit             string // "cleanupResult" or "caseFinished" drops that evidence
}

// auditMessages builds the Messages of one feature document holding the given scenarios in order,
// with the identity relations the real formatter emits: comments and step locations in the gherkin
// document, pickle steps referring to case steps, hooks, and separate testStepFinished results.
func auditMessages(scenarios []auditScenario) []auditObj {
	var children, comments, messages []any
	for i, sc := range scenarios {
		n := func(id string) string { return id + "-" + string(rune('a'+i)) }
		line := float64(2 + 10*i)
		if sc.reason != "" {
			comments = append(comments, auditObj{"text": "# baseline-red: " + sc.reason, "location": auditObj{"line": line + 2}})
		}
		children = append(children, auditObj{"scenario": auditObj{
			"id": n("sc"), "name": sc.name, "location": auditObj{"line": line},
			"steps": []any{
				auditObj{"id": n("st1"), "keywordType": "Context", "location": auditObj{"line": line + 1}},
				auditObj{"id": n("st2"), "keywordType": "Outcome", "location": auditObj{"line": line + 3}},
			},
		}})
		messages = append(messages,
			auditObj{"pickle": auditObj{"id": n("p"), "astNodeIds": []any{n("sc")}, "steps": []any{
				auditObj{"id": n("ps1"), "astNodeIds": []any{n("st1")}},
				auditObj{"id": n("ps2"), "astNodeIds": []any{n("st2")}},
			}}},
			auditObj{"testCase": auditObj{"id": n("tc"), "pickleId": n("p"), "testSteps": []any{
				auditObj{"id": n("ts0"), "hookId": "hBefore"},
				auditObj{"id": n("ts1"), "pickleStepId": n("ps1")},
				auditObj{"id": n("ts2"), "pickleStepId": n("ps2")},
				auditObj{"id": n("ts3"), "hookId": "hAfter"},
			}}},
			auditObj{"testCaseStarted": auditObj{"id": n("tcs"), "testCaseId": n("tc")}},
		)
		result := func(status, typ, message string) auditObj {
			r := auditObj{"status": status}
			if typ != "" {
				r["exception"] = auditObj{"type": typ, "message": message}
			}
			return r
		}
		finished := []struct {
			id string
			r  auditObj
		}{
			{n("ts0"), result("PASSED", "", "")},
			{n("ts1"), result(sc.setup, "", "")},
			{n("ts2"), result(sc.assertion, sc.exceptionType, sc.exceptionMessage)},
			{n("ts3"), result(sc.cleanup, "", "")},
		}
		for _, f := range finished {
			if sc.omit == "cleanupResult" && f.id == n("ts3") {
				continue
			}
			messages = append(messages, auditObj{"testStepFinished": auditObj{"testCaseStartedId": n("tcs"), "testStepId": f.id, "testStepResult": f.r}})
		}
		if sc.omit != "caseFinished" {
			messages = append(messages, auditObj{"testCaseFinished": auditObj{"testCaseStartedId": n("tcs"), "willBeRetried": false}})
		}
	}
	doc := auditObj{"gherkinDocument": auditObj{
		"uri":      ".kogen/intents/driver-fixture/acceptance.feature",
		"comments": comments,
		"feature":  auditObj{"children": children},
	}}
	all := append([]any{doc}, messages...)
	all = append(all,
		auditObj{"hook": auditObj{"id": "hBefore", "type": "BEFORE_TEST_CASE"}},
		auditObj{"hook": auditObj{"id": "hAfter", "type": "AFTER_TEST_CASE"}},
		auditObj{"testRunFinished": auditObj{"success": false}},
	)
	out := make([]auditObj, 0, len(all))
	for _, m := range all {
		out = append(out, auditAs(m))
	}
	return out
}

// auditReportFile writes the messages as the NDJSON report the acceptance runner produces.
func auditReportFile(t *testing.T, messages []auditObj) string {
	t.Helper()
	file := filepath.Join(t.TempDir(), "report.ndjson")
	f, err := os.Create(file)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	for _, m := range messages {
		b, err := json.Marshal(m)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.Write(append(b, '\n')); err != nil {
			t.Fatal(err)
		}
	}
	return file
}

func auditScenarioResult(name string, line float64, result, reason string) auditObj {
	return auditObj{"scenario": name, "line": line, "result": result, "reason": reason}
}

// TestGeneratedDriverAuditVerdicts: a driver is accepted only if setup and cleanup passed and the
// intended assertion failed for the declared reason; a known setup failure takes precedence over
// cleanup failure, then assertion mismatch, and incomplete evidence is never accepted.
func TestGeneratedDriverAuditVerdicts(t *testing.T) {
	const reason = "baseline has no completed result"
	red := func(sc auditScenario) auditScenario {
		if sc.reason == "" {
			sc.reason = reason
		}
		if sc.setup == "" {
			sc.setup = "PASSED"
		}
		if sc.assertion == "" {
			sc.assertion = "FAILED"
		}
		if sc.assertion == "FAILED" && sc.exceptionType == "" {
			sc.exceptionType = "AssertionError"
			sc.exceptionMessage = reason + "\n    at fixture steps"
		}
		if sc.cleanup == "" {
			sc.cleanup = "PASSED"
		}
		return sc
	}
	noDecl := red(auditScenario{name: "Case"})
	noDecl.reason = ""
	for _, tc := range []struct {
		name   string
		sc     auditScenario
		result string
		reason string
	}{
		{"intended red", red(auditScenario{name: "Case"}), "accepted", "intended_assertion_failed"},
		{"wrong reason", red(auditScenario{name: "Case", exceptionType: "AssertionError", exceptionMessage: "billing setup omitted its seed"}), "rejected", "wrong_assertion_reason"},
		{"assertion passed", red(auditScenario{name: "Case", assertion: "PASSED", exceptionType: "", exceptionMessage: ""}), "rejected", "wrong_assertion_reason"},
		{"failed setup", red(auditScenario{name: "Case", setup: "FAILED", assertion: "SKIPPED", exceptionType: "", exceptionMessage: ""}), "rejected", "setup_not_passed"},
		{"setup precedes cleanup", red(auditScenario{name: "Case", setup: "FAILED", assertion: "SKIPPED", exceptionType: "", exceptionMessage: "", cleanup: "FAILED"}), "rejected", "setup_not_passed"},
		{"failed cleanup", red(auditScenario{name: "Case", cleanup: "FAILED"}), "rejected", "cleanup_not_passed"},
		{"skipped cleanup is not proof", red(auditScenario{name: "Case", cleanup: "SKIPPED"}), "rejected", "cleanup_not_passed"},
		{"no declaration", noDecl, "unclassified", "expectation_missing"},
		{"missing cleanup result", red(auditScenario{name: "Case", omit: "cleanupResult"}), "unclassified", "report_unavailable"},
		{"known setup before missing cleanup", red(auditScenario{name: "Case", setup: "FAILED", assertion: "SKIPPED", omit: "cleanupResult"}), "rejected", "setup_not_passed"},
		{"missing case finish", red(auditScenario{name: "Case", omit: "caseFinished"}), "unclassified", "report_unavailable"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			file := auditReportFile(t, auditMessages([]auditScenario{tc.sc}))
			scenarios, status := auditDrivers(file, ".kogen/intents/driver-fixture/acceptance.feature")
			if status != "complete" {
				t.Fatalf("status = %q, want complete", status)
			}
			want := []auditObj{auditScenarioResult("Case", 2, tc.result, tc.reason)}
			if !reflect.DeepEqual(scenarios, want) {
				t.Fatalf("scenarios = %v, want %v", scenarios, want)
			}
		})
	}
}

// TestGeneratedDriverAuditOrdering: the scenarios are reported in document order.
func TestGeneratedDriverAuditOrdering(t *testing.T) {
	const reason = "baseline has no completed result"
	file := auditReportFile(t, auditMessages([]auditScenario{
		{name: "First", reason: reason, setup: "PASSED", assertion: "FAILED", exceptionType: "AssertionError", exceptionMessage: "another failure", cleanup: "PASSED"},
		{name: "Second", reason: reason, setup: "PASSED", assertion: "FAILED", exceptionType: "AssertionError", exceptionMessage: reason, cleanup: "PASSED"},
	}))
	scenarios, status := auditDrivers(file, ".kogen/intents/driver-fixture/acceptance.feature")
	want := []auditObj{
		auditScenarioResult("First", 2, "rejected", "wrong_assertion_reason"),
		auditScenarioResult("Second", 12, "accepted", "intended_assertion_failed"),
	}
	if status != "complete" || !reflect.DeepEqual(scenarios, want) {
		t.Fatalf("status %q scenarios %v, want complete %v", status, scenarios, want)
	}
}

// TestGeneratedDriverAuditUnavailable: with no usable run report the audit reports
// report_unavailable and an empty scenarios array.
func TestGeneratedDriverAuditUnavailable(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "absent.ndjson")
	for _, tc := range []struct {
		name string
		file string
	}{
		{"missing report", missing},
		{"not json", filepath.Join(t.TempDir(), "bad.ndjson")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.name == "not json" {
				if err := os.WriteFile(tc.file, []byte("not json\n"), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			scenarios, status := auditDrivers(tc.file, ".kogen/intents/driver-fixture/acceptance.feature")
			if status != "report_unavailable" || len(scenarios) != 0 {
				t.Fatalf("status %q scenarios %v, want report_unavailable and none", status, scenarios)
			}
		})
	}
	t.Run("run never finished", func(t *testing.T) {
		messages := auditMessages([]auditScenario{{name: "Case", reason: "why", setup: "PASSED", assertion: "FAILED", exceptionType: "AssertionError", exceptionMessage: "why", cleanup: "PASSED"}})
		var kept []auditObj
		for _, m := range messages {
			if auditGet(m, "testRunFinished") == nil {
				kept = append(kept, m)
			}
		}
		scenarios, status := auditDrivers(auditReportFile(t, kept), ".kogen/intents/driver-fixture/acceptance.feature")
		if status != "report_unavailable" || len(scenarios) != 0 {
			t.Fatalf("status %q scenarios %v, want report_unavailable and none", status, scenarios)
		}
	})
}

func TestGeneratedDriverAuditAmbiguityAndException(t *testing.T) {
	const reason = "missing result"
	base := auditScenario{name: "Case", reason: reason, setup: "PASSED", assertion: "FAILED", exceptionType: "Error", exceptionMessage: reason, cleanup: "PASSED"}
	feature := ".kogen/intents/driver-fixture/acceptance.feature"
	for _, tc := range []struct {
		name   string
		mutate func([]auditObj) []auditObj
		want   string
	}{
		{"matching non-assertion exception", func(ms []auditObj) []auditObj { return ms }, "intended_assertion_failed"},
		{"two declarations", func(ms []auditObj) []auditObj {
			doc := auditGet(ms[0], "gherkinDocument")
			sc := auditGet(auditAs(auditList(auditGet(doc, "feature"), "children")[0]), "scenario")
			sc["steps"] = append(auditList(sc, "steps"), auditObj{"id": "st3", "keywordType": "Outcome", "location": auditObj{"line": float64(7)}})
			doc["comments"] = append(auditList(doc, "comments"), auditObj{"text": "# baseline-red: another", "location": auditObj{"line": float64(6)}})
			return ms
		}, "expectation_missing"},
		{"ambiguous pickle", func(ms []auditObj) []auditObj { return append(ms, ms[1]) }, "report_unavailable"},
		{"omitted setup step", func(ms []auditObj) []auditObj {
			tc := auditGet(ms[2], "testCase")
			steps := auditList(tc, "testSteps")
			tc["testSteps"] = append(steps[:1], steps[2:]...)
			return ms
		}, "report_unavailable"},
		{"missing hook definition", func(ms []auditObj) []auditObj {
			for i, m := range ms {
				if auditText(auditGet(m, "hook"), "id") == "hAfter" {
					ms[i] = auditObj{}
				}
			}
			return ms
		}, "report_unavailable"},
		{"scenario under rule", func(ms []auditObj) []auditObj {
			f := auditGet(auditGet(ms[0], "gherkinDocument"), "feature")
			f["children"] = []any{auditObj{"rule": auditObj{"children": auditList(f, "children")}}}
			return ms
		}, "intended_assertion_failed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ms := tc.mutate(auditMessages([]auditScenario{base}))
			got, status := auditDrivers(auditReportFile(t, ms), feature)
			if status != "complete" || len(got) != 1 || got[0]["reason"] != tc.want {
				t.Fatalf("got %s %v, want %s", status, got, tc.want)
			}
		})
	}
}

func TestGeneratedDriverAuditFreshOverlapAndReuse(t *testing.T) {
	r := newReuseSession(t)
	count := func() int {
		t.Helper()
		b, err := os.ReadFile(filepath.Join(r.sh.ev.Dir, "events.ndjson"))
		if err != nil {
			t.Fatal(err)
		}
		n := 0
		for _, line := range strings.Split(strings.TrimSpace(string(b)), "\n") {
			var e auditObj
			if err := json.Unmarshal([]byte(line), &e); err != nil {
				t.Fatal(err)
			}
			if e["event"] == "generated_driver_audit" {
				n++
			}
		}
		return n
	}
	first := r.round("", "", "")
	if first.err != nil || !first.ran || count() != 1 {
		t.Fatalf("fresh: %+v audits=%d", first, count())
	}
	again := r.round("", "", "")
	if again.err != nil || again.ran || count() != 1 {
		t.Fatalf("reuse: %+v audits=%d", again, count())
	}
	r.f.write("features/steps/is-even__steps.js", shpSteps+"\n// changed candidate\n")
	run := r.sh.startReadiness(context.Background(), nil, "changed")
	cert, err := r.sh.joinReadiness(context.Background(), nil, run, "changed")
	if err != nil || cert.ready == nil || count() != 2 {
		t.Fatalf("overlap: ready=%v err=%v audits=%d", cert.ready, err, count())
	}
}
