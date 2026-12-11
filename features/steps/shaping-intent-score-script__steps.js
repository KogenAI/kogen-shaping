'use strict';
const {Given, When, Then, After} = require('@cucumber/cucumber');
const assert = require('node:assert/strict');
const cp = require('node:child_process');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');

const P = 'shaping-intent-score-script: ';
const slug = 'demo';
const lines = (...l) => l.join('\n') + '\n';

const projectYAML = lines(
  'version: 1',
  'commands:',
  '  checks:',
  '    - name: vet',
  "      run: 'go vet ./...'",
  '    - name: unit',
  "      run: 'go test ./...'");

const goodModel = lines('module demo {', '  var n: int', '  action init = n\' = 0', '  action step = n\' = n + 1', '}');
const brokenModel = lines('module demo {', '  val n: int = "text"', '}');

function intent(over = {}) {
  const sections = {
    requirements: ['- R1: The tool prints the greeting from `README.md`.', '- R2: The tool exits with status 0.'],
    scope: ['- output', '- process'],
    'out of scope': ['- networking'],
    'follow-ups': ['- kogen-shaping: add localisation later'],
    assumptions: ['- The greeting is English.'],
    forbidden: ['- `rm -rf .`'],
    'to create': ['- `src/hello.go`'],
    ...over.sections,
  };
  const head = ['# Demo tool', '', 'Slug: demo', '', ...(over.prose || ['The tool greets the user.']), ''];
  const body = Object.entries(sections).flatMap(([name, rows]) => ['## ' + name.charAt(0).toUpperCase() + name.slice(1), ...rows, '']);
  return head.concat(body).join('\n');
}

const goodFeature = lines(
  'Feature: Demo',
  '',
  '  @R1',
  '  Scenario: Greeting',
  '    Given the file `README.md` and the file `src/hello.go`',
  '    When the tool runs',
  '    Then the output is "hello"',
  '',
  '  @R2',
  '  Scenario: Exit status',
  '    When the tool runs',
  '    Then the exit code is 0');

const fixtures = {
  valid: () => ({intent: intent(), feature: goodFeature}),
  'valid with a model': () => ({intent: intent(), feature: goodFeature, model: goodModel}),
  'broken model': () => ({intent: intent(), feature: goodFeature, model: brokenModel}),
  'four defects': () => ({
    intent: intent({sections: {scope: ['- output', '- process', '- storage'], 'out of scope': ['- networking', '- storage']}}),
    feature: lines(
      'Feature: Demo',
      '',
      '  @R1',
      '  Scenario: Greeting',
      '    Given the file `README.md` and the file `src/missing.go`',
      '    When the tool runs',
      '    Then the exit code is 0 and the output is appropriate'),
  }),
  'forbidden check': () => ({intent: intent({sections: {forbidden: ['- `go vet ./...`']}}), feature: goodFeature}),
  'remaining rules': () => ({
    intent: intent({
      prose: ['The tool greets the user. The builder must measure and report the duration of each run.'],
      sections: {
        requirements: ['- R1: The tool prints the greeting from `README.md`.', '- R2: The tool exits with status 0.', '- R3: The tool contacts a server over networking.'],
        scope: ['- output', '- process', '- `src/hello.go`'],
        'follow-ups': ['- someone should look at localisation'],
        assumptions: ['- The greeting is English. The exit status is 0.'],
      },
    }),
    feature: lines(
      'Feature: Demo',
      '',
      '  @R1',
      '  Scenario: Greeting',
      '    Given the file `README.md` and the file `src/hello.go`',
      '    When the tool runs',
      '    Then the output is "hello"',
      '',
      '  @R2',
      '  Scenario: Exit status',
      '    When the tool runs',
      '    Then the exit code is 0',
      '',
      '  @R3',
      '  Scenario: Server',
      '    When the tool runs',
      '    Then the tool is done',
      '',
      '  Scenario: Untagged',
      '    When the tool runs',
      '    Then the exit code is 0'),
  }),
};

let built;
function entrypoint() {
  const existing = ['kogen-shape', 'shapebench'];
  const added = fs.readdirSync(path.join(process.cwd(), 'cmd'), {withFileTypes: true}).filter(e => e.isDirectory() && !existing.includes(e.name)).map(e => e.name);
  assert.equal(added.length, 1, P + 'exactly one new command directory under cmd/ is the scorer entrypoint, found ' + JSON.stringify(added));
  return './cmd/' + added[0];
}

function binary() {
  if (built) return built;
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'intent-score-bin-'));
  process.on('exit', () => fs.rmSync(dir, {recursive: true, force: true}));
  const out = path.join(dir, 'scorer');
  const run = cp.spawnSync('go', ['build', '-o', out, entrypoint()], {cwd: process.cwd(), encoding: 'utf8', timeout: 100000});
  built = run.status === 0 ? {out} : {error: 'go build ' + entrypoint() + ' exited ' + run.status + ': ' + run.stdout + run.stderr};
  return built;
}

Given(P + 'the intent fixture {string}', function (name) {
  assert.ok(fixtures[name], P + 'unknown fixture ' + name);
  const f = fixtures[name]();
  this.root = fs.mkdtempSync(path.join(os.tmpdir(), 'intent-score-'));
  const dir = path.join(this.root, '.kogen', 'intents', slug);
  fs.mkdirSync(dir, {recursive: true});
  fs.writeFileSync(path.join(this.root, '.kogen', 'project.yaml'), projectYAML);
  fs.writeFileSync(path.join(this.root, 'README.md'), 'readme\n');
  fs.writeFileSync(path.join(dir, 'intent.md'), f.intent);
  fs.writeFileSync(path.join(dir, 'acceptance.feature'), f.feature);
  if (f.model) fs.writeFileSync(path.join(dir, 'model.qnt'), f.model);
});

After(function () {
  if (this.root) fs.rmSync(this.root, {recursive: true, force: true});
});

When(P + 'the scorer runs on the fixture', function () {
  let b;
  try {
    b = binary();
  } catch (e) {
    b = {error: String(e.message)};
  }
  if (b.error) {
    this.outcome = {error: b.error};
    return;
  }
  const run = cp.spawnSync(b.out, ['--project', this.root, '--slug', slug], {encoding: 'utf8', timeout: 100000});
  this.outcome = {status: run.status, stdout: run.stdout, stderr: run.stderr};
});

function misses(world) {
  assert.equal(world.outcome.error, undefined, P + 'the scorer must build: ' + world.outcome.error);
  let parsed;
  try {
    parsed = JSON.parse(world.outcome.stdout);
  } catch (e) {
    assert.fail(P + 'stdout must be one JSON value, got ' + JSON.stringify(world.outcome.stdout) + ' stderr ' + world.outcome.stderr);
  }
  const lists = Array.isArray(parsed) ? [parsed] : Object.values(parsed).filter(Array.isArray);
  assert.equal(lists.length, 1, P + 'stdout must hold exactly one miss list: ' + world.outcome.stdout);
  return lists[0];
}

Then(P + 'the scorer exits with status {int}', function (status) {
  assert.equal(this.outcome.error, undefined, P + 'the scorer must build: ' + this.outcome.error);
  assert.equal(this.outcome.status, status, P + 'exit status; stdout ' + this.outcome.stdout + ' stderr ' + this.outcome.stderr);
});

Then(P + 'the miss list is empty', function () {
  assert.deepEqual(misses(this), [], P + 'miss list');
  assert.match(this.outcome.stdout, /\[\]/, P + 'an empty miss list is the JSON array []');
});

Then(P + 'the miss list holds {int} miss(es)', function (count) {
  assert.equal(misses(this).length, count, P + 'number of misses; stdout ' + this.outcome.stdout);
});

Then(P + 'some miss mentions {string}', function (text) {
  assert.ok(misses(this).some(m => JSON.stringify(m).includes(JSON.stringify(text).slice(1, -1))), P + 'some miss must mention ' + text + '; stdout ' + this.outcome.stdout);
});

Then(P + 'the scorer package imports no model or network package', function () {
  const run = cp.spawnSync('go', ['list', '-deps', entrypoint()], {cwd: process.cwd(), encoding: 'utf8', timeout: 100000});
  assert.equal(run.status, 0, P + 'go list -deps ' + entrypoint() + ' exited ' + run.status + ': ' + run.stderr);
  const deps = run.stdout.split('\n');
  const forbidden = deps.filter(d => d.includes('kogen-executor') || ['net', 'net/http', 'crypto/tls'].includes(d));
  assert.deepEqual(forbidden, [], P + 'dependencies that could reach a model or provider');
});
