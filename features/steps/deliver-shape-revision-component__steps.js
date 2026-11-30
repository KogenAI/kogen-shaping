'use strict';
const {When,Then} = require('@cucumber/cucumber');
const {collect,check} = require('./deliver-shape-revision-component__driver/observe');
When('deliver-shape-revision-component: I observe the Shaping API and selected Build with Go tooling', {timeout:120000}, function() {
  this.shapeComponentObservation = collect();
});
Then('deliver-shape-revision-component: Build is pinned to {string}, ShapeInput.Revise is a string and exported Refine and RefineInput are absent', function(version) {
  check(this.shapeComponentObservation,version);
});
