'use strict';
// Acceptance of kogen-shaping-budget-no-hard-limit. The Given step compiles the shape package tests with the
// Go harness kogen-shaping-budget-no-hard-limit__driver/harness_test.go.txt (copied in through a Go overlay as a
// new test file), runs it once per Cucumber process and reads the JSON observation it wrote to SBNL_OUT.
// The Then steps compare that observation with the feature.
const assert = require('node:assert/strict');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const {spawnSync} = require('node:child_process');
const {Given, Then} = require('@cucumber/cucumber');

const P = 'kogen-shaping-budget-no-hard-limit: ';
const TEST = 'TestShapeBudgetNoHardLimitHarness';
const HARNESS = path.resolve('features/steps/kogen-shaping-budget-no-hard-limit__driver/harness_test.go.txt');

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
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'sbnl-'));
  owned.push(dir);
  const overlay = path.join(dir, 'overlay.json');
  const target = path.resolve('shape/kogen_shaping_budget_no_hard_limit_harness_test.go');
  fs.writeFileSync(overlay, JSON.stringify({Replace: {[target]: HARNESS}}));
  const out = path.join(dir, 'observation.json');
  const args = ['test', '-vet=off', '-overlay', overlay, '-count=1', '-run', '^' + TEST + '$', '-v', './shape'];
  const r = spawnSync('go', args, {env: env({SBNL_OUT: out}), encoding: 'utf8', timeout: 110000, maxBuffer: 32 * 1024 * 1024});
  const shown = `go ${args.join(' ')} exited ${r.status}${r.signal ? ' (' + r.signal + ')' : ''}${r.error ? ' ' + r.error.message : ''}:\n${r.stdout || ''}${r.stderr || ''}`;
  assert.equal(r.status, 0, shown);
  assert.ok((r.stdout || '').split('\n').some(l => l.startsWith('--- PASS: ' + TEST + ' ')), `${TEST} did not pass: ${shown}`);
  assert.ok(fs.existsSync(out), `${TEST} wrote no observation: ${shown}`);
  observation = JSON.parse(fs.readFileSync(out, 'utf8'));
  return observation;
}

function run(key) {
  const o = observe()[key];
  assert.ok(o, `no shaping observed for ${key}`);
  return o;
}

function passed(o) {
  assert.equal(o.error, '', `Shape ended with: ${o.error}`);
  assert.equal(o.exit, 0, `exit code ${o.exit}`);
  assert.equal(o.intent_written, true, 'no Intent was written');
}

Given(P + 'shapings have run past their 15-minute budget and past 120 minutes with fake providers', function () {
  observe();
});

Then(P + 'the native shaping whose requests used up the 15-minute budget finishes with a passed Intent', function () {
  const o = run('past_native');
  passed(o);
  assert.equal(o.requests, 3, 'the provider was not asked for its submission after the budget was used');
});

Then(P + 'the external shaping whose first round used up the 15-minute budget finishes with a passed Intent', function () {
  passed(run('past_external'));
});

Then(P + 'the shaping that keeps returning the same failing draft after the budget is used up stops after {int} provider requests with exit code {int}', function (requests, exit) {
  const o = run('repeated');
  assert.equal(o.requests, requests, `requests: ${o.requests}; error: ${o.error}`);
  assert.equal(o.exit, exit, `error: ${o.error}`);
  assert.equal(o.class, 'shape', `error: ${o.error}`);
});

Then(P + 'that stop names the repeated failure {string}', function (want) {
  const o = run('repeated');
  assert.ok(o.lines.includes(want), `refusal lines: ${JSON.stringify(o.lines)}`);
});

Then(P + 'that stop does not say the budget was used', function () {
  const o = run('repeated');
  assert.ok(!/budget/i.test(o.error), `error: ${o.error}`);
  assert.ok(!o.detail.includes('used its'), `detail: ${o.detail}`);
});

Then(P + 'with the budget variable {string} Shape runs without refusal and its time line says {string}', function (value, want) {
  const o = run('value_' + value);
  assert.equal(o.error, '', `error: ${o.error}`);
  assert.equal(o.exit, 0);
  assert.ok(o.time_line.includes(want), `time line: ${o.time_line}`);
});

Then(P + 'with the budget variable {string} the output does not say {string}', function (value, text) {
  const o = run('value_' + value);
  assert.ok(!o.error.includes(text), `error: ${o.error}`);
  assert.ok(!o.time_line.includes(text), `time line: ${o.time_line}`);
});

Then(P + 'with the budget variable {string} Shape is refused with exit code 3 and class environment before any provider request', function (value) {
  const o = run('value_' + value);
  assert.equal(o.requests, 0, `provider requests made: ${o.requests}`);
  assert.equal(o.error_exit, 3, `error: ${o.error}`);
  assert.equal(o.class, 'environment', `error: ${o.error}`);
});

Then(P + 'the native shaping whose clock ran 130 minutes by its second request finishes with a passed Intent', function () {
  const o = run('wall_native');
  passed(o);
  assert.equal(o.requests, 3, 'the provider was not asked for its submission after the clock passed 120 minutes');
});

Then(P + 'that shaping does not say a wall-clock ceiling was reached', function () {
  const o = run('wall_native');
  assert.ok(!/ceiling|wall-clock/i.test(o.error), `error: ${o.error}`);
});
