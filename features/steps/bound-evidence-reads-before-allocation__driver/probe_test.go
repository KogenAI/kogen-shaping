//go:build ignore

package shape

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/KogenAI/kogen-loop/sys"
)

type boundEvidenceReport struct {
	Kind         string `json:"kind"`
	PayloadBytes int64  `json:"payloadBytes"`
	ReadBytes    int64  `json:"readBytes"`
	Class        string `json:"class"`
	Reason       string `json:"reason"`
	Exit         int    `json:"exit"`
	Existing     bool   `json:"existing"`
}

// rchar counts bytes returned by reads, including cache hits (not disk blocks).
// Subtract the first snapshot's own byte length from the subsequent delta.
func boundEvidenceCounter(t *testing.T) (int64, int64) {
	t.Helper()
	b, err := os.ReadFile("/proc/self/io")
	if err != nil {
		t.Fatalf("TestBoundEvidenceReadAcceptance: Linux read counters unavailable: %v", err)
	}
	for _, line := range strings.Split(string(b), "\n") {
		if strings.HasPrefix(line, "rchar: ") {
			n, err := strconv.ParseInt(strings.TrimSpace(strings.TrimPrefix(line, "rchar:")), 10, 64)
			if err != nil {
				t.Fatal(err)
			}
			return n, int64(len(b))
		}
	}
	t.Fatal("TestBoundEvidenceReadAcceptance: rchar absent")
	return 0, 0
}

func boundEvidenceMeasure(t *testing.T, kind, control string) boundEvidenceReport {
	t.Helper()
	root := t.TempDir()
	dir := filepath.Join(root, ".kogen", "local", "bundle")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	limit := int64(evidenceManifestMaxBytes)
	if kind == "file" {
		limit = evidenceFileMaxBytes
	}
	payload := limit * 8
	name := "manifest.json"
	if kind == "file" {
		name = "listed.txt"
	}
	full := filepath.Join(dir, name)
	f, err := os.Create(full)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Truncate(payload); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	// Use the full manifest entry point for the listed-file case too.
	manifest := ".kogen/local/bundle/manifest.json"
	digest := strings.Repeat("0", 64)
	if kind == "file" {
		doc := []byte(fmt.Sprintf(`{"row":"bounded-read","files":{"listed.txt":%q}}`, digest))
		if err := os.WriteFile(filepath.Join(dir, "manifest.json"), doc, 0o644); err != nil {
			t.Fatal(err)
		}
		digest = ContentHash(doc)
	}
	// The manifest's small, valid bytes are also legitimately read in the file case.
	var manifestBytes int64
	if kind == "file" && control == "" {
		info, err := os.Stat(filepath.Join(dir, "manifest.json"))
		if err != nil {
			t.Fatal(err)
		}
		manifestBytes = info.Size()
	}
	before, snapshotBytes := boundEvidenceCounter(t)
	var refusal error
	if control == "" {
		_, refusal = verifyEvidenceManifest(root, manifest, digest)
	} else {
		in, err := os.Open(full)
		if err != nil {
			t.Fatal(err)
		}
		var reader io.Reader = in
		if control == "good" {
			reader = io.LimitReader(in, limit+1)
		}
		if _, err := io.ReadAll(reader); err != nil {
			t.Fatal(err)
		}
		if err := in.Close(); err != nil {
			t.Fatal(err)
		}
		reason := "oversized_manifest"
		if kind == "file" {
			reason = "oversized_file"
		}
		refusal = evidenceFail(reason, "observer fixture")
	}
	after, _ := boundEvidenceCounter(t)
	report := boundEvidenceReport{Kind: kind, PayloadBytes: payload, ReadBytes: after - before - snapshotBytes - manifestBytes}
	if e, ok := sys.AsError(refusal); ok {
		report.Class, report.Reason, report.Exit = e.Class, e.Reason, e.Exit
	}
	return report
}

func TestBoundEvidenceReadAcceptance(t *testing.T) {
	var reports []boundEvidenceReport
	mode := os.Getenv("BOUND_EVIDENCE_CASE")
	switch mode {
	case "manifest", "file":
		reports = append(reports, boundEvidenceMeasure(t, mode, ""))
	case "good", "bad":
		for _, kind := range []string{"manifest", "file"} {
			reports = append(reports, boundEvidenceMeasure(t, kind, mode))
		}
	case "existing":
		TestVerifyEvidenceManifestBoundaries(t)
		TestVerifyEvidenceManifestRejectsBadShape(t)
		TestEvidenceEmptyAndBundleLinkDrift(t)
		reports = append(reports, boundEvidenceReport{Existing: !t.Failed()})
	default:
		t.Fatalf("TestBoundEvidenceReadAcceptance: unknown case %q", mode)
	}
	b, err := json.Marshal(reports)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(os.Getenv("BOUND_EVIDENCE_REPORT"), b, 0o600); err != nil {
		t.Fatal(err)
	}
}
