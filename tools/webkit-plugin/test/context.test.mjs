import { test } from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { spawnSync } from 'node:child_process';
import { Client } from '@modelcontextprotocol/sdk/client/index.js';
import { StdioClientTransport } from '@modelcontextprotocol/sdk/client/stdio.js';
import { lookup, markdown, tools } from '../lib/context.mjs';
import { TOOL_DIR } from '../lib/util.mjs';

const root = path.resolve(TOOL_DIR, '../..');
const bin = path.join(TOOL_DIR, 'bin/webkit-plugin.mjs');
const cli = (...args) => spawnSync(process.execPath, [bin, '--root', root, ...args], {
  cwd: os.tmpdir(), encoding: 'utf8', env: { ...process.env, WEBKIT_ROOT: os.tmpdir() },
});

test('CLI combines requested topics in order, deduplicates aliases and paginates without losing text', async () => {
  const query = 'crud,directory,notify,notifications,dataset';
  const out = cli('context', '--features', query, '--format', 'json', '--max-chars', '256');
  assert.equal(out.status, 0, out.stderr);
  let page = JSON.parse(out.stdout);
  assert.equal(page.nextOffset, 256);
  let text = page.text;
  while (page.nextOffset !== null) {
    page = await lookup(root, 'context', query, 512, page.nextOffset);
    text += page.text;
  }
  assert.equal(text, (await lookup(root, 'context', query, 16000)).text);
  assert.match(text, /crud\.md.*directory\.md.*notifications\.md.*datasets\.md/s);
  assert.equal(text.match(/## notifications —/g).length, 1);
  assert.match(cli('ui', 'describe', 'FormDialog').stdout, /onSubmit:/);
});

test('invalid CLI queries exit nonzero and never print a result', () => {
  for (const args of [['context', '../.env'], ['context', '__proto__'], ['sdk', 'describe'],
    ['context', '--format', 'html'], ['ui', '--offset', '-1'], ['context', '--max-chars', '16001'],
    ['context', 'crud', '--features', 'jobs'], ['sync', '--features', 'jobs']]) {
    const out = cli(...args);
    assert.equal(out.status, 1, JSON.stringify(args));
    assert.equal(out.stdout, '');
    assert.match(out.stderr, /webkit-plugin:/);
  }
});

test('guides resolve live, reject symlink sources and restrict names to the registry', async t => {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'wk-context-'));
  t.after(() => fs.rmSync(dir, { force: true, recursive: true }));
  const file = path.join(dir, 'docs/ai/backend/jobs.md');
  fs.mkdirSync(path.dirname(file), { recursive: true });
  for (const text of ['original', 'updated']) {
    fs.writeFileSync(file, text);
    assert.ok((await lookup(dir, 'context', 'jobs')).text.endsWith(text));
  }
  fs.unlinkSync(file);
  fs.symlinkSync(path.join(root, 'README.md'), file);
  await assert.rejects(lookup(dir, 'context', 'jobs'), /symlink/);
  await assert.rejects(lookup(dir, 'example', '../../.env'), /No match/);
  for (const kind of ['context', 'example']) {
    for (const id of (await lookup(root, kind)).text.split('\n'))
      assert.ok((await lookup(root, kind, id)).text.includes('docs/ai/'));
  }
});

test('contract lookup finds exact names, route aliases and partial matches', async () => {
  assert.match((await lookup(root, 'sdk', 'Deps.Record')).text, /func \(d Deps\) Record/);
  assert.doesNotMatch((await lookup(root, 'ui')).text, /PLUGIN_STATES|NavigationGuardContext/);
  assert.match((await lookup(root, 'ui', 'Button')).text, /ButtonProps/);
  assert.match((await lookup(root, 'api', 'GET /resources')).text, /listResources/);
  assert.match((await lookup(root, 'capabilities', 'users_search')).text, /core_read:users_directory/);
  assert.match((await lookup(root, 'capabilities', 'reporting.read')).text, /Unsupported bundle/);
  // DX2: catalog datasets and logical capabilities are looked up too (the same entries as capability-catalog.json)
  assert.match((await lookup(root, 'capabilities', 'core.jobs')).text, /datasets_read:core\.jobs/);
  assert.match((await lookup(root, 'capabilities', 'reporting.audit.aggregate')).text, /stats_audit_daily/);
  assert.match((await lookup(root, 'sdk', 'DirectoryU')).text, /DirectoryUser\nDirectoryUsers/);
});

test('developer MCP negotiates stdio, exposes only read-only lookups and enforces schemas', async t => {
  const transport = new StdioClientTransport({ command: process.execPath, args: [bin, 'developer-mcp', '--root', root], cwd: os.tmpdir() });
  const client = new Client({ name: 'webkit-smoke', version: '1.0.0' });
  t.after(() => client.close());
  await client.connect(transport);
  const listed = (await client.listTools()).tools;
  assert.deepEqual(listed.map(x => x.name).sort(), Object.values(tools).map(([name]) => name).sort());
  const cases = {
    context: 'frontend-list', sdk: 'DirectoryUsers', ui: 'DataTable', capabilities: 'iam.directory',
    example: 'user-assignment', api: 'getCurrentSession', architecture: 'overview',
  };
  for (const [kind, query] of Object.entries(cases)) {
    const [name] = tools[kind];
    assert.equal(listed.find(x => x.name === name).annotations.readOnlyHint, true);
    const res = await client.callTool({ name, arguments: { query, maxChars: 500 } });
    assert.ok(!res.isError, JSON.stringify(res));
    assert.equal(res.content[0].text, markdown(await lookup(root, kind, query, 500)));
  }
  for (const args of [{ root: '/' }, { query: '../.env' }, { maxChars: 50000 }, { query: 'x'.repeat(201) }]) {
    const res = await client.callTool({ name: 'webkit_context', arguments: args });
    assert.equal(res.isError, true);
  }
  const list = await client.callTool({ name: 'webkit_context', arguments: {} });
  assert.match(list.content[0].text, /frontend-list/);
  assert.match(list.content[0].text, /plugin-lifecycle/);
});

test('capability lookup lists every dataset and logical capability of the generated catalog (DX2)', async () => {
  const generated = JSON.parse(fs.readFileSync(path.join(root, 'tools/webkit-plugin/capability-catalog.json'), 'utf8'));
  const names = (await lookup(root, 'capabilities', 'list')).text.split('\n');
  for (const id of [...Object.keys(generated.datasets_read), ...Object.keys(generated.logical_capabilities)])
    assert.ok(names.includes(id), id + ' is missing from the capabilities list');
  const logical = (await lookup(root, 'capabilities', 'reporting.jobs.aggregate')).text;
  assert.match(logical, /logical capability/);
  assert.match(logical, /stats_jobs/);
});
