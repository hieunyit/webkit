# Widget dashboard và số liệu

Widget là component nhỏ plugin đặt lên trang chủ qua slot `home.widgets`. Số liệu nên lấy từ [dataset](../backend/datasets.md): server đã kiểm quyền và scope, và dataset đó cũng dùng được trong trang báo cáo.

## Đăng ký

```ts
slots: {
  'home.widgets': [{ id: 'tickets-approval', permission: 'tickets:read', component: () => import('./slots/ApprovalSummary') }],
},
```

Trong `plugin.yaml` thêm `slots: [home.widgets]` và `datasets: [tickets.tickets]` dưới `capabilities`.

## Component

```tsx
import { useQuery } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import { useAuth } from '@hieunyit/webkit-core';
import { Card, CardContent, CardHeader, CardTitle, DataRegion } from '@hieunyit/webkit-ui';

export default function ApprovalSummary() {
  const { t } = useTranslation('tickets');
  const { api } = useAuth();
  const query = useQuery({
    queryKey: ['tickets', 'approval-summary'],
    staleTime: 60_000,
    queryFn: () =>
      api.POST('/datasets/{dataset_id}:query', {
        path: { dataset_id: 'tickets.tickets' },
        body: { group_by: ['approval_state'], filters: [{ field: 'status', op: 'eq', values: ['active'] }] },
      }),
    select: (r) => r.rows.map(([state, count]) => ({ state: String(state), count: Number(count) })),
  });
  return (
    <Card>
      <CardHeader><CardTitle>{t('report.title')}</CardTitle></CardHeader>
      <CardContent>
        <DataRegion isLoading={query.isLoading} error={query.error} isEmpty={query.data?.length === 0}
          onRetry={() => void query.refetch()} compact>
          <ul>
            {query.data?.map((r) => (
              <li key={r.state}>{t(`approval.states.${r.state}`)}: {r.count}</li>
            ))}
          </ul>
        </DataRegion>
      </CardContent>
    </Card>
  );
}
```

`rows` là mảng theo thứ tự cột: các `group_by` trước, rồi các chỉ số. Mẫu trong Inventory: [ResourcesSummary](../../../plugins/inventory/frontend/slots/ResourcesSummary.tsx).

## Trạng thái

`DataRegion` chọn theo thứ tự: 403 → đang tải → lỗi → rỗng → nội dung. `compact` dùng cho ô nhỏ. Widget luôn phải tự sống được: nó có ranh giới lỗi riêng, nhưng đừng để nó ném lỗi khi dữ liệu rỗng.

Đặt `permission` trên contribution để không tải widget cho người không có quyền.

## Biểu đồ

Không có component biểu đồ trong `@hieunyit/webkit-ui`. Trang báo cáo của khung có sẵn biểu đồ cho mọi dataset đã đăng ký, nên khai dataset là thường đủ. Nếu widget cần biểu đồ riêng, khai thư viện trong `package.json` của plugin và cân nhắc kích thước bundle (`npm --prefix web run check:budget`).

## Kiểm thử

Dùng `renderModule` cho route. Với widget, test component hoặc dữ liệu `select` riêng; phía server test dataset ([ví dụ báo cáo](../examples/reporting.md)).
