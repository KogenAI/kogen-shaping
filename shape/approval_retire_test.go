package shape

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/KogenAI/kogen-coordinator/project"
)

const retireApprovalPath = ".kogen/local/approvals/is-even.json"

func (f *shpFx) packageHash() string {
	f.t.Helper()
	cfg, err := project.LoadConfig(f.Root)
	if err != nil {
		f.t.Fatal(err)
	}
	paths, err := project.Baseline(f.Root, shpSlug, cfg)
	if err != nil {
		f.t.Fatal(err)
	}
	return project.Hash(f.Root, paths)
}

func (f *shpFx) approveAs(hash string) (int, error) {
	f.t.Helper()
	f.newSession()
	return Approve(context.Background(), f.S, ApproveInput{Project: f.Root, Slug: shpSlug, Hash: hash, By: "Fixture", Tools: fixtureTools(f.S)})
}

func (f *shpFx) approvalField(name string) any {
	f.t.Helper()
	var m map[string]any
	if err := json.Unmarshal([]byte(f.read(retireApprovalPath)), &m); err != nil {
		f.t.Fatal(err)
	}
	return m[name]
}

// A fresh Shape from a request on a new base (the second remedy of changed_since_approval)
// retires the approval of the older package into the approval history, so the next approve
// is a first approval on the current base instead of the same refusal again.
func TestFreshShapeRetiresAStaleApprovalOfAnOlderBase(t *testing.T) {
	parallel(t)
	f := newShpFx(t, shpSubmit("c1", shpFiles()), shpAck("c2"))
	if exit, err := f.shape("Add calc.is_even(n). Non-integers raise TypeError."); err != nil || exit != 0 {
		t.Fatalf("first shape: %d %v\n%s", exit, err, f.Stderr)
	}
	staleSHA := f.packageHash()
	if exit, err := f.approveAs(staleSHA); err != nil || exit != 0 {
		t.Fatalf("first approval: %d %v\n%s", exit, err, f.Stdout)
	}
	marker := f.read(retireApprovalPath)
	oldBase := f.head()
	f.git("commit", "--allow-empty", "-qm", "new base")
	// The lane's checkout cleanup takes the untracked package away; the ignored marker stays.
	if err := os.RemoveAll(filepath.Join(f.Root, project.IntentDir(shpSlug))); err != nil {
		t.Fatal(err)
	}
	f.Prov.mu.Lock()
	f.Prov.seq = append(f.Prov.seq,
		shpSubmit("fresh", shpFilesWithDecisions("- Non-integers raise TypeError. (source: request)", "- Zero is even. (source: request)")),
		shpAck("fresh-ack"))
	f.Prov.mu.Unlock()
	f.newSession()
	if exit, err := f.shape("Add calc.is_even(n). Non-integers raise TypeError. Zero is even."); err != nil || exit != 0 {
		t.Fatalf("fresh shape: %d %v\n%s", exit, err, f.Stderr)
	}
	sha := f.packageHash()
	if sha == staleSHA {
		t.Fatal("the fresh package must differ from the approved one")
	}
	if f.exists(retireApprovalPath) {
		t.Fatal("the stale approval of the older package is still in place")
	}
	archive := filepath.Join(f.Root, ".kogen/local/approvals/history/is-even", ContentHash([]byte(marker))+".json")
	shpContains(t, "shape output", f.Stdout.String(), "Retained stale approval: "+archive+"\n")
	shpEq(t, "retained marker", f.read(strings.TrimPrefix(archive, f.Root+"/")), marker)
	if fi, err := os.Stat(archive); err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("archive: %v, %v", fi, err)
	}

	if exit, err := f.approveAs(""); err != nil || exit != 5 || strings.Contains(f.Stdout.String(), "Stale approval: ") {
		t.Fatalf("card: %d %v\n%s", exit, err, f.Stdout)
	}
	if exit, err := f.approveAs(sha); err != nil || exit != 0 {
		t.Fatalf("approval after the fresh shape: %d %v\n%s", exit, err, f.Stdout)
	}
	shpContains(t, "approval", f.Stdout.String(), "approved is-even "+sha[:8])
	if strings.Contains(f.Stdout.String(), "Retained stale approval: ") {
		t.Fatalf("a first approval retains nothing:\n%s", f.Stdout)
	}
	shpEq(t, "approved hash", f.approvalField("sha256"), any(sha))
	shpEq(t, "approved base", f.approvalField("base"), any(f.head()))
	if f.head() == oldBase {
		t.Fatal("the base must have moved")
	}
}

// Without an earlier approval a fresh Shape writes no approval and no approval history.
func TestFreshShapeWithoutApprovalWritesNoApprovalHistory(t *testing.T) {
	parallel(t)
	f := newShpFx(t, shpSubmit("c1", shpFiles()), shpAck("c2"))
	if exit, err := f.shape("Add calc.is_even(n). Non-integers raise TypeError."); err != nil || exit != 0 {
		t.Fatalf("shape: %d %v\n%s", exit, err, f.Stderr)
	}
	if f.exists(".kogen/local/approvals") || strings.Contains(f.Stdout.String(), "Retained stale approval: ") {
		t.Fatalf("no approval existed, so nothing is retained:\n%s", f.Stdout)
	}
	if exit, err := f.approveAs(f.packageHash()); err != nil || exit != 0 {
		t.Fatalf("first approval: %d %v\n%s", exit, err, f.Stdout)
	}
}

// --revise keeps its own approval handling: the earlier approval is revoked into the
// revision's rollback evidence, never into the approval history of a fresh Shape.
func TestReviseLeavesTheFreshShapeApprovalHistoryAlone(t *testing.T) {
	parallel(t)
	f := newRefFx(t, refOpts{approved: true}, refSubmit("c1", refIntentPath, refTitled))
	if exit, err := f.refine(f.hash0); err != nil || exit != 0 {
		t.Fatalf("exit %d, err %v\n%s", exit, err, f.Stderr)
	}
	if f.exists(".kogen/local/approvals/is-even.json") || f.exists(".kogen/local/approvals/history") ||
		strings.Contains(f.Stdout.String(), "Retained stale approval: ") {
		t.Fatalf("revise must not use the fresh Shape retirement:\n%s", f.Stdout)
	}
	archived := f.read(strings.TrimPrefix(f.evidence(), f.Root+"/") + "/rollback/" + revisionApprovalPath(shpSlug))
	refText(t, "archived approval", archived, f.approval)
}
