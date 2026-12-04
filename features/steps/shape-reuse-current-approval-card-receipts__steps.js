'use strict';
// Acceptance of shape-reuse-current-approval-card-receipts. The Given step compiles the shape package
// tests with the Go harness shape-reuse-current-approval-card-receipts__driver/harness_test.go.txt
// (copied in through a Go overlay as a new test file), runs it once per Cucumber process and reads the
// JSON observation it wrote to RCARR_OUT. The harness approves scratch repositories with two Intents
// through the real Approve entry point behind a KOGEN_NODE wrapper that logs one line per Node
// invocation: the step-binding scan starts one loader per pair of step files, here exactly one.
const assert = require('node:assert/strict');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const {spawnSync} = require('node:child_process');
const {Given, Then} = require('@cucumber/cucumber');

const P = 'shape-reuse-current-approval-card-receipts: ';
const TEST = 'TestReuseApprovalCardReceiptsHarness';
const HARNESS = path.resolve('features/steps/shape-reuse-current-approval-card-receipts__driver/harness_test.go.txt');

const owned = [];
process.on('exit', () => { for (const d of owned) fs.rmSync(d, {recursive: true, force: true}); });

function env(extra) {
  const out = {};
  for (const [k, v] of Object.entries(process.env)) if (!k.startsWith('KOGEN_ACCEPTANCE_')) out[k] = v;
  return {...out, ...extra};
}

let observation = null;
function observe() {
  if (observation !== null) return observation;
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'rcarr-'));
  owned.push(dir);
  const overlay = path.join(dir, 'overlay.json');
  const target = path.resolve('shape/shape_reuse_current_approval_card_receipts_harness_test.go');
  fs.writeFileSync(overlay, JSON.stringify({Replace: {[target]: HARNESS}}));
  const out = path.join(dir, 'observation.json');
  const args = ['test', '-vet=off', '-overlay', overlay, '-count=1', '-run', '^' + TEST + '$', '-v', './shape'];
  const r = spawnSync('go', args, {env: env({RCARR_OUT: out}), encoding: 'utf8', timeout: 110000, maxBuffer: 32 * 1024 * 1024});
  const shown = `go ${args.join(' ')} exited ${r.status}${r.signal ? ' (' + r.signal + ')' : ''}${r.error ? ' ' + r.error.message : ''}:\n${r.stdout || ''}${r.stderr || ''}`;
  assert.equal(r.status, 0, shown);
  assert.ok((r.stdout || '').split('\n').some(l => l.startsWith('--- PASS: ' + TEST + ' ')), `${TEST} did not pass: ${shown}`);
  assert.ok(fs.existsSync(out), `${TEST} wrote no observation: ${shown}`);
  observation = JSON.parse(fs.readFileSync(out, 'utf8'));
  return observation;
}

const show = (o) => JSON.stringify(o, null, 1);

Given(P + 'two Intents whose Shape readiness and static receipts are current', function () {
  const o = observe();
  assert.equal(o.warm.exit, 5, show(o.warm));
});

Then(P + 'the no-hash card exits 5 with the card facts, writes no approval and runs {int} live step-binding scans', function (n) {
  const c = observe().card, sha = observe().sha;
  assert.equal(c.exit, 5, show(c));
  assert.ok(c.out.includes('SHA-256: ' + sha) && c.out.includes('Intent: fixture') && c.out.includes('Approve with:\n  kogen intent approve fixture ' + sha), c.out);
  assert.equal(c.approved, false, 'the card wrote an approval');
  assert.equal(c.scans, n, `the card call ran ${c.scans} live step-binding scans`);
  assert.equal(c.runs, 0, 'the card re-ran readiness although the receipts were current');
});

Then(P + 'the exact approval with the returned digest exits 0 after exactly {int} live step-binding scan', function (n) {
  const x = observe().exact;
  assert.equal(x.exit, 0, show(x));
  assert.equal(x.approved, true, 'no approval was written');
  assert.equal(x.scans, n, `the exact approval ran ${x.scans} live step-binding scans`);
  assert.equal(observe().card.scans + x.scans, n, 'live scans across the two calls');
});

Then(P + 'the exact approval after the preview is refused with the same collision paths as without a preview and writes no approval', function () {
  const o = observe(), a = o.collision_after_preview, p = o.collision_plain;
  assert.notEqual(a.exit, 0, show(a));
  assert.ok(a.err.includes('step_ownership_collision'), show(a));
  assert.deepEqual(a.lines, ['features/steps/fixture_steps.js', 'features/steps/other_steps.js'], show(a));
  assert.deepEqual(a.lines, p.lines, show(a));
  assert.equal(a.err, p.err);
  assert.equal(a.approved, false, 'an approval was published despite the collision');
  assert.equal(a.scans, 1, `the exact approval ran ${a.scans} live step-binding scans`);
});

Then(P + 'the exact approval after a card writes the same output, marker and provenance as one without a card', function () {
  const o = observe();
  assert.equal(o.exact.out, o.plain_exact.out, 'output differs');
  assert.match(o.exact.out, /^approved fixture [0-9a-f]{8}\nNext: kogen intent build fixture\n$/);
  assert.deepEqual(o.marker_after_card, o.marker_plain, 'marker (without base and approval time) differs');
  assert.equal(o.marker_after_card.sha256, o.sha);
});

Then(P + 'a wrong digest after a card is refused as without a card and writes no approval', function () {
  const o = observe(), a = o.digest_after_card, p = o.digest_plain;
  assert.ok(a.err.includes('hash_mismatch') && a.err.includes('not deadbeef'), show(a));
  assert.equal(a.exit, 1);
  assert.equal(a.err, p.err);
  assert.equal(a.approved, false, 'an approval was written for a wrong digest');
});

Then(P + 'a mismatched source binding after a card is refused as without a card and writes no approval', function () {
  const o = observe(), a = o.source_after_card, p = o.source_plain;
  assert.equal(p.call.exit, 1, 'fixture: the mismatched source binding must be refused without a card: ' + show(p));
  assert.ok(p.call.err.includes('source_provenance_changed'), show(p));
  assert.equal(a.call.exit, 1, show(a));
  assert.equal(a.call.err, p.call.err);
  assert.equal(a.marker_after, a.marker_before, 'the approval marker was rewritten for a mismatched source binding');
});

Then(P + 'the {word} evidence takes the checked path and renders no current-looking card from it', function (kind) {
  const c = observe().evidence[kind];
  assert.equal(c.exit, 5, show(c));
  assert.equal(c.approved, false);
  assert.ok(c.scans >= 1, `${kind}: the checked preview path ran ${c.scans} live step-binding scans`);
  if (kind.endsWith('_readiness')) assert.ok(c.runs >= 1, `${kind}: stale, malformed or missing readiness was not checked again`);
  assert.ok(c.out.includes('Approve with:'), c.out);
});
