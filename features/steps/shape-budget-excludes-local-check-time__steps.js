'use strict';
const assert = require('node:assert/strict');
const fs = require('node:fs');
const {Given, When, Then} = require('@cucumber/cucumber');
const driver = require('./shape-budget-excludes-local-check-time__driver/run.js');
const P = 'shape-budget-excludes-local-check-time: ';
let observations;
Given(P + 'the supplied charged time observer is available', function () {
  assert.ok(fs.existsSync(driver.harness), 'supplied charged time observer is missing');
});
When(P + 'the scripted accounts and the scripted shaping run', {timeout: 110000}, function () {
  observations ||= driver.run();
});
Then(P + 'the {string} observation equals', function (name, expected) {
  assert.deepStrictEqual(observations[name], JSON.parse(expected), `${name}: observation differs`);
});
