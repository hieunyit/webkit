# Form và hộp thoại

| Cần | Dùng |
|---|---|
| Tạo/sửa ít trường, không rời danh sách | `FormDialog` |
| Form dài, có URL riêng | `FormPage` |
| Nhiều bước | `Wizard` |
| Chỉ hỏi "chắc chưa?" | `ConfirmDialog` |
| Form sinh từ JSON Schema | `SchemaForm` |

`FormDialog`, `FormPage`, `Wizard` ở [PageTemplates](../../../web/packages/webkit-ui/src/templates/PageTemplates.tsx). Helper ở [Form](../../../web/packages/webkit-ui/src/components/Form.tsx).

## Tạo mới

`useWebkitForm(schema, { defaultValues })` là react-hook-form với resolver Zod. Lấy schema từ `frontend/api/schema.zod.ts` (sinh từ OpenAPI) để không viết lại giới hạn độ dài.

```tsx
const createSchema = CreateResourceBodySchema.pick({ name: true, kind: true });

const [errors, setErrors] = useState<string[]>([]);
const idem = useIdempotencyKey(open);                 // khoá mới mỗi lần mở dialog
const form = useWebkitForm(createSchema, { defaultValues: { name: '', kind: 'server' } });

const onSubmit = form.handleSubmit(async (values) => {
  setErrors([]);
  try {
    await client.POST('/resources', { body: values, idempotencyKey: idem.key });
    onClose();
    form.reset();
    await qc.invalidateQueries({ queryKey: ['inventory', 'resources'] });
  } catch (err) {
    setErrors(applyProblemErrorsToForm(err, form.setError, ['name', 'kind']));
  }
});

<FormDialog open={open} onClose={onClose} title={t('resources.create')}
  isSubmitting={form.formState.isSubmitting} isDirty={form.formState.isDirty} onSubmit={onSubmit}>
  <FormErrorSummary errors={errors} />
  <FormField label={t('resources.name')} error={form.formState.errors.name?.message} required>
    <Input {...form.register('name')} />
  </FormField>
</FormDialog>
```

Bản đầy đủ: [ResourceList](../../../plugins/inventory/frontend/pages/ResourceList.tsx).

## Sửa bản ghi có version

```tsx
const conflict = useConflict412<EditValues>({
  form,
  loadLatest: async () => {
    const latest = await client.GET('/resources/{resource_id}', { path: { resource_id: resource?.id ?? '' } });
    return { values: toValues(latest), etag: versionIfMatch(latest.version) };
  },
  fieldLabels: { name: t('resources.name') },
});
const { begin } = conflict;
useEffect(() => {
  if (!resource) return;
  form.reset(toValues(resource));
  begin(versionIfMatch(resource.version));   // chụp đúng bản người dùng đang thấy
}, [resource, form, begin]);

// trong handleSubmit:
try {
  await client.PATCH('/resources/{resource_id}', { path, body, ifMatch: conflict.ifMatch });
} catch (err) {
  if (await conflict.handle(err)) return;    // 412: mở hộp so sánh, dừng ở đây
  setErrors(applyProblemErrorsToForm(err, form.setError, ['name']));
}

<FormDialog conflict={conflict} ... />
```

Bản đầy đủ: [ResourceEditDialog](../../../plugins/inventory/frontend/pages/ResourceEditDialog.tsx). `versionIfMatch(3)` trả `"v3"` kèm dấu nháy.

## Props và helper

`FormDialog`:

| Prop | Ghi chú |
|---|---|
| `open`, `onClose`, `title`, `onSubmit(e)` | Bắt buộc |
| `isSubmitting`, `isDirty` | Bắt buộc. Đang gửi thì khoá nút; dirty thì hỏi trước khi đóng hoặc rời trang |
| `description`, `footerHint`, `submitLabel`, `submitDisabled` | |
| `conflict` | Guard từ `useConflict412` |
| `size` (`sm`, `md`, `lg`, `xl`, `full`; mặc định `md`), `maxWidthClass` | |

Form đặt `noValidate`: chỉ Zod và server kiểm, không có bong bóng của trình duyệt.

`FormPage` thêm `onCancel`, `banner`, `footerStart`. `FormField` nhận `label`, `error`, `description`, `required`, `inputSuffix`, `labelRight`, `htmlFor` và **đúng một** phần tử con.

| Helper | Chữ ký |
|---|---|
| `applyProblemErrorsToForm` | `(error, setError, knownFields?, translate?) => string[]`; trả lỗi không khớp trường nào |
| `useIdempotencyKey` | `(resetTrigger) => { key, rotate }` |
| `FormErrorSummary` | `{ errors }` |
| `isConflict412` | `(error) => boolean` |

## Lỗi server

| HTTP / `code` | Xử lý |
|---|---|
| 422 `validation_failed` | `applyProblemErrorsToForm` gắn vào trường theo JSON pointer (`/attributes/priority` → `attributes.priority`) |
| 412 `etag_mismatch` | `conflict.handle` |
| 428 | Bạn quên `ifMatch` |
| 409 | Hiện qua `FormErrorSummary`; dịch `code` trong `errors.*` ([i18n](i18n.md)) |
| 403 | Đã mất quyền giữa chừng; thông báo lỗi và đóng form |

Không đóng dialog và không `reset` khi ghi lỗi: người dùng mất dữ liệu đã nhập.

Nếu tên trường trong form khác tên trong body (ví dụ form có `env` còn server nhận `labels.env`), lỗi của trường đó rơi vào `FormErrorSummary`.

## Xác nhận

```tsx
<ConfirmDialog open={open} onClose={close} onConfirm={remove}
  title={t('delete.title')} description={t('delete.body', { name })}
  confirmLabel={t('delete.confirm')} loading={pending} error={message} />
```

`danger` mặc định `true`. `requireConfirmText` bắt gõ đúng chuỗi trước khi bấm. `ConfirmDialog` không nhận `children`; cần ô nhập (ví dụ lý do) thì dùng `FormDialog`.

## Kiểm thử

Kiểm: lỗi trường từ server, gửi bằng Enter, đóng khi dirty hỏi xác nhận, 412 mở hộp so sánh, nút khoá khi đang gửi. Với `renderModule`, `api.calls` cho biết request đã gửi ([testing](testing.md)).
