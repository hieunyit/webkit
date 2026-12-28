# @hieunyit/webkit-app

**English** · [Tiếng Việt](https://github.com/hieunyit/webkit/blob/master/web/packages/webkit-app/README.vi.md)

The application layer: `createApp` (providers, router, shell), error pages, URL state, bulk actions and import/export. Every webkit application starts from `createApp`.

> **Not published yet.** This package is not on any registry ([release process](https://github.com/hieunyit/webkit/blob/master/docs/en/RELEASING.md)). For now use it inside the repository's `web/` workspace, or through `create-webkit-app --webkit-path <checkout>` (a `file:` dependency).

## Using it in the repository

The package is already linked inside the `web/` workspace. Install and build:

```sh
cd web
npm ci
npm run build:libs
```

Import from the package name `@hieunyit/webkit-app`. The only entry point is `.`; do not import deep paths in `src/`.

Peer dependencies: `react` and `react-dom` (`^18.3.0 || ^19.0.0`). For the CSS setup see [webkit-ui](https://github.com/hieunyit/webkit/blob/master/web/packages/webkit-ui/README.md#css-setup).

## Main exports

| Group | Typical exports |
|---|---|
| Startup | `createApp`, `AppShell`, `GlobalSearchModal` |
| Error pages | `ForbiddenPage`, `NotFoundPage`, `ServerErrorPage`, `OfflinePage`, `MaintenancePage`, `SessionExpiredPage` |
| URL and pagination | `useUrlState`, `useUrlPagination`, `useScopeUrlSync`, `PAGE_SIZE_FIELD` |
| Bulk actions | `useBulkTable` |
| Import/export | `ImportWizard`, `ExportDialog`, `downloadListCsv`, `parseCsv` |
| Error reporting | `installGlobalErrorReporting`, `useOnlineStatus` |

Reference: [webkit-app](https://github.com/hieunyit/webkit/blob/master/docs/en/reference/web/webkit-app.md).

## Example

```tsx
import { createApp } from '@hieunyit/webkit-app';
import { defineModule } from '@hieunyit/webkit-core';
import '@hieunyit/webkit-ui/styles.css';

const hello = defineModule({
  id: 'hello',
  routes: [{ path: '/hello', page: async () => ({ default: () => <h1>Hello</h1> }), permission: 'hello:read' }],
  nav: [{ section: 'main', label: 'Hello', to: '/hello', permission: 'hello:read' }],
});

createApp({ modules: [hello], brand: { name: 'Acme', primaryColor: '#2563eb' } }).mount('#root');
```

The app calls the API at `/api/v1` on the same origin. To run it with a real server, see [getting started](https://github.com/hieunyit/webkit/blob/master/docs/en/getting-started.md).

## See also

- [Web reference index](https://github.com/hieunyit/webkit/blob/master/docs/en/reference/web/README.md)
- [Demo app](https://github.com/hieunyit/webkit/blob/master/web/apps/demo/src/main.tsx)
- Full list of exports: [web/api-surface/webkit-app.api.txt](https://github.com/hieunyit/webkit/blob/master/web/api-surface/webkit-app.api.txt)

MIT license.
