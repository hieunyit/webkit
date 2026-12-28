// Standard problem codes of the CLI (plan v2 §7.3): every problem the developer has to act on has a code, a message
// (what is wrong), a hint (the command to run or the line to change) and, when there is one, the guide that explains
// it. The codes are stable: docs and support answers may quote them. Add new codes at the end of an area.
import { CliError } from './util.mjs';

const PLUGINS = 'docs/en/guides/plugins.md';
const PROFILES = 'docs/en/guides/plugin-profiles.md';
const DIRECTORY = 'docs/en/guides/core-api/directory.md';
const ISOLATION = 'docs/en/guides/plugin-isolation.md';

/** code -> { title, docs }. */
export const PROBLEMS = {
  'WEBKIT-CLI-001': { title: 'unknown plugin', docs: PLUGINS },
  'WEBKIT-CLI-002': { title: 'which plugin?', docs: PLUGINS },
  'WEBKIT-CLI-003': { title: 'invalid option value', docs: PLUGINS },
  'WEBKIT-ENV-001': { title: 'Node.js too old', docs: PLUGINS },
  'WEBKIT-ENV-002': { title: 'web dependencies not installed', docs: PLUGINS },
  'WEBKIT-ENV-003': { title: 'no Go toolchain', docs: PLUGINS },
  'WEBKIT-ENV-004': { title: 'git unavailable', docs: PLUGINS },
  'WEBKIT-ENV-005': { title: 'go.mod lacks plugin dependencies', docs: PLUGINS },
  'WEBKIT-MANIFEST-001': { title: 'invalid manifest', docs: PLUGINS },
  'WEBKIT-MANIFEST-002': { title: 'manifest cannot be edited safely', docs: PLUGINS },
  'WEBKIT-GEN-001': { title: 'generated file out of date', docs: PLUGINS },
  'WEBKIT-LOCK-001': { title: 'plugins.lock out of date', docs: PLUGINS },
  'WEBKIT-CAP-001': { title: 'unknown capability', docs: PROFILES },
  'WEBKIT-CAP-002': { title: 'not a bundle', docs: PROFILES },
  'WEBKIT-CAP-003': { title: 'bundle needs a profile', docs: PROFILES },
  'WEBKIT-CAP-004': { title: 'bundle not in the profile', docs: PROFILES },
  'WEBKIT-CAP-005': { title: 'profile on a non-isolated plugin', docs: PROFILES },
  'WEBKIT-PERM-001': { title: 'core_api object used without its capability', docs: ISOLATION },
  'WEBKIT-PERM-002': { title: 'SDK call without its capability', docs: DIRECTORY },
  'WEBKIT-SDK-002': { title: 'Directory SDK without Available()', docs: DIRECTORY },
  'WEBKIT-SQL-001': { title: 'plugin SQL refused', docs: PLUGINS },
  'WEBKIT-APPROVAL-001': { title: 'capabilities differ from the approved snapshot', docs: PROFILES },
};

/** A CliError with a registered code (docs default to the code's guide). */
export function problem(code, message, { hint = '', docs } = {}) {
  if (!PROBLEMS[code]) throw new Error(`unregistered problem code ${code}`);
  return new CliError(message, { code, hint, docs: docs ?? PROBLEMS[code].docs });
}

/** Lines of a coded error, the format of every command: "error CODE: message", then hint and docs indented. */
export function formatProblem({ severity = 'error', code = '', message, hint = '', docs = '' }, indent = '') {
  const lines = [`${indent}${severity}${code ? ` ${code}` : ''}: ${message.split('\n').join(`\n${indent}  `)}`];
  if (hint) lines.push(`${indent}  hint: ${hint.split('\n').join(`\n${indent}        `)}`);
  if (docs) lines.push(`${indent}  docs: ${docs}`);
  return lines;
}

/**
 * Sectioned report of doctor / preflight: ok lines and problems (error | warning | info), printed in order. errors
 * fail the command; warnings and info never do.
 */
export class Report {
  constructor() {
    this.items = [];
  }

  section(title) {
    this.items.push({ kind: 'section', title });
  }

  ok(message) {
    this.items.push({ kind: 'ok', message });
  }

  skip(message) {
    this.items.push({ kind: 'skip', message });
  }

  add(severity, code, message, opts = {}) {
    if (code && !PROBLEMS[code]) throw new Error(`unregistered problem code ${code}`);
    this.items.push({ kind: 'problem', severity, code, message, hint: opts.hint || '', docs: opts.docs ?? (code ? PROBLEMS[code].docs : '') });
  }

  error(code, message, opts) {
    this.add('error', code, message, opts);
  }

  warn(code, message, opts) {
    this.add('warning', code, message, opts);
  }

  info(code, message, opts) {
    this.add('info', code, message, opts);
  }

  count(severity) {
    return this.items.filter((i) => i.kind === 'problem' && i.severity === severity).length;
  }

  get failed() {
    return this.count('error') > 0;
  }

  lines() {
    const out = [];
    for (const i of this.items) {
      if (i.kind === 'section') out.push('', i.title);
      else if (i.kind === 'ok') out.push(`  ok    ${i.message}`);
      else if (i.kind === 'skip') out.push(`  skip  ${i.message}`);
      else {
        const label = { error: 'FAIL  ', warning: 'warn  ', info: 'info  ' }[i.severity];
        const [first, ...rest] = formatProblem(i, '');
        out.push(`  ${label}${first.replace(/^\S+ ?/, '')}`, ...rest.map((l) => `        ${l}`));
      }
    }
    return out;
  }
}
