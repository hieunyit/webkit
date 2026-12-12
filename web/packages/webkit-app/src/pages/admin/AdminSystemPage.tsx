import { PAGE_TOKEN_FIELD, pagerProps, useUrlPagination, useUrlState } from '../../lib/urlState';
import { DataHistorySection } from './system/DataHistorySection';
import { EmailTemplatesSection } from './system/EmailTemplatesSection';
import { JobDetailDialog } from './system/JobDetailDialog';
import { useBulkTable } from '../../bulk/useBulkTable';
import { PrivacyNoticeSection } from './system/PrivacyNoticeSection';
import React, { useCallback, useEffect, useMemo, useState } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import { z } from 'zod';
import type { ColumnDef } from '@tanstack/react-table';
import {
  ERROR_CODES,
  SettingsMaintenanceSchema,
  SettingsMessageSchema,
  SettingsPasswordPolicySchema,
  SettingsSessionSchema,
  SettingsSmtpInputSchema,
  Slot,
  batchItems,
  collectPages,
  defineBulkAction,
  isApiError,
  useAuth,
  type JobItem,
  type SystemSettings,
  type SystemSettingsPatch,
} from '@hieunyit/webkit-core';
import {
  Alert,
  Badge,
  Button,
  Card,
  CardContent,
  CardHeader,
  CardTitle,
  Conflict412Dialog,
  DataTable,
  FormErrorSummary,
  FormField,
  Input,
  RelativeTime,
  Switch,
  Tabs,
  applyProblemErrorsToForm,
  useWebkitForm,
} from '@hieunyit/webkit-ui';

// Schema form dựng từ schema zod sinh từ OpenAPI (Settings* của GET/PATCH /settings, spec §5 #31): mọi ràng buộc
// (min/max, pattern tên máy, email hoặc rỗng, tối đa 500 ký tự) lấy từ spec, không viết tay. Tên trường lồng theo
// mục/khoá như body PATCH để lỗi 422 (pointer /core/smtp/from...) gắn thẳng vào ô.
const settingsSchema = z.object({
  core: z.object({
    password_policy: SettingsPasswordPolicySchema.pick({ min_length: true }),
    session: SettingsSessionSchema.pick({ idle_timeout_seconds: true }),
    smtp: SettingsSmtpInputSchema.pick({ host: true, port: true, from: true }),
    banner: z.object({ message: SettingsMessageSchema.pick({ vi: true }) }),
    maintenance: SettingsMaintenanceSchema.pick({ enabled: true }),
  }),
});

type SettingsFormValues = z.infer<typeof settingsSchema>;

const DEFAULT_VALUES: SettingsFormValues = {
  core: {
    password_policy: { min_length: 12 },
    session: { idle_timeout_seconds: 1800 },
    smtp: { host: '', port: 587, from: '' },
    banner: { message: { vi: '' } },
    maintenance: { enabled: false },
  },
};

/** GET /settings -> giá trị form (mục core: password_policy, session, smtp, banner, maintenance). */
function toFormValues(data: SystemSettings): SettingsFormValues {
  const c = data.sections.core;
  return {
    core: {
      password_policy: { min_length: c.password_policy.min_length },
      session: { idle_timeout_seconds: c.session.idle_timeout_seconds },
      smtp: { host: c.smtp.host, port: c.smtp.port, from: c.smtp.from },
      banner: { message: { vi: c.banner.message.vi } },
      maintenance: { enabled: c.maintenance.enabled },
    },
  };
}

/** Giá trị form -> merge-patch theo mục của PATCH /settings (SettingsPatch). */
function toPatch(v: SettingsFormValues): SystemSettingsPatch {
  const msg = v.core.banner.message.vi;
  return {
    core: {
      ...v.core,
      banner: { enabled: msg !== '', message: { vi: msg, en: msg } },
    },
  };
}

/** Giá trị form phẳng theo đường dẫn (core.smtp.host...) cho hộp thoại xung đột 412. */
function flatten(v: SettingsFormValues): Record<string, unknown> {
  const c = v.core;
  return {
    'core.password_policy.min_length': c.password_policy.min_length,
    'core.session.idle_timeout_seconds': c.session.idle_timeout_seconds,
    'core.smtp.host': c.smtp.host,
    'core.smtp.port': c.smtp.port,
    'core.smtp.from': c.smtp.from,
    'core.banner.message.vi': c.banner.message.vi,
    'core.maintenance.enabled': c.maintenance.enabled,
  };
}

function SystemSettingsSection() {
  const { t } = useTranslation('core');
  const { api, user } = useAuth();
  const [testTo, setTestTo] = useState(user?.email ?? '');
  useEffect(() => {
    setTestTo((cur) => cur || (user?.email ?? ''));
  }, [user?.email]);
  const qc = useQueryClient();
  const [errors, setErrors] = useState<string[]>([]);
  const [saved, setSaved] = useState(false);
  const [conflictData, setConflictData] = useState<{
    local: Record<string, unknown>;
    server: Record<string, unknown>;
  } | null>(null);

  const query = useQuery({
    queryKey: ['admin', 'settings'],
    queryFn: () => api.GET('/settings'),
  });

  const form = useWebkitForm(settingsSchema, { defaultValues: DEFAULT_VALUES });
  const fe = form.formState.errors.core;

  useEffect(() => {
    if (query.data) {
      form.reset(toFormValues(query.data));
    }
  }, [query.data, form]);

  const onSubmit = form.handleSubmit(async (values: SettingsFormValues) => {
    setErrors([]);
    setSaved(false);
    try {
      await api.PATCH('/settings', { body: toPatch(values) });
      setSaved(true);
      await qc.invalidateQueries({ queryKey: ['admin', 'settings'] });
    } catch (err) {
      if (isApiError(err) && err.status === 412 && err.code === ERROR_CODES.ETAG_MISMATCH) {
        const latest = await api.GET('/settings');
        setConflictData({
          local: flatten(values),
          server: flatten(toFormValues(latest)),
        });
        return;
      }
      setErrors(applyProblemErrorsToForm(err, form.setError));
    }
  });

  return (
    <div className="max-w-[880px] space-y-6">
      <Card>
        <CardHeader bordered>
          <CardTitle>{t('admin.systemSettings')}</CardTitle>
        </CardHeader>
        <CardContent className="space-y-4">
          <FormErrorSummary errors={errors} />
          {saved && <Alert variant="success">{t('app.save')}</Alert>}
          <form onSubmit={onSubmit} className="space-y-4" noValidate>
            <FormField label={t('admin.passwordMinLength')} error={fe?.password_policy?.min_length?.message}>
              <Input type="number" {...form.register('core.password_policy.min_length', { valueAsNumber: true })} />
            </FormField>
            <FormField label={t('admin.sessionIdleSeconds')} error={fe?.session?.idle_timeout_seconds?.message}>
              <Input type="number" {...form.register('core.session.idle_timeout_seconds', { valueAsNumber: true })} />
            </FormField>
            <FormField label={t('admin.smtpHost')} error={fe?.smtp?.host?.message}>
              <Input {...form.register('core.smtp.host')} />
            </FormField>
            <FormField label={t('admin.smtpPort')} error={fe?.smtp?.port?.message}>
              <Input type="number" {...form.register('core.smtp.port', { valueAsNumber: true })} />
            </FormField>
            <FormField label={t('admin.smtpFrom')} error={fe?.smtp?.from?.message}>
              <Input type="email" {...form.register('core.smtp.from')} />
            </FormField>
            <FormField label={t('admin.bannerMessage')} error={fe?.banner?.message?.vi?.message}>
              <Input {...form.register('core.banner.message.vi')} />
            </FormField>
            <div className="flex items-center justify-between pt-1">
              <span>{t('admin.maintenanceMode')}</span>
              <Switch
                checked={form.watch('core.maintenance.enabled')}
                onCheckedChange={(v) => form.setValue('core.maintenance.enabled', v, { shouldDirty: true })}
              />
            </div>
            <div className="flex items-center gap-2 border-t border-[var(--wk-border)] pt-4">
              <Button type="submit" disabled={form.formState.isSubmitting}>
                {form.formState.isSubmitting ? t('app.saving') : t('app.save')}
              </Button>
              <Input
                type="email"
                aria-label={t('admin.testEmailTo')}
                className="w-64"
                value={testTo}
                onChange={(e) => setTestTo(e.target.value)}
                onKeyDown={(e) => {
                  if (e.key === 'Enter') e.preventDefault();
                }}
              />
              <Button
                variant="outline"
                disabled={testTo.trim() === ''}
                onClick={() => void api.POST('/settings:testEmail', { body: { to: testTo.trim() } })}
              >
                {t('admin.testEmail')}
              </Button>
            </div>
          </form>
        </CardContent>
      </Card>

      <Slot name="settings.system.sections" className="space-y-4" />

      <Conflict412Dialog
        open={Boolean(conflictData)}
        onClose={() => setConflictData(null)}
        localValues={conflictData?.local ?? {}}
        serverValues={conflictData?.server ?? {}}
        fieldLabels={{
          'core.password_policy.min_length': t('admin.passwordMinLength'),
          'core.session.idle_timeout_seconds': t('admin.sessionIdleSeconds'),
          'core.smtp.host': t('admin.smtpHost'),
          'core.smtp.port': t('admin.smtpPort'),
          'core.smtp.from': t('admin.smtpFrom'),
          'core.banner.message.vi': t('admin.bannerMessage'),
          'core.maintenance.enabled': t('admin.maintenanceMode'),
        }}
        onReloadLatest={() => {
          setConflictData(null);
          void query.refetch();
        }}
      />
    </div>
  );
}

const JOBS_URL_SPEC = { page_token: PAGE_TOKEN_FIELD } as const;

function JobsSection() {
  const { t } = useTranslation('core');
  const [detailId, setDetailId] = useState<string | null>(null);
  const { api } = useAuth();
  const qc = useQueryClient();

  const [pg, setPg] = useUrlState(JOBS_URL_SPEC);
  const query = useQuery({
    queryKey: ['admin', 'jobs', 'list', pg.page_token],
    queryFn: () => api.GET('/jobs', { query: { page_token: pg.page_token || undefined } }),
  });
  const pager = useUrlPagination(pg.page_token, setPg, query.data?.next_page_token);

  const retryMutation = useMutation({
    mutationFn: (id: string) => api.POST('/jobs/{job_id}:retry', { path: { job_id: id }, body: {} }),
    onSuccess: () => void qc.invalidateQueries({ queryKey: ['admin', 'jobs'] }),
  });

  const cancelMutation = useMutation({
    mutationFn: (id: string) => api.POST('/jobs/{job_id}:cancel', { path: { job_id: id }, body: {} }),
    onSuccess: () => void qc.invalidateQueries({ queryKey: ['admin', 'jobs'] }),
  });

  const cols = useMemo<ColumnDef<JobItem, any>[]>(
    () => [
      { id: 'kind', accessorKey: 'kind', header: t('admin.colKind') },
      {
        id: 'status',
        accessorKey: 'status',
        header: t('admin.colStatus'),
        cell: ({ getValue }) => {
          const s = String(getValue());
          return (
            <Badge
              variant={
                s === 'succeeded' ? 'success' : s === 'failed' ? 'danger' : 'default'
              }
              dot
            >
              {s}
            </Badge>
          );
        },
      },
      { id: 'created_at', accessorKey: 'created_at', header: t('admin.colCreated'), cell: ({ getValue }) => <RelativeTime value={getValue()} /> },
      {
        id: 'actions',
        header: t('app.actions'),
        cell: ({ row }) => (
          <div className="flex items-center gap-1">
            <Button size="sm" variant="ghost" onClick={() => setDetailId(row.original.id)}>
              {t('admin.system.jobDetail')}
            </Button>
            {row.original.status === 'failed' && (
              <Button size="sm" variant="outline" onClick={() => retryMutation.mutate(row.original.id)}>
                {t('admin.retryJob')}
              </Button>
            )}
            {(row.original.status === 'queued' || row.original.status === 'running') && (
              <Button size="sm" variant="ghost" onClick={() => cancelMutation.mutate(row.original.id)}>
                {t('admin.cancelJob')}
              </Button>
            )}
          </div>
        ),
      },
    ],
    [t, retryMutation, cancelMutation, setDetailId],
  );

  const jobActions = useMemo(
    () => [
      defineBulkAction<JobItem>({
        id: 'cancel',
        label: t('admin.bulk.cancelJobs'),
        variant: 'danger',
        appliesTo: (j) => j.status === 'queued' || j.status === 'running',
        run: ({ api: c, idempotencyKey, ...ctx }) => c.POST('/jobs:batchCancel', { body: batchItems(ctx), idempotencyKey }),
      }),
      defineBulkAction<JobItem>({
        id: 'retry',
        label: t('admin.bulk.retryJobs'),
        permission: 'system:manage',
        mode: 'per_item',
        confirm: { danger: false },
        appliesTo: (j) => j.status === 'failed',
        run: ({ api: c, idempotencyKey, ...ctx }) => c.POST('/jobs:batchRetry', { body: batchItems(ctx), idempotencyKey }),
      }),
    ],
    [t],
  );
  // Thử lại sau lỗi "dữ liệu đã đổi": tải lại job (version mới) qua GET /jobs.
  const loadAllJobs = useCallback(
    (max: number) => collectPages((pageToken) => api.GET('/jobs', { query: { page_size: 200, page_token: pageToken } }), max),
    [api],
  );
  const bulk = useBulkTable<JobItem>({
    tableId: 'admin.jobs',
    actions: jobActions,
    loadAll: loadAllJobs,
    getRowLabel: (j) => `${j.kind} (${j.id})`,
    onDone: () => void qc.invalidateQueries({ queryKey: ['admin', 'jobs'] }),
  });

  return (
    <>
      {bulk.element}
      <DataTable
        tableId="admin.jobs"
        data={query.data?.items ?? []}
        columns={cols}
        enableSelection
        bulkActions={bulk.bulkActions}
        getRowLabel={(j) => `${j.kind} ${j.id}`}
        isLoading={query.isLoading}
        error={query.error}
        onRetry={() => void query.refetch()}
        {...pagerProps(pager)}
      />
      <JobDetailDialog jobId={detailId} onClose={() => setDetailId(null)} />
    </>
  );
}

export default function AdminSystemPage() {
  const { t } = useTranslation('core');
  const [urlState, setUrl] = useUrlState({ tab: { default: 'settings', oneOf: ['settings', 'jobs', 'email-templates', 'privacy', 'data-history'] } });
  return (
    <div className="space-y-4">
      <h1 className="text-[length:var(--wk-text-xl)] font-semibold leading-8 tracking-[-0.01em] text-[var(--wk-fg)]">
        {t('admin.systemTitle')}
      </h1>
      <Tabs
        activeId={urlState.tab}
        onChange={(id) => setUrl({ tab: id }, { reset: true })}
        tabs={[
          { id: 'settings', label: t('admin.systemSettings'), content: <SystemSettingsSection /> },
          { id: 'jobs', label: t('admin.jobs'), content: <JobsSection /> },
          { id: 'email-templates', label: t('admin.system.emailTemplates'), content: <EmailTemplatesSection /> },
          { id: 'privacy', label: t('admin.system.privacyTitle'), content: <PrivacyNoticeSection /> },
          { id: 'data-history', label: t('admin.system.dataHistory'), content: <DataHistorySection /> },
        ]}
      />
    </div>
  );
}
