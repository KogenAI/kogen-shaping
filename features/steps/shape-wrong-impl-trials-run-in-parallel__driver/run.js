'use strict';
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const {spawnSync} = require('node:child_process');
const name = 'TestParallelWrongTrialsObservation';
let bin, dir;
const cache = {};
function build() {
  if (bin) return;
  dir = fs.mkdtempSync(path.join(os.tmpdir(), 'pwt-'));
  process.on('exit', () => fs.rmSync(dir, {recursive: true, force: true}));
  const overlay = path.join(dir, 'overlay.json');
  fs.writeFileSync(overlay, JSON.stringify({Replace: {[path.resolve('shape/pwt_observation_test.go')]: path.join(__dirname, 'observe_test.go.txt')}}));
  const out = path.join(dir, 'shape.test');
  const p = spawnSync('go', ['test', '-c', '-vet=off', '-overlay', overlay, '-o', out, './shape'], {encoding: 'utf8', timeout: 80000});
  if (p.status !== 0) throw Error(`building ./shape ${name}: ${p.error || p.stderr}`);
  bin = out;
}
// run executes the controls check once in a process allowed `cpus` CPUs and returns what the
// fixture's acceptance command logged and what the controller returned.
function run(mode, cpus) {
  const key = `${mode}:${cpus}`;
  if (cache[key]) return cache[key];
  build();
  const out = fs.mkdtempSync(path.join(dir, `${mode}${cpus}-`));
  const env = {...process.env, PWT_MODE: mode, PWT_CPUS: String(cpus), PWT_DIR: out, PWT_SCRIPT: path.join(__dirname, 'wrap.sh')};
  for (const k of Object.keys(env)) if (k.startsWith('KOGEN_ACCEPTANCE_')) delete env[k];
  const p = spawnSync(bin, [`-test.run=^${name}$`, '-test.v', '-test.count=1', '-test.timeout=60s'], {cwd: path.resolve('shape'), env, encoding: 'utf8', timeout: 70000});
  const log = `${p.stdout}${p.stderr}`;
  if (p.status !== 0 || !log.includes(`--- PASS: ${name} (`)) throw Error(`./shape ${name} (${key}) absent, skipped or failed; exit ${p.status}\n${log}`);
  const arms = {};
  for (const line of fs.readFileSync(path.join(out, 'log'), 'utf8').trim().split('\n')) {
    const [arm, what, ns] = line.split(' ');
    (arms[arm] ||= {})[what] = Number(BigInt(ns) / 1000n) / 1e6;
  }
  return cache[key] = {arms, result: JSON.parse(fs.readFileSync(path.join(out, 'result'), 'utf8'))};
}
module.exports = {run};
