package shape

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/KogenAI/kogen-coordinator/durable"
	"github.com/KogenAI/kogen-coordinator/project"
	"github.com/KogenAI/kogen-loop/sys"
)

func TestShapeRevisionNoOpKeepsExactApproval(t *testing.T) {
	f := newRefFx(t, refOpts{approved: true, source: true}, refSubmit("same", refFeaturePath, shpFeature))
	before, source, index := f.pkg(), receiptOf(f), f.index()
	f.newSession()
	exit, err := Shape(context.Background(), f.S, ShapeInput{
		Project: f.Root, Slug: shpSlug, Revise: f.hash0, Request: "Keep the existing package.",
		Tools: fixtureTools(f.S), Client: f.Client,
	})
	if exit != 0 || err != nil {
		t.Fatalf("revision: exit %d, err %v", exit, err)
	}
	refEqual(t, "package", f.pkg(), before)
	refText(t, "source", receiptOf(f), source)
	refText(t, "index", f.index(), index)
	refText(t, "approval", f.read(".kogen/local/approvals/is-even.json"), f.approval)
}

func TestShapeRevisionInterruptDuringPublicationRestoresTopologyAndRecords(t *testing.T) {
	if !isolatedTmp(t) {
		return
	}
	const replacement = "features/steps/is-even__replacement.js"
	f := newRefFx(t, refOpts{approved: true, source: true}, revisionRenameStep(replacement))
	before, source, index := f.pkg(), receiptOf(f), f.index()
	const readiness = ".kogen/local/readiness/is-even.json"
	const facts = ".kogen/local/packages/is-even.json"
	const pass = ".kogen/local/shaping/is-even/passed.json"
	cfg, err := project.LoadConfig(f.Root)
	if err != nil {
		t.Fatal(err)
	}
	if err := recordShapePass(f.Root, shpSlug, cfg, nil); err != nil {
		t.Fatal(err)
	}
	ready, packageFacts := f.read(readiness), f.read(facts)
	passed := f.read(pass)

	f.newSession()
	sawApplied := false
	durable.ObserveSyncInTests(func(file *os.File) {
		if strings.HasPrefix(filepath.Base(file.Name()), ".is-even.json.tmp-") &&
			f.exists(replacement) && !f.exists(refStepPath) {
			sawApplied = true
			f.S.Interrupt("SIGINT")
		}
	})
	defer durable.ObserveSyncInTests(nil)
	exit, err := Shape(context.Background(), f.S, ShapeInput{
		Project: f.Root, Slug: shpSlug, Revise: f.hash0, Request: "Rename the step module.",
		Tools: fixtureTools(f.S), Client: f.Client,
	})
	if exit != 130 || !sawApplied {
		t.Fatalf("revision: exit %d, err %v, topology applied before interrupt: %v", exit, err, sawApplied)
	}
	if f.exists(replacement) {
		t.Fatal("new module survived rollback")
	}
	refEqual(t, "package", f.pkg(), before)
	refText(t, "source", receiptOf(f), source)
	refText(t, "index", f.index(), index)
	refText(t, "approval", f.read(".kogen/local/approvals/is-even.json"), f.approval)
	refText(t, "readiness", f.read(readiness), ready)
	refText(t, "package facts", f.read(facts), packageFacts)
	refText(t, "Shape pass", f.read(pass), passed)
}

func revisionRenameStep(replacement string) shpStep {
	return shpAnswer(shpCall("replace", SubmitRefinementTool, map[string]any{
		"files": []any{
			map[string]any{"path": refIntentPath, "content": strings.ReplaceAll(shpScopedIntentMD, refStepPath, replacement)},
			map[string]any{"path": replacement, "content": shpSteps},
		},
		"remove": []any{refStepPath},
	}))
}

func TestShapeRevisionRecoversPendingPublicationAfterProcessLoss(t *testing.T) {
	const workerRoot = "KOGEN_TEST_REVISION_CRASH_ROOT"
	const workerHash = "KOGEN_TEST_REVISION_CRASH_HASH"
	const stopped = 73
	if root := os.Getenv(workerRoot); root != "" {
		writes := 0
		durable.ObserveSyncInTests(func(file *os.File) {
			if strings.HasPrefix(filepath.Base(file.Name()), ".pending-is-even.json.tmp-") {
				writes++
				if writes == 2 {
					// All writes are visible, but the pending record still governs them.
					os.Exit(stopped)
				}
			}
		})
		s := sys.New()
		code, err := Shape(context.Background(), s, ShapeInput{
			Project: root, Slug: shpSlug, Revise: os.Getenv(workerHash), Request: "Rename the step module.",
			Tools: fixtureTools(s),
		})
		t.Fatalf("writer reached exit %d (%v) without stopping at the commit boundary", code, err)
	}
	const replacement = "features/steps/is-even__replacement.js"
	f := newRefFx(t, refOpts{approved: true, source: true}, revisionRenameStep(replacement))
	cfg, err := project.LoadConfig(f.Root)
	if err != nil {
		t.Fatal(err)
	}
	if err := recordShapePass(f.Root, shpSlug, cfg, nil); err != nil {
		t.Fatal(err)
	}
	const otherCheckpoint = ".kogen/local/shaping/neighbour/state.json"
	f.write(otherCheckpoint, "unrelated checkpoint\n")
	records := []string{
		revisionApprovalPath(shpSlug), ".kogen/local/readiness/is-even.json",
		".kogen/local/packages/is-even.json", ".kogen/local/shaping/is-even/passed.json",
		".kogen/local/provenance/is-even/current.json", otherCheckpoint,
	}
	before := f.pkg()
	oldRecords := map[string]string{}
	for _, p := range records {
		oldRecords[p] = f.read(p)
	}
	head, index := f.Repo.Head(), f.index()
	oldSource, err := project.BindSource(f.Root, shpSlug)
	if err != nil || oldSource == nil {
		t.Fatalf("old source: %v, %v", oldSource, err)
	}

	cmd := exec.Command(os.Args[0], "-test.run=^"+t.Name()+"$")
	cmd.Env = append(f.Env, workerRoot+"="+f.Root, workerHash+"="+f.hash0)
	if out, err := cmd.CombinedOutput(); err == nil || cmd.ProcessState.ExitCode() != stopped {
		t.Fatalf("crash writer: %v\n%s", err, out)
	}
	journal := revisionJournalPath(shpSlug)
	if !f.exists(journal) || !f.exists(replacement) || f.exists(refStepPath) || f.exists(records[0]) {
		t.Fatal("writer must leave an uncommitted revision without an approval marker")
	}
	newContent := f.read(replacement)
	newReceipt := receiptOf(f)
	f.write(replacement, "// externally changed\n")
	f.newSession()
	code, err := Approve(context.Background(), f.S, ApproveInput{Project: f.Root, Slug: shpSlug, Tools: fixtureTools(f.S)})
	if code != 1 || err == nil || !strings.Contains(err.Error(), "changed outside the transaction") {
		t.Fatalf("approval during conflicted recovery: %d, %v", code, err)
	}
	refText(t, "external file", f.read(replacement), "// externally changed\n")
	refText(t, "pending receipt", receiptOf(f), newReceipt)
	if !f.exists(journal) || f.exists(records[0]) {
		t.Fatal("a recovery conflict must keep approval unavailable")
	}
	f.write(replacement, newContent)

	calls := len(f.Prov.requests())
	code, err = f.shape("The package already exists.")
	if code != 5 || err == nil || !strings.Contains(err.Error(), "already shaped") {
		t.Fatalf("Shape after recovery: %d, %v", code, err)
	}
	if len(f.Prov.requests()) != calls || f.exists(journal) || f.exists(replacement) {
		t.Fatal("recovery must finish without inference or a leftover addition")
	}
	if _, err := os.Lstat(oldSource.Archived().Path); !os.IsNotExist(err) {
		t.Fatalf("uncommitted receipt archive survived: %v", err)
	}
	refEqual(t, "recovered package", f.pkg(), before)
	for _, p := range records {
		refText(t, p, f.read(p), oldRecords[p])
	}
	refText(t, "HEAD", f.Repo.Head(), head)
	refText(t, "index", f.index(), index)
}
