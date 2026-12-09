'use strict';
const assert = require('node:assert/strict');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const cp = require('node:child_process');
const slug = 'shape-title-never-cut-mid-phrase';
const harness = path.join(__dirname, 'observe_test.go.txt');
const test = 'TestTitleReplayObservation';
const promptPath = 'shape/prompts/shaper.md';

function run(implementations = []) {
  const root = process.cwd();
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'title-replay-'));
  try {
    const env = Object.fromEntries(Object.entries(process.env).filter(([k]) => !k.startsWith('KOGEN_ACCEPTANCE_')));
    const replacement = {[path.join(root, 'shape/title_replay_observation_test.go')]: harness};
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
    const result = cp.spawnSync(binary, ['-test.run', '^' + test + '$', '-test.timeout=60s'], {env: {...env, TITLE_REPLAY_OUT: output}, encoding: 'utf8', timeout: 70000, maxBuffer: 8 * 1024 * 1024});
    assert.equal(result.status, 0, `${test}: ${binary} -test.run ^${test}$ failed: ${result.error || ''}\n${result.stdout || ''}${result.stderr || ''}`);
    assert.ok(fs.existsSync(output), `${test}: ${binary} -test.run ^${test}$ absent, skipped or ran zero times; no observation file: ${result.stdout || ''}${result.stderr || ''}`);
    const data = JSON.parse(fs.readFileSync(output, 'utf8'));
    // The prompt is read from the tree under test, or from the overlaid file during a qualification.
    const prompt = implementations.map(i => i.files[promptPath]).filter(v => v !== undefined).length > 0 ? fs.readFileSync(path.join(dir, promptPath), 'utf8') : fs.readFileSync(path.join(root, promptPath), 'utf8');
    data.promptTitleLine = prompt.split('\n').find(l => l.startsWith('# <Title')) || '';
    return data;
  } finally {
    fs.rmSync(dir, {recursive: true, force: true});
  }
}

const asked = c => c.requests === 2 && c.errorReason === '' && c.firstOutput.startsWith('invalid submission:\n') &&
  c.firstOutput.includes('50 characters') && c.firstOutput.includes('complete imperative phrase');

const checks = {
  askedAgain(d) {
    assert.ok(asked(d.longCase), `the 80-character title was not returned to the planner with the 50-character limit and a request for a complete imperative phrase: ${JSON.stringify(d.longCase)}`);
  },
  neverPrefix(d) {
    assert.equal(d.long.length, 80, 'the recorded long title is not 80 characters');
    for (const [name, c] of [['longCase', d.longCase], ['exhausted', d.exhausted]]) {
      for (const key of ['title', 'retainedTitle']) {
        const t = c[key];
        assert.ok(!(t.length > 0 && t !== d.long && d.long.startsWith(t)), `${name}.${key} ${JSON.stringify(t)} is a cut of the long title`);
      }
    }
    assert.equal(d.exhausted.retainedTitle, d.long, `the title the planner kept sending was altered: ${JSON.stringify(d.exhausted)}`);
  },
  danglingReturned(d) {
    for (const k of ['the', 'of', 'and']) assert.ok(asked(d[k]), `the title ending in "${k}" was not returned to the planner the same way: ${JSON.stringify(d[k])}`);
  },
  nounAccepted(d, title) {
    const c = d.noun;
    assert.ok(c.exit === 0 && c.errorReason === '' && c.requests === 1 && c.refusals === 0 && c.title === title, `the title ${JSON.stringify(title)} was not accepted unchanged: ${JSON.stringify(c)}`);
  },
  completes(d) {
    const c = d.longCase;
    assert.ok(c.exit === 0 && c.errorReason === '' && c.requests === 2, `the shape did not complete after the planner repaired the title: ${JSON.stringify(c)}`);
  },
  subject(d, title) {
    assert.equal(d.valid, title, 'the recorded valid title is not the expected one');
    assert.equal(d.longCase.title, title, `the stored title is ${JSON.stringify(d.longCase.title)}, expected ${JSON.stringify(title)}`);
  },
  prompt(d) {
    const l = d.promptTitleLine;
    assert.ok(l.includes('50 characters') && /article/.test(l) && /preposition/.test(l) && /conjunction/.test(l), `shape/prompts/shaper.md title line does not state both conditions: ${JSON.stringify(l)}`);
  },
};

function qualify(mode) {
  assert.ok(['good', 'bad'].includes(mode), 'qualification requires good or bad');
  const controls = JSON.parse(fs.readFileSync(`.kogen/intents/${slug}/controls.json`, 'utf8'));
  const title = 'Explain the already-shaped Intent refusal';
  const valid = 'Add an is-even check';
  const list = [
    ['asked', d => checks.askedAgain(d)],
    ['prefix', d => checks.neverPrefix(d)],
    ['dangling', d => checks.danglingReturned(d)],
    ['noun', d => checks.nounAccepted(d, title)],
    ['completes', d => checks.completes(d)],
    ['subject', d => checks.subject(d, valid)],
    ['prompt', d => checks.prompt(d)],
  ];
  const rejects = data => list.filter(([, f]) => { try { f(data); return false; } catch (e) { return true; } }).map(x => x[0]);
  if (mode === 'good') {
    assert.deepStrictEqual(rejects(run([controls.correct])), [], 'the correct implementation must satisfy every expectation');
    console.log('observer accepted the correct implementation');
    return;
  }
  const expected = {'Title still cut': 'asked', 'Dangling ending accepted': 'dangling', 'Noun ending rejected': 'noun', 'Shape fails after one bad title': 'completes', 'Prompt unchanged': 'prompt'};
  assert.equal(controls.wrong.length, 5);
  for (const w of controls.wrong) {
    const got = rejects(run([controls.correct, w]));
    assert.ok(got.includes(expected[w.name]), `${w.name}: expected rejection by ${expected[w.name]}, got ${JSON.stringify(got)}`);
  }
  console.log('observer rejected all five wrong implementations');
  process.exitCode = 1;
}
module.exports = {run, checks, harness};
if (require.main === module) qualify(process.argv[2]);
