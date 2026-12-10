'use strict';
const assert = require('node:assert/strict');
function texts(observation) {
  assert.ok(Array.isArray(observation.input) && observation.input.length > 0, 'Shape made no provider input');
  const result = [];
  for (const message of observation.input) {
    if (typeof message.content === 'string') result.push(message.content);
    if (Array.isArray(message.content)) {
      for (const block of message.content) if (typeof block.text === 'string') result.push(block.text);
    }
  }
  assert.ok(result.length > 0, 'Shape provider input has no text blocks');
  return result;
}
function headings(text) {
  return Array.from(text.matchAll(/^(#{1,6})[ \t]+([^\n]+)$/gm), m => ({
    start: m.index, end: m.index + m[0].length, level: m[1].length, title: m[2]
  }));
}
function knowledgeHeading(h) { return /\bknowledge\b/i.test(h.title); }
function check(rule, observation, input) {
  assert.equal(observation.exit, 0, `Shape failed: ${observation.error}`);
  assert.equal(observation.error, '', 'Shape returned an error');
  assert.equal(observation.published, true, 'Shape did not complete publication');
  const blocks = texts(observation);
  const full = blocks.join('\n');
  assert.ok(blocks.some(t => t.includes(input.request)), 'provider input lost the request');
  if (rule === 'absent') {
    assert.ok(!blocks.some(t => headings(t).some(knowledgeHeading)), 'knowledge heading present without shape.md');
    return;
  }
  const knowledge = input.files['shape.md'];
  assert.equal(typeof knowledge, 'string', 'fixture lacks shape.md');
  assert.ok(blocks.some(t => t.includes(knowledge)), 'provider input lacks the full unmodified shape.md text');
  if (rule === 'contents') return;
  if (rule === 'isolation') {
    for (const file of ['build.md', 'review.md']) {
      assert.equal(typeof input.files[file], 'string', `fixture lacks ${file}`);
      assert.ok(!full.includes(input.files[file]), `provider input contains ${file} text`);
    }
    return;
  }
  assert.equal(rule, 'heading', 'unknown observer rule');
  const candidates = [];
  for (const text of blocks) {
    const hs = headings(text);
    for (let i = 0; i < hs.length; i++) {
      const h = hs[i];
      if (!knowledgeHeading(h) || !/\bshape\b/i.test(h.title) || !/\bphase\b/i.test(h.title)) continue;
      const next = hs.slice(i + 1).find(n => n.level <= h.level);
      const end = next ? next.start : text.length;
      const section = text.slice(h.end, end);
      const direct = section.replace(/^\r?\n(?:[ \t]*\r?\n)*/, '');
      if (direct.startsWith(knowledge) && !section.includes(input.request)) candidates.push({text, start: h.start, end});
    }
  }
  assert.ok(candidates.length > 0, 'full file must be directly under a heading naming knowledge for the Shape phase, with the request outside its section');
}
module.exports = {check};

// Targeted final-byte controls exercise every assertion group, independently of product red.
if (require.main === module) {
  const input = {request: 'Add calc.is_even(n).', files: {
    'shape.md': 'Constitution: user control.\nRoadmap: calculator.\nBrand: café.\nEND',
    'build.md': 'BUILD-ONLY-TEXT', 'review.md': 'REVIEW-ONLY-TEXT'
  }};
  const present = '# Request\n\n' + input.request + '\n\n# Knowledge for the Shape phase\n\n' + input.files['shape.md'] + '\n\n# Next section\n';
  const absent = '# Request\n\n' + input.request + '\n\n# Next section\n';
  const obs = text => ({exit: 0, error: '', published: true, input: [{role: 'user', content: [{type: 'input_text', text}]}]});
  try {
    if (process.argv[2] === 'good') {
      for (const rule of ['contents', 'isolation', 'heading']) check(rule, obs(present), input);
      check('absent', obs(absent), {request: input.request, files: {}});
      console.log('accepted');
    } else {
      const cases = [
        ['contents', present.replace(input.files['shape.md'], 'Constitution: user control.')],
        ['contents', present.replace(input.request, 'lost request')],
        ['isolation', present + input.files['build.md']],
        ['isolation', present + input.files['review.md']],
        ['absent', present],
        ['heading', present.replace('Knowledge for the Shape phase', 'Knowledge for the Build phase')],
        ['heading', present.replace(input.files['shape.md'], 'intervening explanation\n' + input.files['shape.md'])],
        ['heading', '# Knowledge for the Shape phase\n\n' + input.files['shape.md'] + '\n' + input.request]
      ];
      for (const [rule, text] of cases) {
        let rejected = false;
        try { check(rule, obs(text), input); } catch (_) { rejected = true; }
        if (!rejected) throw new Error('bad fixture accepted for ' + rule);
      }
      console.log('rejected');
      process.exitCode = 1;
    }
  } catch (e) {
    console.error(e.message);
    process.exitCode = 2;
  }
}
