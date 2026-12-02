'use strict';
const a=require('node:assert/strict');
function judge(mode,r){
 a.ok(!r.error,r.error);const red=mode==='red',deadline=mode==='deadline',shared=mode==='shared';
 const arms=red?['correct']:['correct','add','sub'];
 a.equal(r.planned,3);a.equal(r.cap,300);a.equal(r.started,arms.length,'started controls');a.deepEqual(r.live,[],'commands still running after controller return');
 a.deepEqual(Object.keys(r.rows).sort(),arms.flatMap(k=>[k+'-setup',k+'-test']).sort());
 const cases={},seen={},ref=r.rows['correct-test'];
 for(const arm of arms){
  const setup=r.rows[arm+'-setup'],test=r.rows[arm+'-test'];const missing=deadline&&arm==='add';
  a.equal(setup.arm,arm);a.equal(test.arm,arm);a.equal(setup.phase,'setup');a.equal(test.phase,'test');
  a.ok(setup.pid>0 && test.pid>0 && test.child>0,'actual setup, acceptance and child');a.ok(setup.end>setup.start && test.start>=setup.end,'per-arm setup interval');a.equal(setup.status,0);
  a.equal(test.tree,setup.tree);a.equal(test.tmp,setup.tmp);a.equal(test.state,setup.state);a.equal(test.stored,arm);a.equal(test.owner,arm);a.ok(test.port>0);
  for(const key of ['tree','tmp','report',...(shared?[]:['state','sock'])]){a.ok(test[key]);(seen[key] ||= new Set()).add(test[key])}
  if(arm!=='correct')a.ok(setup.start>=ref.end,'wrong setup before reference completed');
  if(missing){a.equal(test.end,undefined);continue}
  a.ok(test.end>test.start,'per-arm test interval');a.equal(test.status,arm==='correct'&&!red?0:1);
  const ops=arm==='correct'?['add','sub']:[arm];cases[arm]=ops.map(op=>({name:(op==='add'?'Add':'Sub')+' keeps working',steps:[arm==='correct'&&!(red&&op==='add')?'PASSED':'FAILED']}));
 }
 a.deepEqual(r.cases,cases,'actual executed scenarios and original assertions by overlay');for(const [k,v] of Object.entries(seen))a.equal(v.size,arms.length,'non-isolated '+k);
 if(red){a.match((r.reference||[]).join(' '),/Add keeps working/);a.match((r.lines||[]).join(' '),/no pass is reachable/);a.equal((r.evidence||[]).length,0);return}
 if(shared)a.equal(r.rows['add-test'].state,r.rows['sub-test'].state);
 const [x,y]=['add-test','sub-test'].map(k=>r.rows[k]);
 if(deadline||mode==='pair'){a.ok(Math.max(x.start,y.start)<Math.min(x.end??Infinity,y.end),'wrong tests did not overlap');a.notEqual(x.port,y.port,'two overlapping listeners used the same port')}
 else a.ok(x.end<=r.rows['sub-setup'].start || y.end<=r.rows['add-setup'].start,'overlap on serial fixture');
 for(const arm of deadline?['sub']:['add','sub']){
  const rows=(r.evidence||[]).filter(v=>v.name===arm+' removed');a.equal(rows.length,1,arm+' evidence');const v=rows[0];
  a.equal(v.scenario,cases[arm][0].name);a.equal(v.step,'Then is-even: '+(arm==='add'?'add of 2 and 3 is 5':'sub of 5 and 3 is 2'));a.equal(v.failed_step,v.step);a.equal(v.assertion,'Expected values to be strictly equal:');a.match(v.location,/^features\/steps\/is-even__steps\.js:\d+:\d+$/);
 }
 if(deadline){const diag=(r.lines||[]).join('\n');a.match(diag,/time cap|deadline|time.?out/i);const add=(r.evidence||[]).filter(v=>v.name==='add removed');a.ok(add.every(v=>!v.failed_step && !v.assertion),'timeout credited with an assertion');a.ok(add.length===1 || (r.lines||[]).some(l=>l.includes('add removed')&&/missing|unavailable|no result|no report|time cap|deadline|timed? out|incomplete/i.test(l)),'no attributable missing result for add removed')}
 else {a.equal((r.lines||[]).length,0);a.equal(r.evidence.length,2)}
}
function compare(one,two){judge('serial',one);judge('pair',two);a.deepEqual(two.evidence,one.evidence,'diagnostics differ between schedules');
 for(const r of [one,two]){a.ok(r.wall>0 && r.wall<r.cap);a.ok(r.host.samples>0&&Number.isFinite(r.host.free)&&r.host.free>0&&r.host.peak>0 && r.host.idle>0&&r.host.idle<=1 && r.host.cpus>0,'no measured host headroom')}
 a.ok(two.wall<one.wall,`no demonstrated gain: ${one.wall}s serial versus ${two.wall}s paired; keep serial`);
}
module.exports={judge,compare};