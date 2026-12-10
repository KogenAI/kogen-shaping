package shape

import (
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/KogenAI/kogen-coordinator/project"
	"github.com/KogenAI/kogen-loop/sys"
	"github.com/KogenAI/kogen-loop/tools"
)

// A staged evidence manifest binds a learner bundle under the checkout's already ignored
// .kogen/local/ directory by its exact SHA-256. Shape verifies it before any model call, names
// it and its listed files (labelled non-authoritative) in the first context, and serves only
// the listed bytes through read_file, re-verified at read time. Nothing else in the bundle
// directory is readable or enumerable, and no file body is sent automatically.
const (
	evidenceManifestMaxBytes   = 65536
	evidenceManifestMaxEntries = 256
	evidenceFileMaxBytes       = 1048576
)

var evidenceDigestRe = regexp.MustCompile(`^[0-9a-f]{64}$`)

// evidenceFile is one listed entry of a verified manifest.
type evidenceFile struct {
	Path     string
	SHA256   string
	Bytes    int
	identity fs.FileInfo
}

// evidenceAttachment is a manifest verified against the staged bundle.
type evidenceAttachment struct {
	root    string // the checkout root
	relPath string // the manifest path, relative to the checkout, slash-separated
	dir     string // the bundle directory: the directory that contains the manifest
	relDir  string // the bundle directory relative to the checkout
	sha256  string
	row     string
	files   []evidenceFile // sorted by path
	listed  map[string]evidenceFile
}

func evidenceFail(reason, detail string) error {
	return sys.Fail("shape", "evidence_"+reason, detail, 1)
}

// readEvidenceBounded reads one extra byte to distinguish an exact-limit input
// from an oversized one without consuming the remaining payload.
func readEvidenceBounded(path string, limit int) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(io.LimitReader(f, int64(limit)+1))
}

// verifyEvidenceManifest verifies the attachment after the checkout is located and before
// provider authentication or any model call. Both inputs are given or neither; the manifest
// must resolve inside .kogen/local/ of the checkout. nil, nil means no attachment.
func verifyEvidenceManifest(root, manifest, expected string) (*evidenceAttachment, error) {
	if manifest == "" && expected == "" {
		return nil, nil
	}
	if manifest == "" || expected == "" {
		return nil, sys.Fail("shape", "evidence_usage", "--evidence-manifest and --evidence-manifest-sha256 must be given together", 2)
	}
	if !evidenceDigestRe.MatchString(expected) {
		return nil, sys.Fail("shape", "evidence_usage", "--evidence-manifest-sha256 must be the full 64-character lowercase SHA-256 of the manifest bytes, given with --evidence-manifest", 2)
	}
	abs := manifest
	if !filepath.IsAbs(abs) {
		abs = filepath.Join(root, abs)
	}
	abs = filepath.Clean(abs)
	rel, err := filepath.Rel(root, abs)
	if err != nil || rel == ".." || strings.HasPrefix(rel, "../") || filepath.IsAbs(rel) {
		return nil, evidenceFail("outside_local", manifest+" must resolve inside .kogen/local/ of the selected checkout; restage the manifest there")
	}
	rel = filepath.ToSlash(rel)
	if !strings.HasPrefix(rel, ".kogen/local/") {
		return nil, evidenceFail("outside_local", manifest+" must resolve inside .kogen/local/ of the selected checkout; restage the manifest there")
	}
	var info fs.FileInfo
	cur := root
	for _, part := range strings.Split(rel, "/") {
		cur = filepath.Join(cur, part)
		var err error
		info, err = os.Lstat(cur)
		if err != nil {
			return nil, evidenceFail("missing_manifest", rel+" cannot be read; restage the manifest and bind its exact SHA-256")
		}
		if info.Mode()&fs.ModeSymlink != 0 {
			return nil, evidenceFail("link", rel+" is reached through a symbolic link; restage the bundle without links")
		}
	}
	if !info.Mode().IsRegular() {
		return nil, evidenceFail("missing_manifest", rel+" is not a regular file; restage the manifest as one")
	}
	data, err := readEvidenceBounded(abs, evidenceManifestMaxBytes)
	if err != nil {
		return nil, evidenceFail("missing_manifest", rel+" cannot be read; restage the manifest and bind its exact SHA-256")
	}
	if len(data) > evidenceManifestMaxBytes {
		return nil, evidenceFail("oversized_manifest", rel+" is larger than "+strconv.Itoa(evidenceManifestMaxBytes)+" bytes; restage a smaller manifest")
	}
	if ContentHash(data) != expected {
		return nil, evidenceFail("digest_mismatch", rel+" does not match the expected SHA-256; restage the manifest and bind its exact digest")
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, evidenceFail("malformed_manifest", rel+` must be a JSON object {"row": <string>, "files": {<relative path>: <sha256>}}; restage the manifest in that form`)
	}
	for k := range raw {
		if k != "row" && k != "files" {
			return nil, evidenceFail("malformed_manifest", rel+` carries the unknown field `+k+`; it must hold only row and files; restage the manifest in that form`)
		}
	}
	var doc struct {
		Row   *string           `json:"row"`
		Files map[string]string `json:"files"`
	}
	if err := json.Unmarshal(data, &doc); err != nil || doc.Row == nil || doc.Files == nil {
		return nil, evidenceFail("malformed_manifest", rel+` must be a JSON object {"row": <string>, "files": {<relative path>: <sha256>}}; restage the manifest in that form`)
	}
	if len(doc.Files) > evidenceManifestMaxEntries {
		return nil, evidenceFail("too_many_entries", rel+" lists more than "+strconv.Itoa(evidenceManifestMaxEntries)+" files; restage a smaller bundle")
	}
	keys := make([]string, 0, len(doc.Files))
	for k := range doc.Files {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	a := &evidenceAttachment{root: root, relPath: rel, dir: filepath.Dir(abs), relDir: filepath.ToSlash(filepath.Dir(rel)), sha256: expected, row: *doc.Row, listed: map[string]evidenceFile{}}
	for _, key := range keys {
		if key == "." || !filepath.IsLocal(key) || hasDotDotComponent(key) {
			return nil, evidenceFail("unsafe_key", key+" must be a relative path inside the bundle with no .. component and no absolute form; restage the manifest entry")
		}
		digest := doc.Files[key]
		if !evidenceDigestRe.MatchString(digest) {
			return nil, evidenceFail("malformed_entry", key+" must map to the 64-character lowercase SHA-256 of its bytes; restage the manifest entry")
		}
		f, _, err := verifyEvidenceFile(a.dir, key, digest, nil)
		if err != nil {
			return nil, err
		}
		a.files = append(a.files, f)
		a.listed[key] = f
	}
	return a, nil
}

// hasDotDotComponent rejects traversal even when cleaning would remain inside the bundle.
func hasDotDotComponent(key string) bool {
	for _, part := range strings.Split(filepath.ToSlash(key), "/") {
		if part == ".." {
			return true
		}
	}
	return false
}

// verifyEvidenceFile returns the bytes verified from the opened regular file. Its
// identity must match both the inspected path and, on later reads, the attachment.
func verifyEvidenceFile(dir, key, digest string, bound fs.FileInfo) (evidenceFile, []byte, error) {
	cur := dir
	parts := strings.Split(key, "/")
	var inspected fs.FileInfo
	for i, part := range parts {
		cur = filepath.Join(cur, part)
		info, err := os.Lstat(cur)
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				return evidenceFile{}, nil, evidenceFail("missing_file", key+" is listed but missing; restage the bundle with every listed file")
			}
			return evidenceFile{}, nil, evidenceFail("missing_file", key+" cannot be read; restage the bundle")
		}
		if info.Mode()&fs.ModeSymlink != 0 {
			return evidenceFile{}, nil, evidenceFail("link", key+" is reached through a symbolic link; restage the bundle without links")
		}
		if i == len(parts)-1 {
			if !info.Mode().IsRegular() {
				return evidenceFile{}, nil, evidenceFail("not_regular", key+" is not a regular file; restage it as one")
			}
			inspected = info
		}
	}
	f, err := os.Open(cur)
	if err != nil {
		return evidenceFile{}, nil, evidenceFail("missing_file", key+" cannot be read; restage the bundle")
	}
	defer f.Close()
	opened, err := f.Stat()
	if err != nil {
		return evidenceFile{}, nil, evidenceFail("missing_file", key+" cannot be read; restage the bundle")
	}
	if !os.SameFile(inspected, opened) || (bound != nil && !os.SameFile(bound, opened)) {
		return evidenceFile{}, nil, evidenceIdentityError(key)
	}
	data, err := io.ReadAll(io.LimitReader(f, int64(evidenceFileMaxBytes)+1))
	if err != nil {
		return evidenceFile{}, nil, evidenceFail("missing_file", key+" cannot be read; restage the bundle")
	}
	if len(data) > evidenceFileMaxBytes {
		return evidenceFile{}, nil, evidenceFail("oversized_file", key+" is larger than "+strconv.Itoa(evidenceFileMaxBytes)+" bytes; restage a smaller file")
	}
	if ContentHash(data) != digest {
		return evidenceFile{}, nil, evidenceFail("file_digest", key+" does not match the verified manifest; restage the bundle and bind its new manifest")
	}
	return evidenceFile{Path: key, SHA256: digest, Bytes: len(data), identity: opened}, data, nil
}
func evidenceIdentityError(key string) error {
	return evidenceFail("file_identity", key+" is not the verified file; restage the bundle and bind its new manifest")
}

// reverify verifies the whole bundle again against the bound manifest and identities.
func (a *evidenceAttachment) reverify() error {
	fresh, err := verifyEvidenceManifest(a.root, a.relPath, a.sha256)
	if err != nil {
		return err
	}
	for _, file := range a.files {
		if !os.SameFile(file.identity, fresh.listed[file.Path].identity) {
			return evidenceIdentityError(file.Path)
		}
	}
	return nil
}

// verifyListedFile checks custody from the checkout through the bundle directory,
// then returns only the requested entry's verified bytes.
func (a *evidenceAttachment) verifyListedFile(file evidenceFile) ([]byte, error) {
	cur := a.root
	for _, part := range strings.Split(a.relDir, "/") {
		cur = filepath.Join(cur, part)
		info, err := os.Lstat(cur)
		if err != nil {
			return nil, evidenceFail("missing_manifest", a.relPath+" cannot be read; restage the manifest and bind its exact SHA-256")
		}
		if info.Mode()&fs.ModeSymlink != 0 {
			return nil, evidenceFail("link", a.relPath+" is reached through a symbolic link; restage the bundle without links")
		}
	}
	_, data, err := verifyEvidenceFile(a.dir, file.Path, file.SHA256, file.identity)
	return data, err
}

// contextLine is the first context's naming of the attachment: identity and listed files,
// labelled non-authoritative, without file bodies or unlisted names.
func (a *evidenceAttachment) contextLine() (string, error) {
	files := make([]any, len(a.files))
	for i, f := range a.files {
		files[i] = map[string]any{"path": f.Path, "sha256": f.SHA256, "bytes": f.Bytes}
	}
	enc, err := project.EncodeJSON(map[string]any{"authority": "non-authoritative", "row": a.row, "sha256": a.sha256, "files": files})
	if err != nil {
		return "", err
	}
	return "Evidence manifest: " + string(enc), nil
}

// referenceInputs records the verified references rendered by contextLine, not their bodies.
func (a *evidenceAttachment) referenceInputs() []inputEntry {
	entries := make([]inputEntry, 0, len(a.files))
	for _, file := range a.files {
		entries = append(entries, inputEntry{Kind: "document", ID: ContentHash([]byte("evidence:" + file.Path)), SHA256: &file.SHA256, Disposition: "skipped", Reason: "reference_only"})
	}
	return entries
}

// event is the run's evidence_attachment record: identity only, never artifact bytes.
func (a *evidenceAttachment) event(requestSHA, revision, checkout string) map[string]any {
	files := make([]any, len(a.files))
	for i, f := range a.files {
		files[i] = map[string]any{"path": f.Path, "sha256": f.SHA256}
	}
	return map[string]any{"event": "evidence_attachment", "manifest_sha256": a.sha256, "manifest_path": a.relPath, "row": a.row, "request_sha256": requestSHA, "revision": revision, "checkout": checkout, "files": files}
}

// expand is the absolute, cleaned form of a tool path argument against the checkout.
func (a *evidenceAttachment) expand(path string) string {
	if path == "~" || strings.HasPrefix(path, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			path = home + path[1:]
		}
	}
	if !filepath.IsAbs(path) {
		path = filepath.Join(a.root, path)
	}
	return filepath.Clean(path)
}

// relToBundle is abs relative to the bundle directory and whether it lies inside it.
func (a *evidenceAttachment) relToBundle(dir, abs string) (string, bool) {
	rel, err := filepath.Rel(dir, abs)
	if err != nil || rel == ".." || strings.HasPrefix(rel, "../") || filepath.IsAbs(rel) {
		return "", false
	}
	return rel, true
}

// run applies the verified bundle's constraints to one native read-only tool call; every other
// call runs the ordinary tool. Listed reads are presented from the verified buffer, never
// from another path read; unrelated entries are validated at the shared bundle boundaries.
func (a *evidenceAttachment) run(tl *tools.Tools, name string, args map[string]any) (tools.Output, error) {
	path, _ := args["path"].(string)
	switch name {
	case tools.ReadFileTool:
		if path == "" {
			break
		} // a malformed call: the ordinary tool refuses it
		abs := a.expand(path)
		if rel, inside := a.relToBundle(a.dir, abs); inside {
			file, listed := a.listed[filepath.ToSlash(rel)]
			if !listed || rel == "." {
				return a.unlisted(path), nil
			}
			data, err := a.verifyListedFile(file)
			if err != nil {
				return evidenceToolOutput(err), nil
			}
			if !slices.Contains(tl.Enabled, name) {
				return tl.Run(name, args)
			}
			return evidenceReadOutput(data, path, args), nil
		}
		// A link outside the bundle must not reach into it either.
		if resolved, err := filepath.EvalSymlinks(abs); err == nil {
			if dir, err := filepath.EvalSymlinks(a.dir); err == nil {
				if _, inside := a.relToBundle(dir, resolved); inside {
					return a.unlisted(path), nil
				}
			}
		}
	case tools.ListFilesTool, tools.SearchTextTool:
		if path != "" {
			if _, inside := a.relToBundle(a.dir, a.expand(path)); inside {
				return tools.Output{Text: "evidence_unlisted: " + path + " is inside the evidence bundle, which is never listed or searched; read its listed files with read_file. Restage the bundle with a manifest that lists the files you need."}, nil
			}
		}
		out, err := tl.Run(name, args)
		if err != nil {
			return out, err
		}
		out.Text = a.filterBundle(out.Text, name == tools.SearchTextTool)
		return out, nil
	}
	return tl.Run(name, args)
}

// unlisted refuses a read of a bundle path the manifest does not list, without reading it.
func (a *evidenceAttachment) unlisted(path string) tools.Output {
	return tools.Output{Text: "evidence_unlisted: " + path + " is not a listed file of the verified evidence manifest; only its listed entries are readable. Restage the bundle with a manifest that lists the files you need."}
}

// evidenceToolOutput is a typed attachment refusal as a tool result: it begins with the
// evidence_ reason and carries none of the file's bytes.
func evidenceToolOutput(err error) tools.Output {
	if e, ok := sys.AsError(err); ok {
		return tools.Output{Text: e.Reason + ": " + e.Detail}
	}
	return tools.Output{Text: "evidence_unlisted: the file cannot be served; restage the bundle"}
}

// filterBundle drops the lines of a listing or search that name a path inside the bundle
// directory, so the bundle is never enumerated even through an ancestor path.
func (a *evidenceAttachment) filterBundle(text string, search bool) string {
	if text == "" || strings.HasPrefix(text, "error:") || strings.HasPrefix(text, "refused:") || strings.HasPrefix(text, "(") {
		return text
	}
	lines := strings.Split(text, "\n")
	kept := lines[:0]
	for _, line := range lines {
		p := line
		if search {
			if i := strings.IndexByte(p, ':'); i >= 0 {
				p = p[:i]
			}
		}
		if strings.HasPrefix(p, `"`) {
			if u, err := strconv.Unquote(p); err == nil {
				p = u
			}
		}
		if p == a.relDir || strings.HasPrefix(p, a.relDir+"/") {
			continue
		}
		kept = append(kept, line)
	}
	if len(kept) == 0 {
		if search {
			return "(no matches)"
		}
		return "(no files)"
	}
	return strings.Join(kept, "\n")
}
