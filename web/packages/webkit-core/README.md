# @hieunyit/webkit-core

**English** · [Tiếng Việt](https://github.com/hieunyit/webkit/blob/master/web/packages/webkit-core/README.vi.md)

The part of the webkit frontend that has no UI: API client, session, permissions, modules, i18n and user preferences. You need it for any screen that calls the webkit API.

> **Not published yet.** This package is not on any registry ([release process](https://github.com/hieunyit/webkit/blob/master/docs/en/RELEASING.md)). For now use it inside the repository's `web/` workspace, or through `create-webkit-app --webkit-path <checkout>` (a `file:` dependency).

## Using it in the repository

The package is already linked inside the `web/` workspace. Install and build:

```sh
cd web
npm ci
npm run build:libs
```

Import from the package name `@hieunyit/webkit-core`. The only entry point is `.`; do not import deep paths in `src/`.

Peer dependencies: `react` and `react-dom` (`^18.3.0 || ^19.0.0`).

## Main exports

| Group | Typical exports | Reference |
|---|---|---|
| API and errors | `createApiClient`, `createTypedClient`, `ApiError`, `describeError`, the `paths` type, zod schemas | [core-api](https://github.com/hieunyit/webkit/blob/master/docs/en/reference/web/core-api.md) |
| Session, permissions, theme, i18n, preferences | `useAuth`, `usePermission`, `Can`, `useTheme`, `formatDateTime`, `usePreferenceActions` | [core-session](https://github.com/hieunyit/webkit/blob/master/docs/en/reference/web/core-session.md) |
| Modules, plugins, slots, bulk actions | `defineModule`, `loadPlugins`, `Slot`, `defineBulkAction`, `batchItems` | [core-modules](https://github.com/hieunyit/webkit/blob/master/docs/en/reference/web/core-modules.md) |

## Example

A module with one page that reads the list of groups with the session's client. The permission on the route only controls the UI; the server still checks.

```tsx
import { useEffect, useState } from 'react';
import { defineModule, describeError, useAuth } from '@hieunyit/webkit-core';

function GroupsPage() {
  const { api } = useAuth();
  const [names, setNames] = useState<string[]>([]);
  const [error, setError] = useState('');

  useEffect(() => {
    api
      .GET('/groups')
      .then((page) => setNames(page.items.map((g) => g.name)))
      .catch((err: unknown) => setError(describeError(err, (key) => key).message));
  }, [api]);

  if (error) return <p role="alert">{error}</p>;
  return <ul>{names.map((n) => <li key={n}>{n}</li>)}</ul>;
}

export default defineModule({
  id: 'group_names',
  routes: [{ path: '/group-names', page: async () => ({ default: GroupsPage }), permission: 'group:read' }],
});
```

## See also

- [Web reference index](https://github.com/hieunyit/webkit/blob/master/docs/en/reference/web/README.md)
- [Public API](https://github.com/hieunyit/webkit/blob/master/docs/en/guides/public-api.md)
- Full list of exports: [web/api-surface/webkit-core.api.txt](https://github.com/hieunyit/webkit/blob/master/web/api-surface/webkit-core.api.txt)

MIT license.
