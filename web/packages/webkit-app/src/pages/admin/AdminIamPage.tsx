import React, { useCallback, useMemo, useState } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import { Plus } from 'lucide-react';
import type { ColumnDef } from '@tanstack/react-table';
import {
  Slot,
  batchItems,
  collectPages,
  defineBulkAction,
  errorText,
  isApiError,
  useAuth,
  useHasAnyPermission,
  usePermission,
  useSlot,
  type Group,
  type ListResponse,
  type SavedFilter,
  type ServiceAccount,
  type User,
  CreateGroupBodySchema,
  CreateServiceAccountBodySchema,
  UserInviteRequestSchema,
} from '@hieunyit/webkit-core';
import {
  Badge,
  Button,
  Alert,
  Card,
  CardContent,
  CardHeader,
  CardTitle,
  ConfirmDialog,
  CopyableValue,
  DetailPage,
  DetailPageFallback,
  FormDialog,
  FormErrorSummary,
  FormField,
  Input,
  ListPage,
  RelativeTime,
  HubPage,
  StatusDot,
  applyProblemErrorsToForm,
  useIdempotencyKey,
  useToast,
  useWebkitForm,
  type HubTab,
  type ListFilter,
  type StatusDotTone,
} from '@hieunyit/webkit-ui';
import { ExportDialog } from '../../dataio/ExportDialog';
import { useBulkTable } from '../../bulk/useBulkTable';
import { CsvTooLargeError, downloadListCsv } from '../../dataio/api';
import { PAGE_SIZE_FIELD, PAGE_TOKEN_FIELD, pageSizeProps, pagerProps, useUrlPagination, useUrlState } from '../../lib/urlState';
import { useBreadcrumbTail } from '../../shell/BreadcrumbTail';
import { UserActions } from './UserActions';
import { BatchInviteDialog } from './users/BatchInviteDialog';
import { UserIdentitiesTab } from './users/UserIdentitiesTab';
import { AuthMethodsCell, UserGroupsCell } from './UserCells';
import { GroupDetail } from './groups/GroupDetail';
import { ServiceAccountDetail } from './service-accounts/ServiceAccountDetail';
import { SubjectPicker } from '../../lib/SubjectPicker';
import { enumLabel } from '../../lib/enumLabel';
import { UnusedTokensSection } from './system/UnusedTokensSection';
import { useAuditActionLabel } from './audit/AuditSection';
import { EffectivePermissionsTab, OwnershipsCard, UserOverviewTab, UserSessionsTab, UserTokensTab } from './UserDetailPanels';

// Schema sinh từ OpenAPI (POST /users, /groups, /service-accounts), spec §5 #31.
const inviteSchema = UserInviteRequestSchema.pick({ email: true, name: true });
const groupSchema = CreateGroupBodySchema;
const saSchema = CreateServiceAccountBodySchema;

function getInitials(name?: string, email?: string): string {
  const source = (name || email || 'U').trim();
  const parts = source.split(/\s+/).filter(Boolean);
  if (parts.length >= 2) {
    return `${parts[0]![0] ?? ''}${parts[parts.length - 1]![0] ?? ''}`.toUpperCase();
  }
  return source.slice(0, 2).toUpperCase();
}

function userStatusMeta(status: string, t: (k: string) => string): { label: string; tone: StatusDotTone; badgeVariant: 'success' | 'primary' | 'warning' | 'default' } {
  switch (status) {
    case 'active':
      return { label: t('admin.statusActive'), tone: 'success', badgeVariant: 'success' };
    case 'invited':
      return { label: t('admin.statusInvited'), tone: 'primary', badgeVariant: 'primary' };
    case 'locked':
      return { label: t('admin.statusLocked'), tone: 'warning', badgeVariant: 'warning' };
    default:
      return { label: t('admin.statusDisabled'), tone: 'muted', badgeVariant: 'default' };
  }
}

/** Hộp thoại tạo mới của hub IAM: nút mở nằm ở header hub (HubPage tab.actions), hộp thoại nằm trong mục tương ứng. */
type IamDialog = 'invite' | 'batch' | 'group' | 'sa' | null;
interface IamSectionProps {
  dialog: IamDialog;
  setDialog: (d: IamDialog) => void;
}

const USER_STATUSES = ['active', 'invited', 'locked', 'disabled'] as const;
const SAVED_FILTER_TARGET = 'admin.users';

/** Số đếm trên tab (GET ...?page_size=1&include_total=true). */
function useTabCount(path: '/users' | '/groups' | '/service-accounts', key: string, enabled: boolean): number | undefined {
  const { api } = useAuth();
  return useQuery({
    enabled,
    queryKey: ['admin', key, 'count'],
    queryFn: () => api.GET(path, { query: { page_size: 1, include_total: true } }),
    select: (r) => r.total_size ?? r.items.length,
  }).data;
}

const USERS_URL_SPEC = {
  tab: { default: 'users' },
  q: { default: '' },
  order: { default: 'name' },
  user: { default: '' },
  status: { default: '' },
  group: { default: '' },
  page_token: PAGE_TOKEN_FIELD,
  page_size: PAGE_SIZE_FIELD,
} as const;

function UsersSection({ dialog, setDialog }: IamSectionProps) {
  const { t } = useTranslation('core');
  const { api } = useAuth();
  const qc = useQueryClient();
  const canManage = usePermission('user:manage');
  const { toast } = useToast();

  const [urlState, setUrl] = useUrlState(USERS_URL_SPEC);
  const q = urlState.q;
  const searchThreshold = canManage.allowed ? 2 : 3;
  const searchQuery = q.trim().length >= searchThreshold ? q.trim() : '';
  const needsSearch = !canManage.allowed && !searchQuery;
  const orderBy = urlState.order;
  const status = urlState.status;
  const groupId = urlState.group;
  const setOrderBy = (v: string) => setUrl({ order: v });
  const userQuery = useQuery({
    queryKey: ['admin', 'users', 'detail', urlState.user],
    enabled: Boolean(urlState.user),
    queryFn: () => api.GET('/users/{user_id}', { path: { user_id: urlState.user } }),
  });
  const selectedUser: User | null = urlState.user ? (userQuery.data ?? null) : null;
  const setSelectedUser = (u: User | null) => setUrl({ user: u?.id ?? '' });
  useBreadcrumbTail(selectedUser?.name);
  const openInvite = dialog === 'invite';
  const openBatch = dialog === 'batch';
  const [exportOpen, setExportOpen] = useState(false);
  const [disableTargets, setDisableTargets] = useState<User[]>([]);
  const [errors, setErrors] = useState<string[]>([]);
  const idem = useIdempotencyKey(openInvite);

  const usersQuery = useQuery({
    enabled: !needsSearch,
    queryKey: ['admin', 'users', 'list', { q: searchQuery, orderBy, status, groupId, pageToken: urlState.page_token, pageSize: urlState.page_size }],
    // Spec: items là User | UserRef (UserRef khi dùng `fields`); không dùng `fields` nên là User.
    queryFn: async ({ signal }) =>
      (await api.GET('/users', {
        query: {
          q: searchQuery || undefined,
          status: status || undefined,
          group_id: groupId || undefined,
          order_by: orderBy || undefined,
          page_token: urlState.page_token || undefined,
          page_size: Number(urlState.page_size),
        },
        signal,
      })) as ListResponse<User>,
  });

  const pager = useUrlPagination(urlState.page_token, setUrl, usersQuery.data?.next_page_token);
  // GET /users chỉ đếm khi được hỏi: đếm một lần cho mỗi bộ lọc, không đếm lại ở từng trang. Thiếu tổng thật thì chân
  // bảng hiện số dòng của trang và "Chọn tất cả N" không bao giờ xuất hiện.
  const onePage = !urlState.page_token && usersQuery.data !== undefined && !usersQuery.data.next_page_token;
  const totalQuery = useQuery({
    queryKey: ['admin', 'users', 'total', { q: searchQuery, status, groupId }],
    enabled: usersQuery.data !== undefined && usersQuery.data.total_size === undefined && !onePage,
    queryFn: ({ signal }) =>
      api.GET('/users', {
        query: { q: searchQuery || undefined, status: status || undefined, group_id: groupId || undefined, page_size: 1, include_total: true },
        signal,
      }),
  });

  const groupsQuery = useQuery({
    enabled: canManage.allowed,
    queryKey: ['admin', 'groups', 'options'],
    queryFn: () => api.GET('/groups'),
  });
  const groupName = (id: string) => groupsQuery.data?.items.find((g) => g.id === id)?.name ?? id;

  const savedQuery = useQuery({
    enabled: canManage.allowed,
    queryKey: ['me', 'saved-filters', SAVED_FILTER_TARGET],
    // Spec GET /me/saved-filters không có tham số `target`: lọc phía client.
    queryFn: () => api.GET('/me/saved-filters'),
    select: (r) => ({ ...r, items: r.items.filter((f) => f.target === SAVED_FILTER_TARGET) }),
  });
  const applySavedFilter = (f: SavedFilter) => {
    const sp = new URLSearchParams(f.query);
    setUrl({ q: sp.get('q') ?? '', status: sp.get('status') ?? '', group: sp.get('group') ?? '' });
  };
  const saveCurrentFilter = async (name: string) => {
    const sp = new URLSearchParams();
    if (q) sp.set('q', q);
    if (status) sp.set('status', status);
    if (groupId) sp.set('group', groupId);
    await api.POST('/me/saved-filters', {
      body: { name, target: SAVED_FILTER_TARGET, query: sp.toString(), is_shared: false },
      idempotencyKey: crypto.randomUUID(),
    });
    await qc.invalidateQueries({ queryKey: ['me', 'saved-filters'] });
  };

  const filters: ListFilter[] = [
    {
      key: 'status',
      label: t('admin.filterStatus'),
      value: status,
      options: USER_STATUSES.map((st) => ({ value: st, label: userStatusMeta(st, t).label })),
      onChange: (v) => setUrl({ status: v }),
    },
    {
      key: 'group',
      label: t('admin.filterGroup'),
      value: groupId,
      valueLabel: groupId ? groupName(groupId) : undefined,
      options: (groupsQuery.data?.items ?? []).map((g) => ({ value: g.id, label: g.name })),
      onChange: (v) => setUrl({ group: v }),
    },
  ];

  const historyQuery = useQuery({
    queryKey: ['admin', 'users', selectedUser?.id, 'history'],
    enabled: Boolean(selectedUser),
    queryFn: () => api.GET('/users/{user_id}/history', { path: { user_id: selectedUser!.id } }),
  });

  const extraUserTabs = useSlot('user.detail.tabs');
  const actionLabel = useAuditActionLabel(Boolean(selectedUser));

  const inviteForm = useWebkitForm(inviteSchema, { defaultValues: { email: '', name: '' } });

  const onInvite = inviteForm.handleSubmit(async (values) => {
    setErrors([]);
    try {
      await api.POST('/users', { body: values, idempotencyKey: idem.key });
      setDialog(null);
      inviteForm.reset();
      await qc.invalidateQueries({ queryKey: ['admin', 'users'] });
    } catch (err) {
      setErrors(applyProblemErrorsToForm(err, inviteForm.setError, ['email', 'name']));
    }
  });

  const disableMutation = useMutation({
    mutationFn: async (users: User[]) => {
      for (const u of users) {
        await api.GET('/users/{user_id}', { path: { user_id: u.id } }); // caches the ETag: :disable requires If-Match (API-5)
        await api.POST('/users/{user_id}:disable', { path: { user_id: u.id }, body: { reason: 'Admin disabled' } });
      }
    },
    onSuccess: () => {
      setDisableTargets([]);
      setSelectedUser(null);
      void qc.invalidateQueries({ queryKey: ['admin', 'users'] });
    },
  });

  const userBulkActions = useMemo(
    () => [
      defineBulkAction<User, { reason: string }>({
        id: 'disable',
        label: t('admin.actionDisable'),
        permission: 'user:manage',
        variant: 'danger',
        supportsFilter: true,
        appliesTo: (u) => u.status !== 'disabled',
        initialParams: { reason: t('admin.bulk.disableReasonDefault') },
        validateParams: (p) => (p.reason.trim() ? undefined : t('admin.bulk.reasonRequired')),
        paramsForm: ({ value, onChange }) => (
          <FormField label={t('admin.bulk.disableReason')} required>
            <Input value={value.reason} onChange={(e) => onChange({ reason: e.target.value })} />
          </FormField>
        ),
        run: ({ api: c, params, idempotencyKey, ...ctx }) =>
          c.POST('/users:batchDisable', { body: { ...batchItems(ctx), reason: params.reason.trim() }, idempotencyKey }),
      }),
      defineBulkAction<User>({
        id: 'enable',
        label: t('admin.bulk.enable'),
        permission: 'user:manage',
        confirm: { danger: false },
        supportsFilter: true,
        appliesTo: (u) => u.status === 'disabled',
        run: ({ api: c, idempotencyKey, ...ctx }) => c.POST('/users:batchEnable', { body: batchItems(ctx), idempotencyKey }),
      }),
      defineBulkAction<User>({
        id: 'resend-invitation',
        label: t('admin.bulk.resendInvitation'),
        permission: 'user:manage',
        mode: 'per_item',
        confirm: { danger: false },
        appliesTo: (u) => u.status === 'invited',
        run: ({ api: c, idempotencyKey, ...ctx }) => c.POST('/users:batchResendInvitation', { body: batchItems(ctx), idempotencyKey }),
      }),
    ],
    [t],
  );
  const listQ = searchQuery || undefined;
  // "Chọn tất cả N" và "Thử lại": tải các dòng (kèm version) qua GET /users với cùng bộ lọc (spec 5.1: lô gửi items).
  const loadAllUsers = useCallback(
    (max: number) =>
      collectPages(
        async (pageToken) =>
          (await api.GET('/users', {
            query: { q: listQ, status: status || undefined, group_id: groupId || undefined, page_size: 200, include_total: true, page_token: pageToken },
          })) as ListResponse<User>,
        max,
      ),
    [api, listQ, status, groupId],
  );
  const bulk = useBulkTable<User>({
    tableId: 'admin.users',
    actions: userBulkActions,
    loadAll: loadAllUsers,
    getRowLabel: (u) => u.email,
    onDone: () => void qc.invalidateQueries({ queryKey: ['admin', 'users'] }),
  });

  const columns = useMemo<ColumnDef<User, any>[]>(
    () => [
      {
        id: 'name',
        accessorKey: 'name',
        header: t('admin.colUser'),
        cell: ({ row }) => {
          const u = row.original;
          return (
            <div className="flex items-center gap-3">
              <span className="flex h-9 w-9 shrink-0 items-center justify-center rounded-[var(--wk-r-2)] border border-[var(--wk-border)] bg-[var(--wk-primary-soft)] text-[length:var(--wk-text-xs)] font-semibold text-[var(--wk-primary)]">
                {getInitials(u.name, u.email)}
              </span>
              <span className="flex min-w-0 flex-col">
                <span className="font-semibold text-[var(--wk-fg)]">{u.name}</span>
                <span className="text-[length:var(--wk-text-xs)] text-[var(--wk-muted-fg)] [overflow-wrap:anywhere]">{u.email}</span>
              </span>
            </div>
          );
        },
      },
      {
        id: 'status',
        meta: { nowrap: true },
        accessorKey: 'status',
        header: t('admin.colStatus'),
        cell: ({ getValue }) => {
          const meta = userStatusMeta(String(getValue()), t);
          return <StatusDot tone={meta.tone}>{meta.label}</StatusDot>;
        },
      },
      {
        id: 'groups',
        meta: { hideOnMobile: true },
        header: t('admin.colGroups'),
        enableSorting: false,
        cell: ({ row }) => <UserGroupsCell groups={row.original.groups} />,
      },
      {
        id: 'auth_methods',
        meta: { nowrap: true, hideOnMobile: true },
        header: t('admin.colSignIn'),
        enableSorting: false,
        cell: ({ row }) => <AuthMethodsCell methods={row.original.auth_methods} />,
      },
      {
        id: 'is_mfa_enrolled',
        meta: { nowrap: true, hideOnMobile: true },
        accessorKey: 'is_mfa_enrolled',
        header: t('admin.colMfa'),
        enableSorting: false,
        cell: ({ getValue }) =>
          getValue() ? (
            t('admin.mfaEnrolled')
          ) : (
            <span className="text-[var(--wk-muted-fg)]">{t('admin.mfaNotEnrolled')}</span>
          ),
      },
      {
        id: 'last_login_at',
        meta: { nowrap: true, hideOnMobile: true },
        accessorKey: 'last_login_at',
        header: t('admin.colLastLogin'),
        cell: ({ getValue }) =>
          getValue() ? (
            <RelativeTime value={getValue()} />
          ) : (
            <span className="text-[var(--wk-muted-fg)]">{t('admin.neverLoggedIn')}</span>
          ),
      },
      {
        id: 'id',
        meta: { nowrap: true, defaultHidden: true },
        accessorKey: 'id',
        header: 'ID',
        cell: ({ getValue }) => <CopyableValue value={String(getValue())} />,
      },
    ],
    [t],
  );

  const single = disableTargets.length === 1 ? disableTargets[0] : null;
  const disableDialog = (
    <ConfirmDialog
      open={disableTargets.length > 0}
      onClose={() => setDisableTargets([])}
      onConfirm={async () => {
        if (disableTargets.length > 0) await disableMutation.mutateAsync(disableTargets);
      }}
      title={`${t('admin.actionDisable')} ${single?.name ?? ''}`.trim()}
      affectedCount={disableTargets.length}
      affectedSummary={single ? single.email : disableTargets.map((u) => u.email).join(', ')}
      requireConfirmText={single?.email}
      loading={disableMutation.isPending}
    />
  );

  if (urlState.user && !selectedUser) {
    return (
      <DetailPageFallback
        onBack={() => setSelectedUser(null)}
        backLabel={t('admin.users.title')}
        isLoading={userQuery.isLoading}
        error={userQuery.error}
        onRetry={() => void userQuery.refetch()}
      />
    );
  }

  if (selectedUser) {
    const statusInfo = userStatusMeta(selectedUser.status, t);
    return (
      <div className="space-y-4">
        <DetailPage
          onBack={() => setSelectedUser(null)}
          backLabel={t('admin.users.title')}
          title={selectedUser.name}
          subtitle={selectedUser.email}
          copyableId={selectedUser.id}
          avatar={
            <span className="flex h-12 w-12 shrink-0 items-center justify-center rounded-[var(--wk-r-3)] border border-[var(--wk-border)] bg-[var(--wk-primary-soft)] text-[length:var(--wk-text-sm)] font-semibold text-[var(--wk-primary)]">
              {getInitials(selectedUser.name, selectedUser.email)}
            </span>
          }
          statusBadge={
            <Badge variant={statusInfo.badgeVariant} dot>
              {statusInfo.label}
            </Badge>
          }
          banner={
            selectedUser.status === 'locked' ? (
              <Alert variant="warning" data-testid="wk-locked-banner">
                <span className="font-semibold">{t('admin.lockedBannerTitle')}</span>{' '}
                {t('admin.lockedBannerBody')}
              </Alert>
            ) : undefined
          }
          actions={
            <>
            <UserActions
              user={selectedUser}
              onChanged={() => {
                void qc.invalidateQueries({ queryKey: ['admin', 'users'] });
              }}
            />
            {selectedUser.status !== 'disabled' && (
              <Button
                variant="danger"
                disabledReason={
                  canManage.allowed
                    ? undefined
                    : t('admin.requiresPermission', { permission: 'user:manage' })
                }
                onClick={() => setDisableTargets([selectedUser])}
              >
                {t('admin.actionDisable')}
              </Button>
            )}
            </>
          }
          aside={
            <div className="space-y-4">
            <Card>
              <CardHeader bordered>
                <CardTitle>{t('admin.infoSection')}</CardTitle>
              </CardHeader>
              <CardContent>
                <dl className="grid grid-cols-[minmax(0,1fr)_minmax(0,1fr)] gap-x-3 gap-y-3 text-[length:var(--wk-text-sm)] sm:grid-cols-[112px_minmax(0,1fr)]">
                  <dt className="text-[var(--wk-muted-fg)]">{t('admin.colStatus')}</dt>
                  <dd>{statusInfo.label}</dd>
                  <dt className="text-[var(--wk-muted-fg)]">{t('admin.colLastLogin')}</dt>
                  <dd>
                    {selectedUser.last_login_at ? (
                      <RelativeTime value={selectedUser.last_login_at} />
                    ) : (
                      t('admin.neverLoggedIn')
                    )}
                  </dd>
                  <dt className="text-[var(--wk-muted-fg)]">{t('settings.language')}</dt>
                  <dd>{t(selectedUser.locale === 'en' ? 'app.localeEnglish' : 'app.localeVietnamese')}</dd>
                  <dt className="text-[var(--wk-muted-fg)]">{t('admin.colCreated')}</dt>
                  <dd>
                    <RelativeTime value={selectedUser.created_at} />
                  </dd>
                </dl>
              </CardContent>
            </Card>
            <OwnershipsCard userId={selectedUser.id} />
            </div>
          }
          tabs={[
            {
              id: 'overview',
              label: t('app.overview'),
              content: <UserOverviewTab user={selectedUser} />,
            },
            ...(canManage.allowed
              ? [
                  {
                    id: 'effective-permissions',
                    label: t('admin.tabEffectivePerms'),
                    content: <EffectivePermissionsTab userId={selectedUser.id} />,
                  },
                  { id: 'sessions', label: t('admin.tabSessions'), content: <UserSessionsTab user={selectedUser} /> },
                  { id: 'tokens', label: t('admin.tabTokens'), content: <UserTokensTab user={selectedUser} /> },
                  { id: 'identities', label: t('admin.users.tabIdentities'), content: <UserIdentitiesTab user={selectedUser} /> },
                ]
              : []),
            ...extraUserTabs.map((slot) => ({
              id: slot.id,
              label: slot.title ? t(slot.title, { ns: slot.moduleId, defaultValue: slot.title }) : slot.id,
              content: <Slot name="user.detail.tabs" onlyId={slot.id} slotProps={{ user: selectedUser, tabId: slot.id }} />,
            })),
          ]}
          history={{
            events: historyQuery.data?.items ?? [],
            isLoading: historyQuery.isLoading,
            error: historyQuery.error,
            onRetry: () => void historyQuery.refetch(),
            actionLabel,
          }}
        />
        {disableDialog}
      </div>
    );
  }

  return (
    <>
      {disableDialog}
      {bulk.element}
      <ListPage
        searchValue={q}
        onSearchChange={(value) => setUrl({ q: value, page_token: '' }, { replace: true })}
        searchDebounceMs={250}
        searchPlaceholder={t('admin.searchUsersPlaceholder')}
        filters={filters}
        onClearAllFilters={() => setUrl({ q: '', status: '', group: '', page_token: '' })}
        savedFilters={savedQuery.data?.items ?? []}
        onApplySavedFilter={applySavedFilter}
        onSaveFilter={saveCurrentFilter}
        tableProps={{
          tableId: 'admin.users',
          filtered: !needsSearch && Boolean(searchQuery || status || groupId),
          emptyTitle: needsSearch ? t('admin.users.searchHelp', { count: searchThreshold }) : t('admin.users.emptyTitle'),
          emptyDescription: canManage.allowed ? t('admin.users.emptyDesc') : undefined,
          data: usersQuery.data?.items ?? [],
          columns,
          enableSelection: true,
          bulkActions: bulk.bulkActions,
          selectionResetKey: JSON.stringify({ q: listQ, status, groupId }),
          getRowLabel: (u: User) => u.email,
          isLoading: usersQuery.isLoading,
          error: usersQuery.error,
          ...pagerProps(pager),
          ...pageSizeProps(urlState.page_size, setUrl),
          totalSize: usersQuery.data?.total_size ?? (onePage ? usersQuery.data?.items.length : totalQuery.data?.total_size),
          onRetry: () => void usersQuery.refetch(),
          orderBy,
          onOrderByChange: setOrderBy,
          onRowClick: setSelectedUser,
          onExportCsv: () =>
            downloadListCsv(api, '/users', { q: listQ, status: status || undefined, group_id: groupId || undefined }, 'users.csv').catch((err) => {
              if (err instanceof CsvTooLargeError) setExportOpen(true);
              else toast({ title: isApiError(err) ? errorText(err, t) : t('dataio.genericError'), tone: 'danger' });
            }),
        }}
      />
      <ExportDialog
        open={exportOpen}
        onClose={() => setExportOpen(false)}
        kind="core.users"
        filter={{ q: listQ, status: status || undefined, group_id: groupId || undefined }}
        title={t('admin.users.exportTitle')}
      />
      <FormDialog
        open={openInvite}
        onClose={() => setDialog(null)}
        title={t('admin.inviteUser')}
        description={t('admin.inviteDescription')}
        submitLabel={t('admin.inviteSubmit')}
        isSubmitting={inviteForm.formState.isSubmitting}
        isDirty={inviteForm.formState.isDirty}
        onSubmit={onInvite}
      >
        <FormErrorSummary errors={errors} />
        <FormField label={t('auth.email')} error={inviteForm.formState.errors.email?.message} required>
          <Input type="email" {...inviteForm.register('email')} />
        </FormField>
        <FormField label={t('auth.fullName')} error={inviteForm.formState.errors.name?.message} required>
          <Input {...inviteForm.register('name')} />
        </FormField>
      </FormDialog>
      <BatchInviteDialog
        open={openBatch}
        onClose={() => setDialog(null)}
        onDone={() => void qc.invalidateQueries({ queryKey: ['admin', 'users'] })}
      />
    </>
  );
}

const GROUPS_URL_SPEC = { gid: { default: '' }, gq: { default: '' }, page_token: PAGE_TOKEN_FIELD, page_size: PAGE_SIZE_FIELD } as const;
const SA_URL_SPEC = { sa: { default: '' }, page_token: PAGE_TOKEN_FIELD, page_size: PAGE_SIZE_FIELD } as const;

function GroupsSection({ dialog, setDialog }: IamSectionProps) {
  const { t } = useTranslation('core');
  const { api } = useAuth();
  const qc = useQueryClient();
  const openCreate = dialog === 'group';
  const setOpenCreate = (open: boolean) => setDialog(open ? 'group' : null);
  const [errors, setErrors] = useState<string[]>([]);
  const [gUrl, setGUrl] = useUrlState(GROUPS_URL_SPEC);
  const groupSearch = gUrl.gq.trim();
  const groupSearchReady = groupSearch.length === 0 || groupSearch.length >= 2;

  const query = useQuery({
    enabled: groupSearchReady,
    queryKey: ['admin', 'groups', 'list', groupSearch, gUrl.page_token, gUrl.page_size],
    queryFn: ({ signal }) =>
      api.GET('/groups', {
        query: { q: groupSearch || undefined, page_token: gUrl.page_token || undefined, page_size: Number(gUrl.page_size) },
        signal,
      }),
  });
  const gPager = useUrlPagination(gUrl.page_token, setGUrl, query.data?.next_page_token);

  const form = useWebkitForm(groupSchema, { defaultValues: { name: '', description: '' } });

  const onCreate = form.handleSubmit(async (values) => {
    setErrors([]);
    try {
      await api.POST('/groups', { body: values });
      setOpenCreate(false);
      form.reset();
      await qc.invalidateQueries({ queryKey: ['admin', 'groups'] });
    } catch (err) {
      setErrors(applyProblemErrorsToForm(err, form.setError, ['name', 'description']));
    }
  });

  const columns = useMemo<ColumnDef<Group, any>[]>(
    () => [
      { id: 'name', accessorKey: 'name', header: t('admin.colName') },
      {
        id: 'member_count',
        accessorKey: 'member_count',
        header: t('admin.groups.members'),
        meta: { nowrap: true },
        cell: ({ getValue }) => t('admin.groups.memberCount', { count: Number(getValue() ?? 0) }),
      },
      { id: 'description', accessorKey: 'description', header: t('admin.colDescription'), meta: { hideOnMobile: true } },
      {
        id: 'source',
        accessorKey: 'source',
        header: t('admin.colSource'),
        cell: ({ getValue }) => <Badge>{enumLabel(t, 'groupSource', getValue() ?? 'manual')}</Badge>, // N6: Group.source (manual | idp | scim)
      },
    ],
    [t],
  );

  if (gUrl.gid) return <GroupDetail groupId={gUrl.gid} onClose={() => setGUrl({ gid: '' })} />;

  return (
    <>
      <ListPage
        searchValue={gUrl.gq}
        onSearchChange={(v) => setGUrl({ gq: v, page_token: '' }, { replace: true })}
        searchDebounceMs={250}
        searchPlaceholder={t('admin.groups.search')}
        tableProps={{
          tableId: 'admin.groups',
          emptyTitle: t('admin.groups.emptyTitle'),
          emptyDescription: t('admin.groups.emptyDesc'),
          filtered: gUrl.gq.trim() !== '',
          onClearFilters: gUrl.gq ? () => setGUrl({ gq: '' }) : undefined,
          data: query.data?.items ?? [],
          columns,
          isLoading: query.isLoading,
          error: query.error,
          onRetry: () => void query.refetch(),
          ...pagerProps(gPager),
          ...pageSizeProps(gUrl.page_size, setGUrl),
          onRowClick: (g: Group) => setGUrl({ gid: g.id }),
        }}
      />
      <FormDialog
        open={openCreate}
        onClose={() => setOpenCreate(false)}
        title={t('admin.createGroup')}
        isSubmitting={form.formState.isSubmitting}
        isDirty={form.formState.isDirty}
        onSubmit={onCreate}
      >
        <FormErrorSummary errors={errors} />
        <FormField label={t('admin.colName')} error={form.formState.errors.name?.message} required>
          <Input {...form.register('name')} />
        </FormField>
        <FormField label={t('admin.colDescription')}>
          <Input {...form.register('description')} />
        </FormField>
      </FormDialog>
    </>
  );
}

function ServiceAccountsSection({ dialog, setDialog }: IamSectionProps) {
  const { t } = useTranslation('core');
  const { api, user } = useAuth();
  const qc = useQueryClient();
  const openCreate = dialog === 'sa';
  const setOpenCreate = (open: boolean) => setDialog(open ? 'sa' : null);
  const [errors, setErrors] = useState<string[]>([]);
  const [saUrl, setSaUrl] = useUrlState(SA_URL_SPEC);

  const query = useQuery({
    queryKey: ['admin', 'service-accounts', 'list', saUrl.page_token, saUrl.page_size],
    queryFn: () => api.GET('/service-accounts', { query: { page_token: saUrl.page_token || undefined, page_size: Number(saUrl.page_size) } }),
  });
  const saPager = useUrlPagination(saUrl.page_token, setSaUrl, query.data?.next_page_token);

  const form = useWebkitForm(saSchema, {
    defaultValues: { name: '', description: '', owner_user_id: user?.id ?? '' },
  });

  const onCreate = form.handleSubmit(async (values) => {
    setErrors([]);
    try {
      await api.POST('/service-accounts', { body: values });
      setOpenCreate(false);
      form.reset();
      await qc.invalidateQueries({ queryKey: ['admin', 'service-accounts'] });
    } catch (err) {
      setErrors(applyProblemErrorsToForm(err, form.setError, ['name', 'description', 'owner_user_id']));
    }
  });

  const columns = useMemo<ColumnDef<ServiceAccount, any>[]>(
    () => [
      { id: 'name', accessorKey: 'name', header: t('admin.colName') },
      {
        id: 'status',
        accessorKey: 'status',
        header: t('admin.colStatus'),
        cell: ({ getValue }) => {
          const meta = userStatusMeta(String(getValue()), t);
          return <StatusDot tone={meta.tone}>{meta.label}</StatusDot>;
        },
      },
      {
        id: 'owner_user_id',
        accessorKey: 'owner_user_id',
        header: t('admin.colOwner'),
        cell: ({ row }) => row.original.owner_name || <CopyableValue value={row.original.owner_user_id} />,
      },
    ],
    [t],
  );

  if (saUrl.sa) return <ServiceAccountDetail accountId={saUrl.sa} onClose={() => setSaUrl({ sa: '' })} />;

  return (
    <>
      <ListPage
        tableProps={{
          tableId: 'admin.service-accounts',
          emptyTitle: t('admin.serviceAccounts.emptyTitle'),
          emptyDescription: t('admin.serviceAccounts.emptyDesc'),
          data: query.data?.items ?? [],
          columns,
          isLoading: query.isLoading,
          error: query.error,
          onRetry: () => void query.refetch(),
          ...pagerProps(saPager),
          ...pageSizeProps(saUrl.page_size, setSaUrl),
          onRowClick: (a: ServiceAccount) => setSaUrl({ sa: a.id }),
        }}
        hiddenCount={query.data?.hidden_count}
      />
      <FormDialog
        open={openCreate}
        onClose={() => setOpenCreate(false)}
        title={t('admin.createServiceAccount')}
        isSubmitting={form.formState.isSubmitting}
        isDirty={form.formState.isDirty}
        onSubmit={onCreate}
      >
        <FormErrorSummary errors={errors} />
        <FormField label={t('admin.colName')} error={form.formState.errors.name?.message} required>
          <Input {...form.register('name')} />
        </FormField>
        <FormField label={t('admin.colDescription')}>
          <Input {...form.register('description')} />
        </FormField>
        <FormField label={t('admin.ownerUserId')} error={form.formState.errors.owner_user_id?.message} required>
          <SubjectPicker
            kind="user"
            value={form.watch('owner_user_id') ?? ''}
            valueOption={user ? { id: user.id, label: user.name || user.email, detail: user.email } : undefined}
            onChange={(id) => form.setValue('owner_user_id', id, { shouldDirty: true, shouldValidate: form.formState.isSubmitted })}
            disabled={form.formState.isSubmitting}
          />
        </FormField>
      </FormDialog>
    </>
  );
}

export default function AdminIamPage() {
  const { t } = useTranslation('core');
  // Tab mặc định theo quyền: user chỉ có group:manage rơi vào tab Nhóm (GET danh sách vẫn mở cho mọi user đăng nhập).
  const canUsers = useHasAnyPermission(['user:manage']);
  const canGroups = useHasAnyPermission(['group:manage']);
  const canMembers = useHasAnyPermission(['member:manage']);
  const [urlState, setUrl] = useUrlState({
    tab: { default: '', oneOf: ['', 'users', 'groups', 'service-accounts', 'unused-tokens'] },
    user: { default: '' },
    gid: { default: '' },
    sa: { default: '' },
  });
  const activeTab = urlState.tab || (canUsers ? 'users' : canGroups ? 'groups' : canMembers ? 'service-accounts' : 'users');
  const [dialog, setDialog] = useState<IamDialog>(null);
  const usersCount = useTabCount('/users', 'users', canUsers);
  // GET /groups is available to every authenticated IAM operator, so its tab count is useful regardless of manage permission.
  const groupsCount = useTabCount('/groups', 'groups', canUsers || canGroups || canMembers);
  const saCount = useTabCount('/service-accounts', 'service-accounts', canMembers);
  const denied = (allowed: boolean, permission: string) =>
    allowed ? undefined : t('admin.requiresPermission', { permission });
  const sectionProps = { dialog, setDialog };
  const tabs: HubTab[] = [
    {
      id: 'users',
      label: t('admin.users.title'),
      badge: usersCount,
      content: <UsersSection {...sectionProps} />,
      actions: (
        <>
          <Button disabledReason={denied(canUsers, 'user:manage')} onClick={() => setDialog('invite')}>
            <Plus className="h-4 w-4" aria-hidden="true" />
            {t('admin.inviteUser')}
          </Button>
          <Button variant="ghost" disabledReason={denied(canUsers, 'user:manage')} onClick={() => setDialog('batch')}>
            {t('admin.users.batchInviteTitle')}
          </Button>
        </>
      ),
    },
    {
      id: 'groups',
      label: t('admin.groups.title'),
      badge: groupsCount,
      content: <GroupsSection {...sectionProps} />,
      actions: (
        <Button disabledReason={denied(canGroups, 'group:manage')} onClick={() => setDialog('group')}>
          <Plus className="h-4 w-4" aria-hidden="true" />
          {t('admin.createGroup')}
        </Button>
      ),
    },
    {
      id: 'service-accounts',
      label: t('admin.serviceAccounts.title'),
      badge: saCount,
      content: <ServiceAccountsSection {...sectionProps} />,
      actions: (
        <Button disabledReason={denied(canMembers, 'member:manage')} onClick={() => setDialog('sa')}>
          <Plus className="h-4 w-4" aria-hidden="true" />
          {t('admin.createServiceAccount')}
        </Button>
      ),
    },
    // IAM-11 (spec: quản lý danh tính): token lâu không dùng cần user:manage nên nằm ở hub IAM, không ở System.
    ...(canUsers ? [{ id: 'unused-tokens', label: t('admin.unusedTokens.tab'), content: <UnusedTokensSection /> }] : []),
  ];
  // Mở chi tiết (user/nhóm/SA) theo URL: thay header + thanh tab bằng trang chi tiết (có nút quay lại).
  const detailOpen =
    (activeTab === 'users' && urlState.user) ||
    (activeTab === 'groups' && urlState.gid) ||
    (activeTab === 'service-accounts' && urlState.sa);
  return (
    <HubPage
      title={t('admin.iamTitle')}
      description={t('admin.iamSubtitle')}
      tabs={tabs}
      activeTab={activeTab}
      onTabChange={(id) => setUrl({ tab: id }, { reset: true })}
      detail={detailOpen ? tabs.find((x) => x.id === activeTab)?.content : undefined}
    />
  );
}
