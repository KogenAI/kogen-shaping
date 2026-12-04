package shape

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestGitStateItems(t *testing.T) {
	const file = "features/steps/x__steps.js"
	tests := []struct {
		name string
		src  string
		line int // 0: not refused
	}{
		{"shell string git diff", "const { execSync } = require('child_process');\nconst out = execSync('git diff --name-only HEAD -- cli').toString();\n", 2},
		{"argv array git status", "const r = spawnSync('git', ['status', '--short']);\n", 1},
		{"argv array on one literal list", "run(['git', 'log', '-1'])\n", 1},
		{"template literal", "x(`git show HEAD:file`)\n", 1},
		{"ls-files", "\n\nexec(\"git ls-files cli\")", 3},
		{"rev-parse", "exec('git rev-parse HEAD')", 1},
		{"merge-base", "exec('git merge-base a b')", 1},
		{"whatchanged", "exec('git whatchanged')", 1},
		{"digit", "const digit = 'digit diff status'; legit('legit diff');\n", 0},
		{"git as a path part", "readFile('.git/status')\n", 0},
		{"git add is not state", "exec('git add -A')\n", 0},
		{"go test only", "spawnSync('go', ['test', './cli/...'], { cwd: this.root });\n", 0},
		{"comment only", "// do not run git diff here\n/* git status */\nconst a = 1;\n", 0},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			items := gitStateItems(file, tc.src)
			if tc.line == 0 {
				if len(items) != 0 {
					t.Fatalf("refused: %+v", items)
				}
				return
			}
			if len(items) != 1 {
				t.Fatalf("items %+v", items)
			}
			it := items[0]
			want := file + " line " + string(rune('0'+tc.line))
			if it.Check != "git_state" || it.Target != want || it.File != file || it.OK {
				t.Errorf("item %+v, want target %q", it, want)
			}
			for _, s := range []string{"Git HEAD already contains the candidate", "Git cannot show what changed", "reading the file contents"} {
				if !strings.Contains(it.Detail, s) {
					t.Errorf("detail %q lacks %q", it.Detail, s)
				}
			}
		})
	}
}

func TestGitStateItemsOnePerLine(t *testing.T) {
	items := gitStateItems("f.js", "a('git diff'); b('git status');\nc('git log')\n")
	if len(items) != 2 || items[0].Target != "f.js line 1" || items[1].Target != "f.js line 2" {
		t.Fatalf("items %+v", items)
	}
}

func TestGitStateScanReadsOwnStepFilesOnly(t *testing.T) {
	root := t.TempDir()
	write := func(rel, text string) {
		t.Helper()
		p := root + "/" + rel
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("features/steps/x__steps.js", "exec('git diff')\n")
	write("features/steps/x__driver/probe.js", "\nexec(['git', 'status'])\n")
	write("features/steps/other__steps.js", "exec('git diff')\n")
	write("features/steps/x_steps.js", "exec('git diff')\n")
	sh := &shaping{root: root, slug: "x"}
	var got []string
	for _, it := range sh.gitStateScan() {
		got = append(got, it.Target)
	}
	want := "features/steps/x__driver/probe.js line 2,features/steps/x__steps.js line 1"
	if strings.Join(got, ",") != want {
		t.Fatalf("targets %v, want %s", got, want)
	}
	feedback := selfcheckScenarioFeedback(sh.gitStateScan(), nil, nil)
	if !strings.Contains(feedback, "- git_state features/steps/x__steps.js line 1: step code runs a Git command") {
		t.Errorf("feedback %q", feedback)
	}
}
