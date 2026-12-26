# Tải file lên

Dùng `UploadField` + `api.upload`. Chúng lo tiến độ, huỷ, thử lại, thông báo cho trình đọc màn hình và lỗi theo `code`. Phía server xem [storage](../backend/storage.md).

## Ví dụ

```tsx
import { useToast, UploadField, formDataOf } from '@hieunyit/webkit-ui';

const { api } = useAuth();
const { toast } = useToast();

<UploadField<Attachment>
  label={t('attachments.add')}
  accept="image/*,application/pdf"
  maxBytes={10 * 1024 * 1024}
  upload={(file, { onProgress, signal, idempotencyKey }) =>
    api.upload<Attachment>(`/resources/${id}/attachments`, formDataOf(file), { onProgress, signal, idempotencyKey })}
  onUploaded={(_a, file) => {
    toast({ title: t('attachments.uploaded', { name: file.name }), tone: 'success' });
    void qc.invalidateQueries({ queryKey: ['inventory', 'attachments', id] });
  }}
/>
```

Mẫu đầy đủ, kèm tải xuống và xoá: [ResourceAttachmentsDialog](../../../plugins/inventory/frontend/pages/ResourceAttachmentsDialog.tsx).

## API

| `UploadField<T>` | Ghi chú |
|---|---|
| `upload(file, { onProgress, signal, idempotencyKey })` | Bắt buộc. Truyền đủ ba giá trị cho `api.upload` |
| `onUploaded(result, file)` | Sau mỗi file thành công |
| `label`, `hint`, `accept`, `maxBytes`, `multiple`, `disabled`, `className` | `accept` và `maxBytes` chỉ là tiện cho người dùng |

`formDataOf(file, field = 'file')` tạo `FormData`. `api.upload(path, formData, { onProgress, signal, timeoutMs, idempotencyKey, method })`; `method` mặc định `POST`.

## Luật

- Server là nơi quyết định loại và kích thước file (kiểm theo nội dung, không theo đuôi). Đừng dựa vào `accept`.
- Thử lại giữ nguyên `Idempotency-Key`, nên server không lưu hai lần.
- Chỉ mở link tải xuống cùng origin do server cấp; link có hạn, lấy lại danh sách khi hết hạn.
- Huỷ khi rời trang đã được `UploadField` lo.

## Lỗi

Component hiện thông điệp theo `code`, ví dụ `file_type_not_allowed` (415), và có nút thử lại. Kiểm thử e2e: [r3-attachments.spec](../../../web/e2e/specs/r3-attachments.spec.ts).
