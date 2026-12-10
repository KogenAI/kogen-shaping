//go:build ignore

package shape

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
	"testing"

	"github.com/KogenAI/kogen-loop/sys"
	"github.com/KogenAI/kogen-loop/tools"
)

type dedupVisits struct {
	Count  int            `json:"count"`
	Shared map[string]int `json:"shared"`
	Listed map[string]int `json:"listed"`
	Text   string         `json:"text"`
}

type dedupReport struct {
	Visits   []dedupVisits `json:"visits"`
	Class    string        `json:"class"`
	Reason   string        `json:"reason"`
	Exit     int           `json:"exit"`
	Drift    string        `json:"drift"`
	Existing bool          `json:"existing"`
}

// Open and close events alternate, so repeated opens cannot be coalesced.
// Watching the unrelated regular files observes real IO, not private helper calls.
func dedupWatch(t *testing.T, dir string, names []string) func() map[string]int {
	t.Helper()
	fd, err := syscall.InotifyInit1(syscall.IN_NONBLOCK | syscall.IN_CLOEXEC)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { syscall.Close(fd) })
	watches := map[int]string{}
	for _, name := range names {
		wd, err := syscall.InotifyAddWatch(fd, filepath.Join(dir, name), syscall.IN_OPEN|syscall.IN_CLOSE_NOWRITE)
		if err != nil {
			t.Fatal(err)
		}
		watches[wd] = name
	}
	return func() map[string]int {
		counts := map[string]int{}
		for _, name := range names {
			counts[name] = 0
		}
		buf := make([]byte, 65536)
		for {
			n, err := syscall.Read(fd, buf)
			if errors.Is(err, syscall.EAGAIN) {
				break
			}
			if err != nil {
				t.Fatal(err)
			}
			for i := 0; i < n; {
				wd := int(int32(binary.NativeEndian.Uint32(buf[i:])))
				mask := binary.NativeEndian.Uint32(buf[i+4:])
				if mask&syscall.IN_Q_OVERFLOW != 0 {
					t.Fatal("inotify overflow invalidates the measurement")
				}
				if mask&syscall.IN_OPEN != 0 {
					name, ok := watches[wd]
					if !ok {
						t.Fatalf("unexpected watch %d", wd)
					}
					counts[name]++
				}
				i += syscall.SizeofInotifyEvent + int(binary.NativeEndian.Uint32(buf[i+12:]))
			}
		}
		return counts
	}
}

func dedupMeasure(t *testing.T, count int) dedupVisits {
	t.Helper()
	root := t.TempDir()
	files := map[string]string{"requested.txt": "requested content\n"}
	var names []string
	for i := 0; i < count; i++ {
		name := fmt.Sprintf("unrelated-%03d.txt", i)
		names = append(names, name)
		files[name] = "unrelated content\n"
	}
	rel, digest := stagedBundle(t, root, files)
	a, err := verifyEvidenceManifest(root, rel, digest)
	if err != nil {
		t.Fatal(err)
	}
	drain := dedupWatch(t, a.dir, names)
	if err := a.reverify(); err != nil {
		t.Fatal(err)
	}
	shared := drain()
	sh := &shaping{evidence: a}
	tl := &tools.Tools{Root: root, Enabled: []string{tools.ReadFileTool}}
	out, err := sh.runChecked(tl, tools.ReadFileTool, map[string]any{"path": filepath.ToSlash(filepath.Join(filepath.Dir(rel), "requested.txt"))})
	if err != nil {
		t.Fatal(err)
	}
	return dedupVisits{Count: count, Shared: shared, Listed: drain(), Text: out.Text}
}

func TestDeduplicateUnrelatedEvidenceAcceptance(t *testing.T) {
	r := dedupReport{}
	switch os.Getenv("DEDUP_EVIDENCE_CASE") {
	case "path":
		for _, count := range []int{10, 100} {
			r.Visits = append(r.Visits, dedupMeasure(t, count))
		}
	case "invalid", "drift":
		root := t.TempDir()
		rel, digest := stagedBundle(t, root, map[string]string{"requested.txt": "requested content\n", "unrelated.txt": "unrelated content\n"})
		a, err := verifyEvidenceManifest(root, rel, digest)
		if err != nil {
			t.Fatal(err)
		}
		if os.Getenv("DEDUP_EVIDENCE_CASE") == "invalid" {
			if err := os.WriteFile(filepath.Join(a.dir, "unrelated.txt"), []byte("changed unrelated content\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			if e, ok := sys.AsError(a.reverify()); ok {
				r.Class, r.Reason, r.Exit = e.Class, e.Reason, e.Exit
			}
		} else {
			if err := os.WriteFile(filepath.Join(a.dir, "requested.txt"), []byte("changed requested content\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			sh := &shaping{evidence: a}
			out, err := sh.runChecked(&tools.Tools{Root: root, Enabled: []string{tools.ReadFileTool}}, tools.ReadFileTool, map[string]any{"path": filepath.ToSlash(filepath.Join(filepath.Dir(rel), "requested.txt"))})
			if err != nil {
				t.Fatal(err)
			}
			r.Drift = out.Text
		}
	case "existing":
		TestVerifyEvidenceManifestBoundaries(t)
		TestVerifyEvidenceManifestRejectsBadShape(t)
		TestEvidenceEmptyAndBundleLinkDrift(t)
		r.Existing = !t.Failed()
	default:
		t.Fatal("TestDeduplicateUnrelatedEvidenceAcceptance: unknown case")
	}
	data, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(os.Getenv("DEDUP_EVIDENCE_REPORT"), data, 0o600); err != nil {
		t.Fatal(err)
	}
}
