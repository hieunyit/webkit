#!/usr/bin/env node
// Plugin management and local developer lookups (docs/ai/DEVELOPER-MCP.md).
import { findRoot, CliError } from '../lib/util.mjs';
import { newPlugin } from '../lib/new.mjs';
import { sync, dbaSql } from '../lib/sync.mjs';
import { add } from '../lib/add.mjs';
import { check, STEPS } from '../lib/check.mjs';
import { lookup, markdown, tools } from '../lib/context.mjs';
import { loadFields } from '../lib/fields.mjs';

// Steps CI never lets a run leave out (plan v2 decision 4.2): they are the integrity and security gate. Locally any step may be skipped.
const SECURITY_STEPS = ['generated', 'sql', 'analyzer', 'go', 'eslint', 'audit', 'licenses'];
const isCI = (env) => ['CI', 'GITHUB_ACTIONS'].some((k) => env[k] && !['', '0', 'false'].includes(env[k].toLowerCase()));

const USAGE = `Usage: webkit-plugin <command> [options]

  context [topic|list] [--features crud,directory,audit,notify,dataset]
  sdk|ui|capabilities|api|example|architecture [list|describe <name>|<query>]
                                         read local source guides and contracts; --format markdown|json,
                                         --max-chars 256..16000 (default 6000), --offset N
  developer-mcp                          serve the same lookups over local MCP stdio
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
                                         --skip/--only is local only: in CI (CI / GITHUB_ACTIONS) security steps cannot be left out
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
    else if (a === '--features') o.features = val();
    else if (a === '--format') o.format = val();
    else if (a === '--max-chars') o.maxChars = Number(val());
    else if (a === '--offset') o.offset = Number(val());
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
  // An explicit developer checkout must win over a parent process' WEBKIT_ROOT.
  const developer = cmd === 'developer-mcp' || Object.hasOwn(tools, cmd);
  const root = o.root && developer ? o.root : findRoot(o.root);
  if (!Object.hasOwn(tools, cmd) && [o.features, o.format, o.maxChars, o.offset].some(v => v !== undefined))
    throw new CliError('Lookup options require a context or lookup command');
  switch (cmd) {
    case 'developer-mcp': {
      if (o._.length !== 1) throw new CliError('developer-mcp takes no positional arguments');
      const { serve } = await import('../lib/developer-mcp.mjs');
      await serve(root);
      break;
    }
    case 'context':
    case 'sdk':
    case 'ui':
    case 'capabilities':
    case 'api':
    case 'example':
    case 'architecture': {
      if (o.features !== undefined && (cmd !== 'context' || o._.length > 1 || !o.features.trim()))
        throw new CliError('Use context --features <ids> without a positional topic');
      if (o._.length > (arg === 'describe' ? 3 : 2) || (arg === 'describe' && !o._[2]))
        throw new CliError('Expected a single query or describe <name>');
      if (!['markdown', 'json'].includes(o.format ?? 'markdown')) throw new CliError('Expected --format markdown or json');
      const query = o.features ?? (arg === 'describe' ? o._[2] : arg);
      const result = await lookup(root, cmd, query, o.maxChars, o.offset).catch(err => {
        if (err.code === 'ENOENT') throw new CliError('Missing source in Webkit root: ' + err.path);
        throw err;
      });
      console.log(o.format === 'json' ? JSON.stringify(result) : markdown(result));
      break;
    }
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
      const refused = skip.filter((s) => SECURITY_STEPS.includes(s));
      if (refused.length && isCI(process.env)) {
        throw new CliError(`--skip/--only may not leave out ${refused.join(', ')} in CI (CI / GITHUB_ACTIONS is set): the security steps always run in full there`);
      }
      const results = check(root, { skip, goMode: o.go || 'docker', base: o.base, sbomOut: o.sbom });
      const skipped = STEPS.filter((s) => skip.includes(s));
      if (skipped.length) {
        console.log(`PARTIAL CHECK: skipped ${skipped.join(', ')}. This is not a full check and does not replace the CI run.`);
      }
      process.exit(results.every((r) => r.ok) ? 0 : 1);
      break;
    }
    default:
      throw new CliError(`unknown command "${cmd}"\n\n${USAGE}`);
  }
} catch (e) {
  if (e.code === 'ERR_MODULE_NOT_FOUND') {
    console.error('webkit-plugin: missing dependency. Run npm ci --prefix tools/webkit-plugin from the Webkit repository.');
    process.exit(1);
  }
  if (e instanceof CliError) {
    console.error(`webkit-plugin: ${e.message}`);
    process.exit(1);
  }
  throw e;
}
