'use strict';
const assert = require('node:assert/strict');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const {spawnSync} = require('node:child_process');

const prefix = 'shape-report-skipped-wrong-control: ';
const test = 'TestObserveShapeWrongControl';
const driver = 'features/steps/shape-report-skipped-wrong-control__driver/observe_test.go.txt';
const noReport = 'the control run wrote no report (a step file may not load): ';
const linePrefix = 'Wrong-implementation control: ';
let work;

function run(command, args, options) {
  const r = spawnSync(command, args, {encoding: 'utf8', ...options});
  assert.equal(r.status, 0, `${test}: ${command} ${args.join(' ')} exited ${r.status}: ${r.error || ''}\n${r.stdout || ''}${r.stderr || ''}`);
}

function observe(mode) {
  const env = {...process.env, WRONG_CONTROL_CASE: mode};
  for (const k of Object.keys(env)) if (k.startsWith('KOGEN_ACCEPTANCE_')) delete env[k];
  if (!work) {
    work = fs.mkdtempSync(path.join(os.tmpdir(), 'shape-control-result-'));
    process.on('exit', () => fs.rmSync(work, {recursive: true, force: true}));
    const overlay = path.join(work, 'overlay.json');
    fs.writeFileSync(overlay, JSON.stringify({Replace: {[path.resolve('shape/wrong_control_acceptance_test.go')]: path.resolve(driver)}}));
    run('go', ['test', '-c', '-vet=off', '-overlay', overlay, '-o', path.join(work, 'shape.test'), './shape'], {env, timeout: 70000});
  }
  const out = path.join(work, 'observation.json');
  fs.rmSync(out, {force: true});
  const args = ['-test.run', `^${test}$`, '-test.count=1', '-test.timeout=30s'];
  run(path.join(work, 'shape.test'), args, {env: {...env, WRONG_CONTROL_OUT: out}, cwd: path.resolve('shape'), timeout: 35000});
  assert.ok(fs.existsSync(out), `${test}: shape.test ${args.join(' ')} exited 0 but wrote no observation (absent, skipped or not run)`);
  return JSON.parse(fs.readFileSync(out, 'utf8'));
}

function outcome(o, status) {
  assert.equal(o.exit, 0, `Shape: ${o.error}\n${o.log}`);
  assert.equal(o.error, '', 'Shape error');
  assert.ok(o.log.includes('Scenarios: 2 (2 fail now, 0 pass now)\n'), 'the ordinary readiness run did not reach its steps');
  assert.equal(o.launches, 1, 'native wrong-implementation control launches');
  assert.equal(o.scratch_gone, true, 'the original control checkout was disposable');
  assert.deepEqual(o.checks.map(c => c.event), ['unpassable_check'], 'native control events');
  const {event, ...c} = o.checks[0];
  assert.equal(c.status, status, `unpassable_check status: ${JSON.stringify(c)}`);
  assert.equal(c.ok, true, 'the optional control did not refuse this candidate');
  const retained = o.pass && o.pass.unpassable_check;
  assert.ok(retained, 'the final Shape pass record has no control result');
  // Compare the contract fields. Unrelated event or receipt metadata need not match.
  for (const k of ['status', 'ok', 'steps', 'skipped']) {
    assert.deepEqual(retained[k], c[k], `final Shape result ${k}`);
  }
  assert.ok(Array.isArray(c.steps), 'control steps must be an array');
  if (status === 'ran') assert.equal(c.skipped, undefined, 'a usable control report has no skip cause');
  const suffix = status === 'skipped' ? `skipped: ${c.skipped}` : `ran (${c.steps.length} observed step definitions)`;
  assert.deepEqual(o.log.split('\n').filter(s => s.startsWith(linePrefix)), [linePrefix + suffix], 'operator Shape result');
}

function cause(o, diagnostic, limit) {
  const reason = o.checks[0].skipped;
  assert.ok(typeof reason === 'string' && reason.startsWith(noReport + diagnostic), `bounded observed no-report cause: ${JSON.stringify(reason)}`);
  const excerpt = reason.slice(noReport.length);
  assert.ok([...excerpt].length <= limit && !/[\r\n]/.test(excerpt), `expected a single-line control excerpt of at most ${limit} characters: ${reason}`);
}

function observations(o, expected) {
  assert.deepEqual(o.checks[0].steps, expected, 'observed step verdicts in control order');
}

function approval(o) {
  assert.equal(o.approval_absent, true, 'Shape must not approve');
  assert.equal(o.approve_exit, 0, 'separate native Approve must still succeed');
  assert.match(o.pass.package_sha256, /^[0-9a-f]{64}$/);
  assert.equal(o.approval.sha256, o.pass.package_sha256, 'native approval is bound to the published package');
  assert.equal(o.approval.approver, 'Fixture');
}

// Use the real Shape fixture, supplying only the three reporting projections
// that are missing on the baseline. Do not make up a diagnostic, verdict,
// subprocess observation or approval. Acceptance itself does no projection.
function qualify(which) {
  const diagnostic = 'TypeError: Cannot convert object to primitive value at JSON.parse';
  const known = [
    {step: 'acceptance.feature line 4: Then is-even: it is even', definition: 'features/steps/is-even__steps.js line 5', pattern: 'is-even: it is even', verdict: 'stand_in_used'},
    {step: 'acceptance.feature line 7: Then is-even: it is not even', definition: 'features/steps/is-even__steps.js line 6', pattern: 'is-even: it is not even', verdict: 'stand_in_used'},
  ];
  function project(o) {
    const {event, ...c} = o.checks[0];
    c.status = c.skipped ? 'skipped' : 'ran';
    const suffix = c.skipped ? `skipped: ${c.skipped}` : `ran (${c.steps.length} observed step definitions)`;
    o.checks[0] = {event, ...c};
    o.pass.unpassable_check = {...c};
    o.log = o.log.split('\n').filter(line => !line.startsWith(linePrefix)).join('\n') + linePrefix + suffix + '\n';
    return o;
  }
  function altered(o, fields) {
    return {...o, checks: [{...o.checks[0], ...fields}]};
  }
  const load = project(observe('load'));
  const normal = project(observe('normal'));
  for (const [o, status, expected] of [[load, 'skipped', []], [normal, 'ran', known]]) {
    outcome(o, status);
    if (status === 'skipped') cause(o, diagnostic, 200);
    observations(o, expected);
    approval(o);
  }
  if (which === 'good') return;
  assert.equal(which, 'bad');
  assert.throws(() => outcome({...load, pass: {...load.pass, unpassable_check: undefined}}, 'skipped'), /no control result/);
  assert.throws(() => outcome({...load, log: load.log.split('\n').filter(line => !line.startsWith(linePrefix)).join('\n')}, 'skipped'), /operator Shape result/);
  assert.throws(() => cause(altered(load, {skipped: noReport + 'step load failed'}), diagnostic, 200), /bounded observed no-report cause/);
  assert.throws(() => cause(altered(load, {skipped: noReport + diagnostic + 'x'.repeat(200)}), diagnostic, 200), /at most 200 characters/);
  assert.throws(() => observations(altered(normal, {steps: known.slice().reverse()}), known), /observed step verdicts/);
  assert.throws(() => approval({...load, approval_absent: false}), /must not approve/);
  observations(altered(load, {steps: known}), []);
}

if (require.main === module) {
  const which = process.argv[2];
  try {
    qualify(which);
    console.log('observer accepted');
  } catch (e) {
    if (which !== 'bad' || !e.message.startsWith('observed step verdicts in control order')) throw e;
    console.log('observer rejected a skipped control with observations');
    process.exitCode = 1;
  }
} else {
  const {When, Then} = require('@cucumber/cucumber');
  When(prefix + 'Shape checks the generated steps in the {string} fixture', {timeout: 118000}, function (mode) { this.wrongControl = observe(mode); });
  Then(prefix + 'the operator result and durable records say the control {string}', function (status) { outcome(this.wrongControl, status); });
  Then(prefix + 'the skip retains the no-report cause {string} within the {int} character excerpt', function (diagnostic, limit) { cause(this.wrongControl, diagnostic, limit); });
  Then(prefix + 'the retained control steps are', function (text) { observations(this.wrongControl, JSON.parse(text)); });
  Then(prefix + 'publication still requires separate native approval', function () { approval(this.wrongControl); });
}
