'use strict';
const assert = require('node:assert/strict');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const {spawnSync} = require('node:child_process');
let observations;
function observe(sourceOverride) {
  if (observations) return observations;
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'revision-advice-'));
  try {
    const source = sourceOverride || fs.readFileSync('shape/approve.go', 'utf8');
    const line = source.split('\n').find(l => l.includes('"package changed on the new base;') && l.includes('+sha+'));
    assert.ok(line, 'post-readiness changed-package diagnostic not found');
    const expression = line.trim().replace(/^return 0, /, '');
    const template = fs.readFileSync('features/steps/shape-revision-approval-advice__driver/harness_test.go.txt', 'utf8');
    const driver = path.join(dir, 'harness_test.go');
    fs.writeFileSync(driver, template.replace('REVISION_ADVICE_FINAL_EXPRESSION', expression));
    const overlay = path.join(dir, 'overlay.json');
    const replacements = {[path.resolve('shape/revision_advice_observation_test.go')]:driver};
    if (sourceOverride) {
      const candidate = path.join(dir,'approve.go');
      fs.writeFileSync(candidate, sourceOverride);
      replacements[path.resolve('shape/approve.go')] = candidate;
    }
    fs.writeFileSync(overlay, JSON.stringify({Replace:replacements}));
    const binary = path.join(dir, 'observe.test');
    const env = {...process.env, REVISION_ADVICE_OUT:path.join(dir, 'observation.json')};
    delete env.KOGEN_ACCEPTANCE_REPORT;
    delete env.KOGEN_ACCEPTANCE_FEATURES;
    for (const args of [['test','-vet=off','-overlay',overlay,'-c','-o',binary,'./shape'], ['-test.run=^TestRevisionAdviceObservation$','-test.count=1','-test.v']]) {
      const command = args[0] === 'test' ? 'go' : binary;
      const r = spawnSync(command,args,{env,encoding:'utf8',timeout:55000,maxBuffer:16*1024*1024});
      assert.equal(r.status,0,`TestRevisionAdviceObservation: ${command} ${args.join(' ')} failed or did not run: ${r.error || ''}\n${r.stdout || ''}${r.stderr || ''}`);
    }
    assert.ok(fs.existsSync(env.REVISION_ADVICE_OUT), 'TestRevisionAdviceObservation ran zero times or wrote no observations');
    observations = JSON.parse(fs.readFileSync(env.REVISION_ADVICE_OUT,'utf8'));
    return observations;
  } finally { fs.rmSync(dir,{recursive:true,force:true}); }
}
function check(observations, mode, expected, reason) {
  const o = observations[mode];
  assert.ok(o, mode+' diagnostic missing');
  assert.equal(o.class,'intent');
  assert.equal(o.reason,reason);
  assert.equal(o.exit,1);
  assert.match(o.sha,/^[0-9a-f]{64}$/);
  assert.equal(o.detail,expected.replaceAll('<digest>',o.sha));
}
module.exports = {observe,check};
