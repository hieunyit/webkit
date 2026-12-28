# webkit-ui: form

Nguồn: [Form.tsx](../../../../web/packages/webkit-ui/src/components/Form.tsx), [FormField.tsx](../../../../web/packages/webkit-ui/src/components/FormField.tsx), [SchemaForm.tsx](../../../../web/packages/webkit-ui/src/components/SchemaForm.tsx), [UploadField.tsx](../../../../web/packages/webkit-ui/src/components/UploadField.tsx). Story: [FormGuards](../../../../web/packages/webkit-ui/src/stories/FormGuards.stories.tsx), [SchemaForm](../../../../web/packages/webkit-ui/src/stories/SchemaForm.stories.tsx).

Kiểm ở client chỉ để báo sớm. Server vẫn kiểm mọi trường.

## Ô nhập

| Component | Ghi chú |
|---|---|
| `Button` (`ButtonProps`) | `variant` `primary` (mặc định)\|`secondary`\|`outline`\|`ghost`\|`danger`; `size` `sm`\|`md` (mặc định)\|`lg`\|`icon`; `disabledReason`, `showDisabledReasonInline`; `type` mặc định `button` |
| `Input`, `Textarea`, `Label` | Như thẻ HTML, chuyển `ref` |
| `Select` | `<select>` gốc; truyền `<option>` |
| `Checkbox` (`CheckboxProps`) | `input type="checkbox"` |
| `Switch` (`SwitchProps`) | `checked`, `onCheckedChange`, `disabled?`, `id?`, `aria-label?` |
| `OtpField` (`OtpFieldProps`) | `label`, `value`, `onChange`, `length?` (6), `numeric?` (`true`), `description?`, `error?`, `autoFocus?`, `disabled?` |

Dùng `disabledReason` thay cho `disabled` khi người dùng cần biết vì sao nút bị khoá.

`FormField` bọc đúng một ô: `label`, `error?`, `description?`, `required?`, `htmlFor?`, `labelRight?`, `inputSuffix?`. Nó gắn `id`, `aria-invalid`, `aria-describedby` cho con.

## Form với zod và lỗi 422

`useWebkitForm(schema, {defaultValues})` là `react-hook-form` với resolver zod. `applyProblemErrorsToForm(error, setError, knownFields?, translate?)` gán `errors[]` của server vào đúng ô và trả các lỗi không khớp ô nào; hiện chúng bằng `FormErrorSummary`. `useIdempotencyKey(resetTrigger?)` trả `{key, rotate}`: giữ nguyên khoá khi thử lại, đổi khi `resetTrigger` đổi.

```tsx
import { useState } from 'react';
import { z } from 'zod';
import { useAuth } from '@hieunyit/webkit-core';
import {
  FormDialog,
  FormErrorSummary,
  FormField,
  Input,
  applyProblemErrorsToForm,
  useIdempotencyKey,
  useWebkitForm,
} from '@hieunyit/webkit-ui';

const schema = z.object({ name: z.string().min(1).max(200) });

export function CreateGroupDialog({ open, onClose }: { open: boolean; onClose: () => void }) {
  const { api } = useAuth();
  const form = useWebkitForm(schema, { defaultValues: { name: '' } });
  const idem = useIdempotencyKey(open);
  const [errors, setErrors] = useState<string[]>([]);

  const onSubmit = form.handleSubmit(async (values) => {
    setErrors([]);
    try {
      await api.post('/groups', values, { idempotencyKey: idem.key });
      form.reset();
      onClose();
    } catch (err) {
      setErrors(applyProblemErrorsToForm(err, form.setError, ['name']));
    }
  });

  return (
    <FormDialog
      open={open}
      onClose={onClose}
      title="Tạo nhóm"
      onSubmit={onSubmit}
      isSubmitting={form.formState.isSubmitting}
      isDirty={form.formState.isDirty}
    >
      <FormErrorSummary errors={errors} />
      <FormField label="Tên" error={form.formState.errors.name?.message} required>
        <Input {...form.register('name')} />
      </FormField>
    </FormDialog>
  );
}
```

`jsonPointerToFieldPath('/items/0/name')` đổi pointer của lỗi thành đường dẫn trường. `flattenFormValues(values)` làm phẳng giá trị để so sánh.

## Xung đột phiên bản (412)

Server trả `412 etag_mismatch` khi `If-Match` cũ, `428 if_match_required` khi thiếu. `useConflict412` lo hộp so sánh giá trị của bạn với bản mới.

`UseConflict412Options`: `loadLatest()` trả `{values, etag?}` (`Conflict412Latest`), `form?` (`{getValues, reset}`), `fieldLabels?` (có thì chỉ so các khoá này), `onReloadLatest?`, `title?`, `initialIfMatch?`. Kết quả (`Conflict412Guard`): `handle(error, localValues?)` trả `true` nếu đó là 412 và đã xử lý, `begin(etag)`, `ifMatch`, `open`, `dialog` (phải vẽ ra).

```tsx
import { useAuth } from '@hieunyit/webkit-core';
import { useConflict412, versionIfMatch } from '@hieunyit/webkit-ui';

type Group = { id: string; name: string; version: number };

export function useRenameGroup(group: Group) {
  const { api } = useAuth();
  const conflict = useConflict412<{ name: string }>({
    initialIfMatch: versionIfMatch(group.version),
    loadLatest: async () => {
      const res = await api.requestRaw<Group>(`/groups/${group.id}`);
      return { values: { name: res.data.name }, etag: res.etag ?? undefined };
    },
  });

  async function rename(name: string) {
    try {
      await api.patch(`/groups/${group.id}`, { name }, { ifMatch: conflict.ifMatch });
    } catch (err) {
      if (!(await conflict.handle(err, { name }))) throw err;
    }
  }
  return { rename, dialog: conflict.dialog };
}
```

Truyền `conflict={conflict}` cho `FormDialog`, `FormPage` hoặc `SchemaForm` để chúng vẽ hộp thoại. `versionIfMatch(3)` cho `"v3"`. `isConflict412(err)` kiểm status 412. `Conflict412Dialog` (`open`, `onClose`, `localValues`, `serverValues`, `fieldLabels?`, `onReloadLatest`, `title?`, `children?`, `footer?`) và `Conflict412Banner` dùng khi bạn tự điều khiển.

## Thay đổi chưa lưu

- `useDiscardChangesGuard(dirty, onClose)` trả `{requestClose, element, asking}`: gọi `requestClose` thay cho `onClose`, và vẽ `element`.
- `useUnsavedChangesWarning(isDirty)`: cảnh báo khi đóng tab (`beforeunload`).
- `<UnsavedChangesGuard when={dirty} />`: chặn điều hướng trong app. Nó dùng `NavigationGuardContext` (kiểu `NavigationGuardComponent`) do shell cấp.

## `SchemaForm`

Sinh form từ JSON Schema, dùng cho cài đặt của plugin. Không dùng khi form cần bố cục riêng.

Prop: `schema` (`JsonObjectSchema`), `title`, `messages` (`SchemaFormMessages`: `secretEnv`, `secretEnvVar?`, `listHint?`, `emptyOption?`), `onSubmit(patch)`, `values?`, `description?`, `locale?` (`vi`), `readOnly?`, `submitLabel?`, `conflict?`, `banner?`.

`onSubmit` nhận JSON Merge Patch chỉ gồm thay đổi; trường bị xoá là `null`. Trường bí mật (`x-secret`, `writeOnly` hoặc `format: password`) không nhập được trên form. Chuỗi có `maxLength` > 200 thành ô nhiều dòng; mảng nhập mỗi dòng một giá trị. `x-label`, `x-description`, `x-env` bổ sung nhãn và tên biến môi trường. Kiểu `JsonSchemaProp`.

Hàm đi kèm: `jsonSchemaToZod(schema)`, `diffMergePatch(before, after)`, `isSecretProp(prop)`.

```tsx
import { SchemaForm } from '@hieunyit/webkit-ui';

export function PluginSettings({ save }: { save: (patch: Record<string, unknown>) => Promise<void> }) {
  return (
    <SchemaForm
      title="Cài đặt"
      messages={{ secretEnv: 'Đặt bằng biến môi trường.' }}
      schema={{ type: 'object', properties: { limit: { type: 'integer', title: 'Giới hạn', minimum: 1 } } }}
      values={{ limit: 10 }}
      onSubmit={save}
    />
  );
}
```

## Upload

`UploadField<T>`: `upload` (`UploadFn<T>`), `onUploaded?(result, file)`, `label?`, `hint?`, `accept?`, `maxBytes?`, `multiple?` (`false`), `disabled?`, `className?`. Có kéo thả, tiến độ, huỷ, thử lại với cùng `idempotencyKey`. `accept` và `maxBytes` chỉ kiểm ở client. `formDataOf(file, field = 'file')` tạo `FormData`.

```tsx
import { useAuth } from '@hieunyit/webkit-core';
import { UploadField, formDataOf } from '@hieunyit/webkit-ui';

export function Attach({ url }: { url: string }) {
  const { api } = useAuth();
  return (
    <UploadField<unknown>
      label="Đính kèm"
      accept="image/png,application/pdf"
      maxBytes={10 * 1024 * 1024}
      upload={(file, { onProgress, signal, idempotencyKey }) =>
        api.upload(url, formDataOf(file), { onProgress, signal, idempotencyKey })
      }
    />
  );
}
```

Server mới là nơi kiểm kích thước và loại file; xem [API công khai](../../guides/public-api.md).

## Kiểu props

`FormFieldProps`, `SchemaFormProps`, `UploadFieldProps`, `Conflict412DialogProps`, `Conflict412BannerProps`.
