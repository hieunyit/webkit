import React, { useMemo, useState } from 'react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import { useAuth } from '@hieunyit/webkit-core';
import {
  Alert,
  Badge,
  Button,
  Card,
  CardContent,
  CardHeader,
  CardTitle,
  DataRegion,
  FormErrorSummary,
  FormField,
  Input,
  RelativeTime,
  Select,
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
  Textarea,
  applyProblemErrorsToForm,
  useToast,
} from '@hieunyit/webkit-ui';

type Locale = 'vi' | 'en';
type Tpl = { code?: string; locale?: string; subject?: string; body_text?: string; body_html?: string; version?: number; updated_at?: string };

const SAMPLE: Record<string, string> = {
  name: 'Nguyễn Văn A',
  email: 'nguyen.a@example.com',
  link: 'https://app.example.com/action/abc123',
  url: 'https://app.example.com/action/abc123',
  token: 'abc123',
  app_name: 'Webkit',
  expires_in: '24 giờ',
};

/** Thay biến {{ biến }} bằng dữ liệu mẫu để xem trước (không gọi server, không gửi email). */
export function renderTemplatePreview(src: string, vars: Record<string, string> = SAMPLE): string {
  return src.replace(/\{\{\s*\.?([\w.]+)\s*\}\}/g, (_m, k: string) => vars[k] ?? `[${k}]`);
}

/** GET /email-templates (mẫu đã ghi đè) và PUT /email-templates/{code}/{locale} (upsert; sửa mẫu có sẵn cần If-Match theo version). */
export function EmailTemplatesSection() {
  const { t } = useTranslation('core');
  const { api } = useAuth();
  const qc = useQueryClient();
  const { toast } = useToast();
  const query = useQuery({ queryKey: ['admin', 'email-templates'], queryFn: () => api.GET('/email-templates') });
  const items = (query.data?.items ?? []) as Tpl[];

  const [editing, setEditing] = useState<Tpl | null>(null);
  const [code, setCode] = useState('');
  const [locale, setLocale] = useState<Locale>('vi');
  const [subject, setSubject] = useState('');
  const [bodyText, setBodyText] = useState('');
  const [bodyHtml, setBodyHtml] = useState('');
  const [previewOn, setPreviewOn] = useState(false);
  const [errors, setErrors] = useState<string[]>([]);
  const [busy, setBusy] = useState(false);

  const open = (tpl: Tpl | null) => {
    setEditing(tpl ?? {});
    setCode(tpl?.code ?? '');
    setLocale(tpl?.locale === 'en' ? 'en' : 'vi');
    setSubject(tpl?.subject ?? '');
    setBodyText(tpl?.body_text ?? '');
    setBodyHtml(tpl?.body_html ?? '');
    setPreviewOn(false);
    setErrors([]);
  };

  const existing = useMemo(() => items.find((x) => x.code === code.trim() && x.locale === locale), [items, code, locale]);
  const previewDoc = useMemo(
    () => renderTemplatePreview(bodyHtml || `<pre style="font-family:inherit;white-space:pre-wrap">${bodyText.replace(/[<>&]/g, (c) => ({ '<': '&lt;', '>': '&gt;', '&': '&amp;' })[c]!)}</pre>`),
    [bodyHtml, bodyText],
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
      setEditing(null);
      await qc.invalidateQueries({ queryKey: ['admin', 'email-templates'] });
    } catch (err) {
      setErrors(applyProblemErrorsToForm(err, () => undefined, []));
    } finally {
      setBusy(false);
    }
  };

  if (editing) {
    const isNew = !editing.code;
    return (
      <Card>
        <CardHeader bordered>
          <CardTitle>{isNew ? t('admin.system.templateNew') : t('admin.system.templateEdit', { code: editing.code, locale: editing.locale })}</CardTitle>
        </CardHeader>
        <CardContent className="space-y-4">
          <FormErrorSummary errors={errors} />
          <div className="grid gap-4 sm:grid-cols-2">
            <FormField label={t('admin.system.templateCode')} description={t('admin.system.templateCodeHelp')} required>
              <Input value={code} disabled={!isNew} onChange={(e) => setCode(e.target.value)} />
            </FormField>
            <FormField label={t('settings.language')}>
              <Select value={locale} disabled={!isNew} onChange={(e) => setLocale(e.target.value === 'en' ? 'en' : 'vi')}>
                <option value="vi">Tiếng Việt</option>
                <option value="en">English</option>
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
            <Textarea rows={8} value={bodyHtml} onChange={(e) => setBodyHtml(e.target.value)} />
          </FormField>
          {previewOn && (
            <div className="space-y-2 rounded border border-[var(--wk-border)] p-3" data-testid="template-preview">
              <div className="text-[length:var(--wk-text-xs)] text-[var(--wk-muted-fg)]">{t('admin.system.templatePreviewNote')}</div>
              <div className="font-semibold">{renderTemplatePreview(subject)}</div>
              {/* sandbox rỗng: không chạy script, không truy cập origin của ứng dụng */}
              <iframe title={t('admin.system.templatePreview')} sandbox="" srcDoc={previewDoc} className="h-64 w-full bg-white" />
            </div>
          )}
          <div className="flex gap-2 border-t border-[var(--wk-border)] pt-4">
            <Button disabled={busy || !code.trim() || !subject.trim() || !bodyText.trim()} onClick={() => void save()}>
              {busy ? t('app.saving') : t('app.save')}
            </Button>
            <Button variant="outline" onClick={() => setPreviewOn((v) => !v)}>
              {t('admin.system.templatePreview')}
            </Button>
            <Button variant="ghost" onClick={() => setEditing(null)}>
              {t('app.cancel')}
            </Button>
          </div>
        </CardContent>
      </Card>
    );
  }

  return (
    <Card>
      <CardHeader bordered className="sm:flex-row sm:items-center sm:justify-between">
        <CardTitle>{t('admin.system.emailTemplates')}</CardTitle>
        <Button size="sm" onClick={() => open(null)}>
          {t('admin.system.templateNew')}
        </Button>
      </CardHeader>
      <CardContent className="p-0">
        <DataRegion isLoading={query.isLoading} error={query.error} isEmpty={items.length === 0} onRetry={() => void query.refetch()}>
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead>{t('admin.system.templateCode')}</TableHead>
                <TableHead>{t('settings.language')}</TableHead>
                <TableHead>{t('admin.system.templateSubject')}</TableHead>
                <TableHead>{t('admin.system.updatedAt')}</TableHead>
                <TableHead>
                  <span className="sr-only">{t('app.actions')}</span>
                </TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {items.map((x) => (
                <TableRow key={`${x.code}:${x.locale}`}>
                  <TableCell className="font-mono text-[length:var(--wk-text-xs)]">{x.code}</TableCell>
                  <TableCell>
                    <Badge>{x.locale}</Badge>
                  </TableCell>
                  <TableCell>{x.subject}</TableCell>
                  <TableCell>{x.updated_at ? <RelativeTime value={x.updated_at} /> : null}</TableCell>
                  <TableCell>
                    <Button size="sm" variant="outline" onClick={() => open(x)}>
                      {t('admin.actionEdit')}
                    </Button>
                  </TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
        </DataRegion>
      </CardContent>
    </Card>
  );
}
