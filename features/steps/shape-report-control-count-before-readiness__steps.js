'use strict';
const {When, Then} = require('@cucumber/cucumber');
const {run, observe} = require('./shape-report-control-count-before-readiness__driver/run');
const prefix = 'shape-report-control-count-before-readiness: ';

When(prefix + 'Shape receives a/an {word} manifest with {int} wrong implementations', {timeout: 115000}, function (validity, wrong) {
  this.controlCountObservation = run(validity, wrong);
});

Then(prefix + 'the submission observations are:', function (expected) {
  observe(this.controlCountObservation, JSON.parse(expected));
});
