package shape

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/KogenAI/kogen-coordinator/git"
	"github.com/KogenAI/kogen-coordinator/project"
	"github.com/KogenAI/kogen-loop/sys"
)

type revisionJournal struct {
	Version   int             `json:"version"`
	Checkout  string          `json:"checkout"`
	Slug      string          `json:"slug"`
	Evidence  string          `json:"evidence"`
	Changes   []journalChange `json:"changes"`
	Committed bool            `json:"committed"`
}

type journalChange struct {
	Path   string        `json:"path"`
	Before revisionImage `json:"before"`
	After  revisionImage `json:"after"`
}

// A zero image denotes an absent file. The private evidence holds the exact staged bytes.
type revisionImage struct {
	Hash string      `json:"sha256,omitempty"`
	Mode fs.FileMode `json:"mode,omitempty"`
}

func fingerprint(file revisionFile) revisionImage {
	if !file.present {
		return revisionImage{}
	}
	return revisionImage{ContentHash(file.data), file.mode}
}

func revisionApprovalPath(slug string) string { return ".kogen/local/approvals/" + slug + ".json" }

var revisionEvidenceID = regexp.MustCompile(`^[0-9a-f]{16}$`)

func revisionJournalPath(slug string) string {
	return ".kogen/local/refinements/pending-" + slug + ".json"
}

func writeRevisionJournal(path string, tx *revisionJournal, recheck func() error) error {
	data, err := json.Marshal(tx)
	if err != nil {
		return err
	}
	return writeRevisionAtomic(filepath.Dir(path), path, revisionFile{data: data, mode: 0o600, present: true}, false, recheck)
}

// recoverRevision is called with the Build lock held. It compares every live entry with
// both known images before changing anything. An unrecognized change keeps the journal
// pending and the package unavailable for approval until the conflict is resolved.
func recoverRevision(root, slug string) error {
	rel := revisionJournalPath(slug)
	file, err := readRevisionFile(root, rel)
	if err != nil || !file.present {
		return err
	}
	blocked := func(detail string) error {
		return sys.Fail("intent", "revision_recovery", detail+
			". Preserve the revision evidence and restore the affected paths to their recorded versions, then run Shape or Approve again.", 1)
	}
	var tx revisionJournal
	if file.mode != 0o600 || json.Unmarshal(file.data, &tx) != nil || tx.Version != 1 ||
		tx.Slug != slug || !revisionEvidenceID.MatchString(tx.Evidence) {
		return blocked("the pending revision record is malformed")
	}
	checkout, err := project.Checkout(root)
	if err != nil {
		return err
	}
	if checkout.ID != tx.Checkout {
		return blocked("the pending revision belongs to a different checkout")
	}
	if tx.Committed {
		return os.Remove(filepath.Join(root, rel))
	}
	cfg, err := project.LoadConfig(root)
	if err != nil {
		return err
	}
	stepsDir := ""
	if cfg.Acceptance != nil {
		stepsDir = cfg.Acceptance.StepsDir
	}
	if len(tx.Changes) < 2 || tx.Changes[0].Path != revisionApprovalPath(slug) || tx.Changes[0].After != (revisionImage{}) {
		return blocked("the pending revision record has no approval boundary")
	}
	evidenceRel := ".kogen/local/refinements/" + tx.Evidence
	if present, err := revisionParents(root, evidenceRel); err != nil || !present {
		return blocked("the revision evidence folder is missing or unsafe")
	}
	evidence := filepath.Join(root, evidenceRel)
	var restore []revisionChange
	seen := map[string]bool{}
	for _, entry := range slices.Backward(tx.Changes) {
		p := entry.Path
		if seen[p] || !revisionRecoveryPath(slug, stepsDir, p) {
			return blocked("the pending revision names an invalid path " + p)
		}
		seen[p] = true
		current, err := readRevisionFile(root, p)
		if err != nil {
			return blocked("cannot inspect revision path " + p)
		}
		switch fingerprint(current) {
		case entry.Before:
			continue // unapplied, or already restored by an earlier recovery
		case entry.After:
		default:
			return blocked("revision path changed outside the transaction: " + p)
		}
		var original revisionFile
		if entry.Before.Hash != "" {
			original, err = readRevisionFile(evidence, "rollback/"+p)
			if err != nil || fingerprint(original) != entry.Before {
				return blocked("the rollback image is missing or changed for " + p)
			}
		} else if entry.Before != (revisionImage{}) {
			return blocked("the rollback image is invalid for " + p)
		}
		restore = append(restore, revisionChange{path: p, before: current, after: original})
	}
	// Reversing application restores approval last, after all bytes and records it authorizes.
	for _, change := range restore {
		if err := installRevisionFile(root, evidence, change); err != nil {
			return fmt.Errorf("restore revision path %s: %w", change.path, err)
		}
	}
	if err := os.Remove(filepath.Join(root, rel)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

func revisionRecoveryPath(slug, stepsDir, p string) bool {
	if !revisionPath(p) {
		return false
	}
	if strings.HasPrefix(p, project.IntentDir(slug)+"/") || scopedStepPath(stepsDir, slug, p) {
		return true
	}
	switch p {
	case revisionApprovalPath(slug), ".kogen/local/readiness/" + slug + ".json",
		".kogen/local/packages/" + slug + ".json", ".kogen/local/shaping/" + slug + "/passed.json":
		return true
	}
	name, found := strings.CutPrefix(p, ".kogen/local/provenance/"+slug+"/")
	return found && (name == "current.json" || strings.HasSuffix(name, ".json") && refineHashPattern.MatchString(strings.TrimSuffix(name, ".json")))
}

// Ordinary Shape takes the Build lock when it may use an existing package,
// update a pending answer, or recover a revision.
func lockShapeRecovery(repo *git.Repo, s *sys.Session, slug string) (*git.Lock, error) {
	stateDir := ".kogen/local/shaping/" + slug + "/"
	for _, path := range []string{revisionJournalPath(slug), project.IntentDir(slug), stateDir + "state.json", stateDir + questionsFile} {
		if _, err := os.Lstat(filepath.Join(repo.Dir, path)); errors.Is(err, fs.ErrNotExist) {
			continue
		} else if err != nil {
			return nil, err
		}
		if _, err := revisionParents(repo.Dir, ".kogen/local"); err != nil {
			return nil, err
		}
		lock, err := git.AcquireBuild(repo.Dir, s)
		if err != nil {
			return nil, err
		}
		if err := recoverRevision(repo.Dir, slug); err != nil {
			lock.Release()
			return nil, err
		}
		return lock, nil
	}
	return nil, nil
}
