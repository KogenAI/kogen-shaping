'use strict';
const assert = require('node:assert/strict');
const fs = require('node:fs');
const {Given, Then} = require('@cucumber/cucumber');
const h = require('./deduplicate-unrelated-evidence-validation__driver/run.js');
const prefix = 'deduplicate-unrelated-evidence-validation: ';
Given(prefix + 'local file-open observations are available', function() {
  assert.equal(process.platform, 'linux', 'local acceptance uses Linux inotify');
  assert.ok(fs.statSync('shape/evidence_manifest.go').isFile());
});
Then(prefix + 'shared validation visits the unrelated entries and listed reads serve {string} without reopening them for counts {int} and {int}', {timeout: 115000}, function(body, first, second) {
  h.observePath(h.run('path'), [first, second], body);
});
Then(prefix + 'requested-file drift returns {string} without serving {string}', {timeout: 115000}, function(reason, changed) {
  h.observeDrift(h.run('drift'), reason, changed);
});
Then(prefix + 'an unrelated digest mismatch at shared validation returns class {string} reason {string} exit {int}', {timeout: 115000}, function(cls, reason, exit) {
  h.observeInvalid(h.run('invalid'), [cls, reason, exit]);
});
Then(prefix + 'the configured checks remain enabled for native verification and existing evidence regressions pass', {timeout: 115000}, function(text) {
  assert.deepEqual(h.configuredChecks(), JSON.parse(text), 'native verification must run the unchanged configured checks');
  assert.equal(h.run('existing').existing, true, 'TestDeduplicateUnrelatedEvidenceAcceptance via built ./shape test binary: existing evidence regressions must run and pass');
});
