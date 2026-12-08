'use strict';
const assert = require('node:assert/strict');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const cp = require('node:child_process');
const slug = 'shape-accepts-round-with-only-advisory-notes';
const harness = path.join(__dirname, 'observe_test.go.txt');
const test = 'TestAdvisoryRoundObservation';

function run(implementations = []) {
  const root = process.cwd();
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'advisory-round-'));
  try {
    const env = Object.fromEntries(Object.entries(process.env).filter(([k]) => !k.startsWith('KOGEN_ACCEPTANCE_')));
    const replacement = {[path.join(root, 'shape/advisory_round_observation_test.go')]: harness};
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
    const result = cp.spawnSync(binary, ['-test.run', '^' + test + '$', '-test.timeout=60s'], {env: {...env, ADVISORY_ROUND_OUT: output}, encoding: 'utf8', timeout: 70000, maxBuffer: 8 * 1024 * 1024});
    assert.equal(result.status, 0, `${test}: ${binary} -test.run ^${test}$ failed: ${result.error || ''}\n${result.stdout || ''}${result.stderr || ''}`);
    assert.ok(fs.existsSync(output), `${test}: ${binary} -test.run ^${test}$ absent, skipped or ran zero times; no observation file: ${result.stdout || ''}${result.stderr || ''}`);
    const data = JSON.parse(fs.readFileSync(output, 'utf8'));
    assert.deepStrictEqual(Object.keys(data).sort(), ['notes', 'plain'], `${test}: ${binary} -test.run ^${test}$ missing scripted cases`);
    assert.deepStrictEqual([data.notes.length, data.plain.length], [2, 3], `${test}: the scripted cases did not submit every round`);
    return data;
  } finally {
    fs.rmSync(dir, {recursive: true, force: true});
  }
}

function roundOf(data, name, n) {
  const r = data[name] && data[name][n - 1];
  assert.ok(r, `the "${name}" case has no round ${n}`);
  return r;
}
const checks = {
  ready(data, name, n) {
    const r = roundOf(data, name, n);
    assert.ok(r.ready && !r.observations, `the "${name}" case round ${n} was not accepted as ready: ${JSON.stringify(r.text.slice(0, 300))}`);
  },
  notReady(data, name, n) {
    const r = roundOf(data, name, n);
    assert.ok(!r.ready && r.observations && r.text.includes('Inspect whether fixtures, inputs and commands reached the intended behavior'),
      `the "${name}" case round ${n} was accepted or did not return the readiness observations: ${JSON.stringify(r.text.slice(0, 300))}`);
  },
  startsWith(data, name, n, text) {
    const r = roundOf(data, name, n);
    assert.ok(r.text.startsWith(text), `the "${name}" case round ${n} reply does not start with ${JSON.stringify(text)}: ${JSON.stringify(r.text.slice(0, 300))}`);
  },
};

function qualify(mode) {
  assert.ok(['good', 'bad'].includes(mode), 'qualification requires good or bad');
  const controls = JSON.parse(fs.readFileSync(`.kogen/intents/${slug}/controls.json`, 'utf8'));
  const feature = fs.readFileSync(`.kogen/intents/${slug}/acceptance.feature`, 'utf8');
  const P = slug + ': ';
  const list = [];
  for (const m of feature.matchAll(new RegExp('(?:Then|And) ' + P + 'the "([^"]+)" case round (\\d+) is accepted as ready', 'g'))) {
    list.push([`ready:${m[1]}:${m[2]}`, d => checks.ready(d, m[1], +m[2])]);
  }
  for (const m of feature.matchAll(new RegExp('(?:Then|And) ' + P + 'the "([^"]+)" case round (\\d+) is not accepted and returns the readiness observations', 'g'))) {
    list.push([`pending:${m[1]}:${m[2]}`, d => checks.notReady(d, m[1], +m[2])]);
  }
  for (const m of feature.matchAll(new RegExp('(?:Then|And) ' + P + 'the "([^"]+)" case round (\\d+) reply starts with\\s+"""\\n([\\s\\S]*?)\\n\\s*"""', 'g'))) {
    list.push([`starts:${m[1]}:${m[2]}`, d => checks.startsWith(d, m[1], +m[2], m[3].split('\n').map(l => l.trim()).join('\n'))]);
  }
  assert.deepStrictEqual(list.map(x => x[0]).sort(), ['pending:plain:2', 'ready:notes:2', 'ready:plain:3', 'starts:notes:2'], 'qualification must consume every feature expectation');
  const rejects = data => list.filter(([, f]) => { try { f(data); return false; } catch (e) { return true; } }).map(x => x[0]);
  if (mode === 'good') {
    const data = run([controls.correct]);
    assert.deepStrictEqual(rejects(data), [], 'the correct implementation must satisfy every expectation');
    console.log('observer accepted the correct implementation');
    return;
  }
  const expected = {'Notes ignored': 'ready:notes:2', 'Red accepted without notes': 'pending:plain:2', 'Notes dropped from the reply': 'starts:notes:2'};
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
