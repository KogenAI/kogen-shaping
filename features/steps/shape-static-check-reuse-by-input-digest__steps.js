'use strict';
const assert = require('node:assert/strict');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const {spawnSync} = require('node:child_process');

const slug = 'shape-static-check-reuse-by-input-digest';
const P = slug + ': ';
const goChecks = ['go-vet', 'go-build'];
const mixChecks = ['format', 'compile'];
const named = 'TestStaticInputReuseJourney';
const required = `./shape ${named}`;
const shellEnv = Object.fromEntries(Object.entries(process.env).filter(([k]) => !k.startsWith('KOGEN_ACCEPTANCE_')));
let dir, bin;
function run(cmd, args, opts) {
  const r = spawnSync(cmd, args, {encoding: 'utf8', ...opts});
  if (r.error || r.status !== 0) {
    throw new Error(`${required}: ${cmd} ${args.join(' ')} exit ${r.status}: ${r.error || ''}\n${r.stdout}${r.stderr}`);
  }
  return r.stdout;
}
function observe(kind) {
  if (!bin) {
    dir = fs.mkdtempSync(path.join(os.tmpdir(), 'shape-static-input-'));
    process.on('exit', () => fs.rmSync(dir, {recursive: true, force: true}));
    const overlay = path.join(dir, 'overlay.json');
    fs.writeFileSync(overlay, JSON.stringify({Replace: {
      [path.resolve('shape/static_input_reuse_journey_test.go')]: path.resolve(`features/steps/${slug}__driver/harness_test.go.txt`),
    }}));
    bin = path.join(dir, 'shape.test');
    run('go', ['test', '-c', '-vet=off', '-overlay', overlay, '-o', bin, './shape'], {env: shellEnv, timeout: 85000});
  }
  const output = path.join(dir, kind + '.json');
  const text = run(bin, ['-test.run', '^' + named + '$', '-test.v', '-test.count=1', '-test.timeout=8s'], {
    cwd: path.resolve('shape'), timeout: 9000,
    env: {...shellEnv, STATIC_INPUT_CASE: kind, STATIC_INPUT_OBSERVATION: output},
  });
  assert.match(text, /^--- PASS: TestStaticInputReuseJourney \(/m, `${required}: required test did not run and pass\n${text}`);
  return JSON.parse(fs.readFileSync(output, 'utf8'));
}

function check(o, name, reused, n = 2, status = 'passed') {
  const c = o.events[n - 1]?.checks.find(x => x.name === name);
  const msg = `${required}: round ${n} ${name}, observed ${JSON.stringify(c)}`;
  assert.ok(c, msg);
  assert.strictEqual(c.reused, reused, msg);
  assert.strictEqual(c.status, status, msg);
  if (reused) assert.strictEqual(c.wall_ms, 0, msg);
  else assert.ok(Number.isInteger(c.wall_ms) && c.wall_ms > 0, msg);
}
function setupEvidence(o, changed = [], custom = false, firstStatus = 'passed') {
  assert.deepStrictEqual(o.changed, changed, `${required}: wrong candidate paths changed`);
  assert.deepStrictEqual(o.events.map(e => e.attempt), [1, 2], `${required}: static rounds`);
  const names = [...goChecks, ...mixChecks, ...(custom ? ['custom-script'] : [])];
  for (const e of o.events) {
    assert.deepStrictEqual(e.checks.map(c => c.name), names, `${required}: configured check order`);
  }
  for (const name of names) {
    check(o, name, false, 1, name === 'go-vet' ? firstStatus : 'passed');
  }
}
function roundTwo(o) {
  const text = o.progress.split('kogen: shaping (request 2,')[1];
  assert.ok(text, `${required}: round two progress missing`);
  return text.split('kogen: shaping (request 3,')[0];
}
function verdict({copy_ms, dir, checks, ...record}) {
  return {...record, checks: checks.map(({wall_ms, base_wall_ms, reused, ...c}) => c)};
}
function refusal(text) {
  return text?.startsWith('Static checks:') ? text.split('\nUnchanged:')[0] : '';
}
const judge = {
  elixirGo({elixir: o}) {
    // Check round 2 first so missing reuse, not a missing round 1 metadata field,
    // is the unchanged tree's observable failure.
    for (const name of goChecks) {
      check(o, name, true);
      assert.match(roundTwo(o), new RegExp(`kogen: static check ${name} reused from round 1\\b`), `${required}: missing reuse progress for ${name}`);
    }
    setupEvidence(o, ['beam/lib/example.ex']);
  },
  elixirMix({elixir: o}) {
    for (const name of mixChecks) {
      check(o, name, false);
      assert.match(roundTwo(o), new RegExp(`kogen: static check ${name} passed\\b`), `${required}: missing run progress for ${name}`);
    }
  },
  go({go: o}) {
    for (const name of mixChecks) check(o, name, true);
    for (const name of goChecks) check(o, name, false);
    setupEvidence(o, ['cli/main.go']);
  },
  lock({lock: o}) {
    for (const name of [...goChecks, ...mixChecks]) check(o, name, false);
    setupEvidence(o, ['cli/go.sum']);
  },
  version({version: o}) {
    for (const name of goChecks) check(o, name, false);
    setupEvidence(o);
  },
  nonpass({failed, unavailable}) {
    check(failed, 'go-vet', false, 2, 'attributable');
    check(unavailable, 'go-vet', false);
    setupEvidence(failed, [], false, 'attributable');
    setupEvidence(unavailable, [], false, 'unavailable');
  },
  mixedRecord({failed: o}) {
    for (const name of [...goChecks.slice(1), ...mixChecks]) check(o, name, true);
    const full = refusal(o.feedback.s1);
    assert.match(full, /check go-vet: exit 1; files: features\/steps\/is-even__steps\.js:2:1/, `${required}: full run must refuse with attribution`);
    assert.strictEqual(refusal(o.feedback.s2), full, `${required}: mixed run refusal differs from the full run`);
    assert.deepStrictEqual(verdict(o.records[1]), verdict(o.records[0]), `${required}: mixed run record differs from the full run`);
  },
  noCopy({all: o}) {
    for (const name of [...goChecks, ...mixChecks]) check(o, name, true);
    setupEvidence(o);
    assert.strictEqual(o.events[1].copy_ms, 0, `${required}: all-reused round copied the candidate`);
    assert.ok(o.setup.includes('1'), `${required}: setup stub did not record the full static run`);
    assert.strictEqual(o.setup.filter(x => x === '2').length, 0, `${required}: all-reused round invoked static setup`);
  },
  allRecord({all: o}) {
    assert.strictEqual(o.records[1].copy_ms, 0, `${required}: all-reused record copy time`);
    for (const c of o.records[1].checks) {
      assert.strictEqual(c.reused, true, `${required}: record must report ${c.name} reused`);
      assert.strictEqual(c.wall_ms, 0, `${required}: record must report zero wall time for ${c.name}`);
    }
    assert.deepStrictEqual(verdict(o.records[1]), verdict(o.records[0]), `${required}: all-reused verdicts differ from full run`);
    assert.strictEqual(refusal(o.feedback.s1), '', `${required}: full pass refused`);
    assert.strictEqual(refusal(o.feedback.s2), '', `${required}: reused pass refused`);
  },
  keyIsolation({boundaries: o}) {
    assert.deepStrictEqual(o.events.map(e => e.attempt), [1, 2, 1, 2, 1, 2], `${required}: session boundaries`);
    assert.strictEqual(new Set(o.events.slice(0, 4).map(e => e.tree)).size, 1, `${required}: key isolation must use the same tree`);
    for (const name of [...goChecks, ...mixChecks]) check(o, name, false, 1);
    const renamed = o.events[1].checks[0].name;
    assert.notStrictEqual(renamed, o.events[0].checks[0].name, `${required}: check name did not change`);
    check(o, renamed, false, 2);
    check(o, 'go-build', false, 2);
    assert.strictEqual(o.events[1].checks[0].run, o.events[0].checks[0].run, `${required}: rename also changed the command`);
    assert.notStrictEqual(o.events[1].checks[1].run, o.events[0].checks[1].run, `${required}: command edit missing`);
    for (const name of mixChecks) check(o, name, true, 2);
    assert.notStrictEqual(o.events[2].checks[0].name, o.events[0].checks[0].name, `${required}: fresh session must start with a different Go vet name`);
    for (const {name} of o.events[2].checks) check(o, name, false, 3);
    for (const name of goChecks) check(o, name, false, 4);
    for (const name of mixChecks) check(o, name, true, 4);
    assert.deepStrictEqual(o.events[3].checks.map(c => [c.name, c.run]), o.events[0].checks.map(c => [c.name, c.run]), `${required}: second session did not restore the original keys`);
  },
  unknownDigest({boundaries: o}) {
    assert.strictEqual(o.events[5].tree, o.events[4].tree, `${required}: input tree changed between unreadable-input rounds`);
    assert.notStrictEqual(o.events[4].tree, o.events[0].tree, `${required}: unreadable input is not in the candidate`);
    for (const name of goChecks) {
      check(o, name, false, 5);
      check(o, name, false, 6);
    }
    for (const name of mixChecks) check(o, name, true, 6);
  },
  custom({custom: o}) {
    check(o, 'custom-script', false, 2);
    setupEvidence(o, [], true);
  },
};

if (require.main !== module) {
  const {When, Then} = require('@cucumber/cucumber');
  function when(sentence, ...kinds) {
    When(P + 'Shape receives ' + sentence, {timeout: 115000}, function () {
      this.observations = Object.fromEntries(kinds.map(kind => [kind, observe(kind)]));
    });
  }
  function then(sentence, key) {
    Then(P + sentence, function () { judge[key](this.observations); });
  }
  when('two rounds with an Elixir edit', 'elixir');
  then('round two reuses go-vet and go-build from round one', 'elixirGo');
  then('round two runs format and compile', 'elixirMix');
  when('two rounds with a Go edit', 'go');
  then('round two runs the Go checks and reuses the Mix passes', 'go');
  when('separate lockfile and Go version changes', 'lock', 'version');
  then('both projects rerun their checks after the go.sum edit', 'lock');
  then('both Go checks rerun after the Go version change', 'version');
  when('unchanged rounds after a failure or unavailability or all passes', 'failed', 'unavailable', 'all', 'boundaries');
  then('the failed and unavailable check each run again', 'nonpass');
  then('the mixed round keeps the full run refusal and attribution', 'mixedRecord');
  then('the all reused round has copy_ms 0 and zero setup invocations', 'noCopy');
  then('the all reused record preserves the full run verdicts with wall_ms 0', 'allRecord');
  then('a changed name or command and a fresh session cannot reuse the original pass', 'keyIsolation');
  then('the Go checks run again when input bytes cannot be read', 'unknownDigest');
  when('unchanged rounds with a custom script', 'custom');
  then('custom-script runs with reused false and positive wall_ms in both rounds', 'custom');
} else {
  const fixtures = JSON.parse(fs.readFileSync(`.kogen/intents/${slug}/observer.json`, 'utf8'));
  if (process.argv[2] === 'good') {
    for (const fn of Object.values(judge)) fn(fixtures.good);
    console.log('accepted measured static events, progress, setup and records');
  } else {
    assert.strictEqual(process.argv[2], 'bad');
    for (const [key, obs] of Object.entries(fixtures.bad)) {
      assert.throws(() => judge[key]({...fixtures.good, ...obs}), {code: 'ERR_ASSERTION'}, `observer must reject ${key}`);
    }
    console.log('rejected each measured static reuse counterexample');
    process.exitCode = 23;
  }
}
