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
import { AlertTriangle, BellRing, Mail, Palette, Plus, ShieldCheck, Upload, Workflow, X } from 'lucide-react';
import { z } from 'zod';
import type { ColumnDef } from '@tanstack/react-table';
import {
  SettingsBrandSchema,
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
  isHexColor,
  meetsWCAGAA,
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
  Label,
  ListPage,
  LoadingState,
  RelativeTime,
  Switch,
  applyProblemErrorsToForm,
  useConflict412,
  useToast,
  useWebkitForm,
  versionIfMatch,
} from '@hieunyit/webkit-ui';

import { RequireBundle } from '../../i18n/lazyBundles';

// P4: Plugin, chi tiết plugin và Danh mục API nạp lười (chunk + bundle i18n `plugins` riêng).
const PluginsSection = lazy(() => import('./plugins/PluginsSection'));
const IntegrationPoliciesSection = lazy(() => import('./plugins/IntegrationPoliciesSection'));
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
const DEFAULT_BRAND_LOGO = '/brand/logo.svg';
const DEFAULT_BRAND_PRIMARY = '#2563eb';
const MAX_LOGO_FILE_BYTES = 180 * 1024;
const ALLOWED_LOGO_TYPES = new Set(['image/png', 'image/jpeg', 'image/webp', 'image/gif', 'image/svg+xml']);

const settingsSchema = z.object({
  core: z.object({
    brand: SettingsBrandSchema.pick({ name: true, logo: true, primary: true }),
    password_policy: SettingsPasswordPolicySchema.pick({ min_length: true }),
    session: SettingsSessionSchema.pick({ idle_timeout_seconds: true }),
    smtp: SettingsSmtpInputSchema.pick({ host: true, port: true, from: true }),
    banner: z.object({ message: SettingsMessageSchema.pick({ vi: true, en: true }) }),
    maintenance: SettingsMaintenanceSchema.pick({ enabled: true }),
    mcp: z.object({ is_enabled: z.boolean() }),
  }),
});

type SettingsFormValues = z.infer<typeof settingsSchema>;

const DEFAULT_VALUES: SettingsFormValues = {
  core: {
    brand: { name: 'Webkit', logo: DEFAULT_BRAND_LOGO, primary: DEFAULT_BRAND_PRIMARY },
    password_policy: { min_length: 12 },
    session: { idle_timeout_seconds: 1800 },
    smtp: { host: '', port: 587, from: '' },
    banner: { message: { vi: '', en: '' } },
    maintenance: { enabled: false },
    mcp: { is_enabled: false },
  },
};

/** GET /settings -> giá trị form (mục core: brand, password_policy, session, smtp, banner, maintenance). */
function toFormValues(data: SystemSettings): SettingsFormValues {
  const c = data.sections.core;
  return {
    core: {
      brand: {
        name: c.brand?.name ?? 'Webkit',
        logo: c.brand?.logo ?? DEFAULT_BRAND_LOGO,
        primary: c.brand?.primary ?? DEFAULT_BRAND_PRIMARY,
      },
      password_policy: { min_length: c.password_policy.min_length },
      session: { idle_timeout_seconds: c.session.idle_timeout_seconds },
      smtp: { host: c.smtp.host, port: c.smtp.port, from: c.smtp.from },
      banner: { message: { vi: c.banner.message.vi, en: c.banner.message.en === c.banner.message.vi ? '' : c.banner.message.en } },
      maintenance: { enabled: c.maintenance.enabled },
      mcp: { is_enabled: c.mcp?.is_enabled ?? false },
    },
  };
}

/**
 * Giá trị form -> merge-patch theo mục của PATCH /settings (SettingsPatch). Ô tiếng Anh để trống nghĩa là dùng chung bản
 * tiếng Việt. Banner và brand không đổi thì không gửi: lưu một cài đặt khác không ghi đè ngoài ý muốn.
 */
function toPatch(v: SettingsFormValues, server: SystemSettings | undefined): SystemSettingsPatch {
  const { banner, brand, ...core } = v.core;
  const cur = server && toFormValues(server).core;
  const nextCore: NonNullable<SystemSettingsPatch['core']> = { ...core };
  if (!cur || cur.brand.name !== brand.name || cur.brand.logo !== brand.logo || cur.brand.primary !== brand.primary) {
    nextCore.brand = brand;
  }
  const { vi, en } = banner.message;
  if (!cur || cur.banner.message.vi !== vi || cur.banner.message.en !== en) {
    nextCore.banner = { enabled: vi !== '', message: { vi, en: vi && (en || vi) } };
  }
  return { core: nextCore };
}

function SettingsGroup({ title, icon, children }: { title: string; icon: React.ReactNode; children: React.ReactNode }) {
  const id = useId();
  return (
    <section aria-labelledby={id} className="min-w-0 space-y-4 border-b border-[var(--wk-border)] pb-6 last:border-b-0 last:pb-0">
      <div className="flex items-center gap-3">
        <span aria-hidden="true" className="flex h-9 w-9 shrink-0 items-center justify-center rounded-[var(--wk-r-2)] bg-[var(--wk-primary-soft)] text-[var(--wk-primary)]">{icon}</span>
        <h3 id={id} className="text-[length:var(--wk-text-base)] font-semibold text-[var(--wk-fg)]">{title}</h3>
      </div>
      <div className="space-y-4">{children}</div>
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
  const { api, user, refreshMeta } = useAuth();
  const brandLogoId = useId();
  const logoFileRef = useRef<HTMLInputElement>(null);
  const [logoUploadError, setLogoUploadError] = useState<string | null>(null);
  const [testTo, setTestTo] = useState(user?.email ?? '');
  useEffect(() => {
    setTestTo((cur) => cur || (user?.email ?? ''));
  }, [user?.email]);
  const qc = useQueryClient();
  const [errors, setErrors] = useState<string[]>([]);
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
  const form = useWebkitForm(settingsSchema, { defaultValues: DEFAULT_VALUES, draftKey: 'system-settings', draftAfterReset: true });
  const fe = form.formState.errors.core;
  // UI-07: 412 khi PATCH /settings -> hộp so sánh chuẩn (useConflict412); "Tải bản mới nhất" nạp lại form.
  const conflict = useConflict412<SettingsFormValues>({
    form,
    loadLatest: async () => {
      serverRef.current = await api.GET('/settings');
      return { values: toFormValues(serverRef.current) };
    },
    fieldLabels: {
      'core.brand.name': t('admin.system.brandName'),
      'core.brand.logo': t('admin.system.brandLogo'),
      'core.brand.primary': t('admin.system.brandPrimary'),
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

  const brandNameVal = form.watch('core.brand.name');
  const brandLogoVal = form.watch('core.brand.logo');
  const brandPrimaryVal = form.watch('core.brand.primary');
  const primaryContrastOk = !brandPrimaryVal || (isHexColor(brandPrimaryVal) && meetsWCAGAA('#ffffff', brandPrimaryVal));
  const previewLetter = (brandNameVal || 'W').trim().charAt(0).toUpperCase();

  const onLogoFileSelected = (e: React.ChangeEvent<HTMLInputElement>) => {
    const file = e.target.files?.[0];
    e.target.value = '';
    if (!file) return;
    setLogoUploadError(null);
    if (!ALLOWED_LOGO_TYPES.has(file.type)) {
      setLogoUploadError(t('admin.system.brandLogoUnsupported'));
      return;
    }
    if (file.size > MAX_LOGO_FILE_BYTES) {
      setLogoUploadError(t('admin.system.brandLogoTooLarge'));
      return;
    }
    const reader = new FileReader();
    reader.onload = () => {
      const result = typeof reader.result === 'string' ? reader.result : '';
      if (!result) return;
      if (file.type === 'image/svg+xml') {
        const b64 = result.split(',')[1] ?? '';
        try {
          const decoded = atob(b64).toLowerCase();
          if (!decoded.includes('<svg') || decoded.includes('<script') || decoded.includes('<foreignobject') || decoded.includes('javascript:') || /\bon[a-z]+\s*=/.test(decoded)) {
            setLogoUploadError(t('admin.system.brandLogoUnsupported'));
            return;
          }
        } catch {
          setLogoUploadError(t('admin.system.brandLogoUnsupported'));
          return;
        }
      }
      form.setValue('core.brand.logo', result, { shouldDirty: true, shouldValidate: true });
    };
    reader.readAsDataURL(file);
  };

  const onSubmit = form.handleSubmit(async (values: SettingsFormValues) => {
    setErrors([]);
    setLogoUploadError(null);
    if (values.core.brand.primary && (!isHexColor(values.core.brand.primary) || !meetsWCAGAA('#ffffff', values.core.brand.primary))) {
      form.setError('core.brand.primary', { message: t('admin.system.brandPrimaryContrastError') });
      return;
    }
    try {
      await api.PATCH('/settings', { body: toPatch(values, serverRef.current) });
      form.reset(values);
      toast({ title: t('app.savedChanges'), tone: 'success' });
      await Promise.all([
        qc.invalidateQueries({ queryKey: ['admin', 'settings'] }),
        qc.invalidateQueries({ queryKey: ['auth', 'sign-in-config'] }),
        refreshMeta().catch(() => undefined),
      ]);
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
          </>
        }
      >
        <SettingsGroup title={t('admin.system.groupBrand')} icon={<Palette className="h-4 w-4" />}>
          <div className="grid grid-cols-1 gap-4 sm:grid-cols-2">
            <FormField
              label={t('admin.system.brandName')}
              description={t('admin.system.brandNameHelp')}
              error={fe?.brand?.name?.message}
            >
              <Input {...form.register('core.brand.name')} />
            </FormField>
            <FormField
              label={t('admin.system.brandPrimary')}
              description={t('admin.system.brandPrimaryHelp')}
              error={fe?.brand?.primary?.message ?? (!primaryContrastOk ? t('admin.system.brandPrimaryContrastError') : undefined)}
              inputSuffix={
                <input
                  type="color"
                  aria-label={`${t('admin.system.brandPrimary')} (picker)`}
                  value={isHexColor(brandPrimaryVal) && brandPrimaryVal.length === 7 ? brandPrimaryVal : DEFAULT_BRAND_PRIMARY}
                  onChange={(e) =>
                    form.setValue('core.brand.primary', e.target.value, { shouldDirty: true, shouldValidate: true })
                  }
                  className="h-6 w-7 cursor-pointer rounded border border-[var(--wk-control-border)] bg-transparent p-0.5"
                />
              }
            >
              <Input
                placeholder="#2563eb"
                className="pr-12"
                {...form.register('core.brand.primary')}
              />
            </FormField>
          </div>
          <div className="flex flex-col gap-1.5">
            <Label htmlFor={brandLogoId}>{t('admin.system.brandLogo')}</Label>
            <div className="flex flex-wrap items-center gap-2">
              {brandLogoVal ? (
                <img
                  src={brandLogoVal}
                  alt={brandNameVal || 'Logo'}
                  className="h-[var(--wk-control-h)] w-[var(--wk-control-h)] shrink-0 rounded-[var(--wk-r-2)] border border-[var(--wk-border)] bg-[var(--wk-surface)] object-contain p-1"
                />
              ) : (
                <span
                  aria-hidden="true"
                  className="flex h-[var(--wk-control-h)] w-[var(--wk-control-h)] shrink-0 items-center justify-center rounded-[var(--wk-r-2)] text-[length:var(--wk-text-sm)] font-bold text-white"
                  style={{ backgroundColor: isHexColor(brandPrimaryVal) ? brandPrimaryVal : DEFAULT_BRAND_PRIMARY }}
                >
                  {previewLetter}
                </span>
              )}
              <Input
                id={brandLogoId}
                aria-invalid={logoUploadError || fe?.brand?.logo?.message ? true : undefined}
                aria-describedby={
                  logoUploadError || fe?.brand?.logo?.message ? `${brandLogoId}-error` : `${brandLogoId}-desc`
                }
                placeholder="/brand/logo.svg"
                className="min-w-0 flex-1 basis-40"
                {...form.register('core.brand.logo')}
              />
              <input
                ref={logoFileRef}
                type="file"
                accept="image/png,image/jpeg,image/webp,image/gif,image/svg+xml"
                aria-label={t('admin.system.brandLogoUpload')}
                className="sr-only"
                onChange={onLogoFileSelected}
              />
              <Button type="button" variant="outline" onClick={() => logoFileRef.current?.click()}>
                <Upload className="h-4 w-4" aria-hidden="true" />
                {t('admin.system.brandLogoUpload')}
              </Button>
              <Button
                type="button"
                variant="outline"
                onClick={() => {
                  setLogoUploadError(null);
                  form.setValue('core.brand.logo', DEFAULT_BRAND_LOGO, { shouldDirty: true, shouldValidate: true });
                }}
              >
                {t('admin.system.brandLogoDefault')}
              </Button>
              {brandLogoVal && (
                <Button
                  type="button"
                  variant="ghost"
                  onClick={() => {
                    setLogoUploadError(null);
                    form.setValue('core.brand.logo', '', { shouldDirty: true, shouldValidate: true });
                  }}
                >
                  <X className="h-4 w-4" aria-hidden="true" />
                  {t('admin.system.brandLogoClear')}
                </Button>
              )}
            </div>
            {!(logoUploadError || fe?.brand?.logo?.message) && (
              <p id={`${brandLogoId}-desc`} className="text-[length:var(--wk-text-xs)] leading-4 text-[var(--wk-muted-fg)]">
                {t('admin.system.brandLogoHelp')}
              </p>
            )}
            {(logoUploadError || fe?.brand?.logo?.message) && (
              <p
                id={`${brandLogoId}-error`}
                role="alert"
                className="flex items-center gap-1.5 text-[length:var(--wk-text-xs)] font-medium leading-4 text-[var(--wk-danger)]"
              >
                <AlertTriangle className="h-3.5 w-3.5 shrink-0" aria-hidden="true" />
                <span>{logoUploadError ?? fe?.brand?.logo?.message}</span>
              </p>
            )}
          </div>
        </SettingsGroup>
        <SettingsGroup title={t('admin.system.groupSignIn')} icon={<ShieldCheck className="h-4 w-4" />}>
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
        <SettingsGroup title={t('admin.system.groupEmail')} icon={<Mail className="h-4 w-4" />}>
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
        <SettingsGroup title={t('admin.system.groupNotice')} icon={<BellRing className="h-4 w-4" />}>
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
          <div className="flex items-center justify-between gap-4 rounded-[var(--wk-r-2)] bg-[var(--wk-subtle)] p-3">
            <span>{t('admin.maintenanceMode')}</span>
            <Switch
              checked={form.watch('core.maintenance.enabled')}
              aria-label={t('admin.maintenanceMode')}
              onCheckedChange={(v) => form.setValue('core.maintenance.enabled', v, { shouldDirty: true })}
            />
          </div>
        </SettingsGroup>
        <SettingsGroup title={t('admin.system.groupMcp')} icon={<Workflow className="h-4 w-4" />}>
          <div className="flex items-start justify-between gap-4">
            <div>
              <p className="font-medium text-[var(--wk-fg)]">{t('admin.system.mcpEnabled')}</p>
              <p className="text-[length:var(--wk-text-sm)] text-[var(--wk-muted-fg)]">{t('admin.system.mcpEnabledHelp')}</p>
            </div>
            <Switch
              checked={form.watch('core.mcp.is_enabled')}
              aria-label={t('admin.system.mcpEnabled')}
              onCheckedChange={(v) => form.setValue('core.mcp.is_enabled', v, { shouldDirty: true })}
            />
          </div>
          <Alert variant="info">
            <p>{t('admin.system.mcpSetupHelp')}</p>
            <p className="mt-2"><span className="font-medium">{t('admin.system.mcpEndpoint')}:</span> <code className="break-all">{typeof window === 'undefined' ? '/mcp' : `${window.location.origin}/mcp`}</code></p>
            <p className="mt-2">{t('admin.system.mcpTokenHelp')}</p>
          </Alert>
        </SettingsGroup>
      </FormPage>

      <Slot name="settings.system.sections" className="w-full space-y-4" />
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

function canCancelJob(job: JobItem) {
  return job.is_cancellable === true && (job.status === 'queued' || job.status === 'running');
}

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
    mutationFn: (job: JobItem) =>
      api.POST('/jobs/{job_id}:retry', { path: { job_id: job.id }, ifMatch: versionIfMatch(job.version), body: {} }),
    onSuccess: () => void qc.invalidateQueries({ queryKey: ['admin', 'jobs'] }),
  });

  const cancelMutation = useMutation({
    mutationFn: (job: JobItem) =>
      api.POST('/jobs/{job_id}:cancel', { path: { job_id: job.id }, ifMatch: versionIfMatch(job.version), body: {} }),
    onSuccess: () => void qc.invalidateQueries({ queryKey: ['admin', 'jobs'] }),
  });

  const retryJob = retryMutation.mutate;
  const cancelJob = cancelMutation.mutate;
  const labelJob = useCallback((kind: string) => kind === 'notify.send_email' ? t('inbox.emailJobLabel') : kind, [t]);

  const cols = useMemo<ColumnDef<JobItem, any>[]>(
    () => [
      {
        id: 'kind',
        accessorKey: 'kind',
        header: t('admin.colKind'),
        cell: ({ row }) => (
          <div className="space-y-1 [overflow-wrap:anywhere]">
            <span className="font-medium">{labelJob(row.original.kind)}</span>
            <div className="text-[length:var(--wk-text-xs)] text-[var(--wk-muted-fg)] md:hidden">
              <RelativeTime value={row.original.created_at} />
            </div>
          </div>
        ),
      },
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
      { id: 'created_at', accessorKey: 'created_at', header: t('admin.colCreated'), meta: { hideOnMobile: true }, cell: ({ getValue }) => <RelativeTime value={getValue()} /> },
      {
        id: 'actions',
        header: t('app.actions'),
        cell: ({ row }) => (
          <div className="flex flex-wrap items-center gap-2">
            <Button size="sm" variant="ghost" onClick={() => setDetailId(row.original.id)}>
              {t('admin.system.jobDetail')}
            </Button>
            {row.original.status === 'failed' && (
              <Button size="sm" variant="outline" onClick={() => retryJob(row.original)}>
                {t('admin.retryJob')}
              </Button>
            )}
            {canCancelJob(row.original) && (
              <Button size="sm" variant="ghost" onClick={() => cancelJob(row.original)}>
                {t('admin.cancelJob')}
              </Button>
            )}
          </div>
        ),
      },
    ],
    [t, retryJob, cancelJob, labelJob],
  );

  const jobActions = useMemo(
    () => [
      defineBulkAction<JobItem>({
        id: 'cancel',
        label: t('admin.bulk.cancelJobs'),
        variant: 'danger',
        appliesTo: canCancelJob,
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
            valueLabel: pg.jkind ? labelJob(pg.jkind) : undefined,
            options: (kinds.data ?? []).map((v) => ({ value: v, label: labelJob(v) })),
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
              <IntegrationPoliciesSection />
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
