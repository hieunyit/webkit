// Minimal JSON Schema validator for plugin.schema.json (the keywords it uses: type, required, properties,
// additionalProperties, pattern, enum, minLength, maxLength, minimum, maximum, items, uniqueItems, oneOf, $ref to
// #/$defs). Avoids a runtime dependency on ajv.
import fs from 'node:fs';
import path from 'node:path';
import { TOOL_DIR } from './util.mjs';

export function loadSchema() {
  return JSON.parse(fs.readFileSync(path.join(TOOL_DIR, 'plugin.schema.json'), 'utf8'));
}

const typeOf = (v) => {
  if (v === null) return 'null';
  if (Array.isArray(v)) return 'array';
  if (Number.isInteger(v)) return 'integer';
  return typeof v;
};

const typeOk = (want, v) => {
  const t = typeOf(v);
  return want === t || (want === 'number' && t === 'integer');
};

/** Returns a list of "path: message" errors (empty when valid). */
export function validate(schema, value) {
  const errors = [];
  const resolve = (s) => {
    while (s && s.$ref) {
      const m = /^#\/\$defs\/(.+)$/.exec(s.$ref);
      if (!m || !schema.$defs?.[m[1]]) throw new Error(`unsupported $ref ${s.$ref}`);
      s = schema.$defs[m[1]];
    }
    return s;
  };
  const walk = (s, v, at, out) => {
    s = resolve(s);
    if (s.oneOf) {
      const ok = s.oneOf.filter((alt) => {
        const sub = [];
        walk(alt, v, at, sub);
        return sub.length === 0;
      });
      if (ok.length !== 1) out.push(`${at}: does not match exactly one allowed form`);
      return;
    }
    if (s.type && !typeOk(s.type, v)) {
      out.push(`${at}: must be ${s.type}, got ${typeOf(v)}`);
      return;
    }
    if (s.enum && !s.enum.includes(v)) out.push(`${at}: must be one of ${s.enum.join(', ')}`);
    if (typeof v === 'string') {
      if (s.pattern && !new RegExp(s.pattern, 'u').test(v)) out.push(`${at}: ${JSON.stringify(v)} does not match ${s.pattern}`);
      if (s.minLength != null && v.length < s.minLength) out.push(`${at}: shorter than ${s.minLength}`);
      if (s.maxLength != null && v.length > s.maxLength) out.push(`${at}: longer than ${s.maxLength}`);
    }
    if (typeof v === 'number') {
      if (s.minimum != null && v < s.minimum) out.push(`${at}: must be >= ${s.minimum}`);
      if (s.maximum != null && v > s.maximum) out.push(`${at}: must be <= ${s.maximum}`);
    }
    if (Array.isArray(v)) {
      if (s.uniqueItems) {
        const seen = new Set();
        for (const item of v) {
          const k = JSON.stringify(item);
          if (seen.has(k)) out.push(`${at}: duplicate item ${k}`);
          seen.add(k);
        }
      }
      if (s.items) v.forEach((item, i) => walk(s.items, item, `${at}[${i}]`, out));
    }
    if (typeOf(v) === 'object') {
      for (const r of s.required || []) if (!(r in v)) out.push(`${at}: missing required "${r}"`);
      for (const [k, sub] of Object.entries(v)) {
        if (s.properties && k in s.properties) walk(s.properties[k], sub, `${at}.${k}`, out);
        else if (s.additionalProperties === false) out.push(`${at}: unknown key "${k}"`);
        else if (s.additionalProperties && typeof s.additionalProperties === 'object') walk(s.additionalProperties, sub, `${at}.${k}`, out);
      }
    }
  };
  walk(schema, value, '$', errors);
  return errors;
}
