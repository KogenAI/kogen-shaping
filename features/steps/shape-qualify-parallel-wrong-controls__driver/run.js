'use strict';
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const {spawn, spawnSync} = require('node:child_process');
const name = 'TestTwoWitnessQualification';
let bin, dir;
function build(){
  if(bin) return;
  dir=fs.mkdtempSync(path.join(os.tmpdir(),'pq-'));
  process.on('exit',()=>fs.rmSync(dir,{recursive:true,force:true}));
  const ov=path.join(dir,'overlay.json');
  fs.writeFileSync(ov,JSON.stringify({Replace:{[path.resolve('shape/pq_observation_test.go')]:path.join(__dirname,'observe_test.go.txt')}}));
  bin=path.join(dir,'shape.test');
  const p=spawnSync('go',['test','-c','-vet=off','-overlay',ov,'-o',bin,'./shape'],{encoding:'utf8',timeout:80000});
  if(p.status!==0) throw Error(`building ./shape ${name}: ${p.error||p.stderr}`);
}
const cpu=()=>os.cpus().reduce((r,c)=>[r[0]+c.times.idle,r[1]+Object.values(c.times).reduce((a,b)=>a+b,0)],[0,0]);
async function run(mode){
 build(); const out=fs.mkdtempSync(path.join(dir,mode));
 const env={...process.env,PQ_CASE:mode,PQ_DIR:out,PQ_SCRIPT:path.join(__dirname,'arm.py')};
 for(const k of Object.keys(env)) if(k.startsWith('KOGEN_ACCEPTANCE_')) delete env[k];
 const p=spawn(bin,[`-test.run=^${name}$`,'-test.v','-test.count=1','-test.timeout=23s'],{cwd:path.resolve('shape'),env});
 let log='',peak=0,free=Infinity,samples=0,start,end;
 for(const pipe of [p.stdout,p.stderr]) pipe.on('data',b=>{log+=b});
 const timer=setInterval(()=>{
  if(!fs.existsSync(path.join(out,'running'))||fs.existsSync(path.join(out,'result'))) return;
  const ps=spawnSync('ps',['-axo','pid=,ppid=,rss='],{encoding:'utf8',timeout:1000}); if(ps.status!==0)return;
  const rows=ps.stdout.trim().split('\n').map(x=>x.trim().split(/\s+/).map(Number)), ids=new Set([p.pid]);
  let size; do {size=ids.size; for(const [pid,parent] of rows) if(ids.has(parent)) ids.add(pid)}while(size!==ids.size);
  peak=Math.max(peak,1024*rows.reduce((s,[id,,rss])=>s+(ids.has(id)?rss:0),0));
  free=Math.min(free,process.availableMemory()); start ||= cpu(); end=cpu(); samples++;
 },100);
 let code;try{code=await new Promise((resolve,reject)=>{p.once('error',reject);p.once('close',resolve)})}finally{clearInterval(timer)}
 if(code!==0||!log.includes(`--- PASS: ${name} (`))throw Error(`./shape ${name} absent, skipped or failed; exit ${code}\n${log}`);
 const read=f=>JSON.parse(fs.readFileSync(path.join(out,f),'utf8'));
 const r=read('result'); r.host={peak,free,samples,idle:start&&end[1]>start[1]?(end[0]-start[0])/(end[1]-start[1]):null,cpus:os.availableParallelism()}; r.rows={};r.cases={};r.live=[];
 for(const f of fs.readdirSync(out)){
  if(f.endsWith('.json')){const row=read(f);r.rows[f.slice(0,-5)]=row;
   for(const pid of [row.pid,row.child].filter(Boolean)){const q=spawnSync('ps',['-p',String(pid),'-o','stat='],{encoding:'utf8'});if(q.status!==1 && !(q.status===0 && q.stdout.trim().startsWith('Z')))r.live.push(pid)}
  }else if(f.endsWith('.ndjson')){
   const docs=fs.readFileSync(path.join(out,f),'utf8').trim().split('\n').map(JSON.parse),names={},cases={},obs={};
   for(const d of docs){if(d.pickle)names[d.pickle.id]=d.pickle.name;if(d.testCase)cases[d.testCase.id]=names[d.testCase.pickleId];if(d.testCaseStarted)obs[d.testCaseStarted.id]={name:cases[d.testCaseStarted.testCaseId],steps:[]};if(d.testStepFinished)obs[d.testStepFinished.testCaseStartedId].steps.push(d.testStepFinished.testStepResult.status)}
   r.cases[f.split('.')[0]]=Object.values(obs);
  }
 }
 return r;
}
module.exports={run};
