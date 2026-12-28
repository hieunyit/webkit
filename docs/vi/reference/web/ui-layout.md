# webkit-ui: template trang và bố cục

Dùng template trước khi tự ghép layout: chúng đã có tiêu đề, trạng thái, phím tắt và cảnh báo thay đổi chưa lưu. Nguồn: [PageTemplates.tsx](../../../../web/packages/webkit-ui/src/templates/PageTemplates.tsx), [LayoutPrimitives.tsx](../../../../web/packages/webkit-ui/src/templates/LayoutPrimitives.tsx). Story: [GoldenPatterns](../../../../web/packages/webkit-ui/src/stories/GoldenPatterns.stories.tsx), [HubPage](../../../../web/packages/webkit-ui/src/stories/HubPage.stories.tsx), [LayoutPrimitives](../../../../web/packages/webkit-ui/src/stories/LayoutPrimitives.stories.tsx).

| Trang cần | Dùng |
|---|---|
| Danh sách có lọc, tìm, phân trang | `ListPage` |
| Một đối tượng | `DetailPage` |
| Sửa trên cả trang | `FormPage` |
| Sửa trong hộp thoại | `FormDialog` |
| Nhiều danh sách theo tab | `HubPage` |
| Nhiều bước | `Wizard` |
| Khu cài đặt có menu trái | `SettingsLayout` |

## `ListPage<T extends {id: string}>`

| Prop | Ý nghĩa |
|---|---|
| `title?`, `description?`, `headingLevel?` (1\|2) | Phần đầu trang |
| `primaryAction?`, `secondaryActions?` | Nút ở đầu trang |
| `searchValue?`, `onSearchChange?`, `searchPlaceholder?`, `searchDebounceMs?` (0) | Ô tìm; phím `/` đưa con trỏ vào ô |
| `filters?` (`ListFilter[]`) | Bộ lọc chọn một: `key`, `label`, `value` (`''` là tắt), `options` (`{value, label, group?}`), `onChange`, `valueLabel?` |
| `filterControls?`, `filterChips?` (`FilterChip[]`), `onClearAllFilters?` | Bộ lọc tự vẽ |
| `savedFilters?`, `onApplySavedFilter?`, `onSaveFilter?(name)` | Bộ lọc đã lưu |
| `clientSide?` (`false`) | Lọc trên dữ liệu đã nạp, chỉ khi nạp đủ mọi dòng |
| `tableProps` (bắt buộc) | Prop của [`DataTable`](ui-data.md#datatable) |
| `hiddenCount?` | Số dòng bị ẩn vì thiếu quyền |

Ví dụ đầy đủ với URL state, tạo mới và bulk: [ResourceList.tsx](../../../../plugins/inventory/frontend/pages/ResourceList.tsx). Bản rút gọn:

```tsx
import { useState } from 'react';
import { Button, ListPage } from '@hieunyit/webkit-ui';

type Note = { id: string; title: string };

export function NotesList({ rows, loading }: { rows: Note[]; loading: boolean }) {
  const [q, setQ] = useState('');
  return (
    <ListPage<Note>
      title="Ghi chú"
      searchValue={q}
      onSearchChange={setQ}
      clientSide
      primaryAction={<Button>Thêm ghi chú</Button>}
      tableProps={{
        tableId: 'notes.list',
        data: rows,
        columns: [{ accessorKey: 'title', header: 'Tiêu đề' }],
        isLoading: loading,
      }}
    />
  );
}
```

## `DetailPage`

Prop: `title` (bắt buộc), `subtitle?`, `onBack?`, `backLabel?`, `copyableId?`, `avatar?`, `statusBadge?`, `banner?`, `actions?`, `aside?`, `children?`, `tabs?` (`TabItem[]`) cùng `activeTab?`/`onTabChange?`, và `history?` (`{events, isLoading?, error?, onRetry?, actionLabel?}`, `events` là `AuditEvent[]`).

`DetailPageFallback` (`isLoading`, `error?`, `onBack`, `backLabel?`, `onRetry?`) vẽ trạng thái đang tải hoặc lỗi trước khi có đối tượng. `BackButton` (`onClick`, `label?`).

```tsx
import { Button, DetailPage, DetailPageFallback, StatusDot } from '@hieunyit/webkit-ui';

export function NoteDetail(props: { title?: string; isLoading: boolean; error?: unknown; onBack: () => void }) {
  if (!props.title) return <DetailPageFallback isLoading={props.isLoading} error={props.error} onBack={props.onBack} />;
  return (
    <DetailPage
      title={props.title}
      onBack={props.onBack}
      statusBadge={<StatusDot tone="success">Đang dùng</StatusDot>}
      actions={<Button variant="outline">Sửa</Button>}
    >
      <p>Nội dung</p>
    </DetailPage>
  );
}
```

## `FormDialog` và `FormPage`

Cả hai nhận `onSubmit` (sự kiện form, thường là `form.handleSubmit(...)`), `isSubmitting?`, `isDirty?`, `submitLabel?`, `submitDisabled?`, `conflict?` (kết quả [`useConflict412`](ui-forms.md#xung-đột-phiên-bản-412)).

- `FormDialog` thêm `open`, `onClose`, `title`, `description?`, `footerHint?`, `size?` (`md`), `maxWidthClass?`. Đóng khi còn thay đổi thì hỏi xác nhận.
- `FormPage` thêm `title`, `description?`, `headingLevel?`, `onCancel?`, `banner?`, `footerStart?`.

Ví dụ form ở [trang Form](ui-forms.md#form-với-zod-và-lỗi-422).

## `HubPage`

`title`, `description?`, `actions?`, `tabs` (`HubTab[]`: `TabItem` thêm `actions?`), `activeTab`, `onTabChange`, `detail?`. Giữ `activeTab` trên URL bằng [`useUrlState`](webkit-app.md#url-state).

```tsx
import { useState } from 'react';
import { HubPage } from '@hieunyit/webkit-ui';

export function AccessHub() {
  const [tab, setTab] = useState('users');
  return (
    <HubPage
      title="Truy cập"
      activeTab={tab}
      onTabChange={setTab}
      tabs={[
        { id: 'users', label: 'Người dùng', content: <p>…</p> },
        { id: 'groups', label: 'Nhóm', badge: 3, content: <p>…</p> },
      ]}
    />
  );
}
```

## `Wizard`

`steps` (`WizardStep[]`), `onFinish`, `onCancel?`, `isFinishing?`, `title?`, `description?`, `headerAction?`. Mỗi bước: `id`, `title`, `description?`, `content`, `canProceed?`, `nextLabel?`, `footerExtra?`, `bare?`.

```tsx
import { useState } from 'react';
import { Input, Wizard } from '@hieunyit/webkit-ui';

export function CreateWizard({ onDone }: { onDone: () => void }) {
  const [name, setName] = useState('');
  return (
    <Wizard
      title="Tạo mới"
      onFinish={onDone}
      steps={[
        { id: 'name', title: 'Tên', canProceed: name.trim() !== '', content: <Input value={name} onChange={(e) => setName(e.target.value)} /> },
        { id: 'review', title: 'Xem lại', content: <p>{name}</p> },
      ]}
    />
  );
}
```

## `SettingsLayout`

`title`, `navItems` (`SettingsNavItem[]`: `id`, `label`, `icon?`, `active?`, `onClick?`, `to?`), `children`. Layout không tự điều hướng theo `to`; làm điều hướng trong `onClick`.

## Khung trang

- `PageContainer` (`children`, `className?`): lề và bề rộng chuẩn.
- `PageHeader` (`title`, `description?`, `actions?`, `headingLevel?` 1\|2\|3, `className?`).

```tsx
import { Button, PageContainer, PageHeader } from '@hieunyit/webkit-ui';

export function Plain() {
  return (
    <PageContainer>
      <PageHeader title="Báo cáo" description="Số liệu tháng này" actions={<Button>Xuất</Button>} />
    </PageContainer>
  );
}
```

## Kiểu props

`ListPageProps`, `ListFilterOption`, `DetailPageProps`, `FormPageProps`, `FormDialogProps`, `HubPageProps`, `WizardProps`, `PageHeaderProps`.
