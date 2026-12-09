'use strict';
const assert = require('node:assert/strict');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const cp = require('node:child_process');
const slug = 'fix-held-kogen-shaping-d4e7a6d';
const harness = path.join(__dirname, 'observe_test.go.txt');
const test = 'TestFailingInvariantObservation';

function run(implementations = []) {
  const root = process.cwd();
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'failing-invariant-'));
  try {
    const env = Object.fromEntries(Object.entries(process.env).filter(([k]) => !k.startsWith('KOGEN_ACCEPTANCE_')));
    const replacement = {[path.join(root, 'shape/failing_invariant_observation_test.go')]: harness};
    // Qualification overlays never edit the checkout, and Go compiles the final supplied harness bytes.
    for (const impl of implementations) {
      for (const [p, v] of Object.entries(impl.files)) {
        const dest = path.join(dir, p);
        fs.mkdirSync(path.dirname(dest), {recursive: true});
        if (typeof v === 'string') fs.writeFileSync(dest, v);
        else {
          if (!fs.existsSync(dest)) fs.copyFileSync(path.join(root, p), dest);
          cp.execFileSync('git', ['apply', '-'], {cwd: dir, input: v.patch, env, stdio: ['pipe', 'pipe', 'pipe']});
        }
        replacement[path.join(root, p)] = dest;
      }
    }
    const overlay = path.join(dir, 'overlay.json');
    const binary = path.join(dir, 'shape.test');
    const output = path.join(dir, 'observation.json');
    fs.writeFileSync(overlay, JSON.stringify({Replace: replacement}));
    const args = ['test', '-c', '-vet=off', '-overlay', overlay, '-o', binary, './shape'];
    // A cold module and build cache needs time to download and compile; a warm one takes seconds.
    const built = cp.spawnSync('go', args, {env, encoding: 'utf8', timeout: 280000, maxBuffer: 8 * 1024 * 1024});
    assert.equal(built.status, 0, `${test}: go ${args.join(' ')} failed: ${built.error || ''}\n${built.stdout || ''}${built.stderr || ''}`);
    const result = cp.spawnSync(binary, ['-test.run', '^' + test + '$', '-test.timeout=60s'], {env: {...env, FAILING_INVARIANT_OUT: output}, encoding: 'utf8', timeout: 70000, maxBuffer: 8 * 1024 * 1024});
    assert.equal(result.status, 0, `${test}: ${binary} -test.run ^${test}$ failed: ${result.error || ''}\n${result.stdout || ''}${result.stderr || ''}`);
    assert.ok(fs.existsSync(output), `${test}: ${binary} -test.run ^${test}$ absent, skipped or ran zero times; no observation file: ${result.stdout || ''}${result.stderr || ''}`);
    return JSON.parse(fs.readFileSync(output, 'utf8'));
  } finally {
    fs.rmSync(dir, {recursive: true, force: true});
  }
}

const checks = {
  exit(data, code) {
    assert.ok(data.exit === code && data.errorExit === code, `the shaping exit was ${data.exit} (error exit ${data.errorExit}), expected ${code}: ${JSON.stringify(data.detail || data.error || '')}`);
  },
  requests(data, n) {
    assert.equal(data.requests, n, `the shaper received ${data.requests} requests, expected ${n}`);
  },
  notReady(data, text) {
    assert.ok(data.reason === 'not_ready' && String(data.detail).includes(text), `the shaping did not end with intent/not_ready: ${text}: ${JSON.stringify([data.class, data.reason, data.detail, data.error])}`);
  },
  line(data, line) {
    assert.ok((data.lines || []).includes(line), `the not-ready output has no line ${JSON.stringify(line)}: ${JSON.stringify(data.lines)}`);
  },
  modelExists(data) {
    assert.ok(data.modelExists === true, 'the model file .kogen/intents/is-even/model.qnt does not exist after the shaping');
  },
};

function qualify(mode) {
  assert.ok(['good', 'bad'].includes(mode), 'qualification requires good or bad');
  const controls = JSON.parse(fs.readFileSync(`.kogen/intents/${slug}/controls.json`, 'utf8'));
  const list = [
    ['exit', d => checks.exit(d, 1)],
    ['requests', d => checks.requests(d, 3)],
    ['not-ready', d => checks.notReady(d, 'the Intent is not ready to build')],
    ['line', d => checks.line(d, 'model.qnt: invariant NeverNegative violated (seed 7)')],
    ['model', d => checks.modelExists(d)],
  ];
  const rejects = data => list.filter(([, f]) => { try { f(data); return false; } catch (e) { return true; } }).map(x => x[0]);
  if (mode === 'good') {
    assert.deepStrictEqual(rejects(run([controls.correct])), [], 'the correct implementation must satisfy every expectation');
    console.log('observer accepted the correct implementation');
    return;
  }
  const expected = {'Retry budget cut to two': 'requests', 'Exit code changed': 'exit', 'Readiness problems dropped': 'line'};
  assert.equal(controls.wrong.length, 3);
  for (const w of controls.wrong) {
    const got = rejects(run([controls.correct, w]));
    assert.ok(got.includes(expected[w.name]), `${w.name}: expected rejection by ${expected[w.name]}, got ${JSON.stringify(got)}`);
  }
  console.log('observer rejected all three wrong implementations');
  process.exitCode = 1;
}
module.exports = {run, checks, harness};
if (require.main === module) qualify(process.argv[2]);
