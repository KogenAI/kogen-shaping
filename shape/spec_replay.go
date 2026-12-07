package shape

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/KogenAI/kogen-coordinator/project"
)

// The `## Spec replay` section of an Intent that names a Quint model: one single-line
// plain bullet of one JSON object per deliberate replay path. specReplayProblems is the one
// validator every route runs on the same bytes: check_package, the submit gates, Refine and
// the contract review that follows them.
const specReplaySectionTitle = "## Spec replay"

var (
	specReplayVal = regexp.MustCompile(`(?m)^\s*val\s+([A-Za-z_][A-Za-z0-9_]*)`)
	specReplayHex = regexp.MustCompile(`^[0-9a-f]{64}$`)
)

type specReplayTrace struct {
	Name   string `json:"name"`
	SHA256 string `json:"sha256"`
}

type specReplayEntry struct {
	Path      string          `json:"path"`
	Guarantee string          `json:"guarantee"`
	Check     string          `json:"check"`
	Trace     specReplayTrace `json:"trace"`
	Reads     [][]int         `json:"reads"`
	Effects   []string        `json:"effects"`
}

// specReplayProblems validates the Spec replay of an intent.md text. read returns the bytes of a
// repository-relative file from the candidate or the checkout; checks are the configured checks.
func specReplayProblems(intent string, read func(string) (string, bool), checks []project.Check) []string {
	var model string
	var invariants []string
	section, inSection, hasSection := []string{}, false, false
	for _, line := range strings.Split(intent, "\n") {
		switch {
		case strings.HasPrefix(line, "Model:"):
			fields := strings.Fields(strings.TrimPrefix(line, "Model:"))
			if len(fields) > 0 && strings.HasSuffix(fields[0], ".qnt") {
				model = fields[0]
				for _, f := range fields[1:] {
					if list, ok := strings.CutPrefix(f, "invariants="); ok {
						invariants = strings.Split(list, ",")
					}
				}
			}
		case strings.TrimSpace(line) == specReplaySectionTitle:
			inSection, hasSection = true, true
		case strings.HasPrefix(line, "## "):
			inSection = false
		case inSection && strings.TrimSpace(line) != "":
			section = append(section, strings.TrimSpace(line))
		}
	}
	if model == "" {
		return nil
	}
	if !hasSection {
		return []string{fmt.Sprintf("Spec replay: the Intent names the Quint model %s, so a %q section is required with one entry for each of its guarantees", model, specReplaySectionTitle)}
	}
	var problems []string
	add := func(format string, args ...any) {
		problems = append(problems, "Spec replay: "+fmt.Sprintf(format, args...))
	}
	vals := map[string]bool{}
	if text, ok := read(model); ok {
		for _, m := range specReplayVal.FindAllStringSubmatch(text, -1) {
			vals[m[1]] = true
		}
	} else {
		add("the Quint model %s does not exist", model)
	}
	covered := map[string]bool{}
	paths := map[string]bool{}
	for n, line := range section {
		body, ok := strings.CutPrefix(line, "- ")
		if !ok {
			add("invalid mapping, not a replay entry: %s", line)
			continue
		}
		if !json.Valid([]byte(body)) || !specReplayMembers(body) {
			add("invalid mapping %s: expected exactly the Spec replay members", body)
			continue
		}
		var e specReplayEntry
		dec := json.NewDecoder(strings.NewReader(body))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&e); err != nil {
			add("invalid mapping %s: %v", body, err)
			continue
		}
		label := e.Path
		if label == "" {
			label = fmt.Sprintf("entry %d", n+1)
		}
		if e.Path == "" || strings.ContainsAny(e.Path, "/\\\x00") {
			add("path %q is not a named path (a name has no separator and is not a file path)", e.Path)
		} else if paths[e.Path] {
			add("path %q is declared twice", e.Path)
		}
		paths[e.Path] = true
		if !slices.Contains(invariants, e.Guarantee) || !vals[e.Guarantee] {
			add("entry %q: guarantee %q is not an invariant of the Model line defined as a val in %s", label, e.Guarantee, model)
		} else {
			covered[e.Guarantee] = true
		}
		if !slices.ContainsFunc(checks, func(c project.Check) bool { return c.Name == e.Check }) {
			add("entry %q: check %q is not a configured check", label, e.Check)
		}
		specReplayTraceProblems(label, e, read, add)
	}
	for _, g := range invariants {
		if !covered[g] {
			add("the required path of guarantee %q has no entry", g)
		}
	}
	return problems
}

// Exact member names are required: encoding/json otherwise accepts case-insensitive aliases.
func specReplayMembers(body string) bool {
	var entry map[string]json.RawMessage
	if !specReplayUniqueKeys(body) || json.Unmarshal([]byte(body), &entry) != nil || len(entry) != 6 {
		return false
	}
	for _, key := range []string{"path", "guarantee", "check", "trace", "reads", "effects"} {
		if _, ok := entry[key]; !ok {
			return false
		}
	}
	var trace map[string]json.RawMessage
	if !specReplayUniqueKeys(string(entry["trace"])) || json.Unmarshal(entry["trace"], &trace) != nil || len(trace) != 2 {
		return false
	}
	_, name := trace["name"]
	_, digest := trace["sha256"]
	return name && digest
}

func specReplayUniqueKeys(body string) bool {
	dec := json.NewDecoder(strings.NewReader(body))
	token, err := dec.Token()
	if err != nil || token != json.Delim('{') {
		return false
	}
	seen := map[string]bool{}
	for dec.More() {
		token, err := dec.Token()
		key, ok := token.(string)
		if err != nil || !ok || seen[key] {
			return false
		}
		seen[key] = true
		var value json.RawMessage
		if dec.Decode(&value) != nil {
			return false
		}
	}
	return true
}

func specReplayTraceProblems(label string, e specReplayEntry, read func(string) (string, bool), add func(string, ...any)) {
	name := e.Trace.Name
	if name == "" || strings.Contains(name, "\\") || !filepath.IsLocal(name) {
		add("entry %q: trace %q is not a repository-relative file", label, name)
		return
	}
	content, ok := read(name)
	if !ok {
		add("entry %q: trace %q does not exist", label, name)
		return
	}
	if !specReplayHex.MatchString(e.Trace.SHA256) {
		add("entry %q: trace sha256 %q is not a lowercase SHA-256", label, e.Trace.SHA256)
	} else if sum := sha256.Sum256([]byte(content)); hex.EncodeToString(sum[:]) != e.Trace.SHA256 {
		add("entry %q: the bytes of trace %q no longer match trace.sha256 (source drift, or a different trailing newline)", label, name)
	}
	next := 0
	for _, r := range e.Reads {
		if len(r) != 2 || r[0] != next || r[1] <= r[0] {
			next = -1
			break
		}
		next = r[1]
	}
	if next != len(content) || len(e.Reads) == 0 {
		add("entry %q: reads do not capture the complete %d bytes of trace %q", label, len(content), name)
	}
	if len(e.Effects) == 0 {
		add("entry %q: effects are missing", label)
	}
	lines := strings.Split(content, "\n")
	seen := map[string]bool{}
	for _, eff := range e.Effects {
		switch {
		case seen[eff]:
			add("entry %q: effect %q is listed twice", label, eff)
		case !slices.Contains(lines, eff) || eff == "":
			add("entry %q: effect %q is not a line of trace %q", label, eff, name)
		}
		seen[eff] = true
	}
}

// specReplayProblems of the shaping: the submitted files first, then the proposals kept so far,
// then the checkout.
func (sh *shaping) specReplayProblems(files []proposedFile) []string {
	path := project.IntentMDPath(sh.slug)
	text := sh.proposed[path]
	for _, f := range files {
		if f.path == path {
			text = f.content
		}
	}
	if text == "" || sh.cfg == nil {
		return nil
	}
	return specReplayProblems(text, func(p string) (string, bool) {
		for _, f := range slices.Backward(files) {
			if f.path == p {
				return f.content, true
			}
		}
		if c, ok := sh.proposed[p]; ok {
			return c, true
		}
		return readSpecReplayFile(sh.root, p)
	}, sh.cfg.Checks)
}

// specReplayProblemsAt validates the Intent of a checked-out tree, for Refine.
func specReplayProblemsAt(root, slug string, cfg *project.Config) []string {
	b, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(project.IntentMDPath(slug))))
	if err != nil || cfg == nil {
		return nil
	}
	return specReplayProblems(string(b), func(p string) (string, bool) { return readSpecReplayFile(root, p) }, cfg.Checks)
}

func readSpecReplayFile(root, p string) (string, bool) {
	if !filepath.IsLocal(p) {
		return "", false
	}
	r, err := os.OpenRoot(root)
	if err != nil {
		return "", false
	}
	defer r.Close()
	info, err := r.Stat(filepath.FromSlash(p))
	if err != nil || !info.Mode().IsRegular() {
		return "", false
	}
	b, err := r.ReadFile(filepath.FromSlash(p))
	return string(b), err == nil
}
