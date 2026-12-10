'use strict';
// Acceptance of kogen-shaping-repairs-own-draft. The When step shapes one synthetic request with a
// scripted shaper and a scripted decision-check model: it compiles the shape package's tests with
// the harness of kogen-shaping-repairs-own-draft__harness.js (through a Go overlay), runs
// TestKRepairsOwnDraftAcceptance for the case and reads what the run showed. The Then steps judge it.
const {When, Then} = require('@cucumber/cucumber');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const cp = require('node:child_process');

const P = 'kogen-shaping-repairs-own-draft: ';
const TEST = 'TestKRepairsOwnDraftAcceptance';
let built;
const shaped = {};

function env(extra) {
  const e = {...process.env, ...extra};
  for (const k of Object.keys(e)) if (k.startsWith('KOGEN_ACCEPTANCE_')) delete e[k];
  return e;
}

function build() {
  if (built) return built;
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'kogen-shaping-repairs-own-draft-'));
  process.on('exit', () => fs.rmSync(dir, {recursive: true, force: true}));
  const source = path.join(dir, 'k_repairs_own_draft_acceptance_test.go');
  fs.writeFileSync(source, require('./kogen-shaping-repairs-own-draft__harness.js'));
  const overlay = path.join(dir, 'overlay.json');
  fs.writeFileSync(overlay, JSON.stringify({Replace: {[path.resolve('shape/k_repairs_own_draft_acceptance_test.go')]: source}}));
  const bin = path.join(dir, 'shape.test');
  const r = cp.spawnSync('go', ['test', '-c', '-vet=off', '-overlay', overlay, '-o', bin, './shape'], {env: env(), encoding: 'utf8', timeout: 110000});
  built = r.status === 0 ? {bin, dir} : {error: `${TEST}: go test -c -vet=off -overlay ./shape failed: exit=${r.status} error=${r.error || ''}\n${r.stdout}${r.stderr}`};
  return built;
}

function shapeCase(name) {
  if (shaped[name]) return shaped[name];
  const b = build();
  if (b.error) throw new Error(b.error);
  const out = path.join(b.dir, name + '.json');
  const args = ['-test.run', '^' + TEST + '$', '-test.count=1', '-test.v', '-test.timeout=100s'];
  const r = cp.spawnSync(b.bin, args, {cwd: path.resolve('shape'), env: env({KRD_CASE: name, KRD_OUT: out}), encoding: 'utf8', timeout: 110000, maxBuffer: 32 * 1024 * 1024});
  const text = (r.stdout || '') + (r.stderr || '');
  if (r.error || r.status !== 0 || !text.includes('--- PASS: ' + TEST + ' ') || !fs.existsSync(out)) {
    throw new Error(`${TEST} (KRD_CASE=${name}): shape.test ${args.join(' ')} exit=${r.status} error=${r.error || ''}\n${text}`);
  }
  shaped[name] = JSON.parse(fs.readFileSync(out, 'utf8'));
  return shaped[name];
}

function shown(o) {
  const f = o.failure ? `${o.failure.class}/${o.failure.reason}: ${o.failure.detail}\n${(o.failure.lines || []).join('\n')}` : '(none)';
  return `case ${o.case}: Shape ended with exit ${o.exit}; published=${o.published}; ${o.shaper} shaper request(s), ${o.decision_checks} decision check(s)\n` +
    `failure: ${f}\nfeedback to the shaper by submission:\n${Object.entries(o.feedback).map(([k, v]) => k + ':\n' + v).join('\n----\n') || '(none)'}`;
}

When(P + 'the {string} case is shaped', function (name) {
  this.observed = shapeCase(name);
});

Then(P + 'Shape finishes with a ready Intent', function () {
  const o = this.observed;
  assert.equal(o.exit, 0, `Shape did not finish ready\n${shown(o)}`);
  assert.equal(o.published, true, `the Intent was not published\n${shown(o)}`);
  assert.equal(o.failure, null, `Shape ended with a failure\n${shown(o)}`);
});

Then(P + 'the published Intent carries the Decisions line {string}', function (line) {
  const o = this.observed;
  assert.ok(o.intent.split('\n').includes(line), `the published intent.md does not carry the line ${JSON.stringify(line)}\n${shown(o)}`);
});

Then(P + 'the shaper was told about {string} after submission {int}', function (statement, n) {
  const o = this.observed;
  const text = o.feedback['c' + n];
  assert.ok(text !== undefined, `the shaper received no feedback for submission ${n}\n${shown(o)}`);
  assert.ok(text.includes(statement), `the feedback for submission ${n} does not name ${JSON.stringify(statement)}\n${shown(o)}`);
});

Then(P + 'the feedback after submission {int} names {string}', function (n, text) {
  const o = this.observed;
  const fed = o.feedback['c' + n];
  assert.ok(fed !== undefined, `the shaper received no feedback for submission ${n}\n${shown(o)}`);
  assert.ok(fed.includes(text), `the feedback for submission ${n} does not name ${JSON.stringify(text)}\n${shown(o)}`);
});

Then(P + 'Shape ends with intent\\/not_ready and publishes no Intent', function () {
  const o = this.observed;
  assert.ok(o.failure, `Shape did not fail\n${shown(o)}`);
  assert.notEqual(o.exit, 0, shown(o));
  assert.equal(o.failure.class, 'intent', shown(o));
  assert.equal(o.failure.reason, 'not_ready', shown(o));
  assert.equal(o.published, false, shown(o));
});

Then(P + 'one failure line names both {string} and {string}', function (a, b) {
  const o = this.observed;
  const lines = (o.failure && o.failure.lines) || [];
  assert.ok(lines.some(l => l.includes(a) && l.includes(b)), `no failure line names both ${JSON.stringify(a)} and ${JSON.stringify(b)}\n${shown(o)}`);
});

function configured(command, label) {
  const run = cp.spawnSync('sh', ['-c', command], {cwd: process.cwd(), encoding: 'utf8', timeout: 110000});
  assert.equal(run.status, 0, label + ' (' + command + ') exited ' + run.status + ': ' + run.stdout + run.stderr);
}
When(P + 'the existing project checks are considered', function () {});
Then(P + 'the format check passes', function () {
  configured('test -z "$(gofmt -l .)"', 'format');
});
Then(P + 'the compile check passes', function () {
  configured('go build ./...', 'compile');
});
Then(P + 'the vet check passes', function () {
  configured('go vet ./...', 'vet');
});
Then(P + 'the existing scenario-boundary test passes', function () {
  const run = cp.spawnSync('go', ['test', '-count=1', './shape', '-run', '^TestRequestScenarioNamesAreWhatTheBoundaryCheckRequires$', '-v'],
    {cwd: process.cwd(), encoding: 'utf8', timeout: 110000});
  assert.equal(run.status, 0, 'go test ./shape -run TestRequestScenarioNamesAreWhatTheBoundaryCheckRequires exited ' + run.status + ': ' + run.stdout + run.stderr);
  assert.match(run.stdout, /--- PASS: TestRequestScenarioNamesAreWhatTheBoundaryCheckRequires/, run.stdout);
});
