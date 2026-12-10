'use strict';
const assert = require('node:assert/strict');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const {spawnSync} = require('node:child_process');
const {After, Given, When, Then} = require('@cucumber/cucumber');

const dirs = [];
After(function () {
  while (dirs.length) fs.rmSync(dirs.pop(), {recursive: true, force: true});
});

function lines(text) {
  return text.split('\n').map((line) => line.replace(/\r$/, ''));
}

// The runner is the single regular file under scripts/; its name is not fixed.
function findRunner() {
  if (!fs.existsSync('scripts')) return {error: 'there is no scripts directory'};
  const files = fs.readdirSync('scripts', {withFileTypes: true}).filter((entry) => entry.isFile()).map((entry) => entry.name);
  if (files.length !== 1) return {error: 'scripts must hold exactly one runner file, found: ' + JSON.stringify(files)};
  return {name: files[0], file: path.resolve('scripts', files[0])};
}

function summaryBlock(output) {
  const all = lines(output);
  const start = all.indexOf('check summary:');
  assert.notEqual(start, -1, 'no "check summary:" line in the output:\n' + output);
  const block = [];
  for (const line of all.slice(start + 1)) {
    if (!/^(PASS|FAIL) /.test(line)) break;
    block.push(line);
  }
  return block;
}

function ran(world) {
  assert.equal(world.runnerError, undefined, 'the runner was not run: ' + world.runnerError);
}

Given('kogen-shaping-check-all-failures: a temporary directory', function () {
  this.dir = fs.mkdtempSync(path.join(os.tmpdir(), 'check-all-failures-'));
  dirs.push(this.dir);
});

When('kogen-shaping-check-all-failures: I run the runner script found under scripts with these commands:', function (text) {
  const runner = findRunner();
  if (runner.error) {
    this.runnerError = runner.error;
    return;
  }
  const commands = lines(text).filter((line) => line !== '');
  const result = spawnSync('sh', [runner.file, ...commands], {cwd: this.dir, encoding: 'utf8', timeout: 60000});
  assert.equal(result.error, undefined, 'the runner did not finish: ' + result.error);
  this.status = result.status;
  this.output = result.stdout + result.stderr;
});

Then('kogen-shaping-check-all-failures: the runner exits zero', function () {
  ran(this);
  assert.equal(this.status, 0, 'the runner exited ' + this.status + ':\n' + this.output);
});

Then('kogen-shaping-check-all-failures: the runner exits non-zero', function () {
  ran(this);
  assert.notEqual(this.status, 0, 'the runner exited zero:\n' + this.output);
});

Then('kogen-shaping-check-all-failures: the summary block lists exactly:', function (text) {
  ran(this);
  assert.deepEqual(summaryBlock(this.output), lines(text), 'summary block differs, full output:\n' + this.output);
});

Then('kogen-shaping-check-all-failures: the failed command {string} shows the output line {string} above the summary', function (command, expected) {
  ran(this);
  const all = lines(this.output);
  const summary = all.indexOf('check summary:');
  assert.notEqual(summary, -1, 'no "check summary:" line in the output:\n' + this.output);
  const header = all.indexOf('== FAIL ' + command);
  assert.ok(header !== -1 && header < summary, 'no "== FAIL ' + command + '" line above the summary:\n' + this.output);
  let found = false;
  for (let i = header + 1; i < summary && !all[i].startsWith('== FAIL '); i++) {
    if (all[i] === expected) found = true;
  }
  assert.ok(found, 'output line "' + expected + '" is not under "== FAIL ' + command + '" above the summary:\n' + this.output);
});

Then('kogen-shaping-check-all-failures: the temporary directory contains the file {string}', function (name) {
  ran(this);
  assert.ok(fs.existsSync(path.join(this.dir, name)), 'file ' + name + ' was not created, so the command that creates it did not run:\n' + this.output);
});

Then('kogen-shaping-check-all-failures: the Makefile check target passes these commands in order to the runner script:', function (text) {
  const runner = findRunner();
  assert.equal(runner.error, undefined, runner.error);
  const result = spawnSync('make', ['-n', 'check'], {encoding: 'utf8', timeout: 60000});
  assert.equal(result.status, 0, result.stderr);
  const out = result.stdout;
  const script = out.indexOf('scripts/' + runner.name);
  assert.notEqual(script, -1, 'make -n check does not call scripts/' + runner.name + ':\n' + out);
  let from = script;
  for (const command of lines(text).filter((line) => line !== '')) {
    const at = out.indexOf(command, from);
    assert.notEqual(at, -1, 'command "' + command + '" is missing or out of order after the runner call in make -n check:\n' + out);
    from = at + command.length;
  }
});
