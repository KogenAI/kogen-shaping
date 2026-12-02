package shape

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/KogenAI/kogen-build/build"
	"github.com/KogenAI/kogen-coordinator/git"
	"github.com/KogenAI/kogen-coordinator/project"
	"github.com/KogenAI/kogen-loop/sys"
)

const revisionTopology = "Revise only the owned package under its existing slug. Submit complete file contents in files. Omitted paths retain their current candidate contents. Use remove to delete owned files, or replace: true with files to supply the complete owned package and delete omitted owned files. An upsert restores a prior deletion. Shared references may be dropped from Acceptance while their files remain untouched. Keep required artifacts and declare the resulting acceptance and model. Product, configuration, protected, shared and other Intent files are outside the revision."

func reviseShape(ctx context.Context, s *sys.Session, in ShapeInput, repo *git.Repo) (int, error) {
	if !refineHashPattern.MatchString(in.Revise) {
		return 0, sys.Fail("intent", "refinement_hash", "--revise requires the full 64-character lowercase SHA-256", 2)
	}
	if _, err := revisionParents(repo.Dir, ".kogen/local/refinements"); err != nil {
		return 0, err
	}
	lock, err := git.AcquireBuild(repo.Dir, s)
	if err != nil {
		return 0, err
	}
	defer lock.Release()
	if err := recoverRevision(repo.Dir, in.Slug); err != nil {
		return 0, err
	}
	if err := checkRevisionQuestions(repo.Dir, in.Slug); err != nil {
		return 0, err
	}
	if err := checkRevisionBuildCustody(repo.Dir, in.Slug, s.Env); err != nil {
		return 0, err
	}
	return refineLocked(ctx, s, refineInput{
		Project: in.Project, Slug: in.Slug, Hash: in.Revise, Request: in.Request, RequestPath: in.RequestPath, RequestRevision: in.RequestRevision,
		Tools: in.Tools, InstallRoot: in.InstallRoot, Client: in.Client, External: in.External, Now: in.Now,
	}, repo, true)
}

func checkRevisionBuildCustody(root, slug string, env []string) error {
	custody, err := build.InspectIntentCustody(root, slug, env)
	if err != nil {
		return sys.Fail("intent", "revision_build_custody", "cannot establish native Build custody: "+err.Error(), 1)
	}
	if custody.RunID == "" {
		return nil
	}
	detail := fmt.Sprintf("native Build %s still owns this Intent; run kogen intent inspect %s --project %s to determine whether to resume or recover",
		custody.RunID, custody.RunID, ShellQuote(root))
	return sys.Fail("intent", "revision_build_custody", detail, 1)
}

func checkRevisionQuestions(root, slug string) error {
	stateDir := filepath.Join(root, ".kogen/local/shaping", slug)
	for _, name := range []string{"state.json", questionsFile} {
		if _, err := os.Lstat(filepath.Join(stateDir, name)); err == nil {
			return sys.Fail("shape", "questions_pending", "resume the pending questions with ordinary Shape before requesting a revision", 5)
		} else if !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	return nil
}

func checkRevisionHash(root, slug, expected string, cfg *project.Config) error {
	current, err := currentPackageHash(root, slug, cfg)
	if err != nil {
		return err
	}
	if current != expected {
		return sys.Fail("intent", "refinement_stale", fmt.Sprintf(
			"%s has current hash %s, supplied %s. Run kogen intent approve %s to review the current package.", slug, current, expected, slug), 1)
	}
	if shapingRecordDir(root, slug) && unmatchedPass(root, slug, cfg) {
		return sys.Fail("intent", "not_ready", "revision requires passed Shape checks for the exact saved package", 1)
	}
	return nil
}

// shapeRevision tracks the topology of the cumulative candidate relative to the frozen package.
type shapeRevision struct {
	owned     map[string]revisionFile
	protected []string
	shared    []string
	indexed   map[string]bool
	records   map[string]revisionFile
	removed   map[string]bool
	published []string
}

func (r *refine) initRevision(files []string) error {
	if err := r.checkRevisionApproval(); err != nil {
		return err
	}
	protected, err := project.Protected(r.root, r.cfg)
	if err != nil {
		return err
	}
	indexed, err := r.repo.OK("ls-files", "-z", "--cached")
	if err != nil {
		return err
	}
	entries, err := r.repo.TreeEntries(r.tree)
	if err != nil {
		return err
	}
	frozen := make(map[string]bool, len(entries))
	for _, entry := range entries {
		frozen[entry.Path] = entry.Type == "blob"
	}
	rev := &shapeRevision{
		owned: map[string]revisionFile{}, removed: map[string]bool{},
		protected: protected, shared: otherIntentAcceptance(r.root, r.slug), indexed: map[string]bool{},
	}
	for _, p := range strings.Split(indexed, "\x00") {
		rev.indexed[p] = true
	}
	for _, p := range files {
		if !frozen[p] || !revisionPath(p) || slices.Contains(rev.protected, p) || slices.Contains(rev.shared, p) {
			continue
		}
		if !strings.HasPrefix(p, project.IntentDir(r.slug)+"/") &&
			(!slices.Contains(r.allowed, p) || !scopedStepPath(r.cfg.Acceptance.StepsDir, r.slug, p)) {
			continue
		}
		f, err := readRevisionFile(r.root, p)
		if err != nil {
			return err
		}
		if !f.present || !bytes.Equal(f.data, r.originals[p]) {
			return refineStale()
		}
		rev.owned[p] = f
	}
	r.allowed = sortedKeys(rev.owned)
	r.revision = rev
	rev.records, err = r.revisionRecords()
	return err
}

func (r *refine) checkRevisionApproval() error {
	f, err := readRevisionFile(r.root, revisionApprovalPath(r.slug))
	if err != nil {
		return err
	}
	if f.present != r.approved || !bytes.Equal(f.data, r.approval) {
		return refineStale()
	}
	return nil
}

func (r *refine) instructions() string {
	if r.revision == nil {
		return refineInstructions()
	}
	discovery, _, _ := strings.Cut(shaperPromptFile("refine"), "{{feasibility-guidance}}")
	return discovery + shaperPromptFile("feasibility-guidance") + "\n" + revisionTopology +
		"\nUpdate the Source comparison against the entire contract. Submit only constraint with a concrete reason when the request needs unsupported work. " +
		"Readiness checks the entire accumulated candidate in scratch. Inspect its results and fix demonstrated package defects. " +
		shaperPromptFile("readiness-acknowledgment-guidance") + contextGuidance()
}

func (r *refine) submissionDefinition() map[string]any {
	return fun(SubmitRefinementTool, revisionTopology+" Submit only constraint to explain unsupported work.", map[string]any{
		"files": pathAndContent(true), "remove": strList(), "replace": map[string]any{"type": "boolean"}, "constraint": str(),
	})
}

func (r *refine) submissionSchema() json.RawMessage {
	if r.revision == nil {
		return schemaOf(SubmitRefinementTool)
	}
	b, _ := json.Marshal(r.submissionDefinition()["parameters"])
	return b
}

func revisionPath(p string) bool {
	return normalPath(p) && !strings.ContainsAny(p, "\\\x00") &&
		!slices.ContainsFunc(strings.Split(p, "/"), func(part string) bool {
			switch strings.ToLower(part) {
			case ".git", ".gitconfig", ".gitignore", ".gitattributes", ".gitmodules":
				return true
			}
			return false
		})
}

func (r *refine) canRevisePath(p string, remove bool) bool {
	rev := r.revision
	if !revisionPath(p) || slices.Contains(rev.protected, p) || slices.Contains(rev.shared, p) {
		return false
	}
	if rev.owned[p].present {
		return true
	}
	if remove {
		_, added := r.proposed[p]
		return added
	}
	if !strings.HasPrefix(p, project.IntentDir(r.slug)+"/") && !scopedStepPath(r.cfg.Acceptance.StepsDir, r.slug, p) {
		return false
	}
	if _, tracked := r.repo.Show(r.head, p); tracked || rev.indexed[p] {
		return false
	}
	f, err := readRevisionFile(r.root, p)
	return err == nil && !f.present
}

func (r *refine) revisionProposal(args map[string]any) (map[string]string, map[string]bool, error) {
	for key := range args {
		if !slices.Contains([]string{"files", "remove", "replace"}, key) {
			return nil, nil, fmt.Errorf("unexpected field %q", key)
		}
	}
	files, hasFiles := args["files"]
	remove, hasRemove := args["remove"]
	replace, hasReplace := args["replace"]
	if hasReplace && (replace != true || hasRemove || !hasFiles) {
		return nil, nil, fmt.Errorf("replace must be true and accompany files without remove")
	}
	writes := map[string]string{}
	deletions := map[string]bool{}
	if hasFiles {
		list, ok := files.([]any)
		if !ok || len(list) == 0 {
			return nil, nil, fmt.Errorf("files must be a nonempty array of path and content objects")
		}
		for _, item := range list {
			file, _ := item.(map[string]any)
			p, pathOK := file["path"].(string)
			content, contentOK := file["content"].(string)
			if !pathOK || !contentOK || len(file) != 2 || !utf8.ValidString(content) {
				return nil, nil, fmt.Errorf("each file must supply a path and complete UTF-8 content")
			}
			if _, seen := writes[p]; seen || !r.canRevisePath(p, false) {
				return nil, nil, fmt.Errorf("%q is duplicated or is outside the editable owned package", p)
			}
			writes[p] = content
		}
	}
	if hasRemove {
		list, ok := remove.([]any)
		if !ok {
			return nil, nil, fmt.Errorf("remove must be an array of owned paths")
		}
		for _, item := range list {
			p, ok := item.(string)
			_, written := writes[p]
			if !ok || written || deletions[p] || !r.canRevisePath(p, true) {
				return nil, nil, fmt.Errorf("%q is duplicated, written in the same proposal or outside the editable owned package", p)
			}
			deletions[p] = true
		}
	}
	if len(writes)+len(deletions) == 0 {
		return nil, nil, fmt.Errorf("submit files, remove, replace with files, or a constraint")
	}
	proposed, removed := maps.Clone(r.proposed), maps.Clone(r.revision.removed)
	if hasReplace {
		proposed, removed = map[string]string{}, map[string]bool{}
		for p := range r.revision.owned {
			removed[p] = true
		}
	}
	for p := range deletions {
		delete(proposed, p)
		if r.revision.owned[p].present {
			removed[p] = true
		}
	}
	for p, content := range writes {
		delete(removed, p)
		proposed[p] = content
	}
	own := []string{project.IntentMDPath(r.slug), project.FeaturePath(r.slug), project.ModelPath(r.slug), project.IntentDir(r.slug) + "/controls.json"}
	extra := map[string]bool{}
	for p := range r.revision.owned {
		if !removed[p] && intentFolderFile(r.slug, own, p) {
			extra[p] = true
		}
	}
	for p, content := range proposed {
		if intentFolderFile(r.slug, own, p) {
			if len(content) > maxIntentFolderFileBytes {
				return nil, nil, fmt.Errorf("%s may hold at most %d bytes", p, maxIntentFolderFileBytes)
			}
			extra[p] = true
		}
	}
	if len(extra) > maxIntentFolderFiles {
		return nil, nil, fmt.Errorf("the Intent folder may hold at most %d extra files", maxIntentFolderFiles)
	}
	for p := range proposed {
		for parent := filepath.Dir(p); parent != "."; parent = filepath.Dir(parent) {
			if _, exists := proposed[parent]; exists {
				return nil, nil, fmt.Errorf("%q and %q cannot both be files", p, parent)
			}
		}
	}
	return proposed, removed, nil
}

func (r *refine) submitRevision(ctx context.Context, args map[string]any) (string, refineOutcome, error) {
	r.attempts++
	attempt := r.attempts
	enc, err := project.EncodeJSON(args)
	if err != nil {
		return "", refineOutcome{}, err
	}
	if err := r.save("", map[string][]byte{fmt.Sprintf("submission-%d.json", attempt): enc}, 0o666); err != nil {
		return "", refineOutcome{}, err
	}
	proposed, removed, err := r.revisionProposal(args)
	if err != nil {
		return r.refused(attempt, "validation", "Invalid revision proposal. Earlier proposals are unchanged. "+err.Error())
	}
	touched := maps.Clone(removed)
	for p := range proposed {
		touched[p] = true
	}
	if err := r.materializeRevision(r.proposed, proposed, removed); err != nil {
		return "", refineOutcome{}, err
	}
	if err := r.revisionProtection(sortedKeys(touched)); err != nil {
		if e, ok := sys.AsError(err); ok {
			// Revert the attempted paths before the model can inspect scratch again.
			if err := r.materializeRevision(proposed, r.proposed, r.revision.removed); err != nil {
				return "", refineOutcome{}, err
			}
			return r.refused(attempt, "validation", e.Detail)
		}
		return "", refineOutcome{}, err
	}
	r.proposed, r.revision.removed = proposed, removed
	if err := r.saveText(fmt.Sprintf("candidate-%d", attempt), r.proposed); err != nil {
		return "", refineOutcome{}, err
	}
	return r.checkSubmission(ctx, attempt, sortedKeys(proposed), sortedKeys(touched))
}

// Reset the scratch index to the frozen tree, then reconcile every cumulative edit and
// deletion. Git restores tracked paths; proposals added after the freeze need explicit cleanup.
func (r *refine) materializeRevision(previous, proposed map[string]string, removed map[string]bool) error {
	if _, err := r.scratchR.OK("read-tree", "--reset", "-u", r.tree); err != nil {
		return err
	}
	for p := range previous {
		if !r.revision.owned[p].present {
			if err := writeRevisionFile(r.scratch, p, revisionFile{}); err != nil {
				return err
			}
		}
	}
	for _, p := range sortedKeys(removed) {
		if err := writeRevisionFile(r.scratch, p, revisionFile{}); err != nil {
			return err
		}
	}
	for _, p := range sortedKeys(proposed) {
		before := r.revision.owned[p]
		mode := before.mode
		if !before.present {
			f, err := readRevisionFile(r.scratch, p)
			if err != nil {
				return err
			}
			if f.present {
				return fmt.Errorf("revision path %q collides with another scratch file", p)
			}
			mode = 0o644
		}
		if err := writeRevisionFile(r.scratch, p, revisionFile{present: true, mode: mode, data: []byte(proposed[p])}); err != nil {
			return err
		}
	}
	return nil
}

func (r *refine) revisionProtection(paths []string) error {
	protected, err := project.Protected(r.scratch, r.cfg)
	if err != nil {
		return err
	}
	for _, p := range paths {
		if slices.Contains(protected, p) {
			return sys.Fail("intent", "revision_protected", p+" is protected by project configuration", 1)
		}
		if !r.revision.owned[p].present {
			result, err := r.scratchR.Run("check-ignore", "--no-index", "--", p)
			if err != nil {
				return err
			}
			switch result.Status {
			case 0:
				return sys.Fail("intent", "revision_ignored", p+" is ignored by Git", 1)
			case 1:
			default:
				return fmt.Errorf("git check-ignore: %s", result.Stderr)
			}
		}
	}
	return nil
}

func (r *refine) checkRevisionPackage(candidate *project.Intent, touched []string) error {
	if _, _, err := project.CheckIntent(r.scratch, r.slug, nil); err != nil {
		return err
	}
	if err := r.revisionProtection(touched); err != nil {
		return err
	}
	for p := range r.revision.removed {
		f, err := readRevisionFile(r.scratch, p)
		if err != nil || f.present {
			return refineConstraint("A fixer recreated a removed revision path: " + p)
		}
	}
	for _, p := range candidate.StepFiles() {
		if !slices.Contains(r.intent.StepFiles(), p) {
			if _, submitted := r.proposed[p]; !submitted {
				return sys.Fail("intent", "revision_ownership", p+" must be submitted as an owned step artifact", 1)
			}
		}
	}
	model := project.ModelPath(r.slug)
	if r.intent.Model != nil && !r.intent.Model.None && candidate.Model != nil && candidate.Model.None && !r.revision.removed[model] {
		return sys.Fail("intent", "revision_ownership", model+" is no longer declared; include it in remove or keep the Model reference", 1)
	}
	for p := range r.proposed {
		if (p == model && (candidate.Model == nil || candidate.Model.None)) ||
			(r.cfg.Acceptance.StepsDir != "" && strings.HasPrefix(p, r.cfg.Acceptance.StepsDir+"/") && !slices.Contains(candidate.StepFiles(), p)) {
			return sys.Fail("intent", "revision_ownership", p+" must be declared by the resulting Intent", 1)
		}
	}
	for p := range r.revision.owned {
		if slices.Contains(r.intent.StepFiles(), p) && !slices.Contains(candidate.StepFiles(), p) && !r.revision.removed[p] {
			return sys.Fail("intent", "revision_ownership", p+" is no longer declared; include it in remove or keep its Acceptance reference", 1)
		}
	}
	return nil
}

// revisionFile records existence as well as mode and contents. A missing path can only be
// created under real directories, and neither a symlink nor a directory is an editable file.
type revisionFile struct {
	data    []byte
	mode    fs.FileMode
	present bool
}

func readRevisionFile(root, path string) (revisionFile, error) {
	if !revisionPath(path) {
		return revisionFile{}, fmt.Errorf("unsafe revision path %q", path)
	}
	if present, err := revisionParents(root, filepath.Dir(path)); err != nil || !present {
		return revisionFile{}, err
	}
	full := filepath.Join(root, path)
	info, err := os.Lstat(full)
	if errors.Is(err, fs.ErrNotExist) {
		return revisionFile{}, nil
	}
	if err != nil {
		return revisionFile{}, err
	}
	if !info.Mode().IsRegular() {
		return revisionFile{}, fmt.Errorf("unsafe revision file %q", path)
	}
	data, err := os.ReadFile(full)
	return revisionFile{data: data, mode: info.Mode().Perm(), present: true}, err
}

func revisionParents(root, dir string) (bool, error) {
	full := root
	for _, part := range strings.Split(dir, "/") {
		full = filepath.Join(full, part)
		info, err := os.Lstat(full)
		if errors.Is(err, fs.ErrNotExist) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		if !info.IsDir() {
			return false, fmt.Errorf("unsafe revision directory %s", full)
		}
	}
	return true, nil
}

func (f revisionFile) equal(other revisionFile) bool {
	return f.present == other.present && f.mode == other.mode && bytes.Equal(f.data, other.data)
}

func writeRevisionFile(root, path string, file revisionFile) error {
	current, err := readRevisionFile(root, path)
	if err != nil {
		return err
	}
	dest := filepath.Join(root, path)
	if !file.present {
		if current.present {
			return os.Remove(dest)
		}
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(dest, file.data, file.mode); err != nil {
		return err
	}
	return os.Chmod(dest, file.mode)
}
