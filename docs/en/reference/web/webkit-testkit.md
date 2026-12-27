# webkit-testkit

Tests a module in the real app shell, without a server. Use it with Vitest in a DOM environment and `@testing-library/react`. These are UI tests: they do **not** prove that the server enforces permissions. Write server-side permission tests in Go.

Source: [index.tsx](../../../../web/packages/webkit-testkit/src/index.tsx). A real test: [inventory.testkit.test.tsx](../../../../web/apps/demo/src/inventory.testkit.test.tsx).

## `renderModule(module, options?)`

| Option | Default |
|---|---|
| `path` | `/` (may include a query string) |
| `permissions` | `[]` |
| `user` | `tester@example.com`, state `active` (override field by field) |
| `api` | `{}` (`MockRoutes`) |
| `extraModules` | `[]` |

Returns Testing Library's `RenderResult` plus `history` and `api` (`MockApi`). `api.calls` records every request `{method, path, query, body}`.

## `MockRoutes`

Keys are `"METHOD /path"` or `"/path"`. They match the exact path, or the prefix `path/` and `path:`; the longest key wins. The prefix `/api/v1` is removed before matching. A value is the JSON to return, or a function `({url, method, body})` (`MockHandler`) that returns JSON or a `Response`.

When no key matches: `notifications:count` returns `{unread_count: 0}`, any other `GET` returns `{items: []}`, everything else is `404 not_found`.

`jsonResponse(body, status = 200, headers?)` creates a `Response`; a status ≥ 400 uses `application/problem+json`. `mockApi(routes)` returns `{fetch, calls}` for use on its own with `createApiClient({fetchImpl})`.

```tsx
import { describe, expect, it } from 'vitest';
import { screen, waitFor } from '@testing-library/react';
import { defineModule } from '@hieunyit/webkit-core';
import { jsonResponse, renderModule } from '@hieunyit/webkit-testkit';

const notes = defineModule({
  id: 'notes',
  routes: [{ path: '/notes', page: async () => ({ default: () => <h1>Notes</h1> }), permission: 'note:read' }],
});

describe('notes', () => {
  it('denies the page without permission', async () => {
    renderModule(notes, { path: '/notes' });
    expect(await screen.findByTestId('wk-page-403')).toBeDefined();
  });

  it('renders with permission and survives a failing API', async () => {
    const r = renderModule(notes, {
      path: '/notes',
      permissions: ['note:read'],
      api: { '/notes': () => jsonResponse({ status: 503, code: 'unavailable', title: 'x' }, 503) },
    });
    await waitFor(() => expect(screen.getByRole('heading', { name: 'Notes' })).toBeDefined());
    expect(r.history.location.pathname).toBe('/notes');
  });
});
```

## `checkRoutePermissions(module, {api}?)`

For every route: without the permission it must show the 403 page, with the permission it must not. A `$id` parameter in the path is replaced with `x`. Returns `RoutePermissionCheck[]`: `path`, `permission`, `deniedWithout`, `allowedWith`.

```tsx
import { expect, it } from 'vitest';
import { defineModule } from '@hieunyit/webkit-core';
import { checkRoutePermissions } from '@hieunyit/webkit-testkit';

const notes = defineModule({
  id: 'notes',
  routes: [{ path: '/notes', page: async () => ({ default: () => <p>ok</p> }), permission: 'note:read' }],
});

it('guards every route', async () => {
  for (const r of await checkRoutePermissions(notes)) {
    expect(r.deniedWithout, r.path).toBe(true);
    expect(r.allowedWith, r.path).toBe(true);
  }
});
```

Other types: `RenderModuleOptions`, `RenderModuleResult`.

## Running

In this repo: `cd web && npm test -- <file path>` (run from `web/`; the configuration in [vitest.config.ts](../../../../web/vitest.config.ts) includes the tests inside plugins).

## Common mistakes

- Forgetting `permissions`, so every page is a 403.
- A missing mock key: `GET` returns an empty list and the test cannot find its data. Check `r.api.calls`.
- `renderModule` mounts the module as an always-on module, not through the list of enabled plugins.
