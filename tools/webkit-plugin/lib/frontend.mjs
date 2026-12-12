// Frontend metadata of a plugin, read statically from its entry (frontend/index.ts, `frontend.entry`):
// the slots it contributes. `sync` passes them to the server (App.PluginFrontendSlots in cmd/server/plugins_gen.go,
// checked against capabilities.slots at startup) and `check` compares them with the manifest in CI.
//
// Slot names: the keys of `slots: { ... }` in defineModule, plus `context.switcher` for `contextSwitcher` and
// `search.result` for `search` (the manifest names of those two built-in contribution points).
import fs from 'node:fs';
import path from 'node:path';

/** Removes comments and string/template contents (keeps the quotes) so brace matching is not fooled. */
function blank(src) {
  let out = '';
  for (let i = 0; i < src.length; ) {
    const c = src[i];
    const n = src[i + 1];
    if (c === '/' && n === '/') {
      while (i < src.length && src[i] !== '\n') i++;
      continue;
    }
    if (c === '/' && n === '*') {
      const e = src.indexOf('*/', i + 2);
      const end = e < 0 ? src.length : e + 2;
      out += src.slice(i, end).replace(/[^\n]/g, ' ');
      i = end;
      continue;
    }
    if (c === "'" || c === '"' || c === '`') {
      let j = i + 1;
      while (j < src.length && src[j] !== c) j += src[j] === '\\' ? 2 : 1;
      // keep a quoted key readable: 'home.widgets' stays, other strings become blanks of the same length
      const body = src.slice(i + 1, j);
      out += c + (/^[\w.:-]+$/.test(body) ? body : body.replace(/[^\n]/g, ' ')) + c;
      i = j + 1;
      continue;
    }
    out += c;
    i++;
  }
  return out;
}

/** Top-level keys of the object literal starting at src[open] === '{'; `spread` is true for `...x` entries. */
function objectKeys(src, open) {
  const keys = [];
  let spread = false;
  let depth = 0;
  let expectKey = true;
  for (let i = open; i < src.length; i++) {
    const c = src[i];
    if (c === '{' || c === '[' || c === '(') {
      depth++;
      if (depth === 1) expectKey = true;
      continue;
    }
    if (c === '}' || c === ']' || c === ')') {
      depth--;
      if (depth === 0) return { keys, spread, end: i };
      continue;
    }
    if (depth !== 1) continue;
    if (c === ',') {
      expectKey = true;
      continue;
    }
    if (!expectKey || /\s/.test(c)) continue;
    const rest = src.slice(i);
    if (rest.startsWith('...')) {
      spread = true;
      expectKey = false;
      continue;
    }
    const m = /^(?:(['"])([\w.:-]+)\1|([A-Za-z_$][\w$]*)|\[)/.exec(rest);
    expectKey = false;
    if (m && m[0] !== '[') keys.push(m[2] ?? m[3]);
    else if (m) spread = true; // computed key: not statically known
  }
  return { keys, spread, end: src.length };
}

/**
 * Slots contributed by the plugin frontend: { slots: string[] (sorted), problems: string[] }, or null when the
 * plugin has no frontend entry.
 */
export function frontendSlots(pluginDir, manifest) {
  const entry = path.join(pluginDir, manifest?.frontend?.entry || 'frontend/index.ts');
  if (!fs.existsSync(entry)) return null;
  const src = blank(fs.readFileSync(entry, 'utf8'));
  const problems = [];
  const def = /\bdefineModule\s*\(\s*\{/.exec(src);
  if (!def) return { slots: [], problems: [`${path.basename(entry)}: no defineModule({ ... }) object literal found`] };
  const top = objectKeys(src, def.index + def[0].length - 1);
  const slots = new Set();
  if (top.spread) problems.push(`${path.basename(entry)}: defineModule({ ...spread }) hides contributions from the static check; write the object literally`);
  if (top.keys.includes('contextSwitcher')) slots.add('context.switcher');
  if (top.keys.includes('search')) slots.add('search.result');
  if (top.keys.includes('slots')) {
    const body = src.slice(def.index + def[0].length - 1, top.end);
    const m = /(?:^|[,{\s])slots\s*:\s*/.exec(body);
    const at = m ? m.index + m[0].length : -1;
    if (at < 0 || body[at] !== '{') {
      problems.push(`${path.basename(entry)}: \`slots\` must be an object literal so its slot names can be checked against capabilities.slots`);
    } else {
      const s = objectKeys(body, at);
      if (s.spread) problems.push(`${path.basename(entry)}: \`slots\` uses a spread or computed key; list each slot literally`);
      s.keys.forEach((k) => slots.add(k));
    }
  }
  return { slots: [...slots].sort(), problems };
}

/** Problems of one plugin: frontend slots outside capabilities.slots, or not statically readable. */
export function slotProblems(p) {
  const fe = frontendSlots(p.dir, p.manifest);
  if (!fe) return [];
  const declared = new Set(p.manifest.capabilities?.slots || []);
  const out = fe.problems.map((x) => `plugins/${p.id}/${x}`);
  for (const s of fe.slots) {
    if (!declared.has(s)) out.push(`plugins/${p.id}: frontend contributes slot "${s}" which is not in capabilities.slots (the server fails the plugin at startup)`);
  }
  return out;
}
