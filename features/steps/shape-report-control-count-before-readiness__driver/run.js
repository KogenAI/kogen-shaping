'use strict';
const assert = require('node:assert/strict');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const {spawnSync} = require('node:child_process');

const test = 'TestControlCountSubmissionObservation';
let compiled;
function env(extra) {
  return {...Object.fromEntries(Object.entries(process.env).filter(([k]) => !k.startsWith('KOGEN_ACCEPTANCE_'))), ...extra};
}

function checked(command, args, options) {
  const run = spawnSync(command, args, {encoding: 'utf8', ...options});
  const detail = `${test}: ${command} ${args.join(' ')} exited ${run.status}; ${run.error || run.signal || ''}\n${run.stdout || ''}${run.stderr || ''}`;
  assert.equal(run.status, 0, detail);
  return {run, detail};
}

function build() {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'shape-control-count-'));
  process.on('exit', () => fs.rmSync(dir, {recursive: true, force: true}));
  const source = path.join(dir, 'observe_test.go');
  const overlay = path.join(dir, 'overlay.json');
  const bin = path.join(dir, 'shape.test');
  fs.copyFileSync(path.join(__dirname, 'observe_test.go.txt'), source);
  fs.writeFileSync(overlay, JSON.stringify({Replace: {[path.resolve('shape/control_count_observation_test.go')]: source}}));
  checked('go', ['test', '-c', '-vet=off', '-overlay', overlay, '-o', bin, './shape'], {env: env(), timeout: 70000});
  return {dir, bin};
}

function run(validity, wrong) {
  const {dir, bin} = compiled ||= build();
  const out = path.join(dir, 'observation.json');
  fs.rmSync(out, {force: true});
  const args = ['-test.run', `^${test}$`, '-test.v', '-test.count=1', '-test.timeout=33s'];
  const {run, detail} = checked(bin, args, {cwd: path.resolve('shape'), timeout: 37000,
    env: env({SHAPE_CAP_OUT: out, SHAPE_CAP_VALIDITY: validity, SHAPE_CAP_WRONG: String(wrong)})});
  const passes = run.stdout.split('\n').filter(line => line.startsWith(`--- PASS: ${test} `));
  assert.equal(passes.length, 1, `${detail}\nExpected one passing observation, not an absent or skipped test`);
  assert.ok(fs.existsSync(out), `${detail}\nNo submission observation was written`);
  return JSON.parse(fs.readFileSync(out, 'utf8'));
}

function observe(actual, expected) {
  assert.deepEqual(actual, expected, `${test} in ./shape: submission observations for ${expected.wrong_in_manifest} wrong implementations`);
}

module.exports = {run, observe};
