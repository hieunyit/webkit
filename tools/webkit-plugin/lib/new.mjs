// `webkit-plugin new <id>`: a complete plugin skeleton (PLATFORM-EXT-PLAN 1.1). The OpenAPI spec, migration,
// i18n and list page come from the create-webkit-app templates (same conventions as a generated project).
import fs from 'node:fs';
import path from 'node:path';
import { buildFiles } from '../../create-webkit-app/index.mjs';
import { goModulePath, coreVersion, pascal, yaml, CliError } from './util.mjs';
import { manifestGo } from './gen.mjs';
import { parseSemver } from './semver.mjs';
import { crudProfile } from './crud-template.mjs';
import { validateFields } from './fields.mjs';
import { loadCapabilityCatalog, lookupProfile, profileRefs } from './profiles.mjs';
import { problem } from './problems.mjs';

export const ID_RE = /^[a-z][a-z0-9_]{1,30}$/;

export function pluginFiles(root, id, opts = {}) {
  const { name } = opts;
  if (!ID_RE.test(id)) throw new CliError(`invalid plugin id "${id}" (expected ${ID_RE})`);
  const gomod = goModulePath(root);
  const resource = id.replace(/_/g, '-');
  const P = pascal(id);
  const display = name || P;
  const fields = validateFields(opts.fields ?? []);
  const core = parseSemver(coreVersion(root)) || [1, 0, 0];
  const tpl = buildFiles({
    appName: `${resource}-plugin`.slice(0, 40),
    moduleName: id,
    targetDir: '',
    goModule: gomod,
    baseUrl: 'https://example.internal',
    primary: '#2563eb',
    webkitVersion: 'v1.0.0',
    webkitPath: '',
  });
  const pick = (suffix) => {
    const k = Object.keys(tpl).find((f) => f.endsWith(suffix));
    if (!k) throw new Error(`create-webkit-app template ${suffix} not found`);
    return [k, tpl[k]];
  };
  const [migName, migration] = pick('_init.sql');
  const initMigrationName = path.basename(migName);
  const initMigrationPrefix = /^(\d{12})_/.exec(initMigrationName)?.[1] || '000000000001';
  const crudMigrationName = `${String(Number(initMigrationPrefix) + 1).padStart(12, '0')}_crud.sql`;
  const spec = pick(`api/${id}.openapi.yaml`)[1]
    .replace(/^  title: .*$/m, `  title: ${display} plugin API`)
    .replace(/Bản đầu tiên của module/, 'Bản đầu tiên của plugin');

  const profile = opts.profile ? resolveProfile(opts.profile, opts.isolation) : '';
  // new --crud --profile: the CRUD sample shows the owner's name through the Directory SDK (iam.directory)
  const use = profile && opts.crud ? ['iam.directory'] : [];
  const files = {
    'plugin.yaml': `# Plugin manifest (docs/plans/plugin-contract.md §2; schema: tools/webkit-plugin/plugin.schema.json).
# Everything the plugin registers must be declared under capabilities; a capability change needs CODEOWNERS
# review (plugins.capabilities.json) and a super admin re-approval in the Plugins page.
id: ${id}
name:
  vi: ${display}
  en: ${display}
description:
  vi: Plugin ${display}
  en: ${display} plugin
version: 0.1.0
webkit_compat: ">=${core[0]}.${core[1]}.0 <${core[0] + 1}.0.0"
default_enabled: false
can_disable: true
requires: []
backend:
  package: ${gomod}/plugins/${id}/backend
  constructor: New
${opts.crud ? `dependencies:\n  - github.com/go-chi/chi/v5\n  - github.com/google/uuid\n  - github.com/jackc/pgx/v5\n` : ''}
frontend:
  entry: frontend/index.ts
openapi: api/${id}.openapi.yaml
# plugin-contract §R: isolated = own DB role and pool (default); trusted = core role and pool (team-written core
# extension: approval_mode git + a CODEOWNERS rule on plugins/${id}/). tier sets the default limits
# (light: pool 2, 200 req/s; standard: pool 4, 500 req/s; heavy: up to the core ceilings).
isolation: ${opts.isolation || 'isolated'}
tier: ${opts.tier || 'standard'}
${profile ? `# Capability profile (docs/en/guides/plugin-profiles.md): capabilities.use names its bundles, expanded into explicit
# capabilities before anything else reads the manifest. A profile grants nothing by itself and never auto-approves.
# Add a bundle: webkit-plugin add capability <bundle>; see them: webkit-plugin capabilities list.
profile: ${profile}
` : ''}limits:
  timeout: 10s
capabilities:
${profile ? `  use: [${use.join(', ')}]${use.length ? ' # owner names in the CRUD sample (backend/directory.go)' : ''}
` : ''}  routes: [/${resource}]
  permissions: ["${id}:*"]
  audit_actions: ["${id}.*"]
`,
    'manifest.go': manifestGo(id),
    [`api/${id}.openapi.yaml`]: spec,
    [`backend/migrations/${path.basename(migName)}`]: migration,
    [`backend/queries/${id}.sql`]: `-- Static SQL of the ${id} plugin (sqlc-compatible). The plugin's DB role only sees schema ${id} and the
-- core_api views declared in capabilities.core_read; \`webkit-plugin check\` refuses core.*, SET/RESET ROLE and similar.

-- name: List${P} :many
SELECT id, name, status, created_at, updated_at
FROM ${id}.${id}
ORDER BY created_at DESC, id
LIMIT $1;
`,
    'backend/plugin.go': `// Package backend is the Go side of the ${id} plugin (module.Plugin).
//
// Rules (enforced by \`webkit-plugin check\`): only public webkit packages; no os.Getenv (use Deps.Secrets), no
// net.Dial / http.DefaultClient (use Deps.HTTP), no database/sql or own pgx pools (use Deps.DB), no exec/syscall/
// unsafe, no file writes outside the temp dir (Deps.Workspace has the quota, TTL and cleanup), goroutines via
// Deps.Go.
package backend

import (
\t"context"
\t"embed"
\t"io/fs"

\t"github.com/hieunyit/webkit/go/module"

\t"${gomod}/plugins/${id}"
)

//go:embed migrations/*.sql
var migrationFS embed.FS

// Module is the ${id} plugin.
type Module struct {
\tmodule.Base
\tdeps module.Deps
}

// New is the constructor named in plugin.yaml (backend.constructor).
func New() module.Plugin { return &Module{} }

// Name is the plugin id (== plugin.yaml id).
func (*Module) Name() string { return "${id}" }

// Manifest returns plugin.yaml (embedded by the plugin root package).
func (*Module) Manifest() []byte { return ${id}.Manifest }

// Permissions must be covered by capabilities.permissions.
func (*Module) Permissions() []module.Permission {
\treturn []module.Permission{
\t\tmodule.Perm("${id}:read", "Xem ${display}", "Read ${display}", module.RoleOwner, module.RoleEditor, module.RoleViewer),
\t\tmodule.Perm("${id}:write", "Quản lý ${display}", "Manage ${display}", module.RoleOwner, module.RoleEditor),
\t}
}

// AuditActions must be covered by capabilities.audit_actions.
func (*Module) AuditActions() []module.AuditAction {
\treturn []module.AuditAction{
\t\tmodule.Action("${id}.create", "Tạo ${display}", "Create ${display}").WithFields("name", "status"),
\t\tmodule.Action("${id}.update", "Cập nhật ${display}", "Update ${display}").WithFields("name", "status"),
\t}
}

// Migrations touch only schema ${id}.
func (*Module) Migrations() fs.FS {
\tsub, _ := fs.Sub(migrationFS, "migrations") // cannot fail: the directory is embedded
\treturn sub
}

// Init keeps the plugin-scoped Deps (own DB pool, egress-limited HTTP client, declared secrets).
func (m *Module) Init(_ context.Context, d module.Deps) error {
\tm.deps = d
\treturn nil
}

// Routes must stay under capabilities.routes.
func (m *Module) Routes(r module.Router) {
\tr.GET("/${resource}", m.handleList, module.Require("${id}:read"), module.Summary("List ${resource}"))
}
`,
    'backend/handlers.go': `package backend

import (
\t"net/http"
\t"time"

\t"github.com/hieunyit/webkit/go/platform/httpx"
)

type item struct {
\tID        string    \`json:"id"\`
\tName      string    \`json:"name"\`
\tStatus    string    \`json:"status"\`
\tCreatedAt time.Time \`json:"created_at"\`
\tUpdatedAt time.Time \`json:"updated_at"\`
}

func (m *Module) handleList(w http.ResponseWriter, r *http.Request) {
\trows, err := m.deps.DB.Query(r.Context(),
\t\t\`SELECT id::text, name, status, created_at, updated_at FROM ${id}.${id} ORDER BY created_at DESC, id LIMIT 50\`)
\tif err != nil {
\t\thttpx.Fail(w, r, err)
\t\treturn
\t}
\tdefer rows.Close()
\titems := []item{}
\tfor rows.Next() {
\t\tvar it item
\t\tif err := rows.Scan(&it.ID, &it.Name, &it.Status, &it.CreatedAt, &it.UpdatedAt); err != nil {
\t\t\thttpx.Fail(w, r, err)
\t\t\treturn
\t\t}
\t\titems = append(items, it)
\t}
\tif err := rows.Err(); err != nil {
\t\thttpx.Fail(w, r, err)
\t\treturn
\t}
\thttpx.JSON(w, http.StatusOK, map[string]any{"items": items})
}
`,
    'backend/plugin_test.go': `package backend

import (
\t"testing"

\t"github.com/hieunyit/webkit/go/module"
)

// The manifest parses, matches the module and declares everything the module registers.
func TestManifest(t *testing.T) {
\tp := New()
\tm, err := module.ParseManifest(p.Manifest())
\tif err != nil {
\t\tt.Fatal(err)
\t}
\tif m.ID != p.Name() {
\t\tt.Fatalf("manifest id %q != Name() %q", m.ID, p.Name())
\t}
\tfor _, perm := range p.Permissions() {
\t\tif !module.MatchCapability(m.Capabilities.Permissions, perm.Code) {
\t\t\tt.Errorf("permission %s is not declared in capabilities.permissions", perm.Code)
\t\t}
\t}
\tfor _, a := range p.AuditActions() {
\t\tif !module.MatchCapability(m.Capabilities.AuditActions, a.Code) {
\t\t\tt.Errorf("audit action %s is not declared in capabilities.audit_actions", a.Code)
\t\t}
\t}
\tif !m.Capabilities.AllowsRoute("/${resource}") {
\t\tt.Error("route /${resource} is not declared in capabilities.routes")
\t}
}
`,
    'frontend/package.json':
      JSON.stringify(
        {
          name: `@webkit-plugin/${id}`,
          private: true,
          version: '0.1.0',
          type: 'module',
          main: './index.ts',
          types: './index.ts',
          exports: { '.': './index.ts' },
          peerDependencies: {
            '@hieunyit/webkit-core': '^1.0.0',
            '@hieunyit/webkit-ui': '^1.0.0',
            react: '^18.3.1',
            'react-i18next': '^16.6.6',
          },
        },
        null,
        2,
      ) + '\n',
    'frontend/index.ts': pick(`modules/${id}/index.ts`)[1],
    'frontend/pages/ListPage.tsx': `import { useTranslation } from 'react-i18next';

// Data access goes through the typed client (createTypedClient<paths> from @hieunyit/webkit-core, types in ../api),
// never fetch/XMLHttpRequest; localStorage keys must start with "wk:${id}:" (plugin ESLint rules).
export default function ListPage() {
  const { t } = useTranslation('${id}');
  return <h1 className="text-xl font-semibold">{t('title')}</h1>;
}
`,
    'frontend/slots/.gitkeep': '',
    'frontend/i18n/vi.json': pick(`modules/${id}/i18n/vi.json`)[1],
    'frontend/i18n/en.json': pick(`modules/${id}/i18n/en.json`)[1],
    'README.md': `# Plugin \`${id}\`

${display}. Created with \`webkit-plugin new ${id}\`; see docs/en/guides/plugins.md.

| Path | What |
|---|---|
| \`plugin.yaml\` | manifest: id, version, webkit_compat, requires, limits, **capabilities** |
| \`manifest.go\` | generated: embeds plugin.yaml (do not edit) |
| \`api/${id}.openapi.yaml\` | API spec (source of truth); \`webkit-plugin sync\` generates \`frontend/api/schema.d.ts\` |
| \`backend/\` | Go package: \`plugin.go\` (module.Plugin), \`handlers.go\`, \`migrations/\` (schema \`${id}\` only), \`queries/\` |
| \`frontend/\` | \`index.ts\` (defineModule), \`pages/\`, \`slots/\`, \`i18n/\` |

After editing the manifest or the spec: \`make plugin-sync\`, then \`make plugin-check\` before opening a PR.

The plugin ships with \`default_enabled: false\`: after the first deploy it is off (menu hidden, routes answer 404 \`plugin_disabled\`) until a super admin enables it in System › Plugins.
`,
  };
  if (!opts.crud) return files;
  // The CRUD sample replaces the list page and the handlers; its list query is built at run time (platform/query),
  // so the static sqlc file of the minimal scaffold does not apply.
  delete files[`backend/queries/${id}.sql`];
  return { ...files, ...crudProfile({ id, resource, P, display, gomod, migrationName: crudMigrationName, fields, directory: use.includes('iam.directory') }) };
}

/**
 * `--profile standard|internal|<id>@<version>` -> the pinned ref (a bare id takes its latest version: the manifest
 * always records the version). Profiles are for isolation: isolated plugins only.
 */
export function resolveProfile(value, isolation = 'isolated') {
  const cat = loadCapabilityCatalog();
  const latest = profileRefs(cat)
    .filter((r) => r.startsWith(`${value}@`))
    .sort((a, b) => Number(a.split('@')[1]) - Number(b.split('@')[1]))
    .pop();
  const ref = value.includes('@') ? value : latest || value;
  const { error } = lookupProfile(ref, cat);
  if (error) throw problem('WEBKIT-CLI-003', `--profile: ${error}`, { hint: `one of ${[...new Set(profileRefs(cat).map((r) => r.split('@')[0]))].join(', ')} (webkit-plugin capabilities list)` });
  if ((isolation || 'isolated') !== 'isolated') {
    throw problem('WEBKIT-CAP-005', `--profile ${ref} is for isolation: isolated plugins (got --isolation ${isolation})`, {
      hint: 'drop --profile and declare the capabilities explicitly, or use --isolation isolated',
    });
  }
  return ref;
}

export const ISOLATIONS = ['isolated', 'trusted'];
export const TIERS = ['light', 'standard', 'heavy'];

/** Adds `/plugins/<id>/ <owners>` to CODEOWNERS (owners of /go/module/, else of the first rule) for a trusted plugin. */
export function addCodeowners(root, id) {
  const f = ['.github/CODEOWNERS', 'CODEOWNERS', 'docs/CODEOWNERS'].map((x) => path.join(root, x)).find((x) => fs.existsSync(x));
  if (!f) throw new CliError(`isolation trusted: no CODEOWNERS file; create .github/CODEOWNERS with a rule for /plugins/${id}/`);
  const text = fs.readFileSync(f, 'utf8');
  const rules = text.split('\n').map((l) => l.replace(/(^|\s)#.*$/, '').trim().split(/\s+/)).filter((r) => r[0] && r.length > 1);
  const owners = (rules.find((r) => r[0] === '/go/module/') || rules[0])?.slice(1);
  if (!owners?.length) throw new CliError(`isolation trusted: cannot find owners in ${path.relative(root, f)}; add a rule for /plugins/${id}/`);
  const line = `/plugins/${id}/ ${owners.join(' ')}`;
  if (!text.split('\n').some((l) => l.trim().startsWith(`/plugins/${id}/ `))) {
    fs.writeFileSync(f, `${text.replace(/\n*$/, '\n')}# trusted plugin (isolation: trusted runs on the core role): reviewed like core code\n${line}\n`);
  }
  return path.relative(root, f);
}

export function newPlugin(root, id, opts = {}) {
  const dir = path.join(root, 'plugins', id);
  if (fs.existsSync(dir)) throw new CliError(`plugins/${id} already exists (if an earlier \`new\` failed at sync, run \`webkit-plugin sync\`)`);
  yaml(root); // sync needs it: fail before anything is written
  if (opts.isolation && !ISOLATIONS.includes(opts.isolation)) throw new CliError(`--isolation must be ${ISOLATIONS.join(' or ')}`);
  if (opts.tier && !TIERS.includes(opts.tier)) throw new CliError(`--tier must be ${TIERS.join(', ')}`);
  if (opts.fields?.length && !opts.crud) throw new CliError('--fields requires --crud');
  if (opts.profile) resolveProfile(opts.profile, opts.isolation); // before anything is written
  const files = pluginFiles(root, id, opts);
  const owners = opts.isolation === 'trusted' ? addCodeowners(root, id) : ''; // before writing: fails without CODEOWNERS
  for (const [f, content] of Object.entries(files)) {
    const abs = path.join(dir, f);
    fs.mkdirSync(path.dirname(abs), { recursive: true });
    fs.writeFileSync(abs, content);
  }
  const out = Object.keys(files).sort();
  if (owners) out.push(`(CODEOWNERS: ${owners})`);
  return out;
}
