import React from 'react';
import { Badge, type BadgeProps } from './primitives';

/** Trạng thái plugin (plugin-contract §3). Chỉ `enabled` là đang hoạt động. */
export type PluginState = 'enabled' | 'disabled' | 'failed' | 'tripped' | 'missing' | 'pending_approval';

export const PLUGIN_STATES: readonly PluginState[] = ['enabled', 'disabled', 'pending_approval', 'failed', 'tripped', 'missing'];

const TONE: Record<PluginState, NonNullable<BadgeProps['variant']>> = {
  enabled: 'success',
  disabled: 'default',
  pending_approval: 'primary',
  failed: 'danger',
  tripped: 'danger',
  missing: 'warning',
};

export interface PluginStateBadgeProps {
  state: PluginState | string;
  /** Nhãn đã dịch (vd. t('plugins.state.enabled')). */
  label: string;
  /** Giải thích thêm (vd. lý do failed/tripped), hiện dạng tooltip gốc. */
  title?: string;
  className?: string;
}

/** Huy hiệu trạng thái plugin có màu theo mức độ: bật = xanh, chờ duyệt = nhấn, lỗi/ngắt = đỏ, thiếu = vàng. */
export function PluginStateBadge({ state, label, title, className }: PluginStateBadgeProps) {
  return (
    <Badge variant={TONE[state as PluginState] ?? 'default'} dot title={title} data-plugin-state={state} className={className}>
      {label}
    </Badge>
  );
}
