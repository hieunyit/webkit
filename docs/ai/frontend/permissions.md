# Quyền ở giao diện

UI chỉ **hướng dẫn** người dùng. Server quyết định: mọi route backend phải tự kiểm quyền ([quyền backend](../backend/permissions.md)). Ẩn nút không phải là bảo vệ.

## Bốn chỗ khai quyền

| Chỗ | Cách |
|---|---|
| Route | `permission: 'x:y'` hoặc `public: true` (mọi người đã đăng nhập). Thiếu cả hai là lỗi |
| Nav | Giống route. Không đủ quyền thì mục bị ẩn |
| Slot | `permission?` trên contribution |
| Nút, cột, phần trang | `usePermission` hoặc `<Can>` |

## API

```ts
const { allowed, isLoading, missingPermission, scope } = usePermission('resource:write', scopeId);
const { permissions, scopedPermissions, hasPermission, refreshPermissions, isLoading, isError } = usePermissions();
useHasAnyPermission([...]); useHasAllPermissions([...]);
```

```tsx
<Can permission="resource:write" scope={scopeId} fallback={null}>
  <Button>{t('resources.edit')}</Button>
</Can>
```

Nguồn: [PermissionContext](../../../web/packages/webkit-core/src/permissions/PermissionContext.tsx).

- Quyền tải từ `GET /me/permissions`.
- Không truyền `scope` thì dùng scope đang chọn trên topbar (`useAuth().scope`).
- `hasPermission(undefined)` trả `true`; quyền `*` khớp mọi quyền.
- Trên bản ghi thuộc một scope cụ thể, truyền scope **của bản ghi**, không phải scope đang chọn.

## Đang tải không phải bị từ chối

Khi `isLoading`, `allowed` chưa phải kết luận. Đừng chuyển hướng hay hiện "không có quyền" lúc này. Khoá nút là đủ.

## Cái người dùng thấy

| Tình huống | Kết quả |
|---|---|
| Đang tải quyền | Khung tải |
| Mở route không đủ quyền | Trang 403 (`data-testid="wk-page-403"`) |
| Không tải được danh sách quyền | Trang lỗi máy chủ, không phải 403 |
| Request bị từ chối | 403 `permission_denied` kèm `required_permission`; bảng và `DataRegion` tự hiện |

Nút bị khoá nên nói lý do: `<Button disabledReason={t('requiresWrite')}>`.

## Ba lớp quyền khác nhau

1. **Capability** của plugin (`plugin.yaml`): plugin được dùng gì. Người vận hành duyệt.
2. **Permission** của người dùng: role cấp.
3. **Scope**: permission đó áp cho phần dữ liệu nào.

Thiếu capability không làm ẩn nút; nó làm plugin không chạy ([vòng đời](../backend/plugin-lifecycle.md)).

## Kiểm thử

```tsx
import { checkRoutePermissions, renderModule } from '@hieunyit/webkit-testkit';

it('every route is 403 without its permission', async () => {
  for (const r of await checkRoutePermissions(tickets, { api: { '/tickets': { items: [] } } })) {
    expect(r.deniedWithout, r.path).toBe(true);
    expect(r.allowedWith, r.path).toBe(true);
  }
});

it('hides approve without tickets:approve', async () => {
  const r = renderModule(tickets, { path: '/tickets', permissions: ['tickets:read'], api: { '/tickets': { items: [item] } } });
  expect(await r.findByText('Printer')).toBeTruthy();
  expect(r.queryByRole('button', { name: 'Duyệt' })).toBeNull();
});
```

Test UI không thay test backend. Mỗi route cần test Go cho trường hợp bị từ chối.
