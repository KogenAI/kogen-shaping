package shape

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/KogenAI/kogen-coordinator/project"
	"github.com/KogenAI/kogen-loop/sys"
)

// A checkpoint binds the application's exact question boundary to the checkout
// which produced it. Provider routing is a digest, with no credentials or URL stored.
type questionCheckpoint struct {
	Version  int
	Slug     string
	Round    int
	Checkout string
	Origin   project.SourceOrigin
	Package  string
	Route    string
	Digest   string
	Memory   questionMemory
	// EvidenceManifest and EvidenceManifestSHA256 bind the staged evidence manifest the
	// questions were shaped with (empty when none was bound).
	EvidenceManifest       string `json:",omitempty"`
	EvidenceManifestSHA256 string `json:",omitempty"`
}

type questionMemory struct {
	Proposed              map[string]string
	DeclaredSteps         []string
	Decisions             []recordedDecision
	Inspected, RanCommand bool
	WindowReads           map[string]string
	Documentation         []map[string]any
	WindowDir             string
	WindowHistory         []windowRef
	WindowObservations    []any
	ProbeOutputs          map[string]questionProbe
}

type questionProbe struct {
	Path, Hash string
	Bytes      int
}

func questionCustody(reason, detail string) error {
	return sys.Fail("shape", "question_custody_"+reason,
		detail+". Restore a valid saved question checkpoint and its original checkout and model settings before continuing.", 1)
}

func questionRoute(s *sys.Session, role project.Role) string {
	if !role.External() {
		role.Executor = project.ExecutorNative
	}
	route, _ := json.Marshal(struct {
		Role             project.Role
		ProviderOverride string
	}{role, s.Getenv("KOGEN_PROVIDER_URL")})
	return ContentHash(route)
}

func (st *state) checkpointDigest() (string, error) {
	data := st.toMap()
	binding := *st.Checkpoint
	binding.Digest = ""
	data["checkpoint"] = binding
	raw, err := json.Marshal(data)
	if err != nil {
		return "", err
	}
	return ContentHash(raw), nil
}

func (sh *shaping) captureQuestionCheckpoint(st *state) error {
	checkout, err := project.Checkout(sh.root)
	if err != nil {
		return err
	}
	origin, err := project.CaptureOrigin(sh.root, sh.cfg)
	if err != nil {
		return err
	}
	hash, err := currentPackageHash(sh.root, sh.slug, sh.cfg)
	if err != nil {
		return err
	}
	memory := questionMemory{
		Proposed: sh.proposed, DeclaredSteps: sh.declaredSteps, Decisions: sh.ledger.Decisions,
		Inspected: sh.inspected, RanCommand: sh.ranCommand,
		Documentation: sh.docs, WindowDir: sh.window.dir, WindowHistory: sh.window.history,
		WindowObservations: sh.window.observations, WindowReads: sh.window.reads.seen,
		ProbeOutputs: make(map[string]questionProbe, len(sh.probeOutputs)),
	}
	for id, x := range sh.probeOutputs {
		memory.ProbeOutputs[id] = questionProbe{x.path, x.hash, x.bytes}
	}
	st.Checkpoint = &questionCheckpoint{Version: 1, Slug: sh.slug, Round: len(st.Rounds),
		Checkout: checkout.ID, Origin: origin, Package: hash, Route: questionRoute(sh.s, sh.role), Memory: memory}
	if sh.evidence != nil {
		st.Checkpoint.EvidenceManifest = sh.evidence.relPath
		st.Checkpoint.EvidenceManifestSHA256 = sh.evidence.sha256
	}
	return nil
}

// checkEvidence refuses a continuation whose attachment is not the one the questions were
// saved with: a missing or changed attachment must not silently become new evidence.
func (b *questionCheckpoint) checkEvidence(a *evidenceAttachment) error {
	manifest, digest := "", ""
	if a != nil {
		manifest, digest = a.relPath, a.sha256
	}
	if b.EvidenceManifest == manifest && b.EvidenceManifestSHA256 == digest {
		return nil
	}
	detail := "the saved question checkpoint binds a different evidence attachment; continue with the same --evidence-manifest and --evidence-manifest-sha256 the questions were saved with"
	if b.EvidenceManifest != "" {
		detail = "the saved questions were shaped with the evidence manifest " + b.EvidenceManifest + "; " + detail
	} else {
		detail = "the saved questions were shaped without an evidence manifest; a new attachment cannot become new evidence on this continuation. Rerun without --evidence-manifest and --evidence-manifest-sha256, or start a new Intent slug"
	}
	return sys.Fail("shape", "evidence_attachment_changed", detail, 1)
}

func (st *state) validateQuestionCheckpoint(s *sys.Session, root, slug string, cfg *project.Config) error {
	b := st.Checkpoint
	if b == nil || b.Version != 1 || b.Slug != slug || b.Round != len(st.Rounds) || b.Round == 0 || strings.TrimSpace(st.Request) == "" {
		return questionCustody("invalid", "the saved question checkpoint is missing its binding or belongs to another round or Intent")
	}
	digest, err := st.checkpointDigest()
	if err != nil || digest != b.Digest || len(questionsOf(st.Rounds[b.Round-1])) == 0 {
		return questionCustody("invalid", "the saved question checkpoint is incomplete or changed")
	}
	role := cfg.Models["shape"]
	if b.Route != questionRoute(s, role) {
		return questionCustody("route_changed", "the configured Shape model route changed since the questions were saved")
	}
	checkout, err := project.Checkout(root)
	if err != nil {
		return err
	}
	origin, err := project.CaptureOrigin(root, cfg)
	if err != nil {
		return questionCustody("checkout_changed", "the checkout identity or saved project version cannot be verified")
	}
	hash, err := currentPackageHash(root, slug, cfg)
	if err != nil {
		return err
	}
	if b.Checkout != checkout.ID || b.Origin != origin || b.Package != hash {
		return questionCustody("checkout_changed", "the checkout or Intent package changed since the questions were saved")
	}
	if role.External() {
		return sys.Fail("shape", "question_custody_external_unresumable",
			fmt.Sprintf("the %s Shape executor cannot reopen the saved conversation across invocations. Keep this checkpoint and use a new Intent slug if you need to start a fresh conversation.", role.Executor), 1)
	}
	if len(st.Transcript) == 0 {
		return questionCustody("missing", "pending questions have no saved transcript")
	}
	base := filepath.Join(root, ".kogen/local/shaping", slug)
	if err := b.Memory.checkReferences(root, base); err != nil {
		return err
	}
	return nil
}

func (m questionMemory) checkReferences(root, base string) error {
	if len(m.WindowHistory) > 0 {
		if filepath.Dir(m.WindowDir) != filepath.Join(base, "working-context") {
			return questionCustody("invalid", "the saved working-context folder is outside the checkpoint")
		}
		w := &window{owner: "shape", dir: m.WindowDir, history: m.WindowHistory}
		if err := w.validate(root); err != nil {
			return questionCustody("invalid", "the saved working-context archives are missing or changed")
		}
	}
	for _, x := range m.ProbeOutputs {
		if filepath.Dir(x.Path) != filepath.Join(base, "probe-outputs") {
			return questionCustody("invalid", "a saved probe output is outside the checkpoint")
		}
		data, ok := custodyBytes(base, filepath.Join("probe-outputs", filepath.Base(x.Path)))
		if !ok || len(data) != x.Bytes || ContentHash(data) != x.Hash {
			return questionCustody("invalid", "a saved probe output is missing or changed")
		}
	}
	return nil
}

func (m questionMemory) restore(sh *shaping) {
	for path, content := range m.Proposed {
		sh.proposed[path] = content
	}
	sh.declaredSteps = m.DeclaredSteps
	sh.ledger.Decisions = slices.Clone(m.Decisions)
	sh.inspected, sh.ranCommand = m.Inspected, m.RanCommand
	// Replayed tool results are earlier-round evidence. Fresh reads and probes
	// are recorded only by the tools in this round. The ledger carries receipts.
	sh.docs = m.Documentation
	sh.probeOutputs = make(map[string]capturedProbeOutput, len(m.ProbeOutputs))
	for id, x := range m.ProbeOutputs {
		sh.probeOutputs[id] = capturedProbeOutput{x.Path, x.Hash, x.Bytes}
	}
}

func (m questionMemory) restoreWindow(w *window) {
	if len(m.WindowHistory) > 0 {
		w.dir, w.history = m.WindowDir, m.WindowHistory
	}
	w.documentation, w.observations, w.reads.seen = m.Documentation, m.WindowObservations, m.WindowReads
}
