import React from 'react';
import { useTranslation } from 'react-i18next';
import { Badge } from '@hieunyit/webkit-ui';
import type { PluginCapabilities } from './api';
import {
  CAPABILITY_FUNCTION_CATALOG,
  CORE_READ_CATALOG,
  DATASETS_READ_CATALOG,
  type CoreApiObjectInfo,
} from './coreApiCatalog.gen';

/** Thứ tự hiển thị năng lực (giống danh sách quyền của app Android: nhạy cảm trước). */
const CAPABILITY_KINDS = [
  'public_routes',
  'egress',
  'integrations',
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
  'human_tx',
  'machine_tx',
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
 * Mức rủi ro (L0–L4, plan v2 §3.3) và dữ liệu cá nhân của một giá trị năng lực, lấy từ catalog core_api
 * (coreApiCatalog.gen.ts sinh từ contracts/core-api/catalog.yaml, không gõ tay): mỗi view của core_read, và năng lực
 * được một hàm core_api kiểm tra (notify -> notify_send), và mỗi dataset lõi của datasets_read.
 */
/** `*` và `<module>.*` phủ mọi dataset khớp: mức rủi ro cao nhất và hợp các trường dữ liệu cá nhân của chúng. */
function datasetInfo(v: string): CoreApiObjectInfo | undefined {
  if (!v.endsWith('*')) return DATASETS_READ_CATALOG[v];
  const prefix = v.slice(0, -1);
  let out: CoreApiObjectInfo | undefined;
  for (const [id, info] of Object.entries(DATASETS_READ_CATALOG)) {
    if (!id.startsWith(prefix)) continue;
    out = out
      ? { risk: info.risk > out.risk ? info.risk : out.risk, personalData: [...new Set([...out.personalData, ...info.personalData])] }
      : info;
  }
  return out;
}

function valueInfo(kind: CapabilityKind, v: string): CoreApiObjectInfo | undefined {
  if (kind === 'core_read') return CORE_READ_CATALOG[v];
  if (kind === 'datasets_read') return datasetInfo(v);
  if (v === '✓') return CAPABILITY_FUNCTION_CATALOG[kind];
  return undefined;
}

/** L1 trở xuống là mức profile đã duyệt: không gắn nhãn, tránh nhiễu. */
const showsRisk = (info: CoreApiObjectInfo | undefined): info is CoreApiObjectInfo => !!info && info.risk >= 'L2';

/** Nhãn rủi ro (L2 vàng, L3+ đỏ) và nhãn dữ liệu cá nhân cho một giá trị, theo catalog. */
function ValueBadges({ kind, value }: { kind: CapabilityKind; value: string }) {
  const { t } = useTranslation('core');
  const info = valueInfo(kind, value);
  // A wildcard that matches no catalog dataset (e.g. another plugin's) is unknown: show the highest risk, not none.
  if (!info && kind === 'datasets_read' && value.endsWith('*')) {
    return (
      <Badge variant="danger" className="ml-1.5" data-testid="wk-capability-risk" data-risk="unknown">
        {t('plugins.cap.riskUnknown')}
      </Badge>
    );
  }
  if (!showsRisk(info)) return null;
  const variant = info.risk >= 'L3' ? 'danger' : 'warning';
  return (
    <>
      <Badge variant={variant} className="ml-1.5" data-testid="wk-capability-risk" data-risk={info.risk}>
        {t('plugins.cap.riskLevel', { level: info.risk })}
      </Badge>
      {info.personalData.length > 0 && (
        <Badge variant={variant} className="ml-1.5" data-testid="wk-capability-pii">
          {t('plugins.cap.pii', {
            fields: info.personalData.map((f) => t(`plugins.cap.personalField.${f}`, { defaultValue: f })).join(', '),
          })}
        </Badge>
      )}
    </>
  );
}

/** Năng lực nhạy cảm: mở bề mặt tấn công hoặc chạm dữ liệu ngoài schema của plugin. */
const SENSITIVE = new Set<CapabilityKind>([
  'public_routes',
  'egress',
  'integrations',
  'secrets',
  'personal_data',
  'core_read',
  'plugin_read',
  'core_references',
  'datasets_read',
  'events_subscribe',
  'human_tx',
  'machine_tx',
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
            <div className="w-full shrink-0 sm:w-56">
              <div className="text-[length:var(--wk-text-sm)] font-medium">{t(`plugins.cap.kind.${kind}`, { defaultValue: kind })}</div>
              {isSensitive(kind) && values.length > 0 && (
                <Badge variant="warning" className="mt-1">
                  {t('plugins.cap.risk.high')}
                </Badge>
              )}
            </div>
            <div className="min-w-0 flex-1 basis-full sm:basis-0">
              {values.length === 0 ? (
                <span className="text-[length:var(--wk-text-sm)] text-[var(--wk-muted-fg)]">{t('plugins.cap.none')}</span>
              ) : (
                <ul className="flex flex-wrap gap-1.5">
                  {values.map((v) => (
                    <li key={v}>
                      <code className="break-all rounded-[var(--wk-r-1)] bg-[var(--wk-subtle)] px-1.5 py-0.5 text-[length:var(--wk-text-xs)]">
                        {v === '✓' ? t('plugins.cap.yes') : v}
                      </code>
                      <ValueBadges kind={kind} value={v} />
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
          <dd className="mt-1 space-y-0.5 break-all font-mono text-[length:var(--wk-text-xs)]">
            {d.added.map((v) => (
              <div key={`+${v}`} className="text-[var(--wk-success)]">
                <span aria-hidden="true">+</span>
                <span className="sr-only">{t('plugins.cap.added')}:</span> {v}
                <ValueBadges kind={d.kind} value={v} />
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
