# webkit-ui: forms

Source: [Form.tsx](../../../../web/packages/webkit-ui/src/components/Form.tsx), [FormField.tsx](../../../../web/packages/webkit-ui/src/components/FormField.tsx), [SchemaForm.tsx](../../../../web/packages/webkit-ui/src/components/SchemaForm.tsx), [UploadField.tsx](../../../../web/packages/webkit-ui/src/components/UploadField.tsx). Stories: [FormGuards](../../../../web/packages/webkit-ui/src/stories/FormGuards.stories.tsx), [SchemaForm](../../../../web/packages/webkit-ui/src/stories/SchemaForm.stories.tsx).

Client-side validation only gives early feedback. The server still checks every field.

## Inputs

| Component | Notes |
|---|---|
| `Button` (`ButtonProps`) | `variant` `primary` (default)\|`secondary`\|`outline`\|`ghost`\|`danger`; `size` `sm`\|`md` (default)\|`lg`\|`icon`; `disabledReason`, `showDisabledReasonInline`; `type` defaults to `button` |
| `Input`, `Textarea`, `Label` | Like the HTML elements, forwarding `ref` |
| `Select` | A native `<select>`; pass `<option>` elements |
| `Checkbox` (`CheckboxProps`) | `input type="checkbox"` |
| `Switch` (`SwitchProps`) | `checked`, `onCheckedChange`, `disabled?`, `id?`, `aria-label?` |
| `OtpField` (`OtpFieldProps`) | `label`, `value`, `onChange`, `length?` (6), `numeric?` (`true`), `description?`, `error?`, `autoFocus?`, `disabled?` |

Use `disabledReason` instead of `disabled` when the user needs to know why a button is disabled.

`FormField` wraps exactly one input: `label`, `error?`, `description?`, `required?`, `htmlFor?`, `labelRight?`, `inputSuffix?`. It sets `id`, `aria-invalid` and `aria-describedby` on its child.

## Forms with zod and 422 errors

`useWebkitForm(schema, {defaultValues})` is `react-hook-form` with the zod resolver. `applyProblemErrorsToForm(error, setError, knownFields?, translate?)` assigns the server's `errors[]` to the right inputs and returns the errors that match no input; show those with `FormErrorSummary`. `useIdempotencyKey(resetTrigger?)` returns `{key, rotate}`: the key stays the same on a retry and changes when `resetTrigger` changes.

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
      title="Create group"
      onSubmit={onSubmit}
      isSubmitting={form.formState.isSubmitting}
      isDirty={form.formState.isDirty}
    >
      <FormErrorSummary errors={errors} />
      <FormField label="Name" error={form.formState.errors.name?.message} required>
        <Input {...form.register('name')} />
      </FormField>
    </FormDialog>
  );
}
```

`jsonPointerToFieldPath('/items/0/name')` turns an error pointer into a field path. `flattenFormValues(values)` flattens values for comparison.

## Version conflicts (412)

The server returns `412 etag_mismatch` when `If-Match` is old, and `428 if_match_required` when it is missing. `useConflict412` handles the dialog that compares your values with the new version.

`UseConflict412Options`: `loadLatest()` returns `{values, etag?}` (`Conflict412Latest`), `form?` (`{getValues, reset}`), `fieldLabels?` (when set, only these keys are compared), `onReloadLatest?`, `title?`, `initialIfMatch?`. The result (`Conflict412Guard`): `handle(error, localValues?)` returns `true` when it was a 412 and has been handled, `begin(etag)`, `ifMatch`, `open`, `dialog` (you must render it).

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

Pass `conflict={conflict}` to `FormDialog`, `FormPage` or `SchemaForm` and they render the dialog. `versionIfMatch(3)` gives `"v3"`. `isConflict412(err)` checks for status 412. Use `Conflict412Dialog` (`open`, `onClose`, `localValues`, `serverValues`, `fieldLabels?`, `onReloadLatest`, `title?`, `children?`, `footer?`) and `Conflict412Banner` when you control the flow yourself.

## Unsaved changes

- `useDiscardChangesGuard(dirty, onClose)` returns `{requestClose, element, asking}`: call `requestClose` instead of `onClose`, and render `element`.
- `useUnsavedChangesWarning(isDirty)`: warns when the tab is closed (`beforeunload`).
- `<UnsavedChangesGuard when={dirty} />`: blocks navigation inside the app. It uses the `NavigationGuardContext` (type `NavigationGuardComponent`) provided by the shell.

## `SchemaForm`

Generates a form from a JSON Schema; used for plugin settings. Do not use it when the form needs its own layout.

Props: `schema` (`JsonObjectSchema`), `title`, `messages` (`SchemaFormMessages`: `secretEnv`, `secretEnvVar?`, `listHint?`, `emptyOption?`), `onSubmit(patch)`, `values?`, `description?`, `locale?` (`vi`), `readOnly?`, `submitLabel?`, `conflict?`, `banner?`.

`onSubmit` receives a JSON Merge Patch with only the changes; a cleared field is `null`. Secret fields (`x-secret`, `writeOnly` or `format: password`) cannot be entered in the form. A string with `maxLength` > 200 becomes a multi-line input; an array takes one value per line. `x-label`, `x-description` and `x-env` add labels and the env variable name. The type is `JsonSchemaProp`.

Companion functions: `jsonSchemaToZod(schema)`, `diffMergePatch(before, after)`, `isSecretProp(prop)`.

```tsx
import { SchemaForm } from '@hieunyit/webkit-ui';

export function PluginSettings({ save }: { save: (patch: Record<string, unknown>) => Promise<void> }) {
  return (
    <SchemaForm
      title="Settings"
      messages={{ secretEnv: 'Set through an environment variable.' }}
      schema={{ type: 'object', properties: { limit: { type: 'integer', title: 'Limit', minimum: 1 } } }}
      values={{ limit: 10 }}
      onSubmit={save}
    />
  );
}
```

## Upload

`UploadField<T>`: `upload` (`UploadFn<T>`), `onUploaded?(result, file)`, `label?`, `hint?`, `accept?`, `maxBytes?`, `multiple?` (`false`), `disabled?`, `className?`. It supports drag and drop, progress, cancelling, and retrying with the same `idempotencyKey`. `accept` and `maxBytes` are checked only on the client. `formDataOf(file, field = 'file')` creates the `FormData`.

```tsx
import { useAuth } from '@hieunyit/webkit-core';
import { UploadField, formDataOf } from '@hieunyit/webkit-ui';

export function Attach({ url }: { url: string }) {
  const { api } = useAuth();
  return (
    <UploadField<unknown>
      label="Attach"
      accept="image/png,application/pdf"
      maxBytes={10 * 1024 * 1024}
      upload={(file, { onProgress, signal, idempotencyKey }) =>
        api.upload(url, formDataOf(file), { onProgress, signal, idempotencyKey })
      }
    />
  );
}
```

The server is what checks file size and type; see the [public API](../../guides/public-api.md).

## Props types

`FormFieldProps`, `SchemaFormProps`, `UploadFieldProps`, `Conflict412DialogProps`, `Conflict412BannerProps`.
