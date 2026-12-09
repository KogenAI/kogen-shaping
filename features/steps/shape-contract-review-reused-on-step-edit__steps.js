'use strict';
// Acceptance of shape-contract-review-reused-on-step-edit. The When step compiles the shape
// package's tests with the Go harness shape-contract-review-reused-on-step-edit__driver/harness_test.go.txt
// (through a Go overlay), runs the three harness tests once in one process and reads the JSON
// observation each wrote into a directory. The Then steps compare that observation with the feature.
const assert = require('node:assert/strict');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const {spawnSync} = require('node:child_process');
const {When, Then} = require('@cucumber/cucumber');

const P = 'shape-contract-review-reused-on-step-edit: ';
const HARNESS = path.resolve('features/steps/shape-contract-review-reused-on-step-edit__driver/harness_test.go.txt');
const TESTS = {
  'step-edit': 'TestCRRStepEdit',
  'intent-edit': 'TestCRRIntentEdit',
  'refused-identical': 'TestCRRRefusedIdentical',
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
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'crr-'));
  owned.push(dir);
  const overlay = path.join(dir, 'overlay.json');
  // The harness needs only the fixture helpers of shape/helper_test.go: every other test file of the
  // shape package is left out of this build, which keeps the compile short.
  const replace = {[path.resolve('shape/crr_acceptance_test.go')]: HARNESS};
  for (const f of fs.readdirSync('shape')) if (f.endsWith('_test.go') && f !== 'helper_test.go') replace[path.resolve('shape', f)] = '';
  fs.writeFileSync(overlay, JSON.stringify({Replace: replace}));
  const bin = path.join(dir, 'shape.test');
  const b = spawnSync('go', ['test', '-c', '-vet=off', '-ldflags=-s -w', '-overlay', overlay, '-o', bin, './shape'], {env: env({}), encoding: 'utf8', timeout: 280000});
  if (b.status !== 0) throw new Error(`go test -c -vet=off -overlay ./shape failed: exit=${b.status} error=${b.error || ''}\n${b.stdout}${b.stderr}`);
  built = {dir, bin};
  return built;
}

// All three harness tests run in one process, in parallel, once.
let ran;
function observe(key) {
  const test = TESTS[key];
  assert.ok(test, `unknown harness scenario ${key}`);
  if (!ran) {
    const b = build();
    const args = ['-test.run', '^(' + Object.values(TESTS).join('|') + ')$', '-test.count=1', '-test.v', '-test.timeout=100s'];
    const r = spawnSync(b.bin, args, {cwd: path.resolve('shape'), env: env({CRR_OUT: b.dir}), encoding: 'utf8', timeout: 110000, maxBuffer: 64 * 1024 * 1024});
    const text = (r.stdout || '') + (r.stderr || '');
    for (const t of Object.values(TESTS)) {
      if (r.error || r.status !== 0 || !text.includes('--- PASS: ' + t + ' ')) {
        throw new Error(`${t}: shape.test ${args.join(' ')} exit=${r.status} error=${r.error || ''}\n${text}`);
      }
    }
    ran = {};
    for (const [k, t] of Object.entries(TESTS)) ran[k] = JSON.parse(fs.readFileSync(path.join(b.dir, t + '.json'), 'utf8'));
  }
  return ran[key];
}

function shown(o) {
  return 'session: ' + JSON.stringify({exit: o.exit, err: o.err, sequence: o.sequence, review_events: o.review_events,
    rounds: o.rounds.map(r => ({round: r.round, reviews: r.reviews, feedback: String(r.feedback).slice(0, 300)}))}, null, 1);
}

function round(o, n) {
  const r = o.rounds[n - 1];
  assert.ok(r, `round ${n} is missing\n` + shown(o));
  return r;
}

function baseline(r) {
  const m = /Checked baseline: ([0-9a-f]+)/.exec(String(r.feedback));
  return m ? m[1] : null;
}

When(P + 'the session for {word} is observed', {timeout: 300000}, function (key) {
  this.crr = observe(key);
});

Then(P + 'round {int} ran a contract review', function (n) {
  assert.ok(round(this.crr, n).reviews >= 1, `round ${n} ran no contract review\n` + shown(this.crr));
});

Then(P + 'round {int} ran no contract review', function (n) {
  assert.equal(round(this.crr, n).reviews, 0, `round ${n} ran a contract review\n` + shown(this.crr));
});

Then(P + 'the contract review ran {int} time(s) in total', function (n) {
  const total = this.crr.rounds.reduce((a, r) => a + r.reviews, 0);
  assert.equal(total, n, `the contract review ran ${total} time(s) in total, want ${n}\n` + shown(this.crr));
  assert.equal(this.crr.review_events, n, `${this.crr.review_events} contract_review events, want ${n}\n` + shown(this.crr));
});

Then(P + 'round {int} gave fresh readiness observations', function (n) {
  const r = round(this.crr, n), first = round(this.crr, 1);
  assert.ok(String(r.feedback).includes('Readiness observations'), `round ${n} gave no readiness observations\n` + shown(this.crr));
  const a = baseline(r), b = baseline(first);
  assert.ok(a && b && a !== b, `the checked baseline of round ${n} (${a}) is not that of a new package, round 1 had ${b}\n` + shown(this.crr));
});

Then(P + 'round {int} was refused by the contract check', function (n) {
  assert.ok(String(round(this.crr, n).feedback).startsWith('Contract check:'), `round ${n} was not refused by the contract check\n` + shown(this.crr));
});

Then(P + 'round {int} was refused as identical to the package refused in round {int}', function (n, m) {
  const text = String(round(this.crr, n).feedback);
  assert.ok(text.startsWith('Contract check:'), `round ${n} was not refused by the contract check\n` + shown(this.crr));
  assert.ok(text.includes(`this package is identical to the one refused at attempt ${m};`), `round ${n} was not refused as identical to round ${m}\n` + shown(this.crr));
});
