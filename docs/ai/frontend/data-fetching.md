# Lấy dữ liệu, ghi và cache

Một đường duy nhất: client của khung (`useAuth().api`) bọc kiểu từ OpenAPI, cộng TanStack Query. Không gọi `fetch`.

## Client có kiểu

```ts
import { useMemo } from 'react';
import { createTypedClient, useAuth } from '@hieunyit/webkit-core';
import type { paths } from './schema';   // sinh từ api/<id>.openapi.yaml

export function useInventoryApi() {
  const { api } = useAuth();
  return useMemo(() => createTypedClient<paths>(api), [api]);
}
```

Nguồn: [api/client của Inventory](../../../plugins/inventory/frontend/api/client.ts). `GET`/`POST`/`PUT`/`PATCH`/`DELETE(path, { path, query, body, ifMatch, idempotencyKey })` trả thẳng dữ liệu; path, tham số và body đều được TypeScript kiểm. Đổi OpenAPI xong chạy `webkit-plugin sync` để sinh lại kiểu.

Đường dẫn là tương đối với `/api/v1`.

## Client làm sẵn những gì

| Việc | Cách |
|---|---|
| `Csrf-Token` | Tự gắn cho request ghi |
| `Idempotency-Key` | Tự sinh cho POST (trừ `/auth/`). Muốn thử lại cùng một thao tác thì truyền `idempotencyKey` ([`useIdempotencyKey`](form-dialog.md)) |
| `If-Match` | Truyền `ifMatch`. Không truyền thì client dùng ETag đã cache của tài nguyên; form nên truyền tường minh để so đúng bản người dùng thấy |
| PATCH | `Content-Type: application/merge-patch+json` |
| `Accept-Language` | Theo ngôn ngữ đang chọn |
| 429 | Tự chờ `Retry-After` rồi thử lại khi an toàn (GET hoặc có `Idempotency-Key`) |

`api` của plugin không cho đổi trạng thái chung: `setHooks`, `setCsrfToken`, `getCsrfToken`, `setCachedEtag`, `clearEtagCache` ném lỗi.

## Query

```ts
const query = useQuery({
  queryKey: ['tickets', 'list', q, page_token],
  queryFn: () => client.GET('/tickets', { query: { q: q || undefined, page_token: page_token || undefined } }),
});
```

- Key bắt đầu bằng id plugin, gồm **mọi** biến làm đổi kết quả (lọc, sắp xếp, scope, token).
- Mặc định của khung: `retry: false`, `refetchOnWindowFocus: false`, `staleTime: 5000` ([queryClientFactory](../../../web/packages/webkit-app/src/app/queryClientFactory.ts)).
- Mỗi plugin có `QueryClient` riêng; cache bị xoá khi đổi phiên đăng nhập.

## Ghi

```ts
const qc = useQueryClient();
const remove = useMutation({
  mutationFn: (item: Item) => client.DELETE('/tickets/{item_id}', { path: { item_id: item.id }, ifMatch: versionIfMatch(item.version) }),
  onSettled: () => qc.invalidateQueries({ queryKey: ['tickets'] }),
});
```

Mutation không có `onError` và không đặt `meta: { silent: true }` thì shell tự toast lỗi đã dịch. Có `onError` thì bạn chịu trách nhiệm hiển thị. Ghi ngoài `useMutation` (như trong `handleSubmit`) thì tự `try/catch`.

## Lỗi

Mọi lỗi HTTP là `ApiError`: `status`, `code`, `problem`, `requestId`, `retryAfterSeconds`, `etag`, `isNetworkError`. Kiểm bằng `isApiError(err)`; hiển thị bằng `errorText(err)` ([i18n](i18n.md)). Rẽ nhánh theo `code`, không theo message.

## Việc chạy lâu

Server trả job/operation; theo dõi bằng `api.pollOperation(path, { onUpdate, signal })` (chờ 1s, 2s, 4s rồi mỗi 10s). Huỷ bằng `signal` khi component bị gỡ. Import/export có sẵn `ImportWizard` và `ExportDialog` ([bulk-actions](bulk-actions.md)).

## Lỗi hay gặp

- Gọi `useQuery` cho dữ liệu phụ thuộc id mà không có `enabled`.
- Invalidate quá hẹp: sửa một bản ghi nhưng danh sách vẫn cũ.
- Đặt dữ liệu server vào `useState` rồi đồng bộ bằng `useEffect`.
