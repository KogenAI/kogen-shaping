package intentscore

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/KogenAI/kogen-coordinator/project"
)

type Miss struct {
	Rule   string `json:"rule"`
	Detail string `json:"detail"`
}
type item struct {
	section, text, line string
	pos                 int
}
type positionedMiss struct {
	miss       Miss
	group, pos int
}

var reqRE = regexp.MustCompile(`^R([0-9]+):\s*(.*)$`)
var headingRE = regexp.MustCompile(`(?i)^##\s+(.+?)\s*$`)
var spanRE = regexp.MustCompile("`([^`]+)`")
var extRE = regexp.MustCompile(`(?i)\.(go|js|md|json|yaml|yml|feature|qnt)\b`)
var pathExtRE = regexp.MustCompile(`(?i)\.(go|js|md|json|yaml|yml|feature|qnt)$`)
var pathRE = regexp.MustCompile(`(?i)^[a-z0-9._][^\s*$:]*$`)
var followRE = regexp.MustCompile(`^[a-z0-9-]+:\s*\S`)
var sentenceBreak = regexp.MustCompile(`[.!?]\s+\S`)
var observable = regexp.MustCompile("\"[^\"]+\"|`[^`]+`|[0-9]")
var vague = regexp.MustCompile(`(?i)\b(appropriate|appropriately|properly|reasonable|reasonably|gracefully|robust|efficiently|quickly|fast|sensible|user-friendly|as expected|works|nice|good|etc)\b`)
var action = regexp.MustCompile(`(?i)\b(measure|report|record|log|print|benchmark|profile|output|emit)\b`)
var timing = regexp.MustCompile(`(?i)\b(timing|duration|elapsed|latency|wall-clock|runtime|run time|execution time|how long|milliseconds)\b`)
var negation = regexp.MustCompile(`(?i)\b(no|not|never|without|don't)\b`)

func norm(s string) string { return strings.Join(strings.Fields(s), " ") }
func area(s string) string {
	s = strings.SplitN(s, ":", 2)[0]
	return strings.ToLower(norm(strings.Trim(s, " .`")))
}
func Score(root, slug, node, quint string) ([]Miss, error) {
	dir := filepath.Join(root, ".kogen", "intents", slug)
	read := func(p string) (string, error) { b, e := os.ReadFile(p); return string(b), e }
	intent, e := read(filepath.Join(dir, "intent.md"))
	if e != nil {
		return nil, e
	}
	feature, e := read(filepath.Join(dir, "acceptance.feature"))
	if e != nil {
		return nil, e
	}
	configPath := filepath.Join(root, ".kogen", "project.yaml")
	configText, e := read(configPath)
	if e != nil {
		return nil, e
	}
	config, e := project.ParseConfig(configText, configPath)
	if e != nil {
		return nil, e
	}
	scenarios, e := project.ParseGherkin(feature)
	if e != nil {
		return nil, e
	}
	pending := []positionedMiss{}
	group, pos := 0, 0
	add := func(rule, detail string) { pending = append(pending, positionedMiss{Miss{rule, detail}, group, pos}) }
	featureOffset := len(strings.Split(intent, "\n")) + 1
	var items []item
	section := ""
	var allLines []item
	for index, line := range strings.Split(intent, "\n") {
		t := strings.TrimSpace(line)
		if m := headingRE.FindStringSubmatch(t); m != nil {
			section = strings.ToLower(m[1])
		}
		allLines = append(allLines, item{section, "", line, index})
		if strings.HasPrefix(t, "- ") {
			items = append(items, item{section, strings.TrimSpace(t[2:]), t, index})
		}
	}
	requirements := []item{}
	declared := map[string]bool{}
	created := map[string]bool{}
	for _, it := range items {
		if it.section == "requirements" {
			if m := reqRE.FindStringSubmatch(it.text); m != nil {
				requirements = append(requirements, item{m[1], m[2], it.line, it.pos})
				declared["R"+m[1]] = true
			}
		}
		if it.section == "to create" {
			for _, m := range spanRE.FindAllStringSubmatch(it.text, -1) {
				created[m[1]] = true
			}
		}
	}
	covered := map[string]bool{}
	for _, s := range scenarios {
		pos = featureOffset + s.Line
		found := false
		for _, tag := range s.Tags {
			id := strings.TrimPrefix(tag, "@")
			if declared[id] {
				found = true
				covered[id] = true
			}
		}
		if !found {
			add("scenario-coverage", fmt.Sprintf("scenario %q has no requirement citation", s.Name))
		}
	}
	for _, r := range requirements {
		pos = r.pos
		id := "R" + r.section
		if !covered[id] {
			add("requirement-coverage", fmt.Sprintf("requirement %q has no scenario", id))
		}
	}
	group = 1
	outs := []item{}
	scopes := map[string]bool{}
	for _, it := range items {
		pos = it.pos
		if it.section == "scope" || it.section == "out of scope" {
			if strings.Contains(it.text, "/") || extRE.MatchString(it.text) {
				add("scope-path", fmt.Sprintf("scope item %q names a path", it.text))
			}
			a := area(it.text)
			if it.section == "scope" {
				scopes[a] = true
			} else {
				outs = append(outs, item{text: a, pos: it.pos})
			}
		}
	}
	for _, out := range outs {
		a := out.text
		pos = out.pos
		if scopes[a] {
			add("scope-overlap", fmt.Sprintf("area %q is both in and out of scope", a))
		}
	}
	for _, r := range requirements {
		pos = r.pos
		for _, out := range outs {
			a := out.text
			if a != "" && strings.Contains(strings.ToLower(r.text), a) {
				add("out-of-scope-requirement", fmt.Sprintf("requirement %q mentions %q", "R"+r.section, a))
			}
		}
	}
	group = 2
	for _, it := range allLines {
		pos = it.pos
		line := strings.TrimSpace(it.line)
		if it.section == "follow-ups" && line != "" && !headingRE.MatchString(line) {
			if !strings.HasPrefix(line, "- ") || !followRE.MatchString(strings.TrimSpace(strings.TrimPrefix(line, "- "))) {
				add("follow-up", fmt.Sprintf("invalid follow-up %q", line))
			}
		}
	}
	for _, it := range items {
		pos = it.pos
		switch it.section {
		case "assumptions":
			if !strings.HasSuffix(it.text, ".") && !strings.HasSuffix(it.text, "!") && !strings.HasSuffix(it.text, "?") || sentenceBreak.MatchString(it.text) {
				add("assumption", fmt.Sprintf("invalid assumption %q", it.line))
			}
		}
	}
	group = 3
	for _, s := range scenarios {
		then := false
		for _, st := range s.Steps {
			pos = featureOffset + st.Line
			switch strings.TrimSpace(st.Keyword) {
			case "Then":
				then = true
			case "Given", "When":
				then = false
			}
			if then && !observable.MatchString(st.Text) {
				add("unobservable-step", fmt.Sprintf("step %q is not observable", st.Text))
			}
		}
	}
	for _, r := range requirements {
		pos = r.pos
		for _, w := range vague.FindAllString(r.text, -1) {
			add("vague-word", fmt.Sprintf("vague word %q", w))
		}
	}
	seenStep := map[int]bool{}
	for _, s := range scenarios {
		then := false
		for _, st := range s.Steps {
			pos = featureOffset + st.Line
			switch strings.TrimSpace(st.Keyword) {
			case "Then":
				then = true
			case "Given", "When":
				then = false
			}
			if then && !seenStep[st.Line] {
				seenStep[st.Line] = true
				for _, w := range vague.FindAllString(st.Text, -1) {
					add("vague-word", fmt.Sprintf("vague word %q", w))
				}
			}
		}
	}
	seen := map[string]bool{}
	checkPaths := func(line string) {
		for _, m := range spanRE.FindAllStringSubmatch(line, -1) {
			p := m[1]
			if !pathRE.MatchString(p) || strings.Contains(p, "...") || !(strings.Contains(p, "/") || pathExtRE.MatchString(p)) || seen[p] || created[p] {
				continue
			}
			seen[p] = true
			resolvedRoot, rootErr := filepath.EvalSymlinks(root)
			resolvedPath, pathErr := filepath.EvalSymlinks(filepath.Join(root, p))
			rel, relErr := filepath.Rel(resolvedRoot, resolvedPath)
			if rootErr != nil || pathErr != nil || relErr != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
				add("missing-path", fmt.Sprintf("path %q does not exist", p))
			}
		}
	}
	for _, l := range allLines {
		pos = l.pos
		if l.section != "to create" {
			checkPaths(l.line)
		}
	}
	for index, l := range strings.Split(feature, "\n") {
		pos = featureOffset + index + 1
		checkPaths(l)
	}
	for _, it := range items {
		pos = it.pos
		if it.section == "forbidden" {
			for _, m := range spanRE.FindAllStringSubmatch(it.text, -1) {
				for _, c := range config.Checks {
					if norm(m[1]) == norm(c.Name) || norm(m[1]) == norm(c.Run) {
						add("forbidden-check", fmt.Sprintf("forbidden check %q", m[1]))
						break
					}
				}
			}
		}
	}
	for file, text := range []string{intent, feature} {
		for index, l := range strings.Split(text, "\n") {
			pos = index
			if file == 1 {
				pos += featureOffset + 1
			}
			if action.MatchString(l) && timing.MatchString(l) && !negation.MatchString(l) {
				add("timing", fmt.Sprintf("timing instruction %q", strings.TrimSpace(l)))
			}
		}
	}
	pos = featureOffset + len(strings.Split(feature, "\n")) + 2
	model := filepath.Join(dir, "model.qnt")
	if _, err := os.Stat(model); err == nil {
		cmd := exec.Command(node, quint, "typecheck", "model.qnt")
		cmd.Dir = dir
		output, err := cmd.CombinedOutput()
		if err != nil {
			add("model-typecheck", fmt.Sprintf("model.qnt: %s %s", err, output))
		}
	}
	sort.SliceStable(pending, func(i, j int) bool {
		if pending[i].group != pending[j].group {
			return pending[i].group < pending[j].group
		}
		return pending[i].pos < pending[j].pos
	})
	misses := make([]Miss, 0, len(pending))
	for _, p := range pending {
		misses = append(misses, p.miss)
	}
	return misses, nil
}
