'use strict';
const {When, Then} = require('@cucumber/cucumber');
const {run, history, current, refusal} = require('./shape-keep-readiness-history__driver/observe.js');
const prefix = 'shape-keep-readiness-history: ';

When(prefix + 'one model-free external Shape run submits a refused candidate, a correction and its exact acknowledgment', {timeout: 105000}, function () {
  this.history = run();
});
Then(prefix + 'the observations for {string} and {string} remain distinct and readable with no native requests', function (original, corrected) {
  history(this.history, original, corrected);
});
Then(prefix + 'the gate uses and reuses the observation for {string} when the correction is acknowledged', function (corrected) {
  current(this.history, corrected);
});
Then(prefix + 'the original contract refusal still references the observation for {string}', function (original) {
  refusal(this.history, original);
});
