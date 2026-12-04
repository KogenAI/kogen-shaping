'use strict';
// Acceptance of shape-approve-exact-protected-file-replacements. The When step compiles the shape package's tests with the
// harness of shape-approve-exact-protected-file-replacements__harness.js (through a Go overlay), runs one case against the
// existing model-free approve fixture and reads what the card and the confirmation showed. The Then steps judge that.
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const {spawnSync} = require('node:child_process');
const assert = require('node:assert/strict');
const {When, Then} = require('@cucumber/cucumber');

const P = 'shape-approve-exact-protected-file-replacements: ';
const TEST = 'TestShapeApproveExactProtectedFileReplacementsAcceptance';
let built;
let obs;

function env(extra) {
  const e = {...process.env, ...extra};
  for (const k of Object.keys(e)) if (k.startsWith('KOGEN_ACCEPTANCE_')) delete e[k];
  return e;
}

function build() {
  if (built) return built;
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'shape-approve-protected-'));
  process.on('exit', () => fs.rmSync(dir, {recursive: true, force: true}));
  const source = path.join(dir, 'sap_acceptance_test.go');
  fs.writeFileSync(source, require('./shape-approve-exact-protected-file-replacements__harness.js'));
  const overlay = path.join(dir, 'overlay.json');
  fs.writeFileSync(overlay, JSON.stringify({Replace: {'shape/sap_acceptance_test.go': source}}));
  const bin = path.join(dir, 'shape.test');
  const r = spawnSync('go', ['test', '-c', '-vet=off', '-overlay', overlay, '-o', bin, './shape'], {env: env(), encoding: 'utf8', timeout: 100000});
  built = r.status === 0 && !r.error ? {bin, dir} : {error: `${TEST}: go test -c -vet=off -overlay ./shape failed: exit=${r.status} error=${r.error || ''}\n${r.stdout}${r.stderr}`};
  return built;
}

function runCase(name) {
  const b = build();
  if (b.error) throw new Error(b.error);
  const out = path.join(b.dir, name + '.json');
  fs.rmSync(out, {force: true});
  const args = ['-test.run', '^' + TEST + '$', '-test.count=1', '-test.v', '-test.timeout=100s'];
  const r = spawnSync(b.bin, args, {cwd: path.resolve('shape'), env: env({SAP_CASE: name, SAP_OUT: out}), encoding: 'utf8', timeout: 105000, maxBuffer: 32 * 1024 * 1024});
  const text = (r.stdout || '') + (r.stderr || '');
  const ran = `${b.bin} ${args.join(' ')} (SAP_CASE=${name})`;
  if (r.error || r.status !== 0) throw new Error(`${TEST} case ${name} failed: ${ran} exit=${r.status} error=${r.error || ''}\n${text}`);
  if (!text.includes('--- PASS: ' + TEST)) throw new Error(`${TEST} case ${name} did not run (absent, skipped or zero runs): ${ran}\n${text}`);
  if (!fs.existsSync(out)) throw new Error(`${TEST} case ${name} wrote no observation: ${ran}\n${text}`);
  return JSON.parse(fs.readFileSync(out, 'utf8'));
}

function brief(o) { return JSON.stringify(o, (k, v) => (typeof v === 'string' && v.length > 1500 ? v.slice(0, 1500) + '…' : v)); }
function marker(x) { return x.marker ? JSON.parse(x.marker) : null; }
// The two cards differ in their commit and package hashes; compare them without any line naming one.
function withoutHashes(s) { return s.split('\n').filter((l) => !/[0-9a-f]{40}/.test(l)).join('\n'); }

When(P + 'the approval card is shown and then confirmed for the case {string}', function (name) {
  obs = runCase(name);
  obs.case = name;
});

Then(P + 'the card was shown with exit 5 naming the path {string}', function (p) {
  assert.equal(obs.card.exit, 5, `card exit; ${brief(obs)}`);
  assert.ok(obs.card.output.includes(p), `card lacks path ${p}; ${brief(obs)}`);
});

Then(P + 'the card shows the new check name and command in the diff and again in the resulting checks', function () {
  const out = obs.card.output;
  for (const t of ['replacement-check', 'touch replacement-ran']) {
    assert.ok(out.split(t).length - 1 >= 2, `card shows ${t} fewer than twice (diff plus resulting checks); ${brief(obs)}`);
  }
});

Then(P + 'the original project.yaml is untouched and no replacement command ran', function () {
  assert.equal(obs.card.projectYaml, obs.original, `project.yaml changed after the card; ${brief(obs)}`);
  assert.equal(obs.approve.projectYaml, obs.original, `project.yaml changed after the confirmation; ${brief(obs)}`);
  assert.equal(obs.approve.ran || obs.card.ran, false, `a replacement command ran; ${brief(obs)}`);
});

Then(P + 'the confirmation approved and the approval stores the SHA-256 of the exact sidecar and the viewed card hash', function () {
  assert.equal(obs.approve.exit, 0, `confirmation exit; ${brief(obs)}`);
  const m = marker(obs.approve);
  assert.ok(m, `no approval written; ${brief(obs)}`);
  assert.equal(m.protected_diff_sha256, obs.sidecarSHA, `protected_diff_sha256; ${brief(obs)}`);
  assert.equal(m.sha256, obs.viewed, `approval sha256 is not the viewed card hash; ${brief(obs)}`);
  assert.match(m.base, /^[0-9a-f]{40}$/, `approval base; ${brief(obs)}`);
});

Then(P + 'the card differs from the card of the same replacement that ends with a final newline', function () {
  assert.equal(obs.card.exit, 5, `card exit; ${brief(obs)}`);
  assert.equal(obs.cardOther.exit, 5, `other card exit; ${brief(obs)}`);
  assert.notEqual(withoutHashes(obs.card.output), withoutHashes(obs.cardOther.output), `the cards are the same apart from hashes, so the final newline is not shown; ${brief(obs)}`);
});

Then(P + 'the confirmation is refused and no approval is written', function () {
  assert.notEqual(obs.approve.exit, 0, `confirmation was accepted; ${brief(obs)}`);
  assert.ok(obs.approve.error, `confirmation gave no refusal; ${brief(obs)}`);
  assert.equal(obs.approve.marker, '', `an approval was written; ${brief(obs)}`);
});

Then(P + 'the card was shown with exit 5 and shows no replacement', function () {
  assert.equal(obs.card.exit, 5, `card exit; ${brief(obs)}`);
  assert.ok(!obs.card.output.includes('replacement-check'), `ordinary card shows a replacement; ${brief(obs)}`);
});

Then(P + 'the confirmation approved with no protected_diff_sha256 marker', function () {
  assert.equal(obs.approve.exit, 0, `confirmation exit; ${brief(obs)}`);
  const m = marker(obs.approve);
  assert.ok(m, `no approval written; ${brief(obs)}`);
  assert.ok(!('protected_diff_sha256' in m), `ordinary approval carries a marker; ${brief(obs)}`);
  assert.equal(m.sha256, obs.viewed, `approval sha256; ${brief(obs)}`);
});

Then(P + 'no approval carries a protected_diff_sha256 marker', function () {
  const m = marker(obs.approve);
  assert.ok(m === null || !('protected_diff_sha256' in m), `an implicit edit gained a marker; ${brief(obs)}`);
});
