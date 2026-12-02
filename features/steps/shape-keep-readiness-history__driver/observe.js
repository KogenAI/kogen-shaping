'use strict';
const assert = require('node:assert/strict');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const {spawnSync} = require('node:child_process');
const test = 'TestShapeReadinessHistoryObservation';
const label = `${test} (./shape)`;

function run() {
  const tmp = fs.mkdtempSync(path.join(os.tmpdir(), 'shape-history-'));
  try {
    const overlay = path.join(tmp, 'overlay.json');
    const binary = path.join(tmp, 'shape.test');
    const output = path.join(tmp, 'observation.json');
    fs.writeFileSync(overlay, JSON.stringify({Replace: {
      [path.resolve('shape/shape_history_observation_test.go')]: path.join(__dirname, 'observe_test.go.txt')
    }}));
    const env = Object.fromEntries(Object.entries(process.env).filter(([key]) => !key.startsWith('KOGEN_ACCEPTANCE_')));
    function exec(cmd, args, timeout) {
      const r = spawnSync(cmd, args, {env: {...env, SHAPE_HISTORY_OBSERVATION: output}, timeout, encoding: 'utf8'});
      assert.equal(r.status, 0, `${label}: ${cmd} ${args.join(' ')} exited ${r.status}: ${r.error || ''}\n${r.stdout || ''}${r.stderr || ''}`);
      return r;
    }
    exec('go', ['test', '-c', '-vet=off', '-overlay', overlay, '-o', binary, './shape'], 58000);
    const r = exec(binary, ['-test.run', `^${test}$`, '-test.timeout=37s'], 40000);
    assert.ok(fs.existsSync(output), `${label}: ${binary} exited ${r.status} without an observation; test absent, skipped or ran zero times\n${r.stdout}${r.stderr}`);
    return JSON.parse(fs.readFileSync(output, 'utf8'));
  } finally {
    fs.rmSync(tmp, {recursive: true, force: true});
  }
}

function evidence(text, root) {
  const ref = /^Evidence: (.+)$/m.exec(text || '')?.[1];
  const prefix = root + path.sep;
  return ref?.startsWith(prefix) ? ref.slice(prefix.length).split(path.sep).join('/') : ref;
}

function baseline(body) {
  return /^Checked baseline: ([0-9a-f]{64})$/m.exec(body || '')?.[1];
}

function history(o, original, corrected) {
  assert.equal(o.sessions, 1, `${label}: expected one external shaping session`);
  assert.deepEqual(o.native, [0, 0, 0], `${label}: native requests changed or did not stay at zero`);
  assert.equal(o.feedback.length, 3, `${label}: expected both checked submissions and the acknowledgment`);
  const first = evidence(o.briefs[0], o.root);
  const second = evidence(o.feedback[2], o.root);
  for (const ref of [first, second]) {
    assert.match(ref || '', /^\.kogen\/local\/shaping\/is-even\/observations-[^/]+\.txt$/, `${label}: missing reference in the existing evidence directory`);
  }
  assert.notEqual(first, second, `${label}: two readiness observations share one evidence reference`);
  assert.deepEqual(Object.keys(o.before), [first], `${label}: expected the original observation before correction`);
  assert.deepEqual(Object.keys(o.after).sort(), [first, second].sort(), `${label}: expected exactly the two observed files after acknowledgment`);
  assert.equal(o.after[first], o.before[first], `${label}: the earlier evidence bytes were replaced`);
  assert.notEqual(o.after[first], o.after[second], `${label}: the two evidence files contain the same bytes`);
  for (const [ref, scenario] of [[first, original], [second, corrected]]) {
    const body = o.after[ref];
    assert.equal(evidence(body, o.root), ref, `${label}: ${scenario} names the wrong evidence file in its body`);
    assert.ok(body.includes(`assertion failed in scenario ${scenario}\n`), `${label}: wrong evidence bytes for ${scenario}`);
    assert.ok(baseline(body), `${label}: missing inspected baseline for ${scenario}`);
  }
  assert.notEqual(baseline(o.after[first]), baseline(o.after[second]), `${label}: expected different checked packages`);
}

function current(o, corrected) {
  const second = evidence(o.feedback[2], o.root);
  assert.equal(o.reviews?.[1]?.path, second, `${label}: corrected contract review names the wrong observation`);
  assert.equal(o.exit, 0, `${label}: exact acknowledgment did not finish Shape: ${o.shapeError || ''}`);
  assert.ok(o.after[second] && o.briefs[2].includes(o.after[second]), `${label}: the current contract review did not receive the corrected observation bytes`);
  assert.ok(o.feedback[2].includes(o.after[second]), `${label}: acknowledgment feedback did not describe the corrected observation bytes`);
  assert.equal(o.runs, 3, `${label}: expected a runner self-check and two observations, with no third observation on acknowledgment`);
  assert.deepEqual(o.reused.map(e => [e.package, e.path]), [[baseline(o.after[second]), second]], `${label}: exact acknowledgment did not reuse the corrected evidence`);
  assert.deepEqual(o.readiness.scenarios.map(s => s.name), [corrected, 'Odd numbers'], `${label}: published readiness is not for the correction`);
  assert.equal(o.readiness.sha256, baseline(o.after[second]), `${label}: published readiness hash is not the corrected observation's baseline`);
  assert.ok(o.published.includes(`Scenario: ${corrected}\n`), `${label}: the correction was not published`);
}

function refusal(o, original) {
  const first = evidence(o.briefs[0], o.root);
  assert.deepEqual(o.reviews.map(e => [e.result, e.package]), [['refused', baseline(o.after[first])], ['clean', o.readiness.sha256]], `${label}: wrong review outcomes or package bindings`);
  assert.equal(o.reviews[0].path, first, `${label}: original review points to another observation`);
  assert.deepEqual(o.refusals.map(e => [e.attempt, e.gate, e.path]), [[1, 'contract_review', first]], `${label}: original contract refusal points to another observation`);
  assert.ok(o.feedback[1].includes('Contract check: 1 acceptance expectation(s) contradict'), `${label}: first round did not receive the original contract refusal`);
  assert.ok(o.refusals[0].problems[0].includes(original), `${label}: original refusal lost the original scenario`);
}

module.exports = {run, history, current, refusal};
