package shape

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// evidenceReadCounter observes bytes returned by reads, including cache hits.
func evidenceReadCounter(t *testing.T) (int64, int64) {
	t.Helper()
	data, err := os.ReadFile("/proc/self/io")
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range strings.Split(string(data), "\n") {
		if strings.HasPrefix(line, "rchar:") {
			n, err := strconv.ParseInt(strings.TrimSpace(strings.TrimPrefix(line, "rchar:")), 10, 64)
			if err != nil {
				t.Fatal(err)
			}
			return n, int64(len(data))
		}
	}
	t.Fatal("Linux process read counter rchar is absent")
	return 0, 0
}

func TestVerifyEvidenceManifestLeavesExcessUnread(t *testing.T) {
	for _, kind := range []string{"manifest", "file"} {
		t.Run(kind, func(t *testing.T) {
			root := t.TempDir()
			rel, digest := stagedBundle(t, root, map[string]string{"a.txt": "x"})
			full := filepath.Join(root, rel)
			limit := int64(evidenceManifestMaxBytes)
			var manifestBytes int64
			if kind == "file" {
				info, err := os.Stat(full)
				if err != nil {
					t.Fatal(err)
				}
				manifestBytes = info.Size()
				full = filepath.Join(filepath.Dir(full), "a.txt")
				limit = evidenceFileMaxBytes
			}
			// A sparse regular file supplies excess input without allocating its body.
			if err := os.Truncate(full, limit*8); err != nil {
				t.Fatal(err)
			}
			before, snapshotBytes := evidenceReadCounter(t)
			_, err := verifyEvidenceManifest(root, rel, digest)
			after, _ := evidenceReadCounter(t)
			wantEvidenceError(t, err, "evidence_oversized_"+kind)
			read := after - before - snapshotBytes - manifestBytes
			if read > limit+1 {
				t.Fatalf("read %d payload bytes, want at most %d with excess unread", read, limit+1)
			}
		})
	}
}
