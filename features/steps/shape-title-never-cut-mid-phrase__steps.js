'use strict';
const assert = require('node:assert/strict');
const fs = require('node:fs');
const {Given, When, Then} = require('@cucumber/cucumber');
const driver = require('./shape-title-never-cut-mid-phrase__driver/run.js');
const P = 'shape-title-never-cut-mid-phrase: ';
let observation;
Given(P + 'the supplied recorded-reply Shape observer is available', function () {
  assert.ok(fs.existsSync(driver.harness), 'supplied Shape observer is missing');
});
When(P + 'the planner replies with an 80-character title and then a valid title', {timeout: 115000}, function () {
  observation ||= driver.run();
});
When(P + 'the planner replies with titles ending in "the", "of" and "and", each followed by a valid title', {timeout: 115000}, function () {
  observation ||= driver.run();
});
When(P + 'the planner answers the title problem with a valid title', {timeout: 115000}, function () {
  observation ||= driver.run();
});
Then(P + 'the planner is asked again with a problem naming the 50-character limit and asking for a complete imperative phrase', function () {
  driver.checks.askedAgain(observation);
});
Then(P + 'no stored title is a cut of the long title', function () {
  driver.checks.neverPrefix(observation);
});
Then(P + 'each of those titles is returned to the planner with the same problem', function () {
  driver.checks.danglingReturned(observation);
});
Then(P + 'the title {string} is accepted unchanged without any problem', function (title) {
  driver.checks.nounAccepted(observation, title);
});
Then(P + 'the planner prompt states the 50-character limit and the article, preposition and conjunction ending rule', function () {
  driver.checks.prompt(observation);
});
Then(P + 'the shape completes', function () {
  driver.checks.completes(observation);
});
Then(P + 'the stored title, which is the commit subject, is exactly {string}', function (title) {
  driver.checks.subject(observation, title);
});
