package shape

import (
	"context"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/KogenAI/kogen-coordinator/git"
	"github.com/KogenAI/kogen-coordinator/project"
	"github.com/KogenAI/kogen-loop/sys"
	"github.com/KogenAI/kogen-verification/verify"
)

// The static gate: before a shaped package is published or approved, the repository's configured
// checks (commands.checks) run unchanged in a fresh copy of the exact candidate, and a failure is
// attributed to the shaped files only when it is theirs. A check that fails without them, or that
// cannot run, leaves the shaped files unestablished by it; nothing is waived or approximated.

const (
	staticPassed       = "passed"
	staticAttributable = "attributable"
	staticPreexisting  = "preexisting"
	staticFlaky        = "flaky"
	staticUnavailable  = "unavailable"
	staticNotRun       = "not_run"

	staticChecked = "checked"
	staticUnknown = "unknown"
	staticNone    = "none"
	staticRefused = "refused"

	staticGate = "static_checks"
)

// testSuiteCheck matches a configured check that runs a test suite or a whole-repository validator
// script (validate_repo.py, validate_release.py, validate_all.py), which the gate never runs. A make or
// gmake line with the target test, tests, spec, specs, check, ci or verify counts too; a bare -C takes
// the next word as its directory, so that word is never read as the target.
var testSuiteCheck = regexp.MustCompile(`(?:^|[\s;&|(\x60])(?:(?:go|cargo|dotnet|mix|deno|bun)\s+test|(?:npm|pnpm|yarn)\s+(?:run\s+)?test|g?make(?:\s+(?:-C\s+[^\s;&|()\x60]+|-(?:[^\sC;&|()\x60][^\s;&|()\x60]*|C[^\s;&|()\x60]+)?|[^\s;&|()\x60-][^\s;&|()\x60]*))*\s+(?:tests?|specs?|check|ci|verify)|pytest|jest|vitest|mocha|rspec|(?:\./)?(?:bin/)?(?:rails|rake)\s+test(?::[\w:.-]+)?|(?:[^\s;&|()\x60]*/)?validate_(?:repo|release|all)\.py)(?:$|[\s;&|)\x60])`)

// missingProgram matches the line a shell prints for a program it cannot find.
var missingProgram = regexp.MustCompile(`(?m)^(?:\S*/)?(?:sh|bash|dash|zsh|ksh): (?:line [0-9]+: |[0-9]+: )?([^\s:]+): (?:command )?not found\s*$`)

// staticRunCommand runs one configured check in the fresh copy. It is a seam for tests, which
// stand a fake command in for the real process; production always runs the command in the session.
var staticRunCommand = func(ctx context.Context, s *sys.Session, command, dir string, opts sys.Options) (sys.Result, error) {
	return s.RunContext(ctx, command, dir, opts)
}

// staticCheck is the result of one configured check.
type staticCheck struct {
	Name   string   `json:"name"`
	Run    string   `json:"run"`
	Status string   `json:"status"`
	Exit   *int     `json:"exit,omitempty"`
	Paths  []string `json:"paths"`
	Reason string   `json:"reason,omitempty"`
	Output string   `json:"output"`
	Trace  string   `json:"trace"`
	// Failing and TracedFailing are the failing lines of the plain run and of the traced re-run of a
	// flaky check; every other status omits them.
	Failing       []string `json:"failing,omitempty"`
	TracedFailing []string `json:"traced_failing,omitempty"`
	// WallMS is the wall time of the run of the check on the candidate in the copy (the plain run and
	// the traced re-run of a failing one); BaseWallMS is that of the base run when it executed in
	// this gate run. Both are 0 when there was no such run.
	WallMS     int64 `json:"wall_ms"`
	BaseWallMS int64 `json:"base_wall_ms"`
}

type staticFile struct {
	Path   string `json:"path"`
	SHA256 string `json:"sha256"`
}

// staticRun is the result of one run of the gate on one candidate.
type staticRun struct {
	Outcome string        `json:"outcome"`
	Dir     string        `json:"dir"`
	Head    string        `json:"head"`
	Tree    string        `json:"tree"`
	SHA256  string        `json:"sha256"`
	Files   []staticFile  `json:"files"`
	Checks  []staticCheck `json:"checks"`
	// CopyMS is the wall time to build the fresh copy and its seeded dependencies; 0 when no copy was made.
	CopyMS int64 `json:"copy_ms"`

	attempt int // the submission that ran it (Shape)
	// kept is the prepared copy this run leaves for the session (nil: the copy was removed).
	kept *staticPreparedCopy
}

// staticRecord is .kogen/local/static-checks/<slug>.json.
type staticRecord struct {
	Version int `json:"version"`
	staticRun
}

func staticRecordPath(root, slug string) string {
	return filepath.Join(root, ".kogen/local/static-checks", slug+".json")
}

func writeStaticRecord(root, slug string, run *staticRun) error {
	b, err := json.Marshal(staticRecord{1, *run})
	if err != nil {
		return err
	}
	path := staticRecordPath(root, slug)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, append(b, '\n'), 0o666)
}

// isTestSuiteCheck reports whether a configured command runs a test suite.
func isTestSuiteCheck(run string) bool { return testSuiteCheck.MatchString(run) }

// staticUnavailableReason is why a finished check says nothing about the files: it timed out, its
// shell could not find a program (whatever the exit status), or it exited 126 or 127.
func staticUnavailableReason(res sys.Result) (string, bool) {
	if res.TimedOut {
		return fmt.Sprintf("timed out after %d s", int(verify.StepTimeout.Seconds())), true
	}
	if m := missingProgram.FindStringSubmatch(res.Output); m != nil {
		return m[1] + " not found", true
	}
	if res.Status == 126 || res.Status == 127 {
		return fmt.Sprintf("exit %d", res.Status), true
	}
	return "", false
}

func isNameByte(b byte) bool {
	return b >= '0' && b <= '9' || b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z'
}

// occurrence returns whether text names path p, and the first location (":<line>[:<column>]")
// that directly follows an occurrence of it. A name is an occurrence of p whose neighbours do not
// continue a longer path.
func occurrence(text, p string) (named bool, location string) {
	for from := 0; from <= len(text)-len(p); {
		i := strings.Index(text[from:], p)
		if i < 0 {
			break
		}
		i += from
		from = i + 1
		end := i + len(p)
		if i > 0 {
			if b := text[i-1]; isNameByte(b) || b == '_' || b == '-' || b == '.' {
				continue
			}
		}
		if end < len(text) {
			b := text[end]
			if isNameByte(b) || b == '_' || b == '-' || b == '/' {
				continue
			}
			if b == '.' && end+1 < len(text) && isNameByte(text[end+1]) {
				continue
			}
		}
		named = true
		if loc := locationAt(text, end); loc != "" {
			return true, loc
		}
	}
	return named, ""
}

// locationAt is ":<line>" or ":<line>:<column>" at text[at:], "" when there is none.
func locationAt(text string, at int) string {
	digits := func(from int) int {
		n := from
		for n < len(text) && text[n] >= '0' && text[n] <= '9' {
			n++
		}
		return n
	}
	if at >= len(text) || text[at] != ':' {
		return ""
	}
	line := digits(at + 1)
	if line == at+1 {
		return ""
	}
	if line < len(text) && text[line] == ':' {
		if col := digits(line + 1); col > line+1 {
			return text[at:col]
		}
	}
	return text[at:line]
}

// namedPaths are the paths of candidates that text names, sorted.
func namedPaths(candidates []string, texts ...string) []string {
	var out []string
	for _, p := range candidates {
		for _, text := range texts {
			if named, _ := occurrence(text, p); named {
				out = append(out, p)
				break
			}
		}
	}
	sort.Strings(out)
	return out
}

var digitRun = regexp.MustCompile(`[0-9]+`)

// failingLines are the failing lines of an output: its trimmed lines that mention fail, error, panic
// or exception (any case) and are not shell trace lines (starting with "+"), every run of decimal
// digits replaced by "#", de-duplicated and sorted.
func failingLines(output string) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, line := range strings.Split(output, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "+") {
			continue
		}
		low := strings.ToLower(line)
		if !strings.Contains(low, "fail") && !strings.Contains(low, "error") && !strings.Contains(low, "panic") && !strings.Contains(low, "exception") {
			continue
		}
		line = digitRun.ReplaceAllString(line, "#")
		if !seen[line] {
			seen[line] = true
			out = append(out, line)
		}
	}
	sort.Strings(out)
	return out
}

// boundedLines is each line as feedback and evidence carry it: redacted, then cut.
func (g *staticGateRunner) boundedLines(lines []string) []string {
	out := make([]string, len(lines))
	for i, l := range lines {
		out[i] = g.bounded(l)
	}
	return out
}

// staticEntries are the entries of the paths: p:<line>[:<column>] from the first located
// occurrence in the output, else in the trace, else p alone.
func staticEntries(paths []string, output, trace string) []string {
	entries := make([]string, 0, len(paths))
	for _, p := range paths {
		entry := p
		for _, text := range []string{output, trace} {
			if _, loc := occurrence(text, p); loc != "" {
				entry = p + loc
				break
			}
		}
		entries = append(entries, entry)
	}
	return entries
}

// staticGateRunner runs the gate for one session and checkout.
type staticGateRunner struct {
	s        *sys.Session
	repo     *git.Repo
	rd       *verify.Readiness
	cfg      *project.Config
	root     string
	slug     string
	progress func(string)
	// judged receives the lines of failed checks; Shape sets it to print them without its elapsed-time suffix.
	judged func(string)
	redact *verify.Redactor
	base   *staticBaseMemo
	// timeouts is the session's memory of timed-out checks; nil (Approve) remembers nothing.
	timeouts *staticTimeoutMemo
	round    int // the Shape submission this run belongs to
	// now is the shaping clock and uncharged receives the wall time of a timed-out check on it;
	// both nil (Approve) measure and record nothing.
	now       func() time.Time
	uncharged func(time.Duration)
	// timedOut receives the name of a check that ended in a timeout.
	timedOut func(string)
	// keepCopy marks a Shape session: the prepared copy is kept for the next round instead of
	// removed at the end of the run. kept is the copy the session holds; Approve keeps none.
	keepCopy bool
	kept     *staticPreparedCopy
}

// staticTimeoutMemo remembers, for one Shape session only, the checks whose run timed out: by check
// name, command line and the digest of the candidate's lockfiles and manifests, with the round whose
// run timed out. It is never written to a file.
type staticTimeoutMemo struct {
	rounds map[string]int
}

func staticTimeoutKey(name, run, digest string) string {
	return name + "\x00" + run + "\x00" + digest
}

func (m *staticTimeoutMemo) lookup(name, run, digest string) (int, bool) {
	if m == nil {
		return 0, false
	}
	r, ok := m.rounds[staticTimeoutKey(name, run, digest)]
	return r, ok
}

func (m *staticTimeoutMemo) store(name, run, digest string, round int) {
	if m == nil {
		return
	}
	if m.rounds == nil {
		m.rounds = map[string]int{}
	}
	m.rounds[staticTimeoutKey(name, run, digest)] = round
}

// staticLockNames are the lockfiles and manifests the build cache of verify keys on.
var staticLockNames = []string{"mix.lock", "package-lock.json", "npm-shrinkwrap.json", "yarn.lock", "pnpm-lock.yaml", "go.sum", "Cargo.lock",
	"mix.exs", "package.json", "go.mod", "Cargo.toml", ".tool-versions", ".mise.toml", ".nvmrc", ".node-version", ".go-version"}

// lockDigest is a digest of the contents of the lockfiles and manifests (at every depth) of the
// materialized candidate in dir; it does not depend on any toolchain version.
func lockDigest(dir string, paths []string) string {
	var files []string
	for _, p := range paths {
		if slices.Contains(staticLockNames, filepath.Base(p)) {
			files = append(files, p)
		}
	}
	sort.Strings(files)
	h := sha256.New()
	for _, p := range files {
		b, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(p)))
		if err != nil {
			fmt.Fprintf(h, "%s\x00unreadable\x00", p)
			continue
		}
		sum := sha256.Sum256(b)
		fmt.Fprintf(h, "%s\x00%x\x00", p, sum)
	}
	return hex.EncodeToString(h.Sum(nil))
}

// shapingNow is the shaping clock's time, the real clock's when the runner has none.
func (g *staticGateRunner) shapingNow() time.Time {
	if g.now != nil {
		return g.now()
	}
	return time.Now()
}

func newStaticGateRunner(s *sys.Session, repo *git.Repo, rd *verify.Readiness, cfg *project.Config, root, slug string, progress func(string)) *staticGateRunner {
	home := s.Getenv("HOME")
	if home == "" {
		home, _ = os.UserHomeDir()
	}
	return &staticGateRunner{s: s, repo: repo, rd: rd, cfg: cfg, root: root, slug: slug, progress: progress, judged: progress, redact: verify.NewRedactor(s.Env, home), base: loadStaticBase(root, slug)}
}

// bounded is command output as feedback and evidence carry it: redacted, then cut.
func (g *staticGateRunner) bounded(text string) string {
	return verify.Diagnostic(g.redact.Redact(text))
}

// shapedFiles are the regular files under the Intent's folder and its acceptance paths, sorted.
func (g *staticGateRunner) shapedFiles() ([]string, error) {
	var files []string
	dir := filepath.Join(g.root, project.IntentDir(g.slug))
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			if path == dir && errors.Is(err, fs.ErrNotExist) {
				return nil
			}
			return err
		}
		if d.Type().IsRegular() {
			if rel, err := filepath.Rel(g.root, path); err == nil {
				files = append(files, filepath.ToSlash(rel))
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if intent, err := project.LoadIntent(g.root, g.slug); err == nil {
		for _, p := range intent.Acceptance {
			if !filepath.IsLocal(p) {
				continue
			}
			if fi, err := os.Lstat(filepath.Join(g.root, p)); err == nil && fi.Mode().IsRegular() {
				files = append(files, p)
			}
		}
	}
	sort.Strings(files)
	return slices.Compact(files), nil
}

// baseTreeID identifies what a base run sees: the files of the candidate tree without the shaped
// files, by mode, object and path. It is a pure function of that content.
func (g *staticGateRunner) baseTreeID(tree string, shapedPaths []string) (string, error) {
	entries, err := g.repo.TreeEntries(tree)
	if err != nil {
		return "", err
	}
	h := sha256.New()
	for _, e := range entries {
		if slices.Contains(shapedPaths, e.Path) {
			continue
		}
		fmt.Fprintf(h, "%s %s %s %s\x00", e.Mode, e.Type, e.Object, e.Path)
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// staticBase is the raw outcome of one check's base run (without the shaped files).
type staticBase struct {
	Name   string `json:"name"`
	Run    string `json:"run"`
	Tree   string `json:"tree"`
	Status int    `json:"status"`
	Output string `json:"output"`
}

// staticBaseMemo holds base-run results keyed by check name, check command and base tree. It is
// kept in .kogen/local/static-base/<slug>.json so later Shape rounds and Approve reuse it; an
// entry for another name, command or tree is never matched. A nil memo remembers nothing.
type staticBaseMemo struct {
	path    string
	entries []staticBase
}

func staticBasePath(root, slug string) string {
	return filepath.Join(root, ".kogen/local/static-base", slug+".json")
}

func loadStaticBase(root, slug string) *staticBaseMemo {
	m := &staticBaseMemo{path: staticBasePath(root, slug)}
	if b, err := os.ReadFile(m.path); err == nil {
		var rec struct {
			Version int          `json:"version"`
			Entries []staticBase `json:"entries"`
		}
		if json.Unmarshal(b, &rec) == nil && rec.Version == 1 {
			m.entries = rec.Entries
		}
	}
	return m
}

func (m *staticBaseMemo) lookup(name, run, tree string) (sys.Result, bool) {
	if m == nil {
		return sys.Result{}, false
	}
	for _, e := range m.entries {
		if e.Name == name && e.Run == run && e.Tree == tree {
			return sys.Result{Status: e.Status, Output: e.Output}, true
		}
	}
	return sys.Result{}, false
}

// store remembers a finished base run (a timeout is not a function of the tree and is not kept).
// The retained output is redacted; a failure to write only costs the reuse.
func (m *staticBaseMemo) store(name, run, tree string, res sys.Result, redact *verify.Redactor) {
	if m == nil || res.TimedOut {
		return
	}
	m.entries = slices.DeleteFunc(m.entries, func(e staticBase) bool { return e.Name == name && e.Run == run })
	m.entries = append(m.entries, staticBase{name, run, tree, res.Status, redact.Redact(res.Output)})
	b, err := json.Marshal(struct {
		Version int          `json:"version"`
		Entries []staticBase `json:"entries"`
	}{1, m.entries})
	if err != nil || os.MkdirAll(filepath.Dir(m.path), 0o755) != nil {
		return
	}
	_ = os.WriteFile(m.path, append(b, '\n'), 0o666)
}

// shapedCopy is the shaped files as the copy holds them.
type shapedCopy struct {
	path    string
	content []byte
	mode    fs.FileMode
	sum     string
}

func readShaped(dir string, paths []string) ([]shapedCopy, error) {
	var out []shapedCopy
	for _, p := range paths {
		file := filepath.Join(dir, p)
		fi, err := os.Lstat(file)
		if err != nil || !fi.Mode().IsRegular() {
			continue
		}
		b, err := os.ReadFile(file)
		if err != nil {
			return nil, err
		}
		sum := sha256.Sum256(b)
		out = append(out, shapedCopy{p, b, fi.Mode().Perm(), hex.EncodeToString(sum[:])})
	}
	return out, nil
}

// without runs fn with the shaped files removed from dir (empty folders stay), then writes them
// back with their bytes and mode and verifies their SHA-256.
func without(dir string, shaped []shapedCopy, fn func() error) error {
	for _, f := range shaped {
		if err := os.Remove(filepath.Join(dir, f.path)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	runErr := fn()
	var errs []error
	errs = append(errs, runErr)
	for _, f := range shaped {
		file := filepath.Join(dir, f.path)
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			errs = append(errs, err)
			continue
		}
		if err := os.WriteFile(file, f.content, f.mode); err != nil {
			errs = append(errs, err)
			continue
		}
		if err := os.Chmod(file, f.mode); err != nil {
			errs = append(errs, err)
			continue
		}
		b, err := os.ReadFile(file)
		sum := sha256.Sum256(b)
		if err != nil || hex.EncodeToString(sum[:]) != f.sum {
			errs = append(errs, fmt.Errorf("static checks: %s was not restored in the copy", f.path))
		}
	}
	return errors.Join(errs...)
}

// staticPreparedCopy is the static-check copy one Shape session keeps between rounds: the
// directory, the head and candidate tree it holds, the lockfile digest at its last setup and the
// build-cache key its outputs are kept under when it is released. Nothing of it is persisted.
type staticPreparedCopy struct {
	dir         string
	head        string
	tree        string
	setupDigest string
	buildKey    string
}

// releaseStaticCopy keeps the build outputs of a prepared copy in the run's cache and removes it.
func releaseStaticCopy(rd *verify.Readiness, c *staticPreparedCopy) {
	if c == nil {
		return
	}
	rd.KeepBuild(c.buildKey, c.dir)
	os.RemoveAll(c.dir)
}

// updateKeptCopy applies the added, changed, removed and mode-changed files of the diff between
// the kept copy's candidate tree and tree to the kept directory, then verifies that the directory
// equals tree as a fresh Materialize holds it. It returns the number of changed files and the
// paths of tree. Any doubt is an error; the caller then makes a fresh copy.
func (g *staticGateRunner) updateKeptCopy(tree string) (int, []string, error) {
	oldEntries, err := g.repo.TreeEntries(g.kept.tree)
	if err != nil {
		return 0, nil, err
	}
	if err := g.verifyKeptCopy(g.kept.dir, oldEntries); err != nil {
		return 0, nil, err
	}
	newEntries, err := g.repo.TreeEntries(tree)
	if err != nil {
		return 0, nil, err
	}
	old := make(map[string]git.TreeEntry, len(oldEntries))
	for _, e := range oldEntries {
		old[e.Path] = e
	}
	fresh := make(map[string]git.TreeEntry, len(newEntries))
	treePaths := make([]string, 0, len(newEntries))
	n := 0
	for _, e := range newEntries {
		fresh[e.Path] = e
		treePaths = append(treePaths, e.Path)
		if prev, ok := old[e.Path]; ok && prev == e {
			continue
		}
		if err := g.applyTreeEntry(g.kept.dir, e); err != nil {
			return 0, nil, err
		}
		n++
	}
	for p := range old {
		if _, ok := fresh[p]; ok {
			continue
		}
		target, err := copyTarget(g.kept.dir, p)
		if err != nil {
			return 0, nil, err
		}
		if err := os.Remove(target); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return 0, nil, err
		}
		n++
	}
	if err := g.verifyKeptCopy(g.kept.dir, newEntries); err != nil {
		return 0, nil, err
	}
	return n, treePaths, nil
}

// copyTarget is the place of a tree path inside the kept copy; a path that is not local, names
// .git or passes through a symlink is a doubt.
func copyTarget(dir, p string) (string, error) {
	if !filepath.IsLocal(p) || slices.Contains(strings.Split(p, "/"), ".git") {
		return "", fmt.Errorf("static checks: unsafe path %q in the candidate tree", p)
	}
	target := filepath.Join(dir, filepath.FromSlash(p))
	for parent := filepath.Dir(target); parent != dir; parent = filepath.Dir(parent) {
		fi, err := os.Lstat(parent)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return "", err
		}
		if !fi.IsDir() {
			return "", fmt.Errorf("static checks: %s is not a directory in the prepared copy", parent)
		}
	}
	return target, nil
}

// applyTreeEntry writes one added or changed entry of the candidate tree into the kept copy with
// its exact bytes and mode.
func (g *staticGateRunner) applyTreeEntry(dir string, e git.TreeEntry) error {
	target, err := copyTarget(dir, e.Path)
	if err != nil {
		return err
	}
	var mode fs.FileMode
	switch {
	case e.Type == "blob" && e.Mode == "120000":
	case e.Type == "blob" && e.Mode == "100644":
		mode = 0o644
	case e.Type == "blob" && e.Mode == "100755":
		mode = 0o755
	default:
		return fmt.Errorf("static checks: unsupported tree entry %s %s at %s", e.Mode, e.Type, e.Path)
	}
	content, err := g.repo.OK("cat-file", "blob", e.Object)
	if err != nil {
		return err
	}
	if fi, err := os.Lstat(target); err == nil {
		if fi.IsDir() {
			return fmt.Errorf("static checks: %s is a directory in the prepared copy", e.Path)
		}
		if err := os.Remove(target); err != nil {
			return err
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return err
	}
	if e.Mode == "120000" {
		return os.Symlink(content, target)
	}
	if err := os.WriteFile(target, []byte(content), mode); err != nil {
		return err
	}
	return os.Chmod(target, mode)
}

// verifyKeptCopy compares the kept copy with the candidate tree: the same file list, bytes and
// modes outside .git and the ignored paths, as a fresh Materialize holds them.
func (g *staticGateRunner) verifyKeptCopy(dir string, entries []git.TreeEntry) error {
	format, err := g.repo.ObjectFormat()
	if err != nil {
		return err
	}
	if format != "sha1" && format != "sha256" {
		return fmt.Errorf("static checks: unknown object format %q", format)
	}
	out, err := g.repo.At(dir).OK("ls-files", "-z", "--others", "--ignored", "--exclude-standard", "--directory")
	if err != nil {
		return err
	}
	ignored := map[string]bool{".git": true}
	for _, rel := range strings.Split(out, "\x00") {
		if rel = strings.TrimSuffix(rel, "/"); rel != "" {
			ignored[rel] = true
		}
	}
	want := make(map[string]git.TreeEntry, len(entries))
	for _, e := range entries {
		want[e.Path] = e
	}
	seen := make(map[string]bool, len(entries))
	err = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(dir, p)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if rel == "." {
			return nil
		}
		if ignored[rel] {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			return nil
		}
		e, ok := want[rel]
		if !ok {
			return fmt.Errorf("static checks: %s is not in the candidate tree", rel)
		}
		switch {
		case d.Type()&fs.ModeSymlink != 0:
			target, err := os.Readlink(p)
			if err != nil {
				return err
			}
			if e.Mode != "120000" || e.Type != "blob" || blobObjectID(format, []byte(target)) != e.Object {
				return fmt.Errorf("static checks: %s differs from the candidate tree", rel)
			}
		case d.Type().IsRegular():
			b, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			fi, err := d.Info()
			if err != nil {
				return err
			}
			mode := fs.FileMode(0o644)
			if e.Mode == "100755" {
				mode = 0o755
			}
			if e.Type != "blob" || e.Mode == "120000" || fi.Mode().Perm() != mode || blobObjectID(format, b) != e.Object {
				return fmt.Errorf("static checks: %s differs from the candidate tree", rel)
			}
		default:
			return fmt.Errorf("static checks: %s is not a file in the prepared copy", rel)
		}
		seen[rel] = true
		return nil
	})
	if err != nil {
		return err
	}
	for p := range want {
		if !seen[p] {
			return fmt.Errorf("static checks: %s is missing from the prepared copy", p)
		}
	}
	return nil
}

// blobObjectID is the Git object id of content as a blob in the repository's object format.
func blobObjectID(format string, content []byte) string {
	header := fmt.Sprintf("blob %d\x00", len(content))
	if format == "sha256" {
		h := sha256.New()
		h.Write([]byte(header))
		h.Write(content)
		return hex.EncodeToString(h.Sum(nil))
	}
	h := sha1.New()
	h.Write([]byte(header))
	h.Write(content)
	return hex.EncodeToString(h.Sum(nil))
}

// run checks the candidate tree: sha is the hash of the package it holds.
func (g *staticGateRunner) run(ctx context.Context, head, tree, sha string) (*staticRun, error) {
	run := &staticRun{Head: head, Tree: tree, SHA256: sha, Files: []staticFile{}, Checks: []staticCheck{}}
	var selected []string
	for _, c := range g.cfg.Checks {
		sc := staticCheck{Name: c.Name, Run: c.Run, Paths: []string{}}
		if isTestSuiteCheck(c.Run) {
			sc.Status = staticNotRun
		} else {
			selected = append(selected, c.Name)
		}
		run.Checks = append(run.Checks, sc)
	}
	paths, err := g.shapedFiles()
	if err != nil {
		return nil, err
	}
	if len(selected) == 0 {
		g.progress("kogen: no configured static check applies to the shaped files")
		shaped, err := readShaped(g.root, paths)
		if err != nil {
			return nil, err
		}
		for _, f := range shaped {
			run.Files = append(run.Files, staticFile{f.path, f.sum})
		}
		for _, c := range run.Checks {
			g.progress(fmt.Sprintf("kogen: static check %s not run: it runs the test suite", c.Name))
		}
		run.Outcome = staticNone
		return run, nil
	}
	copyStart := time.Now()
	var dir string
	var allPaths []string
	reusedCopy := false
	keepFresh := false
	if g.kept != nil {
		if g.kept.head == head {
			n, treePaths, err := g.updateKeptCopy(tree)
			if err == nil {
				reusedCopy = true
				dir, allPaths = g.kept.dir, treePaths
				plural := "s"
				if n == 1 {
					plural = ""
				}
				g.progress(fmt.Sprintf("kogen: static checks: the prepared copy was updated by diff for %d file%s", n, plural))
				if digest := lockDigest(dir, allPaths); digest != g.kept.setupDigest {
					g.progress("kogen: static checks: setup ran again because the lockfile digest changed")
					key := g.rd.SeedBuild(g.s, dir, g.slug, allPaths)
					if err := g.rd.Setup(ctx, g.s, dir, false); err != nil {
						return nil, err
					}
					g.kept.setupDigest, g.kept.buildKey = digest, key
				}
				g.kept.tree = tree
				run.kept = g.kept
			}
		}
		if !reusedCopy {
			g.progress("kogen: static checks: the prepared copy could not be reused; using a fresh copy")
		}
	}
	if !reusedCopy {
		g.progress("kogen: running static checks on the shaped files in a fresh copy: " + strings.Join(selected, ", "))
		dir = sys.TmpPath("kogen-static")
		remove := true
		defer func() {
			if remove && !keepFresh {
				os.RemoveAll(dir)
			}
		}()
		mat, err := g.repo.Materialize(tree, dir)
		if err != nil {
			return nil, err
		}
		allPaths = mat.Paths
		_ = verify.SeedIgnored(g.root, dir)
		// Build outputs a readiness check of this package left in the run's cache (same lockfiles and
		// toolchain only), so the copy does not compile the dependencies again.
		key := g.rd.SeedBuild(g.s, dir, g.slug, mat.Paths)
		defer func() {
			if remove && !keepFresh {
				g.rd.KeepBuild(key, dir) // runs before the copy is removed
			}
		}()
		digest := lockDigest(dir, allPaths)
		if err := g.rd.Setup(ctx, g.s, dir, false); err != nil {
			return nil, err
		}
		if g.keepCopy {
			run.kept = &staticPreparedCopy{dir: dir, head: head, tree: tree, setupDigest: digest, buildKey: key}
		}
	}
	run.Dir = dir
	run.CopyMS = time.Since(copyStart).Milliseconds()
	shaped, err := readShaped(dir, paths)
	if err != nil {
		return nil, err
	}
	shapedPaths := make([]string, len(shaped))
	for i, f := range shaped {
		shapedPaths[i] = f.path
		run.Files = append(run.Files, staticFile{f.path, f.sum})
	}
	var others []string
	for _, p := range allPaths {
		if !slices.Contains(shapedPaths, p) {
			others = append(others, p)
		}
	}
	opts := sys.Options{Timeout: verify.StepTimeout, KillGroupOnExit: true}
	baseTree := ""
	digest := lockDigest(dir, allPaths)

	for i := range run.Checks {
		c := &run.Checks[i]
		if c.Status == staticNotRun {
			g.progress(fmt.Sprintf("kogen: static check %s not run: it runs the test suite", c.Name))
			continue
		}
		if timedOutRound, skip := g.timeouts.lookup(c.Name, c.Run, digest); skip {
			reason := fmt.Sprintf("timed out after %d s in round %d; not run again in this session", int(verify.StepTimeout.Seconds()), timedOutRound)
			c.Status, c.Reason = staticUnavailable, reason
			g.progress(fmt.Sprintf("kogen: static check %s unavailable: %s", c.Name, reason))
			continue
		}
		checkStart := time.Now()
		shapingStart := g.shapingNow()
		res, err := staticRunCommand(ctx, g.s, c.Run, dir, opts)
		if err != nil {
			return nil, err
		}
		c.WallMS = time.Since(checkStart).Milliseconds()
		if res.TimedOut && g.timedOut != nil {
			g.timedOut(c.Name)
		}
		if res.TimedOut && g.uncharged != nil {
			g.uncharged(min(g.shapingNow().Sub(shapingStart), verify.StepTimeout))
		}
		exit := res.Status
		c.Exit = &exit
		c.Output = g.bounded(res.Output)
		if reason, unavailable := staticUnavailableReason(res); unavailable {
			c.Status, c.Reason = staticUnavailable, reason
			if res.TimedOut {
				g.timeouts.store(c.Name, c.Run, digest, g.round)
			}
			g.progress(fmt.Sprintf("kogen: static check %s unavailable: %s; the shaped files are not established by this check", c.Name, reason))
			continue
		}
		if res.Status == 0 {
			c.Status = staticPassed
			g.progress(fmt.Sprintf("kogen: static check %s passed", c.Name))
			continue
		}
		if baseTree == "" {
			if baseTree, err = g.baseTreeID(tree, shapedPaths); err != nil {
				return nil, err
			}
		}
		baseline, baseReused := g.base.lookup(c.Name, c.Run, baseTree)
		if !baseReused {
			baseStart := time.Now()
			if err := without(dir, shaped, func() (err error) {
				baseline, err = staticRunCommand(ctx, g.s, c.Run, dir, opts)
				return err
			}); err != nil {
				return nil, err
			}
			c.BaseWallMS = time.Since(baseStart).Milliseconds()
			g.base.store(c.Name, c.Run, baseTree, baseline, g.redact)
		}
		reusedMark := ""
		if baseReused {
			reusedMark = " (base result reused)"
		}
		_, baselineUnavailable := staticUnavailableReason(baseline)
		named := namedPaths(shapedPaths, res.Output)
		baselineNamed := namedPaths(shapedPaths, baseline.Output)
		attributable := baseline.Status == 0 && !baselineUnavailable
		for _, p := range named {
			if !slices.Contains(baselineNamed, p) {
				attributable = true
			}
		}
		if !attributable {
			// Pre-existing: the traced re-run cannot change the verdict, so it is not run.
			c.Status = staticPreexisting
			c.Paths = staticEntries(namedPaths(others, res.Output), res.Output, "")
			g.judged(fmt.Sprintf("kogen: static check %s failed (exit %d) without the shaped files too%s: pre-existing failure in %s; the shaped files are not established by this check", c.Name, res.Status, reusedMark, listOr(c.Paths, "(no path named)")))
			continue
		}
		tracedStart := time.Now()
		traced, err := staticRunCommand(ctx, g.s, "set -x\n"+c.Run, dir, opts)
		if err != nil {
			return nil, err
		}
		c.WallMS += time.Since(tracedStart).Milliseconds()
		c.Trace = g.bounded(traced.Output)
		if len(named) == 0 && len(namedPaths(shapedPaths, traced.Output)) == 0 {
			if failing, tracedFailing := failingLines(res.Output), failingLines(traced.Output); !slices.Equal(failing, tracedFailing) {
				c.Status = staticFlaky
				c.Failing, c.TracedFailing = g.boundedLines(failing), g.boundedLines(tracedFailing)
				g.judged(fmt.Sprintf("kogen: static check %s failed (exit %d) with different failures on two runs of the same shaped files: not attributable; the shaped files are not established by this check", c.Name, res.Status))
				continue
			}
		}
		if len(named) == 0 {
			named = namedPaths(shapedPaths, traced.Output)
		}
		c.Status = staticAttributable
		c.Paths = staticEntries(named, res.Output, traced.Output)
		g.judged(fmt.Sprintf("kogen: static check %s failed (exit %d) because of the shaped files%s: %s", c.Name, res.Status, reusedMark, listOr(c.Paths, "(not named by the check)")))
	}

	keepFresh = g.keepCopy && !reusedCopy
	run.Outcome = staticChecked
	for _, c := range run.Checks {
		switch c.Status {
		case staticAttributable:
			run.Outcome = staticRefused
		case staticPreexisting, staticUnavailable, staticFlaky:
			if run.Outcome != staticRefused {
				run.Outcome = staticUnknown
			}
		}
	}
	return run, nil
}

func listOr(items []string, none string) string {
	if len(items) == 0 {
		return none
	}
	return strings.Join(items, ", ")
}

// refusal is the headline of a refused run and its problem lines.
func (r *staticRun) refusal() (string, []string) {
	var problems []string
	failing := 0
	for _, c := range r.Checks {
		if c.Status != staticAttributable {
			continue
		}
		failing++
		problems = append(problems, fmt.Sprintf("- check %s: exit %d; files: %s; command: %s", c.Name, *c.Exit, listOr(c.Paths, "(not named by the check)"), c.Run))
		if strings.TrimSpace(c.Output) == "" {
			problems = append(problems, "  | (no output)")
			continue
		}
		for _, line := range strings.Split(c.Output, "\n") {
			problems = append(problems, "  | "+line)
		}
	}
	return fmt.Sprintf("Static checks: the shaped files fail %d configured static check(s); nothing was published. "+
		"Each check ran unchanged on the final submitted bytes in a fresh copy of the candidate; repair the named files so that every check passes. "+
		"Resubmitting this package unchanged is refused again.", failing), problems
}

// staticChecks is the gate in a files submission: it runs the checks on the candidate or reuses
// the result for the identical one, and refuses an attributable defect.
func (sh *shaping) staticChecks(ctx context.Context, hash string) (string, outcome, error) {
	head := sh.repo.Head()
	tree, err := sh.repo.Tree(head, nil)
	if err != nil {
		return "", outcome{}, err
	}
	run, reused := sh.staticLast, false
	if run != nil && run.Head == head && run.Tree == tree {
		reused = true
		sh.progress(fmt.Sprintf("kogen: static checks: the candidate is unchanged since submission %d; their result stands", run.attempt))
	} else {
		g := newStaticGateRunner(sh.s, sh.repo, sh.rd, sh.cfg, sh.root, sh.slug, sh.progress)
		g.judged = sh.bareProgress
		g.keepCopy, g.kept = sh.keepStaticCopy, sh.staticKept
		if sh.staticTimeouts == nil {
			sh.staticTimeouts = &staticTimeoutMemo{}
		}
		g.timeouts, g.round = sh.staticTimeouts, sh.submissions
		g.now, g.uncharged, g.timedOut = sh.ev.clock, sh.ev.StaticUncharged, sh.ev.CheckTimedOut
		if run, err = g.run(ctx, head, tree, hash); err != nil {
			return "", outcome{}, err
		}
		if sh.keepStaticCopy {
			if prev := sh.staticKept; prev != nil && (run.kept == nil || run.kept.dir != prev.dir) {
				releaseStaticCopy(sh.rd, prev) // the fresh copy removes the directory it replaces
			}
			sh.staticKept = run.kept
		}
		run.attempt = sh.submissions
		sh.staticLast = run
		if err := writeStaticRecord(sh.root, sh.slug, run); err != nil {
			return "", outcome{}, err
		}
	}
	sh.ev.Record(map[string]any{"event": "static_checks", "attempt": sh.submissions, "outcome": run.Outcome, "reused": reused, "dir": run.Dir,
		"head": run.Head, "tree": run.Tree, "sha256": run.SHA256, "files": run.Files, "checks": run.Checks, "copy_ms": run.CopyMS})
	if run.Outcome != staticRefused {
		return "", outcome{}, nil
	}
	headline, problems := run.refusal()
	sh.refused(staticGate, problems)
	return headline + "\n" + strings.Join(problems, "\n"), outcome{kind: outInvalid, problems: problems}, nil
}

// reuseMeaning says in words what a reused recorded outcome means; checked keeps its bare word.
func reuseMeaning(outcome, record string) string {
	switch outcome {
	case staticUnknown:
		return "unknown: a check fails without the shaped files too or could not run, so the shaped files are not established by it; see static-checks.json in the Shape record at " + record
	case staticNone:
		return "none: no static check is configured"
	}
	return outcome
}

// staticRecordReused reports whether the recorded static result is the one approveStaticChecks
// reuses for this exact package: version 1, the same head, candidate tree and digest, and a known
// outcome. It returns that outcome; anything missing, malformed or mismatching is not reusable.
func staticRecordReused(root, slug, head, tree, sha string) (string, bool) {
	b, err := os.ReadFile(staticRecordPath(root, slug))
	if err != nil {
		return "", false
	}
	var rec staticRecord
	if json.Unmarshal(b, &rec) == nil && rec.Version == 1 && rec.Head == head && rec.Tree == tree && rec.SHA256 == sha &&
		slices.Contains([]string{staticChecked, staticUnknown, staticNone}, rec.Outcome) {
		return rec.Outcome, true
	}
	return "", false
}

// approveStaticChecks is the gate in `kogen intent approve`: it reuses the result Shape recorded
// for the identical package and otherwise runs the checks on the candidate tree of ready.
func approveStaticChecks(ctx context.Context, s *sys.Session, in ApproveInput, repo *git.Repo, cfg *project.Config, ready *verify.Ready, sha string, cache *verify.BuildCache) error {
	root, slug := repo.Dir, in.Slug
	if outcome, ok := staticRecordReused(root, slug, ready.Head, ready.CandidateTree, sha); ok {
		s.Progress("kogen: static checks: reusing the result recorded for this package (" + reuseMeaning(outcome, staticRecordPath(root, slug)) + ")")
		return nil
	}
	rd := &verify.Readiness{Root: root, Repo: repo, Config: cfg, Tools: in.Tools, Log: in.Log, Evidence: in.Evidence, Cache: cache}
	run, err := newStaticGateRunner(s, repo, rd, cfg, root, slug, s.Progress).run(ctx, ready.Head, ready.CandidateTree, sha)
	if err != nil {
		return err
	}
	if err := writeStaticRecord(root, slug, run); err != nil {
		return err
	}
	if run.Outcome != staticRefused {
		return nil
	}
	_, problems := run.refusal()
	e := sys.Fail("intent", staticGate, "the Intent's files fail configured static checks", 1)
	e.Lines = problems
	return e
}
