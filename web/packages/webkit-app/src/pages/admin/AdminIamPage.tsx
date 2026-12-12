import React, { createContext, useCallback, useContext, useEffect, useMemo, useState } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import { Plus } from 'lucide-react';
import { z } from 'zod';
import type { ColumnDef } from '@tanstack/react-table';
import {
  Slot,
  batchItems,
  collectPages,
  defineBulkAction,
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
  FormDialog,
  FormErrorSummary,
  FormField,
  Input,
  ListPage,
  RelativeTime,
  StatusDot,
  Select,
  Tabs,
  applyProblemErrorsToForm,
  useIdempotencyKey,
  useToast,
  useWebkitForm,
  type FilterChip,
  type StatusDotTone,
} from '@hieunyit/webkit-ui';
import { ExportDialog } from '../../dataio/ExportDialog';
import { useBulkTable } from '../../bulk/useBulkTable';
import { CsvTooLargeError, downloadListCsv } from '../../dataio/api';
import { PAGE_TOKEN_FIELD, pagerProps, useUrlPagination, useUrlState } from '../../lib/urlState';
import { useBreadcrumbTail } from '../../shell/BreadcrumbTail';
import { UserActions } from './UserActions';
import { BatchInviteDialog } from './users/BatchInviteDialog';
import { UserIdentitiesTab } from './users/UserIdentitiesTab';
import { AuthMethodsCell, UserGroupsCell } from './UserCells';
import { GroupDetail } from './groups/GroupDetail';
import { ServiceAccountDetail } from './service-accounts/ServiceAccountDetail';
import { EffectivePermissionsTab, OwnershipsCard, UserSessionsTab, UserTokensTab } from './UserDetailPanels';

const inviteSchema = z.object({ email: z.string().email(), name: z.string().min(1) });
const groupSchema = z.object({ name: z.string().min(1), description: z.string().optional() });
const saSchema = z.object({
  name: z.string().min(1),
  description: z.string().optional(),
  owner_user_id: z.string().min(1),
});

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

const IamHeaderContext = createContext<{
  target: HTMLElement | null;
  setDetail: (open: boolean) => void;
}>({ target: null, setDetail: () => undefined });

const USER_STATUSES = ['active', 'invited', 'locked', 'disabled'] as const;
const SAVED_FILTER_TARGET = 'admin.users';

/** Số đếm trên tab (GET ...?page_size=1&include_total=true). */
function useTabCount(path: '/users' | '/groups' | '/service-accounts', key: string): number | undefined {
  const { api } = useAuth();
  return useQuery({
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
} as const;

function UsersSection() {
  const { t } = useTranslation('core');
  const header = useContext(IamHeaderContext);
  const { api } = useAuth();
  const qc = useQueryClient();
  const canManage = usePermission('user:manage');
  const { toast } = useToast();

  const [urlState, setUrl] = useUrlState(USERS_URL_SPEC);
  const q = urlState.q;
  const orderBy = urlState.order;
  const status = urlState.status;
  const groupId = urlState.group;
  const setQ = (v: string) => setUrl({ q: v }, { replace: true });
  const setOrderBy = (v: string) => setUrl({ order: v });
  const userQuery = useQuery({
    queryKey: ['admin', 'users', 'detail', urlState.user],
    enabled: Boolean(urlState.user),
    queryFn: () => api.GET('/users/{user_id}', { path: { user_id: urlState.user } }),
  });
  const selectedUser: User | null = urlState.user ? (userQuery.data ?? null) : null;
  const setSelectedUser = (u: User | null) => setUrl({ user: u?.id ?? '' });
  const { setDetail } = header;
  useEffect(() => {
    setDetail(Boolean(selectedUser));
    return () => setDetail(false);
  }, [selectedUser, setDetail]);
  useBreadcrumbTail(selectedUser?.name);
  const [openInvite, setOpenInvite] = useState(false);
  const [openBatch, setOpenBatch] = useState(false);
  const [exportOpen, setExportOpen] = useState(false);
  const [disableTargets, setDisableTargets] = useState<User[]>([]);
  const [errors, setErrors] = useState<string[]>([]);
  const idem = useIdempotencyKey(openInvite);

  const usersQuery = useQuery({
    queryKey: ['admin', 'users', 'list', { q: q.length >= 2 ? q : '', orderBy, status, groupId, pageToken: urlState.page_token }],
    // Spec: items là User | UserRef (UserRef khi dùng `fields`); không dùng `fields` nên là User.
    queryFn: async () =>
      (await api.GET('/users', {
        query: {
          q: q.length >= 2 ? q : undefined,
          status: status || undefined,
          group_id: groupId || undefined,
          order_by: orderBy || undefined,
          page_token: urlState.page_token || undefined,
        },
      })) as ListResponse<User>,
  });

  const pager = useUrlPagination(urlState.page_token, setUrl, usersQuery.data?.next_page_token);

  const groupsQuery = useQuery({
    queryKey: ['admin', 'groups', 'options'],
    queryFn: () => api.GET('/groups'),
  });
  const groupName = (id: string) => groupsQuery.data?.items.find((g) => g.id === id)?.name ?? id;

  const savedQuery = useQuery({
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

  const filterChips: FilterChip[] = [
    ...(status
      ? [{ key: 'status', label: t('admin.filterStatus'), value: userStatusMeta(status, t).label, onRemove: () => setUrl({ status: '' }) }]
      : []),
    ...(groupId
      ? [{ key: 'group', label: t('admin.filterGroup'), value: groupName(groupId), onRemove: () => setUrl({ group: '' }) }]
      : []),
  ];

  const historyQuery = useQuery({
    queryKey: ['admin', 'users', selectedUser?.id, 'history'],
    enabled: Boolean(selectedUser),
    queryFn: () => api.GET('/users/{user_id}/history', { path: { user_id: selectedUser!.id } }),
  });

  const extraUserTabs = useSlot('user.detail.tabs');

  const inviteForm = useWebkitForm(inviteSchema, { defaultValues: { email: '', name: '' } });

  const onInvite = inviteForm.handleSubmit(async (values) => {
    setErrors([]);
    try {
      await api.POST('/users', { body: values, idempotencyKey: idem.key });
      setOpenInvite(false);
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
  const listQ = q.length >= 2 ? q : undefined;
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
              <span className="flex h-8 w-8 shrink-0 items-center justify-center rounded-full bg-[var(--wk-subtle)] text-[length:var(--wk-text-xs)] font-semibold text-[var(--wk-fg)]">
                {getInitials(u.name, u.email)}
              </span>
              <span className="flex min-w-0 flex-col">
                <span className="font-semibold text-[var(--wk-fg)]">{u.name}</span>
                <span className="text-[length:var(--wk-text-xs)] text-[var(--wk-muted-fg)]">{u.email}</span>
              </span>
            </div>
          );
        },
      },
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
        id: 'groups',
        header: t('admin.colGroups'),
        enableSorting: false,
        cell: ({ row }) => <UserGroupsCell groups={row.original.groups} />,
      },
      {
        id: 'auth_methods',
        header: t('admin.colSignIn'),
        enableSorting: false,
        cell: ({ row }) => <AuthMethodsCell methods={row.original.auth_methods} />,
      },
      {
        id: 'is_mfa_enrolled',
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

  if (selectedUser) {
    const statusInfo = userStatusMeta(selectedUser.status, t);
    return (
      <div className="space-y-4">
        <DetailPage
          title={selectedUser.name}
          subtitle={selectedUser.email}
          copyableId={selectedUser.id}
          avatar={
            <span className="flex h-12 w-12 shrink-0 items-center justify-center rounded-full bg-[var(--wk-subtle)] text-[length:var(--wk-text-sm)] font-semibold text-[var(--wk-fg)]">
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
            </>
          }
          aside={
            <div className="space-y-4">
            <Card>
              <CardHeader>
                <CardTitle>{t('admin.infoSection')}</CardTitle>
              </CardHeader>
              <CardContent className="pt-0">
                <dl className="grid grid-cols-[112px_1fr] gap-x-4 gap-y-3 text-[length:var(--wk-text-sm)]">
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
                  <dd>{selectedUser.locale === 'en' ? 'English' : 'Tiếng Việt'}</dd>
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
              label: t('nav.home'),
              content: (
                <Card>
                  <CardContent className="p-5">
                    <dl className="grid grid-cols-1 gap-4 sm:grid-cols-2 text-[length:var(--wk-text-sm)]">
                      <div>
                        <dt className="text-[length:var(--wk-text-xs)] text-[var(--wk-muted-fg)]">ID</dt>
                        <dd className="mt-1">
                          <CopyableValue value={selectedUser.id} />
                        </dd>
                      </div>
                      <div>
                        <dt className="text-[length:var(--wk-text-xs)] text-[var(--wk-muted-fg)]">{t('admin.colCreated')}</dt>
                        <dd className="mt-1">
                          <RelativeTime value={selectedUser.created_at} />
                        </dd>
                      </div>
                    </dl>
                  </CardContent>
                </Card>
              ),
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
              label: slot.title ?? slot.id,
              content: <Slot name="user.detail.tabs" onlyId={slot.id} slotProps={{ user: selectedUser, tabId: slot.id }} />,
            })),
          ]}
          history={{
            events: historyQuery.data?.items ?? [],
            isLoading: historyQuery.isLoading,
            error: historyQuery.error,
            onRetry: () => void historyQuery.refetch(),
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
        primaryActionTarget={header.target}
        searchValue={q}
        onSearchChange={setQ}
        searchPlaceholder={t('admin.searchUsersPlaceholder')}
        filterChips={filterChips}
        onClearAllFilters={() => setUrl({ status: '', group: '' })}
        filterControls={
          <>
            {!status && (
              <Select
                aria-label={t('admin.filterStatus')}
                value=""
                onChange={(e) => setUrl({ status: e.target.value })}
                className="h-7 w-40 rounded-[14px] text-[length:var(--wk-text-xs)]"
              >
                <option value="">{t('app.addFilter')}: {t('admin.filterStatus')}</option>
                {USER_STATUSES.map((st) => (
                  <option key={st} value={st}>
                    {userStatusMeta(st, t).label}
                  </option>
                ))}
              </Select>
            )}
            {!groupId && (groupsQuery.data?.items.length ?? 0) > 0 && (
              <Select
                aria-label={t('admin.filterGroup')}
                value=""
                onChange={(e) => setUrl({ group: e.target.value })}
                className="h-7 w-40 rounded-[14px] text-[length:var(--wk-text-xs)]"
              >
                <option value="">{t('app.addFilter')}: {t('admin.filterGroup')}</option>
                {groupsQuery.data!.items.map((g) => (
                  <option key={g.id} value={g.id}>
                    {g.name}
                  </option>
                ))}
              </Select>
            )}
          </>
        }
        savedFilters={savedQuery.data?.items ?? []}
        onApplySavedFilter={applySavedFilter}
        onSaveFilter={saveCurrentFilter}
        primaryAction={
          <>
            <Button
              variant="outline"
              disabledReason={
                canManage.allowed
                  ? undefined
                  : t('admin.requiresPermission', { permission: 'user:manage' })
              }
              onClick={() => setOpenBatch(true)}
            >
              {t('admin.users.batchInviteTitle')}
            </Button>
            <Button
              disabledReason={
                canManage.allowed
                  ? undefined
                  : t('admin.requiresPermission', { permission: 'user:manage' })
              }
              onClick={() => setOpenInvite(true)}
            >
              <Plus className="h-4 w-4" aria-hidden="true" />
              {t('admin.inviteUser')}
            </Button>
          </>
        }
        tableProps={{
          tableId: 'admin.users',
          data: usersQuery.data?.items ?? [],
          columns,
          enableSelection: true,
          bulkActions: bulk.bulkActions,
          selectionResetKey: JSON.stringify({ q: listQ, status, groupId }),
          getRowLabel: (u: User) => u.email,
          isLoading: usersQuery.isLoading,
          error: usersQuery.error,
          ...pagerProps(pager),
          totalSize: usersQuery.data?.total_size ?? usersQuery.data?.items.length,
          onRetry: () => void usersQuery.refetch(),
          orderBy,
          onOrderByChange: setOrderBy,
          onRowClick: setSelectedUser,
          onExportCsv: () =>
            downloadListCsv(api, '/users', { q: q.length >= 2 ? q : undefined, status: status || undefined, group_id: groupId || undefined }, 'users.csv').catch((err) => {
              if (err instanceof CsvTooLargeError) setExportOpen(true);
              else toast({ title: isApiError(err) ? err.problem.detail || err.problem.title : t('dataio.genericError'), tone: 'danger' });
            }),
        }}
      />
      <ExportDialog
        open={exportOpen}
        onClose={() => setExportOpen(false)}
        kind="core.users"
        filter={{ q: q.length >= 2 ? q : undefined, status: status || undefined, group_id: groupId || undefined }}
        title={t('admin.users.exportTitle')}
      />
      <FormDialog
        open={openInvite}
        onClose={() => setOpenInvite(false)}
        title={t('admin.inviteUser')}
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
        onClose={() => setOpenBatch(false)}
        onDone={() => void qc.invalidateQueries({ queryKey: ['admin', 'users'] })}
      />
    </>
  );
}

const GROUPS_URL_SPEC = { gid: { default: '' }, page_token: PAGE_TOKEN_FIELD } as const;
const SA_URL_SPEC = { sa: { default: '' }, page_token: PAGE_TOKEN_FIELD } as const;

function GroupsSection() {
  const { t } = useTranslation('core');
  const header = useContext(IamHeaderContext);
  const { api } = useAuth();
  const qc = useQueryClient();
  const canManage = usePermission('group:manage');
  const [openCreate, setOpenCreate] = useState(false);
  const [errors, setErrors] = useState<string[]>([]);
  const [gUrl, setGUrl] = useUrlState(GROUPS_URL_SPEC);
  const { setDetail } = header;
  useEffect(() => {
    setDetail(Boolean(gUrl.gid));
    return () => setDetail(false);
  }, [gUrl.gid, setDetail]);

  const query = useQuery({
    queryKey: ['admin', 'groups', 'list', gUrl.page_token],
    queryFn: () => api.GET('/groups', { query: { page_token: gUrl.page_token || undefined } }),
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
      { id: 'description', accessorKey: 'description', header: t('admin.colDescription') },
      {
        id: 'source',
        accessorKey: 'source',
        header: t('admin.colSource'),
        cell: ({ getValue }) => <Badge>{getValue() ?? 'local'}</Badge>,
      },
    ],
    [t],
  );

  if (gUrl.gid) return <GroupDetail groupId={gUrl.gid} onClose={() => setGUrl({ gid: '' })} />;

  return (
    <>
      <ListPage
        primaryActionTarget={header.target}
        primaryAction={
          <Button
            disabledReason={
              canManage.allowed
                ? undefined
                : t('admin.requiresPermission', { permission: 'group:manage' })
            }
            onClick={() => setOpenCreate(true)}
          >
            <Plus className="h-4 w-4" aria-hidden="true" />
            {t('admin.createGroup')}
          </Button>
        }
        tableProps={{
          tableId: 'admin.groups',
          data: query.data?.items ?? [],
          columns,
          isLoading: query.isLoading,
          error: query.error,
          onCreate: canManage.allowed ? () => setOpenCreate(true) : undefined,
          createLabel: t('admin.createGroup'),
          onRetry: () => void query.refetch(),
          ...pagerProps(gPager),
          onRowClick: (g: Group) => setGUrl({ gid: g.id }),
        }}
      />
      <FormDialog
        open={openCreate}
        onClose={() => setOpenCreate(false)}
        title={t('admin.createGroup')}
        isSubmitting={form.formState.isSubmitting}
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

function ServiceAccountsSection() {
  const { t } = useTranslation('core');
  const header = useContext(IamHeaderContext);
  const { api, user } = useAuth();
  const qc = useQueryClient();
  const canManage = usePermission('member:manage');
  const [openCreate, setOpenCreate] = useState(false);
  const [errors, setErrors] = useState<string[]>([]);
  const [saUrl, setSaUrl] = useUrlState(SA_URL_SPEC);
  const { setDetail } = header;
  useEffect(() => {
    setDetail(Boolean(saUrl.sa));
    return () => setDetail(false);
  }, [saUrl.sa, setDetail]);

  const query = useQuery({
    queryKey: ['admin', 'service-accounts', 'list', saUrl.page_token],
    queryFn: () => api.GET('/service-accounts', { query: { page_token: saUrl.page_token || undefined } }),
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
        cell: ({ getValue }) => <CopyableValue value={String(getValue())} />,
      },
    ],
    [t],
  );

  if (saUrl.sa) return <ServiceAccountDetail accountId={saUrl.sa} onClose={() => setSaUrl({ sa: '' })} />;

  return (
    <>
      <ListPage
        primaryActionTarget={header.target}
        primaryAction={
          <Button
            disabledReason={
              canManage.allowed
                ? undefined
                : t('admin.requiresPermission', { permission: 'member:manage' })
            }
            onClick={() => setOpenCreate(true)}
          >
            <Plus className="h-4 w-4" aria-hidden="true" />
            {t('admin.createServiceAccount')}
          </Button>
        }
        tableProps={{
          tableId: 'admin.service-accounts',
          data: query.data?.items ?? [],
          columns,
          isLoading: query.isLoading,
          error: query.error,
          onCreate: canManage.allowed ? () => setOpenCreate(true) : undefined,
          createLabel: t('admin.createServiceAccount'),
          onRetry: () => void query.refetch(),
          ...pagerProps(saPager),
          onRowClick: (a: ServiceAccount) => setSaUrl({ sa: a.id }),
        }}
        hiddenCount={query.data?.hidden_count}
      />
      <FormDialog
        open={openCreate}
        onClose={() => setOpenCreate(false)}
        title={t('admin.createServiceAccount')}
        isSubmitting={form.formState.isSubmitting}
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
          <Input {...form.register('owner_user_id')} />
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
  const [urlState, setUrl] = useUrlState({ tab: { default: '', oneOf: ['', 'users', 'groups', 'service-accounts'] } });
  const activeTab = urlState.tab || (canUsers ? 'users' : canGroups ? 'groups' : 'users');
  const [target, setTarget] = useState<HTMLElement | null>(null);
  const [detail, setDetail] = useState(false);
  const ctx = useMemo(() => ({ target, setDetail }), [target]);
  const usersCount = useTabCount('/users', 'users');
  const groupsCount = useTabCount('/groups', 'groups');
  const saCount = useTabCount('/service-accounts', 'service-accounts');
  return (
    <IamHeaderContext.Provider value={ctx}>
      <div className="space-y-4">
        <div hidden={detail} className={detail ? undefined : 'flex flex-wrap items-end justify-between gap-4'}>
          <div className="space-y-1">
            <h1 className="text-[length:var(--wk-text-xl)] font-semibold leading-8 tracking-[-0.01em] text-[var(--wk-fg)]">
              {t('admin.iamTitle')}
            </h1>
            <p className="text-[length:var(--wk-text-sm)] text-[var(--wk-muted-fg)]">
              {t('admin.iamSubtitle')}
            </p>
          </div>
          <div ref={setTarget} className="ml-auto flex flex-wrap items-center gap-3" />
        </div>
        <Tabs
          className={detail ? '[&>[role=tablist]]:hidden' : undefined}
          activeId={activeTab}
          onChange={(id) => setUrl({ tab: id }, { reset: true })}
          tabs={[
            { id: 'users', label: t('admin.users.title'), badge: usersCount, content: <UsersSection /> },
            { id: 'groups', label: t('admin.groups.title'), badge: groupsCount, content: <GroupsSection /> },
            { id: 'service-accounts', label: t('admin.serviceAccounts.title'), badge: saCount, content: <ServiceAccountsSection /> },
          ]}
        />
      </div>
    </IamHeaderContext.Provider>
  );
}
