'use strict';
const assert = require('node:assert/strict');
const fs = require('node:fs');
const {Given, When, Then} = require('@cucumber/cucumber');
const driver = require('./fix-held-kogen-shaping-d4e7a6d__driver/run.js');
const P = 'fix-held-kogen-shaping-d4e7a6d: ';
let observation;
Given(P + 'the supplied scripted Shape observer is available', function () {
  assert.ok(fs.existsSync(driver.harness), 'supplied Shape observer is missing');
});
When(P + 'a shaper whose Quint invariant always fails submits three times', {timeout: 115000}, function () {
  observation ||= driver.run();
});
Then(P + 'the shaping exit code is {int}', function (code) {
  driver.checks.exit(observation, code);
});
Then(P + 'the shaper received {int} requests', function (n) {
  driver.checks.requests(observation, n);
});
Then(P + 'the shaping ends with intent\\/not_ready: {string}', function (text) {
  driver.checks.notReady(observation, text);
});
Then(P + 'the not-ready output has the line {string}', function (line) {
  driver.checks.line(observation, line);
});
Then(P + 'the model file of the attempt still exists', function () {
  driver.checks.modelExists(observation);
});
