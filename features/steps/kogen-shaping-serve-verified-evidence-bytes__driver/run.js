'use strict';
const assert = require('node:assert/strict');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const {spawnSync} = require('node:child_process');
const slug = 'kogen-shaping-serve-verified-evidence-bytes';
const test = 'TestServeVerifiedEvidenceAcceptance';
const cache = new Map();
function env(extra = {}) {
  const result = {...process.env, ...extra};
  for (const key of Object.keys(result)) if (key.startsWith('KOGEN_ACCEPTANCE_')) delete result[key];
  return result;
}
function build(source) {
  const key = source || 'candidate';
  if (cache.has(key)) return cache.get(key);
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'serve-evidence-'));
  process.on('exit', () => fs.rmSync(dir, {recursive: true, force: true}));
  const replace = {};
  function overlay(original, name, content) {
    const local = path.join(dir, name);
    fs.writeFileSync(local, content);
    replace[original] = local;
  }
  overlay(path.resolve('shape/serve_verified_evidence_acceptance_test.go'), 'probe_test.go', fs.readFileSync(path.join(__dirname, 'probe_test.go'), 'utf8').replace('//go:build ignore\n\n', ''));
  for (const name of fs.readdirSync('shape')) {
    if (name.endsWith('_test.go') && name !== 'evidence_manifest_test.go') overlay(path.resolve('shape', name), name, 'package shape\n');
  }
  const goroot = spawnSync('go', ['env', 'GOROOT'], {encoding: 'utf8', env: env(), timeout: 10000});
  assert.equal(goroot.status, 0, test + ': go env GOROOT: ' + goroot.stderr);
  const root = goroot.stdout.trim();
  const file = path.join(root, 'src/os/file.go');
  let original = fs.readFileSync(file, 'utf8');
  const readNeedle = '\tn, e := f.read(b)\n';
  const openNeedle = 'func OpenFile(name string, flag int, perm FileMode) (*File, error) {\n';
  assert.equal(original.split(readNeedle).length, 2, test + ': supported Go File.Read instrumentation point');
  assert.equal(original.split(openNeedle).length, 2, test + ': supported Go OpenFile instrumentation point');
  original = original.replace(readNeedle, readNeedle + '\tserveEvidenceAfterRead(f, n)\n').replace(openNeedle, openNeedle + '\tserveEvidenceBeforeOpen(name)\n');
  overlay(file, 'os_file.go', original);
  overlay(path.join(root, 'src/os/serve_evidence_hook.go'), 'os_hook.go', fs.readFileSync(path.join(__dirname, 'os_hook.go.txt'), 'utf8'));
  if (source) overlay(path.resolve('shape/evidence_manifest.go'), 'evidence_manifest.go', source);
  const overlayPath = path.join(dir, 'overlay.json');
  fs.writeFileSync(overlayPath, JSON.stringify({Replace: replace}));
  const bin = path.join(dir, 'shape.test');
  const args = ['test', '-c', '-p=2', '-vet=off', '-overlay', overlayPath, '-o', bin, './shape'];
  const r = spawnSync('go', args, {encoding: 'utf8', env: env(), timeout: 100000});
  assert.equal(r.status, 0, test + ': go ' + args.join(' ') + ': ' + (r.error || '') + '\n' + r.stdout + r.stderr);
  const built = {dir, bin};
  cache.set(key, built);
  return built;
}
function run(mode, source) {
  const {dir, bin} = build(source);
  const report = path.join(dir, mode + '.json');
  fs.rmSync(report, {force: true});
  const r = spawnSync(bin, ['-test.run=^' + test + '$', '-test.count=1', '-test.timeout=8s'], {cwd: path.resolve('shape'), encoding: 'utf8', timeout: 10000, env: env({SERVE_EVIDENCE_CASE: mode, SERVE_EVIDENCE_REPORT: report, SERVE_EVIDENCE_TARGET: ''})});
  const context = test + ' via built ./shape binary, case ' + mode + ', outcome ' + r.status;
  assert.equal(r.status, 0, context + ': ' + (r.error || '') + '\n' + r.stdout + r.stderr);
  assert.ok(fs.existsSync(report), context + ': absent, skipped or zero runs; missing report\n' + r.stdout + r.stderr);
  return JSON.parse(fs.readFileSync(report, 'utf8'));
}
function baseline(report, expected) {
  for (const row of report) assert.equal(row.baseline, expected, 'unchanged listed read must serve the selected verified line');
}
function refusal(text, forbidden) {
  assert.match(text, /^evidence_[a-z_]+: /, 'must return a typed evidence refusal: ' + text);
  assert.ok(!text.includes(forbidden), 'refusal must not include evidence body: ' + text);
}
function provenance(report, expected, substitute) {
  baseline(report, expected);
  assert.equal(report.length, 1);
  const row = report[0];
  assert.equal(row.case, 'provenance');
  assert.ok(row.events.startsWith('swap\n'), 'a real filesystem swap must occur during the listed read');
  assert.equal(row.distinct, true, 'swap uses a distinct file');
  if (row.text !== expected) refusal(row.text, substitute);
}
function replaced(report, expected, body) {
  baseline(report, expected);
  assert.deepEqual(report.map(row => row.case), ['replaced', 'opening']);
  for (const row of report) {
    assert.equal(row.distinct, true, 'replacement is a different file');
    assert.equal(row.same_digest, true, 'replacement matches the listed digest');
    if (row.case === 'opening') assert.equal(row.events, 'swap\n', 'replace immediately before opening the listed file');
    refusal(row.text, body);
  }
}
function configuredChecks() {
  const text = fs.readFileSync('.kogen/project.yaml', 'utf8');
  const section = text.split('  checks:\n')[1].split('  acceptance:\n')[0];
  return [...section.matchAll(/- name: (.+)\n\s+run: '(.+)'/g)].map(m => ({name: m[1], run: m[2]}));
}
function qualify(mode) {
  const controls = JSON.parse(fs.readFileSync('.kogen/intents/' + slug + '/controls.json', 'utf8'));
  const source = controls.correct.files['shape/evidence_manifest.go'];
  const p = run('provenance', source);
  const r = run('replaced', source);
  const e = run('existing', source);
  provenance(p, '2\tverified evidence', 'unverified substitute');
  replaced(r, '2\tverified evidence', 'verified evidence');
  baseline(e, '2\tverified evidence');
  assert.equal(e[0].existing, true);
  if (mode === 'good') { console.log('observer accepted verified slices and identity refusals'); return; }
  assert.equal(mode, 'bad');
  const badProvenance = controls.wrong.find(w => w.name === 'serve delegated unverified bytes').files['shape/evidence_manifest.go'];
  assert.throws(() => provenance(run('provenance', badProvenance), '2\tverified evidence', 'unverified substitute'), /typed evidence refusal/);
  const badIdentity = controls.wrong.find(w => w.name === 'accept identical-content replacement').files['shape/evidence_manifest.go'];
  assert.throws(() => replaced(run('replaced', badIdentity), '2\tverified evidence', 'verified evidence'), /typed evidence refusal/);
  assert.throws(() => provenance([{...p[0], text: 'evidence_file_digest: unverified substitute'}], '2\tverified evidence', 'unverified substitute'), /must not include evidence body/);
  assert.throws(() => replaced(r.map(row => ({...row, text: 'evidence_file_identity: verified evidence'})), '2\tverified evidence', 'verified evidence'), /must not include evidence body/);
  console.log('observer rejected delegated bytes, identical replacements and refusal leaks');
  process.exitCode = 1;
}
module.exports = {run, baseline, provenance, replaced, configuredChecks};
if (require.main === module) qualify(process.argv[2]);
