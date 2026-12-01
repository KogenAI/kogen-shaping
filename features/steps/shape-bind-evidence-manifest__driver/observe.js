'use strict';
const assert = require('node:assert/strict');
const fs = require('node:fs');

// mismatches lists the observation names whose value differs from the expectation.
function mismatches(observed, expected) {
  const bad = [];
  for (const name of Object.keys(expected)) {
    try {
      assert.deepStrictEqual(observed[name], expected[name]);
    } catch (e) {
      bad.push(name);
    }
  }
  return bad;
}

module.exports = {mismatches};

if (require.main === module) {
  const observed = JSON.parse(fs.readFileSync(process.argv[2], 'utf8'));
  const expected = JSON.parse(fs.readFileSync(process.argv[3], 'utf8'));
  if (mismatches(observed, expected).length === 0) {
    process.stdout.write('observation accepted\n');
  } else {
    process.stdout.write('observation rejected\n');
    process.exit(23);
  }
}
