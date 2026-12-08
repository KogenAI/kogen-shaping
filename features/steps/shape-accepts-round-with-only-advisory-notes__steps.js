'use strict';
const assert = require('node:assert/strict');
const fs = require('node:fs');
const {Given, When, Then} = require('@cucumber/cucumber');
const driver = require('./shape-accepts-round-with-only-advisory-notes__driver/run.js');
const P = 'shape-accepts-round-with-only-advisory-notes: ';
let observations;
Given(P + 'the supplied scripted Shape observer is available', function () {
  assert.ok(fs.existsSync(driver.harness), 'supplied Shape observer is missing');
});
When(P + 'the scripted shapings run', {timeout: 115000}, function () {
  observations ||= driver.run();
});
Then(P + 'the {string} case round {int} is accepted as ready', function (name, n) {
  driver.checks.ready(observations, name, n);
});
Then(P + 'the {string} case round {int} is not accepted and returns the readiness observations', function (name, n) {
  driver.checks.notReady(observations, name, n);
});
Then(P + 'the {string} case round {int} reply starts with', function (name, n, text) {
  driver.checks.startsWith(observations, name, n, text);
});
