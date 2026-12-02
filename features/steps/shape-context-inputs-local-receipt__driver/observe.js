'use strict';
const assert = require('node:assert/strict');
const { spawnSync } = require('node:child_process');
const { createHash } = require('node:crypto');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');

const test = 'TestCapturePinnedInputReceipt';
const sha = (s) => createHash('sha256').update(s, 'utf8').digest('hex');
function capture(kind) {
  const temp = fs.mkdtempSync(path.join(os.tmpdir(), 'pinned-input-'));
  try {
    const overlay = path.join(temp, 'overlay.json');
    const testSource = path.join(temp, 'capture_test.go');
    const output = path.join(temp, 'capture.json');
    fs.copyFileSync(path.join(__dirname, 'capture_test.go.txt'), testSource);
    fs.writeFileSync(overlay, JSON.stringify({ Replace: { [path.resolve(`shape/${test}_test.go`)]: testSource } }));
    const env = { ...process.env, PINNED_RECEIPT_MODE: kind, PINNED_RECEIPT_CAPTURE: output };
    // An isolated runner HOME may have an empty Go cache. Prefer the user's
    // already downloaded modules as a local proxy, without writing that cache.
    const downloads = path.join(os.userInfo().homedir, 'go/pkg/mod/cache/download');
    if (!env.GOPROXY && fs.existsSync(downloads)) {
      env.GOPROXY = `${require('node:url').pathToFileURL(downloads).href},https://proxy.golang.org,direct`;
    }
    delete env.KOGEN_ACCEPTANCE_REPORT;
    delete env.KOGEN_ACCEPTANCE_FEATURES;
    const r = spawnSync('go', ['test', '-vet=off', '-count=1', '-overlay', overlay, '-run', `^${test}$`, './shape'],
      { env, encoding: 'utf8', timeout: 105000, maxBuffer: 4 * 1024 * 1024 });
    const where = `${test}: go test ./shape (${kind}), status ${r.status}`;
    assert.equal(r.status, 0, `${where}: ${r.error || ''}\n${r.stdout || ''}${r.stderr || ''}`);
    assert.ok(fs.existsSync(output), `${where}: test absent, skipped or ran zero times; no capture`);
    return JSON.parse(fs.readFileSync(output, 'utf8'));
  } finally {
    fs.rmSync(temp, { recursive: true, force: true });
  }
}

function between(text, from, to) {
  const start = text.indexOf(from);
  const end = text.indexOf(to, start + from.length);
  assert.ok(start !== -1 && end !== -1, `wire section not found: ${from}`);
  return text.slice(start + from.length, end);
}
function expected(kind, c, disposition, reason) {
  const wire = c.wire.input[0].content.map((block) => block.text).join('\n');
  const entry = (kind, id, revision, full, disposition, reason, supplied = null) =>
    ({ kind, id, revision, sha256: sha(full), disposition, reason, supplied_sha256: supplied === null ? null : sha(supplied) });
  let request;
  const entries = [];
  if (kind === 'shape') {
    request = between(wire, '# Request\n\n', '\n\nEvidence manifest: ');
    const attachment = JSON.parse(between(wire, 'Evidence manifest: ', '\n\n'));
    assert.deepEqual(attachment.files, [{ path: c.name, sha256: sha(c.doc), bytes: Buffer.byteLength(c.doc) }], 'exact verified document reference supplied');
    assert.equal(attachment.sha256, sha(c.manifest));
    assert.ok(!JSON.stringify(c.wire).includes(c.doc.trim()), 'pinned document body absent from provider request');
    entries.push(entry('document', sha(`evidence:${c.name}`), null, c.doc, disposition, reason));
  } else {
    request = between(wire, '# Correction requested\n', '\n# Original authoritative contracts');
    const seen = between(wire, 'Configured protected files: ', '\n');
    const quoted = c.names.map((p) => JSON.stringify(p));
    assert.equal(seen, `[${quoted.slice(0, 50).join(', ')}, ...]`, 'only the first 50 configured paths reach Refine');
    assert.ok(!wire.includes(c.names[50]), 'last protected name is absent from provider request');
    entries.push(entry('summary', 'configured-protection', c.head, `[${quoted.join(', ')}]`, disposition, reason, seen));
    assert.ok(wire.includes(`--- ${c.path}\n${c.original}`), 'full original Intent supplied, not its published replacement');
    entries.push(entry('document', sha(`repo:${c.path}`), c.head, c.original, 'selected', 'included'));
  }
  assert.equal(request, c.request, 'wire carries exact effective request');
  assert.ok(wire.includes(c.readme), 'README supplied in full');
  entries.push(entry('document', sha('repo:README.md'), c.head, c.readme, 'selected', 'included'));
  return { request: { revision: kind === 'shape' ? 'issue:2' : null, sha256: sha(request), disposition: 'selected', reason: 'included' }, entries };
}

function sample(kind, c) {
  const fixture = JSON.parse(fs.readFileSync(path.resolve('.kogen/intents/shape-context-inputs-local-receipt/receipt-fixture.json'), 'utf8'));
  const event = fixture.find(e => e.kind === kind);
  event.invocation_id = c.wire.prompt_cache_key;
  for (const entry of event.input_manifest.entries) {
    if (entry.revision !== null) entry.revision = c.head;
  }
  return event;
}

function observe(kind, c, disposition, reason, known = null) {
  const want = known || expected(kind, c, disposition, reason);
  assert.equal((c.events || []).length, 1, `${kind}: missing or duplicate retained context_inputs receipt`);
  const e = c.events[0];
  assert.deepEqual(Object.keys(e).sort(), ['event', 'input_manifest', 'invocation_id', 'kind']);
  assert.equal(e.event, 'context_inputs');
  assert.equal(e.kind, kind);
  assert.equal(e.invocation_id, c.wire.prompt_cache_key, 'receipt belongs to the actual invocation');
  assert.match(e.invocation_id, /^[A-Za-z0-9._:-]{1,64}$/);
  const m = e.input_manifest;
  assert.deepEqual(Object.keys(m).sort(), ['entries', 'request', 'version']);
  assert.equal(m.version, 1);
  assert.deepEqual(m.request, want.request, 'effective request digest and revision');
  assert.ok(Array.isArray(m.entries));
  const order = m.entries.map((r) => `${r.kind}/${r.id}`);
  assert.deepEqual(order, [...new Set(order)].sort(), 'stable unique entry order');
  for (const r of m.entries) {
    assert.deepEqual(Object.keys(r).sort(), ['disposition', 'id', 'kind', 'reason', 'revision', 'sha256', 'supplied_sha256']);
    assert.match(r.kind, /^(document|rule|summary)$/);
    assert.match(r.id, /^[A-Za-z0-9._:-]{1,64}$/);
    assert.ok(r.revision === null || /^(?:[A-Za-z0-9._:-]{1,64})$/.test(r.revision));
    assert.ok(r.sha256 === null || /^[a-f0-9]{64}$/.test(r.sha256));
    assert.match(`${r.disposition}/${r.reason}`, /^(selected\/included|skipped\/(reference_only|not_available)|truncated\/display_limit)$/);
    if (r.disposition === 'truncated') assert.match(r.supplied_sha256, /^[a-f0-9]{64}$/);
    else assert.equal(r.supplied_sha256, null);
  }
  for (const r of want.entries) {
    assert.deepEqual(m.entries.find((e) => e.kind === r.kind && e.id === r.id), r, `${kind}: receipt does not match ${r.reason} wire input`);
  }
  assert.deepEqual(e, sample(kind, c), `${kind}: full receipt differs from the producer fixture`);
  const json = JSON.stringify(e);
  for (const raw of [c.root, c.request.trim(), c.doc?.trim(), c.name, c.names?.[0], c.path, c.original?.trim()]) {
    if (raw) assert.ok(!json.includes(raw), `${kind}: receipt contains private fixture data`);
  }
}

if (require.main === module) {
  const polarity = process.argv[2];
  assert.match(polarity, /^(good|bad)$/);
  try {
    for (const [kind, disposition, reason] of [['shape', 'skipped', 'reference_only'], ['refine', 'truncated', 'display_limit']]) {
      const c = capture(kind);
      c.events = [sample(kind, c)];
      if (polarity === 'bad' && kind === 'refine') {
        c.events[0].input_manifest.entries.find((e) => e.id === 'configured-protection').supplied_sha256 = sha('not the bytes sent');
      }
      observe(kind, c, disposition, reason);
    }
    console.log('receipt observer accepted both captures');
  } catch (e) {
    if (!e.message.startsWith('refine: receipt does not match display_limit wire input')) throw e;
    console.error('receipt observer rejected wrong supplied digest');
    process.exitCode = 1;
  }
}
module.exports = { capture, observe };
