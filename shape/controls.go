package shape

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/KogenAI/kogen-coordinator/project"
	"github.com/KogenAI/kogen-loop/sys"
	"github.com/KogenAI/kogen-verification/verify"
)

// The wrong-implementation check: acceptance can exercise every property the request asks for
// and still pass an implementation that gets the property wrong. For the observable properties
// of the contract review, Kogen runs the candidate's own acceptance in isolated copies, once with
// the correct implementation and once per wrong implementation that the shaper supplies in the
// candidate's controls.json, and requires that each property is rejected by at least one wrong
// implementation at an assertion about it.

//go:embed controls_preload.js
var controlsPreload string

const (
	controlsMaxRuns  = 8
	controlsMaxFiles = 8
	controlsMaxBytes = 65536

	// controlsTimeCap is the base of the total wall time of the runs of one candidate; the cap
	// is the larger of it and controlsTimePerRun for each planned run.
	controlsTimeCap = 300 * time.Second
	// controlsTimePerRun is the time cap each planned run adds.
	controlsTimePerRun = 60 * time.Second
	// controlsTimePerCheckRun is the time cap each configured-check run adds on top: a project's
	// own test check (a whole suite) runs for minutes, far past controlsTimePerRun.
	controlsTimePerCheckRun = 900 * time.Second
)

// controlsOverlay is the "files" of one implementation: whole contents, and for large files
// unified diffs against the tree the overlay is written over.
type controlsOverlay struct {
	files, patches map[string]string
}

// controlsImpl is one wrong implementation of controls.json.
type controlsImpl struct {
	name, scenario, step string
	// check and property replace scenario and step for a kept property that a configured check
	// witnesses: the check must fail with this implementation in place.
	check, property string
	overlay         controlsOverlay
}

// controlsFile is a valid controls.json.
type controlsFile struct {
	deferred string // the reason, when the shaper deferred the controls to the Build
	correct  controlsOverlay
	wrong    []controlsImpl
}

// controlsRules decide which paths an implementation may write.
type controlsRules struct {
	steps      string   // the configured steps directory; empty when unset
	acceptance []string // the files listed under the Intent's Acceptance
	protect    []string // the configured protect patterns
	checks     []string // the names of the configured checks
}

var controlsCucumberConfigs = []string{"cucumber.js", "cucumber.cjs", "cucumber.mjs", "cucumber.json", "cucumber.yaml", "cucumber.yml"}

// controlsGlob turns a protect pattern into an anchored regexp, as the baseline reads them.
func controlsGlob(pat string) *regexp.Regexp {
	var b strings.Builder
	b.WriteString("^")
	for i := 0; i < len(pat); {
		switch {
		case strings.HasPrefix(pat[i:], "**/"):
			b.WriteString("(?:.*/)?")
			i += 3
		case strings.HasPrefix(pat[i:], "**"):
			b.WriteString(".*")
			i += 2
		case pat[i] == '*':
			b.WriteString("[^/]*")
			i++
		case pat[i] == '?':
			b.WriteString("[^/]")
			i++
		default:
			j := i
			for j < len(pat) && pat[j] != '*' && pat[j] != '?' {
				j++
			}
			b.WriteString(regexp.QuoteMeta(pat[i:j]))
			i = j
		}
	}
	b.WriteString("$")
	return regexp.MustCompile(b.String())
}

// machinery reports whether p, a relative normal path, is acceptance machinery.
func (r controlsRules) machinery(p string) bool {
	if p == ".kogen" || strings.HasPrefix(p, ".kogen/") {
		return true
	}
	if steps := strings.TrimRight(r.steps, "/"); steps != "" && (p == steps || strings.HasPrefix(p, steps+"/")) {
		return true
	}
	if slices.ContainsFunc(r.acceptance, func(a string) bool { return path.Clean(a) == p }) {
		return true
	}
	for _, pat := range r.protect {
		pat = strings.TrimRight(pat, "/")
		if controlsGlob(pat).MatchString(p) || strings.HasPrefix(p, pat+"/") {
			return true
		}
	}
	if slices.ContainsFunc(strings.Split(p, "/"), func(seg string) bool { return seg == ".git" || seg == "node_modules" }) {
		return true
	}
	return slices.Contains(controlsCucumberConfigs, p)
}

// checkFiles validates the "files" of one implementation: its files, and the problem lines.
func (r controlsRules) checkFiles(impl string, v any) (controlsOverlay, []string) {
	files, patches := map[string]string{}, map[string]string{}
	m, ok := v.(map[string]any)
	for p, c := range m {
		if s, isString := c.(string); isString {
			files[p] = s
		} else if o, isObject := c.(map[string]any); isObject && exactKeys(o, "patch") {
			s, isString := o["patch"].(string)
			if !isString || s == "" {
				ok = false
			}
			patches[p] = s
		} else {
			ok = false
		}
	}
	if !ok || len(files)+len(patches) == 0 {
		return controlsOverlay{}, []string{fmt.Sprintf(`- controls.json: %s: "files" must map at least one path to its whole content or to {"patch":"<unified diff>"}`, impl)}
	}
	paths := make([]string, 0, len(files)+len(patches))
	size := 0
	for _, group := range []map[string]string{files, patches} {
		for p, c := range group {
			paths = append(paths, p)
			size += len(c)
		}
	}
	sort.Strings(paths)
	var problems []string
	for _, p := range paths {
		switch {
		case !normalPath(p):
			problems = append(problems, fmt.Sprintf("- controls.json: %s: %s: a replacement path must be relative and normal", impl, normalizeWhitespace(p)))
		case r.machinery(p):
			problems = append(problems, fmt.Sprintf("- controls.json: %s: %s: a replacement may not write acceptance machinery (the .kogen/ and steps directories, the Acceptance: files, protected files, .git, node_modules or a Cucumber configuration file)", impl, p))
		}
	}
	if len(paths) > controlsMaxFiles || size > controlsMaxBytes {
		problems = append(problems, fmt.Sprintf("- controls.json: %s: it has more than %d files or %d bytes", impl, controlsMaxFiles, controlsMaxBytes))
	}
	return controlsOverlay{files: files, patches: patches}, problems
}

// controlsScenarios are the indices of the scenarios that name designates: the scenario of that
// name, or every example of the outline of that name.
func controlsScenarios(scenarios []project.Scenario, name string) []int {
	n := normalizeWhitespace(name)
	var out []int
	for i, sc := range scenarios {
		if normalizeWhitespace(sc.Name) == n || (sc.Outline != nil && normalizeWhitespace(sc.Outline.Name) == n) {
			out = append(out, i)
		}
	}
	return out
}

// controlsScenarioKeywords are the Gherkin keywords a scenario field may repeat from the scenario line.
var controlsScenarioKeywords = []string{"Scenario Outline:", "Scenario Template:", "Scenario:"}

// controlsResolve resolves a scenario field to the plain name of the scenario or outline it names
// and its indices: by the name as written first, and only when that finds nothing with one leading
// keyword removed (followed by whitespace). It returns no indices when nothing matches.
func controlsResolve(scenarios []project.Scenario, field string) (string, []int) {
	name := normalizeWhitespace(field)
	if idx := controlsScenarios(scenarios, name); len(idx) > 0 {
		return name, idx
	}
	for _, kw := range controlsScenarioKeywords {
		if rest, ok := strings.CutPrefix(name, kw+" "); ok {
			plain := normalizeWhitespace(rest)
			return plain, controlsScenarios(scenarios, plain)
		}
	}
	return name, nil
}

// controlsWitness are the indices of the scenarios a wrong implementation runs against: the
// scenarios its scenario field names that contain its step, every example of an outline that has it.
// A wrong implementation that a configured check witnesses runs against none.
func controlsWitness(scenarios []project.Scenario, w controlsImpl, feature []string) []int {
	if w.check != "" {
		return nil
	}
	var out []int
	for _, k := range controlsScenarios(scenarios, w.scenario) {
		if len(controlsStepLines(scenarios[k], w.step, feature)) > 0 {
			out = append(out, k)
		}
	}
	return out
}

// controlsStepLines are the feature lines of the steps of sc that step names, as the feature
// writes them (or with an outline's placeholders replaced).
func controlsStepLines(sc project.Scenario, step string, feature []string) []int {
	want := normalizeWhitespace(step)
	var out []int
	for _, st := range sc.Steps {
		written := ""
		if st.Line >= 1 && st.Line <= len(feature) {
			written = normalizeWhitespace(feature[st.Line-1])
		}
		if want != "" && (written == want || normalizeWhitespace(st.Keyword+" "+st.Text) == want) && !slices.Contains(out, st.Line) {
			out = append(out, st.Line)
		}
	}
	return out
}

// controlsDeferral reads {"deferred":"<reason>"}: the shaper's choice to leave the control
// implementations to the Build. It reports false for any document without a "deferred" field.
func controlsDeferral(top map[string]any) (reason string, problems []string, isDeferred bool) {
	v, has := top["deferred"]
	if !has {
		return "", nil, false
	}
	reason, _ = v.(string)
	if !exactKeys(top, "deferred") || strings.TrimSpace(reason) == "" {
		return "", []string{`- controls.json: to defer the controls write exactly {"deferred":"<reason>"} with a reason that is not blank`}, true
	}
	return reason, nil, true
}

// controlsCheckShape is the problem line of wrong implementation n, which gives "check": empty when
// it has exactly the fields of one that a configured check witnesses.
func controlsCheckShape(m map[string]any, n int) string {
	_, hasScenario := m["scenario"]
	property, _ := m["property"].(string)
	_, isName := m["name"].(string)
	_, isCheck := m["check"].(string)
	switch {
	case hasScenario:
		return fmt.Sprintf(`- controls.json: wrong implementation %d gives both "check" and "scenario"; give either "scenario" and "step", or, for a kept property, "check" and "property"`, n)
	case strings.TrimSpace(property) == "":
		return fmt.Sprintf(`- controls.json: wrong implementation %d gives "check" without "property"; name in "property" the kept property the configured check witnesses, as the contract review names it`, n)
	case !exactKeys(m, "name", "check", "property", "files") || !isName || !isCheck:
		return fmt.Sprintf(`- controls.json: wrong implementation %d must be an object with exactly the fields "name", "check", "property" and "files"`, n)
	}
	return ""
}

// controlsUnknownCheckLine is the problem line of a wrong implementation whose "check" names no
// configured check; it names the configured checks.
func controlsUnknownCheckLine(label, check string, checks []string) string {
	available := ".kogen/project.yaml configures no checks"
	if len(checks) > 0 {
		quoted := make([]string, len(checks))
		for i, c := range checks {
			quoted[i] = fmt.Sprintf("\"%s\"", normalizeWhitespace(c))
		}
		available = "the configured checks of .kogen/project.yaml are " + strings.Join(quoted, ", ")
	}
	return fmt.Sprintf("- controls.json: %s: check \"%s\" is not a configured check; %s", label, check, available)
}

// parseControls reads controls.json; the problem lines are empty when it is valid.
func parseControls(raw []byte, scenarios []project.Scenario, feature []string, rules controlsRules) (*controlsFile, []string) {
	var doc any
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, []string{"- controls.json: it is not valid JSON"}
	}
	top, ok := doc.(map[string]any)
	if reason, problems, isDeferred := controlsDeferral(top); isDeferred {
		if len(problems) > 0 {
			return nil, problems
		}
		return &controlsFile{deferred: reason}, nil
	}
	var wrongList []any
	if ok && exactKeys(top, "correct", "wrong") {
		wrongList, ok = top["wrong"].([]any)
	} else {
		ok = false
	}
	if !ok {
		return nil, []string{`- controls.json: it must be an object with exactly the fields "correct" and "wrong"`}
	}
	cf := &controlsFile{}
	var problems []string
	if correct, ok := top["correct"].(map[string]any); !ok || !exactKeys(correct, "files") {
		problems = append(problems, `- controls.json: "correct" must be an object with exactly the field "files"`)
	} else {
		var ps []string
		cf.correct, ps = rules.checkFiles("the correct implementation", correct["files"])
		problems = append(problems, ps...)
	}
	type entry struct {
		m                    map[string]any
		name, scenario, step string
		check, property      string
		isCheck, ok          bool
		problem              string // why an entry that gives "check" is not valid
	}
	entries := make([]entry, len(wrongList))
	names := map[string]int{}
	for i, raw := range wrongList {
		e := entry{}
		e.m, _ = raw.(map[string]any)
		if _, has := e.m["check"]; has {
			e.isCheck = true
			if e.problem = controlsCheckShape(e.m, i+1); e.problem == "" {
				e.name, e.check, e.property = e.m["name"].(string), e.m["check"].(string), e.m["property"].(string)
				e.ok = true
			}
		} else if e.m != nil && exactKeys(e.m, "name", "scenario", "step", "files") {
			var n, s, st bool
			e.name, n = e.m["name"].(string)
			e.scenario, s = e.m["scenario"].(string)
			e.step, st = e.m["step"].(string)
			e.ok = n && s && st
		}
		if e.ok {
			names[normalizeWhitespace(e.name)]++
		}
		entries[i] = e
	}
	for i, e := range entries {
		if !e.ok {
			if e.problem != "" {
				problems = append(problems, e.problem)
				continue
			}
			problems = append(problems, fmt.Sprintf(`- controls.json: wrong implementation %d must be an object with exactly the fields "name", "scenario", "step" and "files"`, i+1))
			continue
		}
		name := normalizeWhitespace(e.name)
		label := fmt.Sprintf("wrong implementation \"%s\"", name)
		if name == "" {
			label = fmt.Sprintf("wrong implementation %d", i+1)
			problems = append(problems, fmt.Sprintf("- controls.json: wrong implementation %d needs a name that is not blank and differs from the others", i+1))
		} else if names[name] > 1 {
			problems = append(problems, fmt.Sprintf("- controls.json: wrong implementation %d needs a name that is not blank and differs from the others", i+1))
		}
		overlay, ps := rules.checkFiles(label, e.m["files"])
		problems = append(problems, ps...)
		if e.isCheck {
			check := normalizeWhitespace(e.check)
			if !slices.ContainsFunc(rules.checks, func(c string) bool { return normalizeWhitespace(c) == check }) {
				problems = append(problems, controlsUnknownCheckLine(label, check, rules.checks))
			}
			cf.wrong = append(cf.wrong, controlsImpl{name: name, check: check, property: normalizeWhitespace(e.property), overlay: overlay})
			continue
		}
		scenario := normalizeWhitespace(e.scenario)
		plain, idx := controlsResolve(scenarios, scenario)
		if len(idx) == 0 {
			problems = append(problems, fmt.Sprintf("- controls.json: %s: scenario \"%s\" is not a scenario of acceptance.feature", label, scenario))
		} else if !slices.ContainsFunc(idx, func(k int) bool { return len(controlsStepLines(scenarios[k], e.step, feature)) > 0 }) {
			problem := fmt.Sprintf("- controls.json: %s: step \"%s\" is not a step of scenario \"%s\"", label, normalizeWhitespace(e.step), plain)
			for _, k := range idx {
				for _, st := range scenarios[k].Steps {
					if normalizeWhitespace(e.step) != "" && normalizeWhitespace(e.step) == normalizeWhitespace(st.Text) {
						line := normalizeWhitespace(st.Keyword + " " + st.Text)
						if st.Line >= 1 && st.Line <= len(feature) {
							line = normalizeWhitespace(feature[st.Line-1])
						}
						problem += fmt.Sprintf(`; write the step line as acceptance.feature writes it, keyword included: %q`, line)
						break
					}
				}
				if strings.Contains(problem, "keyword included:") {
					break
				}
			}
			problems = append(problems, problem)
		}
		cf.wrong = append(cf.wrong, controlsImpl{name: name, scenario: plain, step: normalizeWhitespace(e.step), overlay: overlay})
	}
	if len(problems) > 0 {
		return nil, problems
	}
	return cf, nil
}

// ---- the checked properties ----

// controlsProp is a checked property: the observable, counted property of the review with
// declared scenarios, and the indices of its scenarios in the feature's order.
type controlsProp struct {
	report    propertyReport
	scenarios []int
}

// checkedControlProps are the checked properties of the last review, in its order.
func (sh *shaping) checkedControlProps(scenarios []project.Scenario) []controlsProp {
	var ev contractEvidence
	for _, sc := range scenarios {
		ev.scenarios = append(ev.scenarios, normalizeWhitespace(sc.Name))
		if sc.Outline != nil {
			ev.scenarios = append(ev.scenarios, normalizeWhitespace(sc.Outline.Name))
		}
	}
	var out []controlsProp
	for _, p := range sh.reviewProps {
		if !p.observable || !propertyCounts(p, sh.request, sh.earlier) {
			continue
		}
		declared := ev.declaredScenarios(p.scenarios)
		if len(declared) == 0 {
			continue
		}
		cp := controlsProp{report: p}
		for i, sc := range scenarios {
			if slices.Contains(declared, normalizeWhitespace(sc.Name)) || (sc.Outline != nil && slices.Contains(declared, normalizeWhitespace(sc.Outline.Name))) {
				cp.scenarios = append(cp.scenarios, i)
			}
		}
		out = append(out, cp)
	}
	return out
}

// ---- the report of a run ----

type controlsStep struct {
	line                 int // the feature line of the step; 0 for a hook
	status               string
	kind, message, stack string
}

type controlsCase struct{ steps []controlsStep }

// status is "passed" when every step passed, "failed" when the first step that did not pass
// failed, else "".
func (c *controlsCase) status() string {
	if c == nil {
		return ""
	}
	if first := c.firstUnpassed(); first != nil {
		if first.status == "FAILED" {
			return "failed"
		}
		return ""
	}
	return "passed"
}

func (c *controlsCase) firstUnpassed() *controlsStep {
	if c == nil {
		return nil
	}
	for i := range c.steps {
		if c.steps[i].status != "PASSED" {
			return &c.steps[i]
		}
	}
	return nil
}

// readControlsReport reads a Cucumber Messages report: the case of each scenario line, and
// whether every scenario of expected is accounted exactly once as passed or failed.
func readControlsReport(report []byte, expected []project.Scenario) (map[int]*controlsCase, bool) {
	var msgs []reportMessage
	for _, line := range strings.Split(string(report), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		var m reportMessage
		if json.Unmarshal([]byte(line), &m) != nil {
			return nil, false
		}
		msgs = append(msgs, m)
	}
	nodes := map[string]astNode{}
	pickles := map[string]*reportMessage{}
	testCases := map[string]*reportTestCase{}
	started := map[string]string{}
	var order []string
	retried := map[string]bool{}
	results := map[string]map[string]*reportMessage{}
	for i := range msgs {
		m := &msgs[i]
		switch {
		case m.GherkinDocument != nil && m.GherkinDocument.Feature != nil:
			astNodes(m.GherkinDocument.Feature.Children, nodes)
		case m.Pickle != nil:
			pickles[m.Pickle.ID] = m
		case m.TestCase != nil:
			testCases[m.TestCase.ID] = m.TestCase
		case m.TestCaseStarted != nil:
			started[m.TestCaseStarted.ID] = m.TestCaseStarted.TestCaseID
			order = append(order, m.TestCaseStarted.ID)
		case m.TestCaseFinished != nil && m.TestCaseFinished.WillBeRetried:
			retried[m.TestCaseFinished.TestCaseStartedID] = true
		case m.TestStepFinished != nil:
			f := m.TestStepFinished
			if results[f.TestCaseStartedID] == nil {
				results[f.TestCaseStartedID] = map[string]*reportMessage{}
			}
			results[f.TestCaseStartedID][f.TestStepID] = m
		}
	}
	cases := map[int]*controlsCase{}
	count := map[int]int{}
	for _, sid := range order {
		if retried[sid] {
			continue
		}
		tc := testCases[started[sid]]
		if tc == nil || pickles[tc.PickleID] == nil || len(pickles[tc.PickleID].Pickle.AstNodeIDs) == 0 {
			return nil, false
		}
		pickle := pickles[tc.PickleID].Pickle
		line := nodes[pickle.AstNodeIDs[len(pickle.AstNodeIDs)-1]].line
		c := &controlsCase{}
		for _, ts := range tc.TestSteps {
			st := controlsStep{}
			for _, ps := range pickle.Steps {
				if ts.PickleStepID != "" && ps.ID == ts.PickleStepID && len(ps.AstNodeIDs) > 0 {
					st.line = nodes[ps.AstNodeIDs[0]].line
				}
			}
			if f := results[sid][ts.ID]; f != nil {
				r := f.TestStepFinished.TestStepResult
				st.status = r.Status
				st.message = r.Message
				if r.Exception != nil {
					st.kind, st.stack = r.Exception.Type, r.Exception.StackTrace
					if r.Exception.Message != "" {
						st.message = r.Exception.Message
					}
					if st.stack == "" {
						st.stack = r.Exception.Message
					}
				}
			}
			c.steps = append(c.steps, st)
		}
		cases[line] = c
		count[line]++
	}
	complete := len(cases) == len(expected)
	for _, sc := range expected {
		if count[sc.Line] != 1 || cases[sc.Line].status() == "" {
			complete = false
		}
	}
	return cases, complete
}

// ---- the runs ----

// controlsRunResult is what one run observed.
type controlsRunResult struct {
	cases    map[int]*controlsCase
	complete bool
	cutOff   bool                // the time cap ended the run
	roots    []string            // the copy's path as given and with symlinks resolved
	patch    *controlsPatchError // a patch of an overlay did not apply
	// accept is the acceptance command of the run, its exit code and its output.
	accept       string
	acceptStatus int
	acceptOutput string
	// check is the configured check command a check run ran instead of the acceptance, with its
	// exit code and its output; checkRan is false when it did not run.
	check       string
	checkRan    bool
	checkStatus int
	checkOutput string
}

func controlsEnvPath(p string) string {
	if strings.ContainsAny(p, " \t\"\\") {
		return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(p) + `"`
	}
	return p
}

// controlsPatchError is a patch of an overlay that does not apply.
type controlsPatchError struct {
	path, reason string
	// failed names the hunk that did not apply and the file text at its old start line; empty when
	// the patch has no hunk header.
	failed string
}

var (
	controlsHunkHeader  = regexp.MustCompile(`^@@ -(\d+)(?:,\d+)? \+`)
	controlsPatchFailed = regexp.MustCompile(`patch failed: .*:(\d+)\s*$`)
)

// controlsExcerptLines is the most lines of the target file a refusal shows.
const controlsExcerptLines = 8

// controlsFailedHunk describes the hunk of patch that did not apply, read from the file at
// target in tree: the hunk header line, then up to controlsExcerptLines numbered lines of the file
// from the hunk's old start line, or that the file does not exist. The hunk is the one whose old
// start line git apply reported in reason, else the first. It is empty without a hunk header.
func controlsFailedHunk(tree, target, patch, reason string) string {
	reported := -1
	if m := controlsPatchFailed.FindStringSubmatch(reason); m != nil {
		reported, _ = strconv.Atoi(m[1])
	}
	header, start := "", 0
	for _, l := range strings.Split(patch, "\n") {
		l = strings.TrimSuffix(l, "\r")
		m := controlsHunkHeader.FindStringSubmatch(l)
		if m == nil {
			continue
		}
		n, _ := strconv.Atoi(m[1])
		if header == "" || n == reported {
			header, start = l, n
			if n == reported {
				break
			}
		}
	}
	if header == "" {
		return ""
	}
	raw, err := os.ReadFile(filepath.Join(tree, filepath.FromSlash(target)))
	if errors.Is(err, fs.ErrNotExist) {
		return ": " + header + ": " + target + " does not exist in the candidate tree"
	}
	if err != nil {
		return ": " + header + ": " + target + " cannot be read in the candidate tree"
	}
	lines := strings.Split(string(raw), "\n")
	if lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	if start < 1 {
		start = 1
	}
	var shown []string
	for n := start; n <= len(lines) && len(shown) < controlsExcerptLines; n++ {
		shown = append(shown, fmt.Sprintf("[%d] %s", n, strings.TrimSuffix(lines[n-1], "\r")))
	}
	return fmt.Sprintf(": %s: %s from line %d is: %s", header, target, start, strings.Join(shown, " "))
}

func (e *controlsPatchError) Error() string { return e.path + ": " + e.reason }

// checkOverlayPath refuses a path that passes through a symlink or is one.
func checkOverlayPath(tree, p string) error {
	dir := tree
	for _, seg := range strings.Split(path.Dir(p), "/") {
		if seg == "." {
			continue
		}
		dir = filepath.Join(dir, seg)
		if st, err := os.Lstat(dir); err == nil && st.Mode()&fs.ModeSymlink != 0 {
			return fmt.Errorf("%s passes through a symlink", p)
		}
	}
	if st, err := os.Lstat(filepath.Join(tree, filepath.FromSlash(p))); err == nil && st.Mode()&fs.ModeSymlink != 0 {
		return fmt.Errorf("%s is a symlink", p)
	}
	return nil
}

// commitOverlay records the overlaid files in the copy tree as its only commit, so HEAD holds
// the implementation exactly as Verify's copy holds the candidate: one parentless commit
// (kogen-coordinator Materialize), with HEAD~1 absent in both. Only the overlays' own paths are
// staged, from their bytes with no Git filters, so ignore rules and clean or eol filters cannot
// change what is committed. A copy with no repository, as in recheck, is left as it is.
func commitOverlay(tree string, overlays []controlsOverlay) error {
	if _, err := os.Stat(filepath.Join(tree, ".git")); err != nil {
		return nil
	}
	env := append(os.Environ(), "GIT_CEILING_DIRECTORIES="+filepath.Dir(tree), "GIT_CONFIG_GLOBAL="+os.DevNull,
		"GIT_CONFIG_NOSYSTEM=1", "GIT_TERMINAL_PROMPT=0",
		"GIT_AUTHOR_NAME=Kogen Verification", "GIT_AUTHOR_EMAIL=verification@kogen.invalid",
		"GIT_COMMITTER_NAME=Kogen Verification", "GIT_COMMITTER_EMAIL=verification@kogen.invalid")
	git := func(args ...string) (string, error) {
		cmd := exec.Command("git", args...)
		cmd.Dir, cmd.Env = tree, env
		var out, stderr strings.Builder
		cmd.Stdout, cmd.Stderr = &out, &stderr
		if err := cmd.Run(); err != nil {
			return "", fmt.Errorf("commit the overlaid implementation: git %s: %v: %s", args[0], err, strings.TrimSpace(stderr.String()))
		}
		return strings.TrimSpace(out.String()), nil
	}
	seen := map[string]bool{}
	for _, o := range overlays {
		for _, m := range []map[string]string{o.files, o.patches} {
			for p := range m {
				if seen[p] {
					continue
				}
				seen[p] = true
				info, err := os.Lstat(filepath.Join(tree, filepath.FromSlash(p)))
				if errors.Is(err, fs.ErrNotExist) {
					if _, err := git("update-index", "--force-remove", "--", p); err != nil {
						return err
					}
					continue
				}
				if err != nil {
					return err
				}
				id, err := git("hash-object", "-w", "--no-filters", "--", p)
				if err != nil {
					return err
				}
				mode := "100644"
				if info.Mode()&0o111 != 0 {
					mode = "100755"
				}
				if _, err := git("update-index", "--add", "--cacheinfo", mode+","+id+","+p); err != nil {
					return err
				}
			}
		}
	}
	treeID, err := git("write-tree")
	if err != nil {
		return err
	}
	commit, err := git("commit-tree", treeID, "-m", "Clean candidate verification")
	if err != nil {
		return err
	}
	_, err = git("update-ref", "HEAD", commit)
	return err
}

// writeOverlay writes each file of an implementation over the copy, creating missing
// directories, then applies each patch to its file with git apply --recount; no component of a path may
// be a symlink, and a patch may change only the file it is given for.
func writeOverlay(tree string, o controlsOverlay) error {
	paths := make([]string, 0, len(o.files))
	for p := range o.files {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	for _, p := range paths {
		if err := checkOverlayPath(tree, p); err != nil {
			return err
		}
		target := filepath.Join(tree, filepath.FromSlash(p))
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(target, []byte(o.files[p]), 0o644); err != nil {
			return err
		}
	}
	paths = paths[:0]
	for p := range o.patches {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	for _, p := range paths {
		if err := checkOverlayPath(tree, p); err != nil {
			return err
		}
		patch := o.patches[p]
		if !strings.HasSuffix(patch, "\n") {
			patch += "\n"
		}
		include := "--include=" + strings.NewReplacer(`\`, `\\`, "*", `\*`, "?", `\?`, "[", `\[`).Replace(p)
		git := func(args ...string) (string, error) {
			cmd := exec.Command("git", append([]string{"apply", "--recount", include}, args...)...)
			cmd.Dir = tree
			cmd.Env = append(os.Environ(), "GIT_CEILING_DIRECTORIES="+filepath.Dir(tree))
			cmd.Stdin = strings.NewReader(patch)
			out, err := cmd.CombinedOutput()
			return string(out), err
		}
		noChange := false
		out, err := git("--numstat", "-")
		if err == nil && strings.TrimSpace(out) == "" {
			err, out, noChange = errors.New("no change"), "the patch has no change to that file", true
		}
		if err == nil {
			out, err = git("-")
		}
		if err != nil {
			reason, failed := controlsFirstLine(out), ""
			if !noChange { // no hunk of this patch failed to apply
				failed = controlsFailedHunk(tree, p, patch, reason)
			}
			return &controlsPatchError{path: p, reason: reason, failed: failed}
		}
	}
	return nil
}

// controlsFeatureSelector is the acceptance feature argument of a run: the feature path, with
// ":<line>" appended for each witness scenario when the run is narrowed to a witness.
func controlsFeatureSelector(featurePath string, witness []project.Scenario, narrow bool) string {
	if !narrow {
		return featurePath
	}
	for _, sc := range witness {
		featurePath += fmt.Sprintf(":%d", sc.Line)
	}
	return featurePath
}

// controlsSetupError is a setup command of a run that exited with a status other than 0.
type controlsSetupError struct {
	command string
	status  int
	output  string
}

func (e *controlsSetupError) Error() string {
	return fmt.Sprintf("setup command %q exited with status %d", e.command, e.status)
}

// controlsSetupTailLines and controlsSetupTailBytes bound the setup output a setup line quotes.
const (
	controlsSetupTailLines = 5
	controlsSetupTailBytes = 600
)

// controlsSetupLine is the problem line of a wrong implementation whose setup failed: the
// command, its status and the last nonblank lines of its output on one line.
func controlsSetupLine(impl string, e *controlsSetupError) string {
	var shown []string
	for _, l := range strings.Split(e.output, "\n") {
		if l = strings.TrimSpace(l); l != "" {
			shown = append(shown, l)
		}
	}
	if len(shown) > controlsSetupTailLines {
		shown = shown[len(shown)-controlsSetupTailLines:]
	}
	tail := strings.Join(shown, " / ")
	if len(tail) > controlsSetupTailBytes {
		cut := len(tail) - controlsSetupTailBytes
		for cut < len(tail) && !utf8.RuneStart(tail[cut]) {
			cut++
		}
		tail = "..." + tail[cut:]
	}
	if tail != "" {
		tail = " (" + tail + ")"
	}
	return fmt.Sprintf("- controls.json: %s could not be set up: %s%s; choose a wrong implementation that installs and runs, so the acceptance itself rejects it", impl, e.Error(), tail)
}

// controlsExec is what runs the acceptance of a tree: the copy it runs in, the project's
// commands, and the clock the time cap is read from.
type controlsExec struct {
	s     *sys.Session
	cfg   *project.Config
	slug  string
	clock func() time.Time
	// tools are the KOGEN_NODE, KOGEN_QUINT and KOGEN_CUCUMBER values the commands get; empty
	// ones are left to the session's environment.
	tools map[string]string
	// materialize writes the tree the run starts from into the empty directory tree.
	materialize func(tree string) error
	// seedFrom is the checkout whose git-ignored paths seed the copy; empty seeds nothing.
	seedFrom string
	// acceptBound, when positive, is the longest the acceptance command may run, whatever time
	// the deadline leaves; with a zero deadline it is the only limit on that command.
	acceptBound time.Duration
	// check, when set, is the configured check command a run executes after setup instead of the
	// acceptance, within acceptBound as the acceptance is.
	check string
}

// controlsRun runs the candidate's acceptance once in a fresh copy of the candidate tree with
// the files of each overlay written over it, in order, before the time cap deadline. The run
// executes only the scenarios of expected when narrow is set, else the whole feature, and must
// report each of expected exactly once.
func (sh *shaping) controlsRun(ctx context.Context, expected []project.Scenario, narrow bool, deadline time.Time, overlays ...controlsOverlay) (controlsRunResult, error) {
	return sh.controlsRunner().run(ctx, expected, narrow, deadline, overlays...)
}

// controlsRunCheck runs the configured check command once, after setup, in a fresh copy of the
// candidate tree with the files of each overlay written over it, in order, before the time cap
// deadline.
func (sh *shaping) controlsRunCheck(ctx context.Context, command string, deadline time.Time, overlays ...controlsOverlay) (controlsRunResult, error) {
	x := sh.controlsRunner()
	x.check = command
	return x.run(ctx, nil, false, deadline, overlays...)
}

// controlsRunner runs the commands of the project in copies of the candidate tree.
func (sh *shaping) controlsRunner() controlsExec {
	tools := map[string]string{"KOGEN_NODE": sh.rd.Tools.Node, "KOGEN_QUINT": sh.rd.Tools.Quint, "KOGEN_CUCUMBER": sh.rd.Tools.Cucumber}
	return controlsExec{s: sh.s, cfg: sh.cfg, slug: sh.slug, clock: sh.ev.clock, tools: tools, seedFrom: sh.root,
		materialize: func(tree string) error {
			_, err := sh.repo.Materialize(sh.ready.CandidateTree, tree)
			return err
		}}
}

func (x controlsExec) run(ctx context.Context, expected []project.Scenario, narrow bool, deadline time.Time, overlays ...controlsOverlay) (controlsRunResult, error) {
	var res controlsRunResult
	base := sys.TmpPath("kogen-wrong-implementation")
	defer os.RemoveAll(base)
	tree, kit := filepath.Join(base, "tree"), filepath.Join(base, "kit")
	if err := os.MkdirAll(kit, 0o755); err != nil {
		return res, err
	}
	preload, report := filepath.Join(kit, "preload.js"), filepath.Join(kit, "report.ndjson")
	if err := os.WriteFile(preload, []byte(controlsPreload), 0o644); err != nil {
		return res, err
	}
	if err := x.materialize(tree); err != nil {
		return res, err
	}
	if x.seedFrom != "" {
		_ = verify.SeedIgnored(x.seedFrom, tree)
	}
	res.roots = []string{tree}
	if resolved := resolvedPath(tree); resolved != tree {
		res.roots = append(res.roots, resolved)
	}
	for _, o := range overlays {
		if err := writeOverlay(tree, o); err != nil {
			errors.As(err, &res.patch)
			return res, nil
		}
	}
	if len(overlays) > 0 {
		if err := commitOverlay(tree, overlays); err != nil {
			return res, err
		}
	}
	env := map[string]string{}
	for k, v := range x.tools {
		if v != "" {
			env[k] = v
		}
	}
	// command runs one command in the copy within the time that remains; ran is false when the
	// time cap ended it or left no time to start it.
	var lastOutput string
	command := func(cmd string, extra map[string]string, bound time.Duration) (status int, ran bool, err error) {
		var remaining time.Duration
		if !deadline.IsZero() {
			if remaining = deadline.Sub(x.clock()); remaining <= 0 {
				res.cutOff = true
				return 0, false, nil
			}
		}
		if bound > 0 && (remaining == 0 || bound < remaining) {
			remaining = bound
		}
		opts := sys.Options{Env: map[string]string{}, Timeout: remaining, Context: ctx, KillGroupOnExit: true}
		for k, v := range env {
			opts.Env[k] = v
		}
		for k, v := range extra {
			opts.Env[k] = v
		}
		r, err := x.s.RunContext(ctx, cmd, tree, opts)
		if err != nil {
			return 0, false, err
		}
		if r.TimedOut {
			res.cutOff = true
			return 0, false, nil
		}
		lastOutput = r.Output
		return r.Status, true, nil
	}
	for _, cmd := range x.cfg.Setup {
		status, ran, err := command(cmd, nil, 0)
		if err != nil || !ran {
			return res, err
		}
		if status != 0 {
			return res, &controlsSetupError{command: cmd, status: status, output: lastOutput}
		}
	}
	if x.check != "" {
		status, ran, err := command(x.check, nil, x.acceptBound)
		if err != nil || !ran {
			return res, err
		}
		res.check, res.checkRan, res.checkStatus, res.checkOutput = x.check, true, status, lastOutput
		return res, nil
	}
	if x.cfg.Acceptance == nil || x.cfg.Acceptance.Run == "" {
		return res, nil
	}
	nodeOptions := "--require " + controlsEnvPath(preload)
	if existing := x.s.Getenv("NODE_OPTIONS"); existing != "" {
		nodeOptions += " " + existing
	}
	status, ran, err := command(x.cfg.Acceptance.Run, map[string]string{
		"KOGEN_ACCEPTANCE_FEATURES": controlsFeatureSelector(project.FeaturePath(x.slug), expected, narrow),
		"KOGEN_ACCEPTANCE_REPORT":   report,
		"NODE_OPTIONS":              nodeOptions,
	}, x.acceptBound)
	if err != nil || !ran {
		return res, err
	}
	res.accept, res.acceptStatus, res.acceptOutput = x.cfg.Acceptance.Run, status, lastOutput
	text, err := os.ReadFile(report)
	if err != nil {
		return res, nil
	}
	res.cases, res.complete = readControlsReport(text, expected)
	return res, nil
}

// ---- the judgement ----

// controlsStepLabel is the step line a case's first unpassed step is at.
func controlsStepLabel(st *controlsStep, feature []string) string {
	if st != nil && st.line >= 1 && st.line <= len(feature) {
		return normalizeWhitespace(feature[st.line-1])
	}
	return "a hook"
}

// controlsFirstLine is the first line of a failure message, normalized.
func controlsFirstLine(message string) string {
	return normalizeWhitespace(strings.SplitN(strings.TrimLeft(message, "\r\n"), "\n", 2)[0])
}

var controlsFrameLocation = regexp.MustCompile(`^(.*):(\d+):(\d+)$`)

// controlsFrame is the location the first stack frame of a stack trace names, relative to the
// copy when it is under it, and whether it is one of the step files. Frames inside Node itself
// (node:internal/..., node:assert) are passed over: a step that constructs its own AssertionError
// gets a stack whose first frame is Node's AssertionError constructor, with the step file next.
// When every frame is inside Node, the first one is the location and it is not a step file.
func controlsFrame(stack string, roots, stepFiles []string) (location string, inStepFile bool) {
	first := ""
	for _, l := range strings.Split(stack, "\n") {
		frame, ok := strings.CutPrefix(strings.TrimLeft(l, " \t"), "at ")
		if !ok {
			continue
		}
		frame = strings.TrimSpace(frame)
		if strings.HasSuffix(frame, ")") {
			if i := strings.LastIndex(frame, " ("); i >= 0 {
				frame = frame[i+2 : len(frame)-1]
			}
		}
		frame = strings.TrimPrefix(frame, "file://")
		file, tail := frame, ""
		if m := controlsFrameLocation.FindStringSubmatch(frame); m != nil {
			file, tail = m[1], ":"+m[2]+":"+m[3]
		}
		if strings.HasPrefix(file, "node:") {
			if first == "" {
				first = file + tail
			}
			continue
		}
		for _, root := range roots {
			if rel, ok := strings.CutPrefix(file, root+string(filepath.Separator)); ok {
				file = rel
				break
			}
		}
		return file + tail, slices.Contains(stepFiles, file)
	}
	if first != "" {
		return first, false
	}
	return "an unknown location", false
}

// controlsJudge decides, for one wrong implementation and the scenario instance sc of it, the
// first rule (2 to 5) that fails and the reason; rule 0 means the run is evidence so far.
func controlsJudge(w controlsImpl, sc project.Scenario, c *controlsCase, stepLines []int, feature []string, run controlsRunResult, stepFiles []string) (int, string) {
	if c.status() != "failed" {
		return 2, fmt.Sprintf("wrong implementation \"%s\" passes scenario \"%s\"", w.name, normalizeWhitespace(sc.Name))
	}
	first := c.firstUnpassed()
	if first.line == 0 || !slices.Contains(stepLines, first.line) {
		return 3, fmt.Sprintf("wrong implementation \"%s\" fails scenario \"%s\" at \"%s\", not at \"%s\"", w.name, normalizeWhitespace(sc.Name), controlsStepLabel(first, feature), w.step)
	}
	if first.kind != "AssertionError" {
		kind := first.kind
		if kind == "" {
			kind = "Error"
		}
		return 4, fmt.Sprintf("wrong implementation \"%s\" fails scenario \"%s\" without an assertion: %s: %s", w.name, normalizeWhitespace(sc.Name), kind, controlsFailureMessage(first.message))
	}
	if location, ok := controlsFrame(first.stack, run.roots, stepFiles); !ok {
		return 5, fmt.Sprintf("wrong implementation \"%s\" fails scenario \"%s\" with an assertion thrown outside the Intent's step files, at %s", w.name, normalizeWhitespace(sc.Name), location)
	}
	return 0, ""
}

// controlsPropertyLine is the refusal line of a problem with a property.
func controlsPropertyLine(p propertyReport, reason string) string {
	return fmt.Sprintf("- %s (%s) | request: %s | problem: %s", normalizeWhitespace(p.property), p.kind, normalizeWhitespace(p.request), reason)
}

// controlsUnnamedReason is the reason for a property that no wrong implementation names a
// scenario of (or, for a kept property, a configured check that witnesses it): the plain reason
// and one sentence saying what to add.
func controlsUnnamedReason(kind string) string {
	if kind == "kept" {
		return "no wrong implementation in controls.json names a scenario of it or a configured check that witnesses it. " +
			"Add a wrong implementation to controls.json that breaks this unchanged behaviour and names a scenario of it and the step line that must reject it, or a configured check that fails with it in place."
	}
	return "no wrong implementation in controls.json names a scenario of it. Add a wrong implementation to controls.json that gets this property wrong and names a scenario of it and the step line that must reject it."
}

// controlsKeptCheckFix is how a fix line offers a kept property the witness of a configured check.
const controlsKeptCheckFix = `; or, when a configured check of .kogen/project.yaml already protects this behaviour, give the wrong implementation "check" (that check's name; it must fail with the wrong implementation and pass with the correct one) and "property" (this property's name) instead of "scenario" and "step"`

// controlsUnnamedFix is the fix line that follows the problem line of a property no wrong
// implementation names a scenario of: it quotes the scenarios the review declared for the
// property (at most three, then the count of the rest), or says to add one when none is declared.
func controlsUnnamedFix(p controlsProp, scenarios []project.Scenario) string {
	const step = "whose step is the Then step that fails when the behaviour is broken"
	name := normalizeWhitespace(p.report.property)
	var quoted []string
	for _, k := range p.scenarios {
		if k >= 0 && k < len(scenarios) {
			quoted = append(quoted, fmt.Sprintf("\"%s\"", normalizeWhitespace(scenarios[k].Name)))
		}
	}
	if len(quoted) == 0 {
		fix := fmt.Sprintf("- fix for property %s: add a scenario for it to acceptance.feature, then add a wrong implementation to controls.json whose scenario is that scenario and %s", name, step)
		if p.report.kind == "kept" {
			fix += controlsKeptCheckFix
		}
		return fix
	}
	which := quoted[0]
	switch {
	case len(quoted) > 3:
		which = fmt.Sprintf("one of %s and %d more", strings.Join(quoted[:3], ", "), len(quoted)-3)
	case len(quoted) > 1:
		which = fmt.Sprintf("one of %s and %s", strings.Join(quoted[:len(quoted)-1], ", "), quoted[len(quoted)-1])
	}
	fix := fmt.Sprintf("- fix for property %s: add a wrong implementation to controls.json whose scenario is %s and %s", name, which, step)
	if p.report.kind == "kept" {
		fix += "; the wrong implementation must break the kept behaviour" + controlsKeptCheckFix
	}
	return fix
}

// countProblemLines is the number of lines that are not fix lines.
func countProblemLines(lines []string) int {
	n := 0
	for _, l := range lines {
		if !strings.HasPrefix(l, "- fix for ") {
			n++
		}
	}
	return n
}

// controlsJudgeAll are the problem lines of the properties no wrong implementation is evidence
// for, given the run results of every implementation (index 0 is the correct one, which ran the
// whole feature; each wrong one ran only its witness).
func controlsJudgeAll(props []controlsProp, cf *controlsFile, scenarios []project.Scenario, feature []string, runs []controlsRunResult, stepFiles []string) []string {
	var lines []string
	for _, p := range props {
		inP := map[int]bool{}
		for _, k := range p.scenarios {
			inP[k] = true
		}
		satisfied := false
		var reasons []string
		for wi, w := range cf.wrong {
			if w.check != "" {
				if p.report.kind != "kept" || w.property != normalizeWhitespace(p.report.property) {
					continue
				}
				if why := controlsCheckJudge(w, runs[wi+1]); why != "" {
					reasons = append(reasons, why)
					continue
				}
				satisfied = true
				break
			}
			var instances []int
			for _, k := range controlsWitness(scenarios, w, feature) {
				if inP[k] {
					instances = append(instances, k)
				}
			}
			if len(instances) == 0 {
				continue
			}
			run := runs[wi+1]
			if !run.complete {
				reasons = append(reasons, fmt.Sprintf("wrong implementation \"%s\": its run did not report every scenario as passed or failed", w.name))
				continue
			}
			bestRule, reason := -1, ""
			for _, k := range instances {
				rule, why := controlsJudge(w, scenarios[k], run.cases[scenarios[k].Line], controlsStepLines(scenarios[k], w.step, feature), feature, run, stepFiles)
				if rule == 0 {
					bestRule, reason = 0, ""
					break
				}
				if rule > bestRule {
					bestRule, reason = rule, why
				}
			}
			if bestRule == 0 {
				satisfied = true
				break
			}
			reasons = append(reasons, reason)
		}
		if satisfied {
			continue
		}
		unnamed := len(reasons) == 0
		if unnamed {
			reasons = []string{controlsUnnamedReason(p.report.kind)}
		}
		for _, r := range reasons {
			lines = append(lines, controlsPropertyLine(p.report, r))
		}
		if unnamed {
			lines = append(lines, controlsUnnamedFix(p, scenarios))
		}
	}
	return lines
}

// controlsCheckJudge is why the run of a wrong implementation that a configured check witnesses is
// not evidence for its property; empty when the check ran and failed with it in place.
func controlsCheckJudge(w controlsImpl, run controlsRunResult) string {
	switch {
	case !run.checkRan:
		return fmt.Sprintf("wrong implementation \"%s\": configured check \"%s\" did not run", w.name, w.check)
	case run.checkStatus == 0:
		return fmt.Sprintf("wrong implementation \"%s\" passes configured check \"%s\"", w.name, w.check)
	}
	return ""
}

// controlsOutputLine is the first line of output that is not blank, normalized.
func controlsOutputLine(output string) string {
	for _, l := range strings.Split(output, "\n") {
		if l = normalizeWhitespace(l); l != "" {
			return l
		}
	}
	return ""
}

// controlsCheckEntryLines are the problem lines of the wrong implementations that a configured
// check witnesses and that name no kept property of the review: only a kept property, named as the
// review names it, may be witnessed by a configured check.
func controlsCheckEntryLines(cf *controlsFile, review []propertyReport) []string {
	var kept []string
	for _, p := range review {
		if q := fmt.Sprintf("\"%s\"", normalizeWhitespace(p.property)); p.kind == "kept" && !slices.Contains(kept, q) {
			kept = append(kept, q)
		}
	}
	known := "the review names no kept property"
	if len(kept) > 0 {
		known = "the kept properties of the review are " + strings.Join(kept, ", ")
	}
	var lines []string
	for _, w := range cf.wrong {
		if w.check == "" {
			continue
		}
		named := func(kind string) func(p propertyReport) bool {
			return func(p propertyReport) bool {
				return normalizeWhitespace(p.property) == w.property && (kind == "" || p.kind == kind)
			}
		}
		if slices.ContainsFunc(review, named("kept")) {
			continue
		}
		if i := slices.IndexFunc(review, named("")); i >= 0 {
			lines = append(lines, controlsPropertyLine(review[i], fmt.Sprintf("wrong implementation \"%s\" names configured check \"%s\" as its witness, but a configured check may witness only a kept property; name a scenario of this property and the step line that must reject the wrong implementation instead", w.name, w.check)))
			continue
		}
		lines = append(lines, fmt.Sprintf("- controls.json: wrong implementation \"%s\": property \"%s\" is not a property of the contract review; name the kept property the configured check witnesses exactly as the review names it (%s)", w.name, w.property, known))
	}
	return lines
}

// controlsCheckUnreachable are the problem lines of the kept properties that a wrong implementation
// witnesses with the configured check named check, which failed with the correct implementation
// alone in place.
func controlsCheckUnreachable(review []propertyReport, cf *controlsFile, check string, correct controlsRunResult) []string {
	detail := controlsOutputLine(correct.checkOutput)
	if detail == "" {
		detail = fmt.Sprintf("exit code %d without output", correct.checkStatus)
	}
	reason := fmt.Sprintf("no pass is reachable: with the correct implementation in place, configured check \"%s\" fails: %s", check, detail)
	var lines, done []string
	for _, w := range cf.wrong {
		if w.check != check || slices.Contains(done, w.property) {
			continue
		}
		done = append(done, w.property)
		if i := slices.IndexFunc(review, func(p propertyReport) bool { return p.kind == "kept" && normalizeWhitespace(p.property) == w.property }); i >= 0 {
			lines = append(lines, controlsPropertyLine(review[i], reason))
		}
	}
	return lines
}

// controlsUnreachable are the problem lines of the checked properties with a scenario that did
// not pass in the correct run.
func controlsUnreachable(props []controlsProp, scenarios []project.Scenario, feature []string, correct controlsRunResult) []string {
	var lines []string
	for _, p := range props {
		reason := ""
		if !correct.complete {
			reason = "no pass is reachable: with the correct implementation in place, the run did not report every scenario as passed or failed"
		} else {
			for _, k := range p.scenarios {
				c := correct.cases[scenarios[k].Line]
				if c.status() == "passed" {
					continue
				}
				first := c.firstUnpassed()
				message := ""
				if first != nil {
					message = controlsFailureMessage(first.message)
				}
				reason = fmt.Sprintf("no pass is reachable: with the correct implementation in place, scenario \"%s\" fails at \"%s\": %s",
					normalizeWhitespace(scenarios[k].Name), controlsStepLabel(first, feature), message)
				break
			}
		}
		if reason != "" {
			lines = append(lines, controlsPropertyLine(p.report, reason))
		}
	}
	return lines
}

// referenceFailureLines are the lines that tell the shaper its reference or its test is at fault,
// given the correct run of a candidate whose checked properties it did not pass: the failing
// command, its exit code and the first failing assertion lines. They are nil when the correct run
// passed every scenario of the checked properties.
func referenceFailureLines(props []controlsProp, scenarios []project.Scenario, feature []string, correct controlsRunResult) []string {
	evidence := ""
	if correct.complete {
		for _, p := range props {
			for _, k := range p.scenarios {
				c := correct.cases[scenarios[k].Line]
				if c.status() == "passed" {
					continue
				}
				first := c.firstUnpassed()
				message := ""
				if first != nil {
					message = controlsFailureMessage(first.message)
				}
				evidence = fmt.Sprintf("first failing assertion lines (scenario \"%s\", at \"%s\"): %s",
					normalizeWhitespace(scenarios[k].Name), controlsStepLabel(first, feature), message)
				break
			}
			if evidence != "" {
				break
			}
		}
	} else if len(props) > 0 {
		var lines []string
		for _, l := range strings.Split(correct.acceptOutput, "\n") {
			if l = normalizeWhitespace(l); l != "" && len(lines) < 3 {
				lines = append(lines, l)
			}
		}
		evidence = "the run did not report every scenario as passed or failed; first output lines: " + strings.Join(lines, " | ")
	}
	if evidence == "" || correct.accept == "" {
		return nil
	}
	return []string{
		fmt.Sprintf("Reference failure: the acceptance command `%s` exited with exit code %d with the correct implementation of controls.json in place.", normalizeWhitespace(correct.accept), correct.acceptStatus),
		evidence,
		"The reference (the \"correct\" implementation of controls.json) or the test is at fault, not the product: repair it so that every scenario passes with the correct implementation in place.",
	}
}

// ---- the check ----

// wrongHeadline is the first line of the wrong-implementation part of a refusal of n problems.
func wrongHeadline(n int, slug string, seconds int) string {
	return fmt.Sprintf("Wrong-implementation check: %d problem(s) with whether acceptance rejects a wrong implementation of each property the request asks for; nothing was published. "+
		"For each property the request or the answers ask for that a step can observe, %s/controls.json supplies a correct implementation, with which every scenario of the property must pass, and wrong implementations, each naming a scenario and the step of it that must reject it. "+
		"At least one wrong implementation of each property must fail that step with an AssertionError thrown by a step file the Intent lists under Acceptance, after the earlier steps of that scenario passed. "+
		"Kogen runs the candidate's acceptance once per implementation in an isolated copy, at most %d runs and %d seconds per candidate. "+
		"Make the steps assert the property, or supply a plausible wrong implementation that only gets the property wrong; resubmitting this candidate unchanged is refused again.",
		n, project.IntentDir(slug), controlsRunLimit(), seconds)
}

// wrongImplementationCheck runs the candidate's acceptance against the implementations of its
// controls.json, for the checked properties of the review. It returns the refusal, empty when
// the candidate may go on. It makes no model request.
func (sh *shaping) wrongImplementationCheck(ctx context.Context, hash string) (contractConfirmed, error) {
	if expOn("SH-079") {
		return contractConfirmed{}, nil
	}
	if sh.ready == nil || (len(sh.reviewProps) == 0 && len(sh.requiredControls) == 0) {
		return contractConfirmed{}, nil
	}
	featureBytes, err := os.ReadFile(filepath.Join(sh.root, project.FeaturePath(sh.slug)))
	if err != nil {
		return contractConfirmed{}, err
	}
	scenarios, err := project.ParseGherkin(string(featureBytes))
	if err != nil {
		return contractConfirmed{}, err
	}
	props := sh.checkedControlProps(scenarios)
	if len(props) == 0 && len(sh.requiredControls) == 0 {
		return contractConfirmed{}, nil
	}
	intent, err := project.ReadIntent(sh.root, sh.slug, nil)
	if err != nil {
		return contractConfirmed{}, err
	}
	timeCap := controlsTimeCap
	seconds := int(timeCap / time.Second)
	feature := strings.Split(string(featureBytes), "\n")
	stepFiles := intent.StepFiles()

	if raw, err := os.ReadFile(filepath.Join(sh.root, project.IntentDir(sh.slug), "controls.json")); err == nil {
		var top map[string]any
		if json.Unmarshal(raw, &top) == nil {
			if reason, problems, isDeferred := controlsDeferral(top); isDeferred && len(problems) == 0 && len(sh.requiredControls) == 0 {
				sh.ev.Record(map[string]any{"event": "wrong_implementation_check", "package": hash, "result": "deferred", "runs": 0,
					"seconds": 0, "problems": []string{}, "controls": "deferred", "controls_reason": reason})
				return contractConfirmed{}, nil
			}
		}
	}

	started := 0
	begin := sh.ev.clock()
	lines, controls, plan, err := sh.controlsCheck(ctx, intent, scenarios, feature, stepFiles, props, timeCap, &started)
	if err != nil {
		return contractConfirmed{}, err
	}
	if len(lines) > 0 {
		for _, req := range sh.requiredControls {
			for _, name := range req.names {
				if !slices.ContainsFunc(controls, func(e controlsEvidence) bool { return e.Name == name }) && !strings.Contains(strings.Join(lines, " "), name) {
					lines = append(lines, fmt.Sprintf("- required executable control %q was not preflighted", name))
				}
			}
		}
	}
	result := "clean"
	var confirmed contractConfirmed
	if len(lines) > 0 {
		result = "refused"
		confirmed = contractConfirmed{wrong: lines, wrongHeadline: wrongHeadline(countProblemLines(lines), sh.slug, seconds)}
	}
	recorded := lines
	if recorded == nil {
		recorded = []string{}
	}
	event := map[string]any{"event": "wrong_implementation_check", "package": hash, "result": result, "runs": started,
		"seconds": int(sh.ev.clock().Sub(begin).Seconds()), "problems": recorded, "controls": controls}
	confirmed.reference = plan.reference
	if plan.runs > 0 {
		event["time_cap_seconds"], event["planned_runs"] = plan.seconds, plan.runs
	}
	sh.ev.Record(event)
	return confirmed, nil
}

// controlsEvidence is the target step and assertion evidence of a wrong implementation that was run.
type controlsEvidence struct {
	Name       string `json:"name"`
	Scenario   string `json:"scenario"`
	Step       string `json:"step"`
	FailedStep string `json:"failed_step"`
	Assertion  string `json:"assertion"`
	Location   string `json:"location"`
	// Check and Property are set for a wrong implementation that a configured check witnesses.
	Check    string `json:"check,omitempty"`
	Property string `json:"property,omitempty"`
}

// controlsEvidenceOf is the evidence of a wrong implementation from its witness run: the first
// unpassed step of the first witness scenario the judgement accepts, else of the first witness
// scenario; the failure fields are empty when no step failed.
func controlsEvidenceOf(w controlsImpl, scenarios []project.Scenario, feature []string, run controlsRunResult, stepFiles []string) controlsEvidence {
	ev := controlsEvidence{Name: w.name, Scenario: w.scenario, Step: w.step}
	if w.check != "" {
		ev.Check, ev.Property = w.check, w.property
		if run.checkRan && run.checkStatus != 0 {
			ev.Assertion = controlsOutputLine(run.checkOutput)
		}
		return ev
	}
	witness := controlsWitness(scenarios, w, feature)
	var chosen *controlsCase
	for i, k := range witness {
		c := run.cases[scenarios[k].Line]
		if i == 0 {
			chosen = c
		}
		if rule, _ := controlsJudge(w, scenarios[k], c, controlsStepLines(scenarios[k], w.step, feature), feature, run, stepFiles); rule == 0 {
			chosen = c
			break
		}
	}
	if first := chosen.firstUnpassed(); first != nil {
		ev.FailedStep = controlsStepLabel(first, feature)
		ev.Assertion = controlsFirstLine(first.message)
		if first.stack != "" {
			ev.Location, _ = controlsFrame(first.stack, run.roots, stepFiles)
		}
	}
	return ev
}

// controlsPlan is the time cap and the planned runs of a check that planned runs.
type controlsPlan struct {
	seconds, runs int
	// reference are the lines that name a failing reference; nil unless the correct run failed.
	reference []string
}

// controlsCheckRuns counts the runs of configured checks: each named check once with the
// correct implementation alone, and each wrong implementation that a check witnesses.
func controlsCheckRuns(cf *controlsFile) int {
	n := len(controlsWitnessChecks(cf))
	for _, w := range cf.wrong {
		if w.check != "" {
			n++
		}
	}
	return n
}

// controlsCandidateCap is the time cap of a candidate: controlsCapFor of its planned runs, plus
// controlsTimePerCheckRun for each configured-check run.
func controlsCandidateCap(base time.Duration, cf *controlsFile) time.Duration {
	n := 1 + len(cf.wrong) + len(controlsWitnessChecks(cf))
	return controlsCapFor(base, n) + time.Duration(controlsCheckRuns(cf))*controlsTimePerCheckRun
}

// controlsCapFor is the time cap of a candidate of n planned runs: the larger of the base and
// the time per planned run.
func controlsCapFor(base time.Duration, n int) time.Duration {
	return max(base, time.Duration(n)*controlsTimePerRun)
}

// controlsLines are the problem lines of the wrong-implementation check, nil when it is clean,
// and the evidence of each wrong implementation that was run. base is the base of the time cap.
func (sh *shaping) controlsLines(ctx context.Context, intent *project.Intent, scenarios []project.Scenario, feature, stepFiles []string, props []controlsProp, base time.Duration, started *int) ([]string, []controlsEvidence, error) {
	lines, evidence, _, err := sh.controlsCheck(ctx, intent, scenarios, feature, stepFiles, props, base, started)
	return lines, evidence, err
}

// controlsFinishedRejected are the problem lines of the finished wrong implementations the
// judgement rejects (rules 2 to 5), given the runs finished so far (index 0 is the correct one).
func controlsFinishedRejected(props []controlsProp, cf *controlsFile, scenarios []project.Scenario, feature []string, runs []controlsRunResult, stepFiles []string) []string {
	var lines []string
	for _, p := range props {
		inP := map[int]bool{}
		for _, k := range p.scenarios {
			inP[k] = true
		}
		for wi, w := range cf.wrong {
			if w.check != "" {
				if wi+1 < len(runs) && runs[wi+1].checkRan && p.report.kind == "kept" && w.property == normalizeWhitespace(p.report.property) {
					if why := controlsCheckJudge(w, runs[wi+1]); why != "" {
						lines = append(lines, controlsPropertyLine(p.report, why))
					}
				}
				continue
			}
			if wi+1 >= len(runs) || !runs[wi+1].complete {
				continue
			}
			run := runs[wi+1]
			bestRule, reason, any := -1, "", false
			for _, k := range controlsWitness(scenarios, w, feature) {
				if !inP[k] {
					continue
				}
				any = true
				rule, why := controlsJudge(w, scenarios[k], run.cases[scenarios[k].Line], controlsStepLines(scenarios[k], w.step, feature), feature, run, stepFiles)
				if rule == 0 {
					bestRule = 0
					break
				}
				if rule > bestRule {
					bestRule, reason = rule, why
				}
			}
			if any && bestRule > 0 {
				lines = append(lines, controlsPropertyLine(p.report, reason))
			}
		}
	}
	return lines
}

// controlsFile reads the candidate's controls.json. The problem lines are those that need no
// run: the file does not exist, or it violates the schema parseControls enforces.
func (sh *shaping) controlsFile(intent *project.Intent, scenarios []project.Scenario, feature []string) (*controlsFile, []string, error) {
	rel := project.IntentDir(sh.slug) + "/controls.json"
	raw, err := os.ReadFile(filepath.Join(sh.root, rel))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, []string{fmt.Sprintf(`- controls.json: %s does not exist; write it as {"correct":{"files":{"<path>":"<content>","<large path>":{"patch":"<unified diff>"}}},"wrong":[{"name":"<name>","scenario":"<scenario>","step":"<step line>","files":{"<path>":"<content>"}}]}, or, only when the correct implementation is too large to write within the shaping budget, {"deferred":"<reason>"}`, rel)}, nil
	}
	if err != nil {
		return nil, nil, err
	}
	rules := controlsRules{acceptance: intent.Acceptance, protect: sh.cfg.Protect, checks: controlsCheckNames(sh.cfg)}
	if sh.cfg.Acceptance != nil {
		rules.steps = sh.cfg.Acceptance.StepsDir
	}
	cf, problems := parseControls(raw, scenarios, feature, rules)
	if expOn("SH-080") && cf != nil {
		cf.wrong = sh.firstWrongPerProperty(cf.wrong, scenarios, feature)
	}
	return cf, problems, nil
}

// controlsCheckNames are the names of the configured checks of cfg.
func controlsCheckNames(cfg *project.Config) []string {
	var out []string
	for _, c := range cfg.Checks {
		out = append(out, c.Name)
	}
	return out
}

// controlsCheckCommand is the command of the configured check of cfg that name names.
func controlsCheckCommand(cfg *project.Config, name string) string {
	for _, c := range cfg.Checks {
		if normalizeWhitespace(c.Name) == name {
			return c.Run
		}
	}
	return ""
}

// controlsWitnessChecks are the configured checks the wrong implementations of cf name, each once,
// in order.
func controlsWitnessChecks(cf *controlsFile) []string {
	var out []string
	for _, w := range cf.wrong {
		if w.check != "" && !slices.Contains(out, w.check) {
			out = append(out, w.check)
		}
	}
	return out
}

// controlsCheckWitnessed are the normalized names of the properties that a wrong implementation of
// the candidate's controls.json witnesses with a configured check, read leniently: whether that
// witness holds is for the wrong-implementation check to decide.
func (sh *shaping) controlsCheckWitnessed() map[string]bool {
	out := map[string]bool{}
	raw, err := os.ReadFile(filepath.Join(sh.root, project.IntentDir(sh.slug), "controls.json"))
	if err != nil {
		return out
	}
	var top struct {
		Wrong []map[string]any `json:"wrong"`
	}
	if json.Unmarshal(raw, &top) != nil {
		return out
	}
	for _, m := range top.Wrong {
		check, _ := m["check"].(string)
		property, _ := m["property"].(string)
		if _, scenario := m["scenario"]; !scenario && strings.TrimSpace(check) != "" && strings.TrimSpace(property) != "" {
			out[normalizeWhitespace(property)] = true
		}
	}
	return out
}

// withControlsProblems adds to the refusal of a contract review with confirmed findings the
// controls.json problems that need no run, when the review has a counted observable property: they
// follow the findings under the wrong-implementation headline. It starts no run.
func (sh *shaping) withControlsProblems(confirmed contractConfirmed) (contractConfirmed, error) {
	if sh.ready == nil || len(sh.reviewProps) == 0 || confirmed.empty() || len(confirmed.wrong) > 0 {
		return confirmed, nil
	}
	featureBytes, err := os.ReadFile(filepath.Join(sh.root, project.FeaturePath(sh.slug)))
	if err != nil {
		return confirmed, err
	}
	scenarios, err := project.ParseGherkin(string(featureBytes))
	if err != nil {
		return confirmed, err
	}
	if len(sh.checkedControlProps(scenarios)) == 0 {
		return confirmed, nil
	}
	intent, err := project.ReadIntent(sh.root, sh.slug, nil)
	if err != nil {
		return confirmed, err
	}
	_, lines, err := sh.controlsFile(intent, scenarios, strings.Split(string(featureBytes), "\n"))
	if err != nil || len(lines) == 0 {
		return confirmed, err
	}
	confirmed.wrong = lines
	confirmed.wrongHeadline = wrongHeadline(countProblemLines(lines), sh.slug, int(controlsTimeCap/time.Second))
	return confirmed, nil
}

// controlsRunCap returns the existing refusal when the executable set exceeds the cap.
func controlsRunCap(cf *controlsFile) []string {
	checks := len(controlsWitnessChecks(cf))
	n := 1 + len(cf.wrong) + checks
	if n > controlsRunLimit() && checks > 0 {
		return []string{fmt.Sprintf("- run cap: this candidate needs %d runs (the correct implementation, %d configured check(s) with the correct implementation alone and %d wrong ones), above the cap of %d runs per candidate; nothing was run. Supply at most %d wrong implementations.", n, checks, len(cf.wrong), controlsRunLimit(), controlsRunLimit()-1-checks)}
	}
	if n > controlsRunLimit() {
		return []string{fmt.Sprintf("- run cap: this candidate needs %d runs (the correct implementation and %d wrong ones), above the cap of %d runs per candidate; nothing was run. Supply at most %d wrong implementations.", n, len(cf.wrong), controlsRunLimit(), controlsRunLimit()-1)}
	}
	return nil
}

// submissionControlsRunCap only admits a count from a manifest valid against the submitted package.
func (sh *shaping) submissionControlsRunCap() []string {
	intent, err := project.ReadIntent(sh.root, sh.slug, nil)
	if err != nil {
		return nil
	}
	feature, err := os.ReadFile(filepath.Join(sh.root, project.FeaturePath(sh.slug)))
	if err != nil {
		return nil
	}
	scenarios, err := project.ParseGherkin(string(feature))
	if err != nil {
		return nil
	}
	cf, problems, err := sh.controlsFile(intent, scenarios, strings.Split(string(feature), "\n"))
	if err != nil || len(problems) > 0 || cf == nil || cf.deferred != "" {
		return nil
	}
	return controlsRunCap(cf)
}

// controlsCheck is controlsLines with the time cap and the planned runs it applied.
func (sh *shaping) controlsCheck(ctx context.Context, intent *project.Intent, scenarios []project.Scenario, feature, stepFiles []string, props []controlsProp, base time.Duration, started *int) ([]string, []controlsEvidence, controlsPlan, error) {
	var plan controlsPlan
	cf, lines, err := sh.controlsFile(intent, scenarios, feature)
	if err != nil {
		return nil, nil, plan, err
	}
	if len(lines) > 0 {
		if len(sh.requiredControls) > 0 {
			lines = append([]string{"- required executable controls: supply and preflight the required controls"}, lines...)
		}
		return lines, []controlsEvidence{}, plan, nil
	}
	if cf.deferred != "" {
		if len(sh.requiredControls) > 0 {
			return []string{"- required executable controls: deferral is not permitted; supply and preflight the required controls"}, []controlsEvidence{}, plan, nil
		}
		return nil, []controlsEvidence{}, plan, nil
	}
	for _, req := range sh.requiredControls {
		if len(cf.wrong) == 0 {
			return []string{"- required executable controls: supply a nonempty qualifying wrong set"}, []controlsEvidence{}, plan, nil
		}
		for _, name := range req.names {
			if !slices.ContainsFunc(cf.wrong, func(w controlsImpl) bool { return w.name == name }) {
				lines = append(lines, fmt.Sprintf("- required executable control %q is missing", name))
			}
		}
	}
	if len(lines) > 0 {
		return lines, []controlsEvidence{}, plan, nil
	}
	if lines := controlsRunCap(cf); len(lines) > 0 {
		return lines, []controlsEvidence{}, plan, nil
	}
	if lines := controlsCheckEntryLines(cf, sh.reviewProps); len(lines) > 0 {
		return lines, []controlsEvidence{}, plan, nil
	}
	// Each configured check a wrong implementation names also runs once with the correct
	// implementation alone, right after the correct run, and must pass.
	checkNames := controlsWitnessChecks(cf)
	n := 1 + len(cf.wrong) + len(checkNames)
	checkRuns := controlsCheckRuns(cf)
	timeCap := controlsCandidateCap(base, cf)
	seconds := int(timeCap / time.Second)
	plan = controlsPlan{seconds: seconds, runs: n}
	begin := sh.ev.clock()
	deadline := begin.Add(timeCap)
	evidence := []controlsEvidence{}
	var correctTook time.Duration
	runs := make([]controlsRunResult, 0, n)
	// Only the trusted qualification fixture can opt in, and only for exactly two
	// wrong witnesses. The full reference is always a batch of one.
	paired := sh.trialWrongPair && len(cf.wrong) == 2
	timeLine := func(completed int) []string {
		line := fmt.Sprintf("- time cap: the runs exceeded the total time cap of %d seconds per candidate (%d planned runs; the cap is the larger of %d seconds and %d seconds per planned run) after %d of %d runs completed; the check stopped.",
			seconds, n, int(base/time.Second), int(controlsTimePerRun/time.Second), completed, n)
		if checkRuns > 0 {
			line = fmt.Sprintf("- time cap: the runs exceeded the total time cap of %d seconds per candidate (%d planned runs; the cap is the larger of %d seconds and %d seconds per planned run, plus %d seconds for each of %d configured-check runs) after %d of %d runs completed; the check stopped.",
				seconds, n, int(base/time.Second), int(controlsTimePerRun/time.Second), int(controlsTimePerCheckRun/time.Second), checkRuns, completed, n)
		}
		rejected := controlsFinishedRejected(props, cf, scenarios, feature, runs, stepFiles)
		if paired {
			// Wall time divided by completed runs is not an arm duration when they overlap.
			return append([]string{line}, rejected...)
		}
		average := 0
		if completed > 0 {
			average = int(sh.ev.clock().Sub(begin).Seconds()) / completed
		}
		line += fmt.Sprintf(" The completed runs took %d seconds on average.", average)
		took := correctTook
		if len(runs) == 0 {
			// The cap ended the correct run itself: it ran for everything elapsed so far.
			took = sh.ev.clock().Sub(begin)
		}
		if took > timeCap/2 {
			line += fmt.Sprintf(" The project's own run is the slow part: the correct implementation's run alone took %d seconds, more than half of the cap. Make the project's setup or acceptance command faster, or supply fewer wrong implementations.", int(took.Seconds()))
		} else {
			line += " Make the implementations or the steps faster."
		}
		// A run that finished keeps its verdict.
		return append([]string{line}, rejected...)
	}
	type arm struct {
		impl     string
		expected []project.Scenario
		overlays []controlsOverlay
		// isCheck is set for a wrong implementation that the configured check command check witnesses.
		isCheck bool
		check   string
		result  controlsRunResult
		err     error
	}
	// extra counts the completed runs of the configured checks with the correct implementation.
	extra, checksRan := 0, false
	for i := 0; i < 1+len(cf.wrong); {
		if deadline.Sub(sh.ev.clock()) <= 0 {
			return timeLine(i + extra), evidence, plan, nil
		}
		if i == 1 && !checksRan {
			checksRan = true
			var unreachable []string
			for ci, name := range checkNames {
				if deadline.Sub(sh.ev.clock()) <= 0 {
					return timeLine(i + extra), evidence, plan, nil
				}
				sh.progress(fmt.Sprintf("kogen: wrong-implementation check: run %d of %d (correct implementation, configured check \"%s\")", 2+ci, n, name))
				*started++
				result, err := sh.controlsRunCheck(ctx, controlsCheckCommand(sh.cfg, name), deadline, cf.correct)
				if err != nil {
					return nil, nil, plan, err
				}
				if result.cutOff {
					return timeLine(i + extra), evidence, plan, nil
				}
				if result.patch != nil {
					return []string{fmt.Sprintf("- controls.json: the correct implementation: %s: the patch does not apply to the candidate tree: %s%s", result.patch.path, result.patch.reason, result.patch.failed)}, evidence, plan, nil
				}
				extra++
				if result.checkStatus != 0 {
					unreachable = append(unreachable, controlsCheckUnreachable(sh.reviewProps, cf, name, result)...)
				}
			}
			if len(unreachable) > 0 {
				return unreachable, evidence, plan, nil
			}
		}
		width := 1
		if paired && i == 1 {
			width = 2
		}
		var arms [2]arm
		for j := range width {
			a, index := &arms[j], i+j
			a.impl, a.overlays = "correct implementation", []controlsOverlay{cf.correct}
			label, number := a.impl, 1
			// Each wrong implementation runs just its witness over the correct overlay, or the
			// configured check that witnesses it.
			if index == 0 {
				a.expected = scenarios
			} else {
				w := cf.wrong[index-1]
				a.impl = fmt.Sprintf("wrong implementation \"%s\"", w.name)
				label, number = a.impl, index+1+len(checkNames)
				a.overlays = append(a.overlays, w.overlay)
				if w.check != "" {
					a.isCheck, a.check = true, controlsCheckCommand(sh.cfg, w.check)
					label += fmt.Sprintf(", configured check \"%s\"", w.check)
				}
				for _, k := range controlsWitness(scenarios, w, feature) {
					a.expected = append(a.expected, scenarios[k])
				}
			}
			sh.progress(fmt.Sprintf("kogen: wrong-implementation check: run %d of %d (%s)", number, n, label))
			*started++
		}
		run := func(a *arm) {
			if a.isCheck {
				a.result, a.err = sh.controlsRunCheck(ctx, a.check, deadline, a.overlays...)
				return
			}
			a.result, a.err = sh.controlsRun(ctx, a.expected, i > 0, deadline, a.overlays...)
		}
		if width == 1 {
			run(&arms[0])
		} else {
			// Both arms share the original deadline. Join both command groups before
			// using either result, including when the first-listed arm times out.
			var wg sync.WaitGroup
			for j := range width {
				wg.Go(func() { run(&arms[j]) })
			}
			wg.Wait()
		}
		completed := i + extra
		var missing, patchLines []string
		cutOff := false
		for j := range width {
			a, index := &arms[j], i+j
			result := a.result
			if a.err != nil {
				var setup *controlsSetupError
				if index == 0 || !errors.As(a.err, &setup) {
					return nil, nil, plan, a.err
				}
				// A wrong implementation that cannot be set up was not rejected by the
				// acceptance, so it is not evidence; the shaper must choose another one.
				patchLines = append(patchLines, controlsSetupLine(a.impl, setup))
				runs = append(runs, result)
				continue
			}
			if result.cutOff {
				cutOff = true
				if width == 2 {
					// Keep the slot so a completed peer's verdict is still associated
					// with its own witness when formatting the cutoff diagnostics.
					runs = append(runs, result)
					missing = append(missing, fmt.Sprintf("- %s: no completed result before the deadline", a.impl))
				}
				continue
			}
			if result.patch != nil {
				if len(sh.requiredControls) > 0 {
					*started--
				}
				who, tail := "the correct implementation", ""
				if index > 0 {
					who, tail = a.impl, " with the correct implementation applied"
				}
				patchLines = append(patchLines, fmt.Sprintf("- controls.json: %s: %s: the patch does not apply to the candidate tree%s: %s%s", who, result.patch.path, tail, result.patch.reason, result.patch.failed))
				runs = append(runs, result)
				continue
			}
			completed++
			runs = append(runs, result)
			if index > 0 {
				evidence = append(evidence, controlsEvidenceOf(cf.wrong[index-1], scenarios, feature, result, stepFiles))
				continue
			}
			correctTook = sh.ev.clock().Sub(begin)
			if lines := controlsUnreachable(props, scenarios, feature, result); len(lines) > 0 {
				plan.reference = referenceFailureLines(props, scenarios, feature, result)
				return lines, evidence, plan, nil
			}
			if paired || (len(sh.requiredControls) > 0 && len(props) == 0) {
				failed := !result.complete || (paired && result.acceptStatus != 0)
				for _, sc := range scenarios {
					if result.cases[sc.Line].status() != "passed" {
						failed = true
					}
				}
				if failed {
					line := "- required executable controls: the correct reference did not pass acceptance"
					if paired {
						line = "- no pass is reachable: the correct reference did not pass full acceptance"
					}
					return []string{line}, evidence, plan, nil
				}
			}
		}
		if cutOff {
			return append(append(timeLine(completed), missing...), patchLines...), evidence, plan, nil
		}
		if len(patchLines) > 0 {
			return patchLines, evidence, plan, nil
		}
		i += width
	}
	lines = controlsJudgeAll(props, cf, scenarios, feature, runs, stepFiles)
	for _, req := range sh.requiredControls {
		qualified := false
		for wi, w := range cf.wrong {
			if len(req.names) > 0 && !slices.Contains(req.names, w.name) {
				continue
			}
			run := runs[wi+1]
			passed := false
			if run.complete {
				for _, k := range controlsWitness(scenarios, w, feature) {
					rule, _ := controlsJudge(w, scenarios[k], run.cases[scenarios[k].Line], controlsStepLines(scenarios[k], w.step, feature), feature, run, stepFiles)
					if rule == 0 {
						passed = true
						break
					}
				}
			}
			if passed {
				qualified = true
			} else if len(req.names) > 0 {
				lines = append(lines, fmt.Sprintf("- required executable control %q was not preflighted successfully against its declared assertion", w.name))
			}
		}
		if len(req.names) == 0 && !qualified {
			lines = append(lines, "- required executable controls: no wrong control failed its declared assertion")
		}
	}
	return lines, evidence, plan, nil
}
