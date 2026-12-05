'use strict';

const assert = require('node:assert/strict');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const { spawnSync } = require('node:child_process');

const slug = 'shape-log-round-feedback';
const test = 'TestShapeRoundFeedbackAcceptance';
const where = `${test} (./shape observation)`;
const root = process.cwd();
const source = path.join(root, `features/steps/${slug}__driver/observe_test.go.txt`);
let compiled;

function run(command, args, options) {
  const r = spawnSync(command, args, { encoding: 'utf8', ...options });
  assert.equal(r.status, 0, `${where}: ${command} ${args.join(' ')} exited ${r.status}; ${r.error || r.signal || ''}\n${r.stdout}${r.stderr}`);
  return r.stdout;
}

function capture(mode) {
  const env = Object.fromEntries(Object.entries(process.env).filter(([k]) => !k.startsWith('KOGEN_ACCEPTANCE_')));
  if (!compiled) {
    const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'kogen-round-feedback-'));
    process.on('exit', () => fs.rmSync(dir, { recursive: true, force: true }));
    const overlayFile = path.join(dir, 'overlay.json');
    const goFile = path.join(dir, 'observe_test.go');
    const bin = path.join(dir, 'shape.test');
    fs.copyFileSync(source, goFile);
    fs.writeFileSync(overlayFile, JSON.stringify({ Replace: { [path.join(root, 'shape/round_feedback_acceptance_test.go')]: goFile } }));
    run('go', ['test', '-c', '-vet=off', '-overlay', overlayFile, '-o', bin, './shape'], { env, timeout: 85000 });
    compiled = { dir, bin };
  }
  const report = path.join(compiled.dir, 'result.json');
  fs.rmSync(report, { force: true });
  const output = run(compiled.bin, ['-test.run', `^${test}$`, '-test.count=1', '-test.timeout=22s'], {
    cwd: path.join(root, 'shape'),
    env: { ...env, ROUND_FEEDBACK_CASE: mode, ROUND_FEEDBACK_REPORT: report }, timeout: 25000,
  });
  assert.ok(fs.existsSync(report), `${where}: built binary exited 0 but no report; test absent, skipped or ran zero times\n${output}`);
  return JSON.parse(fs.readFileSync(report, 'utf8'));
}

function refusalText(sent) {
  const parts = sent.match(/^Time: [^\n]*\n\n([\s\S]*)\n\nCumulative proposal manifest: ([\s\S]+)$/);
  assert.ok(parts, `${where}: expected time and proposal metadata around the executor's actual refusal`);
  return parts[1].split('\n');
}

function capped(text, limit) {
  let bytes = 0;
  let output = '';
  for (const char of text) {
    bytes += Buffer.byteLength(char);
    if (bytes > limit) break;
    output += char;
  }
  return output;
}

function observe(report, mode, headline, more, limit) {
  const sizes = { short: [5, 6], long: [9], ready: [] }[mode];
  const rounds = sizes.length + 1;
  assert.equal(report.exit, 0, `${where}: Shape exit ${report.exit}: ${report.error}\n${report.progress}`);
  assert.equal(report.error, '', `${where}: Shape returned an error`);
  assert.equal(report.published, true, `${where}: successful session did not publish an Intent`);
  assert.deepEqual(report.refused || [], sizes.map((_, i) => `${i + 1}:validation`), `${where}: actual gate refusals`);
  assert.equal(report.feedback.length, rounds, `${where}: executor rounds`);
  assert.equal(report.feedback[0], '', `${where}: first executor round must have no feedback`);
  const lines = report.progress.split('\n');
  const starts = lines.flatMap((line, i) => {
    const m = line.match(/^kogen: shaping \(external round (\d+), \d+ s\)$/);
    return m ? [{ round: Number(m[1]), i }] : [];
  });
  assert.deepEqual(starts.map(s => s.round), Array.from({ length: rounds }, (_, i) => i + 1), `${where}: announced external rounds`);

  const headers = lines.flatMap((line, i) => /^kogen: round \d+ feedback:/.test(line) ? [i] : []);
  if (mode === 'ready') {
    assert.equal(headers.length, 0, `${where}: first-round ready Intent must not print a round 1 feedback line`);
    return;
  }

  sizes.forEach((size, idx) => {
    const n = idx + 1;
    const refusal = refusalText(report.feedback[n]);
    assert.equal(refusal[0], headline, `${where}: actual gate feedback headline for round ${n}`);
    assert.equal(refusal.length, size, `${where}: actual gate feedback line count for round ${n}`);
    if (mode === 'long') {
      assert.deepEqual(refusal.slice(1, 4).map(s => Buffer.byteLength(`  ${s}`)), [limit - 1, limit, limit + 1], `${where}: fixture exercises adjacent byte lengths including indentation`);
      assert.ok(Buffer.byteLength(refusal[4]) > limit && refusal[4].includes('é'), `${where}: fixture exercises a multibyte cut`);
    }
    const header = `kogen: round ${n} feedback: `;
    const expected = refusal.slice(0, more + 1).map((text, i) => capped((i === 0 ? header : '  ') + text, limit));
    const pos = lines.findIndex(line => line.startsWith(header));
    assert.ok(pos > starts[idx].i && pos < starts[n].i, `${where}: expected ${expected[0]} before kogen: shaping (external round ${n + 1}`);
    let end = pos + 1;
    while (end < lines.length && lines[end].startsWith('  ')) end++;
    assert.ok(end <= starts[n].i, `${where}: feedback for round ${n} must end before the next round starts`);
    assert.deepEqual(lines.slice(pos, end), expected, `${where}: exact feedback excerpt for round ${n} (first line and up to ${more} two-space continuations; ${limit} bytes per line)`);
  });
  assert.equal(headers.length, sizes.length, `${where}: one feedback header per refused round and none for the ready round`);
}

if (require.main === module) {
  const [polarity] = process.argv.slice(2);
  const fixture = JSON.parse(fs.readFileSync(`.kogen/intents/${slug}/observer.json`, 'utf8'));
  const check = (r, mode) => observe(r, mode, 'invalid submission:', 5, 300);
  if (polarity === 'good') {
    for (const mode of ['short', 'long', 'ready']) check(fixture[mode], mode);
    console.log('observer accepted real progress from all three runs');
  } else if (polarity === 'bad') {
    const report = fixture.long;
    const raw = refusalText(report.feedback[1])[3];
    const original = capped(`  ${raw}`, 300);
    assert.ok(report.progress.includes(`${original}\n`), `${where}: control input lacks the clipped line`);
    report.progress = report.progress.replace(`${original}\n`, `  ${raw}\n`);
    assert.throws(() => check(report, 'long'), /exact feedback excerpt for round 1/, `${where}: observer accepted an overlong line`);
    fixture.ready.progress += 'kogen: round 1 feedback: accepted\n';
    assert.throws(() => check(fixture.ready, 'ready'), /must not print a round 1 feedback line/, `${where}: observer accepted feedback for a ready Intent`);
    console.log('observer rejected an overlong line and feedback for a ready Intent');
    process.exitCode = 1;
  } else {
    throw new Error('expected good or bad');
  }
} else {
  const { When, Then } = require('@cucumber/cucumber');
  When(`${slug}: a maintainer runs the {string} external Shape session`, { timeout: 115000 }, function (mode) {
    this.feedbackCase = mode;
    this.roundFeedbackReport = capture(mode);
  });
  Then(`${slug}: each refusal is shown before the next round as {string} with up to {int} more lines and at most {int} bytes per line`, function (headline, more, limit) {
    observe(this.roundFeedbackReport, this.feedbackCase, headline, more, limit);
  });
  Then(`${slug}: a ready first submission produces no round 1 feedback line`, function () {
    observe(this.roundFeedbackReport, 'ready');
  });
}
