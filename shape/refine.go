package shape

import (
	"bytes"
	"context"
	"crypto/rand"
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
	"strings"
	"time"

	"github.com/KogenAI/kogen-coordinator/git"
	"github.com/KogenAI/kogen-coordinator/project"
	"github.com/KogenAI/kogen-executor/agent"
	"github.com/KogenAI/kogen-executor/executor"
	"github.com/KogenAI/kogen-loop/provider"
	"github.com/KogenAI/kogen-loop/sys"
	"github.com/KogenAI/kogen-loop/tools"
	"github.com/KogenAI/kogen-verification/verify"
)

// refineInput carries an explicit ready-package Shape revision.
// already read by the caller, and the full baseline hash of the draft it corrects (SHP-11).
type refineInput struct {
	Project         string // a directory inside the project's repository; empty: the session's directory
	Slug            string // valid by the caller (3 to 48 lowercase letters, digits and dashes)
	Hash            string // the full 64-character lowercase SHA-256 from the draft's review card
	Request         string // the correction request: never empty
	RequestRevision string // optional opaque revision of the correction
	RequestPath     string // the absolute path it was read from; empty for standard input
	// Tools are Kogen's own Node, Quint and Cucumber. When zero they come from InstallRoot.
	Tools       verify.Tools
	InstallRoot string
	// Client talks to the provider; nil is a new provider.Client.
	Client *provider.Client
	// External provides the executor of a shape role with `executor: claude-code`; nil: none.
	External External
	// Now is the clock; nil is time.Now. Tests set it.
	Now func() time.Time
}

func (in refineInput) tools() verify.Tools {
	if in.Tools == (verify.Tools{}) && in.InstallRoot != "" {
		return verify.ToolsFromInstall(in.InstallRoot)
	}
	return in.Tools
}

// refine is one run: what it froze, what it keeps privately and the conversation's state.
type refine struct {
	retry  retryBudget
	s      *sys.Session
	in     refineInput
	repo   *git.Repo
	root   string
	slug   string
	cfg    *project.Config
	tools  verify.Tools
	client *provider.Client

	expected   string
	correction project.SourceRequest
	source     *project.SourceRef
	pinned     *project.SourceRef // the receipt the existing approval marker points at, resolved
	head, tree string
	approval   []byte
	approved   bool
	indexPath  string
	index      string

	evidence string
	ev       *Evidence
	scratch  string
	scratchR *git.Repo
	rd       *verify.Readiness // the checkout
	scratchD *verify.Readiness // the scratch checkout

	intent      *project.Intent // the original
	originals   map[string][]byte
	proposed    map[string]string
	observed    *verify.Ready
	allowed     []string
	revision    *shapeRevision
	observation string // the original's observations text
	measure     ContextMeasure
	attempts    int

	window  *window
	cacheID string // this conversation's cache identity

	// ext is the executor of an external shape role (nil: the native shaper).
	ext    executor.Executor
	extMax int

	// checks is Shape's acceptance checks bound to the scratch checkout; nil until the first
	// candidate check.
	checks *shaping
}

func refineLocked(ctx context.Context, s *sys.Session, in refineInput, repo *git.Repo, revise bool) (int, error) {
	root, slug := repo.Dir, in.Slug
	cfg, err := project.LoadConfig(root)
	if err != nil {
		return 0, err
	}
	if err := project.RequireIntentDir(root, slug); err != nil {
		return 0, err
	}
	approval, approved, err := refineReadApproval(root, slug)
	if err != nil {
		return 0, err
	}
	if !cfg.AcceptanceConfigured() {
		return 0, sys.Fail("environment", "acceptance_unconfigured", "set commands.acceptance in .kogen/project.yaml", 3)
	}
	if revise {
		if err := checkRevisionHash(root, slug, in.Hash, cfg); err != nil {
			return 0, err
		}
	}
	original, err := refineOriginal(root, slug)
	if err != nil {
		return 0, err
	}
	if _, err := os.Stat(filepath.Join(root, ".kogen/local/shaping", slug, "state.json")); err == nil {
		return 0, refineConstraint("Finish or discard the pending shaping questions before refining this draft.")
	}
	if !refineHashPattern.MatchString(in.Hash) {
		return 0, sys.Fail("intent", "refinement_hash", "refinement requires the full 64-character baseline SHA-256", 2)
	}
	baseline, err := project.Baseline(root, slug, cfg)
	if err != nil {
		return 0, err
	}
	expected := in.Hash
	if current := project.Hash(root, baseline); current != expected {
		if revise {
			return 0, refineStale()
		}
		return 0, sys.Fail("intent", "refinement_stale",
			fmt.Sprintf("%s is now %s, not %s; run kogen intent approve %s to review the full current hash, then retry Refine; nothing was replaced", slug, current, expected, slug), 1)
	}
	source, err := project.BindSource(root, slug)
	if err != nil {
		return 0, err
	}
	var marker *project.Approval
	if approved {
		marker = new(project.Approval)
		if err := json.Unmarshal(approval, marker); err != nil {
			return 0, fmt.Errorf("approval %s: %w", slug, err)
		}
	}
	pinned, err := project.ResolveApproval(root, slug, marker)
	if err != nil {
		return 0, err
	}
	if approved && marker.SHA256 == expected {
		if err := preflightClean(repo, root, slug); err != nil {
			return 0, err
		}
	}
	head := repo.Head()
	if head == "" {
		return 0, sys.Fail("environment", "no_head", "commit the project before refining", 3)
	}
	tree, err := repo.Tree(head, nil)
	if err != nil {
		return 0, err
	}
	indexPath, err := repo.IndexPath()
	if err != nil {
		return 0, err
	}
	index, err := refineIndexDigest(indexPath)
	if err != nil {
		return 0, err
	}
	tools := in.tools()
	var ext executor.Executor
	extMax := 0
	if shaper := cfg.Models["shape"]; shaper.External() {
		var err error
		if ext, extMax, err = selectExternal(in.External, shaper); err != nil {
			return 0, err
		}
	} else if err := provider.RequireLogin(s.Getenv("HOME"), []provider.Role{ProviderRole(shaper)}); err != nil {
		return 0, err
	}
	if err := verify.RequireTools(s, tools, root, cfg, false); err != nil {
		return 0, err
	}

	id := make([]byte, 8)
	if _, err := rand.Read(id); err != nil {
		return 0, err
	}
	evidence := filepath.Join(root, ".kogen/local/refinements", hex.EncodeToString(id))
	scratch := sys.TmpPath("kogen-refine")

	var files []string
	for _, p := range baseline {
		if strings.HasPrefix(p, project.IntentDir(slug)+"/") || slices.Contains(original.Acceptance, p) {
			files = append(files, p)
		}
	}
	originals := map[string][]byte{}
	for _, p := range files {
		b, err := os.ReadFile(filepath.Join(root, p))
		if err != nil {
			return 0, err
		}
		originals[p] = b
	}
	if err := os.MkdirAll(evidence, 0o755); err != nil {
		return 0, err
	}
	if err := os.Chmod(evidence, 0o700); err != nil {
		return 0, err
	}
	ev, err := NewEvidenceWithClock(evidence, slug, in.Now)
	if err != nil {
		return 0, err
	}
	s.Progress("kogen: refinement evidence: " + evidence)

	allowed, err := refineEditable(repo, root, slug, cfg, files)
	if err != nil {
		ev.Finish()
		return 0, err
	}
	r := &refine{
		s: s, in: in, repo: repo, root: root, slug: slug, cfg: cfg, tools: tools, client: in.Client,
		expected: expected, correction: project.NewSourceRequest(in.Request, in.RequestPath), source: source, pinned: pinned,
		head: head, tree: tree, approval: approval, approved: approved, indexPath: indexPath, index: index,
		evidence: evidence, ev: ev, scratch: scratch, scratchR: repo.At(scratch),
		intent: original, originals: originals, proposed: map[string]string{}, allowed: allowed,
		ext: ext, extMax: extMax,
	}
	if revise {
		if err := r.initRevision(files); err != nil {
			ev.Finish()
			return 0, err
		}
	}
	if r.client == nil {
		r.client = provider.NewClient("")
	}
	r.rd = &verify.Readiness{Root: root, Repo: repo, Config: cfg, Tools: tools, Evidence: ev}
	r.scratchD = &verify.Readiness{Root: scratch, Repo: r.scratchR, Config: cfg, Tools: tools, Evidence: ev}
	return r.run(ctx)
}

func refineOriginal(root, slug string) (*project.Intent, error) {
	original, _, err := project.CheckIntent(root, slug, nil)
	if e, ok := sys.AsError(err); ok {
		notReady := sys.Fail("intent", "not_ready", "refinement requires an existing ready Intent", 1)
		notReady.Lines = e.Lines
		return nil, notReady
	}
	return original, err
}

var refineHashPattern = regexp.MustCompile(`\A[0-9a-f]{64}\z`)

// run is the refinement from its evidence to its publication. Whatever happens, the result
// file says how it ended, the evidence is finished and the scratch checkout is removed.
func (r *refine) run(ctx context.Context) (exit int, err error) {
	defer os.RemoveAll(r.scratch)
	defer r.ev.Finish()
	r.ev.Record(agent.BudgetEvent(r.client))
	defer func() {
		if err == nil {
			return
		}
		extra := map[string]any{}
		var i *sys.Interrupted
		if errors.As(err, &i) {
			r.result("interrupted", map[string]any{"signal": i.Signal})
			return
		}
		extra["error"] = err.Error()
		if e, ok := sys.AsError(err); ok && e.ProviderFailure != nil {
			extra["provider_failure"] = e.ProviderFailure
		}
		r.result("failed", extra)
	}()

	if err := r.save("", map[string][]byte{"request.md": []byte(r.in.Request)}, 0o600); err != nil {
		return 0, err
	}
	if r.approved {
		if err := r.save("", map[string][]byte{"original-approval.json": r.approval}, 0o666); err != nil {
			return 0, err
		}
	}
	if err := r.save("original", r.originals, 0o666); err != nil {
		return 0, err
	}
	if err := r.prepare(); err != nil {
		return 0, err
	}
	if err := r.freeze(); err != nil {
		return 0, err
	}
	if err := r.originalReadiness(ctx); err != nil {
		return 0, err
	}

	role := r.cfg.Models["shape"]
	var pinned []inputEntry
	var capture *[]inputEntry
	if r.ext == nil {
		capture = &pinned
	}
	blocks, err := r.context(capture)
	if err != nil {
		return 0, err
	}
	input := []any{map[string]any{"role": "user", "content": blocks}}
	defs := agent.AsAny(RefineToolDefinitions(tools.ReadFileTool, tools.ListFilesTool, tools.SearchTextTool, ProbeTool, tools.DocumentationTool, SubmitRefinementTool))
	if r.revision != nil {
		defs[len(defs)-1] = r.submissionDefinition()
	}
	r.window = newRefineWindow(r.evidence, input)
	r.cacheID = startConversation(r.ev, "refine")
	var changes map[string]string
	var ready *verify.Ready
	var usage provider.Usage
	if r.ext != nil {
		changes, ready, err = r.converseExternal(ctx, role, blocks)
	} else {
		r.client = withInputTransport(r.client)
		dispatch := inputDispatch{ev: r.ev, kind: "refine", identity: r.cacheID, manifest: contextManifest(r.in.Request, r.in.RequestRevision, pinned, nil)}
		changes, ready, usage, err = r.converse(ctx, role, defs, input, &dispatch)
	}
	if err != nil {
		return 0, err
	}
	if err := r.freeze(); err != nil {
		return 0, err
	}
	// Publication is serialized with approval and Build.
	if err := r.publish(ctx, changes, ready); err != nil {
		return 0, err
	}
	paths := sortedKeys(changes)
	if r.revision != nil {
		paths = r.revision.published
	}
	r.result("ready", map[string]any{"usage": map[string]any{
		"input": usage.Input, "cached": usage.Cached, "output": usage.Output, "reasoning": usage.Reasoning,
	}, "changed": paths})

	hash := ready.SHA256
	if r.revision == nil {
		baseline, err := project.Baseline(r.root, r.slug, r.cfg)
		if err != nil {
			return 0, err
		}
		hash = project.Hash(r.root, baseline)
	}
	r.s.Puts("refined " + r.slug + " " + hash[:8])
	r.s.Puts("Changed: " + strings.Join(paths, ", "))
	r.s.Puts("Evidence: " + r.evidence)
	r.s.Puts("Next: kogen intent approve " + r.slug)
	return 0, nil
}

// ---- errors ----

func refineStale() *sys.Error {
	return sys.Fail("intent", "refinement_stale",
		"the draft or checkout changed; nothing was replaced. Review its current full hash and retry.", 1)
}

func refineConstraint(reason string) *sys.Error {
	return sys.Fail("shape", "refinement_constraint", reason+" The original draft is preserved.", 1)
}

// ---- files and results ----

func (r *refine) result(outcome string, extra map[string]any) {
	doc := map[string]any{"outcome": outcome, "slug": r.slug, "baseline": r.expected, "head": r.head}
	for k, v := range extra {
		doc[k] = v
	}
	b, err := project.EncodeJSON(doc)
	if err != nil {
		return
	}
	os.WriteFile(filepath.Join(r.evidence, "result.json"), append(b, '\n'), 0o666)
}

// save writes files under folder of the evidence (the evidence itself for "").
func (r *refine) save(folder string, files map[string][]byte, mode os.FileMode) error {
	for p, content := range files {
		dest := filepath.Join(r.evidence, folder, p)
		if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(dest, content, mode); err != nil {
			return err
		}
		if mode != 0o666 {
			if err := os.Chmod(dest, mode); err != nil {
				return err
			}
		}
	}
	return nil
}

func (r *refine) saveText(folder string, files map[string]string) error {
	b := make(map[string][]byte, len(files))
	for p, c := range files {
		b[p] = []byte(c)
	}
	return r.save(folder, b, 0o666)
}

func refineReadApproval(root, slug string) ([]byte, bool, error) {
	b, err := os.ReadFile(project.ApprovalPath(root, slug))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	return b, true, nil
}

// refineIndexDigest is the SHA-256 of the index file; "" when there is none.
func refineIndexDigest(path string) (string, error) {
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:]), nil
}

// refineRegularPath: an existing path is an ordinary file with no symlink ancestor, so that
// publishing a correction cannot follow a link into another artifact or out of the checkout.
func refineRegularPath(root, path string) bool {
	full := root
	for _, part := range strings.Split(path, "/") {
		full = filepath.Join(full, part)
		fi, err := os.Lstat(full)
		if err != nil || (!fi.Mode().IsRegular() && !fi.IsDir()) {
			return false
		}
	}
	return true
}

func otherIntentAcceptance(root, slug string) []string {
	var shared []string
	others, _ := filepath.Glob(filepath.Join(root, ".kogen/intents/*/intent.md"))
	slices.Sort(others)
	for _, p := range others {
		if p == filepath.Join(root, project.IntentMDPath(slug)) {
			continue
		}
		if other, err := project.LoadIntent(root, filepath.Base(filepath.Dir(p))); err == nil {
			shared = append(shared, other.Acceptance...)
		}
	}
	return shared
}

// refineEditable are the files of the package a correction may replace: the Intent's own
// `intent.md`, `acceptance.feature`, `model.qnt` and `controls.json`, and its step files under `steps_dir`
// that HEAD does not have and no other Intent lists. Protected and non-regular paths are
// never editable.
func refineEditable(repo *git.Repo, root, slug string, cfg *project.Config, files []string) ([]string, error) {
	shared := otherIntentAcceptance(root, slug)
	protected, err := project.Protected(root, cfg)
	if err != nil {
		return nil, err
	}
	owned := []string{project.IntentMDPath(slug), project.FeaturePath(slug), project.ModelPath(slug), project.IntentDir(slug) + "/controls.json"}
	stepsDir := ""
	if cfg.Acceptance != nil {
		stepsDir = cfg.Acceptance.StepsDir
	}
	allowed := []string{}
	for _, p := range files {
		step := false
		if stepsDir != "" && strings.HasPrefix(p, stepsDir+"/") && !slices.Contains(shared, p) {
			_, inHead := repo.Show("HEAD", p)
			step = !inHead
		}
		if (slices.Contains(owned, p) || step) && !slices.Contains(protected, p) && refineRegularPath(root, p) {
			allowed = append(allowed, p)
		}
	}
	return allowed, nil
}

// ---- the frozen checkout ----

// freeze fails with intent/refinement_stale when anything the run froze has changed: the
// bound source, the raw approval, the index, HEAD, the acceptance baseline or the tree.
func (r *refine) freeze() error {
	if r.revision != nil {
		if err := checkRevisionQuestions(r.root, r.slug); err != nil {
			return err
		}
		for p, original := range r.revision.records {
			if !r.revisionFileMatches(p, original) {
				return refineStale()
			}
		}
		if err := r.checkRevisionApproval(); err != nil {
			return err
		}
	}
	if r.window != nil {
		if err := r.window.validate(r.root); err != nil {
			return err
		}
	}
	if err := project.ValidateSource(r.source); err != nil {
		return err
	}
	if err := project.ValidateSource(r.pinned); err != nil {
		return err
	}
	if bound, err := project.BindSource(r.root, r.slug); err != nil {
		return err
	} else if !bound.Equal(r.source) {
		return refineStale()
	}
	approval, approved, err := refineReadApproval(r.root, r.slug)
	if err != nil {
		return err
	}
	if approved != r.approved || !bytes.Equal(approval, r.approval) {
		return refineStale()
	}
	index, err := refineIndexDigest(r.indexPath)
	if err != nil {
		return err
	}
	if index != r.index || r.repo.Head() != r.head {
		return refineStale()
	}
	baseline, err := project.Baseline(r.root, r.slug, r.cfg)
	if err != nil {
		return err
	}
	if project.Hash(r.root, baseline) != r.expected {
		return refineStale()
	}
	tree, err := r.repo.Tree(r.head, nil)
	if err != nil {
		return err
	}
	if tree != r.tree {
		return refineStale()
	}
	return nil
}

// prepare makes the warm scratch checkout: a shared clone with the working tree's files
// (ignored warmth included) and the source's ignore rules, whose index holds the frozen
// tree. Final proof never uses it: readiness materializes the tree afresh.
func (r *refine) prepare() error {
	if _, err := r.repo.OK("clone", "--quiet", "--shared", "--no-checkout", "--", r.root, r.scratch); err != nil {
		return err
	}
	if err := verify.CopyTree(r.root, r.scratch); err != nil {
		return err
	}
	// The warm clone has its own Git metadata. Keep the source's ignore rules so that local
	// workspace warmth cannot become candidate inputs merely because clone did not copy
	// info/exclude or local config.
	out, err := r.repo.OK("rev-parse", "--path-format=absolute", "--git-path", "info/exclude")
	if err != nil {
		return err
	}
	if exclude := strings.TrimSpace(out); refineIsRegular(exclude) {
		b, err := os.ReadFile(exclude)
		if err != nil {
			return err
		}
		dest := filepath.Join(r.scratch, ".git/info/exclude")
		if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(dest, b, 0o666); err != nil {
			return err
		}
	}
	res, err := r.repo.Run("config", "--path", "--get", "core.excludesFile")
	if err != nil {
		return err
	}
	switch res.Status {
	case 0:
		path := strings.TrimSpace(res.Stdout)
		if !filepath.IsAbs(path) {
			path = filepath.Join(r.root, path)
		}
		if _, err := r.scratchR.OK("config", "core.excludesFile", filepath.Clean(path)); err != nil {
			return err
		}
	case 1:
	default:
		return fmt.Errorf("git config core.excludesFile failed (status %d): %s", res.Status, strings.TrimSpace(res.Stderr))
	}
	if r.revision != nil {
		name, err := r.repo.Run("config", "--get", "user.name")
		if err != nil {
			return err
		}
		switch name.Status {
		case 0:
			if _, err := r.scratchR.OK("config", "user.name", strings.TrimSpace(name.Stdout)); err != nil {
				return err
			}
		case 1:
		default:
			return fmt.Errorf("git config user.name failed (status %d): %s", name.Status, strings.TrimSpace(name.Stderr))
		}
	}
	_, err = r.scratchR.OK("read-tree", r.tree)
	return err
}

func refineIsRegular(path string) bool {
	fi, err := os.Stat(path)
	return err == nil && fi.Mode().IsRegular()
}

// originalReadiness establishes that the original is ready: the retained version-3 record
// for the exact baseline, declarations, HEAD and tree, or a check of the original in the
// scratch checkout. `original-readiness.json` records which and what ran.
func (r *refine) originalReadiness(ctx context.Context) (err error) {
	cached := r.rd.Cached(r.s, r.slug)
	if cached != nil {
		b, err := os.ReadFile(filepath.Join(r.root, ".kogen/local/readiness", r.slug+".json"))
		if err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(r.evidence, "retained-original-readiness.json"), b, 0o666); err != nil {
			return err
		}
	}
	before := map[string]int{}
	kinds := []string{"setup", "acceptance", "quint"}
	for _, k := range kinds {
		before[k] = r.ev.Counted(k)
	}
	var ready *verify.Ready
	defer func() {
		counts := map[string]int{}
		for _, k := range kinds {
			counts[k] = r.ev.Counted(k) - before[k]
		}
		status, reason, source, reference := "miss", "no valid complete version3 evidence; normal scratch path", "scratch", "original-observations.txt"
		if cached != nil {
			status, reason, source, reference = "hit", "valid complete version3 protected-baseline/HEAD evidence", "retained", "retained-original-readiness.json"
		}
		b, encErr := project.EncodeJSON(map[string]any{
			"event": "original_readiness", "status": status, "reason": reason, "source": source,
			"baseline": r.expected, "head": r.head, "reference": reference,
			"setup_executions": counts["setup"], "acceptance_executions": counts["acceptance"],
			"model_executions": counts["quint"],
			"avoided":          map[string]any{"setup": nil, "acceptance": nil, "model": nil, "source_wall_ms": nil},
		})
		if encErr == nil {
			if werr := os.WriteFile(filepath.Join(r.evidence, "original-readiness.json"), b, 0o666); werr != nil && err == nil {
				err = werr
			}
		}
	}()
	if cached != nil {
		ready = cached
	} else if err := r.ev.Timed("readiness", func() error {
		var err error
		ready, err = r.scratchD.Check(ctx, r.s, r.slug)
		return err
	}); err != nil {
		return err
	}

	tree, err := r.scratchR.Tree(r.head, nil)
	if err != nil {
		return err
	}
	if tree != r.tree {
		return refineConstraint("Readiness changed project files; preserve the draft and resolve that before refining.")
	}
	b, err := project.EncodeJSON(refineReadyRecord(ready))
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(r.evidence, "original-readiness-observations.json"), b, 0o666); err != nil {
		return err
	}
	reference := filepath.Join(r.evidence, "original-observations.txt")
	r.observation = verify.Observations(r.slug, ready, reference)
	if r.observation != "" {
		if err := os.WriteFile(reference, []byte(r.observation), 0o666); err != nil {
			return err
		}
	}
	if ready.Failures() {
		r.observed = ready
	}
	return nil
}

// refineReadyRecord is a readiness result as JSON, without its Intent.
func refineReadyRecord(ready *verify.Ready) map[string]any {
	scenarios := ready.Scenarios
	if scenarios == nil {
		scenarios = []verify.ScenarioResult{}
	}
	feasibility := ready.Feasibility
	if feasibility == nil {
		feasibility = []verify.Obligation{}
	}
	baseline := ready.Baseline
	if baseline == nil {
		baseline = []string{}
	}
	var model any
	if m := ready.Model; m != nil {
		if m.None {
			model = "none"
		} else {
			model = map[string]any{"path": m.Path, "invariants": m.Invariants, "seed": m.Seed, "samples": m.Samples, "steps": m.Steps}
		}
	}
	return map[string]any{
		"acceptance_exit": ready.AcceptanceExit, "baseline": baseline, "candidate_tree": ready.CandidateTree,
		"feasibility": feasibility, "head": ready.Head, "model": model, "scenarios": scenarios, "sha256": ready.SHA256,
	}
}

// ---- the first message ----

// refineInspectLimit is the number of elements Elixir's inspect/1 prints before `...`.
const refineInspectLimit = 50

// refineSummary renders both views from the same item strings, retaining the existing
// bracketed display and its omission marker.
func refineSummary(items []string, wrap func(string) string, head, id string, inputs *[]inputEntry) string {
	limit := min(len(items), refineInspectLimit)
	parts := make([]string, 0, limit)
	for _, it := range items[:limit] {
		parts = append(parts, wrap(it))
	}
	bracket := func(parts []string) string { return "[" + strings.Join(parts, ", ") + "]" }
	displayed := bracket(parts)
	truncated := limit < len(items)
	if truncated {
		displayed = "[" + strings.Join(parts, ", ") + ", ...]"
	}
	if inputs != nil {
		for _, it := range items[limit:] {
			parts = append(parts, wrap(it))
		}
		entry := includedInput("summary", id, inputRevision(head), bracket(parts))
		if truncated {
			entry.Disposition, entry.Reason = "truncated", "display_limit"
			digest := ContentHash([]byte(displayed))
			entry.SuppliedSHA256 = &digest
		}
		*inputs = append(*inputs, entry)
	}
	return displayed
}

func (r *refine) context(inputs *[]inputEntry) ([]any, error) {
	// Owned authority is already included in full below; unrelated repository
	// declarations are retrieved on demand rather than pinned into every window.
	selected, _, err := Navigation(r.repo)
	if err != nil {
		return nil, err
	}
	r.measure = ContextMeasure{}
	for _, p := range sortedKeys(r.originals) {
		content := r.originals[p]
		r.measure.Included += len(content)
		r.measure.Selection = append(r.measure.Selection, ContextSelection{
			Path: p, SHA256: ContentHash(content), IncludedBodyBytes: len(content), Reason: "owned-original",
		})
	}
	protected, err := project.Protected(r.root, r.cfg)
	if err != nil {
		return nil, err
	}
	var checks []string
	for _, c := range r.cfg.Checks {
		checks = append(checks, "{"+inspectString(c.Name)+", "+inspectString(c.Run)+"}")
	}
	var originals []string
	for _, p := range sortedKeys(r.originals) {
		body := string(r.originals[p])
		originals = append(originals, "--- "+p+"\n"+body)
		if inputs != nil {
			*inputs = append(*inputs, documentInput(p, r.head, body, true))
		}
	}
	acceptance := ""
	if r.cfg.Acceptance != nil {
		acceptance = r.cfg.Acceptance.Run
	}
	quoted := func(s string) string { return inspectString(s) }
	same := func(s string) string { return s }

	var b strings.Builder
	b.WriteString("Full contract inclusions: original Intent prose, Gherkin and declared model preserve exact authority, irrespective of excerpt budget.\n\n")
	b.WriteString(project.SourceMessage(r.source) + "\n\n")
	b.WriteString("# Correction requested\n" + r.in.Request + "\n")
	b.WriteString("# Original authoritative contracts and owned originals (full contents)\n")
	b.WriteString("Within this run, omitted paths retain earlier well-formed proposals; paths never proposed retain these original bytes. Submit original content explicitly to revert a proposal. Nothing is published until the complete accumulated candidate is ready.\n")
	b.WriteString(strings.Join(originals, "\n") + "\n")
	b.WriteString("# Exclusively owned editable files\n" + strings.Join(r.allowed, "\n") + "\n")
	b.WriteString("# Protection and commands\n")
	b.WriteString("Configured protected files: " + refineSummary(protected, quoted, r.head, "configured-protection", inputs) + "\n")
	if r.revision != nil {
		b.WriteString(revisionTopology + "\n")
	} else {
		b.WriteString("No config, protected, shared or other Intent files may change. Existing Acceptance paths and model presence/path must remain unchanged.\n")
	}
	fmt.Fprintf(&b, "New step files use `%s__<suffix>.js` with a nonempty suffix, and step sentences and definitions use the literal prefix `%s: `. Never adopt another Intent's files or bindings. Existing unchanged packages need not be renamed.\n", r.slug, r.slug)
	if r.cfg.Acceptance != nil && r.cfg.Acceptance.StepsDir != "" {
		fmt.Fprintf(&b, "Acceptance helpers in other languages belong under `%s/%s__<suffix>/`; list them under Acceptance and submit their contents. Files in the Intent directory cannot be listed as Acceptance step artifacts.\n", r.cfg.Acceptance.StepsDir, r.slug)
	}
	b.WriteString("Setup: " + refineSummary(r.cfg.Setup, quoted, r.head, "configured-setup", inputs) + "\n")
	b.WriteString("Checks: " + refineSummary(checks, same, r.head, "configured-checks", inputs) + "\n")
	b.WriteString("Fixers: " + refineSummary(r.cfg.Fix, quoted, r.head, "configured-fixers", inputs) + "\n")
	b.WriteString("Acceptance: " + acceptance + "\n")
	readme, available := readmeBody(r.root)
	testing := agent.Prompt(agent.TestingRules)
	b.WriteString("# Project README\n" + readme + "\n")
	b.WriteString("# Testing rules\n" + testing + "\n")
	if inputs != nil {
		*inputs = append(*inputs, documentInput("README.md", r.head, readme, available),
			documentInput("docs/testing-rules.md", "", testing, true))
	}

	dynamic := "# Original baseline observations\n" +
		"Exact retained readiness result: " + filepath.Join(r.evidence, "original-readiness-observations.json") + "\n" +
		r.observation + "\n" + selected + "\n"
	return provider.ContractBlocks(b.String(), dynamic), nil
}

// ---- the conversation ----

// refineInstructions is the correction conversation's policy: the discovery rules, the
// feasibility guidance, the refinement rules and the context guidance.
func refineInstructions() string {
	return shaperPrompt("refine") + contextGuidance()
}

type refineKind int

const (
	refineNone refineKind = iota
	refineInvalid
	refineObservations
	refineConstrained
	refineReady
)

// refineOutcome is how a submission ended.
type refineOutcome struct {
	kind       refineKind
	reason     string // the constraint
	diagnostic string // why the submission was invalid
	gate       string
	files      map[string]string
	ready      *verify.Ready
}

func (r *refine) countRefusal(out refineOutcome) bool {
	if r.retry.limit == 0 {
		r.retry.limit = submissionRetryLimit
	}
	gate := out.gate
	if gate == "" {
		gate = "validation"
	}
	stop := r.retry.refuse(gate)
	r.ev.Record(map[string]any{"event": "submission_refused", "attempt": r.retry.total, "gate": gate, "problems": strings.Split(out.diagnostic, "\n"), "consecutive": r.retry.consecutive, "total": r.retry.total})
	return stop
}

// converseExternal is the external refiner: one fresh read-only session whose final structured
// results are `submit_refinement` payloads through the same cumulative rules; Kogen's actual
// feedback returns to the same session. Nothing is published here.
func (r *refine) converseExternal(ctx context.Context, role project.Role, blocks []any) (map[string]string, *verify.Ready, error) {
	stable := r.instructions() + "\n\n" + externalBrief() + "\n\n" + blocksText(blocks)
	begun := r.ev.clock()
	x, err := startExternal(ctx, r.ext, r.extMax, r.repo, r.root, r.s.Getenv("HOME"),
		filepath.Join(r.evidence, "executor-refine"), r.slug, role, stable, budgetLine(0), r.submissionSchema(), r.ev, nil, nil)
	if err != nil {
		return nil, nil, err
	}
	defer x.close()
	defer func() { r.ev.Record(x.summary()) }()
	feedback := ""
	for {
		if err := interrupted(ctx, r.s); err != nil {
			return nil, nil, err
		}
		if err := r.freeze(); err != nil {
			return nil, nil, err
		}
		r.s.Progress("kogen: refining " + r.slug + " " + role.Model + "/" + role.Effort + " (external round " + fmt.Sprint(x.rounds+1) + ")")
		if feedback != "" {
			feedback = budgetLine(r.ev.clock().Sub(begun)) + "\n\n" + feedback
		}
		res, err := x.round(ctx, feedback)
		if err != nil {
			return nil, nil, err
		}
		if res.Ending != executor.EndFinish {
			return nil, nil, executor.Fail(executor.ReasonProtocol, "the refiner ended its round without a submission")
		}
		args, err := submissionArgs(res.Structured)
		if err != nil {
			return nil, nil, err
		}
		text, out, err := r.submit(ctx, args)
		if err != nil {
			return nil, nil, err
		}
		switch out.kind {
		case refineReady:
			return out.files, out.ready, nil
		case refineConstrained:
			return nil, nil, refineConstraint(out.reason)
		case refineInvalid:
			if r.countRefusal(out) {
				e := sys.Fail("shape", "refinement_invalid", fmt.Sprintf("no valid ready correction after %d submissions; the original draft is preserved", submissionRetryLimit), 1)
				e.Lines = strings.Split(out.diagnostic, "\n")
				return nil, nil, e
			}
		}
		feedback = text
	}
}

// converse runs the conversation until a ready complete candidate, an unsupported
// correction, or exhaustion of the invalid-submission budget (SHP-11).
func (r *refine) converse(ctx context.Context, role project.Role, defs []any, input []any, dispatch *inputDispatch) (map[string]string, *verify.Ready, provider.Usage, error) {
	var usage provider.Usage
	turns := newTurns("refine")
	defer turns.counts(r.ev)
	for {
		if err := interrupted(ctx, r.s); err != nil {
			return nil, nil, usage, err
		}
		if err := r.freeze(); err != nil {
			return nil, nil, usage, err
		}
		r.s.Progress("kogen: refining " + r.slug + " " + role.Model + "/" + role.Effort)
		started := time.Now()

		var manifest []any
		for _, p := range sortedKeys(r.originals) {
			entry := map[string]any{
				"path":     p,
				"revision": map[string]any{"head": r.head, "tree": r.tree},
				"sha256":   ContentHash(r.originals[p]),
				"source":   filepath.Join(r.evidence, "original", p),
				"proposed": nil,
			}
			if submitted, ok := r.proposed[p]; ok {
				b, err := os.ReadFile(filepath.Join(r.scratch, p))
				if err != nil {
					return nil, nil, usage, err
				}
				entry["proposed"] = map[string]any{
					"sha256": ContentHash(b), "source": filepath.Join(r.scratch, p), "submitted_sha256": ContentHash([]byte(submitted)),
				}
			}
			manifest = append(manifest, entry)
		}
		if r.revision != nil {
			for _, p := range sortedKeys(r.revision.removed) {
				manifest = append(manifest, map[string]any{"path": p, "removed": true})
			}
			for _, p := range sortedKeys(r.proposed) {
				if _, existed := r.originals[p]; !existed {
					manifest = append(manifest, map[string]any{"path": p, "added": true, "source": filepath.Join(r.scratch, p)})
				}
			}
		}
		enc, err := project.EncodeJSON(manifest)
		if err != nil {
			return nil, nil, usage, err
		}
		input = append(input, map[string]any{"role": "user", "content": "Cumulative proposal/original manifest: " + string(enc)})
		event, err := selectionEvent(input, manifest, r.measure)
		if err != nil {
			return nil, nil, usage, err
		}
		r.ev.Record(event)

		req := conversationRequest(provider.Request{
			Role: ProviderRole(role), Instructions: r.instructions(), Input: input, Tools: defs,
			Scope: r.ev.Dir, Context: map[string]any{"phase": "shape", "role": "shape", "slug": r.slug},
		}, r.cacheID)
		turns.apply(&req)
		input, err = r.window.prepare(windowPrep{role: req.Role,
			root: r.root, ev: r.ev, progress: r.s.Progress,
			render: func(items []any) map[string]any { q := req; q.Input = items; return r.client.Body(q) },
			state: func(head windowRef, count int, snapshot map[string]any, observations []any) map[string]any {
				frozen := []any{}
				for _, p := range sortedKeys(r.originals) {
					frozen = append(frozen, map[string]any{"path": p, "sha256": ContentHash(r.originals[p])})
				}
				return turns.extend(map[string]any{
					"history": map[string]any{"head": head.value(), "count": count}, "manifest": manifest,
					"frozen_originals": frozen, "ownership": nonNilStrings(r.allowed),
					"documentation": snapshot, "invalid_submissions": turns.invalid, "readiness": windowReadyRecord(r.observed),
					"assistant_observations": observations,
				})
			},
		}, input)
		if err != nil {
			return nil, nil, usage, err
		}
		req.Input = input
		turns.announce(req, role, r.ev)
		call := r.ev.BeginCall("shape", "", map[string]any{"head": r.head, "tree": r.tree}, "targeted refinement", role).Sized(r.client, req)
		resp, err := r.client.Respond(dispatch.context(ctx), r.s, req, call)
		call.End(resp, err)
		if err != nil {
			return nil, nil, usage, err
		}
		r.s.Progress(fmt.Sprintf("kogen: refinement response %s wall_ms=%d", resp.Usage.Line(), time.Since(started).Milliseconds()))
		usage = usage.Add(resp.Usage)
		replay := tools.Replay(resp.Items)
		calls := tools.Calls(resp.Items)
		toolFree := turns.answered(len(calls))

		var outputs []any
		var result refineOutcome
		for _, c := range calls {
			if err := interrupted(ctx, r.s); err != nil {
				return nil, nil, usage, err
			}
			if err := r.window.validate(r.root); err != nil {
				return nil, nil, usage, err
			}
			switch {
			case result.kind != refineNone:
				outputs = append(outputs, toolOutput(c, "ignored: only one submission counts"))
			case c.Name == SubmitRefinementTool:
				text, out, err := r.submit(ctx, c.Args())
				if err != nil {
					return nil, nil, usage, err
				}
				result = out
				outputs = append(outputs, toolOutput(c, text))
			default:
				out, err := r.runTool(ctx, c)
				if err != nil {
					return nil, nil, usage, err
				}
				if c.Name == tools.DocumentationTool {
					row := r.ev.RetainDocumentation(c.Args(), out.Text)
					started, finished := DocumentationProgress(row)
					r.s.Progress(started)
					r.s.Progress(finished)
					r.window.documentation = append(r.window.documentation, row)
				}
				outputs = append(outputs, toolOutput(c, out))
			}
		}
		input = append(input, replay...)
		input = append(input, outputs...)

		switch result.kind {
		case refineReady:
			return result.files, result.ready, usage, nil
		case refineObservations:
			r.ev.NextAttempt()
			continue
		case refineConstrained:
			return nil, nil, usage, refineConstraint(result.reason)
		}
		if result.kind == refineInvalid {
			turns.invalid++
			r.ev.NextAttempt()
			if r.countRefusal(result) {
				e := sys.Fail("shape", "refinement_invalid",
					fmt.Sprintf("no valid ready correction after %d submissions; the original draft is preserved", submissionRetryLimit), 1)
				e.Lines = strings.Split(result.diagnostic, "\n")
				return nil, nil, usage, e
			}
		}
		if toolFree {
			r.ev.NextAttempt()
			if turns.exhausted() {
				return nil, nil, usage, sys.Fail("shape", "refinement_invalid",
					fmt.Sprintf("the refiner answered without calling any tool %d times (no-tool limit); no correction was submitted and the original draft is preserved", noToolLimit), 1)
			}
			input = append(input, map[string]any{"role": "user", "content": turns.reminder})
		}
	}
}

// runTool runs one of the read-only tools or the probe in the scratch checkout.
func (r *refine) runTool(ctx context.Context, c tools.Call) (tools.Output, error) {
	tl := &tools.Tools{
		Root: r.scratch, Session: r.s, Repo: agent.Git(r.scratchR),
		Enabled:       []string{tools.ReadFileTool, tools.ListFilesTool, tools.SearchTextTool, ProbeTool, tools.DocumentationTool},
		Probe:         func(command string, files any) (string, error) { return r.probe(ctx, command, files) },
		Documentation: tools.Documentation{UserAgent: documentationAgent(r.client)},
	}
	if c.Name != ProbeTool {
		return tl.Run(c.Name, c.Args())
	}
	var out tools.Output
	_, err := r.ev.ProbeText(nil, func() (string, error) {
		var err error
		out, err = tl.Run(c.Name, c.Args())
		return out.Text, err
	})
	return out, err
}

// probe is the probe tool: the command in a copy of the scratch checkout, five minutes at
// most; its result is the text the model reads.
func (r *refine) probe(ctx context.Context, command string, files any) (string, error) {
	p := verify.Probe{Root: r.scratch, Command: command, Tools: r.tools}
	var problems []string
	switch list := files.(type) {
	case nil:
	case []any:
		for _, f := range list {
			m, _ := f.(map[string]any)
			path, pok := m["path"].(string)
			content, cok := m["content"].(string)
			if !pok || !cok {
				problems = append(problems, "every file needs a path and a content string")
				continue
			}
			p.Files = append(p.Files, verify.ProbeFile{Path: path, Content: content})
		}
	default:
		problems = append(problems, "every file needs a path and a content string")
	}
	if len(problems) > 0 {
		return (&verify.ProbeFileError{Problems: problems}).Error(), nil
	}
	res, err := p.Run(ctx, r.s)
	if err != nil {
		var pe *verify.ProbeFileError
		if errors.As(err, &pe) {
			return pe.Error(), nil
		}
		return "", err
	}
	return fmt.Sprintf("exit status: %d\ntimed_out: %t\nwall: %s s\n%s", res.Status, res.TimedOut, formatWall(res.Wall), res.Output), nil
}

// ---- submissions ----

const refineInvalidShape = "invalid: submit exactly a nonempty files array of complete existing owned artifact contents (edits or readiness acknowledgment), or constraint (why this correction needs unsupported work). No proposals from this submission were retained; earlier proposals are unchanged."

const refineInvalidFilesBase = "invalid: a path is not an exclusively owned editable draft file, or a change has invalid content/duplicate paths; no new/shared/protected paths. No proposals from this submission were retained; earlier proposals are unchanged."

// refineInvalidFiles is the refusal of a submission: the existing text, the refused paths and
// the owned files that may be submitted.
func refineInvalidFiles(refused, owned []string) string {
	text := refineInvalidFilesBase
	if len(refused) > 0 {
		text += " Refused: " + strings.Join(refused, ", ") + "."
	}
	return text + " Owned editable files: " + strings.Join(owned, ", ") + "."
}

// submit takes one submit_refinement call: a constraint, or files merged into the
// accumulated proposals and checked as a complete candidate. The text goes back to the model.
func (r *refine) submit(ctx context.Context, args map[string]any) (string, refineOutcome, error) {
	if reason, ok := args["constraint"].(string); ok && len(args) == 1 {
		if strings.TrimSpace(reason) == "" {
			const d = "constraint must explain the unsupported work"
			return "invalid: " + d, refineOutcome{kind: refineInvalid, diagnostic: d}, nil
		}
		return "constraint recorded", refineOutcome{kind: refineConstrained, reason: reason}, nil
	}
	if r.revision != nil {
		return r.submitRevision(ctx, args)
	}
	list, ok := args["files"].([]any)
	if !ok || len(list) == 0 || len(args) != 1 {
		return refineInvalidShape, refineOutcome{kind: refineInvalid, diagnostic: refineInvalidShape}, nil
	}

	r.attempts++
	attempt := r.attempts
	enc, err := project.EncodeJSON(args)
	if err != nil {
		return "", refineOutcome{}, err
	}
	if err := r.save("", map[string][]byte{fmt.Sprintf("submission-%d.json", attempt): enc}, 0o666); err != nil {
		return "", refineOutcome{}, err
	}

	proposals := map[string]string{}
	valid, seen := true, map[string]bool{}
	var refused []string
	for _, f := range list {
		m, isMap := f.(map[string]any)
		if !isMap {
			valid = false
			continue
		}
		path, hasPath := m["path"]
		if hasPath {
			if p, ok := path.(string); ok {
				if seen[p] {
					valid = false
				}
				seen[p] = true
			}
		}
		p, pok := path.(string)
		content, cok := m["content"].(string)
		if pok && !slices.Contains(r.allowed, p) && !slices.Contains(refused, p) {
			refused = append(refused, p)
		}
		if !hasPath || len(m) != 2 || !pok || !cok || !slices.Contains(r.allowed, p) {
			valid = false
			continue
		}
		proposals[p] = content
	}
	if !valid {
		invalid := refineInvalidFiles(refused, r.allowed)
		if err := r.save("", map[string][]byte{fmt.Sprintf("diagnostic-%d.txt", attempt): []byte(invalid)}, 0o666); err != nil {
			return "", refineOutcome{}, err
		}
		return invalid, refineOutcome{kind: refineInvalid, diagnostic: invalid}, nil
	}
	for p, c := range proposals {
		r.proposed[p] = c
	}
	paths := sortedKeys(r.proposed)
	if _, err := r.scratchR.OK("read-tree", "--reset", "-u", r.tree); err != nil {
		return "", refineOutcome{}, err
	}
	for _, p := range paths {
		if err := os.WriteFile(filepath.Join(r.scratch, p), []byte(r.proposed[p]), 0o666); err != nil {
			return "", refineOutcome{}, err
		}
	}
	if err := r.saveText(fmt.Sprintf("candidate-%d", attempt), r.proposed); err != nil {
		return "", refineOutcome{}, err
	}

	return r.checkSubmission(ctx, attempt, paths, paths)
}

func (r *refine) checkSubmission(ctx context.Context, attempt int, writes, touched []string) (string, refineOutcome, error) {
	text, out, err := r.check(ctx, attempt, writes, touched)
	if err == nil {
		return text, out, nil
	}
	e, ok := sys.AsError(err)
	if !ok {
		return "", refineOutcome{}, err
	}
	diagnostic := e.Render()
	if werr := r.save("", map[string][]byte{fmt.Sprintf("diagnostic-%d.txt", attempt): []byte(diagnostic)}, 0o666); werr != nil {
		return "", refineOutcome{}, werr
	}
	if e.Reason == "refinement_constraint" {
		return diagnostic, refineOutcome{kind: refineConstrained, reason: e.Detail}, nil
	}
	return "not ready:\n" + diagnostic +
			"\nWell-formed proposals are retained in this run; submit only corrections. Omitted paths retain their previous proposal, or the original if never proposed.",
		refineOutcome{kind: refineInvalid, diagnostic: diagnostic, gate: "readiness"}, nil
}

// acceptanceChecks is Shape's acceptance checks (the readiness gates, the unpassable-step
// control run and the contract check) bound to the scratch checkout, so that Refine judges a
// candidate with the same checks, texts and events as Shape. Its contract memory (the package
// hashes checked clean or refused) spans the run.
func (r *refine) acceptanceChecks() *shaping {
	if r.checks == nil {
		r.checks = &shaping{
			s: r.s, repo: r.scratchR, root: r.scratch, slug: r.slug, cfg: r.cfg, role: r.cfg.Models["shape"],
			ev: r.ev, rd: r.scratchD, client: r.client, ext: r.ext, extMax: r.extMax,
			started: r.ev.clock(), proposed: r.proposed,
			contractSessions: map[string]int{}, contractChecked: map[string]bool{}, contractRefused: map[string]contractConfirmed{},
			providerErr: func(e *sys.Error) error { return e },
		}
	}
	return r.checks
}

// contractReviewSource reads only the bound receipt at the existing source location.
// The current correction may be read as a diagnostic, but never grounds a finding.
func (r *refine) contractReviewSource() (contractReviewSource, error) {
	input := contractReviewSource{correction: r.correction.Text}
	if r.source == nil {
		return input, nil
	}
	if err := project.ValidateSource(r.source); err != nil {
		return input, err
	}
	refused := sys.Fail("candidate", "source_provenance_changed",
		"source provenance custody missing, changed or unsafe: "+r.source.Path+" (expected SHA-256 "+r.source.SHA256+")", 1)
	path := filepath.ToSlash(filepath.Join(".kogen/local/provenance", r.slug, "current.json"))
	file, err := readRevisionFile(r.root, path)
	if err != nil || !file.present || file.mode != 0o600 || ContentHash(file.data) != r.source.SHA256 {
		return input, refused
	}
	var receipt struct {
		Request project.SourceRequest
		Rounds  []map[string]any
	}
	dec := json.NewDecoder(bytes.NewReader(file.data))
	dec.UseNumber()
	if err := dec.Decode(&receipt); err != nil || ContentHash([]byte(receipt.Request.Text)) != receipt.Request.SHA256 {
		return input, refused
	}
	input.request = receipt.Request.Text
	input.earlier = roundsText(receipt.Rounds)
	input.exactRequest = true
	return input, nil
}

// refusal is the text Shape returns to its shaper when the err of a candidate's readiness check
// is one of its acceptance gates' refusals; false for any other error.
func refusal(err error) (string, bool) {
	var unwritten *unwrittenTestsError
	var observer *runnerObserverError
	var unpassable *unpassableError
	switch {
	case errors.As(err, &unwritten):
		return unwritten.text(), true
	case errors.As(err, &observer):
		return observer.text(), true
	case errors.As(err, &unpassable):
		return unpassable.text(), true
	}
	return "", false
}

// refused is the outcome of a candidate an acceptance check refused: its text goes back to the
// refiner as it is and counts as an invalid submission. The refused candidate's readiness is
// never kept to acknowledge.
func (r *refine) refused(attempt int, gate, text string) (string, refineOutcome, error) {
	if err := r.save("", map[string][]byte{fmt.Sprintf("diagnostic-%d.txt", attempt): []byte(text)}, 0o666); err != nil {
		return "", refineOutcome{}, err
	}
	return text, refineOutcome{kind: refineInvalid, diagnostic: text, gate: gate}, nil
}

// check formats and checks the accumulated candidate in the scratch checkout. A *sys.Error is
// a diagnostic for the model (refinement_constraint: unsupported work); anything else ends
// the run.
func (r *refine) check(ctx context.Context, attempt int, paths, touched []string) (string, refineOutcome, error) {
	for _, command := range r.cfg.Fix {
		res, err := r.s.Run(command, r.scratch, sys.Options{KillGroupOnExit: true})
		if err != nil {
			return "", refineOutcome{}, err
		}
		if res.Status != 0 {
			return "", refineOutcome{}, refineConstraint("A configured fixer failed: " + command)
		}
	}
	if _, err := project.SourceComparison(r.scratch, r.slug); err != nil {
		return "", refineOutcome{}, err
	}
	candidate, err := project.LoadIntent(r.scratch, r.slug)
	if err != nil {
		return "", refineOutcome{}, err
	}
	if problems := specReplayProblemsAt(r.scratch, r.slug, r.cfg); len(problems) > 0 {
		return r.refused(attempt, contractGate, "invalid submission:\n"+strings.Join(problems, "\n"))
	}
	if r.revision == nil {
		if err := sharedStepCollision(r.scratch, r.slug, r.cfg); err != nil {
			return "", refineOutcome{}, err
		}
	} else if err := r.checkRevisionPackage(candidate, touched); err != nil {
		return "", refineOutcome{}, err
	}
	if err := bindingCollision(ctx, r.scratch, r.slug, r.s, r.scratchD.Tools); err != nil {
		return "", refineOutcome{}, err
	}
	if r.revision == nil {
		if !slices.Equal(candidate.Acceptance, r.intent.Acceptance) {
			return "", refineOutcome{}, refineConstraint(refineTopology)
		}
		if key, known := refineModelKey(candidate.Model); known && key != refineOriginalModel(r.intent.Model) {
			return "", refineOutcome{}, refineConstraint(refineTopology)
		}
	}
	bound, err := r.contractReviewSource()
	if err != nil {
		return "", refineOutcome{}, err
	}
	problems, err := boundaryProblemsAt(r.scratch, r.slug, bound.request)
	if err != nil {
		return "", refineOutcome{}, err
	}
	if len(problems) > 0 {
		return r.refused(attempt, contractGate, "invalid submission:\n"+strings.Join(problems, "\n"))
	}
	// Unparseable Model metadata is a correctable lint failure, not proof of model removal.
	// Readiness rejects it before any candidate can publish.

	tree, err := r.scratchR.Tree(r.head, nil)
	if err != nil {
		return "", refineOutcome{}, err
	}
	changed, err := r.scratchR.Changed(r.tree, tree)
	if err != nil {
		return "", refineOutcome{}, err
	}
	for _, p := range changed {
		if !slices.Contains(touched, p) {
			return "", refineOutcome{}, refineConstraint("A fixer changed files outside the submitted correction.")
		}
	}

	checks := r.acceptanceChecks()
	if r.revision != nil {
		checks.proposed, checks.submissions, checks.request = r.proposed, attempt, r.in.Request
		if text, _, tooLarge := checks.scopeRefusal(); tooLarge {
			return r.refused(attempt, scopeGate, text)
		}
		if text, err := checks.stepSelfcheck(ctx); err != nil {
			return "", refineOutcome{}, err
		} else if text != "" {
			return r.refused(attempt, "step_selfcheck", text)
		}
	}
	hash, err := checks.packageHash()
	if err != nil {
		return "", refineOutcome{}, err
	}
	if confirmed, ok := checks.contractRefused[hash]; ok {
		return r.refused(attempt, contractGate, contractFeedback(confirmed))
	}
	if r.revision != nil {
		text, out, err := checks.staticChecks(ctx, hash)
		if err != nil {
			return "", refineOutcome{}, err
		}
		if out.kind == outInvalid {
			return r.refused(attempt, staticGate, text)
		}
	}
	acknowledged := r.observed != nil && r.scratchD.Current(r.s, r.slug, r.observed)
	ready := r.observed
	if !acknowledged {
		r.scratchD.Gate = func(ready *verify.Ready) error {
			if err := readinessGate(ready); err != nil {
				return err
			}
			return checks.unpassableGate(ctx, ready)
		}
		err := r.ev.Timed("readiness", func() error {
			var err error
			ready, err = r.scratchD.Check(ctx, r.s, r.slug)
			return err
		})
		r.scratchD.Gate = nil
		if text, ok := refusal(err); ok {
			gate := "unpassable_step"
			var unwritten *unwrittenTestsError
			var observer *runnerObserverError
			if errors.As(err, &unwritten) {
				gate = "unwritten_tests"
			} else if errors.As(err, &observer) {
				gate = "runner_observer"
			}
			return r.refused(attempt, gate, text)
		}
		if err != nil {
			return "", refineOutcome{}, err
		}
	}
	after, err := r.scratchR.Tree(r.head, nil)
	if err != nil {
		return "", refineOutcome{}, err
	}
	if after != tree {
		return "", refineOutcome{}, refineConstraint("Readiness changed candidate files; a stable ready correction is required.")
	}

	changes := map[string]string{}
	for _, p := range paths {
		if r.revision != nil {
			f, err := readRevisionFile(r.scratch, p)
			if err != nil || !f.present {
				return "", refineOutcome{}, refineConstraint("A fixer removed or changed the file type of " + p)
			}
			if before := r.revision.owned[p]; before.present && before.mode != f.mode {
				return "", refineOutcome{}, refineConstraint("A fixer changed permissions on " + p)
			}
			changes[p] = string(f.data)
			continue
		}
		b, err := os.ReadFile(filepath.Join(r.scratch, p))
		if err != nil {
			return "", refineOutcome{}, err
		}
		changes[p] = string(b)
	}
	if err := r.saveText(fmt.Sprintf("candidate-%d", attempt), changes); err != nil {
		return "", refineOutcome{}, err
	}

	observations := ""
	if !acknowledged && ready.Failures() {
		reference := filepath.Join(r.evidence, fmt.Sprintf("observations-%d.txt", attempt))
		observations = verify.Observations(r.slug, ready, reference)
		if err := os.WriteFile(reference, []byte(observations), 0o666); err != nil {
			return "", refineOutcome{}, err
		}
	}
	key, err := checks.contractKey()
	if err != nil {
		return "", refineOutcome{}, err
	}
	if !acknowledged && !checks.contractChecked[key] {
		checks.ready = ready
		source, err := r.contractReviewSource()
		if err != nil {
			return "", refineOutcome{}, err
		}
		confirmed, err := checks.contractCheckWithSource(ctx, hash, observations, source)
		if _, edited := r.proposed[project.IntentDir(r.slug)+"/controls.json"]; err == nil && confirmed.empty() && edited {
			// A controls.json edit is judged by the wrong-implementation run of Shape's checks.
			confirmed, err = r.controlsEditCheck(ctx, hash)
		}
		if err != nil {
			return "", refineOutcome{}, err
		}
		if !confirmed.empty() {
			checks.contractRefused[hash] = confirmed
			return r.refused(attempt, contractGate, contractFeedback(confirmed))
		}
		checks.contractChecked[key] = true
	}
	if !acknowledged && ready.Failures() {
		reference := filepath.Join(r.evidence, fmt.Sprintf("observations-%d.txt", attempt))
		r.observed = ready
		return verify.Acknowledgment(r.slug, ready, reference), refineOutcome{kind: refineObservations}, nil
	}
	return "accepted: complete accumulated draft is ready", refineOutcome{kind: refineReady, files: changes, ready: ready}, nil
}

const refineTopology = "Refinement cannot add/remove Acceptance paths or change whether a model exists; it changes existing files only."

// refineModelKey identifies the model a candidate declares: false when it declares none the
// parser can read.
func refineModelKey(m *project.ModelSpec) (string, bool) {
	switch {
	case m == nil:
		return "", false
	case m.None:
		return "\x00none", true
	}
	return m.Path, true
}

func refineOriginalModel(m *project.ModelSpec) string {
	key, _ := refineModelKey(m)
	return key
}

// ---- publication ----

// publish replaces the draft files with the checked candidate and revokes the approval. On
// an error or interrupt it puts back this run's own replacements and the approval; a file
// changed by anyone else is never overwritten.
func (r *refine) publish(ctx context.Context, changes map[string]string, ready *verify.Ready) error {
	if r.revision != nil {
		return r.publishRevision(ctx, changes, ready)
	}
	if err := r.saveText("publish", changes); err != nil {
		return err
	}
	rollback := map[string]string{}
	for p := range changes {
		rollback[p] = string(r.originals[p])
	}
	if err := r.saveText("rollback", rollback); err != nil {
		return err
	}
	for p := range changes {
		fi, err := os.Stat(filepath.Join(r.root, p))
		if err != nil {
			return err
		}
		for _, folder := range []string{"publish", "rollback"} {
			if err := os.Chmod(filepath.Join(r.evidence, folder, p), fi.Mode().Perm()); err != nil {
				return err
			}
		}
	}
	if err := interrupted(ctx, r.s); err != nil {
		return err
	}
	if err := r.freeze(); err != nil {
		return err
	}

	err := r.replace(ctx, changes, ready)
	if err == nil {
		return nil
	}
	if rerr := errors.Join(r.restorePublished(changes), r.restoreApproval()); rerr != nil {
		return errors.Join(err, rerr)
	}
	return err
}

func (r *refine) replace(ctx context.Context, changes map[string]string, ready *verify.Ready) error {
	paths := sortedKeys(changes)
	for _, p := range paths {
		dest := filepath.Join(r.root, p)
		current, err := os.ReadFile(dest)
		if !refineRegularPath(r.root, p) || err != nil || !bytes.Equal(current, r.originals[p]) {
			return refineStale()
		}
		if err := os.Rename(filepath.Join(r.evidence, "publish", p), dest); err != nil {
			return err
		}
		if err := interrupted(ctx, r.s); err != nil {
			return err
		}
	}
	if r.approved {
		if err := r.revokeApproval(ctx); err != nil {
			return err
		}
	}
	return r.publishRecords(ctx, ready)
}

func (r *refine) revokeApproval(ctx context.Context) error {
	if r.revision != nil {
		if err := r.checkRevisionApproval(); err != nil {
			return err
		}
	}
	approval, approved, err := refineReadApproval(r.root, r.slug)
	if err != nil {
		return err
	}
	index, err := refineIndexDigest(r.indexPath)
	if err != nil {
		return err
	}
	if !approved || !bytes.Equal(approval, r.approval) || index != r.index || r.repo.Head() != r.head {
		return refineStale()
	}
	if err := os.Rename(project.ApprovalPath(r.root, r.slug), filepath.Join(r.evidence, "revoked-approval.json")); err != nil {
		return err
	}
	return interrupted(ctx, r.s)
}

func (r *refine) publishRecords(ctx context.Context, ready *verify.Ready) error {
	if err := r.rd.RecordPass(r.s, r.slug, ready); err != nil {
		return err
	}
	if err := refinePass(r.root, r.slug, r.cfg); err != nil {
		return err
	}
	if err := project.ValidateSource(r.pinned); err != nil {
		return err
	}
	if err := project.ValidateSource(r.source); err != nil {
		return err
	}
	var previous []byte
	if r.source != nil {
		var err error
		if previous, err = os.ReadFile(r.source.Path); err != nil {
			return err
		}
	}
	published, err := project.RefineSource(r.root, r.slug, r.correction, r.expected, r.source)
	if err != nil {
		return err
	}
	if err := r.confirmPublished(ctx, ready, published); err != nil {
		// Roll back only the receipt this operation published, never a concurrent edit.
		return errors.Join(err, project.RestoreSource(published, previous))
	}
	return nil
}

// confirmPublished checks, after the receipt moved, that the readiness inputs, the approval
// (revoked), the index, HEAD and the receipt chain still hold.
func (r *refine) confirmPublished(ctx context.Context, ready *verify.Ready, published *project.SourceRef) error {
	if !r.rd.Current(r.s, r.slug, ready) {
		return sys.Fail("intent", "not_ready", "readiness inputs changed during refinement publication", 1)
	}
	_, approved, err := refineReadApproval(r.root, r.slug)
	if err != nil {
		return err
	}
	index, err := refineIndexDigest(r.indexPath)
	if err != nil {
		return err
	}
	if approved || index != r.index || r.repo.Head() != r.head {
		return refineStale()
	}
	if err := project.ValidateSource(published); err != nil {
		return err
	}
	pinned := r.pinned
	if r.pinned != nil && r.pinned.Equal(r.source) && !published.Equal(r.source) {
		pinned = r.pinned.Archived()
	}
	if err := project.ValidateSource(pinned); err != nil {
		return err
	}
	bound, err := project.BindSource(r.root, r.slug)
	if err != nil {
		return err
	}
	if !bound.Equal(published) {
		return refineStale()
	}
	return interrupted(ctx, r.s)
}

// restoreApproval puts the archived approval back when it is still the exact original and
// nothing else took its place.
func (r *refine) restoreApproval() error {
	if !r.approved {
		return nil
	}
	archived := filepath.Join(r.evidence, "revoked-approval.json")
	if _, exists, err := refineReadApproval(r.root, r.slug); err != nil || exists {
		return err
	}
	if b, err := os.ReadFile(archived); err != nil || !bytes.Equal(b, r.approval) {
		return nil
	}
	return os.Rename(archived, project.ApprovalPath(r.root, r.slug))
}

// restorePublished undoes only this run's completed replacements.
func (r *refine) restorePublished(changes map[string]string) error {
	var errs []error
	for _, p := range sortedKeys(changes) {
		current, err := os.ReadFile(filepath.Join(r.root, p))
		if !refineRegularPath(r.root, p) || err != nil || string(current) != changes[p] {
			continue
		}
		if err := os.Rename(filepath.Join(r.evidence, "rollback", p), filepath.Join(r.root, p)); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// controlsEditCheck is Shape's wrong-implementation check for a candidate whose controls.json a
// refinement edited. Refine has no contract review of properties, so every wrong implementation
// of the stored controls stands for one observable property that a run must reject at the step it
// names. Deferred controls and invalid controls are judged as Shape judges them.
func (r *refine) controlsEditCheck(ctx context.Context, hash string) (contractConfirmed, error) {
	checks := r.acceptanceChecks()
	raw, err := os.ReadFile(filepath.Join(r.scratch, project.IntentDir(r.slug), "controls.json"))
	if err != nil {
		return contractConfirmed{}, err
	}
	if lines := droppedControlLines(r.originals[project.IntentDir(r.slug)+"/controls.json"], raw, r.slug); len(lines) > 0 {
		return contractConfirmed{wrong: lines, wrongHeadline: droppedControlsHeadline(len(lines), r.slug)}, nil
	}
	var props []propertyReport
	var requests []string
	var top map[string]any
	if json.Unmarshal(raw, &top) == nil {
		var wrong []struct {
			Name     string `json:"name"`
			Scenario string `json:"scenario"`
		}
		if b, ok := top["wrong"]; ok {
			enc, _ := json.Marshal(b)
			_ = json.Unmarshal(enc, &wrong)
		}
		for _, w := range wrong {
			request := "wrong implementation " + w.Name + " of " + w.Scenario
			requests = append(requests, request)
			props = append(props, propertyReport{property: request, request: request, kind: "controls", observable: true, scenarios: []string{w.Scenario}})
		}
	}
	if len(props) == 0 {
		// No wrong implementation to judge: the deferral or the problems of the file itself.
		feature, err := os.ReadFile(filepath.Join(r.scratch, project.FeaturePath(r.slug)))
		if err != nil {
			return contractConfirmed{}, err
		}
		scenarios, err := project.ParseGherkin(string(feature))
		if err != nil || len(scenarios) == 0 {
			return contractConfirmed{}, err
		}
		props = []propertyReport{{property: "controls.json", request: "controls.json", kind: "controls", observable: true, scenarios: []string{scenarios[0].Name}}}
		requests = []string{"controls.json"}
	}
	ready, reviewProps, request := checks.ready, checks.reviewProps, checks.request
	defer func() { checks.ready, checks.reviewProps, checks.request = ready, reviewProps, request }()
	checks.reviewProps, checks.request = props, strings.Join(requests, "\n")
	return checks.wrongImplementationCheck(ctx, hash)
}

// controlRef identifies a wrong implementation of a controls file by its normalised name and scenario.
type controlRef struct{ name, scenario string }

// controlsSupersede is the statement a replacement control's name makes to supersede an original.
var controlsSupersede = regexp.MustCompile(`supersedes "([^"]*)" of "([^"]*)" because(?: (.*))?$`)

// readControlRefs reads the wrong implementations a controls file lists, whatever else is wrong with
// it, in order. object is false when the file is not a JSON object; listed is true when it is a
// deferral or has a "wrong" list.
func readControlRefs(raw []byte) (refs []controlRef, object, listed bool) {
	var top map[string]any
	if json.Unmarshal(raw, &top) != nil || top == nil {
		return nil, false, false
	}
	if _, deferred := top["deferred"]; deferred {
		return nil, true, true
	}
	list, ok := top["wrong"].([]any)
	if !ok {
		return nil, true, false
	}
	for _, item := range list {
		m, _ := item.(map[string]any)
		name, n := m["name"].(string)
		scenario, s := m["scenario"].(string)
		if n && s {
			refs = append(refs, controlRef{normalizeWhitespace(name), normalizeWhitespace(scenario)})
		}
	}
	return refs, true, true
}

func supersedeText(c controlRef) string {
	return fmt.Sprintf(`supersedes "%s" of "%s" because <reason>`, c.name, c.scenario)
}

// droppedControlLines are the problem lines of a replacement controls file that loses a control of
// the stored original: each original must be in the replacement or be superseded in it, in the name of
// a replacement control, with a reason that is not blank. Nothing is compared when the original
// holds no readable wrong implementation or the replacement is not a controls object the parser can
// start to read; those are judged as before.
func droppedControlLines(original, replacement []byte, slug string) []string {
	origs, _, _ := readControlRefs(original)
	if len(origs) == 0 {
		return nil
	}
	repl, object, listed := readControlRefs(replacement)
	if !object || !listed {
		return nil
	}
	file := project.IntentDir(slug) + "/controls.json"
	known := map[controlRef]bool{}
	for _, o := range origs {
		known[o] = true
	}
	present := map[controlRef]bool{}
	superseded := map[controlRef]bool{}
	var bad []string
	for _, c := range repl {
		present[c] = true
		m := controlsSupersede.FindStringSubmatch(c.name)
		if m == nil {
			continue
		}
		target := controlRef{normalizeWhitespace(m[1]), normalizeWhitespace(m[2])}
		switch {
		case !known[target]:
			bad = append(bad, fmt.Sprintf(`- %s: replacement control "%s" supersedes "%s" of "%s", which is not a control of the stored %s; name a control the stored file has, as %s`,
				file, c.name, target.name, target.scenario, file, supersedeText(target)))
		case strings.TrimSpace(m[3]) == "":
			bad = append(bad, fmt.Sprintf(`- %s: replacement control "%s" supersedes "%s" of "%s" with a blank reason, which does not supersede it; state a reason that is not blank, as %s`,
				file, c.name, target.name, target.scenario, supersedeText(target)))
		default:
			superseded[target] = true
		}
	}
	var lines []string
	seen := map[controlRef]bool{}
	for _, o := range origs {
		if present[o] || superseded[o] || seen[o] {
			continue
		}
		seen[o] = true
		lines = append(lines, fmt.Sprintf(`- %s: control "%s" of scenario "%s" is missing from the replacement; keep it, or supersede it by writing in the name of a replacement control: %s`,
			file, o.name, o.scenario, supersedeText(o)))
	}
	return append(lines, bad...)
}

// droppedControlsHeadline is the first line of a refusal of n dropped or wrongly superseded controls.
func droppedControlsHeadline(n int, slug string) string {
	return fmt.Sprintf("Controls check: %d problem(s) with the replacement %s/controls.json losing a control of the stored one; nothing was published. "+
		"Every wrong implementation of the stored controls.json, by its name and scenario, must be present in the replacement, or be superseded in it: "+
		`write in the name of a replacement control the text supersedes "<original name>" of "<original scenario>" because <reason>, naming the original and giving a reason that is not blank. `+
		"Deferring the controls does not supersede them.",
		n, project.IntentDir(slug))
}
