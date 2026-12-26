// Read-only source index shared by the CLI and the stdio developer server.
// A query selects an entry. It never becomes a filename, shell command or regex.
import fs from 'node:fs';
import path from 'node:path';
import { CliError, yaml } from './util.mjs';

const topics = {
  ...Object.fromEntries(('crud database directory permissions audit jobs events storage datasets notifications plugin-lifecycle'
    + ' routes-and-errors batch-and-idempotency config http-egress workspace extensions testing')
    .split(' ').map(id => [id, 'backend/' + id])),
  'frontend-list': 'frontend/list-page', 'frontend-detail': 'frontend/detail-page',
  'frontend-form': 'frontend/form-dialog', 'frontend-permissions': 'frontend/permissions',
  'frontend-routing': 'frontend/routing', 'frontend-data': 'frontend/data-fetching',
  'frontend-widgets': 'frontend/widgets', 'frontend-uploads': 'frontend/uploads',
  'frontend-theming': 'frontend/theming', 'frontend-bulk': 'frontend/bulk-actions',
  'frontend-testing': 'frontend/testing',
  i18n: 'frontend/i18n', architecture: 'ARCHITECTURE', rules: 'RULES', tasks: 'TASKS',
};
const examples = ['simple-crud', 'user-assignment', 'approval', 'reporting'];
const aliases = {
  notify: 'notifications', dataset: 'datasets', reporting: 'datasets',
  errors: 'routes-and-errors', idempotency: 'batch-and-idempotency', secrets: 'config', egress: 'http-egress',
};

export const tools = {
  context: ['webkit_context', 'Task guides. Comma-separated IDs, e.g. crud,directory,audit,notify,dataset.'],
  sdk: ['webkit_sdk_lookup', 'Public go/module type or function, e.g. DirectoryUsers or Write.'],
  ui: ['webkit_component_lookup', 'Exported webkit-ui component and props, e.g. ListPage or FormDialog.'],
  capabilities: ['webkit_capability_lookup', 'Core SQL object, dataset, logical capability, profile or bundle, e.g. users_search, core.jobs, reporting.audit.aggregate, internal@1, iam.directory.'],
  example: ['webkit_plugin_example', 'Plugin recipe, e.g. simple-crud, user-assignment, approval, reporting.'],
  api: ['webkit_api_lookup', 'OpenAPI operationId or route, e.g. getCurrentSession or GET /resources.'],
  architecture: ['webkit_architecture_lookup', 'Architecture overview or decision heading keyword, e.g. overview or SCIM.'],
};

function source(root) {
  const base = fs.realpathSync(root);
  function checked(file) {
    const name = path.resolve(base, file);
    if (!name.startsWith(base + path.sep) || fs.realpathSync(name) !== name)
      throw new CliError('Source must be a regular in-repository path without symlinks');
    return name;
  }
  return {
    read(file) {
      const name = checked(file);
      const stat = fs.statSync(name);
      if (!stat.isFile() || stat.size > 4 * 1024 * 1024) throw new CliError('Invalid source: ' + file);
      return fs.readFileSync(name, 'utf8');
    },
    names(dir, dirsOnly = false) {
      return fs.readdirSync(checked(dir), { withFileTypes: true })
        .filter(e => !dirsOnly || e.isDirectory()).map(e => e.name).sort();
    },
  };
}

function goEntries(src) {
  const entries = [];
  for (const file of src.names('go/module').filter(f => f.endsWith('.go') && !f.endsWith('_test.go'))) {
    const source = 'go/module/' + file;
    const lines = src.read(source).split('\n');
    for (const [i, line] of lines.entries()) {
      const m = /^(type|func) (?:\((?:\w+ )?\*?(\w+)(?:\[.*?\])?\) )?([A-Z]\w*)/.exec(line);
      if (!m || (m[2] && !/^[A-Z]/.test(m[2]))) continue;
      const name = m[2] ? m[2] + '.' + m[3] : m[3];
      let signature = line;
      if (m[1] === 'type' && /{\s*$/.test(line)) {
        for (let j = i + 1; j < lines.length; j++) {
          signature += '\n' + lines[j];
          if (lines[j] === '}') break;
        }
      } else if (m[1] === 'func') {
        for (let j = i + 1; !signature.includes('{') && j < lines.length && /^\s+\S/.test(lines[j]); j++)
          signature += '\n' + lines[j];
        signature = signature.split('{')[0].trimEnd();
      }
      entries.push({ name, source: source + ':' + (i + 1), text: signature });
    }
  }
  return entries;
}

async function components(src) {
  const ts = await import('typescript');
  const base = 'web/packages/webkit-ui/src/';
  const entries = [];
  for (const [, file] of src.read(base + 'index.ts').matchAll(/export \* from ['"]\.\/((?:components|templates)\/\w+)['"]/g)) {
    const source = base + file + '.tsx';
    const tree = ts.createSourceFile(source, src.read(source), ts.ScriptTarget.Latest);
    const types = new Map();
    for (const s of tree.statements)
      if (ts.isInterfaceDeclaration(s) || ts.isTypeAliasDeclaration(s)) types.set(s.name.text, s);
    for (const s of tree.statements) {
      if (!s.modifiers?.some(m => m.kind === ts.SyntaxKind.ExportKeyword)) continue;
      const decl = ts.isVariableStatement(s) ? s.declarationList.declarations[0] : s;
      if (!(ts.isFunctionDeclaration(decl) || ts.isVariableDeclaration(decl))) continue;
      const name = decl.name?.getText(tree);
      if (!name || !/^[A-Z]/.test(name)) continue;
      if (decl.initializer && (ts.isArrayLiteralExpression(decl.initializer) ||
          decl.initializer.expression?.getText(tree) === 'createContext')) continue;
      const props = types.get(name + 'Props');
      const inline = decl.parameters?.[0]?.type ?? decl.initializer?.parameters?.[0]?.type ??
        decl.initializer?.typeArguments?.[1];
      const text = (props ?? inline)?.getText(tree) ?? s.getText(tree).split('\n')[0];
      entries.push({ name, source: source + ':' + (tree.getLineAndCharacterOfPosition(s.getStart(tree)).line + 1), text });
    }
  }
  return entries;
}

function capabilities(src, parser) {
  const base = 'contracts/core-api/';
  const catalog = parser.parse(src.read(base + 'catalog.yaml'));
  const entries = catalog.objects.map(obj => ({ name: obj.id, source: base + 'catalog.yaml', text: JSON.stringify(obj) }));
  // DX2: the datasets (capabilities.datasets_read) and the logical capabilities of the catalog, not only the SQL objects
  for (const d of catalog.datasets ?? [])
    entries.push({ name: d.id, source: base + 'catalog.yaml', text: 'dataset ' + JSON.stringify(d) });
  for (const l of catalog.logical_capabilities ?? [])
    entries.push({ name: l.id, source: base + 'catalog.yaml', text: 'logical capability ' + JSON.stringify(l) });
  const source = base + 'profiles.yaml';
  const { profiles, unsupported } = parser.parse(src.read(source));
  const bundles = new Map();
  for (const p of profiles) {
    const name = p.id + '@' + p.version;
    entries.push({ name, source, text: JSON.stringify(p) });
    for (const bundle of p.bundles) {
      if (!bundles.has(bundle.id)) bundles.set(bundle.id, { ...bundle, profiles: [] });
      bundles.get(bundle.id).profiles.push(name);
    }
  }
  for (const [name, bundle] of bundles) entries.push({ name, source, text: JSON.stringify(bundle) });
  for (const [name, reason] of Object.entries(unsupported)) entries.push({ name, source, text: 'Unsupported bundle: ' + reason });
  return entries;
}

// The core OpenAPI document is expensive to parse repeatedly in a long-lived
// MCP session. Compare actual source text on every lookup, never just mtime.
let coreSpec;
function operations(src, parser) {
  const entries = [];
  const specs = ['api/core.openapi.yaml'];
  for (const id of src.names('plugins', true).filter(id => /^[a-z][a-z0-9_]*$/.test(id))) {
    const dir = 'plugins/' + id;
    if (src.names(dir).includes('api') && src.names(dir + '/api').includes(id + '.openapi.yaml'))
      specs.push(dir + '/api/' + id + '.openapi.yaml');
  }
  for (const source of specs) {
    const input = src.read(source);
    const core = source === 'api/core.openapi.yaml';
    const spec = core && input === coreSpec?.input ? coreSpec.spec : parser.parse(input);
    if (core) coreSpec = { input, spec };
    for (const [route, item] of Object.entries(spec.paths)) {
      for (const [verb, op] of Object.entries(item)) {
        if (!/^(get|post|patch|delete|put|head|options|trace)$/.test(verb)) continue;
        const method = verb.toUpperCase() + ' ' + route;
        entries.push({ name: op.operationId ?? method, source, method,
          text: JSON.stringify({ method, parameters: item.parameters, operation: op }) });
      }
    }
  }
  return entries;
}

function decisions(src) {
  const source = 'docs/DECISIONS.md';
  const entries = [{ name: 'overview', source: 'docs/ai/ARCHITECTURE.md' }];
  for (const section of src.read(source).split(/^## /m).slice(1)) {
    const [name, ...rest] = section.split('\n');
    entries.push({ name, source, text: rest.join('\n').trim() });
  }
  return entries;
}

function select(entries, query) {
  if (!query || query === 'list') return [{ name: 'list', text: entries.map(e => e.name).join('\n') }];
  const key = query.toLowerCase();
  const exact = entries.filter(e => [e.name, e.method].some(v => v?.toLowerCase() === key));
  if (exact.length) return exact;
  const matches = entries.filter(e => [e.name, e.method].some(v => v?.toLowerCase().includes(key)));
  if (!matches.length) throw new CliError('No match for "' + query + '". Use list to discover valid names.');
  if (matches.length === 1) return matches;
  return [{ name: 'matches', text: matches.map(e => e.name).join('\n') }];
}

export async function lookup(root, kind, query = '', maxChars = 6000, offset = 0) {
  if (!Object.hasOwn(tools, kind)) throw new CliError('Unknown lookup type');
  if (typeof query !== 'string' || query.length > 200 || /[\x00-\x1f]/.test(query))
    throw new CliError('Expected a single-line query of up to 200 characters');
  if (!Number.isInteger(maxChars) || maxChars < 256 || maxChars > 16000 ||
      !Number.isSafeInteger(offset) || offset < 0) throw new CliError('Expected --max-chars 256..16000 and nonnegative --offset');
  const src = source(root);
  let entries;
  switch (kind) {
    case 'context':
      entries = Object.entries(topics).map(([name, file]) => ({ name, source: 'docs/ai/' + file + '.md' }));
      if (query && query !== 'list') {
        const names = query.split(',').map(s => s.trim()).map(s => Object.hasOwn(aliases, s) ? aliases[s] : s);
        return page(src, [...new Set(names)].map(name => {
          const entry = entries.find(e => e.name === name);
          if (!entry) throw new CliError('Unknown topic. Use context list.');
          return entry;
        }), maxChars, offset);
      }
      break;
    case 'example': entries = examples.map(name => ({ name, source: 'docs/ai/examples/' + name + '.md' })); break;
    case 'architecture': entries = decisions(src); break;
    case 'sdk': entries = goEntries(src); break;
    case 'ui': entries = await components(src); break;
    case 'capabilities': entries = capabilities(src, yaml(root)); break;
    case 'api': entries = operations(src, yaml(root)); break;
  }
  return page(src, select(entries, query), maxChars, offset);
}

function page(src, entries, maxChars, offset) {
  const result = entries.map(e => (e.source ? '## ' + e.name + ' — ' + e.source + '\n' : '') +
    (e.text ?? src.read(e.source)).trim()).join('\n\n');
  if (offset > result.length) throw new CliError('Offset exceeds result length');
  let end = Math.min(offset + maxChars, result.length);
  if (end < result.length && /[\uD800-\uDBFF]/.test(result[end - 1])) end--;
  return { text: result.slice(offset, end), nextOffset: end < result.length ? end : null };
}

export function markdown({ text, nextOffset }) {
  return nextOffset === null ? text : text + '\n\n[truncated, next offset ' + nextOffset + ']';
}
