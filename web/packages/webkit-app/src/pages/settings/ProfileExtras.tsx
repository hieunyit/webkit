import React, { useState } from 'react';
import { useInfiniteQuery, useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import { RequestEmailChangeBodySchema, useAuth, type SavedFilter } from '@hieunyit/webkit-core';
import {
  Alert,
  Button,
  Card,
  CardContent,
  CardHeader,
  CardTitle,
  DataRegion,
  Dialog,
  FormDialog,
  useDiscardChangesGuard,
  FormErrorSummary,
  FormField,
  Input,
  RelativeTime,
  Switch,
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
  applyProblemErrorsToForm,
  useToast,
  useWebkitForm,
} from '@hieunyit/webkit-ui';
import { describeUserAgent } from '../../lib/userAgent';

/** GET /me/login-history (30 ngày gần nhất), phân trang theo page_token. */
export function LoginHistoryCard() {
  const { t } = useTranslation('core');
  const { api } = useAuth();
  const query = useInfiniteQuery({
    queryKey: ['me', 'login-history'],
    initialPageParam: undefined as string | undefined,
    queryFn: ({ pageParam }) =>
      api.GET('/me/login-history', { query: { page_size: 20, ...(pageParam ? { page_token: pageParam } : {}) } }),
    getNextPageParam: (last) => last.next_page_token || undefined,
  });
  const items = query.data?.pages.flatMap((p) => p.items ?? []) ?? [];
  return (
    <Card>
      <CardHeader bordered>
        <CardTitle>{t('settings.profile.loginHistoryTitle')}</CardTitle>
      </CardHeader>
      <CardContent className="p-0">
        <DataRegion isLoading={query.isLoading} error={query.error} isEmpty={items.length === 0} onRetry={() => void query.refetch()}>
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead>{t('settings.profile.loginWhen')}</TableHead>
                <TableHead>{t('settings.profile.loginMethod')}</TableHead>
                <TableHead>IP</TableHead>
                <TableHead>{t('settings.profile.loginDevice')}</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {items.map((e, i) => (
                <TableRow key={`${e.occurred_at}:${i}`}>
                  <TableCell>
                    <RelativeTime value={e.occurred_at} />
                  </TableCell>
                  <TableCell>{e.method}</TableCell>
                  <TableCell>
                    <span className="font-mono text-[length:var(--wk-text-xs)]">{e.ip}</span>
                  </TableCell>
                  <TableCell className="max-w-[320px] truncate" title={e.user_agent}>
                    {e.user_agent ? describeUserAgent(e.user_agent) : null}
                  </TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
          {query.hasNextPage && (
            <div className="p-4">
              <Button variant="outline" disabled={query.isFetchingNextPage} onClick={() => void query.fetchNextPage()}>
                {t('settings.profile.loadMore')}
              </Button>
            </div>
          )}
        </DataRegion>
      </CardContent>
    </Card>
  );
}

/** POST /me/email-changes: gửi liên kết xác nhận tới email mới (cần phiên nâng cấp; xác nhận ở /email/$token). */
export function ChangeEmailButton() {
  const { t } = useTranslation('core');
  const { api } = useAuth();
  const [open, setOpen] = useState(false);
  const [sentEmail, setSentEmail] = useState<string | null>(null);
  const [errors, setErrors] = useState<string[]>([]);
  const form = useWebkitForm(RequestEmailChangeBodySchema, { defaultValues: { new_email: '' } });
  const close = () => {
    setOpen(false);
    form.reset({ new_email: '' });
    setErrors([]);
    setSentEmail(null);
  };
  const discard = useDiscardChangesGuard(sentEmail === null && form.formState.isDirty, close);
  const onSubmit = form.handleSubmit(async ({ new_email }) => {
    setErrors([]);
    const trimmed = new_email.trim();
    try {
      await api.POST('/me/email-changes', { body: { new_email: trimmed } });
      setSentEmail(trimmed);
    } catch (err) {
      setErrors(applyProblemErrorsToForm(err, form.setError, ['new_email']));
    }
  });
  return (
    <>
      <Button variant="outline" onClick={() => setOpen(true)}>
        {t('settings.profile.changeEmail')}
      </Button>
      {/* <form>: Enter gửi; đóng khi đã nhập mà chưa gửi thì hỏi "Bỏ thay đổi?". Giữ một hộp để không nháy khi chuyển sang "đã gửi". */}
      <Dialog
        open={open}
        onClose={discard.requestClose}
        title={t('settings.profile.changeEmailTitle')}
        description={sentEmail ? undefined : t('settings.profile.changeEmailDesc')}
        maxWidthClass="max-w-lg"
        onSubmit={sentEmail ? (e) => e.preventDefault() : onSubmit}
        footer={
          sentEmail ? (
            <Button onClick={close}>{t('app.close')}</Button>
          ) : (
            <>
              <Button variant="outline" onClick={discard.requestClose} disabled={form.formState.isSubmitting}>
                {t('app.cancel')}
              </Button>
              <Button
                type="submit"
                disabled={form.formState.isSubmitting || form.watch('new_email').trim() === ''}
                aria-busy={form.formState.isSubmitting || undefined}
              >
                {t('settings.profile.sendConfirmLink')}
              </Button>
            </>
          )
        }
      >
        <FormErrorSummary errors={errors} />
        {sentEmail ? (
          <Alert variant="success">{t('settings.profile.changeEmailSent', { email: sentEmail })}</Alert>
        ) : (
          <FormField label={t('settings.profile.newEmail')} error={form.formState.errors.new_email?.message} required>
            <Input type="email" autoComplete="email" {...form.register('new_email')} />
          </FormField>
        )}
      </Dialog>
      {discard.element}
    </>
  );
}

/** GET/PATCH /me/notification-preferences: kênh nhận theo loại thông báo; loại bắt buộc (security.*) không tắt được. */
export function NotificationPreferencesCard() {
  const { t, i18n } = useTranslation('core');
  const { api } = useAuth();
  const qc = useQueryClient();
  const { toast } = useToast();
  const key = ['me', 'notification-preferences'];
  const query = useQuery({ queryKey: key, queryFn: () => api.GET('/me/notification-preferences') });
  const save = useMutation({
    mutationFn: (pref: { type: string; is_in_app_enabled?: boolean; is_email_enabled?: boolean; is_digest_enabled?: boolean }) =>
      api.PATCH('/me/notification-preferences', { body: { preferences: [pref] } }),
    onSuccess: (data) => {
      qc.setQueryData(key, data);
      toast({ title: t('settings.profile.prefsSaved'), tone: 'success' });
    },
  });
  const items = query.data?.items ?? [];
  const channels = [
    ['is_in_app_enabled', t('settings.profile.channelInApp')],
    ['is_email_enabled', t('settings.profile.channelEmail')],
    ['is_digest_enabled', t('settings.profile.channelDigest')],
  ] as const;
  return (
    <Card>
      <CardHeader bordered>
        <CardTitle>{t('settings.profile.notifByType')}</CardTitle>
      </CardHeader>
      <CardContent className="p-0">
        <DataRegion isLoading={query.isLoading} error={query.error} isEmpty={items.length === 0} onRetry={() => void query.refetch()}>
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead>{t('settings.profile.notifType')}</TableHead>
                {channels.map(([, label]) => (
                  <TableHead key={label}>{label}</TableHead>
                ))}
              </TableRow>
            </TableHeader>
            <TableBody>
              {items.map((p) => (
                <TableRow key={p.type}>
                  <TableCell>
                    <div className="font-medium">
                      {(i18n.language?.startsWith('en') ? p.label?.en || p.label?.vi : p.label?.vi || p.label?.en) ?? p.type}
                    </div>
                    {p.is_mandatory && <div className="text-[length:var(--wk-text-xs)] text-[var(--wk-muted-fg)]">{t('settings.profile.notifMandatory')}</div>}
                  </TableCell>
                  {channels.map(([field, label]) => (
                    <TableCell key={field}>
                      <Switch
                        aria-label={`${p.type} ${label}`}
                        checked={Boolean(p[field])}
                        disabled={Boolean(p.is_mandatory) || save.isPending}
                        onCheckedChange={(v) => save.mutate({ type: p.type, [field]: v })}
                      />
                    </TableCell>
                  ))}
                </TableRow>
              ))}
            </TableBody>
          </Table>
        </DataRegion>
      </CardContent>
    </Card>
  );
}

/** Đổi tên bộ lọc đã lưu: PATCH /me/saved-filters/{id} kèm If-Match theo version của bộ lọc (không có thì `*`). */
export function RenameFilterButton({ filter }: { filter: SavedFilter }) {
  const { t } = useTranslation('core');
  const { api } = useAuth();
  const qc = useQueryClient();
  const [open, setOpen] = useState(false);
  const [name, setName] = useState(filter.name);
  const [errors, setErrors] = useState<string[]>([]);
  const [busy, setBusy] = useState(false);
  const version = (filter as { version?: number }).version;
  const submit = async () => {
    setBusy(true);
    setErrors([]);
    try {
      await api.PATCH('/me/saved-filters/{saved_filter_id}', {
        path: { saved_filter_id: filter.id },
        body: { name: name.trim() },
        ifMatch: version !== undefined ? `"v${version}"` : '*',
      });
      await qc.invalidateQueries({ queryKey: ['me', 'saved-filters'] });
      setOpen(false);
    } catch (err) {
      setErrors(applyProblemErrorsToForm(err, () => undefined, []));
    } finally {
      setBusy(false);
    }
  };
  return (
    <>
      <Button size="sm" variant="outline" onClick={() => { setName(filter.name); setOpen(true); }}>
        {t('settings.profile.rename')}
      </Button>
      <FormDialog
        open={open}
        onClose={() => setOpen(false)}
        title={t('settings.profile.renameFilterTitle')}
        maxWidthClass="max-w-md"
        isSubmitting={busy}
        isDirty={name.trim() !== filter.name}
        submitDisabled={name.trim() === '' || name.trim() === filter.name}
        onSubmit={(e) => {
          e.preventDefault();
          void submit();
        }}
      >
        <FormErrorSummary errors={errors} />
        <FormField label={t('settings.profile.filterName')} required>
          <Input value={name} maxLength={100} onChange={(e) => setName(e.target.value)} />
        </FormField>
      </FormDialog>
    </>
  );
}
