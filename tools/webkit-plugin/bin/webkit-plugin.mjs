#!/usr/bin/env node
// webkit-plugin: new | sync | add | check (docs/guides/plugins.md, section CLI).
import { findRoot, CliError } from '../lib/util.mjs';
import { newPlugin } from '../lib/new.mjs';
import { sync, dbaSql } from '../lib/sync.mjs';
import { add } from '../lib/add.mjs';
import { check, STEPS } from '../lib/check.mjs';
import { loadFields } from '../lib/fields.mjs';

const USAGE = `Usage: webkit-plugin <command> [options]

  new <id> [--name <display name>] [--crud [--fields <json-file>]] [--isolation isolated|trusted] [--tier light|standard|heavy]
                                         create plugins/<id> (Go, OpenAPI, migration, frontend, i18n, test, README), then sync;
                                         trusted adds a CODEOWNERS rule for plugins/<id>/
                                         --fields: add up to 20 typed, localized fields to the CRUD example
  sync [--no-gen-api] [--dba-sql <file>] validate manifests, check webkit_compat + requires, regenerate
                                         cmd/server/plugins_gen.go, web/apps/*/src/plugins_gen.ts, workspaces,
                                         Tailwind globs, plugin API types, plugins.lock, plugins.capabilities.json;
                                         --dba-sql: also write the DBA script of plugins.provisioning: external
                                         (go run ./cmd/server migrate --plugin-sql <file>)
  add <git-url>@<tag|commit> [--path <subdir>] [--force]
                                         fetch a pinned plugin into plugins/<id>, record it in plugins.lock, sync
  check [--skip <step,...>] [--only <step,...>] [--go docker|local] [--base <git-ref>] [--sbom <file>]
                                         CI gate; steps: ${STEPS.join(', ')} (--skip deps: capability report without the Go module diff)
                                         plugin SQL: no DO/EXECUTE/$$, functions only LANGUAGE sql/plpgsql SECURITY INVOKER with a '...' body

Global: --root <dir> (default: nearest dir with go.mod + web/package.json)`;

function parse(argv) {
  const o = { _: [], skip: [], only: [] };
  for (let i = 0; i < argv.length; i++) {
    const a = argv[i];
    const val = () => {
      if (i + 1 >= argv.length) throw new CliError(`${a} needs a value`);
      return argv[++i];
    };
    if (a === '-h' || a === '--help') o.help = true;
    else if (a === '--root') o.root = val();
    else if (a === '--name') o.name = val();
    else if (a === '--crud') o.crud = true;
    else if (a === '--fields') o.fieldsFile = val();
    else if (a === '--isolation') o.isolation = val();
    else if (a === '--tier') o.tier = val();
    else if (a === '--dba-sql') o.dbaSql = val();
    else if (a === '--path') o.path = val();
    else if (a === '--force') o.force = true;
    else if (a === '--no-gen-api') o.noGenApi = true;
    else if (a === '--skip') o.skip.push(...val().split(','));
    else if (a === '--only') o.only.push(...val().split(','));
    else if (a === '--go') o.go = val();
    else if (a === '--base') o.base = val();
    else if (a === '--sbom') o.sbom = val();
    else if (a.startsWith('-')) throw new CliError(`unknown option ${a}`);
    else o._.push(a);
  }
  for (const s of [...o.skip, ...o.only]) if (!STEPS.includes(s) && s !== 'deps') throw new CliError(`unknown check step "${s}" (${STEPS.join(', ')})`);
  if (o.go && !['docker', 'local'].includes(o.go)) throw new CliError('--go must be docker or local');
  return o;
}

try {
  const o = parse(process.argv.slice(2));
  const [cmd, arg] = o._;
  if (o.help || !cmd) {
    console.log(USAGE);
    process.exit(cmd || o.help ? 0 : 2);
  }
  const root = o.root ? findRoot(o.root) : findRoot();
  switch (cmd) {
    case 'new': {
      if (!arg) throw new CliError('usage: webkit-plugin new <id>');
      if (o.fieldsFile && !o.crud) throw new CliError('--fields requires --crud');
      const fields = o.fieldsFile ? loadFields(o.fieldsFile) : [];
      const files = newPlugin(root, arg, { name: o.name, isolation: o.isolation, tier: o.tier, crud: o.crud, fields });
      console.log(`created plugins/${arg}:\n  ${files.join('\n  ')}`);
      sync(root, { genApi: !o.noGenApi });
      break;
    }
    case 'sync':
      sync(root, { genApi: !o.noGenApi });
      if (o.dbaSql) dbaSql(root, o.dbaSql, { goMode: o.go || 'docker' });
      break;
    case 'add':
      if (!arg) throw new CliError('usage: webkit-plugin add <git-url>@<tag|commit>');
      add(root, arg, { subdir: o.path || '', force: !!o.force, genApi: !o.noGenApi });
      break;
    case 'check': {
      const skip = o.only.length ? STEPS.filter((s) => !o.only.includes(s)) : o.skip;
      const results = check(root, { skip, goMode: o.go || 'docker', base: o.base, sbomOut: o.sbom });
      process.exit(results.every((r) => r.ok) ? 0 : 1);
      break;
    }
    default:
      throw new CliError(`unknown command "${cmd}"\n\n${USAGE}`);
  }
} catch (e) {
  if (e instanceof CliError) {
    console.error(`webkit-plugin: ${e.message}`);
    process.exit(1);
  }
  throw e;
}
