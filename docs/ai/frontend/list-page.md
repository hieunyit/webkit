# Trang danh sách

Dùng `ListPage<T>` từ `@hieunyit/webkit-ui`. Props gồm `title`, `description`, `searchValue`, `onSearchChange`, `filters`, `tableProps`, `primaryAction`, `secondaryActions`, `hiddenCount`. Dữ liệu và query vẫn thuộc trang. Đồng bộ bộ lọc/phân trang với URL để có thể chia sẻ và quay lại trạng thái.

```tsx
<ListPage<Resource> title={t('resources.title')} searchValue={q}
  onSearchChange={setQ} filters={[{ key: 'env', label: t('resources.env'), value: env,
    options: envOptions, onChange: setEnv }]} tableProps={{
      tableId: 'inventory.resources', data, columns,
      isLoading: query.isLoading, error: query.error,
      onRetry: () => void query.refetch(),
    }} />
```

`tableProps` là `DataTableProps<T>`. Xem định nghĩa trong [DataTable](../../../web/packages/webkit-ui/src/components/DataTable.tsx) và ví dụ thực tế tại [ResourceList](../../../plugins/inventory/frontend/pages/ResourceList.tsx). Dùng `useUrlState`/`useUrlPagination` của `@hieunyit/webkit-app` nếu trạng thái cần nằm trong URL. Khóa query phải bao gồm mọi bộ lọc, scope và token trang. Trạng thái tải/lỗi/rỗng phải được truyền cho bảng đúng API.

Kiểm tra mã và story/test `DataTable` trước khi thêm prop mới. Chạy lint và kiểm tra thao tác tìm kiếm, lọc, phân trang bằng URL.
