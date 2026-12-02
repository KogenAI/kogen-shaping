package shape

import (
	"context"
	"reflect"
	"strings"
	"testing"
	"time"
)

func cacheKeys(reqs []map[string]any) []string {
	var keys []string
	for _, r := range reqs {
		k, _ := r["prompt_cache_key"].(string)
		keys = append(keys, k)
	}
	return keys
}

func TestAShapeConversationKeepsOneCacheIdentityForEveryRequest(t *testing.T) {
	parallel(t)
	f := newShpFx(t,
		shpAnswer(shpCall("c1", "submit", shpFiles())), // refused (uninspected): a second request follows
		shpSubmit("c2", shpFiles()),
		shpAck("c3"))
	if exit, err := f.shape("Add calc.is_even(n)."); err != nil || exit != 0 {
		t.Fatalf("exit %d, err %v\n%s", exit, err, f.Stderr)
	}
	keys := cacheKeys(f.Prov.requests())
	if len(keys) != 3 || keys[0] == "" || len(keys[0]) > 64 || keys[0] != keys[1] || keys[1] != keys[2] {
		t.Fatalf("cache keys %q", keys)
	}
	events := shpNamed(f.events(), "cache_identity")
	var decisions, literals []any
	var others []map[string]any
	for _, e := range events {
		if e["owner"] == "decision-check" {
			decisions = append(decisions, e["id"])
		} else if e["owner"] == "literal-check" {
			literals = append(literals, e["id"])
		} else {
			others = append(others, e)
		}
	}
	events = others
	if len(events) != 2 || events[0]["owner"] != "shape" || events[0]["id"] != keys[0] || events[1]["owner"] != "contract-review" || events[1]["id"] == keys[0] {
		t.Fatalf("saved identities %v, wire key %q", events, keys[0])
	}
	if checks := cacheKeys(f.Prov.contractRequests()); len(checks) != 1 || checks[0] != events[1]["id"] {
		t.Fatalf("the contract review wire key %q, saved %v", checks, events[1])
	}
	if checks := cacheKeys(f.Prov.decisionRequests()); len(checks) != 1 || len(decisions) != 1 || checks[0] != decisions[0] || checks[0] == keys[0] {
		t.Fatalf("the decision check wire keys %q, saved %v", checks, decisions)
	}
	if checks := cacheKeys(f.Prov.literalRequests()); len(checks) != 1 || len(literals) != 1 || checks[0] != literals[0] || checks[0] == keys[0] || checks[0] == decisions[0] {
		t.Fatalf("the literal check wire keys %q, saved %v", checks, literals)
	}
	receipts := shpNamed(f.events(), "context_inputs")
	if len(receipts) != 1 || receipts[0]["invocation_id"] != keys[0] {
		t.Fatalf("receipts for main requests and checks: %v", receipts)
	}
	// A second invocation is another conversation.
	g := newShpFx(t, shpSubmit("c1", shpFiles()), shpAck("c2"))
	if _, err := g.shape("Add calc.is_even(n)."); err != nil {
		t.Fatal(err)
	}
	if other := cacheKeys(g.Prov.requests())[0]; other == keys[0] {
		t.Fatalf("two conversations share the identity %q", other)
	}
}

func TestAShapeConversationKeepsItsIdentityAcrossAWorkingWindowReset(t *testing.T) {
	parallel(t)
	f := newShpFx(t, readPadding(40)...)
	seedPadding(f)
	f.Prov.mu.Lock()
	f.Prov.seq = append(f.Prov.seq, shpSubmit("c1", shpFiles()), shpAck("c2"))
	f.Prov.mu.Unlock()
	if exit, err := f.shape("Add calc.is_even(n)."); err != nil || exit != 0 {
		t.Fatalf("exit %d, err %v\n%s", exit, err, f.Stderr)
	}
	if len(shpNamed(f.events(), "working_context_reset")) == 0 {
		t.Fatal("the conversation never reset its window")
	}
	keys := cacheKeys(f.Prov.requests())
	for _, k := range keys {
		if k == "" || k != keys[0] {
			t.Fatalf("keys %q", keys)
		}
	}
}

func TestARefinementKeepsOneCacheIdentityOfItsOwn(t *testing.T) {
	parallel(t)
	f := newRefFx(t, refOpts{},
		refProbe("c1", "true"),
		refSubmit("c2", refIntentPath, refTitled))
	if exit, err := f.refine(f.hash0); err != nil || exit != 0 {
		t.Fatalf("exit %d, err %v\n%s", exit, err, f.Stderr)
	}
	keys := cacheKeys(f.Prov.requests())
	if len(keys) != 2 || keys[0] == "" || keys[0] != keys[1] || strings.TrimSpace(keys[0]) != keys[0] {
		t.Fatalf("keys %q", keys)
	}
	events := 0
	for _, e := range f.evidenceEvents() {
		if e["event"] == "cache_identity" && e["owner"] != "contract-review" {
			events++
			if e["owner"] != "refine" || e["id"] != keys[0] {
				t.Fatalf("saved identity %v, wire key %q", e, keys[0])
			}
		}
	}
	if events != 1 {
		t.Fatalf("%d saved identities", events)
	}
}

func TestShapeContinuationReceiptsBindTheReplayedPrefix(t *testing.T) {
	parallel(t)
	f := newShpFx(t,
		shpSubmit("q1", map[string]any{"questions": []any{shpQuestion("What should is_even do with a non-integer?", "raise TypeError", "return False")}}), shpUI(1),
		shpSubmit("c1", shpFilesWithDecisions("- Non-integers raise TypeError. (source: answer 1)")),
		shpAck("c2"))
	invoke := func(request, rev string, exit int) {
		t.Helper()
		f.newSession()
		in := ShapeInput{Project: f.Root, Slug: shpSlug, Tools: fixtureTools(f.S), Client: f.Client, Request: request, RequestRevision: rev}
		if n, err := Shape(context.Background(), f.S, in); n != exit || err != nil {
			t.Fatalf("Shape: exit %d, err %v, want exit %d", n, err, exit)
		}
	}
	const original, revision = "Add calc.is_even(n).", "issue:original"
	// An ignored README is read by prompt assembly but is not part of checkout custody.
	f.git("rm", "README.md")
	f.write(".gitignore", ".kogen/local/\n/README.md\n")
	f.git("add", ".gitignore")
	f.git("commit", "-qm", "keep the README local")
	const readme = "# Original local README\n"
	f.write("README.md", readme)
	head := f.head()
	invoke(original, revision, 5)
	f.write("README.md", "# Uncommitted replacement README\n")
	invoke("1: a", "issue:answer", 0)
	wire := shpShaperRequests(f.Prov.requests())
	receipts := shpNamed(f.events(), "context_inputs")
	if len(wire) != 3 || len(receipts) != 2 || receipts[0]["invocation_id"] == receipts[1]["invocation_id"] {
		t.Fatalf("want a new receipt only on initial dispatch per invocation, %d requests, %v receipts", len(wire), receipts)
	}
	for i, receipt := range receipts {
		shpEq(t, "invocation identity", receipt["invocation_id"], wire[i]["prompt_cache_key"])
		first := wire[i]["input"].([]any)[0].(map[string]any)["content"].([]any)[0].(map[string]any)["text"].(string)
		request, _ := strings.CutPrefix(first, "# Request\n\n")
		request, _, _ = strings.Cut(request, "\n\n")
		shpEq(t, "request on the wire", request, original)
		_, body, _ := strings.Cut(first, "# Project instructions (README.md)\n\n")
		body, _, _ = strings.Cut(body, "\n\n# Testing rules")
		shpEq(t, "README on the wire", body, readme)
		manifest := receipt["input_manifest"].(map[string]any)
		want := map[string]any{"revision": revision, "sha256": ContentHash([]byte(request)), "disposition": "selected", "reason": "included"}
		if !reflect.DeepEqual(manifest["request"], want) {
			t.Fatalf("pinned request: got %v, want %v", manifest["request"], want)
		}
		for _, item := range manifest["entries"].([]any) {
			entry := item.(map[string]any)
			if entry["id"] == ContentHash([]byte("repo:README.md")) {
				shpEq(t, "pinned README revision", entry["revision"], any(head))
				shpEq(t, "pinned README digest", entry["sha256"], any(ContentHash([]byte(body))))
				body = ""
				break
			}
		}
		if body != "" {
			t.Fatal("missing pinned README receipt entry")
		}
	}
}

func TestShapeDoesNotRecordInputsWhenProviderStopsBeforeDispatch(t *testing.T) {
	parallel(t)
	f := newShpFx(t)
	f.Client.ResponseBudget = time.Millisecond // refused by provider.Request validation
	exit, err := f.shape("Add calc.is_even(n).")
	shpWantError(t, err, "shape", "provider_failed", "", 4)
	shpEq(t, "exit", exit, 4)
	if !strings.Contains(f.Stdout.String()+f.Stderr.String(), "response budget must be zero") {
		t.Fatalf("provider validation diagnostic missing: %s\n%s", f.Stdout, f.Stderr)
	}
	if wire, receipts := f.Prov.requests(), shpNamed(f.events(), "context_inputs"); len(wire) != 0 || len(receipts) != 0 {
		t.Fatalf("stopped request: %d transport requests and %v receipts", len(wire), receipts)
	}
}
