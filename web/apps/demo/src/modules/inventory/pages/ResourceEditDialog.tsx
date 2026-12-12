import React, { useEffect, useState } from 'react';
import { useQueryClient } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import { z } from 'zod';
import {
  FormDialog,
  FormErrorSummary,
  FormField,
  Input,
  Select,
  applyProblemErrorsToForm,
  useConflict412,
  useWebkitForm,
  versionIfMatch,
} from '@hieunyit/webkit-ui';
import { useInventoryApi, type Resource } from '../api/client';
import { UpdateResourceBodySchema } from '../api/schema.zod';

// name từ schema sinh (PATCH /resources/{id}); env là nhãn `env` (trường chỉ có ở UI, gửi qua labels merge patch).
const editSchema = UpdateResourceBodySchema.pick({ name: true }).required().extend({
  env: z.enum(['dev', 'staging', 'prod']),
});
type EditValues = z.infer<typeof editSchema>;

const toValues = (r: Resource): EditValues => ({
  name: r.name,
  env: (['dev', 'staging', 'prod'] as const).find((e) => e === r.labels?.env) ?? 'dev',
});

/**
 * Sửa tài nguyên: PATCH /resources/{id} với If-Match theo `version` của dòng đã thấy. 412 (người khác vừa sửa)
 * được xử lý bởi `useConflict412` của webkit-ui: hộp so sánh "Giá trị của bạn / Bản mới trên máy chủ" do
 * FormDialog tự vẽ qua prop `conflict`, module không phải viết thêm gì.
 */
export function ResourceEditDialog({ resource, onClose }: { resource: Resource | null; onClose: () => void }) {
  const { t } = useTranslation('inventory');
  const inventoryApi = useInventoryApi();
  const qc = useQueryClient();
  const [errors, setErrors] = useState<string[]>([]);
  const form = useWebkitForm(editSchema, { defaultValues: { name: '', env: 'dev' } });
  const conflict = useConflict412<EditValues>({
    form,
    loadLatest: async () => {
      const latest = await inventoryApi.GET('/resources/{resource_id}', { path: { resource_id: resource?.id ?? '' } });
      return { values: toValues(latest), etag: versionIfMatch(latest.version) };
    },
    fieldLabels: { name: t('resources.name'), env: t('resources.env') },
  });
  const { begin } = conflict;
  useEffect(() => {
    if (!resource) return;
    form.reset(toValues(resource));
    begin(versionIfMatch(resource.version));
    setErrors([]);
  }, [resource, form, begin]);

  const onSubmit = form.handleSubmit(async (values) => {
    if (!resource) return;
    setErrors([]);
    try {
      await inventoryApi.PATCH('/resources/{resource_id}', {
        path: { resource_id: resource.id },
        body: { name: values.name, labels: { env: values.env } },
        ifMatch: conflict.ifMatch,
      });
      onClose();
      await qc.invalidateQueries({ queryKey: ['inventory', 'resources'] });
    } catch (err) {
      if (await conflict.handle(err)) return;
      setErrors(applyProblemErrorsToForm(err, form.setError, ['name', 'env']));
    }
  });

  return (
    <FormDialog
      open={Boolean(resource)}
      onClose={onClose}
      title={t('resources.edit')}
      isSubmitting={form.formState.isSubmitting}
      isDirty={form.formState.isDirty}
      onSubmit={onSubmit}
      conflict={conflict}
    >
      <FormErrorSummary errors={errors} />
      <FormField label={t('resources.name')} error={form.formState.errors.name?.message} required>
        <Input {...form.register('name')} />
      </FormField>
      <FormField label={t('resources.env')}>
        <Select {...form.register('env')}>
          <option value="dev">DEV</option>
          <option value="staging">STAGING</option>
          <option value="prod">PROD</option>
        </Select>
      </FormField>
    </FormDialog>
  );
}
