'use strict';
const assert = require('node:assert/strict');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const {spawn, spawnSync} = require('node:child_process');

const prefix = 'quint-spec-replay-shaping: ';
const test = 'TestObserveSpecReplay';
const driver = 'features/steps/quint-spec-replay-shaping__driver/observe_test.go.txt';
// The routes the driver exercises; the submit and Refine routes each run the missing-section case.
const routes = ['check', 'submit', 'refine'];
let observations;

function compile(env) {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'spec-replay-'));
  process.once('exit', () => fs.rmSync(dir, {recursive: true, force: true}));
  const overlay = path.join(dir, 'overlay.json');
  const bin = path.join(dir, 'shape.test');
  fs.writeFileSync(overlay, JSON.stringify({Replace: {[path.resolve('shape/zz_quint_spec_replay_test.go')]: path.resolve(driver)}}));
  const args = ['test', '-c', '-vet=off', '-overlay', overlay, '-o', bin, './shape'];
  const r = spawnSync('go', args, {encoding: 'utf8', env, timeout: 100000, maxBuffer: 4 * 1024 * 1024});
  assert.equal(r.status, 0, `${test}: go ${args.join(' ')} exited ${r.status}: ${r.error || ''}\n${r.stdout || ''}${r.stderr || ''}`);
  return {bin, dir};
}

function runRoute(fixture, env, route) {
  const out = path.join(fixture.dir, `observation-${route}.json`);
  const label = `${test} route ${route}`;
  return new Promise((resolve, reject) => {
    const child = spawn(fixture.bin, ['-test.run', `^${test}$`, '-test.count=1', '-test.timeout=75s'], {
      cwd: path.resolve('shape'), env: {...env, SPEC_REPLAY_CASE: 'missing-section', SPEC_REPLAY_ROUTE: route, SPEC_REPLAY_OUT: out},
    });
    let log = '';
    child.stdout.on('data', d => { log += d; });
    child.stderr.on('data', d => { log += d; });
    const timer = setTimeout(() => child.kill('SIGKILL'), 80000);
    child.on('close', status => {
      clearTimeout(timer);
      try {
        assert.equal(status, 0, `${label} exited ${status}\n${log}`);
        assert.ok(fs.existsSync(out), `${label} wrote no observation: test absent, skipped or not run\n${log}`);
        resolve(JSON.parse(fs.readFileSync(out, 'utf8')).texts);
      } catch (e) {
        reject(e);
      }
    });
  });
}

// observe compiles native Shape's test package with the driver once, runs every route
// concurrently and returns what the model received on the route for the case: check_package's
// answer, or the submit or submit_refinement answer.
async function observe(mode, route) {
  if (!observations) {
    observations = (async () => {
      const env = {...process.env};
      for (const k of Object.keys(env)) if (k.startsWith('KOGEN_ACCEPTANCE_')) delete env[k];
      delete env.NODE_OPTIONS;
      // An isolated runner HOME may have an empty Go cache. Prefer the user's already downloaded
      // modules as a local proxy, without writing that cache.
      const downloads = path.join(os.userInfo().homedir, 'go/pkg/mod/cache/download');
      if (!env.GOPROXY && fs.existsSync(downloads)) {
        env.GOPROXY = `${require('node:url').pathToFileURL(downloads).href},https://proxy.golang.org,direct`;
      }
      const fixture = compile(env);
      const texts = await Promise.all(routes.map(r => runRoute(fixture, env, r)));
      return Object.fromEntries(routes.map((r, i) => [r, texts[i]]));
    })();
  }
  const all = await observations;
  const text = all[route][mode];
  // A route that never answered the call has no text: that is an observation, not a harness error.
  return {text: text || '', label: `${test} route ${route}`, mode, route};
}

function clean({text, label, mode}) {
  assert.match(text, /^check_package: no deterministic problem found\./, `${label} (case ${mode}): expected a clean lint, got:\n${text}`);
}

function problem({text, label, mode}, ...tokens) {
  assert.match(text, /^check_package: \d+ deterministic problem\(s\)/, `${label} (case ${mode}): expected the lint to refuse, got:\n${text}`);
  named({text, label, mode}, ...tokens);
}

function named({text, label, mode, route}, ...tokens) {
  for (const token of tokens) assert.ok(text.includes(token), `${label} (route ${route || 'check'}, case ${mode}): the answer did not name ${token}; answer:\n${text}`);
}

if (require.main === module) {
  const mode = process.argv[2];
  // Real check_package answers: the clean one was observed from this step's own fixture on the
  // unchanged tree; the refusal wording is that of shape/checkpackage.go (packageLint.text).
  const accepted = {mode: 'control', label: 'control', text: 'check_package: no deterministic problem found. Nothing was submitted and no model was called; this is not a submission attempt.\n\nNotes:\ncontrols.json is not proposed: the contract review refuses with "controls.json does not exist" when the request asks for properties a step can observe (or write {"deferred":"<reason>"})\n\nNot checked here (needs a model or a run; submit decides): whether the request supports each decision, question classification, request literals you did not pass in literals, contract review, examples, step self-check, static checks, readiness.'};
  const refusal = {mode: 'control', label: 'control', text: 'check_package: 1 deterministic problem(s) in 1 gate(s). Nothing was submitted and no model was called; this is not a submission attempt. Fix all of them before submit.\n\n[spec_replay]\nSpec replay: Live has no replay entry'};
  if (mode === 'good') {
    clean(accepted);
    problem(refusal, 'Live');
    console.log('Observer accepted a real clean lint and a real refusal.');
  } else if (mode === 'bad') {
    try {
      clean(refusal);
    } catch (e) {
      if (!e.message.includes('expected a clean lint')) throw e;
      console.log('Observer rejected a refusal read as clean.');
      process.exitCode = 1;
    }
  } else {
    throw new Error('expected good or bad observer control');
  }
} else {
  const {When, Then} = require('@cucumber/cucumber');
  When(prefix + 'native Shape lints the package of the {string} case', {timeout: 119000}, async function (mode) { this.observed = await observe(mode, 'check'); });
  When(prefix + 'the {string} route of native Shape checks the package of the {string} case', {timeout: 119000}, async function (route, mode) { this.observed = await observe(mode, route); });
  Then(prefix + 'the package lint finds no problem', function () { clean(this.observed); });
  Then(prefix + 'the package lint reports a problem naming {string} and {string}', function (a, b) { problem(this.observed, a, b); });
  Then(prefix + 'the route answer names {string} and {string}', function (a, b) { named(this.observed, a, b); });
}
