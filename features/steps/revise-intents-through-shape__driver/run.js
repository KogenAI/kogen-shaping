const assert = require('node:assert/strict');
const { spawn, execFileSync } = require('node:child_process');
const fs = require('node:fs');
const http = require('node:http');
const os = require('node:os');
const path = require('node:path');
const { once } = require('node:events');

const slug = 'swatch';
const dir = `.kogen/intents/${slug}`;
const intent = `${dir}/intent.md`;
const feature = `${dir}/acceptance.feature`;
const approval = `.kogen/local/approvals/${slug}.json`;
const pending = `.kogen/local/shaping/${slug}/state.json`;
const receipt = `.kogen/local/provenance/${slug}/current.json`;
const ready = `.kogen/local/readiness/${slug}.json`;
const guard = 'guard.txt';
const shared = 'features/steps/shared.js';
const step = key => `features/steps/${slug}__${key}.js`;
const pkg = (key, decision = 'Use a named swatch.', invalid = false) => ({
  [intent]: `# Show the ${key} swatch\n\nSlug: ${slug}\nModel: not applicable — a static swatch\nAcceptance:\n- ${feature}\n- ${step(key)}\n\nShow the ${key} swatch.\n\n## Decisions\n- ${decision} (source: ${key === 'violet' ? 'answer 1' : 'request'})\n\n## Source comparison\n- The requested visible swatch is specified here and exercised by the scenario.\n\n## Tests\n- The swatch is visible: check the displayed swatch (scenario)\n\n## Feasibility\n- none\n`,
  [feature]: `Feature: ${key} swatch\n  Scenario: Show ${key}\n    Then ${slug}: the displayed swatch is ${key}\n`,
  [step(key)]: invalid ? 'this is not JavaScript\n' : `const {Then} = require('@cucumber/cucumber');\nThen('${slug}: the displayed swatch is ${key}', function () { require('node:assert/strict').equal(require('node:fs').readFileSync('swatch.txt','utf8').trim(), '${key}'); });\n`,
});
const entries = files => Object.entries(files).map(([path, content]) => ({ path, content }));
const call = (name, id, args) => ({ type: 'function_call', call_id: id, name, arguments: JSON.stringify(args) });
const shellQuote = text => `'${text.replaceAll("'", "'\\''")}'`;
const all = ['amber', 'blue', 'green', 'violet'].flatMap(key => Object.keys(pkg(key))).concat([guard, shared]);
const capture = (root, paths) => Object.fromEntries([...new Set(paths)].sort().map(p => {
  const full = path.join(root, p);
  return [p, fs.existsSync(full) ? fs.readFileSync(full).toString('base64') : null];
}));
const compact = paths => Object.fromEntries(Object.entries(paths).filter(([, bytes]) => bytes !== null));
const expected = files => Object.fromEntries(Object.entries(files).map(([p, bytes]) => [p, Buffer.from(bytes).toString('base64')]));

async function open(assembled) {
  const tmp = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), 'shape-revision-')));
  const root = path.join(tmp, 'project'), home = path.join(tmp, 'home');
  const requests = [], main = [];
  let script = [], received;
  const server = http.createServer(async (req, res) => {
    try {
      let raw = '';
      for await (const bytes of req) raw += bytes;
      const doc = JSON.parse(raw);
      requests.push(doc);
      const names = (doc.tools || []).map(t => t.name);
      const id = `fixture-${requests.length}`;
      const empty = {
        submit_examples: {items: []}, submit_example_check: {items: []},
        submit_decision_check: {items: []}, submit_literal_check: {items: []},
        submit_contract_review: {findings: [], environment: []}, submit_contract_confirmation: {verdicts: []},
      };
      let output;
      if (names.includes('submit_question_check')) {
        output = call('submit_question_check', id, {items: [1, 2].map(number => ({number, class: 'ui_ux', why: 'Visible choice', decision: ''}))});
      } else if (names.some(name => Object.hasOwn(empty, name))) {
        const name = names.find(name => Object.hasOwn(empty, name));
        output = call(name, id, empty[name]);
      } else {
        main.push(doc);
        output = script.shift();
        if (output === 'hold') { received?.(); return; }
      }
      if (!output) {
        res.writeHead(400, {'Content-Type': 'application/json'});
        res.end(JSON.stringify({error: {type: 'invalid_request_error', code: 'invalid_request_error', message: 'script exhausted'}}));
        return;
      }
      res.writeHead(200, {'Content-Type': 'text/event-stream', 'X-Request-Id': id});
      const frame = data => res.write(`data: ${JSON.stringify(data)}\n\n`);
      frame({type: 'response.output_item.done', output_index: 0, item: output});
      frame({type: 'response.completed', response: {id, model: 'gpt-6.1-sol', reasoning: {effort: 'high'}, usage: {input_tokens: 100, output_tokens: 30, input_tokens_details: {cached_tokens: 0}, output_tokens_details: {reasoning_tokens: 0}}}});
      res.end();
    } catch (err) { res.destroy(err); }
  });
  const close = async () => { server.closeAllConnections(); await new Promise(resolve => server.close(resolve)); fs.rmSync(tmp, {recursive: true, force: true}); };
  try {
    server.listen(0, '127.0.0.1');
    await once(server, 'listening');
    const env = {...process.env, HOME: home, GIT_CONFIG_NOSYSTEM: '1', KOGEN_PROVIDER_URL: `http://127.0.0.1:${server.address().port}`};
    // Only the fixture contains provider credentials. Do not inherit any provider auth route.
    delete env.KOGEN_AUTH_URL;
    const write = (p, text, mode) => { const f = path.join(root, p); fs.mkdirSync(path.dirname(f), {recursive: true}); fs.writeFileSync(f, text, {mode}); };
    write('../home/.kogen/credentials/chatgpt.json', JSON.stringify({access_token: 'access', refresh_token: 'refresh', client_id: 'oaiapp_fixture', expires_at: 2147480000}), 0o600);
    const git = (...args) => execFileSync('git', args, {cwd: root, env, stdio: ['ignore', 'pipe', 'pipe'], encoding: 'utf8'}).trim();
    fs.mkdirSync(root);
    git('init', '-q'); git('config', 'user.name', 'Fixture'); git('config', 'user.email', 'fixture@example.invalid'); git('config', 'commit.gpgsign', 'false');
    write('.gitignore', '.kogen/local/\n');
    write('README.md', '# Fixture\n');
    write(guard, 'protected\n'); write(shared, '// shared library\n');
    write('swatch.txt', 'white\n');
    write('.kogen/models.yaml', 'models:\n  shape: {provider: chatgpt, model: gpt-6.1-sol, effort: high}\n  build: {provider: chatgpt, model: gpt-6.1-sol, effort: high}\n  review: {provider: chatgpt, model: gpt-6.1-sol, effort: high}\n');
    write('.kogen/project.yaml', "version: 1\ncommands:\n  checks: [{name: unit, run: 'true'}]\n  acceptance: {run: 'sh accept.sh', steps_dir: features/steps}\nprotect: [guard.txt]\n");
    const { KOGEN_NODE: node, KOGEN_CUCUMBER: cucumber } = env;
    assert.ok(node && cucumber, 'existing KOGEN_NODE and KOGEN_CUCUMBER are required');
    write('accept.sh', `NODE_PATH=${shellQuote(cucumber)} exec ${shellQuote(node)} ${shellQuote(path.join(cucumber, '@cucumber/cucumber/bin/cucumber.js'))} --strict --require 'features/steps/*.js' --format "message:$KOGEN_ACCEPTANCE_REPORT" "$KOGEN_ACCEPTANCE_FEATURES"\n`);
    git('add', '-A'); git('commit', '-qm', 'Fixture');
    const local = path.join(tmp, 'kogen-shape');
    if (!assembled) execFileSync('go', ['build', '-o', local, './cmd/kogen-shape'], {timeout: 80000, stdio: 'pipe'});
    function run(bin, args, input = '', interrupt = false) {
      return new Promise((resolve, reject) => {
        const proc = spawn(bin, args, {cwd: root, env});
        let out = '', err = '';
        const stop = () => proc.kill('SIGINT');
        if (interrupt) received = stop;
        const timer = setTimeout(() => { proc.kill('SIGKILL'); reject(Error(`CLI timed out: ${args.join(' ')}\n${out}\n${err}`)); }, 22000);
        proc.on('error', err => { clearTimeout(timer); reject(err); });
        proc.stdout.on('data', data => { out += data; });
        proc.stderr.on('data', data => { err += data; });
        proc.stdin.on('error', () => {});
        proc.stdin.end(input);
        proc.on('close', (code, signal) => { clearTimeout(timer); received = undefined; resolve({code, signal, text: out + err}); });
      });
    }
    const cli = (args, stdin, interrupt) => run(assembled || 'kogen', ['intent', ...args], stdin, interrupt);
    const shape = (text, hash, interrupt) => {
      const revision = hash === undefined ? [] : ['--revise', hash];
      return assembled ? cli(['shape', slug, '-', ...revision], text, interrupt) : run(local, ['--project', root, '--slug', slug, '--request', '-', ...revision], text, interrupt);
    };
    return { root, write, git, cli, shape, requests, main, close, assembled,
      play: (...items) => { script = items; },
      help: () => assembled ? cli(['shape', '--help']) : run(local, ['--help']),
    };
  } catch (err) { await close(); throw err; }
}

const revisionName = 'submit_refinement';
const questions = call('submit', 'fixture-questions', {questions: [
  {question: 'Which color should the swatch be?', options: [{label: 'Violet'}, {label: 'Green'}]},
  {question: 'Which label should accompany it?', options: [{label: 'Full name'}, {label: 'Abbreviation'}]},
]});
const read = call('read_file', 'fixture-read', {path: 'swatch.txt'});
const original = pkg('amber');
const blue = pkg('blue');
const green = pkg('green');
const violet = pkg('violet', 'Use violet with the full name.');
const retry = item => [item, {...item, call_id: 'second'}, {...item, call_id: 'third'}];
const revise = args => call(revisionName, 'fixture-revision', args);
const ack = (name, files) => call(name, 'ack', {files: [{path: feature, content: files[feature]}]});
const version = result => result.text.match(/^SHA-256: ([0-9a-f]{64})$/m)?.[1];
const code = (result, wanted) => assert.equal(result?.code, wanted, result?.text);
const sourceState = f => capture(f.root, all.concat([approval, receipt, ready, pending]));
const inventory = f => {
  const scan = rel => {
    const abs = path.join(f.root, rel);
    return fs.existsSync(abs) ? fs.readdirSync(abs, { withFileTypes: true }).flatMap(e => {
      const child = `${rel}/${e.name}`;
      return e.isDirectory() ? scan(child) : [child];
    }) : [];
  };
  return compact(capture(f.root, [...scan(dir), ...scan('features/steps'), guard]));
};
const seed = async f => {
  f.play(read, call('submit', 'seed', {files: entries(original)}), ack('submit', original));
  const made = await f.shape('Show an amber swatch.');
  code(made, 0);
  const card = await f.cli(['approve', slug]);
  assert.ok(version(card), card.text);
  const hash = version(card);
  code(await f.cli(['approve', slug, hash, '--by', 'Fixture']), 0);
  return hash;
};

async function exercise(f, mode) {
  const row = {mode};
  if (mode === 'help') {
    row.help = await f.help();
    if (f.assembled) {
      row.old = await f.cli(['refine', '--help']);
      row.recoveryHelp = await f.cli(['recover', '--help']);
    }
    return row;
  }
  if (mode === 'answers' || mode === 'missing') {
    f.play(read, questions);
    code(await f.shape('Show a swatch with a visible color and label.'), 5);
    row.boundary = f.main.at(-1);
    if (mode === 'missing') {
      // The versioned pending state and its transcript are one durable question checkpoint.
      // Remove the checkpoint, retaining the public questions record which proves it is missing.
      fs.unlinkSync(path.join(f.root, pending));
    } else {
      const n = f.requests.length;
      row.partial = await f.shape('1: a');
      row.partialCalls = f.requests.length - n;
    }
    f.play(read, call('submit', 'done', {files: entries(violet)}), ack('submit', violet));
    const n = f.requests.length;
    row.result = await f.shape(mode === 'missing' ? '1: a\n2: a' : '2: a');
    row.calls = f.requests.length - n;
    row.next = f.requests[n];
    row.written = inventory(f);
    return row;
  }
  const hash = await seed(f);
  assert.ok(sourceState(f)[approval], 'seed must create an exact approval marker');
  if (mode === 'unexpected change') fs.appendFileSync(path.join(f.root, intent), '\nUnexpected local change.\n');
  row.before = {...sourceState(f), ...inventory(f)};
  row.head = f.git('rev-parse', 'HEAD');
  if (mode === 'replace') {
    f.play(revise({files: entries(blue), remove: [step('amber')]}), ack(revisionName, blue));
    row.result = await f.shape('Revise the swatch to blue and replace its acceptance step module.', hash);
    row.blue = inventory(f);
    if (row.result.code !== 0) return row;
    const newHash = version(await f.cli(['approve', slug]));
    assert.ok(newHash && newHash !== hash, 'revision card binds new version');
    code(await f.cli(['approve', slug, newHash, '--by', 'Fixture']), 0);
    f.play(revise({replace: true, files: entries(green)}), ack(revisionName, green));
    row.rewrite = await f.shape('Replace the entire owned package with a green swatch specification and acceptance.', newHash);
    row.green = inventory(f);
    if (row.rewrite.code !== 0) return row;
    row.approval = sourceState(f)[approval];
    row.staleApproval = await f.cli(['approve', slug, newHash, '--by', 'Fixture']);
    f.play();
    const n = f.requests.length;
    row.build = await f.cli(['build', slug]);
    row.buildCalls = f.requests.length - n;
    row.endHead = f.git('rev-parse', 'HEAD');
    return row;
  }
  if (mode === 'custody') {
    f.play('hold');
    row.stoppedBuild = await f.cli(['build', slug], '', true);
    const runs = path.join(f.root, '.kogen/local/runs');
    row.checkpoints = fs.existsSync(runs) ? fs.readdirSync(runs).map(id => `.kogen/local/runs/${id}/checkpoint.json`).filter(p => fs.existsSync(path.join(f.root, p))) : [];
    row.custodyBefore = capture(f.root, row.checkpoints);
    f.play(revise({files: entries(blue), remove: [step('amber')]}), ack(revisionName, blue));
  } else if (mode === 'a protected edit' || mode === 'a shared edit') {
    f.play(...retry(revise({files: entries({...blue, [mode === 'a protected edit' ? guard : shared]: 'not allowed'}), remove: [step('amber')]})));
  } else if (mode === 'failed readiness') {
    f.play(...retry(revise({files: entries(pkg('blue', undefined, true)), remove: [step('amber')]})));
  } else if (mode === 'a constraint refusal') {
    f.play(revise({constraint: 'fixture constraint; no replacement'}));
  } else if (mode === 'interruption') {
    f.play('hold');
  } else {
    assert.ok(mode === 'a stale hash' || mode === 'unexpected change', mode);
    f.play(revise({files: entries(blue), remove: [step('amber')]}));
  }
  const n = f.requests.length;
  const wrong = `${hash[0] === 'a' ? 'b' : 'a'}${hash.slice(1)}`;
  row.result = await f.shape('Revise the swatch to blue under the same slug.', mode === 'a stale hash' ? wrong : hash, mode === 'interruption');
  row.calls = f.requests.length - n;
  row.after = {...sourceState(f), ...inventory(f)};
  row.endHead = f.git('rev-parse', 'HEAD');
  if (row.checkpoints) row.custodyAfter = capture(f.root, row.checkpoints);
  return row;
}

function observe(row) {
  const { mode, result } = row;
  if (mode === 'help') {
    assert.match(row.help.text, /--revise/);
    if (row.old) {
      assert.notEqual(row.old.code, 0, row.old.text); assert.match(row.old.text, /unknown command/i);
      assert.match(row.recoveryHelp.text, /intent shape.*--revise/);
      assert.doesNotMatch(row.recoveryHelp.text, /intent refine/);
    }
    return;
  }
  if (mode === 'answers') {
    code(row.partial, 5); assert.equal(row.partialCalls, 0);
    assert.ok(row.next, 'the complete answer must reach the model');
    const prior = row.boundary.input;
    const next = row.next.input;
    assert.deepEqual(next.slice(0, prior.length), prior, 'exact saved request input must be replayed, not rebuilt from Q&A');
    assert.equal(next.filter(x => x.call_id === 'fixture-questions' && x.type === 'function_call').length, 1);
    assert.equal(next.filter(x => x.call_id === 'fixture-questions' && x.type === 'function_call_output').length, 1);
    const added = JSON.stringify(next.slice(prior.length));
    assert.equal(added.split('Violet').length - 1 >= 1, true, 'selected answer reaches the continuation');
    assert.equal(added.split('Full name').length - 1 >= 1, true);
    const answerBlock = next.slice(prior.length).filter(x => x !== undefined && JSON.stringify(x).includes('Violet') && JSON.stringify(x).includes('Full name') && x.type !== 'function_call');
    assert.equal(answerBlock.length, 1, 'exactly one complete answer boundary');
    code(result, 0);
    for (const [p, bytes] of Object.entries(expected(violet))) assert.equal(row.written[p], bytes, p);
    return;
  }
  if (mode === 'missing') {
    assert.notEqual(result.code, 0, result.text);
    assert.match(result.text, /(?:checkpoint|custody|transcript)/i);
    assert.equal(row.calls, 0);
    return;
  }
  if (mode === 'replace') {
    code(result, 0); code(row.rewrite, 0);
    for (const [actual, files] of [[row.blue, blue], [row.green, green]]) {
      assert.deepEqual(actual, {...expected(files), [guard]: row.before[guard], [shared]: row.before[shared]}, 'exact owned package plus unchanged neighbors');
    }
    assert.equal(row.approval, null);
    assert.notEqual(row.staleApproval.code, 0, row.staleApproval.text);
    assert.notEqual(row.build.code, 0, row.build.text);
    assert.match(row.build.text, /approv/i);
    assert.equal(row.buildCalls, 0);
    assert.equal(row.endHead, row.head);
    return;
  }
  assert.notEqual(result.code, 0, result.text);
  assert.notEqual(result.code, 2, 'valid invocation must get past argument parsing: ' + result.text);
  assert.deepEqual(row.after, row.before, `${mode}: package, approval and custody must be byte-identical`);
  assert.equal(row.endHead, row.head);
  if (mode === 'custody') {
    code(row.stoppedBuild, 130);
    assert.ok(row.checkpoints.length, 'the regular Build must actually leave a native checkpoint');
    assert.match(result.text, /(?:resume|recover).*(?:[a-f0-9]{8}|build)|(?:[a-f0-9]{8}|build).*?(?:resume|recover)/is);
    assert.deepEqual(row.custodyAfter, row.custodyBefore);
    assert.equal(row.calls, 0);
  } else if (mode === 'a stale hash' || mode === 'unexpected change') {
    assert.match(result.text, /stale|changed|current hash|hash_mismatch/i);
    assert.equal(row.calls, 0);
  } else {
    assert.ok(row.calls > 0, `${mode}: the scripted model must actually be reached`);
    if (mode === 'interruption') code(result, 130);
    if (mode === 'failed readiness') assert.match(result.text, /ready|acceptance|JavaScript|syntax/i);
    if (mode === 'a protected edit') assert.match(result.text, /guard\.txt/);
    if (mode === 'a shared edit') assert.match(result.text, /shared\.js/);
    if (mode === 'a constraint refusal') assert.match(result.text, /fixture constraint/);
  }
}

module.exports = {open, exercise, observe};

// Small observer controls use synthetic observations, not a substitute executable.
if (require.main === module) {
  const mode = process.argv[2];
  assert.ok(mode === 'good' || mode === 'bad');
  const ok = {code: 0, text: ''};
  const fail = text => ({code: 1, text});
  const prior = [{role: 'user', content: 'show a swatch'}, read,
    {type: 'function_call_output', call_id: read.call_id, output: '1\twhite'}];
  const questionOutput = {type: 'function_call_output', call_id: questions.call_id, output: 'Pending questions'};
  const answer = {role: 'user', content: '1: Violet\n2: Full name'};
  const boundaries = [...prior, questions, questionOutput, answer];
  const neighbors = {[guard]: 'guard', [shared]: 'shared'};
  const approvedState = {...expected(original), ...neighbors, [approval]: 'current'};
  const replaced = {mode: 'replace', result: ok, rewrite: ok, before: approvedState,
    blue: {...expected(blue), ...neighbors}, green: {...expected(green), ...neighbors}, approval: null,
    staleApproval: fail('stale'), build: fail('approval required'), buildCalls: 0, head: 'head', endHead: 'head'};
  const refusal = {before: approvedState, after: approvedState, head: 'head', endHead: 'head', calls: 0};
  const custody = {[pending]: 'saved bytes'};
  const answers = {mode: 'answers', partial: {code: 5}, partialCalls: 0, result: ok,
    boundary: {input: prior}, next: {input: boundaries}, written: expected(violet)};
  const checks = [
    [answers, {...answers, next: {input: [...boundaries, answer]}}],
    [{mode: 'missing', result: fail('missing checkpoint'), calls: 0}, {mode: 'missing', result: fail('missing checkpoint'), calls: 1}],
    [replaced, {...replaced, green: {...replaced.green, [step('blue')]: 'stale'}}],
    [{...refusal, mode: 'a stale hash', result: fail('stale version')}, {...refusal, mode: 'a stale hash', result: fail('stale version'), calls: 1}],
    [{...refusal, mode: 'failed readiness', result: fail('acceptance failed'), calls: 1}, {...refusal, mode: 'failed readiness', result: fail('acceptance failed'), calls: 1, after: {...approvedState, [approval]: null}}],
    [{...refusal, mode: 'custody', result: fail('resume Build aabbccdd'), stoppedBuild: {code: 130}, checkpoints: [pending], custodyBefore: custody, custodyAfter: custody},
      {...refusal, mode: 'custody', result: fail('resume Build aabbccdd'), stoppedBuild: {code: 130}, checkpoints: [pending], custodyBefore: custody, custodyAfter: {}}],
    [{mode: 'help', help: {text: '--revise'}, old: fail('unknown command'), recoveryHelp: {text: 'intent shape swatch - --revise HASH'}},
      {mode: 'help', help: {text: '--revise'}, old: ok, recoveryHelp: {text: 'intent refine'}}],
  ];
  if (mode === 'good') {
    for (const [good] of checks) observe(good);
    console.log('observer accepted all valid records');
  } else {
    for (const [, bad] of checks) assert.throws(() => observe(bad), {name: 'AssertionError'});
    console.log('observer rejected all corrupted records');
    process.exitCode = 23;
  }
}
