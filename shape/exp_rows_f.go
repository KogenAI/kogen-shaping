package shape

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/KogenAI/kogen-coordinator/project"
)

// Experiment helpers of rows SH-026..SH-029, SH-072, SH-080 and SH-EXTRA-UFM.

// contractRequestLimit is contractRequestBound, 16 under SH-026.
func contractRequestLimit() int {
	if expOn("SH-026") {
		return 16
	}
	return contractRequestBound
}

// contractToolLimit is contractToolBound, 64 under SH-027.
func contractToolLimit() int {
	if expOn("SH-027") {
		return 64
	}
	return contractToolBound
}

// controlsRunLimit is controlsMaxRuns: 16 under SH-029, else 4 under SH-028.
func controlsRunLimit() int {
	switch {
	case expOn("SH-029"):
		return 16
	case expOn("SH-028"):
		return 4
	}
	return controlsMaxRuns
}

// firstWrongPerProperty keeps the first wrong implementation of each property: a configured-check
// witness is keyed by its property, any other by the first checked property of the last review
// that has one of its witness scenarios, else by its scenario.
func (sh *shaping) firstWrongPerProperty(wrong []controlsImpl, scenarios []project.Scenario, feature []string) []controlsImpl {
	props := sh.checkedControlProps(scenarios)
	seen := map[string]bool{}
	var out []controlsImpl
	for _, w := range wrong {
		key := "check:" + w.property
		if w.check == "" {
			key = "scenario:" + normalizeWhitespace(w.scenario)
			witness := controlsWitness(scenarios, w, feature)
		find:
			for i, p := range props {
				for _, k := range p.scenarios {
					for _, wk := range witness {
						if k == wk {
							key = "property:" + strconv.Itoa(i)
							break find
						}
					}
				}
			}
		}
		if !seen[key] {
			seen[key] = true
			out = append(out, w)
		}
	}
	return out
}

// contractNotesToIntent appends notes as bullets to the Feasibility section of intent.md, adding
// the section at the end when it has none. A note already present is not added twice.
func (sh *shaping) contractNotesToIntent(notes []string) error {
	if len(notes) == 0 {
		return nil
	}
	path := filepath.Join(sh.root, project.IntentMDPath(sh.slug))
	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	text := string(raw)
	var add []string
	for _, n := range notes {
		line := "- contract_review note: " + strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(n), "- "))
		if !strings.Contains(text, line) {
			add = append(add, line)
		}
	}
	if len(add) == 0 {
		return nil
	}
	lines := strings.Split(strings.TrimRight(text, "\n"), "\n")
	start, end := -1, len(lines)
	for i, l := range lines {
		if !strings.HasPrefix(l, "## ") {
			continue
		}
		if start >= 0 {
			end = i
			break
		}
		if strings.TrimSpace(strings.TrimPrefix(l, "## ")) == "Feasibility" {
			start = i
		}
	}
	var out []string
	if start < 0 {
		out = append(append(lines, "", "## Feasibility", ""), add...)
	} else {
		sect := lines[:end]
		for len(sect) > start+1 && strings.TrimSpace(sect[len(sect)-1]) == "" {
			sect = sect[:len(sect)-1]
		}
		out = append(append([]string{}, sect...), add...)
		if end < len(lines) {
			out = append(append(out, ""), lines[end:]...)
		}
	}
	if err := os.WriteFile(path, []byte(strings.Join(out, "\n")+"\n"), 0o644); err != nil {
		return err
	}
	sh.ev.Record(map[string]any{"event": "contract_notes", "notes": add})
	return nil
}
