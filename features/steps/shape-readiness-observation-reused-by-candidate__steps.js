'use strict';
// Acceptance of shape-readiness-observation-reused-by-candidate. The When step compiles the shape
// package's tests with the Go harness shape-readiness-observation-reused-by-candidate__driver/harness_test.go.txt
// (through a Go overlay), runs one named harness test and reads the JSON observation it wrote to
// RRO_OUT. The Then steps compare that observation with the feature.
const assert = require('node:assert/strict');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const {spawnSync} = require('node:child_process');
const {When, Then} = require('@cucumber/cucumber');

const P = 'shape-readiness-observation-reused-by-candidate: ';
const HARNESS = path.resolve('features/steps/shape-readiness-observation-reused-by-candidate__driver/harness_test.go.txt');
const TESTS = {
  'return': 'TestRROReturn',
  'miss-source': 'TestRROMissSource',
  'miss-feature': 'TestRROMissFeature',
  'miss-toolchain': 'TestRROMissToolchain',
  'incomplete': 'TestRROIncomplete',
  'red-once': 'TestRRORedOnce',
  'sessions': 'TestRROSessions',
};

const owned = [];
process.on('exit', () => { for (const d of owned) fs.rmSync(d, {recursive: true, force: true}); });

function env(extra) {
  const out = {};
  for (const [k, v] of Object.entries(process.env)) if (!k.startsWith('KOGEN_ACCEPTANCE_')) out[k] = v;
  return {...out, ...extra};
}

let built;
function build() {
  if (built) return built;
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'rro-'));
  owned.push(dir);
  const overlay = path.join(dir, 'overlay.json');
  fs.writeFileSync(overlay, JSON.stringify({Replace: {[path.resolve('shape/rro_acceptance_test.go')]: HARNESS}}));
  const bin = path.join(dir, 'shape.test');
  const b = spawnSync('go', ['test', '-c', '-vet=off', '-overlay', overlay, '-o', bin, './shape'], {env: env({}), encoding: 'utf8', timeout: 280000});
  if (b.status !== 0) throw new Error(`go test -c -vet=off -overlay ./shape failed: exit=${b.status} error=${b.error || ''}\n${b.stdout}${b.stderr}`);
  built = {dir, bin};
  return built;
}

const ran = {};
function observe(key) {
  const test = TESTS[key];
  assert.ok(test, `unknown harness scenario ${key}`);
  if (ran[key]) return ran[key];
  const b = build();
  const out = path.join(b.dir, test + '.json');
  const args = ['-test.run', '^' + test + '$', '-test.count=1', '-test.v', '-test.timeout=100s'];
  const r = spawnSync(b.bin, args, {cwd: path.resolve('shape'), env: env({RRO_OUT: out}), encoding: 'utf8', timeout: 110000, maxBuffer: 64 * 1024 * 1024});
  const text = (r.stdout || '') + (r.stderr || '');
  if (r.error || r.status !== 0 || !text.includes('--- PASS: ' + test + ' ')) {
    throw new Error(`${test}: shape.test ${args.join(' ')} exit=${r.status} error=${r.error || ''}\n${text}`);
  }
  ran[key] = JSON.parse(fs.readFileSync(out, 'utf8'));
  return ran[key];
}

function shown(o) {
  return 'rounds: ' + JSON.stringify(o.rounds.map(r => ({round: r.round, session: r.session, ran: r.ran, kind: r.kind, err: r.err, obs: r.obs, stderr: r.stderr, new_files: r.new_files})), null, 1);
}

function round(o, n) {
  const r = o.rounds[n - 1];
  assert.ok(r, `round ${n} is missing\n` + shown(o));
  return r;
}

function reuseLines(r) {
  return String(r.stderr).split('\n').filter(l => /reus/i.test(l));
}

When(P + 'the project for {word} is observed', {timeout: 300000}, function (key) {
  this.rro = observe(key);
});

Then(P + 'round {int} printed a line reusing the observation of round {int}', function (n, m) {
  const lines = reuseLines(round(this.rro, n)).filter(l => new RegExp('round ' + m + '(?![0-9])').test(l));
  assert.ok(lines.length > 0, `round ${n} printed no line that reuses the observation of round ${m}\n` + shown(this.rro));
});

Then(P + 'round {int} printed no reuse line', function (n) {
  const lines = reuseLines(round(this.rro, n));
  assert.equal(lines.length, 0, `round ${n} printed a reuse line: ${JSON.stringify(lines)}\n` + shown(this.rro));
});

Then(P + 'the readiness stub ran {int} times in total', function (n) {
  const total = this.rro.rounds.filter(r => r.ran).length;
  assert.equal(total, n, `the readiness stub ran in ${total} round(s), want ${n}\n` + shown(this.rro));
});

Then(P + 'the readiness stub ran in round {int}', function (n) {
  assert.equal(round(this.rro, n).ran, true, `the readiness stub did not run in round ${n}\n` + shown(this.rro));
});

Then(P + 'the readiness stub did not run in round {int}', function (n) {
  assert.equal(round(this.rro, n).ran, false, `the readiness stub ran in round ${n}\n` + shown(this.rro));
});

Then(P + 'round {int} gave the same acknowledgment text and observations path as round {int}', function (n, m) {
  const a = round(this.rro, n), b = round(this.rro, m);
  assert.ok(b.text && b.obs, `round ${m} has no acknowledgment text or observations path\n` + shown(this.rro));
  assert.equal(a.text, b.text, `round ${n} text differs from round ${m}\n` + shown(this.rro));
  assert.equal(a.obs, b.obs, `round ${n} observations path ${a.obs} differs from round ${m} ${b.obs}\n` + shown(this.rro));
});

Then(P + 'there are {int} observation files in total', function (n) {
  assert.equal(this.rro.observation_files, n, `${this.rro.observation_files} observation files, want ${n}\n` + shown(this.rro));
});

Then(P + 'there are {int} observation files in total before round {int}', function (n, r) {
  const count = round(this.rro, r).files_before;
  assert.equal(count, n, `${count} observation files before round ${r}, want ${n}\n` + shown(this.rro));
});

Then(P + 'round {int} ended without a completed observation', function (n) {
  const r = round(this.rro, n);
  assert.ok(r.err, `round ${n} completed an observation: kind ${r.kind}\n` + shown(this.rro));
});

Then(P + 'round {int} ended with an acceptance timeout', function (n) {
  const r = round(this.rro, n);
  assert.ok(String(r.err).includes('acceptance timed out'), `round ${n} did not end with an acceptance timeout: kind ${r.kind}, err ${JSON.stringify(r.err)}\n` + shown(this.rro));
});

Then(P + 'round {int} was refused with the findings of its observation', function (n) {
  const r = round(this.rro, n);
  assert.equal(r.err, '', `round ${n} errored: ${r.err}\n` + shown(this.rro));
  assert.equal(r.kind, 'observations', `round ${n} outcome is ${r.kind}, want observations\n` + shown(this.rro));
  assert.ok(r.obs, `round ${n} has no observations path\n` + shown(this.rro));
  assert.ok(String(r.obs_text).includes('Even numbers'), `the observations of round ${n} do not name the failing scenario Even numbers\n` + shown(this.rro) + '\n' + r.obs_text);
});

Then(P + 'round {int} gave no ready acknowledgment', function (n) {
  const r = round(this.rro, n);
  assert.ok(!String(r.text).includes('accepted:'), `round ${n} text is ${JSON.stringify(r.text)}\n` + shown(this.rro));
  assert.notEqual(r.kind, 'ready', `round ${n} outcome is ready\n` + shown(this.rro));
});

Then(P + 'round {int} wrote no file', function (n) {
  const r = round(this.rro, n);
  assert.deepEqual(r.new_files, [], `round ${n} wrote ${JSON.stringify(r.new_files)}\n` + shown(this.rro));
});

Then(P + 'round {int} wrote only observation files', function (n) {
  const r = round(this.rro, n);
  const other = r.new_files.filter(f => !/(^|\/)observations-[0-9-]+\.txt$/.test(f) && !/(^|\/)events\.ndjson$/.test(f));
  assert.deepEqual(other, [], `round ${n} wrote files that are not observation files: ${JSON.stringify(other)}\n` + shown(this.rro));
});
