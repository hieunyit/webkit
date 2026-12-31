import React, { useState } from 'react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import { errorText, isApiError, useAuth } from '@hieunyit/webkit-core';
import {
  Alert,
  BackButton,
  Badge,
  Button,
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
  ConfirmDialog,
  DetailPage,
  DetailPageFallback,
  ErrorState,
  LoadingState,
  PluginStateBadge,
  RelativeTime,
  SchemaForm,
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
  useConflict412,
  useToast,
  versionIfMatch,
} from '@hieunyit/webkit-ui';
import { useBreadcrumbTail } from '../../../shell/BreadcrumbTail';
import { useUrlState } from '../../../lib/urlState';
import { PLUGINS_KEY, pick, pluginApi, usePlugin, type PluginInfo } from './api';
import { CapabilityDiffView, CapabilityList, diffCapabilities, useFormatStorage } from './capabilities';
import { PluginToggle } from './PluginToggle';
import { useStateText } from './PluginsSection';

function Row({ label, children }: { label: string; children: React.ReactNode }) {
  return (
    <div className="grid grid-cols-1 gap-1 py-3 text-[length:var(--wk-text-sm)] sm:grid-cols-[minmax(130px,200px)_minmax(0,1fr)] sm:gap-3">
      <dt className="text-[length:var(--wk-text-xs)] font-medium text-[var(--wk-muted-fg)] sm:text-[length:var(--wk-text-sm)]">{label}</dt>
      <dd className="min-w-0 break-words font-medium text-[var(--wk-fg)]">{children}</dd>
    </div>
  );
}

function Overview({ p }: { p: PluginInfo }) {
  const { t, i18n } = useTranslation('core');
  const desc = pick(p.description, i18n.language);
  const yn = (v: boolean) => (v ? t('plugins.overview.yes') : t('plugins.overview.no'));
  const ids = (list: string[]) => (list.length ? list.join(', ') : t('plugins.none'));
  return (
    <div className="space-y-4">
      <Card>
        <CardHeader bordered>
          <CardTitle>{t('plugins.tabs.overview')}</CardTitle>
          {desc && <CardDescription>{desc}</CardDescription>}
        </CardHeader>
        <CardContent className="py-2">
          <dl className="divide-y divide-[var(--wk-border)]">
            <Row label={t('plugins.overview.id')}>
              <code className="font-mono text-[length:var(--wk-text-xs)]">{p.id}</code>
            </Row>
            <Row label={t('plugins.overview.version')}>{p.plugin_version || '—'}</Row>
            <Row label={t('plugins.overview.installed')}>{p.version_installed || '—'}</Row>
            <Row label={t('plugins.overview.isolation')}>
              <Badge variant={p.isolation === 'trusted' ? 'warning' : 'default'}>
                {t(`plugins.overview.isolationValue.${p.isolation}`, { defaultValue: p.isolation })}
              </Badge>
            </Row>
            <Row label={t('plugins.overview.approvalMode')}>
              {t(`plugins.overview.approvalModeValue.${p.approval_mode}`, { defaultValue: p.approval_mode })}
            </Row>
            <Row label={t('plugins.overview.tier')}>
              {t(`plugins.overview.tierValue.${p.tier}`, { defaultValue: p.tier })}
            </Row>
            <Row label={t('plugins.col.requires')}>{ids(p.requires)}</Row>
            <Row label={t('plugins.col.usedBy')}>{ids(p.required_by)}</Row>
            <Row label={t('plugins.overview.critical')}>{yn(p.is_critical)}</Row>
            <Row label={t('plugins.overview.securityRelevant')}>{yn(p.is_security_relevant)}</Row>
            <Row label={t('plugins.overview.defaultEnabled')}>{yn(p.is_default_enabled)}</Row>
            {p.tripped_at && (
              <Row label={t('plugins.overview.trippedAt')}>
                <RelativeTime value={p.tripped_at} />
              </Row>
            )}
            {p.tripped_until && (
              <Row label={t('plugins.overview.trippedUntil')}>
                <RelativeTime value={p.tripped_until} />
              </Row>
            )}
            <Row label={t('plugins.overview.updatedAt')}>
              <RelativeTime value={p.updated_at} />
            </Row>
          </dl>
        </CardContent>
      </Card>
      {p.violations && p.violations.length > 0 && (
        <Alert variant="danger">
          <p className="font-semibold">{t('plugins.overview.violations')}</p>
          <ul className="font-mono text-[length:var(--wk-text-xs)]">
            {p.violations.map((v) => (
              <li key={`${v.kind}:${v.value}`}>
                {t(`plugins.cap.kind.${v.kind}`, { defaultValue: v.kind })}: {v.value}
              </li>
            ))}
          </ul>
        </Alert>
      )}
      {p.limits && (
        <Card>
          <CardHeader bordered>
            <CardTitle>{t('plugins.overview.limits')}</CardTitle>
          </CardHeader>
          <CardContent className="py-2">
            <dl className="divide-y divide-[var(--wk-border)]">
              {Object.entries(p.limits).map(([k, v]) => (
                <Row key={k} label={t(`plugins.overview.limit.${k}`, { defaultValue: k })}>
                  {String(v)}
                </Row>
              ))}
            </dl>
          </CardContent>
        </Card>
      )}
    </div>
  );
}

function Capabilities({ p, onChanged }: { p: PluginInfo; onChanged: () => void }) {
  const { t, i18n } = useTranslation('core');
  const { api, refreshMeta } = useAuth();
  const { toast } = useToast();
  const formatStorage = useFormatStorage();
  const [open, setOpen] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const pending = p.state === 'pending_approval' || p.capabilities_hash !== p.approved_capabilities_hash;
  const gitOnlyApproval = p.approval_mode === 'git' || p.isolation === 'trusted';
  const approve = async () => {
    setBusy(true);
    setError(null);
    try {
      await pluginApi.approve(api, p);
      setOpen(false);
      toast({ title: t('plugins.cap.approved'), tone: 'success' });
      onChanged();
      // pending_approval → enabled đổi /meta.enabled_plugins: tải lại để menu/route/slot của plugin hiện ngay (không F5).
      await refreshMeta().catch(() => undefined);
    } catch (err) {
      setError(errorText(err));
      // 409 capability_hash_mismatch / 412: năng lực vừa đổi tiếp → tải lại để xem diff mới.
      if (isApiError(err) && (err.status === 409 || err.status === 412)) onChanged();
    } finally {
      setBusy(false);
    }
  };
  return (
    <div className="space-y-4">
      {pending && (
        <Card>
          <CardHeader bordered>
            <CardTitle>{t('plugins.cap.pendingTitle')}</CardTitle>
            <CardDescription>{t('plugins.cap.pendingDesc')}</CardDescription>
          </CardHeader>
          <CardContent className="space-y-3">
            <CapabilityDiffView diff={diffCapabilities(p.approved_capabilities, p.capabilities, formatStorage)} />
            {gitOnlyApproval ? (
              <>
                <Alert variant="info" data-testid="wk-plugin-git-approval-note">
                  {t('plugins.cap.gitApprovalOnly')}
                </Alert>
                <Button disabled disabledReason={t('plugins.cap.gitApprovalOnly')}>
                  {t('plugins.cap.approve')}
                </Button>
              </>
            ) : (
              <Button onClick={() => setOpen(true)}>{t('plugins.cap.approve')}</Button>
            )}
          </CardContent>
        </Card>
      )}
      <Card>
        <CardHeader bordered>
          <CardTitle>{t('plugins.tabs.capabilities')}</CardTitle>
          <CardDescription>{t('plugins.cap.hint')}</CardDescription>
        </CardHeader>
        <CardContent>
          <CapabilityList caps={p.capabilities} />
        </CardContent>
      </Card>
      <ConfirmDialog
        open={open}
        onClose={() => setOpen(false)}
        onConfirm={approve}
        danger={false}
        loading={busy}
        error={error}
        title={t('plugins.cap.approveTitle', { name: pick(p.name, i18n.language) || p.id })}
        description={t('plugins.cap.approveDesc')}
        confirmLabel={t('plugins.cap.approve')}
      />
    </div>
  );
}

function Permissions({ p }: { p: PluginInfo }) {
  const { t, i18n } = useTranslation('core');
  if (p.permissions.length === 0) return <p className="text-[var(--wk-muted-fg)]">{t('plugins.perm.empty')}</p>;
  return (
    <Card>
      <CardContent className="p-0">
        <Table>
          <TableHeader>
            <TableRow>
              <TableHead>{t('plugins.routes.permissions')}</TableHead>
              <TableHead>{t('plugins.col.description')}</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {p.permissions.map((perm) => (
              <TableRow key={perm.code}>
                <TableCell>
                  <code className="font-mono text-[length:var(--wk-text-xs)]">{perm.code}</code>
                  {perm.is_plugin_disabled && (
                    <Badge className="ml-2" variant="warning">
                      {t('plugins.perm.disabledMark')}
                    </Badge>
                  )}
                </TableCell>
                <TableCell>{pick(perm.description, i18n.language)}</TableCell>
              </TableRow>
            ))}
          </TableBody>
        </Table>
      </CardContent>
    </Card>
  );
}

function RoutesJobs({ p }: { p: PluginInfo }) {
  const { t } = useTranslation('core');
  return (
    <div className="space-y-4">
      <Card>
        <CardContent className="p-0">
          {p.routes.length === 0 ? (
            <p className="p-4 text-[var(--wk-muted-fg)]">{t('plugins.routes.empty')}</p>
          ) : (
            <Table>
              <TableHeader>
                <TableRow>
                  <TableHead>{t('plugins.routes.method')}</TableHead>
                  <TableHead>{t('plugins.routes.path')}</TableHead>
                  <TableHead>{t('plugins.routes.permissions')}</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {p.routes.map((r) => (
                  <TableRow key={`${r.method} ${r.path}`}>
                    <TableCell>
                      <Badge>{r.method}</Badge>
                    </TableCell>
                    <TableCell>
                      <code className="font-mono text-[length:var(--wk-text-xs)]">{r.path}</code>
                    </TableCell>
                    <TableCell>
                      {r.is_public ? (
                        <Badge variant="warning">{t('plugins.routes.public')}</Badge>
                      ) : r.permissions.length ? (
                        <code className="font-mono text-[length:var(--wk-text-xs)]">{r.permissions.join(' + ')}</code>
                      ) : (
                        t('plugins.routes.authenticated')
                      )}
                    </TableCell>
                  </TableRow>
                ))}
              </TableBody>
            </Table>
          )}
        </CardContent>
      </Card>
      <Card>
        <CardHeader bordered>
          <CardTitle>{t('plugins.routes.jobs')}</CardTitle>
        </CardHeader>
        <CardContent>
          {p.jobs.length === 0 ? (
            <p className="text-[var(--wk-muted-fg)]">{t('plugins.routes.noJobs')}</p>
          ) : (
            <ul className="space-y-1 text-[length:var(--wk-text-sm)]">
              {p.jobs.map((j) => (
                <li key={j.kind}>
                  <code className="font-mono text-[length:var(--wk-text-xs)]">{j.kind}</code> — {j.schedule || t('plugins.routes.enqueueOnly')}
                </li>
              ))}
            </ul>
          )}
        </CardContent>
      </Card>
      {p.subscriptions.length > 0 && (
        <Card>
          <CardHeader bordered>
            <CardTitle>{t('plugins.routes.subscriptions')}</CardTitle>
          </CardHeader>
          <CardContent>
            <ul className="space-y-1 text-[length:var(--wk-text-sm)]">
              {p.subscriptions.map((s) => (
                <li key={s.name}>
                  <code className="font-mono text-[length:var(--wk-text-xs)]">{s.name}</code> ← <code className="font-mono text-[length:var(--wk-text-xs)]">{s.event}</code>
                </li>
              ))}
            </ul>
          </CardContent>
        </Card>
      )}
    </div>
  );
}

function Settings({ p }: { p: PluginInfo }) {
  const { t, i18n } = useTranslation('core');
  const { api } = useAuth();
  const qc = useQueryClient();
  const { toast } = useToast();
  const key = [...PLUGINS_KEY, p.id, 'settings'];
  const q = useQuery({ queryKey: key, queryFn: () => pluginApi.settings(api, p.id), enabled: Boolean(p.settings_schema) });
  const conflict = useConflict412<Record<string, unknown>>({
    loadLatest: async () => {
      const latest = await pluginApi.settings(api, p.id);
      return { values: latest.values, etag: versionIfMatch(latest.version) };
    },
    onReloadLatest: () => void q.refetch(),
  });
  if (!p.settings_schema) return <p className="text-[var(--wk-muted-fg)]">{t('plugins.settings.empty')}</p>;
  if (q.isLoading) return <LoadingState rows={3} />;
  if (q.error || !q.data) return <ErrorState error={q.error} onRetry={() => void q.refetch()} />;
  const name = pick(p.name, i18n.language) || p.id;
  return (
    <SchemaForm
      schema={p.settings_schema}
      values={q.data.values}
      locale={i18n.language.startsWith('en') ? 'en' : 'vi'}
      title={t('plugins.settings.title', { name })}
      messages={{
        secretEnv: t('plugins.settings.secretEnv'),
        secretEnvVar: (n) => t('plugins.settings.secretEnvVar', { name: n }),
        listHint: t('plugins.settings.listHint'),
      }}
      conflict={conflict}
      onSubmit={async (patch) => {
        if (Object.keys(patch).length === 0) return;
        const saved = await pluginApi.patchSettings(api, p.id, patch, conflict.ifMatch ?? versionIfMatch(q.data!.version));
        qc.setQueryData(key, saved);
        toast({ title: t('plugins.settings.saved'), tone: 'success' });
      }}
    />
  );
}

/** Trang chi tiết plugin: Tổng quan, Năng lực (diff + duyệt), Quyền, Route & Job, Cài đặt (form tự sinh). */
export default function PluginDetail({ pluginId, onBack }: { pluginId: string; onBack: () => void }) {
  const { t, i18n } = useTranslation('core');
  const qc = useQueryClient();
  const stateText = useStateText();
  const [url, setUrl] = useUrlState({ ptab: { default: 'overview' } });
  const q = usePlugin(pluginId);
  const name = q.data ? pick(q.data.name, i18n.language) || q.data.id : undefined;
  useBreadcrumbTail(name);
  const backLabel = t('plugins.back');
  if (q.isLoading) return <DetailPageFallback onBack={onBack} backLabel={backLabel} isLoading />;
  if (q.error || !q.data)
    return (
      <div className="space-y-4">
        <BackButton onClick={onBack} label={backLabel} />
        <ErrorState error={q.error} onRetry={() => void q.refetch()} />
      </div>
    );
  const p = q.data;
  const s = stateText(p);
  const refresh = () => void qc.invalidateQueries({ queryKey: PLUGINS_KEY });
  return (
    <DetailPage
      onBack={onBack}
      backLabel={backLabel}
      title={name!}
      subtitle={p.plugin_version || undefined}
      copyableId={p.id}
      statusBadge={<PluginStateBadge state={p.state} label={s.label} title={s.reason} />}
      banner={
        s.reason ? (
          <Alert variant={p.state === 'enabled' ? 'info' : 'danger'} data-testid="wk-plugin-state-reason">
            {s.reason}
          </Alert>
        ) : p.state === 'pending_approval' ? (
          <Alert variant="warning">{t('plugins.cap.pendingDesc')}</Alert>
        ) : undefined
      }
      actions={<PluginToggle plugin={p} />}
      activeTab={url.ptab}
      onTabChange={(id) => setUrl({ ptab: id }, { replace: true })}
      tabs={[
        { id: 'overview', label: t('plugins.tabs.overview'), content: <Overview p={p} /> },
        {
          id: 'capabilities',
          label: t('plugins.tabs.capabilities'),
          badge: p.state === 'pending_approval' ? '!' : undefined,
          content: <Capabilities p={p} onChanged={refresh} />,
        },
        { id: 'permissions', label: t('plugins.tabs.permissions'), badge: p.permissions.length, content: <Permissions p={p} /> },
        { id: 'routes', label: t('plugins.tabs.routes'), badge: p.routes.length, content: <RoutesJobs p={p} /> },
        { id: 'settings', label: t('plugins.tabs.settings'), content: <Settings p={p} /> },
      ]}
    />
  );
}
