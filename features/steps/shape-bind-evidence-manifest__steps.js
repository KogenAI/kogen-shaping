'use strict';
const assert = require('node:assert/strict');
const {Then} = require('@cucumber/cucumber');
const driver = require('./shape-bind-evidence-manifest__driver/run.js');
const P = 'shape-bind-evidence-manifest: ';

// Each Then names one property in its own words; the observation "<group>/<key>" is what a
// scripted run of the component or of the standalone command measured for it.
Then(P + '{string} is observed as {string}', {timeout: 115000}, function (property, observation) {
  const [group, key] = observation.split('/');
  const source = group === 'cli' ? 'cli' : 'go';
  const values = driver.observed(group, source);
  assert.strictEqual(values[key], true, `${property}: observation ${observation} is ${JSON.stringify(values[key])}`);
});
