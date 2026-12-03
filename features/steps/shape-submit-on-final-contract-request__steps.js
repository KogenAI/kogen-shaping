'use strict';
// Steps of SHAPE-SUBMIT-ON-FINAL-CONTRACT-REQUEST. They copy go.mod, go.sum and the shape package
// into a scratch directory, add a Go test file there that drives native Shape's contract review
// through the package's own scripted provider fixture, and run only those tests. The checkout is
// never modified.
const assert = require('assert');
const fs = require('fs');
const os = require('os');
const path = require('path');
const {spawnSync} = require('child_process');
const {Given, When, Then} = require('@cucumber/cucumber');

const P = 'shape-submit-on-final-contract-request: ';

const TEST_SOURCE = String.raw`package shape

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

func finalContractReads(prefix string, n int) shpStep {
	var calls []map[string]any
	for i := 0; i < n; i++ {
		calls = append(calls, shpCall(fmt.Sprintf("%s-%d", prefix, i), "read_file", map[string]any{"path": "README.md"}))
	}
	return shpAnswer(calls...)
}

func finalContractOutputs(req map[string]any) int {
	n := 0
	input, _ := req["input"].([]any)
	for _, it := range input {
		if m, _ := it.(map[string]any); m["type"] == "function_call_output" {
			n++
		}
	}
	return n
}

func TestFinalContractRequestSubmitsVerdict(t *testing.T) {
	parallel(t)
	f := newShpFx(t, shpSubmit("c1", shpFiles()), ccIntentOnly("c2"))
	var steps []shpStep
	for i := 0; i < 7; i++ {
		steps = append(steps, finalContractReads(fmt.Sprintf("r%d", i), 2))
	}
	f.Prov.contract = append(steps, ccReview("final"))
	if exit, err := f.shape("Add calc.is_even(n)."); err != nil || exit != 0 {
		t.Fatalf("exit %d, err %v\n%s", exit, err, f.Stderr)
	}
	reqs := f.Prov.contractRequests()
	if len(reqs) != 8 {
		t.Fatalf("%d contract requests, want 8", len(reqs))
	}
	for i, r := range reqs[:7] {
		names := shpToolNames(r)
		if len(names) != 4 || names[0] != "read_file" || names[3] != SubmitContractReviewTool {
			t.Fatalf("request %d tools %v, want the read-only tools and the submit tool", i+1, names)
		}
	}
	if names := shpToolNames(reqs[7]); len(names) != 1 || names[0] != SubmitContractReviewTool {
		t.Fatalf("final request tools %v, want only %s", names, SubmitContractReviewTool)
	}
	first, _ := json.Marshal(reqs[0]["input"].([]any)[0])
	last, _ := json.Marshal(reqs[7]["input"].([]any)[0])
	if string(first) != string(last) || !strings.HasPrefix(ccInput(reqs[7]), ccInput(reqs[0])) {
		t.Fatalf("the final request does not continue the original conversation:\n%s", ccInput(reqs[7]))
	}
	if n := finalContractOutputs(reqs[7]); n != 14 {
		t.Fatalf("final request carries %d tool outputs, want the 14 earlier reads", n)
	}
	if extra := strings.TrimPrefix(ccInput(reqs[7]), ccInput(reqs[0])); !strings.Contains(extra, SubmitContractReviewTool) {
		t.Fatalf("the final request adds no instruction to call %s: %q", SubmitContractReviewTool, extra)
	}
	reviews := ccReviews(f)
	if len(reviews) != 1 || reviews[0]["result"] != "clean" {
		t.Fatalf("contract_review events %v, want one clean review", reviews)
	}
	shpContains(t, "published", f.Stdout.String(), "Next: kogen intent approve is-even")
}

func TestFinalContractRequestReadLeavesReviewIncomplete(t *testing.T) {
	parallel(t)
	f := newShpFx(t, shpSubmit("c1", shpFiles()), ccIntentOnly("c2"))
	var steps []shpStep
	for i := 0; i < 7; i++ {
		steps = append(steps, finalContractReads(fmt.Sprintf("r%d", i), 4))
	}
	// Executing these five reads would reach the 32 read-only tool call bound after 28 earlier calls.
	f.Prov.contract = append(steps, finalContractReads("final", 5))
	if exit, err := f.shape("Add calc.is_even(n)."); err != nil || exit != 0 {
		t.Fatalf("exit %d, err %v\n%s", exit, err, f.Stderr)
	}
	if n := len(f.Prov.contractRequests()); n != 8 {
		t.Fatalf("%d contract requests, want exactly 8", n)
	}
	reviews := ccReviews(f)
	if len(reviews) != 1 || reviews[0]["result"] != "incomplete" || reviews[0]["confirmed"] != float64(0) {
		t.Fatalf("contract_review events %v, want one incomplete review", reviews)
	}
	if reason, _ := reviews[0]["reason"].(string); !strings.Contains(reason, "the 8 request bound was reached") {
		t.Fatalf("reason %q, want the 8 request bound (a read was executed on the final request if it names the tool call bound)", reason)
	}
	shpContains(t, "progress", f.Stderr.String(), "kogen: contract check incomplete (the 8 request bound was reached")
	shpContains(t, "progress", f.Stderr.String(), "); the candidate goes on")
	if len(ccRefused(f)) != 0 {
		t.Fatal("an incomplete review refused the candidate")
	}
	shpContains(t, "published", f.Stdout.String(), "Next: kogen intent approve is-even")
}

func finalConfirmationRequests(f *shpFx) []map[string]any {
	var out []map[string]any
	for _, r := range f.Prov.contractRequests() {
		if contractKind(r) == SubmitContractConfirmationTool {
			out = append(out, r)
		}
	}
	return out
}

func finalConfirmationFixture(t *testing.T, perRequest int, last shpStep) *shpFx {
	f := newShpFx(t, shpSubmit("c1", shpFiles()), ccIntentOnly("c2"))
	steps := []shpStep{ccReview("r1", ccContradiction())}
	for i := 0; i < 7; i++ {
		steps = append(steps, finalContractReads(fmt.Sprintf("v%d", i), perRequest))
	}
	f.Prov.contract = append(steps, last)
	return f
}

func TestFinalConfirmationRequestSubmitsVerdict(t *testing.T) {
	parallel(t)
	f := finalConfirmationFixture(t, 2, ccConfirm("final", ccVerdict(1, "refuted", "a correct implementation can pass it")))
	if exit, err := f.shape("Add calc.is_even(n)."); err != nil || exit != 0 {
		t.Fatalf("exit %d, err %v\n%s", exit, err, f.Stderr)
	}
	reqs := finalConfirmationRequests(f)
	if len(reqs) != 8 {
		t.Fatalf("%d confirmation requests, want 8", len(reqs))
	}
	for i, r := range reqs[:7] {
		names := shpToolNames(r)
		if len(names) != 4 || names[0] != "read_file" || names[3] != SubmitContractConfirmationTool {
			t.Fatalf("confirmation request %d tools %v, want the read-only tools and the confirmation submit tool", i+1, names)
		}
	}
	if names := shpToolNames(reqs[7]); len(names) != 1 || names[0] != SubmitContractConfirmationTool {
		t.Fatalf("final confirmation request tools %v, want only %s", names, SubmitContractConfirmationTool)
	}
	if extra := strings.TrimPrefix(ccInput(reqs[7]), ccInput(reqs[0])); !strings.HasPrefix(ccInput(reqs[7]), ccInput(reqs[0])) || !strings.Contains(extra, SubmitContractConfirmationTool) {
		t.Fatalf("the final confirmation request adds no instruction to call %s: %q", SubmitContractConfirmationTool, extra)
	}
	if n := finalContractOutputs(reqs[7]); n != 14 {
		t.Fatalf("final confirmation request carries %d tool outputs, want the 14 earlier reads", n)
	}
	reviews := ccReviews(f)
	if len(reviews) != 1 || reviews[0]["result"] != "clean" || reviews[0]["evidenced"] != float64(1) {
		t.Fatalf("contract_review events %v, want one clean review with the verdict counted", reviews)
	}
	if items, _ := reviews[0]["items"].([]any); len(items) != 1 || items[0].(map[string]any)["verdict"] != "refuted" {
		t.Fatalf("items %v, want the refuted verdict of the final confirmation request", reviews[0]["items"])
	}
}

func TestFinalConfirmationRequestReadLeavesReviewIncomplete(t *testing.T) {
	parallel(t)
	f := finalConfirmationFixture(t, 4, finalContractReads("final", 5))
	if exit, err := f.shape("Add calc.is_even(n)."); err != nil || exit != 0 {
		t.Fatalf("exit %d, err %v\n%s", exit, err, f.Stderr)
	}
	if n := len(finalConfirmationRequests(f)); n != 8 {
		t.Fatalf("%d confirmation requests, want exactly 8", n)
	}
	reviews := ccReviews(f)
	if len(reviews) != 1 || reviews[0]["result"] != "incomplete" {
		t.Fatalf("contract_review events %v, want one incomplete review", reviews)
	}
	if reason, _ := reviews[0]["reason"].(string); !strings.Contains(reason, "the 8 request bound was reached") {
		t.Fatalf("reason %q, want the 8 request bound (a read was executed on the final request if it names the tool call bound)", reason)
	}
	if len(ccRefused(f)) != 0 {
		t.Fatal("an incomplete confirmation refused the candidate")
	}
	shpContains(t, "published", f.Stdout.String(), "Next: kogen intent approve is-even")
}
`;

Given(P + 'a scratch copy of the shape package', function () {
  this.dir = fs.mkdtempSync(path.join(os.tmpdir(), 'shape-final-contract-'));
  for (const f of ['go.mod', 'go.sum']) fs.copyFileSync(f, path.join(this.dir, f));
  fs.cpSync('shape', path.join(this.dir, 'shape'), {recursive: true});
});

When(P + 'the scratch Go test {string} runs', {timeout: 115 * 1000}, function (name) {
  fs.writeFileSync(path.join(this.dir, 'shape', 'zz_final_contract_request_test.go'), TEST_SOURCE);
  this.name = name;
  const r = spawnSync('go', ['test', '-count=1', '-v', './shape', '-run', '^' + name + '$'], {
    cwd: this.dir, encoding: 'utf8', timeout: 105 * 1000,
  });
  this.run = {status: r.status, output: (r.stdout || '') + (r.stderr || '') + (r.error ? String(r.error) : '')};
});

Then(P + 'that test passes', function () {
  assert.strictEqual(this.run.status, 0,
    'go test -run ' + this.name + ' in the scratch copy of ./shape exited ' + this.run.status + ':\n' + this.run.output.slice(-2500));
  assert.ok(this.run.output.includes('--- PASS: ' + this.name),
    this.name + ' did not run and pass (absent, skipped or ran zero times):\n' + this.run.output.slice(-2500));
});
