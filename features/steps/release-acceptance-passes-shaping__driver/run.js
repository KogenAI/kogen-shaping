'use strict';
const assert = require('node:assert/strict');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const cp = require('node:child_process');
const test = 'TestReleaseAcceptanceObservation';
const harness = path.join(__dirname, 'observe_test.go.txt');
function run(implementations = []) {
  const root = process.cwd();
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'release-shaping-'));
  try {
    const env = Object.fromEntries(Object.entries(process.env).filter(([k]) => !k.startsWith('KOGEN_ACCEPTANCE_')));
    const replace = {[path.join(root, 'shape/release_acceptance_observation_test.go')]: harness};
    for (const impl of implementations) for (const [p, value] of Object.entries(impl.files)) {
      const dest = path.join(dir, p);
      fs.mkdirSync(path.dirname(dest), {recursive:true});
      if (typeof value === 'string') fs.writeFileSync(dest, value);
      else {
        if (!fs.existsSync(dest)) fs.copyFileSync(path.join(root,p),dest);
        cp.execFileSync('git',['apply','-'],{cwd:dir,input:value.patch,env,stdio:['pipe','pipe','pipe']});
      }
      replace[path.join(root,p)] = dest;
    }
    const overlay = path.join(dir,'overlay.json'), binary = path.join(dir,'shape.test'), output = path.join(dir,'observation.json');
    fs.writeFileSync(overlay,JSON.stringify({Replace:replace}));
    const args = ['test','-c','-vet=off','-overlay',overlay,'-o',binary,'./shape'];
    const build = cp.spawnSync('go',args,{env,encoding:'utf8',timeout:95000,maxBuffer:8*1024*1024});
    assert.equal(build.status,0,`${test}: go ${args.join(' ')} failed: ${build.error || ''}\n${build.stdout || ''}${build.stderr || ''}`);
    const result = cp.spawnSync(binary,['-test.run','^'+test+'$','-test.timeout=90s'],{env:{...env,RELEASE_SHAPING_OBSERVATION:output},encoding:'utf8',timeout:100000,maxBuffer:8*1024*1024});
    assert.equal(result.status,0,`${test}: ${binary} -test.run ^${test}$ failed: ${result.error || ''}\n${result.stdout || ''}${result.stderr || ''}`);
    assert.ok(fs.existsSync(output),`${test}: ${binary} -test.run ^${test}$ absent, skipped or ran zero times: ${result.stdout || ''}${result.stderr || ''}`);
    return JSON.parse(fs.readFileSync(output,'utf8'));
  } finally { fs.rmSync(dir,{recursive:true,force:true}); }
}
function notReady(o, line) {
  assert.equal(o.exit,1); assert.equal(o.errorExit,1); assert.equal(o.class,'intent');
  assert.equal(o.reason,'not_ready'); assert.equal(o.detail,'the Intent is not ready to build');
  assert.equal(o.requests,3); assert.equal(o.retained,true);
  assert.ok((o.lines || []).includes(line), `missing diagnostic ${line}: ${JSON.stringify(o)}`);
  assert.ok(String(o.feedback).includes(line), `missing shaper feedback ${line}: ${JSON.stringify(o)}`);
}
function approval(o, line) {
  const a=o.approval;
  assert.equal(a.exit,1); assert.equal(a.class,'intent'); assert.equal(a.reason,'not_ready');
  assert.equal(a.detail,'Shape refused this draft; refusing check: step_selfcheck');
  assert.ok((a.lines || []).includes(line), `missing approval diagnostic ${line}: ${JSON.stringify(a)}`);
  assert.equal(o.approvalExists,false);
}
function repeat(o) {
  assert.equal(o.exit,1); assert.equal(o.errorExit,1); assert.equal(o.class,'intent');
  assert.equal(o.reason,'no_progress'); assert.match(o.detail,/the draft repeats the same refusal for an unchanged statement or problem/);
  assert.equal(o.requests,3);
}
function qualify(mode) {
  const c=JSON.parse(fs.readFileSync('.kogen/intents/release-acceptance-passes-shaping/controls.json','utf8'));
  const checks = [d=>notReady(d.mixed,'acceptance.feature line 14: undefined step: When is-even: the caller doubles 4'),d=>approval(d.mixed,'acceptance.feature line 14: undefined step: When is-even: the caller doubles 4'),d=>notReady(d.plain,'acceptance.feature line 12: undefined step: When is-even: the caller doubles 4'),d=>approval(d.plain,'acceptance.feature line 12: undefined step: When is-even: the caller doubles 4'),d=>repeat(d.repeat)];
  const failures = d=>checks.map((f,i)=>{try {f(d); return -1;} catch (_) {return i;}}).filter(i=>i>=0);
  if(mode==='good') { assert.deepEqual(failures(run([c.correct])),[]); console.log('observer accepted correct behavior'); return; }
  assert.equal(mode,'bad');
  for(const w of c.wrong) { const got=failures(run([c.correct,w])); assert.ok(got.includes(w.name==='Old refusal' ? 0 : 4),`${w.name}: wrong checks ${got}`); }
  console.log('observer rejected both wrong behaviors'); process.exitCode=1;
}
module.exports={run,notReady,approval,repeat,harness};
if(require.main===module) qualify(process.argv[2]);
