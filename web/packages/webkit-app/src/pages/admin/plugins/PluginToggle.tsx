import React, { useState } from 'react';
import { useQueryClient } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import { errorText, isApiError, useAuth } from '@hieunyit/webkit-core';
import { ConfirmDialog, Switch, useToast } from '@hieunyit/webkit-ui';
import { PLUGINS_KEY, pick, pluginApi, type PluginInfo } from './api';

/** Lý do không bật/tắt được (để khoá công tắc và hiện tooltip); undefined = bật/tắt được. */
function toggleBlockedReason(p: PluginInfo, t: (k: string) => string): string | undefined {
  if (p.state === 'missing') return t('plugins.missingCannotToggle');
  if (p.state === 'pending_approval') return t('plugins.approveFirst');
  if (p.is_enabled && p.state !== 'tripped' && p.state !== 'failed' && !p.is_disableable)
    return t('plugins.cannotDisable');
  return undefined;
}

/** Trạng thái "đang chạy" theo công tắc: enabled = bật; tripped/failed coi như tắt (bật lại để thử lại). */
const isOn = (p: PluginInfo) => p.state === 'enabled';

/**
 * Công tắc bật/tắt plugin: ConfirmDialog → POST :enable/:disable (If-Match theo version). Server đòi phiên elevated
 * nên client tự mở hộp xác thực lại (403 reauthentication_required). Lỗi 409 (phụ thuộc, đang được dùng bởi…)
 * hiện ngay trong hộp. Thành công: invalidate danh sách plugin, danh mục quyền và /meta (menu đổi không cần F5).
 */
export function PluginToggle({ plugin }: { plugin: PluginInfo }) {
  const { t, i18n } = useTranslation('core');
  const { api, refreshMeta } = useAuth();
  const qc = useQueryClient();
  const { toast } = useToast();
  const [open, setOpen] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const name = pick(plugin.name, i18n.language) || plugin.id;
  const on = isOn(plugin);
  const blocked = toggleBlockedReason(plugin, t);
  const target = !on;

  const confirm = async () => {
    setBusy(true);
    setError(null);
    try {
      await pluginApi.setEnabled(api, plugin, target);
      setOpen(false);
      toast({ title: t(target ? 'plugins.enabledToast' : 'plugins.disabledToast', { name }), tone: 'success' });
      await Promise.all([
        qc.invalidateQueries({ queryKey: PLUGINS_KEY }),
        qc.invalidateQueries({ queryKey: ['admin', 'permissions'] }),
        refreshMeta().catch(() => undefined),
      ]);
    } catch (err) {
      const extra = isApiError(err) ? (err.problem as unknown as Record<string, unknown>) : {};
      const list = (extra.required_by ?? extra.missing) as string[] | undefined;
      // 409: thông điệp theo code (đã dịch) + danh sách rõ ràng "Đang được dùng bởi: …" / "Cần bật trước: …".
      const head = errorText(err);
      const detail =
        Array.isArray(list) && list.length
          ? t(extra.required_by ? 'plugins.usedByBlock' : 'plugins.missingDeps', { list: list.join(', ') })
          : '';
      setError(detail && !head.includes(list!.join(', ')) ? `${head} ${detail}` : head);
      if (isApiError(err) && err.status === 412) void qc.invalidateQueries({ queryKey: PLUGINS_KEY });
    } finally {
      setBusy(false);
    }
  };

  return (
    // Không để click công tắc/hộp xác nhận (portal vẫn nổi bọt theo cây React) mở trang chi tiết (onRowClick).
    <span title={blocked} onClick={(e) => e.stopPropagation()}>
      <Switch
        checked={on}
        disabled={Boolean(blocked) || busy}
        aria-label={t(on ? 'plugins.toggleOff' : 'plugins.toggleOn', { name })}
        onCheckedChange={() => {
          setError(null);
          setOpen(true);
        }}
      />
      <ConfirmDialog
        open={open}
        // Ignored while the request runs: the re-auth dialog it may open on top (403 reauth_required) must not close
        // this one, or the outcome of the retried request (e.g. 409 "Đang được dùng bởi") would never be shown.
        onClose={() => {
          if (!busy) setOpen(false);
        }}
        onConfirm={confirm}
        danger={!target}
        loading={busy}
        error={error}
        title={t(target ? 'plugins.confirm.enableTitle' : 'plugins.confirm.disableTitle', { name })}
        description={
          t(target ? 'plugins.confirm.enableDesc' : 'plugins.confirm.disableDesc') +
          (!target && plugin.is_security_relevant ? ` ${t('plugins.confirm.securityWarning')}` : '')
        }
        confirmLabel={t(target ? 'plugins.confirm.enable' : 'plugins.confirm.disable')}
      />
    </span>
  );
}
