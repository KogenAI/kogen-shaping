'use strict';
const assert = require('node:assert');
const {When, Then} = require('@cucumber/cucumber');
const {run} = require('./shape-wrong-impl-trials-run-in-parallel__driver/run');
const p = 'shape-wrong-impl-trials-run-in-parallel: ';
const wrongs = ['w1', 'w2', 'w3', 'w4'];

When(p + 'Shape runs the controls of four wrong implementations that each take 2 s on a process allowed {int} CPU(s)', {timeout: 115000}, function (cpus) {
  this.observed = run('speed', cpus);
  this.attach(JSON.stringify(this.observed), 'application/json');
});
When(p + 'Shape runs controls whose shared deadline passes during a batch of four wrong implementations on a process allowed {int} CPU(s)', {timeout: 115000}, function (cpus) {
  this.observed = run('deadline', cpus);
  this.attach(JSON.stringify(this.observed), 'application/json');
});

function ran(o) {
  for (const w of wrongs) {
    assert.ok(o.arms[w] && o.arms[w].start !== undefined && o.arms[w].end !== undefined, `wrong implementation ${w} did not run to its end: ${JSON.stringify(o.arms)}`);
  }
  assert.strictEqual(o.result.evidence, 4, `expected a verdict for each of the four wrong implementations: ${JSON.stringify(o.result)}`);
}

Then(p + 'the four trials finished in less than the sum of their own run times', function () {
  const o = this.observed;
  ran(o);
  const sum = wrongs.reduce((s, w) => s + o.arms[w].end - o.arms[w].start, 0);
  const wall = Math.max(...wrongs.map(w => o.arms[w].end)) - Math.min(...wrongs.map(w => o.arms[w].start));
  assert.ok(sum >= 8, `each trial should take at least 2 s, the sum was ${sum} s`);
  assert.ok(wall < sum, `the four trials took ${wall} s from the first start to the last end, not less than the ${sum} s sum of their run times`);
});

Then(p + 'the trials ran one after another in order', function () {
  const o = this.observed;
  ran(o);
  for (let i = 1; i < wrongs.length; i++) {
    const [prev, next] = [o.arms[wrongs[i - 1]], o.arms[wrongs[i]]];
    assert.ok(next.start >= prev.end, `${wrongs[i]} started at ${next.start} before ${wrongs[i - 1]} ended at ${prev.end}: ${JSON.stringify(o.arms)}`);
  }
});

Then(p + 'Shape reports the controls time cap', function () {
  const o = this.observed, lines = o.result.lines;
  assert.ok(lines.length > 0, `no problem line: ${JSON.stringify(o.result)}`);
  assert.match(lines[0], /^- time cap: the runs exceeded the total time cap of 300 seconds per candidate \(5 planned runs; the cap is the larger of 300 seconds and 60 seconds per planned run\) after \d+ of 5 runs completed; the check stopped\./, `first line: ${lines[0]}`);
  assert.ok(lines.includes('- wrong implementation "w4": no completed result before the deadline'), `the trial that passed the deadline is not reported missing: ${JSON.stringify(lines)}`);
  assert.ok(o.arms.w4 && o.arms.w4.start !== undefined && o.arms.w4.end === undefined, `w4 should have started and not ended: ${JSON.stringify(o.arms)}`);
});

Then(p + 'the time cap message has no average seconds per run', function () {
  const lines = this.observed.result.lines;
  assert.ok(lines.length > 0 && lines[0].startsWith('- time cap: the runs exceeded the total time cap'), `no time cap line: ${JSON.stringify(lines)}`);
  assert.ok(!lines[0].includes('on average'), `the message still gives an average: ${lines[0]}`);
});
