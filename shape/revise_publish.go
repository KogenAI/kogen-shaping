package shape

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"

	"github.com/KogenAI/kogen-coordinator/durable"
	"github.com/KogenAI/kogen-coordinator/project"

	"github.com/KogenAI/kogen-verification/verify"
)

type revisionChange struct {
	path          string
	before, after revisionFile
}

// publishRevision applies only the verified delta. The existing Refine receipt transition
// and approval archive remain the authority for the new version.
func (r *refine) publishRevision(ctx context.Context, writes map[string]string, ready *verify.Ready) (err error) {
	var delta []revisionChange
	for _, p := range sortedKeys(r.revision.removed) {
		delta = append(delta, revisionChange{path: p, before: r.revision.owned[p]})
	}
	for _, p := range sortedKeys(writes) {
		before := r.revision.owned[p]
		after, err := readRevisionFile(r.scratch, p)
		if err != nil {
			return err
		}
		if !after.present || string(after.data) != writes[p] {
			return refineStale()
		}
		if !before.equal(after) {
			delta = append(delta, revisionChange{path: p, before: before, after: after})
		}
	}
	if !r.scratchD.Current(r.s, r.slug, ready) {
		return refineStale()
	}
	if len(delta) == 0 {
		return interrupted(ctx, r.s)
	}
	records, published, err := r.stageRevisionRecords(ready)
	if err != nil {
		return err
	}
	checkout, err := project.Checkout(r.root)
	if err != nil {
		return err
	}
	// Revoke approval before any contract write. A Build taking the lock after
	// process loss cannot use a partially published package as approved.
	approvalPath := revisionApprovalPath(r.slug)
	approval, err := readRevisionFile(r.root, approvalPath)
	if err != nil {
		return err
	}
	changes := append([]revisionChange{{path: approvalPath, before: approval}}, delta...)
	changes = append(changes, records...)
	tx := revisionJournal{Version: 1, Checkout: checkout.ID, Slug: r.slug, Evidence: filepath.Base(r.evidence)}
	for _, change := range changes {
		if err := stageRevisionChange(r.evidence, change); err != nil {
			return err
		}
		tx.Changes = append(tx.Changes, journalChange{change.path, fingerprint(change.before), fingerprint(change.after)})
	}
	if err := r.freeze(); err != nil {
		return err
	}
	if err := checkRevisionBuildCustody(r.root, r.slug, r.s.Env); err != nil {
		return err
	}
	for _, change := range changes {
		if !r.revisionFileMatches(change.path, change.before) {
			return refineStale()
		}
	}
	if err := interrupted(ctx, r.s); err != nil {
		return err
	}
	pending := filepath.Join(r.root, revisionJournalPath(r.slug))
	if err := writeRevisionJournal(pending, &tx, nil); err != nil {
		return err
	}
	defer func() {
		if err != nil {
			err = errors.Join(err, recoverRevision(r.root, r.slug))
		}
	}()
	for _, change := range changes {
		if err := interrupted(ctx, r.s); err != nil {
			return err
		}
		if err := installRevisionFile(r.root, r.evidence, change); err != nil {
			return err
		}
	}
	if err := checkRevisionQuestions(r.root, r.slug); err != nil {
		return err
	}
	if err := r.confirmPublished(ctx, ready, published); err != nil {
		return err
	}
	tx.Committed = true
	if err := writeRevisionJournal(pending, &tx, func() error { return interrupted(ctx, r.s) }); err != nil {
		return err
	}
	_ = os.Remove(pending)
	for _, change := range delta {
		r.revision.published = append(r.revision.published, change.path)
	}
	slices.Sort(r.revision.published)
	return nil
}

func stageRevisionChange(evidence string, change revisionChange) error {
	for _, row := range []struct {
		dir  string
		file revisionFile
	}{{"rollback", change.before}, {"publish", change.after}} {
		if !row.file.present {
			continue
		}
		dest := filepath.Join(evidence, row.dir, change.path)
		if err := os.MkdirAll(filepath.Dir(dest), 0o700); err != nil {
			return err
		}
		if err := writeRevisionAtomic(filepath.Dir(dest), dest, row.file, false, nil); err != nil {
			return err
		}
	}
	return nil
}

func installRevisionFile(root, evidence string, change revisionChange) error {
	current, err := readRevisionFile(root, change.path)
	if err != nil {
		return err
	}
	if !current.equal(change.before) {
		return refineStale()
	}
	if current.equal(change.after) {
		return nil
	}
	dest := filepath.Join(root, change.path)
	if !change.after.present {
		return os.Remove(dest)
	}
	if err := makeRevisionDirs(filepath.Dir(dest)); err != nil {
		return err
	}
	return writeRevisionAtomic(evidence, dest, change.after, !current.present, func() error {
		file, err := readRevisionFile(root, change.path)
		if err != nil {
			return err
		}
		if !file.equal(change.before) {
			return refineStale()
		}
		return nil
	})
}

// Write the image privately before switching the destination entry atomically. Revision
// temps stay in evidence even after a killed process. New entries never replace an occupant.
func writeRevisionAtomic(dir, dest string, file revisionFile, create bool, recheck func() error) error {
	f, err := os.CreateTemp(dir, "."+filepath.Base(dest)+".tmp-")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(file.data); err == nil {
		err = f.Chmod(file.mode)
	}
	if err == nil {
		err = durable.Sync(f)
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	if recheck != nil {
		if err := recheck(); err != nil {
			return err
		}
	}
	if create {
		return os.Link(f.Name(), dest)
	}
	return os.Rename(f.Name(), dest)
}

func (r *refine) revisionFileMatches(path string, want revisionFile) bool {
	f, err := readRevisionFile(r.root, path)
	return err == nil && f.equal(want)
}

func (r *refine) revisionRecords() (map[string]revisionFile, error) {
	records := map[string]revisionFile{}
	for _, path := range []string{
		".kogen/local/readiness/" + r.slug + ".json",
		".kogen/local/packages/" + r.slug + ".json",
		".kogen/local/shaping/" + r.slug + "/passed.json",
	} {
		f, err := readRevisionFile(r.root, path)
		if err != nil {
			return nil, err
		}
		records[path] = f
	}
	return records, nil
}

func makeRevisionDirs(dir string) error {
	fi, err := os.Lstat(dir)
	if err == nil {
		if !fi.IsDir() {
			return fmt.Errorf("unsafe revision directory %s", dir)
		}
		return nil
	}
	if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if err := makeRevisionDirs(filepath.Dir(dir)); err != nil {
		return err
	}
	return os.Mkdir(dir, 0o755)
}
