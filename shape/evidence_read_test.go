package shape

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/KogenAI/kogen-loop/tools"
)

func TestEvidenceListedReadPresentation(t *testing.T) {
	for _, body := range []string{"one\ntwo\nthree\n", "one\ntwo", "", "one\n\n", "binary\x00body", "\xff"} {
		t.Run(string([]byte(body)), func(t *testing.T) {
			root := t.TempDir()
			rel, digest := stagedBundle(t, root, map[string]string{"a.txt": body})
			a, err := verifyEvidenceManifest(root, rel, digest)
			if err != nil {
				t.Fatal(err)
			}
			sh := &shaping{evidence: a}
			tl := &tools.Tools{Root: root, Enabled: []string{tools.ReadFileTool}}
			for _, lines := range []map[string]any{
				{}, {"start_line": int64(2), "end_line": int64(2)},
				{"start_line": int64(99)}, {"start_line": int64(0)},
				{"end_line": int64(99)}, {"start_line": int64(3), "end_line": int64(1)},
				{"start_line": "2"}, {"end_line": nil}, {"start_line": 2.0},
				{"start_line": json.Number("1e999")}, {"start_line": json.Number("99999999999999999999")},
			} {
				args := map[string]any{"path": filepath.ToSlash(filepath.Join(filepath.Dir(rel), "a.txt"))}
				for k, v := range lines {
					args[k] = v
				}
				want, wantErr := tl.Run(tools.ReadFileTool, args)
				got, gotErr := sh.runChecked(tl, tools.ReadFileTool, args)
				if !reflect.DeepEqual(got, want) || gotErr != wantErr {
					t.Fatalf("args %+v: listed %+v, %v; native %+v, %v", args, got, gotErr, want, wantErr)
				}
			}
			tl.Enabled = nil
			args := map[string]any{"path": filepath.ToSlash(filepath.Join(filepath.Dir(rel), "a.txt"))}
			want, _ := tl.Run(tools.ReadFileTool, args)
			got, err := sh.runChecked(tl, tools.ReadFileTool, args)
			if err != nil || !reflect.DeepEqual(got, want) {
				t.Fatalf("disabled tool: %+v %v, want %+v", got, err, want)
			}
		})
	}
}

func TestEvidenceListedReadRejectsIdenticalReplacement(t *testing.T) {
	root := t.TempDir()
	const body = "alpha\nverified evidence\nomega\n"
	rel, digest := stagedBundle(t, root, map[string]string{"a.txt": body})
	a, err := verifyEvidenceManifest(root, rel, digest)
	if err != nil {
		t.Fatal(err)
	}
	sh := &shaping{evidence: a}
	tl := &tools.Tools{Root: root, Enabled: []string{tools.ReadFileTool}}
	path := filepath.Join(filepath.Dir(rel), "a.txt")
	args := map[string]any{"path": filepath.ToSlash(path), "start_line": int64(2), "end_line": int64(2)}
	out, err := sh.runChecked(tl, tools.ReadFileTool, args)
	if err != nil || out.Text != "2\tverified evidence" {
		t.Fatalf("normal read: %+v %v", out, err)
	}
	full := filepath.Join(root, path)
	if err := os.Rename(full, full+".held"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	out, err = sh.runChecked(tl, tools.ReadFileTool, args)
	if err != nil || !strings.HasPrefix(out.Text, "evidence_file_identity: ") || strings.Contains(out.Text, "verified evidence") {
		t.Fatalf("replacement read: %+v %v", out, err)
	}
	wantEvidenceError(t, a.reverify(), "evidence_file_identity")
}
