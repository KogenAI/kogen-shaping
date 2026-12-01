package shape

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	kosys "github.com/KogenAI/kogen-loop/sys"
)

// wantEvidenceError asserts a typed shape/evidence_* refusal with exit 1.
func wantEvidenceError(t *testing.T, err error, reason string) {
	t.Helper()
	e, ok := kosys.AsError(err)
	if !ok || e.Class != "shape" || e.Reason != reason || e.Exit != 1 {
		t.Fatalf("want shape/%s (exit 1), got %v", reason, err)
	}
}

func manifestSHA(s string) string {
	h := sha256.Sum256([]byte(s))
	return hex.EncodeToString(h[:])
}

// stagedBundle writes a synthetic bundle under root's ignored .kogen/local/ and returns the
// manifest's checkout-relative path and the digest of its exact bytes.
func stagedBundle(t *testing.T, root string, files map[string]string) (string, string) {
	t.Helper()
	dir := filepath.Join(root, ".kogen", "local", "evidence", "bundle")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for rel, body := range files {
		full := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	digests := map[string]string{}
	for rel, body := range files {
		digests[rel] = manifestSHA(body)
	}
	doc, err := json.Marshal(map[string]any{"row": "row-unit", "files": digests})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "manifest.json"), doc, 0o644); err != nil {
		t.Fatal(err)
	}
	return ".kogen/local/evidence/bundle/manifest.json", manifestSHA(string(doc))
}

func TestVerifyEvidenceManifestBoundaries(t *testing.T) {
	t.Run("file at the byte limit verifies and one byte over is refused", func(t *testing.T) {
		root := t.TempDir()
		rel, sha := stagedBundle(t, root, map[string]string{"a.txt": strings.Repeat("x", 1048576)})
		a, err := verifyEvidenceManifest(root, rel, sha)
		if err != nil || a == nil || a.files[0].Bytes != 1048576 {
			t.Fatalf("limit-size file refused: %+v %v", a, err)
		}
		rel, sha = stagedBundle(t, root, map[string]string{"a.txt": strings.Repeat("x", 1048577)})
		_, err = verifyEvidenceManifest(root, rel, sha)
		wantEvidenceError(t, err, "evidence_oversized_file")
	})
	t.Run("256 entries verify and 257 are refused", func(t *testing.T) {
		root := t.TempDir()
		files := map[string]string{}
		for i := 0; i < 256; i++ {
			files[filepath.Join("f", string(rune('a'+i/26)), string(rune('a'+i%26))+".txt")] = "x"
		}
		rel, sha := stagedBundle(t, root, files)
		if _, err := verifyEvidenceManifest(root, rel, sha); err != nil {
			t.Fatalf("256 entries refused: %v", err)
		}
		files["extra.txt"] = "x"
		rel, sha = stagedBundle(t, root, files)
		_, err := verifyEvidenceManifest(root, rel, sha)
		wantEvidenceError(t, err, "evidence_too_many_entries")
	})
	t.Run("manifest at the byte limit verifies and one byte over is refused", func(t *testing.T) {
		root := t.TempDir()
		dir := filepath.Join(root, ".kogen", "local", "evidence", "bundle")
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
		docFor := func(n int) []byte {
			doc, err := json.Marshal(map[string]any{"row": strings.Repeat("r", n), "files": map[string]string{"a.txt": manifestSHA("x")}})
			if err != nil {
				t.Fatal(err)
			}
			return doc
		}
		pad := 65536 - len(docFor(0))
		for _, size := range []struct {
			bytes int
			want  string
		}{{65536, ""}, {65537, "evidence_oversized_manifest"}} {
			doc := docFor(pad + size.bytes - 65536)
			if len(doc) != size.bytes {
				t.Fatalf("fixture is %d bytes, want %d", len(doc), size.bytes)
			}
			if err := os.WriteFile(filepath.Join(dir, "manifest.json"), doc, 0o644); err != nil {
				t.Fatal(err)
			}
			rel := ".kogen/local/evidence/bundle/manifest.json"
			_, err := verifyEvidenceManifest(root, rel, manifestSHA(string(doc)))
			if size.want == "" {
				if err != nil {
					t.Fatalf("limit-size manifest refused: %v", err)
				}
			} else {
				wantEvidenceError(t, err, size.want)
			}
		}
	})
}

func TestVerifyEvidenceManifestRejectsBadShape(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, ".kogen", "local", "evidence", "bundle")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	rel := ".kogen/local/evidence/bundle/manifest.json"
	write := func(body string) string {
		if err := os.WriteFile(filepath.Join(dir, "manifest.json"), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		return manifestSHA(body)
	}
	digest := manifestSHA("x")
	for _, c := range []struct {
		name, body, want string
	}{
		{"malformed", "{", "evidence_malformed_manifest"},
		{"not an object", "[]", "evidence_malformed_manifest"},
		{"missing row", `{"files":{"a.txt":"` + digest + `"}}`, "evidence_malformed_manifest"},
		{"bad entry digest", `{"row":"r","files":{"a.txt":"XYZ"}}`, "evidence_malformed_entry"},
		{"internal traversal", `{"row":"r","files":{"sub/../a.txt":"` + digest + `"}}`, "evidence_unsafe_key"},
		{"escape", `{"row":"r","files":{"../a.txt":"` + digest + `"}}`, "evidence_unsafe_key"},
		{"absolute", `{"row":"r","files":{"/a.txt":"` + digest + `"}}`, "evidence_unsafe_key"},
		{"manifest digest mismatch", "", "evidence_digest_mismatch"},
	} {
		t.Run(c.name, func(t *testing.T) {
			sha := write(c.body)
			if c.name == "manifest digest mismatch" {
				sha = strings.Repeat("0", 64)
			}
			_, err := verifyEvidenceManifest(root, rel, sha)
			wantEvidenceError(t, err, c.want)
		})
	}
	t.Run("outside the local directory", func(t *testing.T) {
		sha := write(`{"row":"r","files":{"a.txt":"` + digest + `"}}`)
		outside := filepath.Join(root, "manifest.json")
		if err := os.Rename(filepath.Join(dir, "manifest.json"), outside); err != nil {
			t.Fatal(err)
		}
		_, err := verifyEvidenceManifest(root, "manifest.json", sha)
		wantEvidenceError(t, err, "evidence_outside_local")
	})
	t.Run("link instead of a regular file", func(t *testing.T) {
		sha := write(`{"row":"r","files":{"a.txt":"` + digest + `"}}`)
		if err := os.Remove(filepath.Join(dir, "a.txt")); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(filepath.Join(root, "elsewhere.txt"), filepath.Join(dir, "a.txt")); err != nil {
			t.Fatal(err)
		}
		_, err := verifyEvidenceManifest(root, rel, sha)
		wantEvidenceError(t, err, "evidence_link")
	})
}

func TestEvidenceEmptyAndBundleLinkDrift(t *testing.T) {
	root := t.TempDir()
	rel, digest := stagedBundle(t, root, map[string]string{})
	a, err := verifyEvidenceManifest(root, rel, digest)
	if err != nil || a == nil || len(a.files) != 0 {
		t.Fatalf("empty bundle: %v", err)
	}
	rel, digest = stagedBundle(t, root, map[string]string{"a.txt": "x"})
	a, err = verifyEvidenceManifest(root, rel, digest)
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(root, ".kogen/local/evidence/bundle")
	if err := os.Rename(dir, dir+"-moved"); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(dir+"-moved", dir); err != nil {
		t.Fatal(err)
	}
	out, err := a.run(nil, "read_file", map[string]any{"path": ".kogen/local/evidence/bundle/a.txt"})
	if err != nil || !strings.HasPrefix(out.Text, "evidence_") || strings.Contains(out.Text, "1: x") {
		t.Fatalf("drift read: %+v %v", out, err)
	}
}
