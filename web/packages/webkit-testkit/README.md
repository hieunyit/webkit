# @hieunyit/webkit-testkit

**English** · [Tiếng Việt](https://github.com/hieunyit/webkit/blob/master/web/packages/webkit-testkit/README.vi.md)

Frontend test tools: render a module in the real app shell with fake permissions and a fake API, and check that every route is blocked without its permission. For tests only. It does not replace server-side permission tests.

> **Not published yet.** This package is not on any registry ([release process](https://github.com/hieunyit/webkit/blob/master/docs/en/RELEASING.md)). For now use it inside the repository's `web/` workspace, or through `create-webkit-app --webkit-path <checkout>` (a `file:` dependency).

## Using it in the repository

The package is already linked inside the `web/` workspace. Install and build:

```sh
cd web
npm ci
npm run build:libs
```

Import from the package name `@hieunyit/webkit-testkit`. The only entry point is `.`; do not import deep paths in `src/`.

Peer dependencies: `react`, `react-dom` (`^18.3.0 || ^19.0.0`), `@testing-library/react` (`^16.1.0`). The test environment needs a DOM (this repository uses Vitest + jsdom).

## Exports

| Export | What it does |
|---|---|
| `renderModule` | Renders a module with fake permissions and a fake API |
| `checkRoutePermissions` | Checks the 403 of every route |
| `mockApi`, `jsonResponse` | A fake `fetch` and fake responses |
| Types | `MockRoutes`, `MockHandler`, `MockApi`, `RenderModuleOptions`, `RenderModuleResult`, `RoutePermissionCheck` |

Reference: [webkit-testkit](https://github.com/hieunyit/webkit/blob/master/docs/en/reference/web/webkit-testkit.md).

## Example

```tsx
import { expect, it } from 'vitest';
import { screen } from '@testing-library/react';
import { defineModule } from '@hieunyit/webkit-core';
import { renderModule } from '@hieunyit/webkit-testkit';

const notes = defineModule({
  id: 'notes',
  routes: [{ path: '/notes', page: async () => ({ default: () => <h1>Notes</h1> }), permission: 'note:read' }],
});

it('denies the page without permission', async () => {
  renderModule(notes, { path: '/notes' });
  expect(await screen.findByTestId('wk-page-403')).toBeDefined();
});
```

To run it in the repository: `cd web && npm test -- <file path>`.

## See also

- [The real test of the inventory plugin](https://github.com/hieunyit/webkit/blob/master/web/apps/demo/src/inventory.testkit.test.tsx)
- Full list of exports: [web/api-surface/webkit-testkit.api.txt](https://github.com/hieunyit/webkit/blob/master/web/api-surface/webkit-testkit.api.txt)

MIT license.
