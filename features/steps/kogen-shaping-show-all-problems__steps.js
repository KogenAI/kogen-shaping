'use strict';
const {Given, When, Then} = require('@cucumber/cucumber');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const cp = require('node:child_process');

const P = 'kogen-shaping-show-all-problems: ';
const names = ['Alpha case', 'Beta case', 'Gamma case'];

// The journey is a Go test of the shape package: one scripted Shape run followed by approvals of
// hand-edited packages. Its test binary is built from a copy of the working tree in the Given step
// (the compile gets a step budget of its own) and run in the When step; each approval's typed
// failure is recorded as JSON.
let built;
let journeyResult;
function build() {
  if (built) return built;
  const root = fs.mkdtempSync(path.join(os.tmpdir(), 'approve-problems-'));
  process.on('exit', () => fs.rmSync(root, {recursive: true, force: true}));
  const tree = path.join(root, 'tree');
  fs.cpSync(process.cwd(), tree, {recursive: true, filter: p => !['.git', 'node_modules'].includes(path.basename(p))});
  let source = require('./kogen-shaping-show-all-problems__harness');
  source = source.replace('"github.com/KogenAI/kogen-loop/sys"', '"github.com/KogenAI/kogen-loop/sys"\n "github.com/KogenAI/kogen-verification/verify"');
  source += '\nfunc verifyToolsForProblems() verify.Tools { return verify.Tools{Node: os.Getenv("KOGEN_NODE"), Cucumber: os.Getenv("KOGEN_CUCUMBER"), Quint: os.Getenv("KOGEN_QUINT")} }\n';
  fs.writeFileSync(path.join(tree, 'shape', 'approve_problems_acceptance_test.go'), source);
  const binary = path.join(root, 'problems.test');
  const compiled = cp.spawnSync('go', ['test', '-c', '-o', binary, './shape'], {cwd: tree, encoding: 'utf8', timeout: 110000});
  assert.equal(compiled.status, 0, 'compile approval-problems journey (go test -c ./shape): ' + compiled.stdout + compiled.stderr);
  built = {root, tree, binary};
  return built;
}

function journey() {
  if (journeyResult) return journeyResult;
  const {root, tree, binary} = build();
  const report = path.join(root, 'result.json');
  const run = cp.spawnSync(binary, ['-test.run=^TestApproveProblemsJourney$', '-test.v', '-test.timeout=100s'],
    {cwd: tree, env: {...process.env, PROBLEMS_RESULT: report}, encoding: 'utf8', timeout: 110000});
  assert.equal(run.status, 0, 'TestApproveProblemsJourney via built test binary: ' + run.stdout + run.stderr);
  assert.ok(fs.existsSync(report), 'TestApproveProblemsJourney must write its observed report');
  journeyResult = JSON.parse(fs.readFileSync(report, 'utf8'));
  return journeyResult;
}

function describe(r) {
  return JSON.stringify(r);
}

Given(P + 'the approval journey is prepared', function () {
  build();
});

When(P + 'approval is run on an Intent with {int} readiness problem(s)', function (n) {
  const j = journey();
  this.problems = n;
  this.failure = n === 3 ? j.three : j.one;
  assert.ok(this.failure, 'no recorded approval for ' + n + ' problems: ' + describe(j));
});

Then(P + 'approval fails with intent\\/not_ready and publishes no approval marker', function () {
  const r = this.failure;
  assert.notEqual(r.Exit, 0, describe(r));
  assert.equal(r.Class, 'intent', describe(r));
  assert.equal(r.Reason, 'not_ready', describe(r));
  assert.equal(r.Marker, false, describe(r));
});

Then(P + 'the failure detail says {int} problems', function (n) {
  const r = this.failure;
  assert.match(r.Detail, new RegExp('\\b' + n + '\\b'), 'detail must name the problem count: ' + describe(r));
  assert.match(r.Detail, /problems/i, 'detail must say problems: ' + describe(r));
});

Then(P + 'the failure lines list all {int} problems one per line in the order found', function (n) {
  const r = this.failure;
  const lines = r.Lines || [];
  assert.equal(lines.length, n, 'one line per problem: ' + describe(r));
  names.slice(0, n).forEach((name, i) => {
    assert.ok(lines[i].includes('"' + name + '"'), 'line ' + (i + 1) + ' must be the problem about ' + name + ': ' + describe(r));
    assert.ok(!lines[i].includes('\n'), 'one problem per line: ' + describe(r));
  });
});

Then(P + 'the failure detail is that one problem unchanged', function () {
  const r = this.failure;
  assert.equal((r.Lines || []).length, 1, describe(r));
  assert.equal(r.Detail, r.Lines[0], 'detail must be the single problem itself: ' + describe(r));
  assert.ok(r.Detail.includes('"Beta case"'), describe(r));
  assert.ok(r.Detail.startsWith('Explicit acceptance scenario boundary:'), describe(r));
});

Then(P + 'the failure lines hold only that problem', function () {
  const r = this.failure;
  assert.deepEqual(r.Lines, [r.Detail], describe(r));
});

function configured(command, label) {
  const run = cp.spawnSync('sh', ['-c', command], {cwd: process.cwd(), encoding: 'utf8', timeout: 110000});
  assert.equal(run.status, 0, label + ' (' + command + ') exited ' + run.status + ': ' + run.stdout + run.stderr);
}
When(P + 'the existing project checks are considered', function () {});
Then(P + 'the format check passes', function () {
  configured('test -z "$(gofmt -l .)"', 'format');
});
Then(P + 'the compile check passes', function () {
  configured('go build ./...', 'compile');
});
Then(P + 'the vet check passes', function () {
  configured('go vet ./...', 'vet');
});
Then(P + 'the existing scenario-boundary test passes', function () {
  const run = cp.spawnSync('go', ['test', '-count=1', './shape', '-run', '^TestRequestScenarioNamesAreWhatTheBoundaryCheckRequires$', '-v'],
    {cwd: process.cwd(), encoding: 'utf8', timeout: 110000});
  assert.equal(run.status, 0, 'go test ./shape -run TestRequestScenarioNamesAreWhatTheBoundaryCheckRequires exited ' + run.status + ': ' + run.stdout + run.stderr);
  assert.match(run.stdout, /--- PASS: TestRequestScenarioNamesAreWhatTheBoundaryCheckRequires/, run.stdout);
});
