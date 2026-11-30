'use strict';
const {spawnSync} = require('node:child_process');
const fs = require('node:fs');
const assert = require('node:assert/strict');
const modulePath = 'github.com/KogenAI/kogen-build';
function run(args) {
  const r = spawnSync('go', args, {encoding:'utf8', env:{...process.env,GOWORK:'off'}, timeout:30000});
  return {status:r.status, stdout:r.stdout || '', stderr:r.stderr || String(r.error || '')};
}
function collect() {
  const manifest = run(['mod','edit','-json']);
  const selected = run(['list','-mod=readonly','-m','-json',modulePath]);
  const api = run(['doc','-all','./shape']);
  const m = manifest.status === 0 ? JSON.parse(manifest.stdout) : {};
  const s = selected.status === 0 ? JSON.parse(selected.stdout) : {};
  const input = api.stdout.match(/^type ShapeInput struct \{([\s\S]*?)^\}/m);
  return {
    manifestStatus:manifest.status, selectedStatus:selected.status, apiStatus:api.status,
    required:(m.Require || []).find(r => r.Path === modulePath) || null,
    replacements:m.Replace || [],
    selected:{Path:s.Path || null,Version:s.Version || null,Replace:s.Replace || null},
    reviseType:input && (input[1].match(/^\s+Revise\s+(\S+)/m) || [])[1] || null,
    exportedRefine:/^func Refine\(/m.test(api.stdout),
    exportedRefineInput:/^type RefineInput\b/m.test(api.stdout),
    diagnostics:[manifest.stderr,selected.stderr,api.stderr].filter(Boolean).join('\n')
  };
}
function check(o, version) {
  assert.equal(o.manifestStatus,0,'go mod edit -json failed: '+o.diagnostics);
  assert.equal(o.selectedStatus,0,'go list -mod=readonly -m -json '+modulePath+' failed: '+o.diagnostics);
  assert.equal(o.apiStatus,0,'go doc -all ./shape failed: '+o.diagnostics);
  assert.ok(o.required,'go.mod must explicitly require signed Build');
  assert.equal(o.required.Version,version,'explicit Build pin');
  assert.notEqual(o.required.Indirect,true,'Build must be a direct dependency');
  assert.deepEqual(o.replacements,[],'Shaping must not carry module replacements');
  assert.deepEqual(o.selected,{Path:modulePath,Version:version,Replace:null},'selected Build module with GOWORK=off');
  assert.equal(o.reviseType,'string','exported ShapeInput.Revise field type');
  assert.equal(o.exportedRefine,false,'exported shape.Refine must be removed');
  assert.equal(o.exportedRefineInput,false,'exported shape.RefineInput must be removed');
}
module.exports = {collect,check};
if (require.main === module) {
  if (process.argv[2] === 'collect') console.log(JSON.stringify(collect()));
  else {
    try {
      check(JSON.parse(fs.readFileSync(process.argv[2],'utf8')),process.argv[3]);
      console.log('observation accepted');
    } catch (_) { console.log('observation rejected'); process.exitCode=23; }
  }
}
