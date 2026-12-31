import React, { useMemo, useState } from 'react';
import type { ColumnDef } from '@tanstack/react-table';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import { useAuth } from '@hieunyit/webkit-core';
import {
  Alert,
  Badge,
  Button,
  FormErrorSummary,
  FormField,
  FormPage,
  Input,
  ListPage,
  RelativeTime,
  Select,
  Textarea,
  applyProblemErrorsToForm,
  useToast,
} from '@hieunyit/webkit-ui';

const EmailPreviewFrame = React.lazy(async () => ({
  default: (await import('./EmailPreviewFrame')).EmailPreviewFrame,
}));

type Locale = 'vi' | 'en';
export type Tpl = { code?: string; locale?: string; subject?: string; body_text?: string; body_html?: string; version?: number; updated_at?: string };

const SAMPLE_VI: Record<string, string> = {
  name: 'Nguyễn Văn A',
  email: 'nguyen.a@example.com',
  link: 'https://app.example.com/action/abc123',
  url: 'https://app.example.com/action/abc123',
  token: 'abc123',
  app_name: 'Webkit',
  expires_in: '24 giờ',
};

const SAMPLE_EN: Record<string, string> = {
  name: 'Alex Nguyen',
  email: 'alex.nguyen@example.com',
  link: 'https://app.example.com/action/abc123',
  url: 'https://app.example.com/action/abc123',
  token: 'abc123',
  app_name: 'Webkit',
  expires_in: '24 hours',
};

/** Thay biến {{ biến }} bằng dữ liệu mẫu để xem trước (không gọi server, không gửi email). */
export function renderTemplatePreview(src: string, vars: Record<string, string> = SAMPLE_VI): string {
  return src.replace(/\{\{\s*\.?([\w.]+)\s*\}\}/g, (_m, k: string) => vars[k] ?? `[${k}]`);
}

/** Mẫu đang sửa: `{}` là tạo mới, null là đang ở danh sách. Hub giữ trạng thái này (nút "Mẫu mới" ở header hub). */
interface EmailTemplatesSectionProps {
  editing: Tpl | null;
  onEditingChange: (tpl: Tpl | null) => void;
}

/** GET /email-templates (mẫu đã ghi đè) và PUT /email-templates/{code}/{locale} (upsert; sửa mẫu có sẵn cần If-Match theo version). */
export function EmailTemplatesSection({ editing, onEditingChange }: EmailTemplatesSectionProps) {
  const { t } = useTranslation('core');
  const { api } = useAuth();
  const query = useQuery({ queryKey: ['admin', 'email-templates'], queryFn: () => api.GET('/email-templates') });
  const items = useMemo(() => ((query.data?.items ?? []) as Tpl[]).map((x) => ({ ...x, id: `${x.code}:${x.locale}` })), [query.data]);

  const columns = useMemo<ColumnDef<Tpl & { id: string }, any>[]>(
    () => [
      {
        id: 'code',
        accessorKey: 'code',
        header: t('admin.system.templateCode'),
        cell: ({ row }) => <span className="font-mono text-[length:var(--wk-text-xs)]">{row.original.code}</span>,
      },
      { id: 'locale', accessorKey: 'locale', header: t('settings.language'), cell: ({ row }) => <Badge>{row.original.locale}</Badge> },
      { id: 'subject', accessorKey: 'subject', header: t('admin.system.templateSubject') },
      {
        id: 'updated_at',
        accessorKey: 'updated_at',
        header: t('admin.system.updatedAt'),
        cell: ({ row }) => (row.original.updated_at ? <RelativeTime value={row.original.updated_at} /> : null),
      },
      {
        id: 'actions',
        header: t('app.actions'),
        enableSorting: false,
        cell: ({ row }) => (
          <Button size="sm" variant="outline" onClick={() => onEditingChange(row.original)}>
            {t('admin.actionEdit')}
          </Button>
        ),
      },
    ],
    [t, onEditingChange],
  );

  if (editing) {
    return (
      <TemplateEditor
        key={`${editing.code ?? ''}:${editing.locale ?? ''}`}
        tpl={editing}
        items={items}
        onClose={() => onEditingChange(null)}
      />
    );
  }

  return (
    <ListPage
      tableProps={{
        tableId: 'admin.email-templates',
        data: items,
        columns,
        isLoading: query.isLoading,
        error: query.error,
        onRetry: () => void query.refetch(),
        onCreate: () => onEditingChange({}),
        createLabel: t('admin.system.templateNew'),
      }}
    />
  );
}

/** Form sửa/tạo mẫu (FormPage nhúng trong hub). */
function TemplateEditor({ tpl, items, onClose }: { tpl: Tpl; items: Tpl[]; onClose: () => void }) {
  const { t } = useTranslation('core');
  const { api } = useAuth();
  const qc = useQueryClient();
  const { toast } = useToast();
  const [code, setCode] = useState(tpl.code ?? '');
  const [locale, setLocale] = useState<Locale>(tpl.locale === 'en' ? 'en' : 'vi');
  const [subject, setSubject] = useState(tpl.subject ?? '');
  const [bodyText, setBodyText] = useState(tpl.body_text ?? '');
  const [bodyHtml, setBodyHtml] = useState(tpl.body_html ?? '');
  const [previewOn, setPreviewOn] = useState(false);
  const [errors, setErrors] = useState<string[]>([]);
  const [busy, setBusy] = useState(false);
  const isNew = !tpl.code;
  const dirty =
    code !== (tpl.code ?? '') ||
    subject !== (tpl.subject ?? '') ||
    bodyText !== (tpl.body_text ?? '') ||
    bodyHtml !== (tpl.body_html ?? '');

  const existing = useMemo(() => items.find((x) => x.code === code.trim() && x.locale === locale), [items, code, locale]);
  const previewDoc = useMemo(
    () =>
      renderTemplatePreview(
        bodyHtml || `<pre style="font-family:inherit;white-space:pre-wrap">${bodyText.replace(/[<>&]/g, (c) => ({ '<': '&lt;', '>': '&gt;', '&': '&amp;' })[c]!)}</pre>`,
        locale === 'en' ? SAMPLE_EN : SAMPLE_VI,
      ),
    [bodyHtml, bodyText, locale],
  );

  const save = async () => {
    setBusy(true);
    setErrors([]);
    try {
      await api.PUT('/email-templates/{code}/{locale}', {
        path: { code: code.trim(), locale },
        body: { subject, body_text: bodyText, body_html: bodyHtml },
        ...(existing?.version !== undefined ? { ifMatch: `"v${existing.version}"` } : {}),
      });
      toast({ title: t('admin.system.templateSaved'), tone: 'success' });
      onClose();
      await qc.invalidateQueries({ queryKey: ['admin', 'email-templates'] });
    } catch (err) {
      setErrors(applyProblemErrorsToForm(err, () => undefined, []));
    } finally {
      setBusy(false);
    }
  };

  return (
    <FormPage
      headingLevel={2}
      title={isNew ? t('admin.system.templateNew') : t('admin.system.templateEdit', { code: tpl.code, locale: tpl.locale })}
      isSubmitting={busy}
      isDirty={dirty}
      submitDisabled={!code.trim() || !subject.trim() || !bodyText.trim()}
      onCancel={onClose}
      onSubmit={(e) => {
        e.preventDefault();
        void save();
      }}
      banner={<FormErrorSummary errors={errors} />}
      footerStart={
        <Button variant="outline" onClick={() => setPreviewOn((v) => !v)}>
          {t('admin.system.templatePreview')}
        </Button>
      }
    >
      <div className="grid gap-4 sm:grid-cols-2">
        <FormField label={t('admin.system.templateCode')} description={t('admin.system.templateCodeHelp')} required>
          <Input value={code} disabled={!isNew} onChange={(e) => setCode(e.target.value)} />
        </FormField>
        <FormField label={t('settings.language')}>
          <Select value={locale} disabled={!isNew} onChange={(e) => setLocale(e.target.value === 'en' ? 'en' : 'vi')}>
            <option value="vi">{t('app.localeVietnamese')}</option>
            <option value="en">{t('app.localeEnglish')}</option>
          </Select>
        </FormField>
      </div>
      {isNew && existing && <Alert variant="info">{t('admin.system.templateExists')}</Alert>}
      <FormField label={t('admin.system.templateSubject')} required>
        <Input value={subject} onChange={(e) => setSubject(e.target.value)} />
      </FormField>
      <FormField label={t('admin.system.templateBodyText')} required>
        <Textarea rows={8} value={bodyText} onChange={(e) => setBodyText(e.target.value)} />
      </FormField>
      <FormField label={t('admin.system.templateBodyHtml')}>
        <Textarea className="font-mono text-[length:var(--wk-text-sm)]" rows={8} value={bodyHtml} onChange={(e) => setBodyHtml(e.target.value)} />
      </FormField>
      {previewOn && (
        <div className="min-w-0 space-y-3 rounded-[var(--wk-r-2)] border border-[var(--wk-border)] bg-[var(--wk-subtle)] p-3 sm:p-4" data-testid="template-preview">
          <div className="text-[length:var(--wk-text-xs)] text-[var(--wk-muted-fg)]">{t('admin.system.templatePreviewNote')}</div>
          <div className="break-words font-semibold">{renderTemplatePreview(subject)}</div>
          <React.Suspense fallback={<div role="status" className="h-64">{t('admin.system.templatePreview')}</div>}>
            <EmailPreviewFrame title={t('admin.system.templatePreview')} html={previewDoc} />
          </React.Suspense>
        </div>
      )}
    </FormPage>
  );
}
