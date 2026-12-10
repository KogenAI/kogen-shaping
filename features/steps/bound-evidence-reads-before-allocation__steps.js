'use strict';
const assert = require('node:assert/strict');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const {spawnSync} = require('node:child_process');
const slug = 'bound-evidence-reads-before-allocation';
const test = 'TestBoundEvidenceReadAcceptance';
let built;
function environment(extra = {}) {
  const env = {...process.env, ...extra};
  for (const key of Object.keys(env)) if (key.startsWith('KOGEN_ACCEPTANCE_')) delete env[key];
  return env;
}
function build() {
  if (built) return built;
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'bound-evidence-'));
  process.on('exit', () => fs.rmSync(dir, {recursive: true, force: true}));
  const source = path.join(dir, 'probe_test.go');
  fs.writeFileSync(source, fs.readFileSync('features/steps/' + slug + '__driver/probe_test.go', 'utf8').replace('//go:build ignore\n\n', ''));
  const overlay = path.join(dir, 'overlay.json');
  // Compile production plus the existing evidence tests, not the unrelated Shape test suite.
  // These replacements affect only this temporary test binary, never configured checks.
  const empty = path.join(dir, 'empty_test.go');
  fs.writeFileSync(empty, 'package shape\n');
  const replace = {[path.resolve('shape/bound_evidence_acceptance_test.go')]: source};
  for (const name of fs.readdirSync('shape')) {
    if (name.endsWith('_test.go') && name !== 'evidence_manifest_test.go') replace[path.resolve('shape', name)] = empty;
  }
  fs.writeFileSync(overlay, JSON.stringify({Replace: replace}));
  const bin = path.join(dir, 'shape.test');
  const args = ['test', '-c', '-vet=off', '-overlay', overlay, '-o', bin, './shape'];
  const r = spawnSync('go', args, {encoding: 'utf8', env: environment(), timeout: 90000});
  assert.equal(r.status, 0, test + ': go ' + args.join(' ') + ': ' + (r.error || '') + '\n' + r.stdout + r.stderr);
  return built = {dir, bin};
}
function run(mode) {
  const {dir, bin} = build();
  const output = path.join(dir, 'report.json');
  fs.rmSync(output, {force: true});
  const r = spawnSync(bin, ['-test.run=^' + test + '$', '-test.count=1', '-test.timeout=15s'], {
    cwd: path.resolve('shape'), encoding: 'utf8', timeout: 20000,
    env: environment({BOUND_EVIDENCE_CASE: mode, BOUND_EVIDENCE_REPORT: output})
  });
  const context = test + ' via built ./shape test binary, case ' + mode + ', outcome ' + r.status;
  assert.equal(r.status, 0, context + ': ' + (r.error || '') + '\n' + r.stdout + r.stderr);
  assert.ok(fs.existsSync(output), context + ': absent, skipped or zero runs; missing report\n' + r.stdout + r.stderr);
  return JSON.parse(fs.readFileSync(output, 'utf8'));
}
function observe(report, reason) {
  assert.equal(report.class, 'shape', 'typed refusal class');
  assert.equal(report.reason, reason, 'typed oversize refusal reason');
  assert.equal(report.exit, 1, 'typed oversize refusal exit');
  assert.ok(report.payloadBytes > 0 && report.readBytes >= 0, 'valid byte measurements: ' + JSON.stringify(report));
  assert.ok(report.readBytes < report.payloadBytes, 'excess payload must remain unread: ' + JSON.stringify(report));
}
function configuredChecks() {
  const text = fs.readFileSync('.kogen/project.yaml', 'utf8');
  const section = text.split('  checks:\n')[1].split('  acceptance:\n')[0];
  return [...section.matchAll(/- name: (.+)\n\s+run: '(.+)'/g)].map(m => ({name: m[1], run: m[2]}));
}
if (require.main === module) {
  const mode = process.argv[2];
  assert.ok(mode === 'good' || mode === 'bad', 'expected good or bad');
  const reports = run(mode);
  if (mode === 'good') {
    for (const r of reports) observe(r, 'evidence_oversized_' + r.kind);
    console.log('observer accepted bounded reads');
  } else {
    for (const r of reports) {
      let rejected = false;
      try { observe(r, 'evidence_oversized_' + r.kind); } catch (e) { rejected = e.message.includes('excess payload must remain unread'); }
      assert.ok(rejected, 'observer must reject fully consumed ' + r.kind);
    }
    const good = run('good');
    for (const r of good) {
      for (const [field, value] of [['class', 'other'], ['reason', 'evidence_digest_mismatch'], ['exit', 2]]) {
        let rejected = false;
        try { observe({...r, [field]: value}, 'evidence_oversized_' + r.kind); } catch (_) { rejected = true; }
        assert.ok(rejected, 'observer must reject wrong ' + field + ' for ' + r.kind);
      }
    }
    console.log('observer rejected full reads and wrong typed refusals');
    process.exitCode = 1;
  }
} else {
  const {Given, Then} = require('@cucumber/cucumber');
  Given(slug + ': Linux process read counters are available', function() {
    assert.ok(fs.readFileSync('/proc/self/io', 'utf8').includes('rchar:'), 'Linux /proc/self/io rchar is required');
  });
  Then(slug + ': the {word} reader returns {string} with excess payload unread', {timeout: 115000}, function(kind, reason) {
    const reports = run(kind);
    assert.equal(reports.length, 1, test + ': expected one measurement');
    assert.equal(reports[0].kind, kind, test + ': wrong reader');
    observe(reports[0], reason);
  });
  Then(slug + ': the configured checks remain intact and existing evidence regressions pass', {timeout: 115000}, function(text) {
    assert.deepEqual(configuredChecks(), JSON.parse(text), 'preserve the configured checks; native verification runs them in full');
    assert.deepEqual(run('existing').map(r => r.existing), [true], test + ': existing boundary, typed-refusal and custody checks must pass');
  });
}
