# Trang chi tiết

Dùng `DetailPage` khi một bản ghi cần URL riêng: chia sẻ link, nhiều phần, lịch sử. Nếu chỉ sửa vài trường, một [hộp thoại](form-dialog.md) mở từ danh sách là đủ (Inventory làm vậy).

## Đăng ký route có tham số

Tham số viết `$tên`:

```ts
routes: [
  { path: '/tickets', page: () => import('./pages/ListPage'), permission: 'tickets:read' },
  { path: '/tickets/$ticketId', page: () => import('./pages/DetailPage'), permission: 'tickets:read' },
],
```

Trang đọc tham số bằng `useParams` của `@tanstack/react-router`. Plugin phải khai gói này trong `frontend/package.json`, nếu không ESLint từ chối import:

```json
"peerDependencies": { "@tanstack/react-router": "^1.93.2" }
```

Hai route chỉ khác tên tham số (`/a/$id` và `/a/$rid`) bị coi là trùng.

## Ví dụ đầy đủ

```tsx
import { useMemo } from 'react';
import { useQuery } from '@tanstack/react-query';
import { useNavigate, useParams } from '@tanstack/react-router';
import { useTranslation } from 'react-i18next';
import { createTypedClient, useAuth } from '@hieunyit/webkit-core';
import { DetailPage, DetailPageFallback } from '@hieunyit/webkit-ui';
import type { paths } from '../api/schema';

export default function TicketDetail() {
  const { t } = useTranslation('tickets');
  const { api } = useAuth();
  const client = useMemo(() => createTypedClient<paths>(api), [api]);
  const { ticketId } = useParams({ strict: false }) as { ticketId: string };
  const navigate = useNavigate();
  const back = () => void navigate({ to: '/tickets' });

  const query = useQuery({
    queryKey: ['tickets', 'detail', ticketId],
    queryFn: () => client.GET('/tickets/{item_id}', { path: { item_id: ticketId } }),
  });

  const item = query.data;
  if (!item) {
    return <DetailPageFallback onBack={back} isLoading={query.isLoading} error={query.error} onRetry={() => void query.refetch()} />;
  }
  return (
    <DetailPage title={item.name} copyableId={item.id} onBack={back}>
      <dl>
        <dt>{t('fields.status')}</dt>
        <dd>{t(`status.${item.status}`)}</dd>
      </dl>
    </DetailPage>
  );
}
```

Query key `detail` và `list` cùng bắt đầu bằng `['tickets']`, nên một lần `invalidateQueries({ queryKey: ['tickets'] })` sau khi ghi làm mới cả hai.

## Props

`DetailPage` ([PageTemplates](../../../web/packages/webkit-ui/src/templates/PageTemplates.tsx)):

| Prop | Ý nghĩa |
|---|---|
| `title`, `subtitle`, `avatar`, `statusBadge`, `banner` | Phần đầu trang |
| `onBack`, `backLabel` | Nút quay lại (bắt buộc có `onBack`) |
| `copyableId` | Nút "Sao chép ID"; id không hiện trên trang |
| `actions`, `aside` | Nút thao tác và cột phụ |
| `children` hoặc `tabs` | Một phần, hoặc nhiều tab (`TabItem[]`); `activeTab`, `onTabChange` để giữ tab trên URL |
| `history` | `{ events, isLoading, error, onRetry, actionLabel }`: dòng thời gian audit |

`history` không tự tải. Chỉ truyền khi người xem được phép đọc các sự kiện đó và bạn có API trả chúng.

`DetailPageFallback`: `onBack`, `backLabel?`, `isLoading`, `error?`, `onRetry?`.

## Loading, 404, 403, lỗi

`DetailPageFallback` dùng cùng thứ tự với bảng: 403 `permission_denied` → đang tải → lỗi (dịch theo `code`, kèm `request_id`). Nút quay lại luôn có. Server trả 404 cho cả bản ghi không tồn tại và bản ghi ngoài scope của người xem; đừng đổi thành 403 ở UI.

Kiểm `!item` thay vì `query.isLoading`: khi refetch lỗi mà vẫn còn dữ liệu cũ, trang không nhảy về màn hình lỗi.

## Sau khi ghi

- Gửi `If-Match` từ `item.version` ([form](form-dialog.md)).
- Invalidate query rồi để trang tự tải bản mới.
- Sau khi xoá: `navigate` về danh sách **trước**, rồi invalidate, để trang không tải lại bản ghi đã xoá.

## Kiểm thử

```tsx
const r = renderModule(tickets, { path: '/tickets/t1', permissions: ['tickets:read'], api: { '/tickets/t1': item } });
expect(await r.findByText('Printer')).toBeTruthy();
```

`checkRoutePermissions` thay `$ticketId` bằng `x` khi kiểm 403. Kiểm thêm: mở URL trực tiếp, đổi id, bản ghi bị xoá.
