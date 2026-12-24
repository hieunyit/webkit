#!/usr/bin/env node
// DOCP-13: every internal link and #anchor in the tracked Markdown files must resolve. No dependencies, no network:
// external URLs are not checked. Historical notes are not checked as sources (links INTO them still are).
// Usage (repo root): node tools/docs-check/docs-check.mjs
import { execFileSync } from 'node:child_process';
import fs from 'node:fs';
import path from 'node:path';
import { pathToFileURL } from 'node:url';

export const HISTORICAL = ['docs/progress/', 'docs/review-ext/', 'docs/archive/', 'docs/audit/'];

// Blank out fenced code blocks and HTML comments, keeping line numbers.
function prose(markdown) {
  let fence = null;
  return markdown
    .replace(/<!--[\s\S]*?-->/g, (c) => c.replace(/[^\n]/g, ' '))
    .split('\n')
    .map((line) => {
      const m = /^\s*(?:>\s*)*(`{3,}|~{3,})(.*)$/.exec(line);
      if (fence) {
        if (m && m[1][0] === fence[0] && m[1].length >= fence.length && !m[2].trim()) fence = null;
        return '';
      }
      if (m) {
        fence = m[1];
        return '';
      }
      return line;
    });
}

// GitHub's heading anchor: rendered text, lower case, punctuation dropped, spaces to hyphens.
export function slug(heading) {
  return heading
    .split(/(`[^`]*`)/)
    .map((part) =>
      part.startsWith('`')
        ? part.slice(1, -1)
        : part
            .replace(/!?\[([^\]]*)\](\([^)]*\)|\[[^\]]*\])/g, '$1')
            .replace(/<[^>]+>/g, '')
            .replace(/(^|\W)_+([^_]+)_+(?=\W|$)/g, '$1$2'),
    )
    .join('')
    .trim()
    .toLowerCase()
    .replace(/[^\p{L}\p{M}\p{N}\p{Pc} -]/gu, '')
    .replace(/ /g, '-');
}

export function anchors(markdown) {
  const seen = new Map();
  const out = new Set();
  for (const line of prose(markdown)) {
    for (const m of line.matchAll(/<a\s[^>]*?(?:id|name)="([^"]+)"/g)) out.add(m[1]);
    const h = /^ {0,3}#{1,6}\s+(.*?)(?:\s+#+)?\s*$/.exec(line);
    if (!h) continue;
    const base = slug(h[1]);
    const n = seen.get(base) ?? 0;
    seen.set(base, n + 1);
    out.add(n ? `${base}-${n}` : base);
  }
  return out;
}

// [{line, target}] of inline links and images, reference definitions and HTML href/src.
export function links(markdown) {
  const out = [];
  prose(markdown).forEach((raw, i) => {
    const line = raw.replace(/(`+)(?:(?!\1).)+?\1/g, 'code');
    const found = [
      ...line.matchAll(/\]\(\s*(<[^>]*>|(?:[^()\s]|\([^()\s]*\))+)(?:\s+(?:"[^"]*"|'[^']*'))?\s*\)/g),
      ...line.matchAll(/^ {0,3}\[[^\]^]+\]:\s+(<[^>]*>|\S+)/g),
      ...line.matchAll(/<(?:a|img)\s[^>]*?(?:href|src)="([^"]*)"/g),
    ];
    for (const m of found) out.push({ line: i + 1, target: m[1].replace(/^<|>$/g, '') });
  });
  return out;
}

export function check(root, files) {
  const cache = new Map();
  const anchorsOf = (file) => {
    if (!cache.has(file)) cache.set(file, anchors(fs.readFileSync(file, 'utf8')));
    return cache.get(file);
  };
  const problems = [];
  for (const rel of files) {
    const file = path.join(root, rel);
    for (const { line, target } of links(fs.readFileSync(file, 'utf8'))) {
      if (!target || /^([a-z][a-z0-9+.-]*:|\/\/)/i.test(target)) continue;
      const hash = target.indexOf('#');
      let to = hash < 0 ? target : target.slice(0, hash);
      let frag = hash < 0 ? '' : target.slice(hash + 1);
      try {
        to = decodeURIComponent(to.split('?')[0]);
        frag = decodeURIComponent(frag);
      } catch {
        problems.push(`${rel}:${line}: malformed escape in ${target}`);
        continue;
      }
      let dest = !to ? file : to.startsWith('/') ? path.join(root, to) : path.resolve(path.dirname(file), to);
      if (path.relative(root, dest).startsWith('..') || !fs.existsSync(dest)) {
        problems.push(`${rel}:${line}: missing file: ${target}`);
        continue;
      }
      if (!frag) continue;
      if (fs.statSync(dest).isDirectory()) dest = path.join(dest, 'README.md');
      if (dest.endsWith('.md') && fs.existsSync(dest) && !anchorsOf(dest).has(frag)) {
        problems.push(`${rel}:${line}: missing anchor: ${target}`);
      }
    }
  }
  return problems;
}

if (process.argv[1] && import.meta.url === pathToFileURL(process.argv[1]).href) {
  const files = execFileSync('git', ['ls-files', '-z', '*.md'], { encoding: 'utf8' })
    .split('\0')
    .filter((f) => f && !HISTORICAL.some((d) => f.startsWith(d)) && fs.existsSync(f));
  const problems = check(process.cwd(), files);
  for (const p of problems) console.error(p);
  console.log(`docs-check: ${files.length} file(s), ${problems.length} broken link(s)`);
  process.exit(problems.length ? 1 : 0);
}
