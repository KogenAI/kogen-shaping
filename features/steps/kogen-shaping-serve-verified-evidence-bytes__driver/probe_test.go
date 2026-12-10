//go:build ignore

package shape

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/KogenAI/kogen-loop/tools"
)

// This fixture runs the real checked tool boundary. The separate os overlay only
// schedules filesystem renames around real reads; it never changes returned bytes.
func TestServeVerifiedEvidenceAcceptance(t *testing.T) {
	mode := os.Getenv("SERVE_EVIDENCE_CASE")
	reports := []map[string]any{}
	cases := []string{mode}
	if mode == "replaced" {
		cases = []string{"replaced", "opening"}
	}
	for _, current := range cases {
		root := t.TempDir()
		body := "alpha\nverified evidence\nomega\n"
		rel, digest := stagedBundle(t, root, map[string]string{"listed.txt": body})
		a, err := verifyEvidenceManifest(root, rel, digest)
		if err != nil {
			t.Fatal(err)
		}
		sh := &shaping{evidence: a}
		tl := &tools.Tools{Root: root, Enabled: []string{tools.ReadFileTool}}
		args := map[string]any{"path": filepath.ToSlash(filepath.Join(filepath.Dir(rel), "listed.txt")), "start_line": int64(2), "end_line": int64(2)}
		baseline, err := sh.runChecked(tl, tools.ReadFileTool, args)
		if err != nil {
			t.Fatal(err)
		}
		if mode == "existing" {
			TestVerifyEvidenceManifestBoundaries(t)
			TestVerifyEvidenceManifestRejectsBadShape(t)
			TestEvidenceEmptyAndBundleLinkDrift(t)
			reports = append(reports, map[string]any{"case": current, "baseline": baseline.Text, "existing": !t.Failed()})
			continue
		}
		path := filepath.Join(root, filepath.FromSlash(args["path"].(string)))
		replacement := path + ".replacement"
		held := path + ".held"
		replacementBody := body
		if mode == "provenance" {
			replacementBody = "alpha\nunverified substitute\nomega\n"
		}
		if err := os.WriteFile(replacement, []byte(replacementBody), 0600); err != nil {
			t.Fatal(err)
		}
		originalInfo, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		otherInfo, err := os.Stat(replacement)
		if err != nil || os.SameFile(originalInfo, otherInfo) {
			t.Fatalf("fixture must supply a distinct file: %v", err)
		}
		events := path + ".events"
		if current == "replaced" {
			if err := os.Rename(path, held); err != nil {
				t.Fatal(err)
			}
			if err := os.Rename(replacement, path); err != nil {
				t.Fatal(err)
			}
		} else {
			t.Setenv("SERVE_EVIDENCE_TARGET", path)
			t.Setenv("SERVE_EVIDENCE_SCHEDULE", current)
			t.Setenv("SERVE_EVIDENCE_EVENTS", events)
		}
		out, err := sh.runChecked(tl, tools.ReadFileTool, args)
		if err != nil {
			t.Fatal(err)
		}
		t.Setenv("SERVE_EVIDENCE_TARGET", "")
		eventBytes, _ := os.ReadFile(events)
		reports = append(reports, map[string]any{"case": current, "baseline": baseline.Text, "text": out.Text, "events": string(eventBytes), "distinct": !os.SameFile(originalInfo, otherInfo), "same_digest": ContentHash([]byte(replacementBody)) == ContentHash([]byte(body))})
	}
	data, err := json.Marshal(reports)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(os.Getenv("SERVE_EVIDENCE_REPORT"), data, 0600); err != nil {
		t.Fatal(err)
	}
}
