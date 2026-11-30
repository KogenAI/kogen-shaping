'use strict';
const assert = require('node:assert/strict');
const fs = require('node:fs');
const {observe,check} = require('./observe');
if (require.main === module) {
const mode = process.argv[2];
assert.ok(mode === 'good' || mode === 'bad');
let source = fs.readFileSync('shape/approve.go','utf8');
// Normalize either candidate to the known-good copy-only implementation.
source = source.replaceAll('kogen intent refine "+slug+" <full-current-sha256> <correction-file>', 'kogen intent shape "+slug+" <correction-file> --revise <full-current-sha256>');
for (const hash of ['before','sha']) {
  source = source.replaceAll('kogen intent refine "+slug+" "+'+hash+'+" <correction-file>', 'kogen intent shape "+slug+" <correction-file> --revise "+'+hash+'+"');
}
if (mode === 'bad') {
  source = source.replaceAll('kogen intent shape "+slug+" <correction-file> --revise <full-current-sha256>', 'kogen intent refine "+slug+" <full-current-sha256> <correction-file>');
  for (const hash of ['before','sha']) source = source.replaceAll('kogen intent shape "+slug+" <correction-file> --revise "+'+hash+'+"', 'kogen intent refine "+slug+" "+'+hash+'+" <correction-file>');
}
const observations = observe(source);
const feature = fs.readFileSync('.kogen/intents/shape-revision-approval-advice/acceptance.feature','utf8');
const rows = [...feature.matchAll(/the ("[^"]*") refusal is ("[^"]*") with reason ("[^"]*")/g)].map(m => m.slice(1).map(JSON.parse));
assert.equal(rows.length,4);
let rejected = 0;
for (const row of rows) {
  try { check(observations,...row); }
  catch (e) { if (e.code !== 'ERR_ASSERTION') throw e; if (mode === 'good') throw e; rejected++; }
}
if (mode === 'good') { console.log('observer accepted four corrected diagnostics'); }
else { assert.equal(rejected,4); console.log('observer rejected four old diagnostics'); process.exitCode=1; }
}
