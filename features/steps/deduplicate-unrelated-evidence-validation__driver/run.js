'use strict';
const assert = require('node:assert/strict');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const {spawnSync} = require('node:child_process');
const slug = 'deduplicate-unrelated-evidence-validation';
const test = 'TestDeduplicateUnrelatedEvidenceAcceptance';
const cache = new Map();
function env(extra = {}) {
  const result = {...process.env, ...extra};
  for (const key of Object.keys(result)) if (key.startsWith('KOGEN_ACCEPTANCE_')) delete result[key];
  return result;
}
function build(source) {
  const key = source || 'candidate';
  if (cache.has(key)) return cache.get(key);
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'dedup-evidence-'));
  process.on('exit', () => fs.rmSync(dir, {recursive: true, force: true}));
  const helper = path.join(dir, 'probe_test.go');
  fs.writeFileSync(helper, fs.readFileSync(path.join(__dirname, 'probe_test.go'), 'utf8').replace('//go:build ignore\n\n', ''));
  const empty = path.join(dir, 'empty_test.go');
  fs.writeFileSync(empty, 'package shape\n');
  const replace = {[path.resolve('shape/dedup_evidence_acceptance_test.go')]: helper};
  for (const name of fs.readdirSync('shape')) {
    if (name.endsWith('_test.go') && name !== 'evidence_manifest_test.go') replace[path.resolve('shape', name)] = empty;
  }
  if (source) {
    const file = path.join(dir, 'evidence_manifest.go');
    fs.writeFileSync(file, source);
    replace[path.resolve('shape/evidence_manifest.go')] = file;
  }
  const overlay = path.join(dir, 'overlay.json');
  fs.writeFileSync(overlay, JSON.stringify({Replace: replace}));
  const bin = path.join(dir, 'shape.test');
  const args = ['test', '-c', '-p=2', '-vet=off', '-overlay', overlay, '-o', bin, './shape'];
  const r = spawnSync('go', args, {encoding: 'utf8', env: env(), timeout: 105000});
  assert.equal(r.status, 0, test + ': go ' + args.join(' ') + ': ' + (r.error || '') + '\n' + r.stdout + r.stderr);
  const built = {dir, bin};
  cache.set(key, built);
  return built;
}
function run(mode, source) {
  const {dir, bin} = build(source);
  const report = path.join(dir, mode + '.json');
  fs.rmSync(report, {force: true});
  const r = spawnSync(bin, ['-test.run=^' + test + '$', '-test.count=1', '-test.timeout=6s'], {
    cwd: path.resolve('shape'), encoding: 'utf8', timeout: 8000,
    env: env({DEDUP_EVIDENCE_CASE: mode, DEDUP_EVIDENCE_REPORT: report})
  });
  const context = test + ' via built ./shape test binary, case ' + mode + ', outcome ' + r.status;
  assert.equal(r.status, 0, context + ': ' + (r.error || '') + '\n' + r.stdout + r.stderr);
  assert.ok(fs.existsSync(report), context + ': absent, skipped or zero runs; missing report\n' + r.stdout + r.stderr);
  return JSON.parse(fs.readFileSync(report, 'utf8'));
}
function observePath(report, counts, body) {
  assert.deepEqual(report.visits.map(v => v.count), counts, 'both collection sizes must run');
  for (const visit of report.visits) {
    assert.equal(Object.keys(visit.shared).length, visit.count, 'observe all unrelated entries at shared validation');
    assert.deepEqual(Object.keys(visit.listed).sort(), Object.keys(visit.shared).sort(), 'same unrelated entries at listed read');
    assert.ok(visit.text.includes(body), 'listed read must serve the requested content: ' + visit.text);
    for (const name of Object.keys(visit.shared)) {
      assert.equal(visit.shared[name], 1, 'shared validation must visit ' + name);
      assert.equal(visit.listed[name], 0, 'listed read must not reopen unrelated entry ' + name);
    }
  }
}
function observeInvalid(report, expected) {
  assert.deepEqual([report.class, report.reason, report.exit], expected, 'shared validation must retain the typed refusal');
}
function observeDrift(report, reason, body) {
  assert.ok(report.drift.startsWith(reason + ':'), 'requested-file drift must be refused: ' + report.drift);
  assert.ok(!report.drift.includes(body), 'changed requested bytes must not be served');
}
function configuredChecks() {
  const text = fs.readFileSync('.kogen/project.yaml', 'utf8');
  const section = text.split('  checks:\n')[1].split('  acceptance:\n')[0];
  return [...section.matchAll(/- name: (.+)\n\s+run: '(.+)'/g)].map(m => ({name: m[1], run: m[2]}));
}
function qualify(mode) {
  const controls = JSON.parse(fs.readFileSync('.kogen/intents/' + slug + '/controls.json', 'utf8'));
  const source = controls.correct.files['shape/evidence_manifest.go'];
  const pathReport = run('path', source);
  const invalid = run('invalid', source);
  const drift = run('drift', source);
  const pathCheck = r => observePath(r, [10, 100], 'requested content');
  const invalidCheck = r => observeInvalid(r, ['shape', 'evidence_file_digest', 1]);
  const driftCheck = r => observeDrift(r, 'evidence_file_digest', 'changed requested content');
  pathCheck(pathReport);
  invalidCheck(invalid);
  driftCheck(drift);
  if (mode === 'good') {
    console.log('observer accepted shared validation, typed refusal and requested-file protection');
    return;
  }
  assert.equal(mode, 'bad');
  const duplicate = controls.wrong.find(w => w.name === 'repeat unrelated validation').files['shape/evidence_manifest.go'];
  assert.throws(() => pathCheck(run('path', duplicate)), /listed read must not reopen unrelated entry/);
  for (const [field, value] of [['class', 'other'], ['reason', 'evidence_missing_file'], ['exit', 2]]) {
    assert.throws(() => invalidCheck({...invalid, [field]: value}), /shared validation must retain the typed refusal/);
  }
  assert.throws(() => driftCheck({...drift, drift: '1\tchanged requested content'}), /requested-file drift must be refused/);
  assert.throws(() => driftCheck({...drift, drift: 'evidence_file_digest: changed requested content'}), /changed requested bytes must not be served/);
  console.log('observer rejected duplicate visits, wrong typed refusals and leaked requested bytes');
  process.exitCode = 1;
}
module.exports = {run, observePath, observeInvalid, observeDrift, configuredChecks};
if (require.main === module) qualify(process.argv[2]);
