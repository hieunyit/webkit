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
  'plugin_read',
  'core_references',
  'datasets_read',
  'events_subscribe',
  'routes',
  'permissions',
  'resources',
  'audit_actions',
  'events_publish',
  'exports',
  'datasets',
  'jobs',
  'notify',
  'storage',
  'csv_exports',
  'search',
  'saved_filters',
  'slots',
  'settings',
  'mcp_tools',
] as const satisfies ReadonlyArray<keyof PluginCapabilities>;

type CapabilityKind = (typeof CAPABILITY_KINDS)[number];

/** Lỗi biên dịch ở đây = spec có năng lực mới chưa thêm vào CAPABILITY_KINDS (và nhãn plugins.cap.kind.*). */
type MissingKinds = Exclude<keyof PluginCapabilities, CapabilityKind>;
const exhaustive: [MissingKinds] extends [never] ? true : MissingKinds = true;
void exhaustive;

/** Năng lực server gửi mà bản giao diện này chưa biết vẫn phải hiện ra: người duyệt không được duyệt mù. */
function kindsOf(...caps: (PluginCapabilities | null | undefined)[]): CapabilityKind[] {
  const known = new Set<string>(CAPABILITY_KINDS);
  const extra = caps.flatMap((c) => Object.keys(c ?? {})).filter((k) => !known.has(k));
  return [...([...new Set(extra)] as CapabilityKind[]), ...CAPABILITY_KINDS];
}
const isSensitive = (kind: CapabilityKind) => SENSITIVE.has(kind) || !(CAPABILITY_KINDS as readonly string[]).includes(kind);
type StorageCap = NonNullable<PluginCapabilities['storage']>;
type StorageFormatter = (v: StorageCap) => string;

const defaultFormatStorage: StorageFormatter = (v) =>
  `quota ${v.quota_mb} MB · max object ${v.max_object_mb} MB · max objects ${v.max_objects || 'core default'}`;

export function useFormatStorage(): StorageFormatter {
  const { t } = useTranslation('core');
  return React.useCallback(
    (v: StorageCap) =>
      t('plugins.cap.storageSummary', {
        quota: v.quota_mb,
        maxObject: v.max_object_mb,
        maxObjects: v.max_objects || t('plugins.cap.storageCoreDefault'),
      }),
    [t],
  );
}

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
const SENSITIVE = new Set<CapabilityKind>([
  'public_routes',
  'egress',
  'secrets',
  'personal_data',
  'core_read',
  'plugin_read',
  'core_references',
  'datasets_read',
  'events_subscribe',
]);

/** Giá trị năng lực dạng chuỗi so sánh được (diff giữa bản đã duyệt và bản hiện tại). */
function capabilityValues(
  caps: PluginCapabilities | null | undefined,
  kind: CapabilityKind,
  formatStorage: StorageFormatter = defaultFormatStorage,
): string[] {
  const v = caps?.[kind];
  if (v === undefined || v === null || v === false) return [];
  if (v === true) return ['✓'];
  if (kind === 'storage' && typeof v === 'object' && !Array.isArray(v) && 'quota_mb' in v) {
    // R3: một giá trị so sánh được, để phần khác biệt hiện việc tăng/giảm hạn mức.
    return [formatStorage(v)];
  }
  if (!Array.isArray(v)) return [JSON.stringify(v)];
  return v
    .map((x) => {
      if (typeof x === 'string') return x;
      if ('host' in x) return `${x.host}:${(x.ports?.length ? x.ports : [443]).join(',')}`;
      if ('method' in x) return `${x.method} ${x.path} — ${x.reason}`;
      return JSON.stringify(x);
    })
    .sort();
}

interface CapabilityDiff {
  kind: CapabilityKind;
  added: string[];
  removed: string[];
}

export function diffCapabilities(
  approved: PluginCapabilities | null | undefined,
  current: PluginCapabilities,
  formatStorage: StorageFormatter = defaultFormatStorage,
): CapabilityDiff[] {
  const out: CapabilityDiff[] = [];
  for (const kind of kindsOf(approved, current)) {
    const before = new Set(capabilityValues(approved, kind, formatStorage));
    const after = new Set(capabilityValues(current, kind, formatStorage));
    const added = [...after].filter((x) => !before.has(x));
    const removed = [...before].filter((x) => !after.has(x));
    if (added.length || removed.length) out.push({ kind, added, removed });
  }
  return out;
}

/** Danh sách năng lực đã khai, nhóm theo loại, đánh dấu loại nhạy cảm. */
export function CapabilityList({ caps }: { caps: PluginCapabilities }) {
  const { t } = useTranslation('core');
  const formatStorage = useFormatStorage();
  return (
    <ul className="divide-y divide-[var(--wk-border)]" data-testid="wk-capabilities">
      {kindsOf(caps).map((kind) => {
        const values = capabilityValues(caps, kind, formatStorage);
        return (
          <li key={kind} className="flex flex-wrap items-start gap-3 py-2.5" data-kind={kind}>
            <div className="w-56 shrink-0">
              <div className="text-[length:var(--wk-text-sm)] font-medium">{t(`plugins.cap.kind.${kind}`, { defaultValue: kind })}</div>
              {isSensitive(kind) && values.length > 0 && (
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
  // Hash duyệt gồm cả trường ngoài năng lực (cách ly, hạng, giới hạn, phụ thuộc...): hash lệch mà năng lực giống nhau
  // không có nghĩa là "không có gì đổi".
  if (diff.length === 0) return <p data-testid="wk-capability-diff-other">{t('plugins.cap.otherDiff')}</p>;
  return (
    <dl className="space-y-3" data-testid="wk-capability-diff">
      {diff.map((d) => (
        <div key={d.kind}>
          <dt className="text-[length:var(--wk-text-sm)] font-semibold">
            {t(`plugins.cap.kind.${d.kind}`, { defaultValue: d.kind })}
            {isSensitive(d.kind) && d.added.length > 0 && (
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
