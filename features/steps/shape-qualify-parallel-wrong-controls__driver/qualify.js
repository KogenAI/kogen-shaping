'use strict';
if (require.main === module) {
const {judge,compare}=require('./judge');
const t=require('../../../.kogen/intents/shape-qualify-parallel-wrong-controls/trial.json');
function inspect(x){compare(x.serial,x.pair);judge('deadline',x.deadline)}
inspect(t);
if(process.argv[2]==='good'){console.log('accepted measured schedules and deadline evidence')}
else if(process.argv[2]==='bad'){
 for(const mutate of [x=>x.pair.rows['sub-test'].report=x.pair.rows['add-test'].report,x=>x.pair.host.peak=0,x=>x.pair.host.free=0,x=>x.pair.wall=x.serial.wall,x=>x.deadline.live.push(x.deadline.rows['add-test'].child),x=>x.deadline.evidence=[],x=>x.deadline.lines=x.deadline.lines.filter(s=>!s.includes('add removed'))]){
 const x=structuredClone(t);mutate(x);try{inspect(x)}catch(e){if(e.code==='ERR_ASSERTION')continue;throw e}throw Error('accepted bad control')}
 console.log('rejected collisions, unmeasured headroom, no gain, live commands and lost arm outcomes');process.exitCode=23;
}else throw Error('expected good or bad');
}
