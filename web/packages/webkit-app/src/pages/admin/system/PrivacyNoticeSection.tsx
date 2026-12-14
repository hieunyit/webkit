import React, { useEffect, useState } from 'react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import { isApiError, useAuth } from '@hieunyit/webkit-core';
import {
  Alert,
  ConfirmDialog,
  DataRegion,
  FormErrorSummary,
  FormField,
  FormPage,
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
  const query = useQuery({
    queryKey: ['admin', 'privacy-notice'],
    queryFn: async () => {
      try {
        return await api.GET('/privacy-notice');
      } catch (err) {
        // 404 = chưa phát hành bản nào: mở form trống để phát hành bản đầu tiên, không phải lỗi.
        if (isApiError(err) && err.status === 404) return null;
        throw err;
      }
    },
  });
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
  if (query.isLoading || query.error) {
    return (
      <DataRegion isLoading={query.isLoading} error={query.error} isEmpty={false} onRetry={() => void query.refetch()}>
        {null}
      </DataRegion>
    );
  }
  return (
    <>
      <FormPage
        headingLevel={2}
        title={t('admin.system.privacyTitle')}
        submitLabel={t('admin.system.privacyPublish')}
        submitDisabled={unchanged || content.trim() === ''}
        isSubmitting={busy}
        isDirty={!unchanged}
        onSubmit={(e) => {
          e.preventDefault();
          setConfirm(true);
        }}
        banner={
          <>
            <FormErrorSummary errors={errors} />
            {query.data && (
              <p className="text-[length:var(--wk-text-sm)] text-[var(--wk-muted-fg)]">
                {t('admin.system.privacyCurrent', { version: query.data.version })} · <RelativeTime value={query.data.published_at} />
              </p>
            )}
            {query.data === null && <Alert variant="info">{t('admin.system.privacyNone')}</Alert>}
            <Alert variant="warning">{t('admin.system.privacyWarning')}</Alert>
          </>
        }
      >
        <FormField label={t('admin.system.privacyContent')} required>
          <Textarea rows={14} maxLength={50000} value={content} onChange={(e) => setContent(e.target.value)} />
        </FormField>
      </FormPage>
      <ConfirmDialog
        open={confirm}
        onClose={() => setConfirm(false)}
        onConfirm={publish}
        title={t('admin.system.privacyConfirmTitle')}
        description={t('admin.system.privacyConfirmDesc')}
        loading={busy}
      />
    </>
  );
}
