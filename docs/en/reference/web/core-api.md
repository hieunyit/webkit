# webkit-core: API client and errors

Use it to call the webkit API from the browser. The client takes care of CSRF, `If-Match`, `Idempotency-Key`, retries on `429`, and turning errors into `ApiError`. Do not call the webkit API with `fetch` directly, or you lose all of that.

Source: [client.ts](../../../../web/packages/webkit-core/src/api/client.ts), [errors.ts](../../../../web/packages/webkit-core/src/api/errors.ts), [errorText.ts](../../../../web/packages/webkit-core/src/api/errorText.ts), [api/typed.ts](../../../../web/packages/webkit-core/src/api/typed.ts). The HTTP contract: [public API](../../guides/public-api.md).

## Getting a client

In a component, take the shell's client with `useAuth().api`. For a plugin's own endpoints, wrap it with `createTypedClient` and the types generated from the plugin's OpenAPI:

```tsx
import { useMemo } from 'react';
import { createTypedClient, useAuth, type TypedClient } from '@hieunyit/webkit-core';
import type { paths } from '@hieunyit/webkit-core';

export function useTypedApi(): TypedClient<paths> {
  const { api } = useAuth();
  return useMemo(() => createTypedClient<paths>(api), [api]);
}
```

A real plugin uses exactly this pattern with its own `paths`: [client.ts](../../../../plugins/inventory/frontend/api/client.ts).

Outside React (scripts, tests), create a new client:

```tsx
import { createApiClient, isApiError } from '@hieunyit/webkit-core';

export async function countGroups(): Promise<number> {
  const api = createApiClient();
  try {
    const page = await api.GET('/groups', { query: { include_total: true } });
    return page.total_size ?? page.items.length;
  } catch (err) {
    if (isApiError(err) && err.status === 403) return 0;
    throw err;
  }
}
```

## `createApiClient(options?)`

| Option | Default | Meaning |
|---|---|---|
| `baseUrl` | `/api/v1` | API root |
| `fetchImpl` | `fetch` | Replace it in tests |
| `xhrImpl` | `XMLHttpRequest` | Used by `upload` |
| `hooks` | empty | Reactions to session state (below) |

Hooks (change them later with `setHooks`; hooks are merged): `onUnauthenticated` (401), `onReauthRequired` (403 `reauthentication_required`; return `true` to send the request again), `onPrivacyNoticeRequired` (403 `privacy_notice_required`; the same), `onRateLimitWait` (waiting before a retry), `onRateLimited` (out of retries), `onMaintenance` (503 maintenance mode), `getLocale` (the `Accept-Language` value, `vi` by default).

## Methods

| Method | Returns | Notes |
|---|---|---|
| `GET`, `POST`, `PUT`, `PATCH`, `DELETE` | a typed body | Path, query and body are checked against the core OpenAPI |
| `get`, `post`, `patch`, `put`, `delete` | `Promise<T>` | The path type is not checked |
| `requestRaw<T>(path, options)` | `{data, status, etag, requestId, location, replayed}` | When you need response headers |
| `exportCsv(path, query)` | `Promise<string>` | |
| `downloadBlob(path, accept?, options?)` | `{blob, filename}` | `accept` defaults to `*/*` |
| `upload<T>(path, formData, options)` | `Promise<T>` | Has `onProgress`, `signal`, `timeoutMs`, `idempotencyKey`, `method` (`POST`\|`PUT`) |
| `pollOperation(location, options?)` | the final state | Waits 1s, 2s, 4s, then 10s. Stops at `succeeded`, `failed`, `cancelled`, `expired`, `ready`, `committed` |
| `reportClientError(report)` | `Promise<void>` | Never throws |
| `setCsrfToken`, `getCsrfToken`, `getCachedEtag`, `setCachedEtag`, `clearEtagCache`, `getBaseUrl`, `setHooks` | | Used by the core. In a plugin see `pluginApi` |

Request options (`ApiRequestOptions`): `method`, `body`, `query`, `headers`, `ifMatch`, `ifNoneMatch`, `idempotencyKey`, `autoIdempotency`, `background` (does not extend the idle session), `accept`, `signal`, `skipErrorHooks`, `skipReauthHook`, `skipPrivacyHook`, `retryOn429`.

## Automatic behavior

- **CSRF**: adds `Csrf-Token` to same-origin write requests. A new token in a response (`csrf_token`) is picked up automatically.
- **ETag**: the client remembers the ETag of each `GET` (at most 500 paths) and sends `If-Match` by itself for `PATCH`, `PUT`, `DELETE` and `POST` of the form `:action`. When the user has been looking at the data for a while before editing, pass `ifMatch` explicitly, so you do not overwrite a newer version that a background `GET` has just loaded.
- **Idempotency-Key**: generated for `POST`, except when the path contains `/auth/` or `autoIdempotency: false`. To make a second click safe against duplicates, keep the key yourself (`useIdempotencyKey`, [Forms](ui-forms.md)).
- **`PATCH`**: sends `application/merge-patch+json`. A `null` field means delete.
- **429**: retries at most `RATE_LIMIT_MAX_RETRIES` (2) times, waiting at most `RATE_LIMIT_MAX_TOTAL_WAIT_MS` (30000) in total. Only for `GET` or requests with an `Idempotency-Key`.
- **Other origins**: an absolute URL to another origin throws the `TypeError` `Cross-origin URL refused`.
- **Query**: empty values are dropped. `label` repeats the parameter, `attrs` becomes `attrs.<key>`, other arrays are joined with commas (`serializeQuery`).

## Errors

Every error response throws an `ApiError`: `status`, `code`, `problem` (the `problem+json` body), `requestId`, `retryAfterSeconds`, `etag`, `isNetworkError`. A lost connection gives `status: 0`, `code: 'network_error'`. Cancelling with `signal` keeps the `AbortError`.

- `isApiError(err)` narrows the type.
- `ERROR_CODES` and `SSO_ERROR_CODES` list the stable codes. `SsoErrorCode` is the type of the SSO group.
- `parseRetryAfter(header)` turns the `Retry-After` header into seconds.

Show errors by code; do not use the server's English string as the main message:

```tsx
import { describeError, type ErrorTranslate } from '@hieunyit/webkit-core';

export function errorLine(err: unknown, t: ErrorTranslate): string {
  const d = describeError(err, t);
  return d.requestId ? `${d.message} (${d.requestId})` : d.message;
}
```

`describeError` returns `{message, detail?, code?, requestId?}`. Related functions: `errorText`, `describeFieldError` (one element of `errors[]` in a 422), `translateErrorCode`, `canonicalErrorCode` (turns `precondition_failed` into `etag_mismatch`), `setErrorTranslator`, and the types `ErrorTranslate`, `FieldErrorLike`, `DescribedError`. A code with the prefix `mod.code` is translated in the namespace `mod`, key `errors.code`.

## A typed client for your own spec

`createTypedClient<paths>(client)` returns a `TypedClient<paths>` with `GET/POST/PUT/PATCH/DELETE`. `fillPath(template, path)` substitutes and encodes path parameters. Helper types: `HttpMethod`, `PathsFor`, `TypedInit`, `TypedInitFor`, `TypedResponse`.

Choose `createStrictTypedClient(api)` for core endpoints or `createStrictTypedClient<PluginPaths>(api)` for your generated plugin paths. The strict wrapper requires `init` when the operation requires path parameters, query parameters or a body. It uses the same transport and error handling as the existing client.

```ts
import { createStrictTypedClient, type WebkitApiClient } from '@hieunyit/webkit-core';

export function searchScopes(api: WebkitApiClient, kind: string) {
  return createStrictTypedClient(api).GET('/scopes:search', { query: { kind } });
}
```

```tsx
import { fillPath, serializeQuery, generateIdempotencyKey } from '@hieunyit/webkit-core';

export const url = fillPath('/users/{id}', { id: 'a/b' }) + serializeQuery({ q: 'an', label: ['env:prod'] });
export const key = generateIdempotencyKey();
```

## `pluginApi(client)`

Returns a frozen facade for plugins. `setHooks`, `setCsrfToken`, `getCsrfToken`, `setCachedEtag` and `clearEtagCache` throw `api.<name>() belongs to the core and is not available in plugins`. A plugin page already gets this client from `PluginScope`. It is a guard against misuse, not a sandbox: plugin code runs in the same page.

## Types and schemas generated from OpenAPI

- `paths`, `components`, `operations`: types of the core API.
- Zod schemas for request bodies: named `<Name>Schema`, and `<Operation>BodySchema` for operation bodies (for example `CreateSessionBodySchema`). Use them in forms. The full list is in [schema.zod.ts](../../../../web/packages/webkit-core/src/api/schema.zod.ts).
- Convenience types ([types.ts](../../../../web/packages/webkit-core/src/api/types.ts)): `ApiProblem`, `ErrorCode`, `ProblemFieldError`, `Page`, `ListResponse`, `ListQueryParams`, `SessionInfo`, `SessionState`, `UserRef`, `ScopeRef`, `User`, `UserPreferences`, `UserPreferencesPatch`, `PermissionEntry`, `PermissionSource`, `EffectivePermissionsResponse`, `Group`, `GroupMember`, `ServiceAccount`, `ApiToken`, `ApiTokenCreated`, `UserApiToken`, `Role`, `RoleBinding`, `AuditEvent`, `NotificationItem`, `SavedFilter`, `JobItem`, `ImportSession`, `ImportRow`, `ExportJob`, `SsoProviderAdmin`, `IdpGroupMapping`, `ScimToken`, `ScimTokenCreated`, `MfaFactor`, `UserIdentity`, `SearchResultItem`, `AppMeta`, `MetaBanners`, `PrivacyNotice`, `SystemSettings`, `SystemSettingsPatch`, and `SessionSeed`, `UserSeed`, `MetaSeed`, `PreferencesSeed` (preloaded data).
- Client types: `WebkitApiClient`, `ApiClientHooks`, `ApiRequestOptions`, `ApiResult`, `UploadOptions`, `UploadProgress`, `DownloadOptions`.

## Tests

Use `mockApi` from [webkit-testkit](webkit-testkit.md), or pass `fetchImpl`. How the client's own tests run: [vitest.config.ts](../../../../web/vitest.config.ts) and the `*.test.ts` files in the package.

## Common mistakes

- Calling `fetch` directly and getting `403 csrf_failed`.
- Not passing `ifMatch` for a form that stays open for long, and overwriting someone else's change.
- Generating a new `Idempotency-Key` on every click, so a retry creates a duplicate record.
