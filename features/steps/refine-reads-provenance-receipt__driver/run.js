'use strict';
const fs=require('node:fs');
const os=require('node:os');
const path=require('node:path');
const assert=require('node:assert/strict');
const {spawnSync}=require('node:child_process');
function capture(){
 const dir=fs.mkdtempSync(path.join(os.tmpdir(),'receipt-packet-'));
 try {
  const driver=path.join(dir,'packet_test.go');
  fs.copyFileSync('features/steps/refine-reads-provenance-receipt__driver/packet_test.go.txt',driver);
  const overlay=path.join(dir,'overlay.json');
  fs.writeFileSync(overlay,JSON.stringify({Replace:{[path.resolve('shape/receipt_revision_packet_observation_test.go')]:driver}}));
  const binary=path.join(dir,'packet.test');
  const out=path.join(dir,'packet.json');
  const env={...process.env,RECEIPT_PACKET_OUT:out};
  delete env.KOGEN_ACCEPTANCE_REPORT; delete env.KOGEN_ACCEPTANCE_FEATURES;
  for(const [cmd,args] of [['go',['test','-vet=off','-overlay',overlay,'-c','-o',binary,'./shape']],[binary,['-test.run=^TestReceiptRevisionPacketObservation$','-test.count=1','-test.v']]]){
   const r=spawnSync(cmd,args,{env,encoding:'utf8',timeout:55000,maxBuffer:16*1024*1024});
   assert.equal(r.status,0,`TestReceiptRevisionPacketObservation: ${cmd} ${args.join(' ')} failed, absent or skipped: ${r.error||''}\n${r.stdout||''}${r.stderr||''}`);
  }
  assert.ok(fs.existsSync(out),'TestReceiptRevisionPacketObservation: ./shape test absent, skipped or ran zero times; no packet');
  return JSON.parse(fs.readFileSync(out,'utf8')).packet;
 } finally { fs.rmSync(dir,{recursive:true,force:true}); }
}
function section(packet,name){
 const marker='\n\n# '+name+'\n\n';
 const at=packet.indexOf(marker);
 assert.notEqual(at,-1,'missing independent reviewer section: '+name);
 const body=packet.slice(at+marker.length);
 const end=body.indexOf('\n\n# ');
 return end<0?body:body.slice(0,end);
}
function check(packet,request,answers,correction){
 assert.equal(section(packet,'Request'),request,'exact Original Request including terminal LF');
 assert.equal(section(packet,'Questions and answers'),answers,'stored earlier Q&A');
 assert.equal(section(packet,'Operator correction (diagnostic only)'),correction,'separate diagnostic-only correction');
}
module.exports={capture,section,check};
if(require.main===module){
 const [mode,file]=process.argv.slice(2);
 const packet=JSON.parse(fs.readFileSync(file,'utf8')).packet;
 check(packet,'Add calc.is_even(n).\n','Round 1:\n1. What is the display limit?\n   answer: 1: Preserve the current 400-byte limit.','Clarify only the existing draft; preserve its executable contract.');
 console.log('packet accepted');
}
