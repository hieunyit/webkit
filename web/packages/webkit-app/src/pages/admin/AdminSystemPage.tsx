import { PAGE_SIZE_FIELD, PAGE_TOKEN_FIELD, pageSizeProps, pagerProps, useUrlPagination, useUrlState } from '../../lib/urlState';
import { enumLabel } from '../../lib/enumLabel';
import { DataHistorySection } from './system/DataHistorySection';
import { EmailTemplatesSection, type Tpl } from './system/EmailTemplatesSection';
import { JobDetailDialog } from './system/JobDetailDialog';
import { useBulkTable } from '../../bulk/useBulkTable';
import { PrivacyNoticeSection } from './system/PrivacyNoticeSection';
import React, { Suspense, lazy, useCallback, useEffect, useMemo, useRef, useState, useId } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import { Plus } from 'lucide-react';
import { z } from 'zod';
import type { ColumnDef } from '@tanstack/react-table';
import {
  SettingsMaintenanceSchema,
  SettingsMessageSchema,
  SettingsPasswordPolicySchema,
  SettingsSessionSchema,
  SettingsSmtpInputSchema,
  Slot,
  batchItems,
  collectPages,
  defineBulkAction,
  errorText,
  useAuth,
  type JobItem,
  type SystemSettings,
  type SystemSettingsPatch,
} from '@hieunyit/webkit-core';
import {
  Alert,
  Badge,
  Button,
  FormErrorSummary,
  FormField,
  FormPage,
  HubPage,
  Input,
  ListPage,
  LoadingState,
  RelativeTime,
  Switch,
  applyProblemErrorsToForm,
  useConflict412,
  useToast,
  useWebkitForm,
} from '@hieunyit/webkit-ui';

import { RequireBundle } from '../../i18n/lazyBundles';

// P4: Plugin, chi tiết plugin và Danh mục API nạp lười (chunk + bundle i18n `plugins` riêng).
const PluginsSection = lazy(() => import('./plugins/PluginsSection'));
const PluginDetail = lazy(() => import('./plugins/PluginDetail'));
const ApiCatalogSection = lazy(() => import('./plugins/ApiCatalogSection'));

function PluginsLazy({ children }: { children: React.ReactNode }) {
  return (
    <Suspense fallback={<LoadingState rows={4} />}>
      <RequireBundle name="plugins">{children}</RequireBundle>
    </Suspense>
  );
}

// Schema form dựng từ schema zod sinh từ OpenAPI (Settings* của GET/PATCH /settings, spec §5 #31): mọi ràng buộc
// (min/max, pattern tên máy, email hoặc rỗng, tối đa 500 ký tự) lấy từ spec, không viết tay. Tên trường lồng theo
// mục/khoá như body PATCH để lỗi 422 (pointer /core/smtp/from...) gắn thẳng vào ô.
const settingsSchema = z.object({
  core: z.object({
    password_policy: SettingsPasswordPolicySchema.pick({ min_length: true }),
    session: SettingsSessionSchema.pick({ idle_timeout_seconds: true }),
    smtp: SettingsSmtpInputSchema.pick({ host: true, port: true, from: true }),
    banner: z.object({ message: SettingsMessageSchema.pick({ vi: true, en: true }) }),
    maintenance: SettingsMaintenanceSchema.pick({ enabled: true }),
  }),
});

type SettingsFormValues = z.infer<typeof settingsSchema>;

const DEFAULT_VALUES: SettingsFormValues = {
  core: {
    password_policy: { min_length: 12 },
    session: { idle_timeout_seconds: 1800 },
    smtp: { host: '', port: 587, from: '' },
    banner: { message: { vi: '', en: '' } },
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
      banner: { message: { vi: c.banner.message.vi, en: c.banner.message.en === c.banner.message.vi ? '' : c.banner.message.en } },
      maintenance: { enabled: c.maintenance.enabled },
    },
  };
}

/**
 * Giá trị form -> merge-patch theo mục của PATCH /settings (SettingsPatch). Ô tiếng Anh để trống nghĩa là dùng chung bản
 * tiếng Việt. Banner không đổi thì không gửi: lưu một cài đặt khác không được bật lại banner đang tắt.
 */
function toPatch(v: SettingsFormValues, server: SystemSettings | undefined): SystemSettingsPatch {
  const { banner, ...core } = v.core;
  const { vi, en } = banner.message;
  const current = server && toFormValues(server).core.banner.message;
  if (current && current.vi === vi && current.en === en) return { core };
  return { core: { ...core, banner: { enabled: vi !== '', message: { vi, en: vi && (en || vi) } } } };
}

function SettingsGroup({ title, children }: { title: string; children: React.ReactNode }) {
  const id = useId();
  return (
    <section aria-labelledby={id} className="space-y-4 border-b border-[var(--wk-border)] pb-6 last:border-0 last:pb-0">
      <h3 id={id} className="text-[length:var(--wk-text-base)] font-semibold text-[var(--wk-fg)]">
        {title}
      </h3>
      {children}
    </section>
  );
}

/** API tính bằng giây; người dùng nhập phút. Giữ nguyên số lẻ (90 giây = 1,5 phút) thay vì làm tròn mất giá trị cũ. */
function MinutesInput({ seconds, onChange, ...rest }: { seconds: number; onChange: (seconds: number) => void } & Omit<React.ComponentProps<typeof Input>, 'onChange' | 'value'>) {
  return (
    <Input
      {...rest}
      type="number"
      step="any"
      value={Number.isFinite(seconds) ? seconds / 60 : ''}
      onChange={(e) => onChange(e.target.value === '' ? Number.NaN : Math.round(Number(e.target.value) * 60))}
    />
  );
}

/** Giá trị form phẳng theo đường dẫn (core.smtp.host...) cho hộp thoại xung đột 412. */
function SystemSettingsSection() {
  const { t, i18n } = useTranslation('core');
  const { api, user } = useAuth();
  const [testTo, setTestTo] = useState(user?.email ?? '');
  useEffect(() => {
    setTestTo((cur) => cur || (user?.email ?? ''));
  }, [user?.email]);
  const qc = useQueryClient();
  const [errors, setErrors] = useState<string[]>([]);
  const [saved, setSaved] = useState(false);
  const { toast } = useToast();
  // O4: "Gửi thư thử" có trạng thái đang gửi, toast thành công và báo lỗi tại chỗ.
  const testEmail = useMutation({
    mutationFn: (to: string) => api.POST('/settings:testEmail', { body: { to } }),
    meta: { silent: true }, // lỗi hiện tại chỗ (Alert dưới nút), không toast trùng
    onSuccess: (_res, to) => toast({ title: t('admin.testEmailSent', { to }), tone: 'success' }),
  });

  const query = useQuery({
    queryKey: ['admin', 'settings'],
    queryFn: () => api.GET('/settings'),
  });

  // Bản mới nhất của server, kể cả bản nạp lại khi 412.
  const serverRef = useRef<SystemSettings>();
  const form = useWebkitForm(settingsSchema, { defaultValues: DEFAULT_VALUES });
  const fe = form.formState.errors.core;
  // UI-07: 412 khi PATCH /settings -> hộp so sánh chuẩn (useConflict412); "Tải bản mới nhất" nạp lại form.
  const conflict = useConflict412<SettingsFormValues>({
    form,
    loadLatest: async () => {
      serverRef.current = await api.GET('/settings');
      return { values: toFormValues(serverRef.current) };
    },
    fieldLabels: {
      'core.password_policy.min_length': t('admin.passwordMinLength'),
      'core.session.idle_timeout_seconds': t('admin.sessionIdleSeconds'),
      'core.smtp.host': t('admin.smtpHost'),
      'core.smtp.port': t('admin.smtpPort'),
      'core.smtp.from': t('admin.smtpFrom'),
      'core.banner.message.vi': t('admin.bannerMessage'),
      'core.banner.message.en': t('admin.system.bannerMessageEn'),
      'core.maintenance.enabled': t('admin.maintenanceMode'),
    },
  });

  useEffect(() => {
    serverRef.current = query.data;
    if (query.data && !form.formState.isDirty) {
      form.reset(toFormValues(query.data));
    }
  }, [query.data, form]);

  const onSubmit = form.handleSubmit(async (values: SettingsFormValues) => {
    setErrors([]);
    setSaved(false);
    try {
      await api.PATCH('/settings', { body: toPatch(values, serverRef.current) });
      form.reset(values);
      setSaved(true);
      await qc.invalidateQueries({ queryKey: ['admin', 'settings'] });
    } catch (err) {
      if (await conflict.handle(err, values)) return;
      setErrors(applyProblemErrorsToForm(err, form.setError));
    }
  });

  return (
    <div className="space-y-6">
      <FormPage
        headingLevel={2}
        title={t('admin.systemSettings')}
        onSubmit={onSubmit}
        isSubmitting={form.formState.isSubmitting}
        isDirty={form.formState.isDirty}
        conflict={conflict}
        banner={
          <>
            {/* SET-03/N3: cấu hình nới lỏng (MFA, mật khẩu, api.validate_requests khác enforce...) do server trả */}
            {query.data?.warnings.map((w) => (
              <Alert key={w.code} variant="warning" data-testid={`settings-warning-${w.code}`}>
                {(i18n.language.startsWith('en') ? w.message.en : w.message.vi) || w.message.vi}
              </Alert>
            ))}
            <FormErrorSummary errors={errors} />
            {saved && (
              <Alert variant="success" role="status">
                {t('app.savedChanges')}
              </Alert>
            )}
          </>
        }
      >
        <SettingsGroup title={t('admin.system.groupSignIn')}>
          <FormField label={t('admin.passwordMinLength')} error={fe?.password_policy?.min_length?.message}>
            <Input type="number" {...form.register('core.password_policy.min_length', { valueAsNumber: true })} />
          </FormField>
          <FormField
            label={t('admin.system.sessionIdleMinutes')}
            description={t('admin.system.sessionIdleHelp')}
            error={fe?.session?.idle_timeout_seconds?.message}
          >
            <MinutesInput
              seconds={form.watch('core.session.idle_timeout_seconds')}
              onChange={(v) =>
                form.setValue('core.session.idle_timeout_seconds', v, { shouldDirty: true, shouldValidate: form.formState.isSubmitted })
              }
            />
          </FormField>
        </SettingsGroup>
        <SettingsGroup title={t('admin.system.groupEmail')}>
          <FormField label={t('admin.smtpHost')} error={fe?.smtp?.host?.message}>
            <Input {...form.register('core.smtp.host')} />
          </FormField>
          <FormField label={t('admin.smtpPort')} error={fe?.smtp?.port?.message}>
            <Input type="number" {...form.register('core.smtp.port', { valueAsNumber: true })} />
          </FormField>
          <FormField label={t('admin.smtpFrom')} error={fe?.smtp?.from?.message}>
            <Input type="email" {...form.register('core.smtp.from')} />
          </FormField>
          <FormField label={t('admin.testEmailTo')} description={t('admin.system.testEmailHelp')}>
            <Input
              type="email"
              value={testTo}
              onChange={(e) => setTestTo(e.target.value)}
              onKeyDown={(e) => {
                if (e.key === 'Enter') e.preventDefault();
              }}
            />
          </FormField>
          <Button
            variant="outline"
            disabled={testTo.trim() === '' || testEmail.isPending}
            aria-busy={testEmail.isPending || undefined}
            onClick={() => testEmail.mutate(testTo.trim())}
          >
            {testEmail.isPending ? t('admin.testEmailSending') : t('admin.testEmail')}
          </Button>
          {testEmail.isError && (
            <Alert variant="danger" role="alert" data-testid="wk-test-email-error">
              {t('admin.testEmailFailed', { message: errorText(testEmail.error, t) })}
            </Alert>
          )}
        </SettingsGroup>
        <SettingsGroup title={t('admin.system.groupNotice')}>
          <FormField label={t('admin.bannerMessage')} error={fe?.banner?.message?.vi?.message}>
            <Input {...form.register('core.banner.message.vi')} />
          </FormField>
          <FormField
            label={t('admin.system.bannerMessageEn')}
            description={t('admin.system.bannerMessageEnHelp')}
            error={fe?.banner?.message?.en?.message}
          >
            <Input {...form.register('core.banner.message.en')} />
          </FormField>
          <div className="flex items-center justify-between pt-1">
            <span>{t('admin.maintenanceMode')}</span>
            <Switch
              checked={form.watch('core.maintenance.enabled')}
              onCheckedChange={(v) => form.setValue('core.maintenance.enabled', v, { shouldDirty: true })}
            />
          </div>
        </SettingsGroup>
      </FormPage>

      <Slot name="settings.system.sections" className="max-w-[880px] space-y-4" />
    </div>
  );
}

const JOB_STATUSES = ['queued', 'running', 'succeeded', 'failed', 'cancelled', 'expired'] as const;
type JobStatus = (typeof JOB_STATUSES)[number];
const JOBS_URL_SPEC = {
  jstatus: { default: '', oneOf: ['', ...JOB_STATUSES] },
  jkind: { default: '' },
  page_token: PAGE_TOKEN_FIELD,
  page_size: PAGE_SIZE_FIELD,
} as const;

function JobsSection() {
  const { t } = useTranslation('core');
  const [detailId, setDetailId] = useState<string | null>(null);
  const { api } = useAuth();
  const qc = useQueryClient();

  const [pg, setPg] = useUrlState(JOBS_URL_SPEC);
  const status = (pg.jstatus || undefined) as JobStatus | undefined;
  const kind = pg.jkind || undefined;
  // Danh mục loại tác vụ đang có (dữ liệu đã gộp, cùng quyền system:manage).
  const kinds = useQuery({
    queryKey: ['admin', 'jobs', 'kinds'],
    staleTime: 60_000,
    queryFn: () => api.POST('/datasets/{dataset_id}:query', { path: { dataset_id: 'core.jobs' }, body: { group_by: ['kind'] } }),
    select: (r) => r.rows.map((row) => String(row[0])).sort(),
  });
  const query = useQuery({
    queryKey: ['admin', 'jobs', 'list', status, kind, pg.page_token, pg.page_size],
    queryFn: () => api.GET('/jobs', { query: { status, kind, page_token: pg.page_token || undefined, page_size: Number(pg.page_size) } }),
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

  const retryJob = retryMutation.mutate;
  const cancelJob = cancelMutation.mutate;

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
              {enumLabel(t, 'jobStatus', s)}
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
              <Button size="sm" variant="outline" onClick={() => retryJob(row.original.id)}>
                {t('admin.retryJob')}
              </Button>
            )}
            {(row.original.status === 'queued' || row.original.status === 'running') && (
              <Button size="sm" variant="ghost" onClick={() => cancelJob(row.original.id)}>
                {t('admin.cancelJob')}
              </Button>
            )}
          </div>
        ),
      },
    ],
    [t, retryJob, cancelJob],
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
    (max: number) => collectPages((pageToken) => api.GET('/jobs', { query: { status, kind, page_size: 200, page_token: pageToken } }), max),
    [api, status, kind],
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
      <ListPage
        filters={[
          {
            key: 'status',
            label: t('admin.colStatus'),
            value: pg.jstatus,
            options: JOB_STATUSES.map((v) => ({ value: v, label: enumLabel(t, 'jobStatus', v) })),
            onChange: (v) => setPg({ jstatus: v }),
          },
          {
            key: 'kind',
            label: t('admin.colKind'),
            value: pg.jkind,
            valueLabel: pg.jkind || undefined,
            options: (kinds.data ?? []).map((v) => ({ value: v, label: v })),
            onChange: (v) => setPg({ jkind: v }),
          },
        ]}
        tableProps={{
          tableId: 'admin.jobs',
          selectionResetKey: `${pg.jstatus}|${pg.jkind}`,
          data: query.data?.items ?? [],
          columns: cols,
          enableSelection: true,
          bulkActions: bulk.bulkActions,
          getRowLabel: (j: JobItem) => `${j.kind} ${j.id}`,
          isLoading: query.isLoading,
          error: query.error,
          onRetry: () => void query.refetch(),
          ...pagerProps(pager),
          ...pageSizeProps(pg.page_size, setPg),
        }}
      />
      <JobDetailDialog jobId={detailId} onClose={() => setDetailId(null)} />
    </>
  );
}

export default function AdminSystemPage() {
  const { t } = useTranslation('core');
  const [urlState, setUrl] = useUrlState({
    tab: { default: 'settings', oneOf: ['settings', 'jobs', 'email-templates', 'privacy', 'data-history', 'plugins', 'api-catalog'] },
    plugin: { default: '' },
  });
  // Mẫu email đang sửa (null: danh sách, {}: tạo mới) — nút "Mẫu mới" ở header hub.
  const [template, setTemplate] = useState<Tpl | null>(null);
  return (
    <HubPage
      title={t('admin.systemTitle')}
      activeTab={urlState.tab}
      onTabChange={(id) => {
        setTemplate(null);
        setUrl({ tab: id }, { reset: true });
      }}
      detail={
        urlState.plugin ? (
          <PluginsLazy>
            <PluginDetail pluginId={urlState.plugin} onBack={() => setUrl({ plugin: '' })} />
          </PluginsLazy>
        ) : undefined
      }
      tabs={[
        { id: 'settings', label: t('admin.systemSettings'), content: <SystemSettingsSection /> },
        { id: 'jobs', label: t('admin.jobs'), content: <JobsSection /> },
        {
          id: 'email-templates',
          label: t('admin.system.emailTemplates'),
          content: <EmailTemplatesSection editing={template} onEditingChange={setTemplate} />,
          actions: template ? undefined : (
            <Button onClick={() => setTemplate({})}>
              <Plus className="h-4 w-4" aria-hidden="true" />
              {t('admin.system.templateNew')}
            </Button>
          ),
        },
        { id: 'privacy', label: t('admin.system.privacyTitle'), content: <PrivacyNoticeSection /> },
        { id: 'data-history', label: t('admin.system.dataHistory'), content: <DataHistorySection /> },
        {
          id: 'plugins',
          label: t('admin.system.pluginsTab'),
          content: (
            <PluginsLazy>
              <PluginsSection onOpen={(id) => setUrl({ plugin: id })} />
            </PluginsLazy>
          ),
        },
        {
          id: 'api-catalog',
          label: t('admin.system.apiCatalogTab'),
          content: (
            <PluginsLazy>
              <ApiCatalogSection />
            </PluginsLazy>
          ),
        },
      ]}
    />
  );
}
