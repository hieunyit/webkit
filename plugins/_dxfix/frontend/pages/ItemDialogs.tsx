import { useEffect, useMemo, useState } from 'react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import { createTypedClient, useAuth } from '@hieunyit/webkit-core';
import {
  Button,
  ConfirmDialog,
  FormDialog,
  FormErrorSummary,
  FormField,
  Input,
  Select,
  applyProblemErrorsToForm,
  useConflict412,
  useIdempotencyKey,
  useWebkitForm,
  versionIfMatch,
} from '@hieunyit/webkit-ui';
import { FIELDS, emptyValues, formSchema, toAttributes, toFormValues, type FormValues, type Item } from '../fields';
import type { paths } from '../api/schema';
import { FieldInput } from './FieldInput';

const FIELD_PATHS = ['name', 'status', ...FIELDS.map((f) => `attributes.${f.name}`)];

function useClient() {
  const { api } = useAuth();
  return useMemo(() => createTypedClient<paths>(api), [api]);
}

function useItemForm() {
  const { t } = useTranslation('dxfix');
  const schema = useMemo(() => formSchema(t), [t]);
  return useWebkitForm<FormValues>(schema as never, { defaultValues: emptyValues() });
}

function Fields({ form, withStatus }: { form: ReturnType<typeof useItemForm>; withStatus: boolean }) {
  const { t } = useTranslation('dxfix');
  return (
    <>
      <FormField label={t('fields.name')} required error={form.formState.errors.name?.message}>
        <Input {...form.register('name')} maxLength={120} autoFocus />
      </FormField>
      {withStatus && (
        <FormField label={t('fields.status')}>
          <Select {...form.register('status')}>
            <option value="active">{t('status.active')}</option>
            <option value="archived">{t('status.archived')}</option>
          </Select>
        </FormField>
      )}
      {FIELDS.map((f) => (
        <FieldInput key={f.name} field={f} form={form} />
      ))}
    </>
  );
}

/** POST /dxfix with an Idempotency-Key (a double click creates one record). */
export function CreateDialog({ open, onClose }: { open: boolean; onClose: () => void }) {
  const { t } = useTranslation('dxfix');
  const client = useClient();
  const qc = useQueryClient();
  const form = useItemForm();
  const idem = useIdempotencyKey(open);
  const [errors, setErrors] = useState<string[]>([]);
  useEffect(() => {
    if (open) {
      form.reset(emptyValues());
      setErrors([]);
    }
  }, [open, form]);

  const onSubmit = form.handleSubmit(async (values) => {
    setErrors([]);
    try {
      await client.POST('/dxfix', {
        body: { name: values.name.trim(), attributes: toAttributes(values, false) as Item['attributes'] },
        idempotencyKey: idem.key,
      });
      onClose();
      await qc.invalidateQueries({ queryKey: ['dxfix', 'list'] });
    } catch (err) {
      setErrors(applyProblemErrorsToForm(err, form.setError, FIELD_PATHS as never));
    }
  });

  return (
    <FormDialog
      open={open}
      onClose={onClose}
      title={t('actions.create')}
      isSubmitting={form.formState.isSubmitting}
      isDirty={form.formState.isDirty}
      submitLabel={t('actions.save')}
      onSubmit={onSubmit}
    >
      <FormErrorSummary errors={errors} />
      <Fields form={form} withStatus={false} />
    </FormDialog>
  );
}

/**
 * The record of ?item=<id>: loaded with GET (so a shared link opens it), edited with PATCH + If-Match (412 shows the
 * standard compare dialog of webkit-ui), deleted with DELETE + If-Match after a confirmation.
 */
export function EditDialog({ itemId, canWrite, onClose }: { itemId: string; canWrite: boolean; onClose: () => void }) {
  const { t } = useTranslation('dxfix');
  const client = useClient();
  const qc = useQueryClient();
  const form = useItemForm();
  const [errors, setErrors] = useState<string[]>([]);
  const [confirmDelete, setConfirmDelete] = useState(false);
  const [deleteError, setDeleteError] = useState<string>();
  const [deleting, setDeleting] = useState(false);
  const item = useQuery({
    queryKey: ['dxfix', 'item', itemId],
    queryFn: () => client.GET('/dxfix/{item_id}', { path: { item_id: itemId } }),
    enabled: Boolean(itemId),
  });
  const conflict = useConflict412<FormValues>({
    form,
    loadLatest: async () => {
      const latest = await client.GET('/dxfix/{item_id}', { path: { item_id: itemId } });
      return { values: toFormValues(latest), etag: versionIfMatch(latest.version) };
    },
    fieldLabels: Object.fromEntries(FIELD_PATHS.map((p) => [p, t(`fields.${p.replace('attributes.', '')}`)])),
  });
  const { begin } = conflict;
  useEffect(() => {
    if (!item.data) return;
    form.reset(toFormValues(item.data));
    begin(versionIfMatch(item.data.version));
    setErrors([]);
  }, [item.data, form, begin]);

  const refresh = () => qc.invalidateQueries({ queryKey: ['dxfix'] });
  const onSubmit = form.handleSubmit(async (values) => {
    setErrors([]);
    try {
      await client.PATCH('/dxfix/{item_id}', {
        path: { item_id: itemId },
        body: { name: values.name.trim(), status: values.status, attributes: toAttributes(values, true) as never },
        ifMatch: conflict.ifMatch,
      });
      onClose();
      await refresh();
    } catch (err) {
      if (await conflict.handle(err)) return;
      setErrors(applyProblemErrorsToForm(err, form.setError, FIELD_PATHS as never));
    }
  });
  const remove = async () => {
    if (!item.data) return;
    setDeleting(true);
    setDeleteError(undefined);
    try {
      await client.DELETE('/dxfix/{item_id}', { path: { item_id: itemId }, ifMatch: versionIfMatch(item.data.version) });
      setConfirmDelete(false);
      onClose();
      await refresh();
    } catch {
      setDeleteError(t('states.deleteError'));
    } finally {
      setDeleting(false);
    }
  };

  const open = Boolean(itemId);
  return (
    <>
      <FormDialog
        open={open && !confirmDelete}
        onClose={onClose}
        title={item.data?.name ?? t('actions.edit')}
        isSubmitting={form.formState.isSubmitting}
        isDirty={form.formState.isDirty}
        submitLabel={t('actions.save')}
        submitDisabled={!canWrite || !item.data}
        onSubmit={onSubmit}
        conflict={conflict}
        footerHint={
          canWrite && item.data ? (
            <Button type="button" variant="ghost" className="text-[var(--wk-danger)]" onClick={() => setConfirmDelete(true)}>
              {t('actions.delete')}
            </Button>
          ) : undefined
        }
      >
        {item.isLoading ? (
          <p className="text-[var(--wk-muted-fg)]">{t('states.loading')}</p>
        ) : item.error ? (
          <p role="alert">{t('states.loadError')}</p>
        ) : (
          <fieldset disabled={!canWrite} className="space-y-4">
            <FormErrorSummary errors={errors} />
            <Fields form={form} withStatus />
          </fieldset>
        )}
      </FormDialog>
      <ConfirmDialog
        open={open && confirmDelete}
        onClose={() => setConfirmDelete(false)}
        onConfirm={remove}
        title={t('actions.delete')}
        description={t('actions.deleteConfirm', { name: item.data?.name ?? '' })}
        confirmLabel={t('actions.delete')}
        danger
        loading={deleting}
        error={deleteError}
      />
    </>
  );
}
