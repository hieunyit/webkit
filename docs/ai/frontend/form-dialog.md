# Hộp thoại biểu mẫu

`FormDialog` nhận `open`, `onClose`, `title`, `description?`, `isSubmitting?`, `isDirty?`, `submitLabel?`, `onSubmit`, `conflict?`, `submitDisabled?`, `size?`, `children`. Nó xử lý nút lưu/hủy, khóa khi gửi và cảnh báo bỏ thay đổi. Dùng `useWebkitForm(schema, { defaultValues })` và schema Zod để kiểm tra dữ liệu.

```tsx
<FormDialog open={open} onClose={close} title={t('resources.edit')}
  isSubmitting={form.formState.isSubmitting} isDirty={form.formState.isDirty}
  onSubmit={form.handleSubmit(save)}>
  <FormField label={t('resources.name')} required>
    <Input {...form.register('name')} />
  </FormField>
</FormDialog>
```

Xem cách tích hợp trong [ResourceEditDialog](../../../plugins/inventory/frontend/pages/ResourceEditDialog.tsx). API đầy đủ nằm ở [PageTemplates](../../../web/packages/webkit-ui/src/templates/PageTemplates.tsx). Với API có version, gửi `If-Match` qua helper `versionIfMatch`. Xử lý 412 bằng `useConflict412`. Chuyển lỗi server về trường qua `applyProblemErrorsToForm`. Chỉ reset sau khi thành công. Vô hiệu hóa gửi lặp khi đang gửi.

Kiểm tra lỗi trường, hủy khi dirty, gửi bằng Enter và tình huống xung đột. Chạy lint.
