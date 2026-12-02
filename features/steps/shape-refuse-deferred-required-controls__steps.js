'use strict';
const assert = require('node:assert/strict');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const {spawnSync} = require('node:child_process');

const prefix = 'shape-refuse-deferred-required-controls: ';
const test = 'TestObserveRequiredShapeControls';
const driver = 'features/steps/shape-refuse-deferred-required-controls__driver/observe_test.go.txt';
let fixture;

function run(command, args, options) {
  const r = spawnSync(command, args, {encoding: 'utf8', ...options});
  const label = `${test}: ${command} ${args.join(' ')} (cwd ${options.cwd || process.cwd()}) exited ${r.status}`;
  assert.equal(r.status, 0, `${label}: ${r.error || ''}\n${r.stdout || ''}${r.stderr || ''}`);
  return label;
}

function observe(mode, authority) {
  const env = {...process.env};
  for (const k of Object.keys(env)) if (k.startsWith('KOGEN_ACCEPTANCE_')) delete env[k];
  // Do not inherit the outer Shape verifier's Node preloads into the fixture.
  delete env.NODE_OPTIONS;
  if (!fixture) {
    const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'required-controls-'));
    process.once('exit', () => fs.rmSync(dir, {recursive: true, force: true}));
    const overlay = path.join(dir, 'overlay.json');
    const bin = path.join(dir, 'shape.test');
    fs.writeFileSync(overlay, JSON.stringify({Replace: {[path.resolve('shape/zz_required_shape_controls_test.go')]: path.resolve(driver)}}));
    run('go', ['test', '-c', '-vet=off', '-overlay', overlay, '-o', bin, './shape'], {env, timeout: 75000});
    fixture = {bin, dir};
  }
  const out = path.join(fixture.dir, 'observation.json');
  fs.rmSync(out, {force: true});
  const label = run(fixture.bin, ['-test.run', `^${test}$`, '-test.count=1', '-test.timeout=30s'], {
    cwd: path.resolve('shape'), timeout: 35000,
    env: {...env, SHAPE_CONTROLS_CASE: mode, SHAPE_CONTROLS_AUTHORITY: authority, SHAPE_CONTROLS_OUT: out},
  });
  assert.ok(fs.existsSync(out), `${label} but wrote no observation: test absent, skipped or not run`);
  return {o: JSON.parse(fs.readFileSync(out, 'utf8')), label};
}

function agreement({o, label}) {
  assert.equal(o.exact_request, true, `${label}: contract review did not see the exact request`);
  assert.equal(o.exact_intent, true, `${label}: contract review did not see the exact candidate Intent`);
  assert.deepEqual(o.review?.map(r => r.result), ['clean'], `${label}: contract review did not agree`);
  assert.deepEqual(o.properties?.flatMap(p => p.properties.map(r => r.evidenced)), [true], `${label}: review did not count the observable property`);
}

function disposition({o, label}, status) {
  const ready = status === 'ready';
  assert.deepEqual([o.exit, o.ready, o.ready_card], [ready ? 0 : 1, ready, ready], `${label}: expected Shape ${status}, got ${JSON.stringify(o.controls)}`);
  if (ready) {
    assert.equal(o.refusal, null, `${label}: ready package has a draft refusal`);
    assert.equal(o.refusals, null, `${label}: ready package had a contract refusal`);
    assert.match(o.feedback, /Readiness observations/, `${label}: the unchanged baseline red did not take the native acknowledgment route`);
  } else {
    assert.equal(o.refusal?.gate, 'contract_review', `${label}: refusal did not use the existing package gate`);
  }
}

function problem({o, label}, text) {
  assert.ok(o.feedback.includes(text), `${label}: submit feedback did not name ${text}`);
  assert.ok(o.refusal?.problems.some(p => p.includes(text)), `${label}: draft refusal did not retain ${text}`);
  assert.ok(o.refusals?.some(r => r.problems.some(p => p.includes(text))), `${label}: submission_refused did not retain ${text}`);
  assert.ok(o.controls?.[0]?.problems.some(p => p.includes(text)), `${label}: wrong_implementation_check did not retain ${text}`);
}

function executions({o, label}, result, trace) {
  assert.deepEqual(o.controls?.map(c => [c.result, c.runs]), [[result, trace.length]], `${label}: wrong_implementation_check outcome and native run count`);
  assert.deepEqual(o.runs || [], trace, `${label}: completed Cucumber processes and exit statuses`);
  assert.equal(o.controls[0].package, o.review[0].package, `${label}: control evidence is for another package`);
}

function deferral({o, label}, reason) {
  const [row] = o.controls;
  assert.equal(row.controls, 'deferred', `${label}: deferral was relabeled as execution`);
  assert.equal(row.controls_reason, reason, `${label}: deferral reason was not retained`);
}

function witnesses({o, label}, expected) {
  const evidence = o.controls[0].controls;
  assert.deepEqual(evidence.map(c => [c.name, c.scenario, c.step, c.failed_step]), expected, `${label}: observed wrong control witnesses`);
  for (const c of evidence) {
    assert.match(c.assertion, /Expected values to be strictly equal:/, `${label}: wrong control ${c.name} did not fail the intended assertion`);
    assert.match(c.location, /^features\/steps\/is-even__steps\.js:\d+:\d+$/, `${label}: assertion did not come from the declared step file`);
  }
}

if (require.main === module) {
  const mode = process.argv[2];
  const complete = observe('complete', 'request');
  const feature = '.kogen/intents/is-even/acceptance.feature';
  const trace = [`0 ${feature}`, `1 ${feature}:5`, `1 ${feature}:2`];
  agreement(complete);
  disposition(complete, 'ready');
  executions(complete, 'clean', trace);
  witnesses(complete, [
    ['always-even', 'Odd numbers', 'Then is-even: it is not even', 'Then is-even: it is not even'],
    ['always-odd', 'Even numbers', 'Then is-even: it is even', 'Then is-even: it is even'],
  ]);
  if (mode === 'good') {
    const invalid = observe('malformed', 'permitted');
    agreement(invalid);
    disposition(invalid, 'not ready');
    problem(invalid, 'with a reason that is not blank');
    executions(invalid, 'refused', []);
    console.log('Observer accepted real qualification and refusal evidence.');
  } else if (mode === 'bad') {
    // Keep the real Shape event but remove one independent process observation.
    const missingRun = {...complete, o: {...complete.o, runs: complete.o.runs.slice(0, -1)}};
    try {
      executions(missingRun, 'clean', trace);
    } catch (e) {
      if (!e.message.includes('completed Cucumber processes and exit statuses')) throw e;
      console.log('Observer rejected a run count unsupported by execution evidence.');
      process.exitCode = 1;
    }
  } else {
    throw new Error('expected good or bad observer control');
  }
} else {
  const {When, Then} = require('@cucumber/cucumber');
  When(prefix + 'native Shape checks {string} controls under the {string} contract', {timeout: 118000}, function (mode, authority) { this.observed = observe(mode, authority); });
  Then(prefix + 'the exact request and Intent reach contract agreement', function () { agreement(this.observed); });
  Then(prefix + 'the package is {string}', function (status) { disposition(this.observed, status); });
  Then(prefix + 'the refusal names {string}', function (text) { problem(this.observed, text); });
  Then(prefix + 'the native {string} record agrees with these finished control runs', function (result, text) { executions(this.observed, result, JSON.parse(text)); });
  Then(prefix + 'the deferral retains {string}', function (reason) { deferral(this.observed, reason); });
  Then(prefix + 'each named wrong patch fails its declared assertion', function (text) { witnesses(this.observed, JSON.parse(text)); });
}
