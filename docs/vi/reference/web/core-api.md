# webkit-core: client API và lỗi

Dùng khi gọi API của webkit từ trình duyệt. Client tự lo CSRF, `If-Match`, `Idempotency-Key`, thử lại khi `429` và đổi lỗi thành `ApiError`. Đừng dùng `fetch` trực tiếp cho API của webkit, vì sẽ mất các việc đó.

Nguồn: [client.ts](../../../../web/packages/webkit-core/src/api/client.ts), [errors.ts](../../../../web/packages/webkit-core/src/api/errors.ts), [errorText.ts](../../../../web/packages/webkit-core/src/api/errorText.ts), [api/typed.ts](../../../../web/packages/webkit-core/src/api/typed.ts). Hợp đồng HTTP: [API công khai](../../guides/public-api.md).

## Lấy client

Trong component, lấy client của shell bằng `useAuth().api`. Với endpoint của plugin, bọc nó bằng `createTypedClient` và kiểu sinh từ OpenAPI của plugin:

```tsx
import { useMemo } from 'react';
import { createTypedClient, useAuth, type TypedClient } from '@hieunyit/webkit-core';
import type { paths } from '@hieunyit/webkit-core';

export function useTypedApi(): TypedClient<paths> {
  const { api } = useAuth();
  return useMemo(() => createTypedClient<paths>(api), [api]);
}
```

Plugin thật dùng đúng mẫu này với `paths` của chính nó: [client.ts](../../../../plugins/inventory/frontend/api/client.ts).

Ngoài React (script, test), tạo client mới:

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

| Tuỳ chọn | Mặc định | Ý nghĩa |
|---|---|---|
| `baseUrl` | `/api/v1` | Gốc API |
| `fetchImpl` | `fetch` | Thay khi test |
| `xhrImpl` | `XMLHttpRequest` | Dùng cho `upload` |
| `hooks` | rỗng | Phản ứng với trạng thái phiên (bảng dưới) |

Hook (đổi sau bằng `setHooks`, các hook được gộp): `onUnauthenticated` (401), `onReauthRequired` (403 `reauthentication_required`; trả `true` thì gửi lại request), `onPrivacyNoticeRequired` (403 `privacy_notice_required`; tương tự), `onRateLimitWait` (đang chờ để thử lại), `onRateLimited` (hết lượt thử), `onMaintenance` (503 chế độ bảo trì), `getLocale` (giá trị `Accept-Language`, mặc định `vi`).

## Phương thức

| Phương thức | Trả về | Ghi chú |
|---|---|---|
| `GET`, `POST`, `PUT`, `PATCH`, `DELETE` | body đã gõ kiểu | Kiểm đường dẫn, query, body theo OpenAPI của lõi |
| `get`, `post`, `patch`, `put`, `delete` | `Promise<T>` | Không kiểm kiểu đường dẫn |
| `requestRaw<T>(path, options)` | `{data, status, etag, requestId, location, replayed}` | Khi cần header phản hồi |
| `exportCsv(path, query)` | `Promise<string>` | |
| `downloadBlob(path, accept?, options?)` | `{blob, filename}` | `accept` mặc định `*/*` |
| `upload<T>(path, formData, options)` | `Promise<T>` | Có `onProgress`, `signal`, `timeoutMs`, `idempotencyKey`, `method` (`POST`\|`PUT`) |
| `pollOperation(location, options?)` | trạng thái cuối | Nghỉ 1s, 2s, 4s rồi 10s. Dừng ở `succeeded`, `failed`, `cancelled`, `expired`, `ready`, `committed` |
| `reportClientError(report)` | `Promise<void>` | Không bao giờ ném lỗi |
| `setCsrfToken`, `getCsrfToken`, `getCachedEtag`, `setCachedEtag`, `clearEtagCache`, `getBaseUrl`, `setHooks` | | Dùng trong lõi. Trong plugin xem `pluginApi` |

Tuỳ chọn của request (`ApiRequestOptions`): `method`, `body`, `query`, `headers`, `ifMatch`, `ifNoneMatch`, `idempotencyKey`, `autoIdempotency`, `background` (không gia hạn phiên idle), `accept`, `signal`, `skipErrorHooks`, `skipReauthHook`, `skipPrivacyHook`, `retryOn429`.

## Hành vi tự động

- **CSRF**: gắn `Csrf-Token` cho request ghi cùng origin. Token mới trong phản hồi (`csrf_token`) được nhận tự động.
- **ETag**: client nhớ ETag của `GET` (tối đa 500 đường dẫn) và tự gửi `If-Match` cho `PATCH`, `PUT`, `DELETE` và `POST` dạng `:action`. Khi sửa dữ liệu người dùng đã xem lâu, truyền `ifMatch` rõ ràng để không ghi đè bản mới hơn mà một lần `GET` nền vừa nạp.
- **Idempotency-Key**: tự sinh cho `POST`, trừ đường dẫn chứa `/auth/` hoặc khi `autoIdempotency: false`. Muốn bấm lại không tạo hai bản ghi, tự giữ khoá (`useIdempotencyKey`, [Form](ui-forms.md)).
- **`PATCH`**: gửi `application/merge-patch+json`. Trường `null` nghĩa là xoá.
- **429**: tự thử lại tối đa `RATE_LIMIT_MAX_RETRIES` (2) lần, tổng chờ tối đa `RATE_LIMIT_MAX_TOTAL_WAIT_MS` (30000). Chỉ với `GET` hoặc request có `Idempotency-Key`.
- **Origin khác**: URL tuyệt đối sang origin khác ném `TypeError` `Cross-origin URL refused`.
- **Query**: bỏ giá trị rỗng. `label` lặp lại tham số, `attrs` thành `attrs.<key>`, mảng khác nối bằng dấu phẩy (`serializeQuery`).

## Lỗi

Mọi phản hồi lỗi ném `ApiError`: `status`, `code`, `problem` (body `problem+json`), `requestId`, `retryAfterSeconds`, `etag`, `isNetworkError`. Mất mạng cho `status: 0`, `code: 'network_error'`. Huỷ bằng `signal` giữ nguyên `AbortError`.

- `isApiError(err)` thu hẹp kiểu.
- `ERROR_CODES` và `SSO_ERROR_CODES` liệt kê mã ổn định. `SsoErrorCode` là kiểu của nhóm SSO.
- `parseRetryAfter(header)` đổi header `Retry-After` thành số giây.

Hiển thị lỗi theo mã, không hiển thị chuỗi tiếng Anh của server làm thông báo chính:

```tsx
import { describeError, type ErrorTranslate } from '@hieunyit/webkit-core';

export function errorLine(err: unknown, t: ErrorTranslate): string {
  const d = describeError(err, t);
  return d.requestId ? `${d.message} (${d.requestId})` : d.message;
}
```

`describeError` trả `{message, detail?, code?, requestId?}`. Hàm liên quan: `errorText`, `describeFieldError` (một phần tử của `errors[]` trong 422), `translateErrorCode`, `canonicalErrorCode` (đổi `precondition_failed` thành `etag_mismatch`), `setErrorTranslator`, kiểu `ErrorTranslate`, `FieldErrorLike`, `DescribedError`. Mã có tiền tố `mod.code` được dịch trong namespace `mod`, khoá `errors.code`.

## Client có kiểu cho spec của bạn

`createTypedClient<paths>(client)` trả `TypedClient<paths>` với `GET/POST/PUT/PATCH/DELETE`. `fillPath(template, path)` thay và mã hoá tham số đường dẫn. Kiểu phụ: `HttpMethod`, `PathsFor`, `TypedInit`, `TypedInitFor`, `TypedResponse`.

Dùng `createStrictTypedClient(api)` cho endpoint lõi hoặc `createStrictTypedClient<PluginPaths>(api)` với kiểu đường dẫn sinh từ spec của plugin. Wrapper yêu cầu `init` khi operation có tham số đường dẫn, tham số query hoặc body bắt buộc. Nó dùng chung transport và cách xử lý lỗi với client hiện tại.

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

Trả một mặt tiền đóng băng cho plugin. `setHooks`, `setCsrfToken`, `getCsrfToken`, `setCachedEtag`, `clearEtagCache` ném `api.<name>() belongs to the core and is not available in plugins`. Trang plugin nhận client này sẵn từ `PluginScope`. Đây là rào chống dùng nhầm, không phải sandbox: mã plugin chạy chung trang.

## Kiểu và schema sinh từ OpenAPI

- `paths`, `components`, `operations`: kiểu của API lõi.
- Schema zod cho body request: tên dạng `<Tên>Schema`, body thao tác dạng `<Thao tác>BodySchema` (ví dụ `CreateSessionBodySchema`). Dùng cho form. Danh sách đầy đủ ở [schema.zod.ts](../../../../web/packages/webkit-core/src/api/schema.zod.ts).
- Kiểu tiện dụng ([types.ts](../../../../web/packages/webkit-core/src/api/types.ts)): `ApiProblem`, `ErrorCode`, `ProblemFieldError`, `Page`, `ListResponse`, `ListQueryParams`, `SessionInfo`, `SessionState`, `UserRef`, `ScopeRef`, `User`, `UserPreferences`, `UserPreferencesPatch`, `PermissionEntry`, `PermissionSource`, `EffectivePermissionsResponse`, `Group`, `GroupMember`, `ServiceAccount`, `ApiToken`, `ApiTokenCreated`, `UserApiToken`, `Role`, `RoleBinding`, `AuditEvent`, `NotificationItem`, `SavedFilter`, `JobItem`, `ImportSession`, `ImportRow`, `ExportJob`, `SsoProviderAdmin`, `IdpGroupMapping`, `ScimToken`, `ScimTokenCreated`, `MfaFactor`, `UserIdentity`, `SearchResultItem`, `AppMeta`, `MetaBanners`, `PrivacyNotice`, `SystemSettings`, `SystemSettingsPatch`, và `SessionSeed`, `UserSeed`, `MetaSeed`, `PreferencesSeed` (dữ liệu nạp sẵn).
- Kiểu của client: `WebkitApiClient`, `ApiClientHooks`, `ApiRequestOptions`, `ApiResult`, `UploadOptions`, `UploadProgress`, `DownloadOptions`.

## Test

Dùng `mockApi` của [webkit-testkit](webkit-testkit.md) hoặc truyền `fetchImpl`. Cách chạy test của client: [vitest.config.ts](../../../../web/vitest.config.ts) và các file `*.test.ts` trong gói.

## Lỗi hay gặp

- Gọi `fetch` trực tiếp rồi nhận `403 csrf_failed`.
- Không truyền `ifMatch` cho form mở lâu, nên ghi đè thay đổi của người khác.
- Sinh `Idempotency-Key` mới cho mỗi lần bấm, nên thử lại tạo bản ghi trùng.
