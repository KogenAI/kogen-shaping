'use strict';

const assert = require('node:assert/strict');
const {spawnSync} = require('node:child_process');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');

const slug = 'shape-preserve-explicit-scenario-boundaries';
const name = 'TestExplicitBoundaryJourney';
const root = path.resolve(__dirname, '../..');
const intent = path.join(root, '.kogen/intents', slug);
const driver = path.join(__dirname, `${slug}__driver/journey_test.go.txt`);
let binary;

function execute(exe, args, opts, description) {
  const result = spawnSync(exe, args, {encoding: 'utf8', maxBuffer: 1024 * 1024, ...opts});
  if (result.status !== 0 || result.error) {
    throw new Error(`${name} ./shape: ${description}: ${result.error || result.signal || result.status}\n${result.stdout || ''}${result.stderr || ''}`);
  }
}

function observe(mode) {
  if (!binary) {
    const temp = fs.mkdtempSync(path.join(os.tmpdir(), 'shape-explicit-boundaries-'));
    process.on('exit', () => fs.rmSync(temp, {recursive: true, force: true}));
    const target = path.join(root, 'shape/intent_explicit_boundary_journey_test.go');
    const overlay = path.join(temp, 'overlay.json');
    fs.writeFileSync(overlay, JSON.stringify({Replace: {[target]: driver}}));
    const executable = path.join(temp, process.platform === 'win32' ? 'shape.test.exe' : 'shape.test');
    execute('go', ['test', '-c', '-vet=off', '-overlay', overlay, '-o', executable, './shape'], {cwd: root, timeout: 85000}, 'fixture compilation failed');
    binary = {executable, temp};
  }
  const report = path.join(binary.temp, 'journey.json');
  fs.rmSync(report, {force: true});
  const env = Object.fromEntries(Object.entries(process.env).filter(([key]) => !key.startsWith('KOGEN_ACCEPTANCE_')));
  execute(binary.executable, ['-test.run', `^${name}$`], {cwd: path.join(root, 'shape'), env: {...env, BOUNDARY_JOURNEY: mode, BOUNDARY_REPORT: report}, timeout: 25000}, `${mode} fixture failed`);
  assert.ok(fs.existsSync(report), `${name} ./shape (${mode}) wrote no native observation; test did not run or was skipped`);
  return JSON.parse(fs.readFileSync(report, 'utf8'));
}

function compare(actual, expected, mode) {
  assert.deepStrictEqual(actual, expected, `${name} ./shape (${mode}): native Shape/Approve observation differs from the required journey`);
}

if (require.main === module) {
  const fixture = process.argv[2];
  if (!['good', 'bad'].includes(fixture)) throw new Error('Expected good or bad observer fixture');
  const feature = fs.readFileSync(path.join(intent, 'acceptance.feature'), 'utf8');
  const retry = feature.match(/Given .* the native journey "retry" has run\n[^\n]*\n\s*"""\n([\s\S]*?)"""/);
  assert.ok(retry, `${name} ./shape: missing retry expectations`);
  const expected = JSON.parse(retry[1]);
  const observations = JSON.parse(fs.readFileSync(path.join(intent, 'observer-fixtures.json'), 'utf8'));
  assert.ok(observations[fixture], `${name} ./shape: missing ${fixture} observation`);
  try {
    compare(observations[fixture], expected, 'retry');
    console.log('retry observation accepted');
  } catch (err) {
    if (!(err instanceof assert.AssertionError)) throw err;
    console.log('retry observation rejected: missing the grouped-attempt refusal');
    process.exitCode = 1;
  }
} else {
  const {Given, Then} = require('@cucumber/cucumber');
  Given(`${slug}: the native journey {string} has run`, {timeout: 115000}, function (mode) {
    this.boundaryJourney = {mode, actual: observe(mode)};
  });
  Then(`${slug}: the complete journey observation is`, function (doc) {
    const {actual, mode} = this.boundaryJourney;
    compare(actual, JSON.parse(doc), mode);
  });
}
