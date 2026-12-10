'use strict';
const assert = require('node:assert/strict');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const {spawnSync} = require('node:child_process');
const TEST = 'TestKogenShapingReadsPrinciplesObservation';
let built;
function environment() {
  return Object.fromEntries(Object.entries(process.env).filter(([k]) => !k.startsWith('KOGEN_ACCEPTANCE_')));
}
function build() {
  if (built) return built;
  const root = process.cwd();
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'shape-knowledge-'));
  process.on('exit', () => fs.rmSync(dir, {recursive: true, force: true}));
  const overlay = path.join(dir, 'overlay.json');
  const binary = path.join(dir, 'shape.test');
  fs.writeFileSync(overlay, JSON.stringify({Replace: {
    [path.join(root, 'shape/kogen_shaping_reads_principles_observation_test.go')]: path.join(__dirname, 'observe_test.go.txt')
  }}));
  const args = ['test', '-c', '-vet=off', '-overlay', overlay, '-o', binary, './shape'];
  const r = spawnSync('go', args, {env: environment(), encoding: 'utf8', timeout: 80000, maxBuffer: 8 * 1024 * 1024});
  assert.equal(r.status, 0, `${TEST}: go ${args.join(' ')} failed: ${r.error || ''}\n${r.stdout || ''}${r.stderr || ''}`);
  built = {dir, binary, root};
  return built;
}
function run(input) {
  const b = build();
  const inputPath = path.join(b.dir, 'input.json');
  const outputPath = path.join(b.dir, 'output.json');
  fs.writeFileSync(inputPath, JSON.stringify(input));
  fs.rmSync(outputPath, {force: true});
  const args = ['-test.run', '^' + TEST + '$', '-test.count=1', '-test.timeout=25s'];
  const r = spawnSync(b.binary, args, {cwd: path.join(b.root, 'shape'), env: {...environment(), KSRP_INPUT: inputPath, KSRP_OUTPUT: outputPath}, encoding: 'utf8', timeout: 30000, maxBuffer: 8 * 1024 * 1024});
  const diagnostic = `${TEST}: ${b.binary} ${args.join(' ')}; status=${r.status}; ${r.error || ''}\n${r.stdout || ''}${r.stderr || ''}`;
  assert.equal(r.status, 0, diagnostic);
  assert.ok(fs.existsSync(outputPath), `${diagnostic}\nRequired observation absent: test missing, skipped or ran zero times`);
  return JSON.parse(fs.readFileSync(outputPath, 'utf8'));
}
module.exports = {run};
