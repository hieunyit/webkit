import React from 'react';
import { useTranslation } from 'react-i18next';
import { Badge } from '@hieunyit/webkit-ui';
import type { PluginCapabilities } from './api';

/** Thứ tự hiển thị năng lực (giống danh sách quyền của app Android: nhạy cảm trước). */
const CAPABILITY_KINDS = [
  'public_routes',
  'egress',
  'secrets',
  'personal_data',
  'core_read',
  'events_subscribe',
  'routes',
  'permissions',
  'resources',
  'audit_actions',
  'events_publish',
  'jobs',
  'notify',
  'storage',
  'csv_exports',
  'search',
  'saved_filters',
  'slots',
  'settings',
] as const satisfies ReadonlyArray<keyof PluginCapabilities>;

type CapabilityKind = (typeof CAPABILITY_KINDS)[number];

/**
 * Giá trị năng lực chạm dữ liệu cá nhân (PII): hiện nhãn riêng trong danh sách và phần khác biệt. `users_contact` là
 * view core_api có e-mail người dùng; plugin chỉ có khi khai riêng (users_public không có e-mail).
 */
const PII_VALUES: Partial<Record<CapabilityKind, ReadonlySet<string>>> = { core_read: new Set(['users_contact']) };
const isPii = (kind: CapabilityKind, v: string) => PII_VALUES[kind]?.has(v) ?? false;

function PiiBadge() {
  const { t } = useTranslation('core');
  return (
    <Badge variant="danger" className="ml-1.5" data-testid="wk-capability-pii">
      {t('plugins.cap.pii')}
    </Badge>
  );
}

/** Năng lực nhạy cảm: mở bề mặt tấn công hoặc chạm dữ liệu ngoài schema của plugin. */
const SENSITIVE = new Set<CapabilityKind>(['public_routes', 'egress', 'secrets', 'personal_data', 'core_read', 'events_subscribe']);

/** Giá trị năng lực dạng chuỗi so sánh được (diff giữa bản đã duyệt và bản hiện tại). */
function capabilityValues(caps: PluginCapabilities | null | undefined, kind: CapabilityKind): string[] {
  const v = caps?.[kind];
  if (v === undefined || v === null || v === false) return [];
  if (v === true) return ['✓'];
  if (kind === 'storage' && typeof v === 'object' && !Array.isArray(v) && 'quota_mb' in v) {
    // R3: một giá trị so sánh được, để phần khác biệt hiện việc tăng/giảm hạn mức.
    return [`quota ${v.quota_mb} MB · max object ${v.max_object_mb} MB · max objects ${v.max_objects || 'core default'}`];
  }
  if (!Array.isArray(v)) return [];
  return v
    .map((x) => {
      if (typeof x === 'string') return x;
      if ('host' in x) return `${x.host}:${(x.ports?.length ? x.ports : [443]).join(',')}`;
      return `${x.method} ${x.path} — ${x.reason}`;
    })
    .sort();
}

interface CapabilityDiff {
  kind: CapabilityKind;
  added: string[];
  removed: string[];
}

export function diffCapabilities(approved: PluginCapabilities | null | undefined, current: PluginCapabilities): CapabilityDiff[] {
  const out: CapabilityDiff[] = [];
  for (const kind of CAPABILITY_KINDS) {
    const before = new Set(capabilityValues(approved, kind));
    const after = new Set(capabilityValues(current, kind));
    const added = [...after].filter((x) => !before.has(x));
    const removed = [...before].filter((x) => !after.has(x));
    if (added.length || removed.length) out.push({ kind, added, removed });
  }
  return out;
}

/** Danh sách năng lực đã khai, nhóm theo loại, đánh dấu loại nhạy cảm. */
export function CapabilityList({ caps }: { caps: PluginCapabilities }) {
  const { t } = useTranslation('core');
  return (
    <ul className="divide-y divide-[var(--wk-border)]" data-testid="wk-capabilities">
      {CAPABILITY_KINDS.map((kind) => {
        const values = capabilityValues(caps, kind);
        return (
          <li key={kind} className="flex flex-wrap items-start gap-3 py-2.5" data-kind={kind}>
            <div className="w-56 shrink-0">
              <div className="text-[length:var(--wk-text-sm)] font-medium">{t(`plugins.cap.kind.${kind}`)}</div>
              {SENSITIVE.has(kind) && values.length > 0 && (
                <Badge variant="warning" className="mt-1">
                  {t('plugins.cap.risk.high')}
                </Badge>
              )}
            </div>
            <div className="min-w-0 flex-1">
              {values.length === 0 ? (
                <span className="text-[length:var(--wk-text-sm)] text-[var(--wk-muted-fg)]">{t('plugins.cap.none')}</span>
              ) : (
                <ul className="flex flex-wrap gap-1.5">
                  {values.map((v) => (
                    <li key={v}>
                      <code className="rounded-[var(--wk-r-1)] bg-[var(--wk-subtle)] px-1.5 py-0.5 text-[length:var(--wk-text-xs)]">
                        {v === '✓' ? t('plugins.cap.yes') : v}
                      </code>
                      {isPii(kind, v) && <PiiBadge />}
                    </li>
                  ))}
                </ul>
              )}
            </div>
          </li>
        );
      })}
    </ul>
  );
}

/** Phần khác biệt năng lực (pending_approval): + thêm (xanh), − bỏ (đỏ). */
export function CapabilityDiffView({ diff }: { diff: CapabilityDiff[] }) {
  const { t } = useTranslation('core');
  if (diff.length === 0) return <p className="text-[var(--wk-muted-fg)]">{t('plugins.cap.noDiff')}</p>;
  return (
    <dl className="space-y-3" data-testid="wk-capability-diff">
      {diff.map((d) => (
        <div key={d.kind}>
          <dt className="text-[length:var(--wk-text-sm)] font-semibold">
            {t(`plugins.cap.kind.${d.kind}`)}
            {SENSITIVE.has(d.kind) && d.added.length > 0 && (
              <Badge variant="warning" className="ml-2">
                {t('plugins.cap.risk.high')}
              </Badge>
            )}
          </dt>
          <dd className="mt-1 space-y-0.5 font-mono text-[length:var(--wk-text-xs)]">
            {d.added.map((v) => (
              <div key={`+${v}`} className="text-[var(--wk-success)]">
                <span aria-hidden="true">+</span>
                <span className="sr-only">{t('plugins.cap.added')}:</span> {v}
                {isPii(d.kind, v) && <PiiBadge />}
              </div>
            ))}
            {d.removed.map((v) => (
              <div key={`-${v}`} className="text-[var(--wk-danger)]">
                <span aria-hidden="true">−</span>
                <span className="sr-only">{t('plugins.cap.removed')}:</span> {v}
              </div>
            ))}
          </dd>
        </div>
      ))}
    </dl>
  );
}
