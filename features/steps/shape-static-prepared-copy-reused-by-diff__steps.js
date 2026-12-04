'use strict';
// Acceptance of shape-static-prepared-copy-reused-by-diff. The When step compiles the shape package's
// tests with the Go harness shape-static-prepared-copy-reused-by-diff__driver/harness_test.go.txt
// (through a Go overlay), runs one named harness test and reads the JSON observation it wrote to
// SPC_OUT. The Then steps compare that observation with the feature.
const assert = require('node:assert/strict');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const {spawnSync} = require('node:child_process');
const {When, Then} = require('@cucumber/cucumber');

const P = 'shape-static-prepared-copy-reused-by-diff: ';
const HARNESS = path.resolve('features/steps/shape-static-prepared-copy-reused-by-diff__driver/harness_test.go.txt');
// The harness's setup stub sleeps 0.3 s.
const STUB_DELAY_MS = 300;
const TESTS = {
  diff: 'TestSPCDiff',
  lock: 'TestSPCLock',
  equal: 'TestSPCEqual',
  lifecycle: 'TestSPCLifecycle',
  'lifecycle-error': 'TestSPCLifecycleError',
  'lifecycle-cancel': 'TestSPCLifecycleCancel',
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
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'spc-'));
  owned.push(dir);
  const overlay = path.join(dir, 'overlay.json');
  fs.writeFileSync(overlay, JSON.stringify({Replace: {[path.resolve('shape/spc_acceptance_test.go')]: HARNESS}}));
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
  const r = spawnSync(b.bin, args, {cwd: path.resolve('shape'), env: env({SPC_OUT: out}), encoding: 'utf8', timeout: 110000, maxBuffer: 64 * 1024 * 1024});
  const text = (r.stdout || '') + (r.stderr || '');
  if (r.error || r.status !== 0 || !text.includes('--- PASS: ' + test + ' ')) {
    throw new Error(`${test}: shape.test ${args.join(' ')} exit=${r.status} error=${r.error || ''}\n${text}`);
  }
  ran[key] = JSON.parse(fs.readFileSync(out, 'utf8'));
  return ran[key];
}

function shown(o) {
  const keep = {setup_at: o.setup_at, prev_exists: o.prev_exists, equal: o.equal, events: o.events, dirs_exist: o.dirs_exist, exit: o.exit, error: o.error};
  return `${JSON.stringify(keep)}\nstderr (tail):\n${String(o.stderr).slice(-3000)}`;
}

When(P + 'the project for {word} is shaped', {timeout: 300000}, function (key) {
  this.spc = observe(key);
});

Then(P + 'the setup stub ran {int} before the checks of round {int}', function (n, round) {
  const got = this.spc.setup_at[String(round)];
  assert.equal(got, n, `the setup stub ran ${got} time(s) in a static copy before the checks of round ${round}, want ${n}\n` + shown(this.spc));
});

Then(P + 'the progress has {int} lines containing {string}', function (n, text) {
  const got = String(this.spc.stderr).split('\n').filter(l => l.includes(text)).length;
  assert.equal(got, n, `${got} progress lines contain ${text}, want ${n}\n` + shown(this.spc));
});

Then(P + 'the static checks event {int} has a copy_ms of at least the stub delay', function (n) {
  const e = this.spc.events[n - 1];
  assert.ok(e, `static_checks event ${n} is missing\n` + shown(this.spc));
  assert.ok(typeof e.copy_ms === 'number' && e.copy_ms >= STUB_DELAY_MS, `event ${n} copy_ms ${JSON.stringify(e.copy_ms)}, want at least the stub delay ${STUB_DELAY_MS}\n` + shown(this.spc));
});

Then(P + 'the static checks event {int} has a copy_ms below the stub delay', function (n) {
  const e = this.spc.events[n - 1];
  assert.ok(e, `static_checks event ${n} is missing\n` + shown(this.spc));
  assert.ok(typeof e.copy_ms === 'number' && e.copy_ms < STUB_DELAY_MS, `event ${n} copy_ms ${JSON.stringify(e.copy_ms)}, want below the stub delay ${STUB_DELAY_MS}\n` + shown(this.spc));
});

Then(P + 'the progress shows the line {string}', function (line) {
  assert.ok(String(this.spc.stderr).split('\n').some(l => l.includes(line)), `the progress has no line containing ${line}\n` + shown(this.spc));
});

Then(P + 'in round {int} the copy of the check equals a fresh copy of the candidate tree', function (round) {
  const diff = this.spc.equal[String(round)];
  assert.notEqual(diff, undefined, `no comparison was recorded for round ${round}\n` + shown(this.spc));
  assert.equal(diff, '', `round ${round}: the copy differs from a fresh Materialize of the candidate tree: ${diff}\n` + shown(this.spc));
});

Then(P + 'when round {int} starts the directory of round {int} exists', function (round, earlier) {
  assert.equal(earlier, round - 1, 'the step compares consecutive rounds');
  assert.equal(this.spc.prev_exists[String(round)], true, `the directory of round ${earlier} did not exist when round ${round} started\n` + shown(this.spc));
});

Then(P + 'after the session no static copy directory exists', function () {
  const dirs = Object.keys(this.spc.dirs_exist);
  assert.ok(dirs.length > 0, 'no static copy directory was observed\n' + shown(this.spc));
  const left = dirs.filter(d => this.spc.dirs_exist[d]);
  assert.deepEqual(left, [], `static copy directories still exist after the session: ${left.join(', ')}\n` + shown(this.spc));
});
