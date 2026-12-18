// Minimal text edits of plugin.yaml that keep comments, order and formatting (`webkit-plugin add capability`).
// A YAML round trip would reflow long lines and move comments, so each edit splices the source at the position the
// parser reports, then re-parses the result and compares it with the expected document: anything unexpected is
// refused (WEBKIT-MANIFEST-002) and the file is left as it was.
import { isDeepStrictEqual } from 'node:util';
import { problem } from './problems.mjs';

const PLAIN = /^[A-Za-z0-9_][A-Za-z0-9_./@-]*$/;

/** A YAML scalar as written in the manifest: plain when safe, JSON-quoted otherwise. */
export const yamlScalar = (v) => (typeof v === 'string' ? (PLAIN.test(v) && !/^(?:true|false|null|yes|no|on|off|~)$/i.test(v) ? v : JSON.stringify(v)) : JSON.stringify(v));

const refuse = (why, hint) => problem('WEBKIT-MANIFEST-002', `plugin.yaml: ${why}`, { hint });

const lineStart = (raw, i) => raw.lastIndexOf('\n', i - 1) + 1;

function indentOf(raw, i) {
  const ind = raw.slice(lineStart(raw, i), i);
  if (!/^ *$/.test(ind)) return null;
  return ind;
}

/** Position and text that append `line` (a mapping entry or sequence item) after the node ending at `end`. */
function afterLine(raw, end, line) {
  if (end > 0 && raw[end - 1] === '\n') return [end, `${line}\n`];
  let eol = raw.indexOf('\n', end);
  if (eol < 0) eol = raw.length;
  return [eol, `\n${line}`];
}

/** Adds `key: valueText` to the block mapping at parentPath (valueText null: `key:` followed by the line nested). */
function insertKey(Y, raw, doc, parentPath, key, valueText, hintText, { after, nested = '' } = {}) {
  const parent = parentPath.length ? doc.getIn(parentPath, true) : doc.contents;
  if (parent === undefined || parent === null) {
    if (parentPath.length !== 1) throw refuse(`${parentPath.join('.')} is missing`, hintText);
    // e.g. no capabilities block yet: a new top-level mapping
    return insertKey(Y, raw, doc, [], parentPath[0], null, hintText, { nested: `  ${key}: ${valueText}` });
  }
  if (!Y.isMap(parent) || parent.flow) throw refuse(`${parentPath.join('.') || 'the document'} is not a block mapping`, hintText);
  if (!parent.items.length) throw refuse(`${parentPath.join('.')} is empty`, hintText);
  const indent = indentOf(raw, parent.items[0].key.range[0]);
  if (indent === null) throw refuse(`cannot find the indentation of ${parentPath.join('.') || 'the document'}`, hintText);
  const anchor = (after && parent.items.find((p) => p.key?.value === after)) || parent.items.at(-1);
  const end = anchor.value?.range ? anchor.value.range[1] : anchor.key.range[1];
  const text = valueText === null ? `${indent}${key}:\n${indent}${nested}` : `${indent}${key}: ${valueText}`;
  const [pos, ins] = afterLine(raw, end, text);
  return raw.slice(0, pos) + ins + raw.slice(pos);
}

function applyOne(Y, raw, edit) {
  const doc = Y.parseDocument(raw, { uniqueKeys: true });
  if (doc.errors.length) throw refuse(doc.errors[0].message, 'fix the YAML error first');
  const path = edit.path;
  const key = path.at(-1);
  const hintText = edit.hint;
  const node = doc.getIn(path, true);
  if (edit.op === 'append') {
    const v = yamlScalar(edit.value);
    if (node === undefined) return insertKey(Y, raw, doc, path.slice(0, -1), key, `[${v}]`, hintText);
    if (!Y.isSeq(node)) throw refuse(`${path.join('.')} is not a list`, hintText);
    if (node.items.some((i) => Y.isScalar(i) && i.value === edit.value)) return raw;
    if (node.flow) {
      const close = node.range[1] - 1;
      if (raw[close] !== ']') throw refuse(`cannot find the end of ${path.join('.')}`, hintText);
      if (!node.items.length) return raw.slice(0, close) + v + raw.slice(close);
      const lastEnd = node.items.at(-1).range[1];
      return raw.slice(0, lastEnd) + `, ${v}` + raw.slice(lastEnd);
    }
    if (!node.items.length) throw refuse(`${path.join('.')} is empty`, hintText);
    const indent = indentOf(raw, node.range[0]);
    if (indent === null) throw refuse(`cannot find the indentation of ${path.join('.')}`, hintText);
    const [pos, ins] = afterLine(raw, node.items.at(-1).range[1], `${indent}- ${v}`);
    return raw.slice(0, pos) + ins + raw.slice(pos);
  }
  if (edit.op === 'set') {
    const v = yamlScalar(edit.value);
    if (node === undefined) return insertKey(Y, raw, doc, path.slice(0, -1), key, v, hintText, { after: edit.after });
    if (!Y.isScalar(node) || !node.range) throw refuse(`${path.join('.')} is not a plain value`, hintText);
    if (node.value === edit.value) return raw;
    return raw.slice(0, node.range[0]) + v + raw.slice(node.range[1]);
  }
  throw new Error(`unknown edit ${edit.op}`);
}

function expected(js, edit) {
  const out = structuredClone(js ?? {});
  let o = out;
  for (const k of edit.path.slice(0, -1)) o = o[k] ??= {};
  const key = edit.path.at(-1);
  if (edit.op === 'append') {
    o[key] ??= [];
    if (!o[key].includes(edit.value)) o[key].push(edit.value);
  } else o[key] = edit.value;
  return out;
}

/**
 * Applies edits ({op: 'append' | 'set', path, value, after?, hint?}) to the manifest text. Returns the new text; throws
 * WEBKIT-MANIFEST-002 (the hint says what to write by hand) when an edit cannot be made without touching anything
 * else.
 */
export function editManifest(Y, raw, edits) {
  let text = raw;
  for (const edit of edits) {
    const before = Y.parseDocument(text, { uniqueKeys: true }).toJS();
    const next = applyOne(Y, text, edit);
    const doc = Y.parseDocument(next, { uniqueKeys: true });
    if (doc.errors.length || !isDeepStrictEqual(doc.toJS(), expected(before, edit))) {
      throw refuse(`editing ${edit.path.join('.')} would change more than intended`, edit.hint);
    }
    text = next;
  }
  return text;
}
