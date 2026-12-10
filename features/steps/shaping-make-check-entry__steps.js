'use strict';
// Steps of SHAPING-MAKE-CHECK-ENTRY. They run make against the repository Makefile, either with
// -n in the repository root or in scratch directories that hold a copy of the Makefile and stub
// gofmt and go programs which only record their invocation. The checkout is never modified.
const assert = require('assert');
const crypto = require('crypto');
const fs = require('fs');
const os = require('os');
const path = require('path');
const {spawnSync} = require('child_process');
const {Given, When, Then, After} = require('@cucumber/cucumber');

const P = 'shaping-make-check-entry: ';

function baseEnv() {
  const env = {...process.env};
  for (const k of ['GOFLAGS', 'MAKEFLAGS', 'MFLAGS', 'MAKELEVEL', 'MAKEOVERRIDES']) delete env[k];
  return env;
}

function lines(text) {
  return text.split('\n').map((l) => l.trimEnd()).filter((l) => l !== '');
}

// scratch creates a directory holding a copy of the repository Makefile (when it exists) and stub
// gofmt and go programs that append one line per call to the log file.
function scratch(world, gofmtOutput) {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'make-check-entry-'));
  world.dirs = (world.dirs || []).concat(dir);
  if (fs.existsSync('Makefile')) fs.copyFileSync('Makefile', path.join(dir, 'Makefile'));
  const bin = path.join(dir, 'stubs');
  fs.mkdirSync(bin);
  const gofmt = '#!/bin/sh\necho "gofmt $*" >> "$STUB_LOG"\n' + (gofmtOutput ? 'echo bad.go\n' : '');
  fs.writeFileSync(path.join(bin, 'gofmt'), gofmt, {mode: 0o755});
  fs.writeFileSync(path.join(bin, 'go'), '#!/bin/sh\necho "GOFLAGS=$GOFLAGS go $*" >> "$STUB_LOG"\n', {mode: 0o755});
  const log = path.join(dir, 'stub.log');
  fs.writeFileSync(log, '');
  return {dir, bin, log};
}

function runMake(s, args) {
  const env = baseEnv();
  env.PATH = s.bin + path.delimiter + env.PATH;
  env.STUB_LOG = s.log;
  return spawnSync('make', args, {cwd: s.dir, env, encoding: 'utf8', timeout: 60000});
}

function describe(r) {
  return `exit ${r.status}, stdout ${JSON.stringify(r.stdout)}, stderr ${JSON.stringify(r.stderr)}`;
}

After(function () {
  for (const d of this.dirs || []) fs.rmSync(d, {recursive: true, force: true});
});

Given(P + 'the repository root', function () {
  assert.ok(fs.existsSync('go.mod'), 'go.mod is not in the working directory');
});

When(P + 'I run make -n check in the repository root', function () {
  this.result = spawnSync('make', ['-n', 'check'], {env: baseEnv(), encoding: 'utf8', timeout: 60000});
});

When(P + 'I run make check in a scratch copy where gofmt lists a file', function () {
  const s = scratch(this, true);
  this.scratch = s;
  this.result = runMake(s, ['check']);
});

Then(P + 'make exits zero and prints exactly these commands:', function (doc) {
  assert.strictEqual(this.result.status, 0, 'make -n check failed: ' + describe(this.result));
  assert.deepStrictEqual(lines(this.result.stdout), lines(doc), 'make -n check output: ' + describe(this.result));
});

Then(P + 'in a scratch copy containing a file named check, make -n check still prints exactly these commands:', function (doc) {
  const s = scratch(this, false);
  fs.writeFileSync(path.join(s.dir, 'check'), 'not a target\n');
  const r = runMake(s, ['-n', 'check']);
  assert.strictEqual(r.status, 0, 'make -n check with a file named check failed: ' + describe(r));
  assert.deepStrictEqual(lines(r.stdout), lines(doc), 'make -n check with a file named check: ' + describe(r));
});

Then(P + 'in a scratch copy where every tool succeeds, make check runs exactly these tool calls in order:', function (doc) {
  const s = scratch(this, false);
  const r = runMake(s, ['check']);
  assert.strictEqual(r.status, 0, 'make check with succeeding tools failed: ' + describe(r));
  assert.deepStrictEqual(lines(fs.readFileSync(s.log, 'utf8')), lines(doc), 'tool calls: ' + describe(r));
});

Then(P + 'make exits non-zero', function () {
  assert.notStrictEqual(this.result.status, 0, 'make check succeeded although gofmt listed a file: ' + describe(this.result));
  assert.notStrictEqual(this.result.status, null, 'make check did not finish: ' + describe(this.result));
});

Then(P + 'the only tool call made was:', function (doc) {
  assert.deepStrictEqual(lines(fs.readFileSync(this.scratch.log, 'utf8')), lines(doc), 'tool calls: ' + describe(this.result));
});

Then(P + 'README.md tells the reader to run make check before finishing a change', function () {
  const paragraphs = fs.readFileSync('README.md', 'utf8').split(/\n\s*\n/);
  const ok = paragraphs.some((p) => p.includes('`make check`') && /\bbefore\b/i.test(p) && /\bchange\b/i.test(p));
  assert.ok(ok, 'no README.md paragraph contains `make check`, "before" and "change"');
});

Then(P + 'the project configuration file has SHA-256 {string}', function (want) {
  const got = crypto.createHash('sha256').update(fs.readFileSync('.kogen/project.yaml')).digest('hex');
  assert.strictEqual(got, want, '.kogen/project.yaml SHA-256');
});

Then(P + 'the repository root has a Makefile', function () {
  assert.ok(fs.existsSync('Makefile') && fs.statSync('Makefile').isFile(), 'Makefile is not a file in the repository root');
});
