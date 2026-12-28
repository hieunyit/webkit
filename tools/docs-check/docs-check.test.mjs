import assert from 'node:assert/strict';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import test from 'node:test';
import { anchors, check, internalIds, links, slug, languages } from './docs-check.mjs';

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

test('internal IDs are found, legitimate tokens are not', () => {
  const ids = (md) => internalIds(md).map((m) => m.id);
  for (const planted of ['SEC-02', 'COR-01', 'TST-06', 'N-08', 'PR-16', 'R-H1', 'B7-L', 'B7-DOCP09', 'X8', 'P7', 'L4', 'PR #89']) {
    assert.deepEqual(ids(`## Tiêu đề (${planted})`), [planted]);
  }
  assert.deepEqual(ids('`TestL_X8_*`, `TestP_5_Isolated`'), ['TestL_X8_*', 'TestP_5_Isolated']);
  assert.deepEqual(ids('<!-- other agents add their section below -->'), ['<!-- other agents']);
  assert.deepEqual(
    ids(
      [
        'risk L1 to L3 (L3); `p7_test.go`, `go/webkit/p5_*_test.go`, `202612221000_p7_plugin_hardening.sql`',
        'WEBKIT-ENV-001…005, WEBKIT-CAP-001/002, RFC 9457, HTTP/2, UTF-16, SHA-256, PG16, S3, V2, NAT64, G201/G202, N+1',
        'rg -n -A3 x; `^[A-Z0-9_]+$`; DECISIONS 2026-12-12, spec 9.4, I18n',
        '<!-- core-api-catalog:begin -->',
      ].join('\n'),
    ),
    [],
  );
});

test('internal IDs fail only in reader-facing docs', (t) => {
  const root = fs.mkdtempSync(path.join(os.tmpdir(), 'docs-check-'));
  t.after(() => fs.rmSync(root, { recursive: true, force: true }));
  const files = ['README.md', 'docs/en/guides/core-api/a.md', 'docs/vi/runbook.md', 'docs/DECISIONS.md', 'CHANGELOG.md', 'docs/improvement/TASKS.md'];
  for (const rel of files) {
    fs.mkdirSync(path.dirname(path.join(root, rel)), { recursive: true });
    fs.writeFileSync(path.join(root, rel), 'ok\nsee SEC-02\n');
  }
  assert.deepEqual(check(root, files), [
    'README.md:2: internal ID: SEC-02',
    'docs/en/guides/core-api/a.md:2: internal ID: SEC-02',
    'docs/vi/runbook.md:2: internal ID: SEC-02',
  ]);
});

const tree = (t, files) => {
  const root = fs.mkdtempSync(path.join(os.tmpdir(), 'docs-check-'));
  t.after(() => fs.rmSync(root, { recursive: true, force: true }));
  for (const [rel, text] of Object.entries(files)) {
    fs.mkdirSync(path.dirname(path.join(root, rel)), { recursive: true });
    fs.writeFileSync(path.join(root, rel), text);
  }
  return languages(root, Object.keys(files));
};
const EN = '# Title\n\n**English** · [Tiếng Việt](../vi/a.md)\n\nSet the "Tên máy chủ" field for Nguyễn Văn.\n\n```sh\nls # liệt kê mọi tệp\n```\n';
const VI = '# Tiêu đề\n\n[English](../en/a.md) · **Tiếng Việt**\n\nĐặt trường tên máy chủ.\n\n```sh\nls # list every file of the current directory, one per line\n```\n';

test('two versions in step pass, and a one-language document is left alone', (t) => {
  assert.deepEqual(
    tree(t, { 'docs/en/a.md': EN, 'docs/vi/a.md': VI, 'README.md': '# A\n', 'README.vi.md': '# B\n', 'docs/DECISIONS.md': 'Quyết định đã được ghi lại\n' }),
    [],
  );
});

test('a missing version fails in both directions', (t) => {
  assert.deepEqual(tree(t, { 'docs/en/a.md': '# A\n', 'docs/vi/b.md': '# B\n', 'SECURITY.vi.md': '# C\n' }), [
    'docs/vi/b.md: no English version (docs/en/b.md)',
    'SECURITY.vi.md: no English version (SECURITY.md)',
    'docs/en/a.md: no Vietnamese version (docs/vi/a.md)',
  ]);
});

test('different headings and code blocks fail', (t) => {
  assert.deepEqual(tree(t, { 'docs/en/a.md': `${EN}\n## More\n`, 'docs/vi/a.md': `${VI}\n### Thêm\n\n\`\`\`\nx\n\`\`\`\n` }), [
    'docs/vi/a.md: headings differ from docs/en/a.md (2 and 2), from heading 2',
    'docs/vi/a.md: 2 code block(s), docs/en/a.md has 1',
  ]);
});

test('mixed text and links to the other language fail', (t) => {
  assert.deepEqual(
    tree(t, {
      'docs/en/a.md': `${EN}\nĐoạn này chưa được dịch.\n\nSee [b](../vi/b.md).\n`,
      'docs/vi/a.md': `${VI}\nThis paragraph is still written in English, not Vietnamese.\n\nXem [b](../en/b.md).\n`,
      'docs/en/b.md': '# B\n',
      'docs/vi/b.md': '# B\n',
    }),
    [
      'docs/en/a.md:11: Vietnamese text in the English version',
      'docs/en/a.md:13: links to the other language: ../vi/b.md',
      'docs/vi/a.md:11: not translated into Vietnamese',
      'docs/vi/a.md:13: links to the other language: ../en/b.md',
    ],
  );
});
