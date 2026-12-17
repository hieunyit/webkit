// `webkit-plugin check`: the CI gate for plugins. Steps (each can be skipped with --skip <name>[,<name>]):
//   generated     manifests valid, generated files + plugins.lock + plugin API types in sync (no writes)
//   sql           static SQL check of every plugin .sql file (lintSql: forbidden constructs, core_api objects against
//                 contracts/core-api/catalog.yaml and the manifest, performance hints as warnings; PR-13)
//   analyzer      go/analysis forbidden imports/calls and bare go statements (tools/webkit-plugin/analyzer), via docker golang
//   go            go vet + gosec + govulncheck on plugin packages, via docker golang
//   eslint        plugin frontend rules (tools/webkit-plugin/eslint)
//   audit         npm audit of plugin workspaces (high+ fails)
//   licenses      npm + Go dependency licenses against license-allowlist.json
//   capabilities  capability diff against the base ref (report: permission change vs metadata only, each value
//                 flagged by its core_api catalog risk; plugins.capabilities.json is CODEOWNERS-owned),
//                 plus the third-party Go modules each plugin gained (P7; `--skip deps` leaves that part out)
//   sbom          CycloneDX SBOM of plugins and their dependencies (--sbom <file>)
import fs from 'node:fs';
import path from 'node:path';
import { spawnSync } from 'node:child_process';
import { loadValid } from './manifest.mjs';
import { generatedFiles, CAPS_FILE, nodeModulesLinkState, NODE_MODULES_LINK } from './gen.mjs';
import { expectedLock, renderLock, LOCK_FILE } from './lock.mjs';
import { genApi } from './sync.mjs';
import { slotProblems } from './frontend.mjs';
import { rel, TOOL_DIR, CliError, yaml } from './util.mjs';
import { explainChanges, formatChanges } from './capabilities.mjs';

export const STEPS = ['generated', 'sql', 'analyzer', 'go', 'eslint', 'audit', 'licenses', 'capabilities', 'sbom'];

export const GO_IMAGE = process.env.WEBKIT_GO_IMAGE || 'golang:1.26';
export const GOVULNCHECK = 'golang.org/x/vuln/cmd/govulncheck@v1.1.4';
export const GOSEC = 'github.com/securego/gosec/v2/cmd/gosec@v2.22.10';

// ---------------------------------------------------------------- generated

export function checkGenerated(root, { log = console, apiCheck = true } = {}) {
  const plugins = loadValid(root);
  const problems = [];
  for (const [file, content] of generatedFiles(root, plugins)) {
    if (!fs.existsSync(file) || fs.readFileSync(file, 'utf8') !== content) problems.push(`${rel(root, file)} is out of date`);
  }
  for (const p of plugins.filter((x) => x.hasFrontend)) problems.push(...slotProblems(p));
  if (!nodeModulesLinkState(root, plugins).ok) problems.push(`plugins/node_modules must be a symlink to ${NODE_MODULES_LINK} exactly when a plugin has a frontend`);
  const { lock, errors } = expectedLock(root, plugins);
  problems.push(...errors);
  const lockFile = path.join(root, LOCK_FILE);
  if (plugins.length || fs.existsSync(lockFile)) {
    if (!fs.existsSync(lockFile)) problems.push(`${LOCK_FILE} is missing`);
    else if (fs.readFileSync(lockFile, 'utf8') !== renderLock(lock)) problems.push(`${LOCK_FILE} does not match the plugin trees`);
  }
  const webLock = path.join(root, 'web', 'package-lock.json');
  if (fs.existsSync(webLock)) {
    const l = JSON.parse(fs.readFileSync(webLock, 'utf8'));
    for (const p of plugins.filter((x) => x.hasFrontend)) {
      if (!l.packages?.[`../plugins/${p.id}/frontend`]) problems.push(`web/package-lock.json lacks workspace ../plugins/${p.id}/frontend (npm install in web/)`);
    }
  }
  // R1: a trusted plugin runs on the core role: its tree must be CODEOWNERS-reviewed like core code.
  for (const p of plugins.filter((x) => isolationOf(x) === 'trusted')) {
    const open = pluginFiles(p.dir).map((f) => `plugins/${p.id}/${f}`).filter((f) => !codeownersCovers(root, f));
    if (open.length) {
      problems.push(`plugins/${p.id}: isolation: trusted needs a CODEOWNERS rule with owners covering every file of plugins/${p.id}/; not covered: ${open.slice(0, 5).join(', ')}${open.length > 5 ? ` and ${open.length - 5} more` : ''} (e.g. \`/plugins/${p.id}/ @owner\` in .github/CODEOWNERS)`);
    }
  }
  if (problems.length) throw new CliError(`${problems.join('\n')}\nrun \`make plugin-sync\` (webkit-plugin sync) and commit the result`);
  if (apiCheck && plugins.some((p) => p.manifest.openapi && p.hasFrontend)) genApi(root, { check: true, log });
  return plugins;
}

/** Every file of a plugin tree (relative, '/'-separated), without installed node_modules; plus probes for new files. */
function pluginFiles(dir) {
  const out = new Set(['any-new-file', 'plugin.yaml', 'backend/any-new-file', 'frontend/any-new-file']);
  const walk = (d, pre) => {
    for (const e of fs.readdirSync(d, { withFileTypes: true })) {
      if (e.name === 'node_modules') continue;
      if (e.isDirectory()) walk(path.join(d, e.name), `${pre}${e.name}/`);
      else out.add(pre + e.name);
    }
  };
  walk(dir, '');
  return [...out].sort();
}

/** CODEOWNERS files GitHub reads, in its order. */
const CODEOWNERS_FILES = ['.github/CODEOWNERS', 'CODEOWNERS', 'docs/CODEOWNERS'];

/** Converts a CODEOWNERS (gitignore-style) pattern to a RegExp over repo-relative paths. */
export function codeownersPattern(pat) {
  let p = pat;
  const anchored = p.startsWith('/') || p.slice(0, -1).includes('/');
  p = p.replace(/^\//, '');
  const dir = p.endsWith('/');
  if (dir) p = p.slice(0, -1);
  let re = '';
  for (let i = 0; i < p.length; i++) {
    const c = p[i];
    if (c === '*' && p[i + 1] === '*') {
      re += '.*';
      i++;
      if (p[i + 1] === '/') i++;
    } else if (c === '*') re += '[^/]*';
    else if (c === '?') re += '[^/]';
    else re += c.replace(/[.+^${}()|[\]\\]/g, '\\$&');
  }
  return new RegExp(`${anchored ? '^' : '(^|/)'}${re}(/.*)?$`);
}

/** Whether the last CODEOWNERS rule matching file has at least one owner (GitHub: the last match wins). */
export function codeownersCovers(root, file) {
  const f = CODEOWNERS_FILES.map((x) => path.join(root, x)).find((x) => fs.existsSync(x));
  if (!f) return false;
  let owners = null;
  for (const line of fs.readFileSync(f, 'utf8').split('\n')) {
    const t = line.replace(/(^|\s)#.*$/, '').trim();
    if (!t) continue;
    const [pat, ...who] = t.split(/\s+/);
    if (codeownersPattern(pat).test(file)) owners = who;
  }
  return !!owners?.length;
}

// ---------------------------------------------------------------- sql

// Rules run over the whole file after comments and data string literals are blanked, so a statement split over
// several lines (`SET\n ROLE`, `core\n.users`, `SECURITY\nDEFINER`) is caught; `\s` spans newlines. The reported line
// is the line where the match starts.
//
// P7 (PLUGIN-SECURITY-REVIEW C1): the old blanking also blanked code hidden in strings, so
// `DO $$ BEGIN EXECUTE 'GRANT ...' END $$` passed. Now:
//   - dynamic SQL is refused outright: DO blocks, EXECUTE (other than CREATE TRIGGER ... EXECUTE FUNCTION) and any
//     dollar-quoted text ($$ / $tag$) — the scanner cannot follow SQL built at run time;
//   - the body strings of CREATE FUNCTION / PROCEDURE are code: their content is scanned like the rest of the file;
//   - CREATE FUNCTION is allowed only in LANGUAGE sql/plpgsql, SECURITY INVOKER (the default) and with a '...' body.
//     Plugin migrations run as the plugin's own login role (core: Migrate), so such a function can never do more
//     than the plugin itself; SECURITY DEFINER, GRANT/REVOKE, ALTER DEFAULT PRIVILEGES, SET/RESET ROLE,
//     SET SESSION AUTHORIZATION and set_config stay refused (the core migration guard applies the same rules).
const SQL_RULES = [
  [/\bcore"?\s*\.\s*"?[a-z_]/gi, 'references schema core (use core_api views declared in capabilities.core_read)'],
  [/\b(re)?set\s+(session\s+|local\s+)?role\b/gi, 'SET/RESET ROLE'],
  [/\b(re)?set\s+(session\s+)?(session\s+)?authorization\b/gi, 'SET SESSION AUTHORIZATION'],
  [/\breset\s+all\b/gi, 'RESET ALL (resets the role and the session guards)'],
  [/\bsearch_path\b/gi, 'changes search_path'],
  [/\bset_config"?\s*\(/gi, 'set_config() changes session settings (role, search_path)'],
  [/\b(standard_conforming_strings|backslash_quote)\b/gi, 'changes how string literals are read (the checks would see other SQL than the server)'],
  [/\b(query_to_xml\w*|cursor_to_xml\w*|ts_stat|ts_rewrite)"?\s*\(/gi, 'runs SQL given as a string (dynamic SQL)'],
  [/\bsecurity\s+definer\b/gi, 'SECURITY DEFINER functions belong to the core'],
  [/\bcopy\b[^;]*\bprogram\b/gi, 'COPY ... PROGRAM'],
  [/\b(dblink\w*|pg_read_file|pg_read_binary_file|pg_ls_dir|pg_stat_file|pg_execute_server_program|pg_terminate_backend|pg_cancel_backend|pg_advisory\w*|pg_try_advisory\w*|pg_notify)\b/gi, 'server-side file/connection/lock/notify functions'],
  // PR-13: large-object functions only when called (`lo_import(`, `"lo_export" (`), like the migrate guard
  // (guard_plugin.go: name followed by "("); a column such as lo_limit / lo_price is not a function call.
  [/(?<![\w$])"?lo_\w+"?\s*\(/gi, 'server-side file/connection/lock/notify functions'],
  [/\balter\s+system\b/gi, 'ALTER SYSTEM'],
  [/\bcreate\s+(extension|role|user|schema|event\s+trigger|language)\b/gi, 'CREATE EXTENSION/ROLE/USER/SCHEMA/EVENT TRIGGER/LANGUAGE (the core migration job owns these)'],
  [/\b(grant|revoke)\b/gi, 'GRANT/REVOKE (the core migration job owns privileges)'],
  [/\balter\s+(role|user|default\s+privileges|schema)\b/gi, 'ALTER ROLE/USER/SCHEMA/DEFAULT PRIVILEGES'],
  [/\bpg_(authid|shadow|roles|hba_file_rules)\b/gi, 'reads role catalogs'],
  [/(?:^|;|>>|\b(?:begin|then|else|loop|as)\b)\s*do\b/gi, 'DO blocks (dynamic SQL) are not allowed in plugins'],
  [/\bexecute\b(?!\s+(function|procedure)\b)/gi, 'EXECUTE (dynamic SQL) is not allowed in plugins'],
  [/(?:^|;|>>|\b(?:begin|then|else|loop|as|do|also|instead)\b)[\s(]*(listen|notify|unlisten)\b/gi, 'LISTEN/NOTIFY (core channels belong to the core)'],
];

// Scanned with function bodies blanked (a ';' in the body would end the match before LANGUAGE), and only inside
// CREATE FUNCTION / PROCEDURE (a column may be called "language").
const SQL_DECL_RULES = [
  [/(?:^|;)\s*create\s+(?:or\s+replace\s+)?(?:function|procedure)\b[^;]*?\blanguage\s+(?!"?(?:sql|plpgsql)\b)"?\w+/gi, 'function LANGUAGE other than sql/plpgsql'],
];

const GOOSE_ALLOWED = new Set(['up', 'down', 'statementbegin', 'statementend', 'no transaction']);

/**
 * True for a goose annotation a plugin may not use; same rule as badGooseAnnotation in go/internal/migrations/guard_plugin.go.
 * ENVSUB ON replaces ${NAME} with the migrate job's environment (database URLs, HMAC keys). Goose drops every "--" of the
 * line and folds case by Unicode, so only an allow-list is safe. U+0085 is white space to Go but not to JavaScript.
 */
function badGooseAnnotation(line) {
  const trim = (t) => t.replace(/^[\s\u0085]+|[\s\u0085]+$/g, '');
  if (!trim(line).startsWith('--') || !line.includes('+goose')) return false;
  return !GOOSE_ALLOWED.has(trim(line.replaceAll('--', '').replace('+goose', '')).toLowerCase());
}

/**
 * Lexes SQL: comments are blanked, data string literals ('...', E'...') keep only their quotes, the body strings of
 * CREATE FUNCTION / PROCEDURE keep their content (it is code), dollar-quoted text keeps its content and is reported
 * (`dollar`: line numbers). Newlines are kept, so line numbers survive. Returns { text, dollar }.
 */
/** Decodes the backslash escapes of an E'...' literal body (Postgres string constants with C-style escapes), so a
 * keyword spelled with escapes (E'\\105XECUTE') is scanned as what the server runs. Decoded newlines become spaces
 * (line numbers stay stable). */
export function decodeEscapes(body) {
  return body
    .replace(/\\(?:([0-7]{1,3})|x([0-9a-fA-F]{1,2})|u([0-9a-fA-F]{4})|U([0-9a-fA-F]{8})|([bfnrt])|(.))/gs, (_, o, x, u, U, c, other) => {
      if (o) return String.fromCodePoint(parseInt(o, 8));
      if (x) return String.fromCodePoint(parseInt(x, 16));
      if (u || U) {
        const cp = parseInt(u || U, 16);
        return cp <= 0x10ffff ? String.fromCodePoint(cp) : '';
      }
      if (c) return ' ';
      return other;
    })
    .replace(/[\r\n\f\b\t]/g, ' ');
}

/** Decodes nested E'...' literals inside a function body (written with doubled quotes in the outer literal). */
function decodeNestedE(code) {
  return code.replace(/(^|[^\w$])[eE]'((?:[^'\\]|\\.|'')*)'/gs, (_, pre, body) => `${pre}'${decodeEscapes(body)}'`);
}

export function lexSql(s) {
  const keepNl = (m) => m.replace(/[^\n]/g, ' ');
  let out = '';
  let decl = ''; // out with function bodies blanked
  const put = (text, declText = text) => { out += text; decl += declText; };
  const dollar = [];
  const uamp = []; // lines of U&'...' / U&"..." (unicode escapes): refused outright in plugins
  let stmt = ''; // normalized head of the current statement (leading/repeated whitespace collapsed)
  const appendStmt = (ch) => {
    if (ch === ';') {
      stmt = '';
      return;
    }
    if (/\s/.test(ch)) {
      if (stmt.length > 0 && stmt[stmt.length - 1] !== ' ' && stmt.length < 200) stmt += ' ';
      return;
    }
    if (stmt.length < 200) stmt += ch;
  };
  const isBody = () => /^\s*create\s+(or\s+replace\s+)?(function|procedure)\b/i.test(stmt);
  const line = () => out.split('\n').length;
  // Postgres ends a `--` comment at \n or \r: SQL behind a lone \r is code.
  const lineEnd = (pos) => {
    while (pos < s.length && s[pos] !== '\n' && s[pos] !== '\r') pos++;
    return pos;
  };
  const wordBefore = (pos) => /[\w$\u0080-\uffff]/.test(s[pos - 1] || '');
  // Advance past a single quoted string starting at pos (pointing at the opening `'`); returns { body, end }.
  const readQuoted = (pos, esc) => {
    let j = pos + 1;
    while (j < s.length) {
      if (esc && s[j] === '\\') { j += 2; continue; }
      if (s[j] === "'" && s[j + 1] === "'") { j += 2; continue; }
      if (s[j] === "'") break;
      j++;
    }
    return { body: s.slice(pos + 1, j), end: j < s.length ? j + 1 : j };
  };
  // SQL standard / Postgres string literal continuation: `'a' <ws/comments containing \n> 'b'` is one literal `'ab'`.
  const skipContSep = (pos) => {
    let j = pos;
    let hasNl = false;
    let nls = '';
    while (j < s.length) {
      const ch = s[j];
      if (ch === '\n') { hasNl = true; nls += '\n'; j++; }
      else if (ch === '\r') { hasNl = true; j++; }
      else if (ch === ' ' || ch === '\t' || ch === '\v' || ch === '\f') j++;
      else if (ch === '-' && s[j + 1] === '-') {
        j = lineEnd(j);
      } else if (ch === '/' && s[j + 1] === '*') {
        let depth = 0;
        while (j < s.length) {
          if (s.startsWith('/*', j)) { depth++; j += 2; }
          else if (s.startsWith('*/', j)) { depth--; j += 2; if (!depth) break; }
          else { if (s[j] === '\n') { hasNl = true; nls += '\n'; } j++; }
        }
      } else break;
    }
    return hasNl && s[j] === "'" ? { next: j, nls } : null;
  };
  let i = 0;
  while (i < s.length) {
    const c = s[i];
    if (c === '-' && s[i + 1] === '-') {
      const end = lineEnd(i);
      put(keepNl(s.slice(i, end)));
      appendStmt(' ');
      i = end;
    } else if (c === '/' && s[i + 1] === '*') {
      let depth = 0;
      let j = i;
      while (j < s.length) {
        if (s.startsWith('/*', j)) { depth++; j += 2; } else if (s.startsWith('*/', j)) { depth--; j += 2; if (!depth) break; } else j++;
      }
      put(keepNl(s.slice(i, j)));
      appendStmt(' ');
      i = j;
    } else if ((c === 'u' || c === 'U') && s[i + 1] === '&' && (s[i + 2] === "'" || s[i + 2] === '"') && !wordBefore(i)) {
      uamp.push(line());
      put(c);
      i++;
    } else if (c === '"') {
      // A quoted identifier: a quote, ';' or comment mark inside it is part of the name, not syntax.
      let j = i + 1;
      while (j < s.length && !(s[j] === '"' && s[j + 1] !== '"')) j += s[j] === '"' ? 2 : 1;
      const name = s.slice(i, j + 1);
      put(name.replace(/[';]|--|\/\*|\*\//g, (m) => '_'.repeat(m.length)));
      appendStmt('"');
      i = j + 1;
    } else if (c === "'" || ((c === 'e' || c === 'E') && s[i + 1] === "'" && !wordBefore(i))) {
      const esc = c !== "'";
      let cur = readQuoted(i + (esc ? 1 : 0), esc);
      let rawBody = cur.body;
      let sepNls = '';
      let end = cur.end;
      for (;;) {
        const cont = skipContSep(end);
        if (!cont) break;
        sepNls += cont.nls;
        cur = readQuoted(cont.next, esc);
        rawBody += cur.body;
        end = cur.end;
      }
      if (isBody()) {
        let body = esc ? decodeEscapes(rawBody.replace(/\\'/g, "''")) : rawBody;
        body = decodeNestedE(body.replace(/''/g, "'"));
        if (/(^|[^\w$])[uU]&['"]/.test(body)) uamp.push(line());
        put(' ' + body + ' ' + sepNls, keepNl(' ' + body + ' ' + sepNls));
      } else {
        put(`''${keepNl(s.slice(i, end).slice(2))}`);
      }
      appendStmt(' ');
      stmt = stmt.length < 200 ? stmt + "''" : stmt;
      appendStmt(' ');
      i = end;
    } else if (c === '$' && /[A-Za-z_$\u0080-\uffff]/.test(s[i + 1] || '') && !wordBefore(i)) {
      const m = /^\$([A-Za-z_\u0080-\uffff][\w\u0080-\uffff]*)?\$/.exec(s.slice(i));
      if (!m) { put(c); appendStmt(c); i++; continue; }
      const tag = m[0];
      const end = s.indexOf(tag, i + tag.length);
      dollar.push(line());
      const stop = end < 0 ? s.length : end;
      const body = ' '.repeat(tag.length) + s.slice(i + tag.length, stop) + ' '.repeat(end < 0 ? 0 : tag.length);
      put(body, keepNl(body));
      i = end < 0 ? s.length : end + tag.length;
    } else {
      put(c);
      appendStmt(c);
      i++;
    }
  }
  return { text: out, decl, dollar, uamp };
}

/** Blanks comments and data string literals (function bodies and dollar-quoted text are kept: they are code). */
export function stripSql(s) {
  return lexSql(s).text;
}

/** The column definition (or table element) around index at: up to the next ',' / ';' / unmatched parenthesis. */
function columnDef(t, at) {
  let a = at, b = at;
  for (let depth = 0; a > 0; a--) {
    const c = t[a - 1];
    if (c === ')') depth++;
    else if (c === '(' && depth-- === 0) break;
    else if ((c === ',' && depth === 0) || c === ';') break;
  }
  for (let depth = 0; b < t.length; b++) {
    const c = t[b];
    if (c === '(') depth++;
    else if (c === ')' && depth-- === 0) break;
    else if ((c === ',' && depth === 0) || c === ';') break;
  }
  return t.slice(a, b);
}

/** Problems in one SQL source: [{line, why}]. ownSchema: sqlc prelude may declare the plugin's own schemas (<id>, <id>_api);
 * sqlcPrelude: it may also declare schema core_api (PR-13). */
export function scanSql(text, { ownSchema = '', sqlcPrelude = false } = {}) {
  const lexed = lexSql(text);
  let t = lexed.text;
  // R1 (plugin-contract §R.4): exactly REFERENCES core.users(id) / core.groups(id) ... ON DELETE CASCADE | SET NULL is
  // allowed (the database grants REFERENCES only for capabilities.core_references); blank the "core" of those.
  t = t.replace(/\breferences\s+"?core"?\s*\.\s*"?(?:users|groups)"?\s*\(\s*"?id"?\s*\)[^,;()]*?\bon\s+delete\s+(?:cascade|set\s+null)\b/gi,
    (m) => m.replace(/"?core"?(?=\s*\.)/i, (c) => ' '.repeat(c.length)));
  // R-H2: ON DELETE SET NULL on a column that refuses NULL would block the core's delete (group removal, SCIM). Same
  // column definition only ("core" is blanked above); the migrate job's guard and the catalog check cover table constraints and FK chains.
  const notNull = [];
  for (const m of t.matchAll(/\breferences\s+\.\s*"?(?:users|groups)"?\s*\(\s*"?id"?\s*\)/gi)) {
    const def = columnDef(t, m.index);
    if (/\bon\s+delete\s+set\s+null\b/i.test(def) && /\bnot\s+null\b|\bcheck\s*\(|\bprimary\s+key\b/i.test(def)) notNull.push(t.slice(0, m.index).split('\n').length);
  }
  if (ownSchema) {
    const re = new RegExp(`\\bcreate\\s+schema\\s+(if\\s+not\\s+exists\\s+)?"?${ownSchema}(?:_api)?"?\\s*(;|$)`, 'gi');
    t = t.replace(re, (m) => m.replace(/[^\n]/g, ' '));
  }
  // PR-13: a sqlc prelude (never run) may declare schema core_api, so it can declare the core_api views/functions a
  // query reads for sqlc's type checking. Only with sqlcPrelude (lintSql kind "prelude": backend/sqlc/); a migration
  // still may not, and the migrate guard refuses it if the prelude were ever embedded as a migration.
  if (sqlcPrelude) t = t.replace(/\bcreate\s+schema\s+(if\s+not\s+exists\s+)?"?core_api"?\s*(;|$)/gi, (m) => m.replace(/[^\n]/g, ' '));
  const out = lexed.dollar.map((line) => ({ line, why: 'dollar-quoted text ($$ / $tag$) is not allowed in plugins: use a \'...\' function body' }));
  text.split('\n').forEach((l, i) => {
    if (badGooseAnnotation(l)) out.push({ line: i + 1, why: 'goose annotation other than Up, Down, StatementBegin, StatementEnd and NO TRANSACTION (ENVSUB expands ${NAME} from the environment of the migrate job)' });
  });
  for (const line of lexed.uamp) out.push({ line, why: "U&'...' / U&\"...\" (unicode-escaped strings or identifiers) is not allowed in plugins" });
  for (const line of notNull) out.push({ line, why: 'ON DELETE SET NULL on a column with NOT NULL / CHECK / PRIMARY KEY would block a delete in the core: drop the constraint or use ON DELETE CASCADE' });
  for (const [re, why, src] of [...SQL_RULES, ...SQL_DECL_RULES.map((r) => [...r, lexed.decl])]) {
    for (const m of (src ?? t).matchAll(re)) {
      const at = m.index + (m[0].match(/^(?:[;>(]|\b(?:begin|then|else|loop|as|also|instead)\b|\bdo\b(?=\s+(?:also|instead|\(|listen|notify|unlisten))|\s)*/i)?.[0].length || 0);
      out.push({ line: (src ?? t).slice(0, at).split('\n').length, why });
    }
  }
  return out.sort((a, b) => a.line - b.line);
}

// ---------------------------------------------------------------- SQL policy (PR-13, plan v2 §6.1)
//
// lintSql adds to scanSql (the forbidden constructs, always errors) the rules that need to know which file it is and
// what the plugin declared, plus performance hints. Every rule has an id and a severity:
//   error   data protection: never suppressible (a trusted plugin still only gets warnings, R1);
//   warning performance/style hints: reported, never fail the step, suppressible per line with a reason.
// The core_api object names come from contracts/core-api/catalog.yaml (never a hand list).

/** Rule ids of lintSql with their severity. Only `warning` rules accept a `-- webkit:allow <rule> <reason>`. */
export const SQL_POLICY = {
  'sql/forbidden': 'error', // scanSql: core.*, SET ROLE, GRANT, dynamic SQL, SECURITY DEFINER, ...
  'core-api/in-migration': 'error',
  'core-api/unknown-object': 'error',
  'core-api/not-declared': 'error',
  'policy/suppression': 'error',
  'perf/users-name-scan': 'warning',
  'perf/offset-pagination': 'warning',
  'policy/unused-suppression': 'warning',
};

/** The core_api catalog as Map<id, {id, kind, capability}>: the project's contracts/core-api/catalog.yaml, else the one of
 * the webkit checkout this tool lives in; null when neither exists (the core_api rules are then skipped). */
export function coreApiCatalog(root) {
  const files = [root && path.join(root, 'contracts', 'core-api', 'catalog.yaml'), path.join(TOOL_DIR, '..', '..', 'contracts', 'core-api', 'catalog.yaml')];
  const f = files.find((x) => x && fs.existsSync(x));
  if (!f) return null;
  const doc = yaml(root).parse(fs.readFileSync(f, 'utf8'));
  return new Map((doc?.objects || []).map((o) => [String(o.id).toLowerCase(), { id: o.id, kind: o.kind, capability: o.capability }]));
}

/** Whether a plugin's capabilities give the catalog capability of obj ("core_read:<view>" or a capability key with a
 * non-empty value), the same rule as pluginiso.Provision / core.core_api_function_capability. */
export function grantsCoreApi(capabilities, obj) {
  const [key, sub] = String(obj?.capability || '').split(':');
  const v = capabilities?.[key];
  if (sub !== undefined) return Array.isArray(v) && v.includes(sub);
  if (Array.isArray(v)) return v.length > 0;
  if (v && typeof v === 'object') return Object.keys(v).length > 0;
  return v === true || (typeof v === 'string' && v !== '');
}

/** Directories (relative to the plugin, '/'-terminated) whose .sql files are sqlc queries: backend/queries/ and the
 * `queries:` paths of backend/sqlc.yaml. */
export function sqlQueryDirs(pluginDir) {
  const dirs = new Set(['backend/queries/']);
  const cfg = ['sqlc.yaml', 'sqlc.yml', 'sqlc.json'].map((n) => path.join(pluginDir, 'backend', n)).find((x) => fs.existsSync(x));
  if (cfg) {
    try {
      const doc = yaml().parse(fs.readFileSync(cfg, 'utf8'));
      const norm = (q) => path.posix.normalize(`backend/${String(q).replace(/\\/g, '/')}`).replace(/\/$/, '');
      for (const s of doc?.sql || []) {
        const schema = new Set([].concat(s?.schema || []).map(norm)); // a migrations dir named as queries stays a migration
        for (const q of [].concat(s?.queries || [])) {
          const r = norm(q);
          if (!r.startsWith('backend/') || r.includes('..') || schema.has(r)) continue;
          dirs.add(r.endsWith('.sql') ? r : `${r.replace(/\/$/, '')}/`);
        }
      }
    } catch {
      /* an unreadable sqlc config: the default directory only */
    }
  }
  return [...dirs];
}

/** The kind of a plugin .sql file (path relative to the plugin): prelude (backend/sqlc/, read by sqlc only), query, or
 * migration (everything else: Module.Migrations may embed it from any directory, T4). */
export function sqlFileKind(file, queryDirs = ['backend/queries/']) {
  if (file.startsWith('backend/sqlc/')) return 'prelude';
  if (queryDirs.some((d) => (d.endsWith('/') ? file.startsWith(d) : file === d))) return 'query';
  return 'migration';
}

const CORE_API_REF = /(?<![\w$])"?core_api"?\s*\.\s*"?([A-Za-z_][\w$]*)"?/gi;
// Views a name search / name sort should not scan: users_search / users_page serve them from the name index (PR-07).
const USER_NAME_VIEWS = /(?<![\w$])"?core_api"?\s*\.\s*"?(users_public|users_directory)"?(?:\s+(?:as\s+)?"?([A-Za-z_]\w*)"?)?/gi;
const NOT_ALIAS = new Set(['where', 'join', 'inner', 'left', 'right', 'full', 'cross', 'natural', 'on', 'using', 'order', 'group', 'having', 'limit', 'offset', 'fetch', 'for', 'union', 'except', 'intersect', 'window', 'returning', 'tablesample', 'lateral', 'as']);
const ALLOW_RE = /--\s*webkit:allow\s+([^\s]+)(?:\s+(.*?))?\s*$/i;

/** `-- webkit:allow <rule>[,<rule>] <reason>` comments of a source: [{line, rules, reason}]. */
export function parseAllows(text) {
  const out = [];
  text.split('\n').forEach((l, i) => {
    const m = ALLOW_RE.exec(l);
    if (m) out.push({ line: i + 1, rules: m[1].split(',').filter(Boolean), reason: (m[2] || '').trim() });
  });
  return out;
}

/** Applies per-line suppressions (same line or the line above) to warnings. Returns {errors, warnings, suppressed}:
 * an allow naming an error rule, an unknown rule or no reason is itself an error; an unused one is a warning. */
export function applyAllows(allows, { errors, warnings }, policy = SQL_POLICY) {
  const kept = [];
  const suppressed = [];
  const used = new Set();
  const bad = [];
  for (const a of allows) {
    for (const r of a.rules) {
      if (!(r in policy)) bad.push({ line: a.line, rule: 'policy/suppression', why: `webkit:allow ${r}: unknown rule (rules: ${Object.keys(policy).join(', ')})` });
      else if (policy[r] !== 'warning') bad.push({ line: a.line, rule: 'policy/suppression', why: `webkit:allow ${r}: an error rule cannot be suppressed (data-protection controls have no per-line exception; only warning rules do)` });
    }
    if (!a.reason) bad.push({ line: a.line, rule: 'policy/suppression', why: 'webkit:allow needs a reason after the rule id (`-- webkit:allow <rule> <why this is fine>`)' });
  }
  for (const w of warnings) {
    const a = allows.find((x) => x.reason && x.rules.includes(w.rule) && policy[w.rule] === 'warning' && (x.line === w.line || x.line === w.line - 1));
    if (a) {
      used.add(a);
      suppressed.push({ ...w, reason: a.reason });
    } else kept.push(w);
  }
  for (const a of allows) {
    if (!used.has(a) && a.reason && a.rules.every((r) => policy[r] === 'warning')) kept.push({ line: a.line, rule: 'policy/unused-suppression', why: `webkit:allow ${a.rules.join(',')} suppresses nothing on this line or the next: remove it` });
  }
  return { errors: [...errors, ...bad].sort((a, b) => a.line - b.line), warnings: kept.sort((a, b) => a.line - b.line), suppressed };
}

/** Statements of lexed SQL text with their start offset. */
function statements(t) {
  const out = [];
  let start = 0;
  for (let i = 0; i <= t.length; i++) {
    if (i === t.length || t[i] === ';') {
      out.push({ at: start, s: t.slice(start, i) });
      start = i + 1;
    }
  }
  return out;
}

/** Performance hints of one query statement: [{at (offset in s), rule, why}]. */
function queryHints(s) {
  const out = [];
  const quals = new Set();
  let reads = false;
  for (const m of s.matchAll(USER_NAME_VIEWS)) {
    reads = true;
    quals.add(m[1].toLowerCase());
    if (m[2] && !NOT_ALIAS.has(m[2].toLowerCase())) quals.add(m[2].toLowerCase());
  }
  if (reads) {
    const joins = /\bjoin\b/i.test(s);
    for (const m of s.matchAll(/(?<![\w$])"?name"?(?![\w$])(?!\s*\()/gi)) {
      const before = s.slice(Math.max(0, m.index - 80), m.index);
      const q = /"?([A-Za-z_]\w*)"?\s*\.\s*$/.exec(before);
      if (q ? !quals.has(q[1].toLowerCase()) : joins) continue;
      const after = s.slice(m.index + m[0].length);
      const search = /^\s*\)?\s*(?:not\s+)?(?:i?like\b|similar\s+to\b|!?~~\*?|!?~\*?)/i.test(after);
      const ob = [...s.slice(0, m.index).matchAll(/\border\s+by\b/gi)].pop();
      const sort = ob && !/\b(limit|offset|fetch|union|except|intersect|from|where|select)\b/i.test(s.slice(ob.index, m.index));
      if (search) out.push({ at: m.index, rule: 'perf/users-name-scan', why: 'LIKE/ILIKE/regex on the name of core_api.users_public/users_directory scans every user (through the security-barrier view the name index cannot serve it): call core_api.users_search(query, after_name, after_id, limit) or Deps.Directory.Users.Search' });
      else if (sort) out.push({ at: m.index, rule: 'perf/users-name-scan', why: 'ORDER BY name over core_api.users_public/users_directory sorts every user: page with core_api.users_page(after_name, after_id, limit) or Deps.Directory.Users.Page (keyset)' });
    }
  }
  for (const m of s.matchAll(/\boffset\s+(\$\d+|@\w+|sqlc\.n?arg\s*\(|:\w+|\d+)/gi)) {
    if (/^\d+$/.test(m[1]) && Number(m[1]) < 1000) continue;
    out.push({ at: m.index, rule: 'perf/offset-pagination', why: 'OFFSET pagination reads and discards every skipped row (cost grows with the page number): use keyset pagination (WHERE (sort, id) > ($after_sort, $after_id) ORDER BY sort, id LIMIT n; core_api: users_page, groups_page, group_members_page, user_groups_page)' });
  }
  return out;
}

/**
 * Policy findings of one plugin SQL source: {errors, warnings, suppressed}, each [{line, rule, why}] (+ reason).
 * kind: 'migration' | 'query' | 'prelude' (sqlFileKind); capabilities: the plugin's manifest capabilities (null: the
 * not-declared rule is skipped); catalog: coreApiCatalog() (null: the core_api object rules are skipped).
 */
export function lintSql(text, { kind = 'migration', ownSchema = '', capabilities = null, catalog = null } = {}) {
  const errors = scanSql(text, { ownSchema, sqlcPrelude: kind === 'prelude' }).map((f) => ({ ...f, rule: 'sql/forbidden' }));
  const warnings = [];
  const t = lexSql(text).text;
  const lineAt = (i) => t.slice(0, i).split('\n').length;
  if (kind !== 'prelude') {
    for (const m of t.matchAll(CORE_API_REF)) {
      const name = m[1].toLowerCase();
      const line = lineAt(m.index);
      if (kind === 'migration') {
        errors.push({ line, rule: 'core-api/in-migration', why: `core_api.${name} in a migration: a plugin migration may only touch the plugin's own schema (server migrate refuses it); read the core from backend/queries or Deps` });
        continue;
      }
      if (!catalog) continue;
      const obj = catalog.get(name);
      if (!obj) errors.push({ line, rule: 'core-api/unknown-object', why: `core_api.${name} is not in the core_api catalog (contracts/core-api/catalog.yaml)` });
      else if (capabilities && !grantsCoreApi(capabilities, obj)) {
        errors.push({ line, rule: 'core-api/not-declared', why: `core_api.${obj.id} needs capability ${obj.capability.replace(':', ': [')}${obj.capability.includes(':') ? ']' : ''} in plugin.yaml (the role has no privilege on it otherwise)` });
      }
    }
  }
  if (kind === 'query') {
    for (const { at, s } of statements(t)) for (const h of queryHints(s)) warnings.push({ line: lineAt(at + h.at), rule: h.rule, why: h.why });
  }
  const seen = new Set();
  const uniq = warnings.filter((w) => !seen.has(`${w.line}|${w.rule}`) && seen.add(`${w.line}|${w.rule}`));
  return applyAllows(parseAllows(text), { errors: errors.sort((a, b) => a.line - b.line), warnings: uniq });
}

/** Effective isolation of a loaded plugin (plugin-contract §R.2; default isolated). */
export const isolationOf = (p) => p.manifest?.isolation || 'isolated';

/**
 * The sql step: lintSql over every .sql file of each plugin. Errors fail the step (warnings for a trusted plugin, R1);
 * warnings and suppressions are printed; returns the step note ("" or "N warnings, M suppressed").
 */
export function checkSql(root, plugins, { log = console } = {}) {
  const problems = [];
  const catalog = coreApiCatalog(root);
  let warned = 0;
  let quiet = 0;
  for (const p of plugins) {
    // R1: a trusted plugin's migrations run as the migrate role like a core module's: the rules only warn.
    const sink = isolationOf(p) === 'trusted' ? { push: (m) => log.warn(`warning: ${m}`) } : problems;
    const queryDirs = sqlQueryDirs(p.dir);
    // T4: every .sql file of the plugin, wherever Module.Migrations embeds it from.
    for (const f of pluginFiles(p.dir).filter((n) => n.toLowerCase().endsWith('.sql'))) {
      const abs = path.join(p.dir, f);
      const kind = sqlFileKind(f, queryDirs);
      // backend/sqlc holds sqlc-only preludes (never run): declaring the plugin's own schema (and core_api) there is allowed.
      const r = lintSql(fs.readFileSync(abs, 'utf8'), { kind, ownSchema: kind === 'prelude' ? p.id : '', capabilities: p.manifest?.capabilities || {}, catalog });
      for (const { line, why, rule } of r.errors) sink.push(`${rel(root, abs)}:${line}: ${why}${rule === 'sql/forbidden' ? '' : ` [${rule}]`}`);
      for (const { line, why, rule } of r.warnings) log.warn(`warning: ${rel(root, abs)}:${line}: ${why} [${rule}]`);
      for (const { line, rule, reason } of r.suppressed) log.warn(`suppressed: ${rel(root, abs)}:${line}: [${rule}] ${reason}`);
      warned += r.warnings.length;
      quiet += r.suppressed.length;
    }
  }
  if (problems.length) throw new CliError(problems.join('\n'));
  const note = [catalog ? '' : 'core_api catalog not found: core_api object rules skipped', warned ? `${warned} warning(s)` : '', quiet ? `${quiet} suppressed` : ''].filter(Boolean);
  return note.join(', ');
}

// ---------------------------------------------------------------- Go (docker golang)

/** Runs a shell script in the Go toolchain: docker golang image by default, local `go` with --go local. */
/**
 * Read-only bind mounts a generated project (create-webkit-app) needs inside the container: the go.mod `replace`
 * directories outside the root (a local webkit checkout) at their own absolute path.
 */
export function goExtraMounts(root) {
  const out = [];
  const gomod = path.join(root, 'go.mod');
  if (!fs.existsSync(gomod)) return out;
  for (const m of fs.readFileSync(gomod, 'utf8').matchAll(/^\s*replace\s+\S+(?:\s+\S+)?\s+=>\s+(\S+)\s*$/gm)) {
    const dir = path.resolve(root, m[1]);
    if ((m[1].startsWith('.') || path.isAbsolute(m[1])) && fs.existsSync(dir) && !(dir + path.sep).startsWith(root + path.sep)) out.push(dir);
  }
  return [...new Set(out)];
}

/** Where the analyzer module is, as seen by the Go command (inside the repo for the webkit checkout itself). */
export function analyzerDir(root, goMode) {
  const dir = path.join(TOOL_DIR, 'analyzer');
  if (goMode === 'local') return dir;
  const relDir = path.relative(root, dir);
  return relDir.startsWith('..') || path.isAbsolute(relDir) ? '/webkit-plugin-analyzer' : relDir.split(path.sep).join('/');
}

export function runGo(root, script, { goMode = 'docker' } = {}) {
  const mounts = [];
  if (goMode !== 'local') {
    for (const d of goExtraMounts(root)) mounts.push('-v', `${d}:${d}:ro`);
    if (analyzerDir(root, goMode) === '/webkit-plugin-analyzer') mounts.push('-v', `${path.join(TOOL_DIR, 'analyzer')}:/webkit-plugin-analyzer:ro`);
  }
  const r =
    goMode === 'local'
      ? spawnSync('sh', ['-c', script], { cwd: root, encoding: 'utf8', env: { ...process.env, GOFLAGS: '-buildvcs=false' }, maxBuffer: 64 << 20 })
      : spawnSync(
          'docker',
          ['run', '--rm', '-v', `${root}:/src`, '-w', '/src', ...mounts, '-v', 'webkit-gomod:/go/pkg/mod', '-v', 'webkit-gocache:/root/.cache/go-build', '-e', 'GOFLAGS=-buildvcs=false', GO_IMAGE, 'sh', '-c', script],
          { encoding: 'utf8', maxBuffer: 64 << 20 },
        );
  if (r.error) throw new CliError(`cannot run ${goMode === 'local' ? 'sh' : 'docker'}: ${r.error.message}`);
  return r;
}

const goPkgs = (plugins) => plugins.map((p) => `./plugins/${p.id}/...`).join(' ');

/** Parses `webkit-plugin-lint -json` output into { errors, warnings, suppressed }. The severity is the diagnostic's
 * category (R1: "warning" for every finding of a trusted plugin and for the non-dangerous rules of an isolated one;
 * PR-13: "suppressed" for a warning hint silenced by a `//webkit:allow <rule> <reason>` comment, still reported). */
export function parseAnalyzerJSON(out) {
  const errors = [];
  const warnings = [];
  const suppressed = [];
  let data;
  try {
    data = JSON.parse(out.slice(out.indexOf('{')));
  } catch {
    throw new CliError(`analyzer output is not JSON:\n${out}`);
  }
  for (const [pkg, byAnalyzer] of Object.entries(data)) {
    for (const [name, diags] of Object.entries(byAnalyzer)) {
      if (!Array.isArray(diags)) {
        errors.push(`${pkg}: ${name}: ${diags?.error || JSON.stringify(diags)}`);
        continue;
      }
      for (const d of diags) {
        const sink = d.category === 'suppressed' ? suppressed : d.category === 'warning' || d.message.startsWith('[warning]') ? warnings : errors;
        sink.push(`${d.posn.replace(/^\/src\//, '')}: ${d.message}`);
      }
    }
  }
  // A package with tests is analyzed twice (plain + test variant): drop the duplicates.
  return { errors: [...new Set(errors)], warnings: [...new Set(warnings)], suppressed: [...new Set(suppressed)] };
}

/** The Go environment of the production build (deploy/Dockerfile): files outside it are never compiled into the server. */
export const PROD_GOENV = 'env CGO_ENABLED=0 GOOS=linux GOARCH=amd64';

/** -webkitplugin.deps value: "<id>=<mod>,<mod>;..." from each plugin's manifest `dependencies:`. */
export function analyzerDepsFlag(plugins) {
  return plugins
    .map((p) => `${p.id}=${(p.manifest?.dependencies || []).filter((d) => /^[A-Za-z0-9._~/-]+$/.test(d)).join(',')}`)
    .join(';');
}

/** -webkitplugin.isolation value: "<id>=<isolation>;..." (R1: severities per plugin). */
export function analyzerIsolationFlag(plugins) {
  return plugins.map((p) => `${p.id}=${isolationOf(p)}`).join(';');
}

export function checkAnalyzer(root, plugins, { goMode, log = console } = {}) {
  if (!plugins.length) return;
  const bin = goMode === 'local' ? '"${TMPDIR:-/tmp}/webkit-plugin-lint"' : '/tmp/webkit-plugin-lint';
  // P7 re-review: analyze the production build configuration (CGO_ENABLED=0 linux/amd64), and pass each plugin's
  // declared third-party modules (plugin.yaml dependencies) to the import allowlist.
  const deps = analyzerDepsFlag(plugins);
  const iso = analyzerIsolationFlag(plugins);
  const r = runGo(
    root,
    `set -e; (cd '${analyzerDir(root, goMode)}' && go build -o ${bin} ./cmd/webkit-plugin-lint); ${PROD_GOENV} ${bin} -json -webkitplugin.deps='${deps}' -webkitplugin.isolation='${iso}' -webkitplugingo.isolation='${iso}' ${goPkgs(plugins)}`,
    { goMode },
  );
  if (!r.stdout.includes('{')) throw new CliError(`analyzer failed:\n${r.stderr}${r.stdout}`);
  const { errors, warnings, suppressed } = parseAnalyzerJSON(r.stdout);
  for (const w of warnings) log.warn(`warning: ${w}`);
  for (const w of suppressed) log.warn(`suppressed: ${w}`);
  if (errors.length) throw new CliError(errors.join('\n'));
  return [warnings.length ? `${warnings.length} warning(s)` : '', suppressed.length ? `${suppressed.length} suppressed` : ''].filter(Boolean).join(', ');
}

export function checkGoTools(root, plugins, { goMode } = {}) {
  if (!plugins.length) return;
  const pk = goPkgs(plugins);
  const script = [
    'set -e',
    `echo '# go vet'; ${PROD_GOENV} go vet ${pk}`,
    `echo '# gosec'; go run ${GOSEC} -quiet -exclude=G104,G115,G304,G404 ${pk}`,
    `echo '# govulncheck'; CGO_ENABLED=0 go run ${GOVULNCHECK} ${pk}`,
  ].join('\n');
  const r = runGo(root, script, { goMode });
  if (r.status !== 0) throw new CliError(`${r.stdout}${r.stderr}`.trim());
}

// ---------------------------------------------------------------- eslint / npm audit

// File types the frontend may hold: source ESLint reads, plus data and assets that run no code.
const FRONTEND_EXT = new Set(['.ts', '.tsx', '.js', '.jsx', '.mjs', '.mts', '.cts', '.cjs', '.json', '.css', '.md', '.svg', '.png', '.jpg', '.jpeg', '.gif', '.webp', '.avif', '.ico', '.woff', '.woff2', '.gitkeep']);

/** T4: what ESLint cannot see. Returns [{file, why}] for the plugin's frontend directory. */
export function scanFrontend(dir) {
  const out = [];
  const walk = (d, pre) => {
    for (const e of fs.readdirSync(d, { withFileTypes: true })) {
      const f = pre + e.name;
      if (e.isSymbolicLink()) {
        if (e.name !== 'node_modules') out.push({ file: f, why: 'symbolic links are not allowed (the target is not checked)' });
        continue;
      }
      if (e.isDirectory()) {
        if (e.name === 'node_modules') continue; // npm's; imports reach it by package name only (boundaries)
        walk(path.join(d, e.name), `${f}/`);
        continue;
      }
      const ext = e.name === '.gitkeep' ? '.gitkeep' : path.extname(e.name).toLowerCase();
      if (!FRONTEND_EXT.has(ext)) out.push({ file: f, why: `file type "${ext || e.name}" is not checked by any rule` });
      if (ext === '.css') {
        const css = fs.readFileSync(path.join(d, e.name), 'utf8').replace(/\/\*[\s\S]*?\*\//g, ' ');
        if (/(?:url\(|@import)\s*(?:url\()?\s*["']?\s*(?:https?:|[\\/]{2})/i.test(css)) out.push({ file: f, why: 'CSS must not load from another origin' });
      }
    }
  };
  walk(dir, '');
  const pkg = path.join(dir, 'package.json');
  if (fs.existsSync(pkg)) {
    const { main, module, browser, exports, imports } = JSON.parse(fs.readFileSync(pkg, 'utf8'));
    const targets = [];
    const collect = (v) => (typeof v === 'string' ? targets.push(v) : v && typeof v === 'object' && Object.values(v).forEach(collect));
    [main, module, browser, exports, imports].forEach(collect);
    for (const t of targets) {
      if (/(^|\/)(\.\.|node_modules)(\/|$)/.test(t)) out.push({ file: 'package.json', why: `entry "${t}" points outside the checked sources` });
    }
  }
  return out;
}

export function checkEslint(root, plugins, { log = console } = {}) {
  const bad = [];
  for (const p of plugins.filter((x) => fs.existsSync(path.join(x.dir, 'frontend')))) {
    const lines = scanFrontend(path.join(p.dir, 'frontend')).map(({ file, why }) => `plugins/${p.id}/frontend/${file}: ${why}`);
    if (isolationOf(p) === 'trusted') lines.forEach((l) => log.warn(l));
    else bad.push(...lines);
  }
  if (bad.length) throw new CliError(bad.join('\n'));
  const fe = plugins.filter((p) => fs.existsSync(path.join(p.dir, 'frontend'))).map((p) => `plugins/${p.id}/frontend`);
  if (!fe.length) return;
  // The project's own eslint, else the one of the webkit checkout this tool lives in (a create-webkit-app project
  // does not install eslint; the config takes its parser from that checkout too).
  const bin = [path.join(root, 'web', 'node_modules', '.bin', 'eslint'), path.join(TOOL_DIR, '..', '..', 'web', 'node_modules', '.bin', 'eslint')].find((b) => fs.existsSync(b));
  if (!bin) throw new CliError('web/node_modules is not installed (npm ci in web/)');
  const cfg = path.join(TOOL_DIR, 'eslint', 'eslint.config.mjs');
  // R1: the config turns every rule into a warning for trusted plugins; errors (isolated) fail the step.
  const r = spawnSync(bin, ['-c', cfg, ...fe], { cwd: root, encoding: 'utf8' });
  if (r.status !== 0) throw new CliError(`${r.stdout}${r.stderr}`.trim());
  if (r.stdout.trim()) log.warn(r.stdout.trim());
}

export function checkAudit(root, plugins) {
  const ws = plugins.filter((p) => p.hasFrontend).map((p) => `--workspace=@webkit-plugin/${p.id}`);
  if (!ws.length) return;
  const r = spawnSync('npm', ['audit', '--package-lock-only', '--audit-level=high', ...ws], { cwd: path.join(root, 'web'), encoding: 'utf8' });
  if (r.status !== 0) throw new CliError(`${r.stdout}${r.stderr}`.trim());
}

// ---------------------------------------------------------------- dependency inventory (licenses + SBOM)

/** npm packages reachable from the plugin workspaces' dependencies (peer deps are the app's, already approved). */
export function npmInventory(root, plugins) {
  const lockFile = path.join(root, 'web', 'package-lock.json');
  if (!fs.existsSync(lockFile)) return [];
  const pkgs = JSON.parse(fs.readFileSync(lockFile, 'utf8')).packages || {};
  const out = new Map();
  const resolve = (from, name) => {
    let base = from;
    for (;;) {
      const loc = base ? `${base}/node_modules/${name}` : `node_modules/${name}`;
      if (pkgs[loc]) return loc;
      if (!base) return null;
      const i = base.lastIndexOf('/node_modules/');
      base = i >= 0 ? base.slice(0, i) : '';
    }
  };
  const walk = (loc, plugin) => {
    const e = pkgs[loc];
    for (const name of Object.keys({ ...e.dependencies, ...e.optionalDependencies })) {
      const dep = resolve(loc, name);
      if (!dep) continue;
      const pe = pkgs[dep];
      const key = `${name}@${pe.version}`;
      if (out.has(key)) {
        out.get(key).plugins.add(plugin);
        continue;
      }
      out.set(key, { name, version: pe.version, license: pe.license || '', plugins: new Set([plugin]), dev: !!pe.dev });
      walk(dep, plugin);
    }
  };
  for (const p of plugins) {
    const loc = `../plugins/${p.id}/frontend`;
    if (pkgs[loc]) walk(loc, p.id);
  }
  return [...out.values()].sort((a, b) => (a.name + a.version < b.name + b.version ? -1 : 1));
}

const LICENSE_TEXT = [
  [/Apache License,?\s+Version 2\.0/i, 'Apache-2.0'],
  [/Mozilla Public License,?\s+(v\.|Version)\s*2\.0/i, 'MPL-2.0'],
  [/Permission is hereby granted, free of charge/i, 'MIT'],
  [/Permission to use, copy, modify, and(\/or)? distribute this software for any/i, 'ISC'],
  [/Redistribution and use in source and binary forms[\s\S]*Neither the name/i, 'BSD-3-Clause'],
  [/Redistribution and use in source and binary forms/i, 'BSD-2-Clause'],
  [/This is free and unencumbered software released into the public domain/i, 'Unlicense'],
  [/CC0 1\.0 Universal/i, 'CC0-1.0'],
];

export const classifyLicenseText = (text) => LICENSE_TEXT.find(([re]) => re.test(text))?.[1] || '';

/** Go modules (not the main module) used by plugin packages, with their license, via `go list -deps`. */
export function goInventory(root, plugins, { goMode } = {}) {
  if (!plugins.length) return [];
  const script = `go list -deps -f '{{with .Module}}{{if not .Main}}{{.Path}}@{{.Version}}|{{.Dir}}{{end}}{{end}}' ${goPkgs(plugins)} | sort -u | while IFS='|' read -r mod dir; do
  [ -n "$mod" ] || continue
  echo "==MOD $mod"
  f=$(ls "$dir" 2>/dev/null | grep -i -E '^(licen[cs]e|copying)' | head -n 1)
  [ -n "$f" ] && head -c 4000 "$dir/$f"
  echo
done`;
  const r = runGo(root, script, { goMode });
  if (r.status !== 0) throw new CliError(`go list failed:\n${r.stderr}`);
  return r.stdout
    .split('==MOD ')
    .slice(1)
    .map((chunk) => {
      const nl = chunk.indexOf('\n');
      const [p, version] = chunk.slice(0, nl).trim().split('@');
      return { name: p, version, license: classifyLicenseText(chunk.slice(nl + 1)) };
    });
}

export function loadAllowlist() {
  return JSON.parse(fs.readFileSync(path.join(TOOL_DIR, 'license-allowlist.json'), 'utf8'));
}

/** SPDX expression check: OR needs one allowed side, AND needs all. */
export function licenseAllowed(expr, allow) {
  const e = String(expr || '').trim().replace(/^\((.*)\)$/, '$1');
  if (!e) return false;
  if (/\s+OR\s+/i.test(e)) return e.split(/\s+OR\s+/i).some((x) => licenseAllowed(x, allow));
  if (/\s+AND\s+/i.test(e)) return e.split(/\s+AND\s+/i).every((x) => licenseAllowed(x, allow));
  return allow.licenses.includes(e);
}

export function checkLicenses(npm, go) {
  const allow = loadAllowlist();
  const bad = [];
  for (const d of npm) {
    if (allow.exceptions?.[`npm:${d.name}`]) continue;
    if (!licenseAllowed(d.license, allow)) bad.push(`npm ${d.name}@${d.version}: license "${d.license || 'unknown'}" not in allowlist (plugins: ${[...d.plugins].join(', ')})`);
  }
  for (const d of go) {
    if (allow.exceptions?.[`go:${d.name}`]) continue;
    if (!licenseAllowed(d.license, allow)) bad.push(`go ${d.name}@${d.version}: license "${d.license || 'unknown'}" not in allowlist`);
  }
  if (bad.length) throw new CliError(`${bad.join('\n')}\n(tools/webkit-plugin/license-allowlist.json)`);
}

// ---------------------------------------------------------------- capabilities diff

const flat = (entry) => {
  const out = new Set();
  if (!entry) return out;
  const add = (k, v) => {
    if (v === undefined || v === null) return;
    if (Array.isArray(v)) v.forEach((x) => out.add(`${k}: ${typeof x === 'string' ? x : JSON.stringify(x)}`));
    else if (typeof v === 'object') {
      for (const [sk, sv] of Object.entries(v)) add(`${k}.${sk}`, sv);
    } else out.add(`${k}: ${JSON.stringify(v)}`);
  };
  for (const [k, v] of Object.entries(entry.capabilities || {})) {
    if (Array.isArray(v)) v.forEach((x) => out.add(`${k}: ${typeof x === 'string' ? x : JSON.stringify(x)}`));
    else out.add(`${k}: ${JSON.stringify(v)}`);
  }
  for (const [k, v] of Object.entries(entry)) {
    if (k === 'capabilities' || k === 'version') continue;
    add(k, v);
  }
  return out;
};

/** Diff of two plugins.capabilities.json documents: [{id, change: added|removed|changed, added[], removed[]}]. */
export function diffCapabilities(base, head) {
  const b = base?.plugins || {};
  const h = head?.plugins || {};
  const out = [];
  for (const id of [...new Set([...Object.keys(b), ...Object.keys(h)])].sort()) {
    const bs = flat(b[id]);
    const hs = flat(h[id]);
    const added = [...hs].filter((x) => !bs.has(x)).sort();
    const removed = [...bs].filter((x) => !hs.has(x)).sort();
    if (!b[id]) out.push({ id, change: 'added', added, removed });
    else if (!h[id]) out.push({ id, change: 'removed', added, removed });
    else if (added.length || removed.length) out.push({ id, change: 'changed', added, removed });
  }
  return out;
}

export function capabilityReport(root, baseRef) {
  const headFile = path.join(root, CAPS_FILE);
  const head = fs.existsSync(headFile) ? JSON.parse(fs.readFileSync(headFile, 'utf8')) : { plugins: {} };
  const r = spawnSync('git', ['show', `${baseRef}:${CAPS_FILE}`], { cwd: root, encoding: 'utf8' });
  const base = r.status === 0 ? JSON.parse(r.stdout) : { plugins: {} };
  const diff = diffCapabilities(base, head);
  // PR-06: per plugin, permission change (new approval hash) or metadata only, each value flagged by catalog risk
  const changes = explainChanges(base, head);
  const lines = [`### Plugin capability changes vs ${baseRef}`, ''];
  if (!changes.length) lines.push('No capability changes.');
  lines.push(...formatChanges(changes, { markdown: true }));
  if (changes.some((c) => c.change !== 'metadata' && c.change !== 'removed')) {
    lines.push('', `\`${CAPS_FILE}\` changed: CODEOWNERS review required; admins re-approve in the Plugins page after deploy.`);
  }
  return { diff, changes, markdown: lines.join('\n') + '\n' };
}

// ---------------------------------------------------------------- third-party Go dependencies (P7, review M5)

/** Third-party Go modules (path@version, not std, not the framework, not the main module) of each plugin. */
export function goDepsByPlugin(root, plugins, { goMode } = {}) {
  if (!plugins.length) return {};
  const script = plugins
    .map((p) => `echo "==P ${p.id}"; go list -deps -f '{{with .Module}}{{if not .Main}}{{.Path}}@{{.Version}}{{end}}{{end}}' ./plugins/${p.id}/... | sort -u`)
    .join('\n');
  const r = runGo(root, `set -e\n${script}`, { goMode });
  if (r.status !== 0) throw new CliError(`go list failed:\n${r.stderr}`);
  return parseDepsByPlugin(r.stdout);
}

export function parseDepsByPlugin(out) {
  const deps = {};
  let cur = '';
  for (const raw of out.split('\n')) {
    const l = raw.trim();
    if (l.startsWith('==P ')) {
      cur = l.slice(4);
      deps[cur] = [];
    } else if (cur && l && !l.startsWith('github.com/hieunyit/webkit')) deps[cur].push(l);
  }
  for (const id of Object.keys(deps)) deps[id] = [...new Set(deps[id])].sort();
  return deps;
}

/** path@version of every module recorded in the go.sum files of a ref (root and plugins/<id>/go.sum). */
export function baseSums(root, ref, ids) {
  const out = new Set();
  for (const f of ['go.sum', ...ids.map((id) => `plugins/${id}/go.sum`)]) {
    const r = spawnSync('git', ['show', `${ref}:${f}`], { cwd: root, encoding: 'utf8' });
    if (r.status !== 0) continue;
    for (const l of r.stdout.split('\n')) {
      const [mod, ver] = l.trim().split(/\s+/);
      if (mod && ver) out.add(`${mod}@${ver.replace(/\/go\.mod$/, '')}`);
    }
  }
  return out;
}

/** Per-plugin dependency diff: [{id, added[], removed[]}] (only plugins with a change). */
export function diffDeps(base, head) {
  const out = [];
  for (const id of [...new Set([...Object.keys(base || {}), ...Object.keys(head || {})])].sort()) {
    const b = new Set(base?.[id] || []);
    const h = new Set(head?.[id] || []);
    const added = [...h].filter((x) => !b.has(x)).sort();
    const removed = [...b].filter((x) => !h.has(x)).sort();
    if (added.length || removed.length) out.push({ id, added, removed });
  }
  return out;
}

/** Markdown section of the capability report: Go modules a plugin uses that the base ref never had in go.sum. */
export function depsReport(root, plugins, baseRef, { goMode } = {}) {
  const head = goDepsByPlugin(root, plugins, { goMode });
  const known = baseSums(root, baseRef, plugins.map((p) => p.id));
  const base = Object.fromEntries(Object.entries(head).map(([id, ds]) => [id, ds.filter((d) => known.has(d))]));
  const diff = diffDeps(base, head);
  const lines = ['', `### New third-party Go modules of plugins vs ${baseRef}`, ''];
  if (!diff.length) lines.push('No new Go modules.');
  for (const d of diff) {
    lines.push(`- **${d.id}**`);
    for (const a of d.added) lines.push(`  - \`+ ${a}\``);
  }
  if (diff.length) lines.push('', 'A new dependency runs inside the server process with the plugin: CODEOWNERS review of go.mod/go.sum required.');
  return { diff, markdown: lines.join('\n') + '\n' };
}

// ---------------------------------------------------------------- SBOM

export function sbom(root, plugins, npm, go) {
  const lock = JSON.parse(fs.existsSync(path.join(root, LOCK_FILE)) ? fs.readFileSync(path.join(root, LOCK_FILE), 'utf8') : '{"plugins":{}}');
  const epoch = process.env.SOURCE_DATE_EPOCH ? new Date(Number(process.env.SOURCE_DATE_EPOCH) * 1000) : new Date();
  const lic = (l) => (l ? [{ expression: l }] : undefined);
  const components = [
    ...plugins.map((p) => {
      const l = lock.plugins[p.id] || {};
      return {
        type: 'library',
        'bom-ref': `plugin:${p.id}`,
        name: p.id,
        version: p.manifest.version,
        purl: `pkg:generic/webkit-plugin/${p.id}@${p.manifest.version}`,
        hashes: l.tree_sha256 ? [{ alg: 'SHA-256', content: l.tree_sha256.replace(/^sha256:/, '') }] : undefined,
        externalReferences: l.source && l.source !== 'local' ? [{ type: 'vcs', url: l.source, comment: `${l.ref} ${l.commit}` }] : undefined,
        properties: [{ name: 'webkit:source', value: l.source || 'local' }, ...(l.commit ? [{ name: 'webkit:commit', value: l.commit }] : [])],
      };
    }),
    ...npm.map((d) => ({ type: 'library', 'bom-ref': `npm:${d.name}@${d.version}`, name: d.name, version: d.version, purl: `pkg:npm/${d.name.replace('@', '%40')}@${d.version}`, licenses: lic(d.license) })),
    ...go.map((d) => ({ type: 'library', 'bom-ref': `go:${d.name}@${d.version}`, name: d.name, version: d.version, purl: `pkg:golang/${d.name}@${d.version}`, licenses: lic(d.license) })),
  ];
  return JSON.stringify({ bomFormat: 'CycloneDX', specVersion: '1.5', version: 1, metadata: { timestamp: epoch.toISOString(), tools: [{ name: 'webkit-plugin' }], component: { type: 'application', name: 'webkit-plugins' } }, components }, null, 2) + '\n';
}

// ---------------------------------------------------------------- driver

export function check(root, { skip = [], goMode = 'docker', base = '', sbomOut = '', log = console } = {}) {
  const results = [];
  let plugins = [];
  let npm = null;
  let go = null;
  const inventory = () => {
    npm ??= npmInventory(root, plugins);
    go ??= goInventory(root, plugins, { goMode });
  };
  const steps = {
    generated: () => {
      plugins = checkGenerated(root, { log });
    },
    sql: () => checkSql(root, plugins, { log }),
    analyzer: () => checkAnalyzer(root, plugins, { goMode, log }),
    go: () => checkGoTools(root, plugins, { goMode }),
    eslint: () => checkEslint(root, plugins, { log }),
    audit: () => checkAudit(root, plugins),
    licenses: () => {
      inventory();
      checkLicenses(npm, go);
    },
    capabilities: () => {
      const ref = base || (process.env.GITHUB_BASE_REF ? `origin/${process.env.GITHUB_BASE_REF}` : '');
      if (!ref) return 'skipped (no --base / GITHUB_BASE_REF)';
      const { markdown } = capabilityReport(root, ref);
      const deps = skip.includes('deps') ? { markdown: '' } : depsReport(root, plugins, ref, { goMode });
      log.log(markdown + deps.markdown);
      if (process.env.GITHUB_STEP_SUMMARY) fs.appendFileSync(process.env.GITHUB_STEP_SUMMARY, markdown + deps.markdown);
      return '';
    },
    sbom: () => {
      inventory();
      const out = path.resolve(root, sbomOut || 'dist/plugins.sbom.cdx.json');
      fs.mkdirSync(path.dirname(out), { recursive: true });
      fs.writeFileSync(out, sbom(root, plugins, npm, go));
      return `wrote ${rel(root, out)}`;
    },
  };
  for (const name of STEPS) {
    if (skip.includes(name)) {
      if (name === 'generated') {
        plugins = loadValid(root);
        generatedFiles(root, plugins); // sets hasFrontend
      }
      results.push({ name, ok: true, note: 'skipped' });
      continue;
    }
    if (name !== 'generated' && results[0] && !results[0].ok) {
      results.push({ name, ok: false, note: 'not run (manifests invalid)' });
      continue;
    }
    try {
      const note = steps[name]() || '';
      results.push({ name, ok: true, note });
    } catch (e) {
      if (!(e instanceof CliError)) throw e;
      results.push({ name, ok: false, note: e.message });
    }
  }
  for (const r of results) log.log(`${r.ok ? 'ok  ' : 'FAIL'} ${r.name}${r.note ? `: ${r.note.split('\n').join('\n       ')}` : ''}`);
  return results;
}
