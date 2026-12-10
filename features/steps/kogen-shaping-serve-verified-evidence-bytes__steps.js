'use strict';
const assert = require('node:assert/strict');
const fs = require('node:fs');
const {Given, Then} = require('@cucumber/cucumber');
const h = require('./kogen-shaping-serve-verified-evidence-bytes__driver/run.js');
const prefix = 'kogen-shaping-serve-verified-evidence-bytes: ';
Given(prefix + 'the local evidence tool boundary is available', function() {
  assert.ok(fs.statSync('shape/evidence_manifest.go').isFile());
});
Then(prefix + 'a swap during a listed read serves {string} or a typed evidence refusal without {string}', {timeout: 115000}, function(verified, substitute) {
  h.provenance(h.run('provenance'), verified.replaceAll('\\t', '\t'), substitute);
});
Then(prefix + 'a distinct identical-content file is refused before reading and when swapped at opening without serving {string} with verified slice {string}', {timeout: 115000}, function(body, expected) {
  h.replaced(h.run('replaced'), expected.replaceAll('\\t', '\t'), body);
});
Then(prefix + 'the configured checks remain enabled for native verification and existing evidence regressions pass', {timeout: 115000}, function(text) {
  assert.deepEqual(h.configuredChecks(), JSON.parse(text), 'the native readiness checks must remain configured unchanged');
  const report = h.run('existing');
  h.baseline(report, '2\tverified evidence');
  assert.equal(report[0].existing, true, 'TestServeVerifiedEvidenceAcceptance via built ./shape binary: existing evidence regression functions must run and pass');
});
