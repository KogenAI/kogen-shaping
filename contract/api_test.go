package contract

import (
	"context"
	"strings"
	"testing"

	"github.com/KogenAI/kogen-coordinator/project"
	"github.com/KogenAI/kogen-executor/executor"
	"github.com/KogenAI/kogen-loop/provider"
	"github.com/KogenAI/kogen-loop/sys"
	"github.com/KogenAI/kogen-shaping/shape"
	"github.com/KogenAI/kogen-verification/verify"
)

// The entry points kogen calls, with their types written out: a changed signature fails to
// compile.
var (
	_ func(context.Context, *sys.Session, shape.ShapeInput) (int, error)     = shape.Shape
	_ func(context.Context, *sys.Session, shape.ApproveInput) (int, error)   = shape.Approve
	_ func(context.Context, *sys.Session, shape.PreflightInput) (int, error) = shape.Preflight
)

// kogen's External is its optional external executor: the two types are assignable to each other.
var (
	_ func(project.Role) (executor.Executor, error) = shape.External(nil)
	_ shape.External                                = func(project.Role) (executor.Executor, error) { return nil, nil }
)

// inputs sets every field kogen sets, each from a variable of the field's type: a changed name or
// type fails to compile.
func inputs(
	projectDir, slug, request, requestPath, installRoot, hash, by, evidenceManifest, evidenceSHA string,
	tools verify.Tools, client *provider.Client, external shape.External, jsonMode bool, checkout any,
) (shape.ShapeInput, shape.ApproveInput, shape.PreflightInput) {
	return shape.ShapeInput{Project: projectDir, Slug: slug, Revise: hash, Request: request, RequestPath: requestPath, Tools: tools, InstallRoot: installRoot, Client: client, External: external,
			EvidenceManifest: evidenceManifest, EvidenceManifestSHA256: evidenceSHA},
		shape.ApproveInput{Project: projectDir, Slug: slug, Hash: hash, By: by, Tools: tools},
		shape.PreflightInput{Project: projectDir, Slug: slug, JSON: jsonMode, Checkout: checkout}
}

// TestInputFieldsKeepTheirMeaning holds that the fields kogen sets arrive as given.
func TestInputFieldsKeepTheirMeaning(t *testing.T) {
	t.Parallel()
	client := &provider.Client{}
	var tools verify.Tools
	checkout := map[string]any{"id": "x"}
	sh, ap, pf := inputs("p", "s", "r", "/rp", "/ir", "h", "b", ".kogen/local/evidence/manifest.json", strings.Repeat("a", 64), tools, client, nil, true, checkout)
	if sh.Project != "p" || sh.Slug != "s" || sh.Revise != "h" || sh.Request != "r" || sh.RequestPath != "/rp" || sh.InstallRoot != "/ir" || sh.Client != client || sh.External != nil ||
		sh.EvidenceManifest != ".kogen/local/evidence/manifest.json" || sh.EvidenceManifestSHA256 != strings.Repeat("a", 64) {
		t.Fatalf("ShapeInput %+v", sh)
	}
	if ap.Project != "p" || ap.Slug != "s" || ap.Hash != "h" || ap.By != "b" {
		t.Fatalf("ApproveInput %+v", ap)
	}
	if pf.Project != "p" || pf.Slug != "s" || !pf.JSON || pf.Checkout == nil {
		t.Fatalf("PreflightInput %+v", pf)
	}
}

// Existing callers omit RequestRevision. A component caller may bind a correction revision
// without changing the correction sent by the Revise route.
func TestOptionalRequestRevision(t *testing.T) {
	t.Parallel()
	f, hash := refineDraft(t, refinement("c1", intentPath, intentMD))
	in := shapeInput(f)
	if in.RequestRevision != "" {
		t.Fatalf("default request revision = %q", in.RequestRevision)
	}
	in.Revise = hash
	in.Request = "Clarify only the existing draft; preserve its executable contract."
	in.RequestRevision = "issue:correction-3"
	if exit, err := shape.Shape(context.Background(), f.S, in); exit != 0 || err != nil {
		t.Fatalf("Revise: exit %d, err %v", exit, err)
	}
	var manifests []map[string]any
	for _, e := range f.refineEvents() {
		if e["event"] == "context_inputs" {
			manifests = append(manifests, e["input_manifest"].(map[string]any))
		}
	}
	if len(manifests) != 1 {
		t.Fatalf("Revise receipts: %v", manifests)
	}
	request := manifests[0]["request"].(map[string]any)
	if request["revision"] != in.RequestRevision || request["sha256"] != shape.ContentHash([]byte(in.Request)) {
		t.Fatalf("correction receipt: %v", request)
	}
}
