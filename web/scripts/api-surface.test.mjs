// ARC-04: node --test scripts/api-surface.test.mjs. Builds tiny declaration packages in a temp directory and checks
// the snapshot lines and how tools/apisurface/classify.mjs judges their changes.
import assert from 'node:assert/strict';
import { mkdirSync, mkdtempSync, rmSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { test } from 'node:test';

import { classify } from '../../tools/apisurface/classify.mjs';
import { snapshots } from './api-surface.mjs';

const BASE = `
export interface ButtonProps { label?: string; id: string }
export declare function Button(props: ButtonProps): null;
export declare function Card({ title }: { title?: string }): null;
interface Hidden { a?: number }
export declare const config: { limits: Hidden; run(): void };
/** @experimental */
export declare function young(): void;
export declare const gone: number;
export * from './more';
`;

function snapshot(index, more = 'export type Mode = "a" | "b";\n') {
  const root = mkdtempSync(join(tmpdir(), 'api-surface-'));
  try {
    const dist = join(root, 'packages/fixture/dist');
    mkdirSync(dist, { recursive: true });
    writeFileSync(join(root, 'packages/fixture/package.json'), '{"name":"fixture","types":"./dist/index.d.ts"}');
    writeFileSync(join(dist, 'index.d.ts'), index);
    writeFileSync(join(dist, 'more.d.ts'), more);
    return snapshots(root, ['fixture']).fixture;
  } finally {
    rmSync(root, { recursive: true, force: true });
  }
}

const breaking = (from, to) => classify(snapshot(BASE), snapshot(BASE.replace(from, to))).map((b) => b.reason);

test('lists exports, members and reachable local types, the same every time', () => {
  const text = snapshot(BASE);
  for (const line of [
    'interface ButtonProps',
    'member ButtonProps label?: string',
    'function Button(props: ButtonProps): null',
    'member Card#0 title?: string',
    'interface ~Hidden',
    'member ~Hidden a?: number',
    'prop config limits: Hidden',
    '[exp] function young(): void',
    "type Mode = \"a\" | \"b\"",
  ]) {
    assert.ok(text.split('\n').includes(line), `missing line ${line} in:\n${text}`);
  }
  assert.equal(snapshot(BASE), text);
});

test('removing or changing an export is breaking', () => {
  assert.notDeepEqual(breaking('export declare const gone: number;', ''), []);
  assert.notDeepEqual(breaking('gone: number', 'gone: string'), []);
  assert.notDeepEqual(breaking("export * from './more';", ''), []);
});

test('optional to required, and a new required prop, are breaking', () => {
  assert.notDeepEqual(breaking('label?: string', 'label: string'), []);
  assert.notDeepEqual(breaking('title?: string', 'title: string'), []);
  assert.notDeepEqual(breaking('id: string }', 'id: string; size: number }'), []);
  assert.notDeepEqual(breaking('a?: number', 'a: number'), []);
});

test('adding an export or an optional prop is additive; experimental exports may go', () => {
  assert.deepEqual(breaking('export declare const gone', 'export declare const added: 1;\nexport declare const gone'), []);
  assert.deepEqual(breaking('id: string }', 'id: string; size?: number }'), []);
  assert.deepEqual(breaking('/** @experimental */\nexport declare function young(): void;', ''), []);
});
