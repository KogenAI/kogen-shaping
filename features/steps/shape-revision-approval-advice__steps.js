'use strict';
const {Given, Then} = require('@cucumber/cucumber');
const {observe,check} = require('./shape-revision-approval-advice__driver/observe');
const P = 'shape-revision-approval-advice: ';
Given(P+'the existing approval fixtures produce the four recovery diagnostics', function () { observe(); });
Then(P+'the {string} refusal is {string} with reason {string}', function (mode, expected, reason) {
  check(observe(),mode,expected,reason);
});
