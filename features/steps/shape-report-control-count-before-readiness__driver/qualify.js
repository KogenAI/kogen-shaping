'use strict';
const fs = require('node:fs');
const {run, observe} = require('./run');

function qualify(mode) {
  const feature = fs.readFileSync('.kogen/intents/shape-report-control-count-before-readiness/acceptance.feature', 'utf8');
  const [over, at, invalid] = [...feature.matchAll(/^\s*(\{"wrong_in_manifest":.*\})\s*$/gm)].map(m => JSON.parse(m[1]));

  if (mode === 'good') {
    observe(run('valid', 7), at);
    observe(run('invalid', 8), invalid);
    console.log('observer accepted the boundary and invalid-manifest observations');
  } else if (mode === 'bad') {
    // Recorded baseline over-cap submission: same message, but both expensive phases ran.
    const late = {contract_requested: true, control_runs: 0, problems: ['- run cap: this candidate needs 9 runs (the correct implementation and 8 wrong ones), above the cap of 8 runs per candidate; nothing was run. Supply at most 7 wrong implementations.'], published: false, readiness_launched: true, wrong_in_manifest: 8};
    try {
      observe(late, over);
    } catch (err) {
      if (err.code !== 'ERR_ASSERTION' || err.actual !== late || err.expected !== over) throw err;
      console.log('observer rejected the recorded late refusal');
      process.exitCode = 23;
    }
  } else {
    throw new Error('expected good or bad');
  }
}

if (require.main === module) qualify(process.argv[2]);
