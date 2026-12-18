# Quyền truy cập

Dùng `usePermission(permission, scope)` từ `@hieunyit/webkit-core`. Kết quả có `allowed`, `isLoading`, `missingPermission`, `scope`. Ví dụ dùng `const { allowed, isLoading } = usePermission('resource:write', scope);` rồi chỉ hiển thị hoặc khóa hành động tương ứng. Có thể dùng `<Can permission="resource:write" scope={scope}>…</Can>`.

Không coi `isLoading` là bị từ chối vì quyền đang tải chưa phải kết luận 403. UI chỉ là hướng dẫn. API server vẫn phải kiểm tra quyền. Xem [PermissionContext](../../../web/packages/webkit-core/src/permissions/PermissionContext.tsx) và ví dụ hành động bulk trong [ResourceList](../../../plugins/inventory/frontend/pages/ResourceList.tsx).

Kiểm tra trạng thái đang tải, thiếu quyền và đủ quyền. Xử lý lỗi endpoint nếu quyền đổi giữa chừng. Chạy lint.
