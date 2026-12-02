'use strict';
const { Given, Then } = require('@cucumber/cucumber');
const { capture, observe } = require('./shape-context-inputs-local-receipt__driver/observe.js');

Given('shape-context-inputs-local-receipt: the model-free {word} fixture has completed and captured its provider input', function (kind) {
  this.capture = capture(kind);
});

Then('shape-context-inputs-local-receipt: the retained {word} receipt matches the wire including {word} with reason {word}', function (kind, disposition, reason) {
  observe(kind, this.capture, disposition, reason);
});
