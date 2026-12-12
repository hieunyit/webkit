import { ExportDialog, ImportWizard, useBulkTable, useUrlPagination, useUrlState } from '@hieunyit/webkit-app';
import React, { useCallback, useMemo, useState } from 'react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import { z } from 'zod';
import { batchItems, collectPages, defineBulkAction, useAuth, usePermission } from '@hieunyit/webkit-core';
import { useInventoryApi, type Resource } from '../api/client';
import { CreateResourceBodySchema } from '../api/schema.zod';
import { ResourceEditDialog } from './ResourceEditDialog';
import { ResourceAttachmentsDialog } from './ResourceAttachmentsDialog';
import {
  Badge,
  Button,
  CopyableValue,
  Dialog,
  EnvBadge,
  FormDialog,
  FormErrorSummary,
  FormField,
  Input,
  ListPage,
  Select,
  applyProblemErrorsToForm,
  useIdempotencyKey,
  useWebkitForm,
} from '@hieunyit/webkit-ui';

const KINDS = ['server', 'database', 'cluster'] as const satisfies readonly Resource['kind'][];

// name/kind từ schema sinh (POST /resources, api/schema.zod.ts); env là nhãn `env` (trường chỉ có ở UI).
const createSchema = CreateResourceBodySchema.pick({ name: true, kind: true }).extend({
  env: z.enum(['dev', 'staging', 'prod']),
});

const URL_SPEC = {
  q: { default: '' },
  env: { default: '', oneOf: ['', 'dev', 'staging', 'prod'] },
  order: { default: 'name' },
  page_token: { default: '' },
} as const;

export default function ResourceList() {
  const { t } = useTranslation('inventory');
  const { scope } = useAuth();
  const inventoryApi = useInventoryApi();
  const qc = useQueryClient();
  const canWrite = usePermission('resource:write', scope);

  const [urlState, setUrl] = useUrlState(URL_SPEC);
  const q = urlState.q;
  const envFilter = urlState.env;
  const orderBy = urlState.order;
  const setQ = (v: string) => setUrl({ q: v }, { replace: true });
  const setEnvFilter = (v: string) => setUrl({ env: v });
  const setOrderBy = (v: string) => setUrl({ order: v });
  const [openCreate, setOpenCreate] = useState(false);
  const [openImport, setOpenImport] = useState(false);
  const [openExport, setOpenExport] = useState(false);
  const [editing, setEditing] = useState<Resource | null>(null);
  const [attachmentsOf, setAttachmentsOf] = useState<Resource | null>(null);
  const [errors, setErrors] = useState<string[]>([]);
  const idem = useIdempotencyKey(openCreate);

  const query = useQuery({
    queryKey: ['inventory', 'resources', q, envFilter, orderBy, scope, urlState.page_token],
    queryFn: () =>
      inventoryApi.GET('/resources', {
        query: {
          q: q.length >= 2 ? q : undefined,
          // Môi trường là nhãn `env` của tài nguyên (spec: label=key:value).
          label: envFilter ? `env:${envFilter}` : undefined,
          order_by: orderBy || undefined,
          include_total: true,
          include_hidden_count: true,
          scope: scope || undefined,
          page_token: urlState.page_token || undefined,
        },
      }),
  });
  const paging = useUrlPagination(urlState.page_token, setUrl as never, query.data?.next_page_token);

  const form = useWebkitForm(createSchema, {
    defaultValues: { name: '', kind: 'server', env: 'dev' },
  });

  const onCreate = form.handleSubmit(async (values) => {
    setErrors([]);
    try {
      await inventoryApi.POST('/resources', {
        body: { name: values.name, kind: values.kind, labels: { env: values.env } },
        idempotencyKey: idem.key,
      });
      setOpenCreate(false);
      form.reset();
      await qc.invalidateQueries({ queryKey: ['inventory', 'resources'] });
    } catch (err) {
      setErrors(applyProblemErrorsToForm(err, form.setError, ['name', 'kind', 'env']));
    }
  });

  const columns = useMemo(
    () => [
      { id: 'name', accessorKey: 'name', header: t('resources.name') },
      {
        id: 'id',
        accessorKey: 'id',
        header: 'ID',
        cell: ({ getValue }: { getValue: () => unknown }) => <CopyableValue value={String(getValue())} />,
      },
      { id: 'kind', accessorKey: 'kind', header: t('resources.kind') },
      {
        id: 'env',
        accessorFn: (r: Resource) => r.labels?.env ?? '',
        header: t('resources.env'),
        cell: ({ getValue }: { getValue: () => unknown }) =>
          getValue() ? <EnvBadge env={String(getValue())} /> : null,
      },
      {
        id: 'status',
        accessorKey: 'status',
        header: t('resources.status'),
        cell: ({ getValue }: { getValue: () => unknown }) => (
          <Badge variant={getValue() === 'active' ? 'success' : 'default'}>
            {String(getValue())}
          </Badge>
        ),
      },
      {
        id: 'attachments',
        header: t('attachments.column'),
        enableSorting: false,
        cell: ({ row }: { row: { original: Resource } }) => (
          <Button
            size="sm"
            variant="secondary"
            onClick={(e: React.MouseEvent) => {
              e.stopPropagation(); // không mở hộp sửa của dòng
              setAttachmentsOf(row.original);
            }}
            aria-label={t('attachments.open', { name: row.original.name })}
          >
            {t('attachments.column')}
          </Button>
        ),
      },
    ],
    [t],
  );

  // Bộ lọc của danh sách. "Chọn tất cả N kết quả" tải các tài nguyên (kèm version) với bộ lọc này rồi gửi items:
  // server không nhận filter vì lô sửa đối tượng đã có phải mang version từng mục (spec 5.1).
  const listQ = q.length >= 2 ? q : undefined;
  const listLabel = envFilter ? `env:${envFilter}` : undefined;
  const listFilter = { q: listQ, label: listLabel };
  const loadAll = useCallback(
    (max: number) =>
      collectPages(
        (pageToken) =>
          inventoryApi.GET('/resources', {
            query: { q: listQ, label: listLabel, scope: scope || undefined, include_total: true, page_size: 200, page_token: pageToken },
          }),
        max,
      ),
    [inventoryApi, listQ, listLabel, scope],
  );
  const actions = useMemo(
    () => [
      defineBulkAction<Resource, { env: string }>({
        id: 'set-env',
        label: t('bulk.setEnv'),
        permission: 'resource:write',
        confirm: { danger: false },
        supportsFilter: true,
        initialParams: { env: 'dev' },
        paramsForm: ({ value, onChange }) => (
          <FormField label={t('bulk.newEnv')}>
            <Select value={value.env} onChange={(e) => onChange({ env: e.target.value })}>
              <option value="dev">DEV</option>
              <option value="staging">STAGING</option>
              <option value="prod">PROD</option>
            </Select>
          </FormField>
        ),
        // labels là merge patch: chỉ đổi nhãn env, giữ các nhãn khác.
        run: ({ api: _api, params, idempotencyKey, ...ctx }) =>
          inventoryApi.POST('/resources:batchUpdate', { body: { ...batchItems(ctx), labels: { env: params.env } }, idempotencyKey }),
      }),
      defineBulkAction<Resource, { reason: string }>({
        id: 'archive',
        label: t('bulk.archive'),
        permission: 'resource:archive',
        variant: 'danger',
        supportsFilter: true,
        appliesTo: (r) => r.status === 'active',
        initialParams: { reason: '' },
        validateParams: (p) => (p.reason.trim() ? undefined : t('bulk.reasonRequired')),
        paramsForm: ({ value, onChange }) => (
          <FormField label={t('bulk.archiveReason')} required>
            <Input value={value.reason} onChange={(e) => onChange({ reason: e.target.value })} />
          </FormField>
        ),
        run: ({ api: _api, params, idempotencyKey, ...ctx }) =>
          inventoryApi.POST('/resources:batchUpdate', {
            body: { ...batchItems(ctx), status: 'archived', reason: params.reason.trim() },
            idempotencyKey,
          }),
      }),
    ],
    [t, inventoryApi],
  );
  // Thêm action "Xoá hẳn" do module góp qua slot `list.bulkActions` (xem ../bulk.ts) — useBulkTable tự gộp.
  const bulk = useBulkTable<Resource>({
    tableId: 'inventory.resources',
    actions,
    loadAll,
    scope,
    getRowLabel: (r) => r.name,
    onDone: () => void qc.invalidateQueries({ queryKey: ['inventory', 'resources'] }),
  });

  return (
    <>
      {bulk.element}
      <ListPage
        title={t('resources.title')}
        description={t('resources.description')}
        searchValue={q}
        onSearchChange={setQ}
        filters={[
          {
            key: 'env',
            label: t('resources.env'),
            value: envFilter,
            options: [
              { value: 'dev', label: 'DEV' },
              { value: 'staging', label: 'STAGING' },
              { value: 'prod', label: 'PROD' },
            ],
            onChange: setEnvFilter,
          },
        ]}
        onClearAllFilters={() => {
          setQ('');
          setEnvFilter('');
        }}
        secondaryActions={
          <Button
            variant="outline"
            disabledReason={canWrite.allowed ? undefined : t('resources.requiresWrite')}
            onClick={() => setOpenImport(true)}
          >
            {t('resources.importCsv')}
          </Button>
        }
        primaryAction={
          <Button
            disabledReason={canWrite.allowed ? undefined : t('resources.requiresWrite')}
            onClick={() => setOpenCreate(true)}
          >
            {t('resources.create')}
          </Button>
        }
        tableProps={{
          tableId: 'inventory.resources',
          data: query.data?.items ?? [],
          columns,
          isLoading: query.isLoading,
          error: query.error,
          enableSelection: true,
          bulkActions: bulk.bulkActions,
          selectionResetKey: JSON.stringify(listFilter),
          getRowLabel: (r: Resource) => r.name,
          // Bấm dòng để sửa (PATCH + If-Match; 412 -> hộp so sánh chuẩn của webkit-ui).
          onRowClick: canWrite.allowed ? (r: Resource) => setEditing(r) : undefined,
          totalSize: query.data?.total_size,
          orderBy,
          onOrderByChange: setOrderBy,
          onRetry: () => void query.refetch(),
          onCreate: canWrite.allowed ? () => setOpenCreate(true) : undefined,
          createLabel: t('resources.create'),
          onClearFilters: () => {
            setQ('');
            setEnvFilter('');
          },
          hasPrevPage: paging.hasPrevPage,
          hasNextPage: paging.hasNextPage,
          onPrevPage: paging.onPrevPage,
          onNextPage: paging.onNextPage,
          onExportCsv: () => setOpenExport(true),
        }}
        hiddenCount={query.data?.hidden_count}
      />

      <FormDialog
        open={openCreate}
        onClose={() => setOpenCreate(false)}
        title={t('resources.create')}
        isSubmitting={form.formState.isSubmitting}
        isDirty={form.formState.isDirty}
        onSubmit={onCreate}
      >
        <FormErrorSummary errors={errors} />
        <FormField label={t('resources.name')} error={form.formState.errors.name?.message} required>
          <Input {...form.register('name')} />
        </FormField>
        <FormField label={t('resources.kind')} error={form.formState.errors.kind?.message} required>
          <Select {...form.register('kind')}>
            {KINDS.map((k) => (
              <option key={k} value={k}>
                {k}
              </option>
            ))}
          </Select>
        </FormField>
        <FormField label={t('resources.env')}>
          <Select {...form.register('env')}>
            <option value="dev">DEV</option>
            <option value="staging">STAGING</option>
            <option value="prod">PROD</option>
          </Select>
        </FormField>
      </FormDialog>

      <ResourceEditDialog resource={editing} onClose={() => setEditing(null)} />
      <ResourceAttachmentsDialog resource={attachmentsOf} canWrite={canWrite.allowed} onClose={() => setAttachmentsOf(null)} />

      <Dialog open={openImport} onClose={() => setOpenImport(false)} title={t('resources.importCsv')} maxWidthClass="max-w-2xl">
        <ImportWizard
          kind="inventory.resources"
          scope={scope}
          onClose={() => setOpenImport(false)}
          onDone={() => void qc.invalidateQueries({ queryKey: ['inventory', 'resources'] })}
        />
      </Dialog>

      <ExportDialog
        open={openExport}
        onClose={() => setOpenExport(false)}
        kind="inventory.resources"
        filter={{ label: envFilter ? `env:${envFilter}` : undefined, q: q || undefined }}
        title={t('resources.exportCsv')}
      />
    </>
  );
}
