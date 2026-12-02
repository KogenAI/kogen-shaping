'use strict';
const assert = require('node:assert/strict');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const {spawnSync} = require('node:child_process');

const prefix = 'shape-control-module-load-read: ';
const test = 'TestObserveControlModuleRead';
const context = `${test} (Go overlay in ./shape; local Shape and real Cucumber)`;
const helper = 'features/steps/shape-control-module-load-read__driver/observe_test.go.txt';
const linePrefix = 'Wrong-implementation control: ';
const noReport = 'the control run wrote no report (a step file may not load): ';
let work;

function run(command, args, options) {
  const r = spawnSync(command, args, {encoding: 'utf8', ...options});
  assert.equal(r.status, 0, `${context}: ${command} ${args.join(' ')} exited ${r.status}: ${r.error || ''}\n${r.stdout || ''}${r.stderr || ''}`);
}

function observe(mode) {
  const env = {...process.env, CONTROL_MODULE_READ_MODE: mode};
  for (const k of Object.keys(env)) if (k.startsWith('KOGEN_ACCEPTANCE_')) delete env[k];
  if (!work) {
    work = fs.mkdtempSync(path.join(os.tmpdir(), 'shape-module-read-'));
    process.on('exit', () => fs.rmSync(work, {recursive: true, force: true}));
    const overlay = path.join(work, 'overlay.json');
    fs.writeFileSync(overlay, JSON.stringify({Replace: {[path.resolve('shape/control_module_read_acceptance_test.go')]: path.resolve(helper)}}));
    run('go', ['test', '-c', '-vet=off', '-overlay', overlay, '-o', path.join(work, 'shape.test'), './shape'], {env, timeout: 75000});
  }
  const out = path.join(work, 'observation.json');
  fs.rmSync(out, {force: true});
  const args = ['-test.run', `^${test}$`, '-test.count=1', '-test.timeout=30s'];
  run(path.join(work, 'shape.test'), args, {env: {...env, CONTROL_MODULE_READ_OUT: out}, cwd: path.resolve('shape'), timeout: 35000});
  assert.ok(fs.existsSync(out), `${context}: shape.test ${args.join(' ')} exited 0 but wrote no result (absent, skipped or not run)`);
  return JSON.parse(fs.readFileSync(out, 'utf8'));
}

function genuine(o) {
  assert.equal(o.exit, 0, `${context}: Shape: ${o.error}\n${o.log}`);
  assert.ok(o.log.includes('Scenarios: 1 (1 fail now, 0 pass now)\n'), `${context}: ordinary readiness did not execute its scenario`);
  assert.ok(o.feedback.some(s => s.includes('acceptance.feature line 3: Then is-even: the option is enabled') && s.includes('false !== true')), `${context}: ordinary readiness did not reach the assertion with the parsed fixture value`);
}

function outcome(o, status, steps) {
  assert.deepEqual(o.checks.map(c => c.event), ['unpassable_check'], `${context}: expected one native control event`);
  const {event, ...c} = o.checks[0];
  assert.equal(c.status, status, `${context}: native control status: ${JSON.stringify(c)}`);
  assert.equal(c.ok, true, `${context}: optional control must not refuse the fixture`);
  assert.deepEqual(c.steps, steps, `${context}: observed definitions in native control order`);
  assert.deepEqual(o.pass.unpassable_check, c, `${context}: package-bound control outcome`);
  if (status === 'ran') assert.equal(c.skipped, undefined, `${context}: a callback observation is not a load-time skip`);
  const suffix = status === 'skipped' ? `skipped: ${c.skipped}` : `ran (${steps.length} observed step definitions)`;
  assert.deepEqual(o.log.split('\n').filter(s => s.startsWith(linePrefix)), [linePrefix + suffix], `${context}: operator Shape result`);
}

function cause(o, operation, readLine, parseLine) {
  const reason = o.checks[0].skipped;
  assert.ok(reason.startsWith(noReport + 'TypeError: Cannot convert object to primitive value at JSON.parse'), `${context}: original no-report cause: ${reason}`);
  const excerpt = reason.slice(noReport.length);
  assert.ok([...excerpt].length <= 200 && !/[\r\n]/.test(excerpt), `${context}: skip diagnostics must fit the existing single-line excerpt bound`);
  assert.ok(reason.includes(`load-time stand-in read ${operation} at ${o.step_path}:${readLine}:`), `${context}: skip must point at the actual load-time read: ${reason}`);
  assert.ok(!reason.includes(`${o.step_path}:${parseLine}:`), `${context}: the parse is not the read location: ${reason}`);
  assert.ok(reason.includes('move fixture reads into the scenario callback'), `${context}: provide the authoring remedy: ${reason}`);
}

function approval(o) {
  assert.equal(o.approval_absent, true, `${context}: Shape must not approve`);
  assert.equal(o.approve_exit, 0, `${context}: native Approve: ${o.approve_error}`);
  assert.match(o.pass.package_sha256, /^[0-9a-f]{64}$/, `${context}: published package hash`);
  assert.equal(o.approval.sha256, o.pass.package_sha256, `${context}: native approval binds the published package`);
}

if (require.main === module) {
  const mode = process.argv[2];
  const o = observe('callback');
  genuine(o);
  approval(o);
  const expected = [{step: 'acceptance.feature line 3: Then is-even: the option is enabled', definition: 'features/steps/is-even__steps.js line 4', pattern: 'is-even: the option is enabled', verdict: 'stand_in_used'}];
  if (mode === 'good') {
    outcome(o, 'ran', expected);
    console.log('observer accepted the real callback verdict');
  } else {
    assert.equal(mode, 'bad', context);
    // An actual skipped startup run must not pass as an attributed callback run.
    const load = observe('load');
    genuine(load);
    approval(load);
    try {
      outcome(load, 'ran', expected);
      assert.fail(`${context}: skipped startup misread as an observed callback`);
    } catch (e) {
      if (!e.message.includes('native control status')) throw e;
      console.log('observer rejected the skipped startup as a callback verdict');
      process.exitCode = 1;
    }
  }
} else {
  const {When, Then} = require('@cucumber/cucumber');
  When(prefix + 'Shape checks a fixture with the read at {string}', {timeout: 115000}, function (mode) { this.result = observe(mode); });
  Then(prefix + 'genuine readiness reaches the real assertion with false instead of true', function () { genuine(this.result); });
  Then(prefix + 'the operator and durable results say the control {string} with observations', function (status, text) { outcome(this.result, status, JSON.parse(text)); });
  Then(prefix + 'the bounded skip identifies {string} at the read on line {int}, not the JSON.parse on line {int}', function (op, readLine, parseLine) { cause(this.result, op, readLine, parseLine); });
  Then(prefix + 'approving still requires a separate native approval of the published hash', function () { approval(this.result); });
  Then(prefix + 'the step-authoring guidance sent by Shape says', function (sentence) {
    assert.ok(this.result.instructions.includes(sentence), `${context}: Shape did not send the scenario-callback authoring guidance: ${sentence}`);
  });
}
