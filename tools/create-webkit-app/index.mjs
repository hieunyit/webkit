#!/usr/bin/env node
import fs from 'node:fs';
import { spawnSync } from 'node:child_process';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

const APP_NAME_RE = /^[a-z][a-z0-9-]{1,40}$/;
const MODULE_NAME_RE = /^[a-z][a-z0-9_]{1,30}$/;
// Go language keywords cannot name a package (or appear as its selector).
const GO_KEYWORDS = new Set([
  'break', 'case', 'chan', 'const', 'continue', 'default', 'defer', 'else', 'fallthrough', 'for',
  'func', 'go', 'goto', 'if', 'import', 'interface', 'map', 'package', 'range', 'return',
  'select', 'struct', 'switch', 'type', 'var',
]);
const OWNER_RE = /^(@[A-Za-z0-9-]+(\/[A-Za-z0-9_.-]+)?|[^\s@]+@[^\s@]+)$/;
const HEX_COLOR_RE = /^#[0-9a-fA-F]{6}$/;

/** Goose version prefix: YYYYMMDDHHMM (12 digits, UTC), like go/internal/migrations/core. */
export function migrationStamp(d = new Date()) {
  return d.toISOString().slice(0, 16).replace(/[-T:]/g, '');
}

export function parseArgs(argv) {
  const opts = {
    appName: '',
    moduleName: 'items',
    targetDir: '',
    goModule: '',
    baseUrl: '',
    primary: '#2563eb',
    webkitVersion: 'v1.1.1',
    webkitPath: '',
    webkitRef: '',
    allowUnpublished: false,
    absolutePaths: false,
    owner: '',
    help: false,
    warnings: [],
  };

  for (let i = 0; i < argv.length; i++) {
    const arg = argv[i];
    if (arg === '-h' || arg === '--help') {
      opts.help = true;
    } else if (arg === '--module' && argv[i + 1]) {
      opts.moduleName = argv[++i];
    } else if (arg === '--dir' && argv[i + 1]) {
      opts.targetDir = argv[++i];
    } else if (arg === '--go-module' && argv[i + 1]) {
      opts.goModule = argv[++i];
    } else if (arg === '--base-url' && argv[i + 1]) {
      opts.baseUrl = argv[++i];
    } else if (arg === '--webkit-path' && argv[i + 1]) {
      opts.webkitPath = path.resolve(argv[++i]); // local webkit checkout: go.mod replace + file: web deps (dev/CI)
    } else if (arg === '--webkit-ref' && argv[i + 1]) {
      opts.webkitRef = argv[++i]; // commit of a webkit that has no release tag yet (go get github.com/hieunyit/webkit@<ref>)
    } else if (arg === '--allow-unpublished') {
      opts.allowUnpublished = true;
    } else if (arg === '--absolute-paths') {
      opts.absolutePaths = true;
    } else if (arg === '--owner' && argv[i + 1]) {
      opts.owner = argv[++i];
    } else if (arg === '--webkit-version' && argv[i + 1]) {
      opts.webkitVersion = argv[++i];
    } else if (arg === '--primary' && argv[i + 1]) {
      opts.primary = argv[++i];
    } else if (!arg.startsWith('-') && !opts.appName) {
      opts.appName = arg;
    } else {
      throw new Error(`Unknown or incomplete argument: ${arg}`);
    }
  }

  if (!opts.help) {
    if (!opts.appName) throw new Error('App name is required. Usage: create-webkit-app <app-name> [--module <name>]');
    if (!APP_NAME_RE.test(opts.appName)) {
      throw new Error(`Invalid app name "${opts.appName}" (expected lowercase kebab-case matching ${APP_NAME_RE})`);
    }
    if (!MODULE_NAME_RE.test(opts.moduleName)) {
      throw new Error(`Invalid module name "${opts.moduleName}" (expected ${MODULE_NAME_RE})`);
    }
    if (GO_KEYWORDS.has(opts.moduleName)) {
      throw new Error(`Invalid module name "${opts.moduleName}": a Go keyword. Choose a name such as "orders".`);
    }
    if (!HEX_COLOR_RE.test(opts.primary)) {
      throw new Error(`Invalid primary color "${opts.primary}" (expected #rrggbb)`);
    }
    if (!opts.targetDir) opts.targetDir = path.resolve(process.cwd(), opts.appName);
    if (!opts.goModule) opts.goModule = `github.com/hieunyit/${opts.appName}`;
    // CODEOWNERS owner: GitHub ignores a rule whose owner does not exist, so derive it from the repository path.
    if (!opts.owner) opts.owner = /^github\.com\/([^/]+)\//.test(opts.goModule) ? `@${opts.goModule.split('/')[1]}` : '';
    if (opts.owner && !OWNER_RE.test(opts.owner)) {
      throw new Error(`Invalid owner "${opts.owner}" (expected @user, @org/team or an email)`);
    }
    if (opts.webkitRef && !/^[0-9a-f]{7,40}$/i.test(opts.webkitRef)) {
      throw new Error(`Invalid --webkit-ref "${opts.webkitRef}" (expected a commit hash of 7 to 40 hex digits)`);
    }
    if (opts.webkitRef && opts.webkitPath) throw new Error('--webkit-ref and --webkit-path are mutually exclusive');
    if (!opts.baseUrl) opts.baseUrl = `https://${opts.appName}.example.internal`;
  }
  return opts;
}

function toPascal(s) {
  return s
    .split(/[-_]+/)
    .filter(Boolean)
    .map((p) => p[0].toUpperCase() + p.slice(1))
    .join('');
}

function tokenPrefix(appName) {
  const letters = appName.replace(/[^a-z]/g, '');
  return (letters.slice(0, 3) || 'app').padEnd(3, 'x');
}

/** What decides which plugin code runs and with which capabilities (docs/en/guides/plugin-isolation.md). */
function codeowners(owner) {
  const paths = ['/.github/CODEOWNERS', '/plugins.capabilities.json', '/plugins.lock', '/cmd/server/plugins_gen.go', '/plugins/*/plugin.yaml', '/go.mod', '/go.sum', '/api/'];
  const head = `# Needs "Require review from Code Owners" on the default branch; on its own this file blocks nothing.
# \`webkit-plugin new --isolation trusted\` adds a rule for the plugin, with the owner of the first rule below.
`;
  if (owner) return head + paths.map((f) => `${f} ${owner}`).join('\n') + '\n';
  return `${head}# TODO: replace @OWNER with a user or @org/team that exists, then uncomment (GitHub ignores unknown owners).
${paths.map((f) => `# ${f} @OWNER`).join('\n')}
`;
}

/**
 * OpenAPI -> TypeScript + zod generator, the same files as web/scripts of webkit (`webkit-plugin sync` runs them too).
 * In the published package `npm pack` copies them to templates/ (prepack).
 */
function genScript(name) {
  const here = path.dirname(fileURLToPath(import.meta.url));
  const file = [path.join(here, '../../web/scripts', name), path.join(here, 'templates', name)].find((f) => fs.existsSync(f));
  if (!file) throw new Error(`create-webkit-app: ${name} is missing from the package`);
  return fs.readFileSync(file, 'utf8');
}

/**
 * Path of the local webkit checkout as written into generated files: relative to `base` (a directory of the new app,
 * so the app can be moved together with the checkout), with forward slashes. Absolute when --absolute-paths is set or
 * when no relative path exists (another drive on Windows); the latter adds a warning to opts.warnings.
 */
function webkitRel(opts, base) {
  const abs = path.resolve(opts.webkitPath);
  if (opts.absolutePaths) return abs;
  const rel = path.relative(path.resolve(base), abs);
  if (path.isAbsolute(rel)) {
    opts.warnings = opts.warnings || [];
    if (!opts.warnings.some((w) => w.includes(abs))) {
      opts.warnings.push(`no relative path from ${base} to ${abs} (other drive?); wrote an absolute path`);
    }
    return abs;
  }
  return rel.split(path.sep).join('/') || '.';
}

/** go.mod `replace` needs a path starting with ./ or ../ (or absolute). */
function goReplacePath(p) {
  return path.isAbsolute(p) || p.startsWith('.') ? p : `./${p}`;
}

export function buildFiles(opts) {
  const appDir = opts.targetDir || process.cwd();
  const pluginCli = opts.webkitPath
    ? `node ${path.isAbsolute(webkitRel(opts, appDir)) ? '' : '$(CURDIR)/'}${webkitRel(opts, appDir)}/tools/webkit-plugin/bin/webkit-plugin.mjs --root $(CURDIR)`
    : 'cd web && npx --yes @hieunyit/webkit-plugin@1 --root ..';
  const webDep = (pkg) => (opts.webkitPath ? `file:${webkitRel(opts, path.join(appDir, 'web'))}/web/packages/${pkg}` : WEB_RANGE);
  // No release tag yet: the commit is resolved by `go get`, the placeholder only keeps go.mod parseable.
  const goRequire = opts.webkitRef
    ? `require github.com/hieunyit/webkit v0.0.0-00010101000000-000000000000 // run: go get github.com/hieunyit/webkit@${opts.webkitRef}`
    : `require github.com/hieunyit/webkit ${opts.webkitVersion}`;
  const mod = opts.moduleName;
  const modPascal = toPascal(mod);
  const resource = mod.replace(/_/g, '-');
  const prefix = tokenPrefix(opts.appName);

  return {
    'go.mod': `module ${opts.goModule}

go 1.26.0

${goRequire}
${opts.webkitPath ? `\nreplace github.com/hieunyit/webkit => ${goReplacePath(webkitRel(opts, appDir))}\n` : ''}`,

    'cmd/server/main.go': `package main

import (
\t"github.com/hieunyit/webkit/go/webkit"

\t"${opts.goModule}/modules/${mod}"
)

func main() {
\tapp := webkit.New(webkit.MustLoadConfig())
\tapp.Use(${mod}.Module())
\tregisterPlugins(app) // plugins/<id> (webkit-plugin new/add/sync), generated in plugins_gen.go
\tapp.Run() // CLI: serve (default) | migrate | create-admin | reset-mfa | anonymize-copy | partitions | routes
}
`,

    // Same content as \`webkit-plugin sync\` writes with no plugin (a fresh project is already in sync).
    'cmd/server/plugins_gen.go': `// Code generated by webkit-plugin sync; DO NOT EDIT.
// Source: plugins/*/plugin.yaml. Regenerate with \`make plugin-sync\`.

package main

import (
\t"github.com/hieunyit/webkit/go/webkit"
)

// registerPlugins registers every plugin under plugins/ (sorted by id; the core orders them by requires).
func registerPlugins(_ *webkit.App) {}
`,

    [`modules/${mod}/module.go`]: `package ${mod}

import (
\t"context"
\t"embed"
\t"io/fs"
\t"net/http"

\t"github.com/hieunyit/webkit/go/module"
\t"github.com/hieunyit/webkit/go/platform/httpx"
)

//go:embed migrations/*.sql
var migrationFS embed.FS

type ${modPascal}Module struct {
\tmodule.Base
\tdeps module.Deps
}

func Module() module.Module { return &${modPascal}Module{} }

func (*${modPascal}Module) Name() string { return "${mod}" }

func (*${modPascal}Module) Permissions() []module.Permission {
\treturn []module.Permission{
\t\t{
\t\t\tCode:         "${mod}:read",
\t\t\tDescription:  module.I18n{"vi": "Xem ${mod}", "en": "Read ${mod}"},
\t\t\tDefaultRoles: []string{module.RoleOwner, module.RoleEditor, module.RoleViewer},
\t\t},
\t\t{
\t\t\tCode:         "${mod}:write",
\t\t\tDescription:  module.I18n{"vi": "Quản lý ${mod}", "en": "Write ${mod}"},
\t\t\tDefaultRoles: []string{module.RoleOwner, module.RoleEditor},
\t\t},
\t}
}

func (*${modPascal}Module) Migrations() fs.FS {
\tsub, err := fs.Sub(migrationFS, "migrations")
\tif err != nil {
\t\tpanic(err)
\t}
\treturn sub
}

func (*${modPascal}Module) AuditActions() []module.AuditAction {
\treturn []module.AuditAction{
\t\t{Code: "${mod}.create", Label: module.I18n{"vi": "Tạo ${mod}", "en": "Create ${mod}"}},
\t\t{Code: "${mod}.update", Label: module.I18n{"vi": "Cập nhật ${mod}", "en": "Update ${mod}"}},
\t}
}

func (m *${modPascal}Module) Init(_ context.Context, d module.Deps) error {
\tm.deps = d
\treturn nil
}

func (m *${modPascal}Module) Routes(r module.Router) {
\tr.GET("/${resource}", m.handleList, module.Require("${mod}:read"), module.Summary("List ${resource}"))
}

func (m *${modPascal}Module) handleList(w http.ResponseWriter, _ *http.Request) {
\thttpx.JSON(w, http.StatusOK, map[string]any{"items": []any{}})
}
`,

    [`modules/${mod}/migrations/${migrationStamp()}_init.sql`]: `-- +goose Up
CREATE TABLE IF NOT EXISTS ${mod}.${mod} (
    id uuid PRIMARY KEY,
    name text NOT NULL,
    status text NOT NULL DEFAULT 'active',
    version bigint NOT NULL DEFAULT 1,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

-- +goose Down
DROP TABLE IF EXISTS ${mod}.${mod};
`,

    'web/package.json': JSON.stringify(
      {
        name: opts.appName,
        private: true,
        version: '0.1.0',
        type: 'module',
        // `webkit-plugin sync` adds ../plugins/<id>/frontend for every plugin with a frontend
        workspaces: [],
        scripts: {
          // src/modules/*/api/schema.d.ts comes from api/*.openapi.yaml: regenerate it so a fresh clone builds
          dev: 'npm run gen:api && vite',
          build: 'npm run gen:api && tsc -p tsconfig.json --noEmit && vite build',
          typecheck: 'tsc -p tsconfig.json --noEmit',
          'gen:api': 'node scripts/gen-api.mjs',
          'check:api': 'node scripts/gen-api.mjs --check',
        },
        dependencies: {
          '@hieunyit/webkit-app': webDep('webkit-app'),
          '@hieunyit/webkit-core': webDep('webkit-core'),
          '@hieunyit/webkit-ui': webDep('webkit-ui'),
          '@tanstack/react-query': '^5.62.7',
          'lucide-react': '^0.469.0',
          react: '^18.3.1',
          'react-dom': '^18.3.1',
          zod: '^4.6.7',
          i18next: '^26.7.2',
          'react-i18next': '^16.6.6',
          '@hookform/resolvers': '^5.9.2',
        },
        devDependencies: {
          '@types/react': '^18.3.12',
          '@types/react-dom': '^18.3.1',
          '@vitejs/plugin-react': '^4.3.4',
          autoprefixer: '^10.4.20',
          'openapi-typescript': '^7.13.0',
          postcss: '^8.4.49',
          tailwindcss: '^3.4.17',
          typescript: '^5.7.2',
          vite: '^6.0.6',
          yaml: '^2.9.1',
        },
      },
      null,
      2
    ) + '\n',

    'web/index.html': `<!doctype html>
<html lang="vi">
  <head>
    <meta charset="UTF-8" />
    <meta name="viewport" content="width=device-width, initial-scale=1.0" />
    <title>${opts.appName}</title>
  </head>
  <body>
    <div id="root"></div>
    <script type="module" src="/src/main.tsx"></script>
  </body>
</html>
`,

    'web/vite.config.ts': `import { defineConfig } from 'vite';
import react from '@vitejs/plugin-react';

export default defineConfig({
  plugins: [react()],
  // Same origin as the API, like production. The server only accepts writes whose Origin is app.base_url: \`make env\`
  // sets it to this address, so open http://localhost:5173 (not 127.0.0.1) and keep the port.
  server: {
    port: 5173,
    strictPort: true,
    proxy: { '/api': process.env.WEBKIT_API ?? 'http://localhost:8080' },
  },
  build: { target: 'es2022', sourcemap: false },
});
`,

    'web/tsconfig.json': JSON.stringify(
      {
        compilerOptions: {
          target: 'ES2022',
          lib: ['ES2022', 'DOM', 'DOM.Iterable'],
          module: 'ESNext',
          moduleResolution: 'Bundler',
          jsx: 'react-jsx',
          strict: true,
          isolatedModules: true,
          esModuleInterop: true,
          skipLibCheck: true,
          resolveJsonModule: true,
          noEmit: true,
          types: ['vite/client'],
        },
        include: ['src'],
      },
      null,
      2
    ) + '\n',

    'web/postcss.config.js': `export default { plugins: { tailwindcss: {}, autoprefixer: {} } };
`,

    'web/tailwind.config.js': `/** @type {import('tailwindcss').Config} */
export default {
  darkMode: 'class',
  content: [
    './index.html',
    './src/**/*.{ts,tsx}',
    './node_modules/@hieunyit/webkit-ui/src/**/*.{ts,tsx}',
    './node_modules/@hieunyit/webkit-app/src/**/*.{ts,tsx}',
    // webkit-plugin:begin (generated by \`webkit-plugin sync\`, do not edit)
    // webkit-plugin:end
  ],
  theme: { extend: {} },
  plugins: [],
};
`,

    'web/src/index.css': `@import '@hieunyit/webkit-ui/styles.css';
@tailwind base;
@tailwind components;
@tailwind utilities;
`,

    'web/src/main.tsx': `import './index.css';
import { createApp } from '@hieunyit/webkit-app';
import { loadPlugins } from '@hieunyit/webkit-core';
import ${mod} from './modules/${mod}';
import { plugins } from './plugins_gen';

// Plugins (plugins/<id>, \`webkit-plugin new|add|sync\`) are lazy chunks listed in plugins_gen.ts: loaded before
// mounting, then shown only while enabled (GET /meta enabled_plugins). \`modules\` are always on.
void loadPlugins(plugins).then((loaded) =>
  createApp({
    modules: [${mod}],
    plugins: loaded,
    brand: {
      name: '${opts.appName}',
      primaryColor: '${opts.primary}',
      primaryForegroundColor: '#ffffff',
    },
  }).mount('#root'),
);
`,

    'web/src/plugins_gen.ts': `// Code generated by webkit-plugin sync; DO NOT EDIT.
// Source: plugins/*/plugin.yaml. Regenerate with \`make plugin-sync\`.
// Each plugin is a lazy chunk: adding a plugin does not grow the initial bundle. The app entry loads them once,
// before mounting: loadPlugins(plugins).then((loaded) => createApp({ modules: [...], plugins: loaded }).mount(...)).
import type { PluginLoader } from '@hieunyit/webkit-core';

export const plugins: PluginLoader[] = [];
`,

    [`web/src/modules/${mod}/index.ts`]: `import { defineModule } from '@hieunyit/webkit-core';

export default defineModule({
  id: '${mod}',
  routes: [
    {
      path: '/${resource}',
      page: () => import('./pages/ListPage'),
      permission: '${mod}:read',
    },
  ],
  nav: [
    {
      section: 'main',
      label: 'nav.${mod}',
      icon: 'server',
      to: '/${resource}',
      permission: '${mod}:read',
      order: 20,
    },
  ],
  i18n: {
    vi: () => import('./i18n/vi.json'),
    en: () => import('./i18n/en.json'),
  },
});
`,

    [`web/src/modules/${mod}/pages/ListPage.tsx`]: `import { useMemo } from 'react';
import { useQuery } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import { createTypedClient, useAuth } from '@hieunyit/webkit-core';
import { ListPage as ListTemplate, type ListPageProps } from '@hieunyit/webkit-ui';
import type { components, paths } from '../api/schema';

type Item = components['schemas']['${modPascal}Item'];

export default function ListPage() {
  const { t } = useTranslation('${mod}');
  const { api } = useAuth();
  const client = useMemo(() => createTypedClient<paths>(api), [api]);
  const query = useQuery({ queryKey: ['${mod}', 'list'], queryFn: () => client.GET('/${resource}') });
  const columns = useMemo<ListPageProps<Item>['tableProps']['columns']>(
    () => [
      { id: 'name', accessorKey: 'name', header: t('fields.name') },
      { id: 'status', accessorKey: 'status', header: t('fields.status') },
    ],
    [t],
  );
  return (
    <ListTemplate
      title={t('title')}
      tableProps={{
        tableId: '${mod}.list',
        data: query.data?.items ?? [],
        columns,
        isLoading: query.isLoading,
        error: query.error,
        onRetry: () => void query.refetch(),
      }}
    />
  );
}
`,

    [`web/src/modules/${mod}/i18n/vi.json`]: JSON.stringify(
      { nav: { [mod]: modPascal }, title: `Quản lý ${mod}`, fields: { name: 'Tên', status: 'Trạng thái' } },
      null,
      2
    ) + '\n',

    [`web/src/modules/${mod}/i18n/en.json`]: JSON.stringify(
      { nav: { [mod]: modPascal }, title: `${modPascal} Management`, fields: { name: 'Name', status: 'Status' } },
      null,
      2
    ) + '\n',

    [`api/${mod}.openapi.yaml`]: `openapi: 3.1.0
info:
  title: ${opts.appName} - ${mod} API
  version: 1.0.0
  x-changelog: # newest first; add an entry with every API change (Spectral wk-changelog, shown in /api/docs)
    - version: 1.0.0
      date: '${new Date().toISOString().slice(0, 10)}'
      changes:
        - 'Bản đầu tiên của module ${mod}.'
x-module: ${mod}
x-permissions:
  - ${mod}:read
  - ${mod}:write
x-error-codes:
  - ${mod}.invalid_state
servers:
  - url: /api/v1
tags:
  - name: ${mod}
paths:
  /${resource}:
    x-has-history: true
    get:
      operationId: list${modPascal}
      summary: Danh sách ${resource}
      tags: [${mod}]
      x-permission: ${mod}:read
      parameters:
        - name: page_size
          in: query
          schema:
            type: integer
            minimum: 1
            maximum: 200
            default: 50
        - name: page_token
          in: query
          schema:
            type: string
      responses:
        '200':
          description: Trang danh sách ${resource}
          content:
            application/json:
              schema:
                type: object
                required: [items]
                properties:
                  items:
                    type: array
                    items:
                      $ref: '#/components/schemas/${modPascal}Item'
                  next_page_token:
                    type: string
                  total_size:
                    type: integer
              example:
                items:
                  - id: 0b8e4c6a-2f1d-4c1e-9a7b-3f5d2e1c0a9b
                    name: Mục đầu tiên
                    status: active
                    created_at: '2026-01-01T00:00:00Z'
                    updated_at: '2026-01-01T00:00:00Z'
                total_size: 1
        '401':
          $ref: '#/components/responses/ProblemError'
components:
  responses:
    ProblemError:
      description: RFC 9457 Problem Details
      content:
        application/problem+json:
          schema:
            $ref: '#/components/schemas/Problem'
  schemas:
    Problem:
      type: object
      required: [type, title, status, code, request_id]
      properties:
        type:
          type: string
          format: uri
        title:
          type: string
        status:
          type: integer
        code:
          type: string
        request_id:
          type: string
    ${modPascal}Item:
      type: object
      required: [id, name, status, created_at, updated_at]
      additionalProperties: false
      properties:
        id:
          type: string
          format: uuid
          readOnly: true
        name:
          type: string
          maxLength: 120
        status:
          type: string
          enum: [active, archived]
          readOnly: true
        created_at:
          type: string
          format: date-time
          readOnly: true
        updated_at:
          type: string
          format: date-time
          readOnly: true
`,

    'brand/logo.svg': `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 32 32" width="32" height="32">
  <rect width="32" height="32" rx="6" fill="${opts.primary}"/>
  <text x="16" y="21" text-anchor="middle" fill="#ffffff" font-family="sans-serif" font-size="14" font-weight="700">${prefix.toUpperCase().slice(0, 2)}</text>
</svg>
`,

    'brand/theme.css': `:root {
  --wk-primary: ${opts.primary};
}
`,

    'webkit.yaml': `app:
  name: ${opts.appName}
  base_url: ${opts.baseUrl}
  deploy_env: production
  token_prefix: ${prefix}
brand:
  logo: /brand/logo.svg
  primary: "${opts.primary}"
locales: [vi, en]
default_locale: vi
features:
  service_accounts: true
  api_tokens: true
  custom_roles: true
  saved_filters: true
  csv_import: true
  inbox: true
  webauthn: true
policies:
  mfa_required: true
  session_idle: 30m
  session_absolute: 12h
  personal_token_max_days: 90
  sa_token_max_days: 365
  inactive_lock_days: 90
  unused_token_days: 90
audit:
  retention_months: 12
  # tamper_evidence: hash_chain  # audit hash chain, needs env WEBKIT_KEYS_AUDIT_HMAC; "none" keeps it off on purpose.
  #                                Unset means off, and production warns about it at startup.
limits:
  import_max_mb: 10
  import_max_rows: 5000
  page_size_max: 200
  api_per_minute: 600
privacy:
  notice: true
`,

    'deploy/values.yaml': `# Values for the base webkit Helm chart (oci://ghcr.io/hieunyit/charts/webkit)
replicaCount: 2

image:
  repository: ghcr.io/hieunyit/${opts.appName}
  tag: "0.1.0"

secrets:
  existingSecret: ${opts.appName}-secrets
  # DDL-role URL lives in its own Secret, read only by the migrate Job / partitions CronJob (SECREV-H1)
  migrateSecret: ${opts.appName}-migrate-secrets

config:
  app:
    name: ${opts.appName}
    base_url: ${opts.baseUrl}
    deploy_env: production
    token_prefix: ${prefix}
  brand:
    logo: /brand/logo.svg
    primary: "${opts.primary}"
  sso:
    mode: "off"
`,

    'web/scripts/gen-api.mjs': genScript('gen-api.mjs'),
    'web/scripts/openapi-zod.mjs': genScript('openapi-zod.mjs'),

    // Without the scope mapping npm would look for @hieunyit/* on the public registry.
    'web/.npmrc': `@hieunyit:registry=https://npm.pkg.github.com
`,

    '.gitignore': `.env
node_modules/
web/dist/
`,

    'compose.yaml': `# Local development only: Postgres, Redis and an SMTP sink (http://localhost:8025).
services:
  db:
    image: postgres:16
    environment:
      POSTGRES_USER: webkit
      POSTGRES_PASSWORD: webkit
      POSTGRES_DB: webkit
    ports: ["127.0.0.1:5432:5432"]
    volumes: ["pgdata:/var/lib/postgresql/data"]
  redis:
    image: redis:7.2-alpine
    command: ["redis-server", "--save", "", "--appendonly", "no", "--maxmemory", "128mb", "--maxmemory-policy", "volatile-ttl"]
    ports: ["127.0.0.1:6379:6379"]
  mailpit:
    image: axllent/mailpit:v1.21
    ports: ["127.0.0.1:1025:1025", "127.0.0.1:8025:8025"]
volumes:
  pgdata:
`,

    'Makefile': `# First run: make env, make db, make migrate, make admin EMAIL=you@example.com (prints the invitation link), then
# make dev-server and make dev-web in two terminals; open the link at http://localhost:5173.
.PHONY: env db migrate admin dev-server dev-web build test gen-api plugin-sync plugin-check

PLUGIN_CLI ?= ${pluginCli}
WITH_ENV = set -a; . ./.env; set +a;

# .env holds random local keys: never commit it, never reuse it for a deployment.
env:
\t@test ! -e .env || { echo ".env already exists"; exit 1; }
\t@umask 077; key() { printf '1:%s' "$$(openssl rand -base64 32)"; }; { \\
\t\techo "WEBKIT_APP_DEPLOY_ENV=dev"; \\
\t\techo "WEBKIT_APP_BASE_URL=http://localhost:5173"; \\
\t\techo "WEBKIT_DB_URL='postgres://webkit:webkit@localhost:5432/webkit?sslmode=disable'"; \\
\t\techo "WEBKIT_REDIS_URL='redis://localhost:6379/0'"; \\
\t\techo "WEBKIT_SMTP_URL='smtp://localhost:1025?tls=none'"; \\
\t\techo "WEBKIT_KEYS_PAGE_TOKEN='$$(key)'"; echo "WEBKIT_KEYS_TOTP='$$(key)'"; \\
\t\techo "WEBKIT_KEYS_CSRF='$$(key)'"; echo "WEBKIT_KEYS_SSO_COOKIE='$$(key)'"; \\
\t\techo "WEBKIT_KEYS_AUDIT_HMAC=$$(openssl rand -hex 32)"; } > .env
\t@echo "wrote .env"

db:
\tdocker compose up -d --wait db redis mailpit

migrate:
\t$(WITH_ENV) go run ./cmd/server migrate

admin:
\t@test -n "$(EMAIL)" || { echo "usage: make admin EMAIL=you@example.com"; exit 1; }
\t$(WITH_ENV) go run ./cmd/server create-admin "$(EMAIL)" "Admin"

dev-server:
\t$(WITH_ENV) go run ./cmd/server serve

dev-web:
\tcd web && npm run dev

build:
\tgo build ./...
\tcd web && npm run build

test:
\tgo test -race ./...

# TypeScript types and zod schemas from api/*.openapi.yaml (and plugins/*/api).
gen-api:
\tcd web && npm run gen:api

plugin-sync:
\t$(PLUGIN_CLI) sync

plugin-check:
\t$(PLUGIN_CLI) check $(PLUGIN_CHECK_ARGS)
`,

    '.github/CODEOWNERS': codeowners(opts.owner),

    '.github/workflows/ci.yml': `name: CI

on:
  push:
    branches: [main]
  pull_request:
    branches: [main]

jobs:
  verify:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v4
      - uses: actions/setup-go@v5
        with:
          go-version: "1.26"
          check-latest: true
      - uses: actions/setup-node@v4
        with:
          node-version: "24"
      - run: go build ./... && go vet ./... && go test -race ./...
      - run: npm install && npm run build
        working-directory: web
      - run: npx --yes @stoplight/spectral-cli lint api/${mod}.openapi.yaml
`,

    [`modules/${mod}/module_test.go`]: `package ${mod}_test

import (
\t"net/http"
\t"testing"

\t"github.com/hieunyit/webkit/go/testkit"

\t"${opts.goModule}/modules/${mod}"
)

func TestListPermission(t *testing.T) {
\tdenied := testkit.New(t, testkit.Allow(), ${mod}.Module())
\tif w := denied.Do("GET", "/api/v1/${resource}", nil); w.Code != http.StatusForbidden {
\t\tt.Fatalf("without ${mod}:read: got %d want 403", w.Code)
\t}
\tallowed := testkit.New(t, testkit.Allow("${mod}:read"), ${mod}.Module())
\tif w := allowed.Do("GET", "/api/v1/${resource}", nil); w.Code != http.StatusOK {
\t\tt.Fatalf("got %d %s", w.Code, w.Body.String())
\t}
}
`,

    'README.md': `# ${opts.appName}

Dự án khởi tạo từ \`create-webkit-app\` (webkit 1.0). Không chứa bản sao mã khung.

- Backend: \`cmd/server/main.go\`, \`modules/${mod}/\`
- Frontend: \`web/src/main.tsx\`, \`web/src/modules/${mod}/\`
- Plugins: \`plugins/<id>/\` (\`webkit-plugin new <id>\`; \`webkit-plugin sync\` regenerates
  \`cmd/server/plugins_gen.go\`, \`web/src/plugins_gen.ts\`, workspaces, Tailwind globs, \`plugins.lock\`)
- API spec: \`api/${mod}.openapi.yaml\`
- Cấu hình chạy máy cục bộ: \`.env\` (do \`make env\` tạo, không commit)
- Cấu hình triển khai: \`webkit.yaml\`, \`deploy/values.yaml\`

## Chạy lần đầu

\`\`\`sh
${firstRunSetup(opts, appDir)}
make env db migrate
make admin EMAIL=ban@example.com # in ra link mời
make dev-server                  # API ở :8080
make dev-web                     # terminal khác; mở link mời tại http://localhost:5173
\`\`\`

Đổi \`api/*.openapi.yaml\` thì chạy \`make gen-api\`. Khi đổi cổng:

- 5432 (Postgres): sửa phần \`ports\` của \`db\` trong \`compose.yaml\` và \`WEBKIT_DB_URL\` trong \`.env\`.
- 8080 (API): đặt \`WEBKIT_HTTP_ADDR\` trong \`.env\` và chạy \`WEBKIT_API=http://localhost:<cổng> make dev-web\`.
- 5173 (web): sửa \`web/vite.config.ts\` và \`WEBKIT_APP_BASE_URL\` trong \`.env\`.

## Giới hạn hiện tại

- Chưa có Dockerfile. \`deploy/values.yaml\` trỏ image \`ghcr.io/hieunyit/${opts.appName}\` mà bạn phải tự build và đẩy lên; chart OCI ghi trong file đó chưa được publish.
${opts.webkitPath ? '- `go.mod` (`replace`) và `web/package.json` (`file:`) trỏ ra checkout webkit ngoài repo này, nên `.github/workflows/ci.yml` chỉ chạy được khi CI cũng checkout webkit vào đúng đường dẫn đó.\n' : ''}- Test mẫu \`modules/${mod}/module_test.go\` chỉ kiểm quyền của route, không cần database.
`,
  };
}

/** The setup commands of the generated README before \`make env\`: they differ between a local checkout and a release. */
function firstRunSetup(opts, appDir) {
  if (opts.webkitPath) {
    const rel = webkitRel(opts, appDir);
    const q = (p) => (/\s/.test(p) ? `"${p}"` : p);
    return `# một lần, trong checkout webkit: build gói web (dist/ không được commit) và cài dependency của CLI plugin
(cd ${q(`${rel}/web`)} && npm ci && npm run build:libs)
npm ci --prefix ${q(`${rel}/tools/webkit-plugin`)} --ignore-scripts
(cd web && npm install)
go mod tidy`;
  }
  const get = opts.webkitRef ? `go get github.com/hieunyit/webkit@${opts.webkitRef}\n` : '';
  return `(cd web && npm install)          # gói @hieunyit/* ở GitHub Packages: cần token read:packages trong ~/.npmrc
${get}go mod tidy`;
}

export function scaffoldApp(opts) {
  const dir = opts.targetDir;
  if (fs.existsSync(dir) && fs.readdirSync(dir).length > 0) {
    throw new Error(`Target directory "${dir}" already exists and is not empty`);
  }
  const files = buildFiles(opts);
  const created = [];
  for (const [relPath, content] of Object.entries(files)) {
    const absPath = path.join(dir, relPath);
    fs.mkdirSync(path.dirname(absPath), { recursive: true });
    fs.writeFileSync(absPath, content, 'utf8');
    created.push(relPath);
  }
  return created;
}

/** npm range of the @hieunyit/webkit-* packages without --webkit-path, and the release that publishes it. */
export const WEB_RANGE = '^1.0.0';
export const WEB_RELEASE = 'v1.0.0';
/**
 * Are the @hieunyit/webkit-* packages of WEB_RANGE (and webkit-plugin@1) on the npm registry? A git tag does not say
 * so: npm publishing is on hold. The release that publishes them sets this to true (docs/en/RELEASING.md §2).
 */
export const WEB_PUBLISHED = false;

/** Tag of the release in the webkit checkout this tool runs from; null when the tool is not inside a git checkout. */
function localTagExists(tag) {
  const root = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '../..');
  if (!fs.existsSync(path.join(root, '.git'))) return null;
  const r = spawnSync('git', ['-C', root, 'tag', '--list', tag], { encoding: 'utf8' });
  return r.status === 0 ? r.stdout.trim() === tag : null;
}

/**
 * Is the webkit release (the Go module) this app would depend on published? It follows the git tag of the
 * checkout (the state the release-consistency gate checks). A tool installed from the registry has no checkout and
 * counts as published, because it only exists once a release was made.
 */
export function releasePublished(version, tagExists = localTagExists) {
  const found = tagExists(version);
  return found === null ? true : found;
}

/**
 * Gate of the CLI (not of parseArgs/buildFiles): without --webkit-path or --webkit-ref the generated go.mod and
 * package.json point at a release that must exist. Returns { ok, warnings, error }.
 */
export function releaseGate(opts, published = releasePublished(opts.webkitVersion), webPublished = WEB_PUBLISHED) {
  if (opts.webkitPath) return { ok: true, warnings: [] };
  const npm = `the npm packages @hieunyit/webkit-* ${WEB_RANGE} are not published yet`;
  if (opts.webkitRef) {
    // --webkit-ref pins go.mod only: web/package.json still asks npm for @hieunyit/webkit-* WEB_RANGE.
    if (webPublished) return { ok: true, warnings: [] };
    if (opts.allowUnpublished) {
      return { ok: true, warnings: [`--webkit-ref pins go.mod, but ${npm}; npm install in web/ will fail until you provide them (--allow-unpublished)`] };
    }
    return {
      ok: false,
      error:
        `--webkit-ref pins go.mod, but ${npm}, so npm install in web/ would fail.\n` +
        '  Use --webkit-path <webkit checkout> to build against a local checkout,\n' +
        '  or add --allow-unpublished if you provide the web packages yourself.',
    };
  }
  if (published && webPublished) return { ok: true, warnings: [] };
  if (published) {
    if (opts.allowUnpublished) {
      return { ok: true, warnings: [`${npm}; npm install in web/ will fail until you provide them (--allow-unpublished)`] };
    }
    return {
      ok: false,
      error:
        `${npm}, so npm install in web/ would fail.\n` +
        '  Use --webkit-path <webkit checkout> to build against a local checkout,\n' +
        '  or add --allow-unpublished if you provide the web packages yourself.',
    };
  }
  if (opts.allowUnpublished) {
    return { ok: true, warnings: [`webkit ${opts.webkitVersion} is not published; the generated app may not resolve its dependencies (--allow-unpublished)`] };
  }
  return {
    ok: false,
    error:
      `webkit ${opts.webkitVersion} is not published yet (no git tag ${opts.webkitVersion}), so the generated go.mod would not resolve.\n` +
      '  Use --webkit-path <webkit checkout> to build against a local checkout,\n' +
      '  --webkit-ref <commit> for a commit without a tag, or --allow-unpublished if you provide the release yourself.',
  };
}

const HELP = `Usage: create-webkit-app <app-name> [options]

Options:
  --module <name>          first module of the app (default: items)
  --dir <path>             target directory (default: ./<app-name>)
  --go-module <path>       Go module path (default: github.com/hieunyit/<app-name>)
  --base-url <url>         app.base_url (default: https://<app-name>.example.internal)
  --primary <#rrggbb>      brand color (default: #2563eb)
  --owner <@org/team>      CODEOWNERS owner (default: derived from --go-module)
  --webkit-version <tag>   webkit release to depend on (default: v1.1.1)
  --webkit-path <dir>      local webkit checkout: go.mod replace and file: web dependencies (dev/CI).
                           Written relative to the generated files unless --absolute-paths is set.
  --webkit-ref <commit>    webkit commit without a release tag (resolved with go get)
  --allow-unpublished      generate even though the release tag or the npm packages do not exist
  --absolute-paths         write the --webkit-path checkout as an absolute path
  -h, --help               show this help

Without --webkit-path the command exits with code 2 while the release or the npm packages are not published, unless
--allow-unpublished is given. --webkit-ref pins go.mod only, so it needs --allow-unpublished too.
`;

const isDirectRun =
  process.argv[1] && path.resolve(process.argv[1]) === path.resolve(fileURLToPath(import.meta.url));

if (isDirectRun) {
  try {
    const opts = parseArgs(process.argv.slice(2));
    if (opts.help) {
      console.log(HELP);
      process.exit(0);
    }
    const gate = releaseGate(opts);
    if (!gate.ok) {
      console.error(`Error: ${gate.error}`);
      process.exit(2);
    }
    for (const w of gate.warnings) console.error(`Warning: ${w}`);
    const created = scaffoldApp(opts);
    for (const w of opts.warnings) console.error(`Warning: ${w}`);
    console.log(`Created webkit app "${opts.appName}" in ${opts.targetDir} (${created.length} files).`);
  } catch (err) {
    console.error(`Error: ${err.message}`);
    process.exit(1);
  }
}
