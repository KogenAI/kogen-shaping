'use strict';
const assert = require('node:assert/strict');
const crypto = require('node:crypto');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const cp = require('node:child_process');

const harness = path.join(__dirname, 'observe_test.go.txt');
const test = 'TestEvidenceManifestObservation';
const sha = (s) => crypto.createHash('sha256').update(s).digest('hex');

function cleanEnv(extra) {
  const env = Object.fromEntries(Object.entries(process.env).filter(([k]) => !k.startsWith('KOGEN_ACCEPTANCE_')));
  return {...env, ...extra};
}

// goObservations runs the component harness (scripted provider and executor, no network) once.
function goObservations() {
  const root = process.cwd();
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'evidence-go-'));
  try {
    const env = cleanEnv({});
    const overlay = path.join(dir, 'overlay.json');
    const binary = path.join(dir, 'shape.test');
    const output = path.join(dir, 'observation.json');
    fs.writeFileSync(overlay, JSON.stringify({Replace: {[path.join(root, 'shape/evidence_manifest_observation_test.go')]: harness}}));
    const args = ['test', '-c', '-vet=off', '-overlay', overlay, '-o', binary, './shape'];
    const built = cp.spawnSync('go', args, {env, encoding: 'utf8', timeout: 70000, maxBuffer: 8 * 1024 * 1024});
    assert.equal(built.status, 0, `${test}: go ${args.join(' ')} failed: ${built.error || ''}\n${built.stdout || ''}${built.stderr || ''}`);
    const r = cp.spawnSync(binary, ['-test.run', '^' + test + '$', '-test.timeout=40s'], {env: {...env, SRC_OUT: output}, encoding: 'utf8', timeout: 45000, maxBuffer: 8 * 1024 * 1024});
    assert.equal(r.status, 0, `${test}: ${binary} failed or ran zero times: ${r.error || ''}\n${r.stdout || ''}${r.stderr || ''}`);
    assert.ok(fs.existsSync(output), `${test}: no observation file; test absent, skipped or ran zero times`);
    return JSON.parse(fs.readFileSync(output, 'utf8'));
  } finally {
    fs.rmSync(dir, {recursive: true, force: true});
  }
}

function git(cwd, args) {
  const r = cp.spawnSync('git', ['-c', 'user.name=Fixture', '-c', 'user.email=fixture@example.invalid', '-c', 'commit.gpgsign=false', ...args], {cwd, encoding: 'utf8'});
  assert.equal(r.status, 0, `git ${args.join(' ')}: ${r.stderr}`);
}

function spawnGit(project) {
  git(project, ['init', '-q']);
  git(project, ['add', '-A']);
  git(project, ['commit', '-qm', 'fixture project']);
}

// cliObservations drives the built standalone command; no provider is configured, so only a
// refusal before any model call can name an attachment problem.
function cliObservations() {
  const root = process.cwd();
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'evidence-cli-'));
  try {
    const binary = path.join(dir, 'kogen-shape');
    const built = cp.spawnSync('go', ['build', '-o', binary, './cmd/kogen-shape'], {cwd: root, env: cleanEnv({}), encoding: 'utf8', timeout: 100000});
    assert.equal(built.status, 0, `go build ./cmd/kogen-shape failed: ${built.stderr}`);
    const project = path.join(dir, 'checkout');
    const home = path.join(dir, 'home');
    fs.mkdirSync(path.join(project, '.kogen/local/evidence/run-1/learner'), {recursive: true});
    fs.mkdirSync(home);
    fs.writeFileSync(path.join(project, '.gitignore'), '.kogen/local/\n');
    fs.writeFileSync(path.join(project, 'README.md'), '# Calc\n');
    fs.writeFileSync(path.join(project, '.kogen/project.yaml'), "version: 1\ncommands:\n  checks: [{name: unit, run: 'true'}]\n  acceptance: {run: 'true', steps_dir: features/steps}\n");
    fs.writeFileSync(path.join(project, '.kogen/models.yaml'), 'models:\n  shape: {provider: chatgpt, model: gpt-6.1-sol, effort: high}\n');
    spawnGit(project);
    const answers = 'learner answer: 42\n';
    fs.writeFileSync(path.join(project, '.kogen/local/evidence/run-1/learner/answers.txt'), answers);
    const manifestRel = '.kogen/local/evidence/run-1/manifest.json';
    const writeManifest = (files) => {
      const doc = JSON.stringify({row: 'row-synthetic', files});
      fs.writeFileSync(path.join(project, manifestRel), doc);
      return sha(doc);
    };
    const run = (extra) => {
      const env = cleanEnv({HOME: home});
      delete env.KOGEN_PROVIDER_URL;
      const r = cp.spawnSync(binary, ['--project', project, '--slug', 'abc', '--request', '-', ...extra], {input: 'Add calc.is_even(n).\n', env, encoding: 'utf8', timeout: 20000});
      let doc = null;
      try { doc = JSON.parse(r.stdout); } catch (e) { /* reported as a missing document */ }
      return {status: r.status, doc, lines: r.stdout.split('\n').filter(Boolean).length};
    };
    const good = writeManifest({'learner/answers.txt': sha(answers)});
    const noDigest = run(['--evidence-manifest', manifestRel]);
    const noManifest = run(['--evidence-manifest-sha256', good]);
    const malformed = run(['--evidence-manifest', manifestRel, '--evidence-manifest-sha256', 'ABC']);
    const wrong = run(['--evidence-manifest', manifestRel, '--evidence-manifest-sha256', '0'.repeat(64)]);
    const gone = writeManifest({'learner/answers.txt': sha(answers), 'learner/gone.txt': sha('gone')});
    const missing = run(['--evidence-manifest', manifestRel, '--evidence-manifest-sha256', gone]);
    const err = (r) => (r.doc && typeof r.doc.error === 'string' ? r.doc.error : '');
    const usage = (r, ...flags) => r.status === 2 && r.doc && r.doc.exit_code === 2 && r.doc.intent === null && flags.every((f) => err(r).includes(f));
    return {
      'manifest-without-digest': usage(noDigest, '--evidence-manifest', '--evidence-manifest-sha256'),
      'digest-without-manifest': usage(noManifest, '--evidence-manifest', '--evidence-manifest-sha256'),
      'malformed-digest': usage(malformed, '--evidence-manifest-sha256'),
      'wrong-digest': wrong.status === 1 && wrong.doc.exit_code === 1 && wrong.doc.intent === null && err(wrong).includes('shape/evidence_') && err(wrong).includes(manifestRel),
      'missing-file': missing.status === 1 && err(missing).includes('shape/evidence_') && err(missing).includes('learner/gone.txt'),
      'one-json-line': [noDigest, noManifest, malformed, wrong, missing].every((r) => r.lines === 1),
    };
  } finally {
    fs.rmSync(dir, {recursive: true, force: true});
  }
}

const ran = {};
function observed(name, source) {
  if (!ran[source]) ran[source] = {value: null, error: null, done: false};
  const slot = ran[source];
  if (!slot.done) {
    slot.done = true;
    try { slot.value = source === 'go' ? goObservations() : {cli: cliObservations()}; } catch (e) { slot.error = e; }
  }
  if (slot.error) throw slot.error;
  return slot.value[name];
}

module.exports = {observed, harness};
