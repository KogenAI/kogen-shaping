'use strict';
const fs=require('node:fs');
const assert=require('node:assert/strict');
const {check,section}=require('./run');
function main(){
 const packet=JSON.parse(fs.readFileSync('.kogen/intents/refine-reads-provenance-receipt/good-packet.json','utf8')).packet;
 const request='Add calc.is_even(n).\n';
 const answers='Round 1:\n1. What is the display limit?\n   answer: 1: Preserve the current 400-byte limit.';
 const correction='Clarify only the existing draft; preserve its executable contract.';
 const mode=process.argv[2];
 let changed=packet;
 if(mode!=='good'){
  const changes={blank:['Request',''],lf:['Request',request.slice(0,-1)],substitution:['Request',correction],answers:['Questions and answers','none'],correction:['Operator correction (diagnostic only)','']};
  assert.ok(changes[mode],'unknown observer control');
  const [name,value]=changes[mode];
  const marker='\n\n# '+name+'\n\n';
  changed=packet.replace(marker+section(packet,name),marker+value);
  assert.notEqual(changed,packet,'control must change the packet');
 }
 try {check(changed,request,answers,correction);} catch(e){
  if(e.code!=='ERR_ASSERTION') throw e;
  console.log('packet rejected: '+mode); process.exit(7);
 }
 console.log('packet accepted');
}
if(require.main===module) main();
