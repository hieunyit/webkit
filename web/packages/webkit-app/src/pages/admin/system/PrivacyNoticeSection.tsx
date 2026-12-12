import React, { useEffect, useState } from 'react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import { useAuth } from '@hieunyit/webkit-core';
import {
  Alert,
  Button,
  Card,
  CardContent,
  CardHeader,
  CardTitle,
  ConfirmDialog,
  DataRegion,
  FormErrorSummary,
  FormField,
  RelativeTime,
  Textarea,
  applyProblemErrorsToForm,
  useToast,
} from '@hieunyit/webkit-ui';

/** GET/PUT /privacy-notice: mỗi lần phát hành tạo phiên bản kế tiếp (cần phiên nâng cấp, quyền system:manage). */
export function PrivacyNoticeSection() {
  const { t } = useTranslation('core');
  const { api } = useAuth();
  const qc = useQueryClient();
  const { toast } = useToast();
  const query = useQuery({ queryKey: ['admin', 'privacy-notice'], queryFn: () => api.GET('/privacy-notice') });
  const [content, setContent] = useState('');
  const [confirm, setConfirm] = useState(false);
  const [errors, setErrors] = useState<string[]>([]);
  const [busy, setBusy] = useState(false);

  useEffect(() => {
    if (query.data) setContent(query.data.content);
  }, [query.data]);

  const publish = async () => {
    setBusy(true);
    setErrors([]);
    try {
      await api.PUT('/privacy-notice', { body: { content } });
      toast({ title: t('admin.system.privacyPublished'), tone: 'success' });
      setConfirm(false);
      await qc.invalidateQueries({ queryKey: ['admin', 'privacy-notice'] });
    } catch (err) {
      setConfirm(false);
      setErrors(applyProblemErrorsToForm(err, () => undefined, []));
    } finally {
      setBusy(false);
    }
  };

  const unchanged = content === (query.data?.content ?? '');
  return (
    <Card className="max-w-[880px]">
      <CardHeader bordered>
        <CardTitle>{t('admin.system.privacyTitle')}</CardTitle>
      </CardHeader>
      <CardContent className="space-y-4">
        <DataRegion isLoading={query.isLoading} error={query.error} isEmpty={false} onRetry={() => void query.refetch()}>
          <FormErrorSummary errors={errors} />
          {query.data && (
            <p className="text-[length:var(--wk-text-sm)] text-[var(--wk-muted-fg)]">
              {t('admin.system.privacyCurrent', { version: query.data.version })} · <RelativeTime value={query.data.published_at} />
            </p>
          )}
          <Alert variant="warning">{t('admin.system.privacyWarning')}</Alert>
          <FormField label={t('admin.system.privacyContent')} required>
            <Textarea rows={14} maxLength={50000} value={content} onChange={(e) => setContent(e.target.value)} />
          </FormField>
          <Button disabled={busy || unchanged || content.trim() === ''} onClick={() => setConfirm(true)}>
            {t('admin.system.privacyPublish')}
          </Button>
        </DataRegion>
      </CardContent>
      <ConfirmDialog
        open={confirm}
        onClose={() => setConfirm(false)}
        onConfirm={publish}
        title={t('admin.system.privacyConfirmTitle')}
        description={t('admin.system.privacyConfirmDesc')}
        loading={busy}
      />
    </Card>
  );
}
