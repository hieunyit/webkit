# Trang chi tiết

Dùng [DetailPage](../../../web/packages/webkit-ui/src/templates/PageTemplates.tsx) với `children` cho nội dung đơn, hoặc `tabs` cho nhiều phần. Mẫu dưới đây dùng resource và bản dịch của Inventory. Chỉ hiển thị nút sửa khi có quyền trên bản ghi.

```tsx
<DetailPage title={resource.name} copyableId={resource.id} onBack={back}
  actions={canWrite.allowed ? <Button onClick={openEdit}>{t('resources.edit')}</Button> : null}>
  <dl><dt>{t('resources.env')}</dt><dd>{resource.env}</dd></dl>
</DetailPage>
```

Trong lúc chờ hoặc khi lỗi, trả `DetailPageFallback` với `onBack`, `isLoading`, `error` và `onRetry`. Phân biệt lỗi 404 và lỗi có thể thử lại. Giữ đường quay lại danh sách kèm filter. Xem [AuditEventDetail](../../../web/packages/webkit-app/src/pages/admin/audit/AuditEventDetail.tsx).

Với lịch sử, truyền `history` chứa `events` và trạng thái tải riêng khi actor có quyền. Kiểm tra lần đầu mở URL trực tiếp, đổi ID, ghi thành công rồi tải lại, tài nguyên bị xóa và người xem thiếu quyền lịch sử.
