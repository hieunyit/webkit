import assert from 'node:assert/strict';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import test from 'node:test';
import { anchors, check, links, slug } from './docs-check.mjs';

test('slugs follow GitHub', () => {
  assert.equal(slug('2.0b Nâng cấp, rollback và nhiều replica'), '20b-nâng-cấp-rollback-và-nhiều-replica');
  assert.equal(slug('`machine_tx` (thử nghiệm) & [link](x.md)'), 'machine_tx-thử-nghiệm--link');
  assert.equal(slug('_Ghi chú_ về <plugin>'), 'ghi-chú-về');
});

test('duplicate headings and explicit ids', () => {
  const got = anchors('# A\n\n## A\n<a id="x"></a>\n```\n# not a heading\n```\n');
  assert.deepEqual([...got].sort(), ['a', 'a-1', 'x']);
});

test('links in code and comments are ignored', () => {
  const md = '`[a](no.md)`\n```\n[b](no.md)\n```\n<!-- [c](no.md) -->\n[d](yes.md "t") ![e](<sp ace.png>)\n[f]: ref.md\n';
  assert.deepEqual(links(md).map((l) => [l.line, l.target]), [[6, 'yes.md'], [6, 'sp ace.png'], [7, 'ref.md']]);
});

test('broken files and anchors are reported', (t) => {
  const root = fs.mkdtempSync(path.join(os.tmpdir(), 'docs-check-'));
  t.after(() => fs.rmSync(root, { recursive: true, force: true }));
  fs.mkdirSync(path.join(root, 'docs'));
  fs.writeFileSync(path.join(root, 'docs', 'b.md'), '## Có đây\n');
  fs.writeFileSync(
    path.join(root, 'a.md'),
    [
      '# Top',
      '[ok](docs/b.md#c%C3%B3-%C4%91%C3%A2y) [dir](docs) [self](#top) [web](https://example.com/x#y) [abs](/docs/b.md)',
      '[gone](docs/c.md)',
      '[bad](docs/b.md#khong-co)',
      '[self](#nope)',
      '[out](../elsewhere.md)',
    ].join('\n'),
  );
  assert.deepEqual(check(root, ['a.md']), [
    'a.md:3: missing file: docs/c.md',
    'a.md:4: missing anchor: docs/b.md#khong-co',
    'a.md:5: missing anchor: #nope',
    'a.md:6: missing file: ../elsewhere.md',
  ]);
});
