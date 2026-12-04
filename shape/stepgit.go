package shape

import (
	"bytes"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/KogenAI/kogen-verification/verify"
)

// The Git-state refusal of the step self-check. Acceptance runs in a verification copy whose
// Git HEAD is a commit of the candidate tree itself, so `git diff`, `git status` and the like
// show nothing there: a step that decides pass or fail from them can never pass, and the Build
// would stop only after a full Shape and Build.

// gitStateCommand matches a Git command that reads history or working-tree state, whether written
// as a shell string ("git diff --name-only") or as an argv array (['git', 'diff'] or
// spawnSync("git", ["status"])): the word git (not the tail of another word such as legit or
// digit), then at most a few spaces, commas, brackets and quotes, then one of the subcommands. It is a
// deliberately simple textual match: options between git and the subcommand (git -C dir diff)
// are not recognized.
var gitStateCommand = regexp.MustCompile("(?:^|[^\\w./-])git[\\s,\\[\\('\"`]{1,6}(?:diff|status|log|show|ls-files|rev-parse|merge-base|whatchanged)(?:[\\s,'\"`\\])]|$)")

// gitStateFileLimit bounds the size of a step file that is scanned.
const gitStateFileLimit = 1 << 20

const gitStateDetail = "step code runs a Git command that reads repository state; acceptance runs in a verification copy whose Git HEAD already contains the candidate, so Git cannot show what changed; judge the change by the behaviour or by reading the file contents instead"

// gitStateItems returns one refusal item per line of text, comments removed, that runs a Git
// state command; file names the file in the item.
func gitStateItems(file, text string) []verify.StepItem {
	var items []verify.StepItem
	code, last := stripComments(text), 0
	for _, loc := range gitStateCommand.FindAllStringIndex(code, -1) {
		line := 1 + strings.Count(code[:loc[0]], "\n")
		// The match may start on the character before git; a newline there belongs to the line before.
		if strings.HasPrefix(code[loc[0]:], "\n") {
			line++
		}
		if line == last {
			continue
		}
		last = line
		items = append(items, verify.StepItem{Check: "git_state", Target: fmt.Sprintf("%s line %d", file, line), File: file, Detail: gitStateDetail})
	}
	return items
}

// gitStateScan checks the step files of the Intent, features/steps/<slug>__steps.js and
// everything under features/steps/<slug>__*, for Git state commands.
func (sh *shaping) gitStateScan() []verify.StepItem {
	dir := sh.stepsDir()
	entries, err := os.ReadDir(filepath.Join(sh.root, dir))
	if err != nil {
		return nil
	}
	var items []verify.StepItem
	for _, e := range entries {
		if !strings.HasPrefix(e.Name(), sh.slug+"__") {
			continue
		}
		top := filepath.Join(sh.root, dir, e.Name())
		filepath.WalkDir(top, func(path string, d fs.DirEntry, err error) error {
			if err != nil || !d.Type().IsRegular() {
				return nil
			}
			if info, err := d.Info(); err != nil || info.Size() > gitStateFileLimit {
				return nil
			}
			data, err := os.ReadFile(path)
			if err != nil || bytes.IndexByte(data, 0) >= 0 {
				return nil
			}
			rel, err := filepath.Rel(sh.root, path)
			if err != nil {
				return nil
			}
			items = append(items, gitStateItems(filepath.ToSlash(rel), string(data))...)
			return nil
		})
	}
	return items
}
