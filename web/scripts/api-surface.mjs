#!/usr/bin/env node
// ARC-04: snapshot of the public TypeScript surface of the four published packages, read from their built
// declarations (packages/*/dist, run `npm run build:libs` first). One declaration or member per line, so that
// tools/apisurface/classify.mjs (job api-breaking) can tell additions from removals and changes.
//
//   node scripts/api-surface.mjs           writes web/api-surface/<package>.api.txt
//   node scripts/api-surface.mjs --check   fails when a committed snapshot differs from dist
//
// Line kinds: `interface|type X`, `member X name: T` (of an interface or object type; a new required one is
// breaking), `function f(...)`, `params f#0` (an inline object parameter, its members follow), `const|class|enum`,
// `prop`/`classmember`/`enummember`, `reexport`, `generated`. `[exp] ` marks a JSDoc @experimental declaration.
// Declarations that are not exported but are reachable from an export are listed with a `~` before their name.
import { createHash } from 'node:crypto';
import { existsSync, mkdirSync, readFileSync, realpathSync, writeFileSync } from 'node:fs';
import { join, resolve, sep } from 'node:path';
import { fileURLToPath, pathToFileURL } from 'node:url';

import ts from 'typescript';

export const PACKAGES = ['webkit-core', 'webkit-ui', 'webkit-app', 'webkit-testkit'];
/** Types generated from api/core.openapi.yaml: gated by oasdiff and check:api, so only their names are recorded. */
const GENERATED = /\/api\/schema\.d\.ts$/;
const LONG = 240;
const HUGE = 1200;
/** Inferred generics whose arguments mirror implementation details (zod schemas, router trees). */
const OPAQUE = /(^|\.)(Zod\w+|RouterCore)$/;

const printer = ts.createPrinter({ removeComments: true });

const hash = (text) => createHash('sha256').update(text).digest('hex').slice(0, 12);

function print(node) {
  return printer
    .printNode(ts.EmitHint.Unspecified, node, node.getSourceFile())
    .replace(/\s+/g, ' ')
    .replace(/import\("\.[^"]*"\)/g, 'import(".")'); // moving a file is not an API change
}

const isExperimental = (node) => ts.getJSDocTags(node).some((t) => t.tagName.text === 'experimental');

const hidden = (member) =>
  (ts.getCombinedModifierFlags(member) & ts.ModifierFlags.Private) !== 0 ||
  (member.name !== undefined && ts.isPrivateIdentifier(member.name));

/** The snapshot of one package: the lines of its entry declaration file, sorted by owner. */
export function surfaceOf(program, packageDir, entry, siblings = []) {
  const checker = program.getTypeChecker();
  const own = `${realpathSync(packageDir).split(sep).join('/')}/`;
  const source = program.getSourceFile(realpathSync(entry));
  if (!source) throw new Error(`no declarations at ${entry}; run npm run build:libs`);

  const lines = new Map(); // line -> sort key
  const names = new Map(); // symbol -> name in the snapshot
  const queue = [];

  const resolveAlias = (s) => (s.flags & ts.SymbolFlags.Alias ? checker.getAliasedSymbol(s) : s);
  const fileOf = (d) => d.getSourceFile().fileName;
  const isOwn = (d) => fileOf(d).startsWith(own) && !fileOf(d).startsWith(`${own}node_modules/`);
  const moduleOf = (file) => {
    const sibling = siblings.find((s) => file.startsWith(s.dir));
    if (sibling) return sibling.name;
    const m = [...file.matchAll(/node_modules\/((?:@[^/]+\/)?[^/]+)/g)].at(-1);
    return m ? m[1].replace(/^@types\//, '') : 'typescript';
  };

  const add = (owner, rank, text, exp) => lines.set(`${exp ? '[exp] ' : ''}${text}`, [owner, rank, text]);

  /** Queues a local declaration that an exported one refers to, so that its shape is part of the surface. */
  function follow(symbol) {
    const target = resolveAlias(symbol);
    if (names.has(target) || target.flags & ts.SymbolFlags.TypeParameter) return;
    const decls = target.declarations ?? [];
    const followable = decls.filter(
      (d) =>
        isOwn(d) &&
        !GENERATED.test(fileOf(d)) &&
        (ts.isInterfaceDeclaration(d) ||
          ts.isTypeAliasDeclaration(d) ||
          ts.isClassDeclaration(d) ||
          ts.isEnumDeclaration(d) ||
          ts.isFunctionDeclaration(d) ||
          (ts.isVariableDeclaration(d) && ts.isSourceFile(d.parent.parent.parent))),
    );
    if (followable.length === 0) return;
    let name = `~${target.name}`;
    if ([...names.values()].includes(name)) name = `${name}@${fileOf(followable[0]).slice(own.length)}`;
    names.set(target, name);
    queue.push([name, target]);
  }

  function references(node) {
    const visit = (n) => {
      let name;
      if (ts.isTypeReferenceNode(n)) name = n.typeName;
      else if (ts.isExpressionWithTypeArguments(n)) name = n.expression;
      else if (ts.isTypeQueryNode(n)) name = n.exprName;
      else if (ts.isImportTypeNode(n)) name = n.qualifier;
      const symbol = name && checker.getSymbolAtLocation(name);
      if (symbol) follow(symbol);
      ts.forEachChild(n, visit);
    };
    visit(node);
  }

  /** Text of a type that is not split into member lines; long inferred types are shortened. */
  function typeText(node) {
    const full = print(node);
    if (full.length <= LONG) {
      references(node);
      return full;
    }
    // Only for the known opaque generics: anything else (props of a forwardRef, say) stays visible.
    if ((ts.isTypeReferenceNode(node) || ts.isImportTypeNode(node)) && node.typeArguments?.length) {
      const name = ts.isImportTypeNode(node) ? node.qualifier : node.typeName;
      if (name && OPAQUE.test(print(name))) return `${full.slice(0, full.indexOf('<'))}<…>`;
    }
    references(node);
    return full.length <= HUGE ? full : `${full.slice(0, LONG)}… #${hash(full)}`;
  }

  /** Splits object types into member lines of `owner`; anything else is returned as one text. */
  function shape(owner, node, kind, exp) {
    if (ts.isTypeLiteralNode(node)) {
      members(owner, node.members, kind, exp);
      return '{…}';
    }
    if (ts.isIntersectionTypeNode(node)) return node.types.map((t) => shape(owner, t, kind, exp)).join(' & ');
    if (ts.isParenthesizedTypeNode(node)) return shape(owner, node.type, kind, exp);
    return typeText(node);
  }

  function members(owner, list, kind, exp) {
    for (const m of list) {
      if (hidden(m)) continue;
      const experimental = exp || isExperimental(m);
      const isStatic = (ts.getCombinedModifierFlags(m) & ts.ModifierFlags.Static) !== 0;
      let text;
      // A nested object type (a `components` map, a namespace-like const) gets one line per inner member.
      if (ts.isPropertySignature(m) && m.type && ts.isTypeLiteralNode(m.type) && print(m.type).length > LONG) {
        const name = `${print(m.name)}${m.questionToken ? '?' : ''}`;
        members(`${owner}.${print(m.name)}`, m.type.members, kind, experimental);
        text = `${name}: {…}`;
      } else {
        references(m);
        text = print(m).replace(/;$/, '');
        if (text.length > LONG && ts.isPropertySignature(m) && m.type) {
          text = `${print(m.name)}${m.questionToken ? '?' : ''}: ${typeText(m.type)}`;
        }
        if (text.length > HUGE) text = `${text.slice(0, LONG)}… #${hash(text)}`;
      }
      add(owner, 1, `${isStatic ? 'static ' : ''}${kind} ${owner} ${text}`, experimental);
    }
  }

  const typeParameters = (d) => {
    if (!d.typeParameters?.length) return '';
    d.typeParameters.forEach(references);
    return `<${d.typeParameters.map(print).join(', ')}>`;
  };

  function signature(owner, d, exp) {
    const params = d.parameters.map((p, i) => {
      // The names of destructured bindings are not part of the API.
      const name = ts.isIdentifier(p.name) ? p.name.text : '_';
      let type = 'any';
      if (p.type) {
        const id = `${owner}#${i}`;
        const before = lines.size;
        type = shape(id, p.type, 'member', exp);
        if (lines.size !== before && type.includes('{…}')) add(id, 0, `params ${id}`, exp);
      }
      return `${p.dotDotDotToken ? '...' : ''}${name}${p.questionToken ? '?' : ''}: ${type}`;
    });
    // A long object return type (hooks) is split too, so that a new property reads as additive.
    let result = 'any';
    if (d.type) result = print(d.type).length > LONG ? shape(`${owner}#return`, d.type, 'prop', exp) : typeText(d.type);
    return `${typeParameters(d)}(${params.join(', ')}): ${result}`;
  }

  function describe(name, symbol) {
    const decls = symbol.declarations ?? [];
    for (const d of decls) {
      const exp = isExperimental(ts.isVariableDeclaration(d) ? d.parent.parent : d);
      if (GENERATED.test(fileOf(d))) {
        add(name, 0, `generated ${name}`, exp);
      } else if (ts.isInterfaceDeclaration(d)) {
        add(name, 0, `interface ${name}${typeParameters(d)}`, exp);
        for (const clause of d.heritageClauses ?? []) {
          for (const t of clause.types) add(name, 0.5, `extends ${name} ${typeText(t)}`, exp);
        }
        members(name, d.members, 'member', exp);
      } else if (ts.isTypeAliasDeclaration(d)) {
        const params = typeParameters(d);
        const body = shape(name, d.type, 'member', exp);
        add(name, 0, `type ${name}${params} = ${body}`, exp);
      } else if (ts.isFunctionDeclaration(d)) {
        add(name, 0, `function ${name}${signature(name, d, exp)}`, exp);
      } else if (ts.isVariableDeclaration(d)) {
        const body = d.type ? shape(name, d.type, 'prop', exp) : d.initializer ? print(d.initializer) : 'any';
        add(name, 0, `const ${name}: ${body}`, exp);
      } else if (ts.isClassDeclaration(d)) {
        const heritage = (d.heritageClauses ?? []).map((c) => {
          references(c);
          return ` ${print(c).trim()}`;
        });
        add(name, 0, `class ${name}${typeParameters(d)}${heritage.join('')}`, exp);
        members(name, d.members, 'classmember', exp);
      } else if (ts.isEnumDeclaration(d)) {
        add(name, 0, `enum ${name}`, exp);
        for (const m of d.members) add(name, 1, `enummember ${name} ${print(m)}`, exp || isExperimental(m));
      } else if (ts.isSourceFile(d) || ts.isModuleDeclaration(d)) {
        add(name, 0, `namespace ${name}`, exp);
        for (const s of checker.getExportsOfModule(symbol)) describeExport(`${name}.${s.name}`, s);
      } else {
        add(name, 0, `${ts.SyntaxKind[d.kind]} ${name}: ${print(d)}`, exp);
      }
    }
  }

  function describeExport(name, exported) {
    const target = resolveAlias(exported);
    const decls = target.declarations ?? [];
    if (decls.length === 0) return add(name, 0, `unresolved ${name}`, false);
    if (!decls.some(isOwn)) return add(name, 0, `reexport ${name} from "${moduleOf(fileOf(decls[0]))}"`, false);
    describe(name, target);
  }

  const module = checker.getSymbolAtLocation(source);
  if (!module) throw new Error(`${entry} is not a module`);
  const exported = checker.getExportsOfModule(module).sort((a, b) => (a.name < b.name ? -1 : 1));
  for (const s of exported) names.set(resolveAlias(s), s.name);
  for (const s of exported) describeExport(s.name, s);
  for (let i = 0; i < queue.length; i++) describe(...queue[i]);

  return [...lines]
    .sort(([a, [ao, ar, at]], [b, [bo, br, bt]]) => {
      for (const [x, y] of [[ao, bo], [ar, br], [at, bt], [a, b]]) if (x !== y) return x < y ? -1 : 1;
      return 0;
    })
    .map(([line]) => line);
}

export function createProgram(entries) {
  return ts.createProgram(entries, {
    target: ts.ScriptTarget.ES2022,
    module: ts.ModuleKind.ESNext,
    moduleResolution: ts.ModuleResolutionKind.Bundler,
    jsx: ts.JsxEmit.ReactJSX,
    lib: ['lib.es2022.d.ts', 'lib.dom.d.ts', 'lib.dom.iterable.d.ts'],
    types: [],
    strict: true,
    skipLibCheck: true,
    noEmit: true,
  });
}

/** Returns { <package dir name>: snapshot text } for the packages under `root`/packages. */
export function snapshots(root, packages = PACKAGES) {
  const infos = packages.map((pkg) => {
    const dir = join(root, 'packages', pkg);
    const manifest = JSON.parse(readFileSync(join(dir, 'package.json'), 'utf8'));
    const entry = join(dir, manifest.types);
    if (!existsSync(entry)) throw new Error(`${entry} is missing; run npm run build:libs`);
    return { pkg, dir, manifest, entry };
  });
  const program = createProgram(infos.map((i) => realpathSync(i.entry)));
  const siblings = infos.map((i) => ({ name: i.manifest.name, dir: `${realpathSync(i.dir).split(sep).join('/')}/` }));
  return Object.fromEntries(
    infos.map(({ pkg, dir, manifest, entry }) => {
      const paths = Object.keys(manifest.exports ?? {}).map((p) => `export-path "${p}"`);
      const header = `# Public surface of ${manifest.name}. Generated: npm run build:libs && npm run update:api-surface`;
      return [pkg, [header, ...paths.sort(), ...surfaceOf(program, dir, entry, siblings), ''].join('\n')];
    }),
  );
}

function main() {
  const root = resolve(fileURLToPath(new URL('..', import.meta.url)));
  const out = join(root, 'api-surface');
  const check = process.argv.includes('--check');
  mkdirSync(out, { recursive: true });
  let stale = 0;
  for (const [pkg, text] of Object.entries(snapshots(root))) {
    const file = join(out, `${pkg}.api.txt`);
    if (!check) {
      writeFileSync(file, text);
      console.log(`${pkg}: ${text.split('\n').length - 1} lines`);
      continue;
    }
    const committed = existsSync(file) ? readFileSync(file, 'utf8') : '';
    if (committed === text) continue;
    stale++;
    const [before, after] = [committed, text].map((t) => new Set(t.split('\n')));
    console.error(`api-surface/${pkg}.api.txt differs from the built declarations:`);
    for (const line of before) if (!after.has(line)) console.error(`  - ${line}`);
    for (const line of after) if (!before.has(line)) console.error(`  + ${line}`);
  }
  if (stale) {
    console.error('Run `npm run build:libs && npm run update:api-surface` in web/ and commit web/api-surface.');
    process.exitCode = 1;
  }
}

if (process.argv[1] && import.meta.url === pathToFileURL(process.argv[1]).href) main();
