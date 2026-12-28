#!/usr/bin/env node
// webkit-plugin: new | sync | add | check | capabilities | explain | doctor | preflight | dev (docs/en/guides/plugins.md, section CLI).
// Plugin management and local developer lookups (docs/ai/DEVELOPER-MCP.md).
import { findRoot, missingGoDeps, CliError } from '../lib/util.mjs';
import { loadPlugins } from '../lib/manifest.mjs';
import { newPlugin } from '../lib/new.mjs';
import { sync, dbaSql } from '../lib/sync.mjs';
import { add } from '../lib/add.mjs';
import { check, STEPS } from '../lib/check.mjs';
import { lookup, markdown, tools } from '../lib/context.mjs';
import { loadFields } from '../lib/fields.mjs';
import { listLines, describeLines } from '../lib/discover.mjs';
import { loadCapabilityCatalog } from '../lib/profiles.mjs';
import { addCapability } from '../lib/add-capability.mjs';
import { explainLines } from '../lib/explain.mjs';
import { doctor } from '../lib/doctor.mjs';
import { preflight, formatPreflight } from '../lib/preflight.mjs';
import { dev } from '../lib/dev.mjs';
import { resolvePluginId } from '../lib/target.mjs';
import { formatProblem } from '../lib/problems.mjs';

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
      [--profile standard|internal|<id>@<version>]
                                         create plugins/<id> (Go, OpenAPI, migration, frontend, i18n, test, README), then sync;
                                         trusted adds a CODEOWNERS rule for plugins/<id>/
                                         --fields: add up to 20 typed, localized fields to the CRUD example
                                         --profile: pinned capability profile (isolated only); with --crud the sample
                                         shows record owners through the Directory SDK (use: [iam.directory])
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

  capabilities list [--json]             profiles, bundles, core_read views, core_api functions: risk, personal data, status
  capabilities describe <name>           a bundle, view, function, capability or profile: what it expands to, risk,
                                         personal data, the SQL objects and SDK calls behind it, how to add it
  add capability <name>... [--plugin <id>] [--profile <ref>]
                                         declare a bundle (capabilities.use), core_read view, notify, or <field>:<value>
                                         (jobs:<id>.<job>, audit_actions:..., ...) in plugin.yaml (comments kept), validate,
                                         sync, print the capability diff and whether it needs re-approval (never approves)
  explain [<plugin>] [--base <git-ref>]  effective capabilities, approval hash, re-approval needed vs the reviewed
                                         snapshot at --base (default HEAD)
  doctor [<plugin>] [--base <git-ref>]   environment, manifest, generated files, lock, approval, SQL, capabilities the
                                         code uses but does not declare; coded problems with hints; exit 1 on errors
  preflight [<plugin>] [--fast] [--go docker|local] [--base <git-ref>]
                                         local CI-equivalent gate for one plugin: doctor, API types, analyzer, go vet/test/
                                         build, gosec/govulncheck, ESLint, npm audit, licenses, capability diff; steps
                                         without their tool are reported as skipped (WEBKIT_TEST_DB: DB tests on Postgres)
                                         --fast: doctor, API types, ESLint and capability diff for interactive use
  dev [<plugin>] [--once]                sync + doctor, then re-run both on every change of the plugin's sources
                                         (never approves capabilities, never skips a check)

<plugin> defaults to the plugin directory the command runs in (plugins/<id>/...); --plugin <id> for add capability.
Errors with a code (WEBKIT-<AREA>-<NNN>) print a hint and the guide that explains them.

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
    else if (a === '--fast') o.fast = true;
    else if (a === '--go') o.go = val();
    else if (a === '--base') o.base = val();
    else if (a === '--sbom') o.sbom = val();
    else if (a === '--profile') o.profile = val();
    else if (a === '--plugin') o.plugin = val();
    else if (a === '--once') o.once = true;
    else if (a === '--json') o.json = true;
    else if (a.startsWith('-')) throw new CliError(`unknown option ${a}`);
    else o._.push(a);
  }
  for (const s of [...o.skip, ...o.only]) if (!STEPS.includes(s) && s !== 'deps') throw new CliError(`unknown check step "${s}" (${STEPS.join(', ')})`);
  if (o.go && !['docker', 'local'].includes(o.go)) throw new CliError('--go must be docker or local');
  return o;
}

/** After sync / add: the plugins may declare Go modules the project does not require yet. */
function tidyHint(root) {
  const missing = [...new Set(loadPlugins(root).flatMap((p) => missingGoDeps(root, p.manifest?.dependencies)))];
  if (missing.length) console.log(`next: go mod tidy (go.mod does not require ${missing.join(', ')})`);
}

try {
  const o = parse(process.argv.slice(2));
  const [cmd, arg] = o._;
  if (o.fast && cmd !== 'preflight') throw new CliError('--fast requires preflight');
  if (o.help || !cmd) {
    console.log(USAGE);
    process.exit(cmd || o.help ? 0 : 2);
  }
  // An explicit developer checkout must win over a parent process' WEBKIT_ROOT.
  const developer = cmd === 'developer-mcp' || Object.hasOwn(tools, cmd);
  const root = o.root && developer ? o.root : findRoot(o.root);
  if (!Object.hasOwn(tools, cmd) && [o.features, o.format, o.maxChars, o.offset].some(v => v !== undefined))
    throw new CliError('Lookup options require a context or lookup command');
  async function runLookup() {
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
  }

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
    case 'api':
    case 'example':
    case 'architecture': {
      await runLookup();
      break;
    }
    case 'new': {
      if (!arg) throw new CliError('usage: webkit-plugin new <id>');
      if (o.fieldsFile && !o.crud) throw new CliError('--fields requires --crud');
      const fields = o.fieldsFile ? loadFields(o.fieldsFile) : [];
      const files = newPlugin(root, arg, { name: o.name, isolation: o.isolation, tier: o.tier, crud: o.crud, fields, profile: o.profile });
      console.log(`created plugins/${arg}:\n  ${files.join('\n  ')}`);
      try {
        sync(root, { genApi: !o.noGenApi });
      } catch (err) {
        console.error(`webkit-plugin: plugins/${arg} was created but sync failed; fix the error below, then run \`webkit-plugin sync\` (not \`new\` again)`);
        throw err;
      }
      console.log(`next: go mod tidy (adds the plugin's Go dependencies to go.mod); (cd web && npm install --no-audit --no-fund) to add the plugin to web/package-lock.json, or doctor reports WEBKIT-GEN-001; webkit-plugin doctor ${arg}; webkit-plugin add capability <bundle> --plugin ${arg}; webkit-plugin preflight ${arg}; after deploying, enable the plugin in System › Plugins (default_enabled: false)`);
      break;
    }
    case 'capabilities': {
      // list / describe: the capability catalog (PR-11); a free query or lookup options: the local context lookup.
      if ([o.format, o.maxChars, o.offset].some((v) => v !== undefined) || (arg && arg !== 'list' && arg !== 'describe')) {
        await runLookup();
        break;
      }
      const cat = loadCapabilityCatalog();
      if (arg === 'list' || !arg) {
        console.log(o.json ? JSON.stringify(cat, null, 2) : listLines(cat).join('\n'));
      } else if (arg === 'describe') {
        if (!o._[2]) throw new CliError('usage: webkit-plugin capabilities describe <bundle|view|function|capability|profile>');
        console.log(describeLines(o._[2], cat).join('\n'));
      } else throw new CliError(`usage: webkit-plugin capabilities list | describe <name> (got "${arg}")`);
      break;
    }
    case 'explain':
      console.log(explainLines(root, resolvePluginId(root, arg), { base: o.base || 'HEAD' }).join('\n'));
      break;
    case 'doctor': {
      const id = resolvePluginId(root, arg);
      const r = doctor(root, id, { base: o.base || 'HEAD' });
      console.log([`webkit-plugin doctor ${id}`, ...r.lines(), '', `doctor: ${r.count('error')} error(s), ${r.count('warning')} warning(s)`].join('\n'));
      process.exit(r.failed ? 1 : 0);
      break;
    }
    case 'preflight': {
      const t = Date.now();
      const r = preflight(root, arg, { go: o.go || '', base: o.base || 'HEAD', fast: o.fast });
      console.log(formatPreflight(r, Date.now() - t).join('\n'));
      process.exit(r.results.some((x) => x.status === 'fail') ? 1 : 0);
      break;
    }
    case 'dev': {
      const ok = dev(root, arg, { once: !!o.once, genApi: !o.noGenApi });
      if (o.once) process.exit(ok ? 0 : 1);
      break;
    }
    case 'sync':
      sync(root, { genApi: !o.noGenApi });
      tidyHint(root);
      if (o.dbaSql) dbaSql(root, o.dbaSql, { goMode: o.go || 'docker' });
      break;
    case 'add':
      if (arg === 'capability') {
        const names = o._.slice(2);
        if (!names.length) throw new CliError('usage: webkit-plugin add capability <bundle|view|notify|field:value>... [--plugin <id>] [--profile <ref>]');
        addCapability(root, names, { plugin: o.plugin, profile: o.profile, genApi: !o.noGenApi, base: o.base || 'HEAD' });
        break;
      }
      if (!arg) throw new CliError('usage: webkit-plugin add <git-url>@<tag|commit>');
      add(root, arg, { subdir: o.path || '', force: !!o.force, genApi: !o.noGenApi });
      tidyHint(root);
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
    console.error(e.code ? `webkit-plugin: ${formatProblem(e).join('\n')}` : `webkit-plugin: ${e.message}`);
    process.exit(1);
  }
  throw e;
}
