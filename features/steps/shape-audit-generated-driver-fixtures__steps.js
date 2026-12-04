'use strict';

const assert = require('node:assert/strict');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const {spawnSync} = require('node:child_process');
const slug = 'shape-audit-generated-driver-fixtures';
const test = 'TestGeneratedDriverFixtureReadiness';
const testLabel = `${test} (./shape, go test -c overlay then test binary)`;
const fixtureSlug = 'driver-fixture';
const ids = ['billing', 'export', 'good'];
const titles = ['Billing-style seed error', 'Export-style cleanup error', 'Intended missing result'];
const expectedReason = 'baseline has no completed result';
const prefix = slug + ': ';
const sentence = 'the local driver audit matches the fixture proof';

function write(file, text) {
  fs.mkdirSync(path.dirname(file), {recursive: true});
  fs.writeFileSync(file, text);
}

function fixture(base, id, title) {
  const root = path.join(base, id, 'repo');
  const failSeed = id === 'billing';
  const failCleanup = id === 'export';
  write(path.join(root, '.gitignore'), '.kogen/local/\n');
  write(path.join(root, 'app.cjs'), 'module.exports = { completed: false };\n');
  write(path.join(root, '.kogen/project.yaml'), `version: 1
commands:
  acceptance:
    run: exec sh run.sh
    steps_dir: features/steps
`);
  write(path.join(root, 'run.sh'), `set -eu
printf 'run\\n' >> "$DRIVER_FIXTURE_OUT/runs"
rc=0
NODE_PATH="$KOGEN_CUCUMBER" "$KOGEN_NODE" "$KOGEN_CUCUMBER/@cucumber/cucumber/bin/cucumber.js" --strict --require 'features/steps/*.js' --format "message:$KOGEN_ACCEPTANCE_REPORT" "$KOGEN_ACCEPTANCE_FEATURES" || rc=$?
cp "$KOGEN_ACCEPTANCE_REPORT" "$DRIVER_FIXTURE_OUT/untouched.ndjson"
exit "$rc"
`);
  write(path.join(root, '.kogen/intents', fixtureSlug, 'intent.md'), `# Observe a local driver

Slug: ${fixtureSlug}
Model: not applicable — no state machine
Acceptance:
- .kogen/intents/${fixtureSlug}/acceptance.feature
- features/steps/${fixtureSlug}__steps.js

## Decisions
- Exercise a tiny synthetic baseline. (source: request)

## Source comparison
Addressed: observe the synthetic baseline in the local scenario.

## Tests
- Baseline outcome: local driver (scenario)

## Feasibility
- none
`);
  write(path.join(root, '.kogen/intents', fixtureSlug, 'acceptance.feature'), `Feature: Synthetic driver
  Scenario: ${title}
    Given driver-fixture: a temporary scratch resource
    # baseline-red: ${expectedReason}
    Then driver-fixture: the completed result is available
`);
  write(path.join(root, 'features/steps', fixtureSlug + '__steps.js'), `const {Given, Then, After} = require('@cucumber/cucumber');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const os = require('node:os');
const app = require('../../app.cjs');
Given('driver-fixture: a temporary scratch resource', function () {
  this.dir = fs.mkdtempSync(path.join(os.tmpdir(), 'audit-resource-'));
  ${failSeed ? '' : "fs.writeFileSync(path.join(this.dir, 'seed'), 'seeded');"}
});
Then('driver-fixture: the completed result is available', function () {
  assert.ok(fs.existsSync(path.join(this.dir, 'seed')), 'billing setup omitted its seed');
  assert.equal(app.completed, true, ${JSON.stringify(expectedReason)});
});
After(function () {
  if (this.dir) fs.rmSync(this.dir, {recursive: true, force: true});
  ${failCleanup ? "throw new Error('export resource close failed');" : ''}
});
`);
}

function ndjson(file) {
  return fs.readFileSync(file, 'utf8').trim().split('\n').map(line => JSON.parse(line));
}

function runCommand(file, args, options) {
  const r = spawnSync(file, args, {encoding: 'utf8', ...options});
  assert.ok(r.status === 0, `${testLabel}: ${file} ${args.join(' ')} exited ${r.status}: ${r.error || ''}\n${r.stdout}${r.stderr}`);
}

function run(proofOverlay = {}) {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'generated-driver-audit-'));
  try {
    ids.forEach((id, i) => fixture(dir, id, titles[i]));
    const src = path.join(dir, 'session_test.go');
    fs.copyFileSync(path.join(__dirname, slug + '__driver', 'session_test.go.txt'), src);
    const replacements = {[path.resolve('shape/generated_driver_fixture_acceptance_test.go')]: src};
    Object.entries(proofOverlay).forEach(([name, replacement], i) => {
      if (typeof replacement === 'string') {
        const target = path.join(dir, `overlay-${i}.go`);
        write(target, replacement);
        replacements[path.resolve(name)] = target;
      } else {
        const patchRoot = path.join(dir, `patch-${i}`);
        const target = path.join(patchRoot, name);
        write(target, fs.readFileSync(name));
        runCommand('git', ['apply', '-'], {cwd: patchRoot, input: replacement.patch, timeout: 5000});
        replacements[path.resolve(name)] = target;
      }
    });
    const overlay = path.join(dir, 'overlay.json');
    write(overlay, JSON.stringify({Replace: replacements}));
    const bin = path.join(dir, 'shape.test');
    const env = {...process.env, DRIVER_FIXTURE_DIR: dir};
    delete env.KOGEN_ACCEPTANCE_REPORT;
    delete env.KOGEN_ACCEPTANCE_FEATURES;
    runCommand('go', ['test', '-c', '-vet=off', '-overlay', overlay, '-o', bin, './shape'], {env, timeout: 85000});
    runCommand(bin, ['-test.run', '^' + test + '$', '-test.count=1', '-test.timeout=22s'], {env, cwd: path.resolve('shape'), timeout: 25000});
    return ids.map(id => {
      const base = path.join(dir, id);
      assert.ok(fs.existsSync(path.join(base, 'outcome.json')), `${testLabel}: exited 0 but skipped or ran zero times for ${id}`);
      const events = ndjson(path.join(base, 'repo', '.kogen/local/shaping', fixtureSlug, 'events.ndjson'));
      return {id, events, raw: ndjson(path.join(base, 'untouched.ndjson')),
        outcome: JSON.parse(fs.readFileSync(path.join(base, 'outcome.json'), 'utf8')),
        runs: fs.readFileSync(path.join(base, 'runs'), 'utf8').trimEnd().split('\n')};
    });
  } finally {
    fs.rmSync(dir, {recursive: true, force: true});
  }
}

const expectedRaw = [
  [['PASSED', '', ''], ['FAILED', 'AssertionError', 'billing setup omitted its seed'], ['PASSED', '', '']],
  [['PASSED', '', ''], ['FAILED', 'AssertionError', expectedReason], ['FAILED', 'Error', 'export resource close failed']],
  [['PASSED', '', ''], ['FAILED', 'AssertionError', expectedReason], ['PASSED', '', '']]
];

function observe(rows, expected) {
  const report = {driver_caused_build_blocks: 0, false_refusals: 0, added_check_ns: 0, acceptance_runs: 0, provider_calls: 0};
  assert.deepEqual(rows.map(row => row.id), ids, `${testLabel}: all fixtures in order`);
  for (const [i, row] of rows.entries()) {
    const label = `${testLabel}: ${row.id}`;
    const stepResults = row.raw.filter(x => x.testStepFinished).map(x => {
      const r = x.testStepFinished.testStepResult;
      return [r.status, r.exception?.type || '', (r.exception?.message || '').split('\n')[0]];
    });
    assert.deepEqual(stepResults, expectedRaw[i], `${label}: actual untouched-tree lifecycle and assertion`);
    assert.equal(row.raw.filter(x => x.testRunFinished).length, 1, `${label}: runner finished`);
    assert.deepEqual(row.runs, ['run'], `${label}: audit must not run the driver again`);
    assert.deepEqual(row.outcome, {accounted_red: true, receipt: true}, `${label}: report-only must leave readiness unchanged`);
    assert.equal(row.events.filter(e => e.event === 'provider_call').length, 0, `${label}: model-free`);
    const end = row.events.find(e => e.event === 'session_end');
    assert.ok(end, `${label}: session evidence missing`);
    assert.equal(end.acceptance_executions, 1, `${label}: use one readiness run`);
    assert.equal(end.provider_calls, 0, `${label}: no model calls`);
    const audits = row.events.filter(e => e.event === 'generated_driver_audit');
    assert.equal(audits.length, 1, `${label}: missing or duplicate generated-driver audit report`);
    const audit = audits[0];
    assert.equal(audit.mode, 'report-only', `${label}: never enforce`);
    assert.deepEqual(audit.scenarios, [expected.scenarios[i]], `${label}: generated-driver audit verdict`);
    assert.ok(Number.isSafeInteger(audit.added_check_ns) && audit.added_check_ns >= 0, `${label}: measured check time is missing`);
    if (i < 2 && audit.scenarios[0].result === 'rejected') report.driver_caused_build_blocks++;
    if (i === 2 && audit.scenarios[0].result === 'rejected') report.false_refusals++;
    report.added_check_ns += audit.added_check_ns;
    report.acceptance_runs += row.runs.length;
    report.provider_calls += end.provider_calls;
  }
  const {added_check_ns: measuredTime, ...counts} = report;
  assert.ok(Number.isSafeInteger(measuredTime), `${testLabel}: aggregate audit time is missing`);
  assert.deepEqual(counts, expected.summary, `${testLabel}: aggregate fixture counts`);
  return report;
}

if (require.main === module) {
  const kit = path.resolve('.kogen/intents', slug);
  const {correct, wrong} = JSON.parse(fs.readFileSync(path.join(kit, 'controls.json'), 'utf8'));
  const feature = fs.readFileSync(path.join(kit, 'acceptance.feature'), 'utf8');
  const expected = JSON.parse(feature.split('"""')[1]);
  const bad = process.argv[2] === 'bad';
  const rows = run(bad ? {...correct.files, ...wrong[0].files} : correct.files);
  try {
    observe(rows, expected);
  } catch (e) {
    if (!bad || !e.message.includes('export: generated-driver audit verdict')) throw e;
    console.log('observer rejected missed cleanup failure');
    process.exitCode = 1;
  }
  if (!bad) console.log('observer accepted fixture audit');
} else {
  const {Then} = require('@cucumber/cucumber');
  Then(prefix + sentence, {timeout: 118000}, function (text) {
    const report = observe(run(), JSON.parse(text));
    this.attach(JSON.stringify(report), 'application/json');
  });
}
