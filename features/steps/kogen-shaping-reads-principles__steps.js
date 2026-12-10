'use strict';
const {Given, When, Then} = require('@cucumber/cucumber');
const assert = require('node:assert/strict');
const driver = require('./kogen-shaping-reads-principles__driver/run.js');
const observer = require('./kogen-shaping-reads-principles__driver/observe.js');
const P = 'kogen-shaping-reads-principles: ';
Given(P + 'the request is', function (request) {
  this.knowledgeInput = {request, files: {}};
});
Given(P + 'the target repository has {string} containing', function (file, body) {
  assert.ok(['shape.md', 'build.md', 'review.md'].includes(file));
  this.knowledgeInput.files[file] = body;
});
Given(P + 'the target repository has no Shape knowledge file', function () {
  assert.equal(this.knowledgeInput.files['shape.md'], undefined);
});
When(P + 'Shape runs with the fake provider', {timeout: 115000}, function () {
  this.knowledgeObservation = driver.run(this.knowledgeInput);
});
Then(P + 'the provider input contains the full Shape knowledge and request', function () {
  observer.check('contents', this.knowledgeObservation, this.knowledgeInput);
});
Then(P + 'Shape completes and the provider input has no knowledge heading', function () {
  observer.check('absent', this.knowledgeObservation, this.knowledgeInput);
});
Then(P + 'the provider input contains Shape knowledge and none of the other phase texts', function () {
  observer.check('isolation', this.knowledgeObservation, this.knowledgeInput);
});
Then(P + 'the full file is directly under a heading naming knowledge for the Shape phase and the request is outside that section', function () {
  observer.check('heading', this.knowledgeObservation, this.knowledgeInput);
});
