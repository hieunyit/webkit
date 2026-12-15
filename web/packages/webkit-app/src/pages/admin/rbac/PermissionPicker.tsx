import React, { Suspense, useEffect, useId, useMemo, useRef, useState } from 'react';
import { RequireBundle } from '../../../i18n/lazyBundles';
import { useTranslation } from 'react-i18next';
import { ChevronDown, ChevronRight } from 'lucide-react';
import { Badge, Button, Checkbox, ErrorState, Input, LoadingState } from '@hieunyit/webkit-ui';
import { groupPermissionTree, useLocalized, usePermissionCatalog } from './permissions';

interface PermissionPickerProps {
  value: string[];
  onChange: (next: string[]) => void;
  disabled?: boolean;
  /** Chỉ cho chọn các mã này (vd. quyền người dùng đang có khi tạo API token cá nhân). */
  allowedCodes?: ReadonlySet<string>;
}

/** Checkbox ba trạng thái (chọn hết / chọn một phần / không chọn) cho nút nhóm của bảng quyền. */
function TriStateCheckbox({
  checked,
  indeterminate,
  ...rest
}: React.ComponentProps<typeof Checkbox> & { indeterminate: boolean }) {
  const ref = useRef<HTMLInputElement>(null);
  useEffect(() => {
    if (ref.current) ref.current.indeterminate = indeterminate;
  }, [indeterminate]);
  return <Checkbox ref={ref} checked={checked} aria-checked={indeterminate ? 'mixed' : checked} {...rest} />;
}

/**
 * Bảng chọn quyền theo nhóm module/plugin: cột chọn, mã quyền, mô tả và phạm vi.
 * Tự nạp bundle i18n `admin` (dùng cả ở Cài đặt cá nhân › Token và Service Account › Token).
 */
export function PermissionPicker(props: PermissionPickerProps) {
  return (
    <Suspense fallback={<LoadingState rows={3} />}>
      <RequireBundle name="admin">
        <PermissionTable {...props} />
      </RequireBundle>
    </Suspense>
  );
}

function PermissionTable({ value, onChange, disabled, allowedCodes }: PermissionPickerProps) {
  const { t } = useTranslation('core');
  const loc = useLocalized();
  const baseId = useId();
  const catalog = usePermissionCatalog();
  const [q, setQ] = useState('');
  const [collapsed, setCollapsed] = useState<ReadonlySet<string>>(new Set());
  const selected = useMemo(() => new Set(value), [value]);

  const filtered = useMemo(() => {
    const needle = q.trim().toLowerCase();
    const items = (catalog.data ?? []).filter((p) => !allowedCodes || allowedCodes.has(p.code));
    return needle
      ? items.filter((p) => `${p.code} ${p.module} ${p.plugin ?? ''} ${loc(p.description)}`.toLowerCase().includes(needle))
      : items;
  }, [catalog.data, q, allowedCodes, loc]);
  const groups = useMemo(() => groupPermissionTree(filtered), [filtered]);
  const known = useMemo(() => new Set((catalog.data ?? []).map((p) => p.code)), [catalog.data]);
  const unknown = value.filter((c) => catalog.data && !known.has(c));

  const toggle = (codes: string[], on: boolean) => {
    const next = new Set(value);
    for (const c of codes) {
      if (on) next.add(c);
      else next.delete(c);
    }
    onChange([...next]);
  };
  const setGroupOpen = (key: string, open: boolean) =>
    setCollapsed((prev) => {
      const next = new Set(prev);
      if (open) next.delete(key);
      else next.add(key);
      return next;
    });

  if (catalog.isLoading) return <LoadingState rows={3} />;
  if (catalog.error)
    return <ErrorState error={catalog.error} title={t('admin.rbac.permLoadError')} onRetry={() => void catalog.refetch()} />;

  // Đang tìm: luôn mở mọi nhóm để thấy kết quả.
  const isOpen = (key: string) => Boolean(q.trim()) || !collapsed.has(key);

  return (
    <div className="space-y-3">
      <div className="flex flex-wrap items-center gap-3">
        <Input
          type="search"
          className="min-w-[200px] flex-1"
          aria-label={t('admin.rbac.permSearch')}
          placeholder={t('admin.rbac.permSearch')}
          value={q}
          onChange={(e) => setQ(e.target.value)}
          // Ô lọc nằm trong form tạo role/token: Enter chỉ lọc, không gửi form.
          onKeyDown={(e) => {
            if (e.key === 'Enter') e.preventDefault();
          }}
        />
        <Button variant="ghost" size="sm" onClick={() => setCollapsed(new Set())}>
          {t('rolePerm.expandAll')}
        </Button>
        <Button variant="ghost" size="sm" onClick={() => setCollapsed(new Set(groups.map((g) => g.key)))}>
          {t('rolePerm.collapseAll')}
        </Button>
        <span className="shrink-0 text-[length:var(--wk-text-xs)] text-[var(--wk-muted-fg)]" aria-live="polite">
          {t('admin.rbac.permSelected', { count: value.length })}
        </span>
      </div>
      <div
        role="region"
        aria-label={t('rolePerm.tree')}
        className="max-h-[380px] overflow-auto rounded-[var(--wk-r-2)] border border-[var(--wk-border)] bg-[var(--wk-surface)]"
      >
        <table className="w-full border-collapse text-left text-[length:var(--wk-text-sm)]">
          <thead className="sticky top-0 z-10 border-b border-[var(--wk-border)] bg-[var(--wk-surface)] text-[length:var(--wk-text-xs)] font-semibold uppercase tracking-wide text-[var(--wk-muted-fg)]">
            <tr>
              <th scope="col" className="w-10 px-3 py-2">
                <span className="sr-only">{t('app.actions')}</span>
              </th>
              <th scope="col" className="px-3 py-2">
                {t('admin.rbac.colPermission')}
              </th>
              <th scope="col" className="px-3 py-2">
                {t('admin.colDescription')}
              </th>
              <th scope="col" className="whitespace-nowrap px-3 py-2 text-right">
                {t('admin.colScope')}
              </th>
            </tr>
          </thead>
          <tbody>
            {groups.length === 0 && unknown.length === 0 && (
              <tr>
                <td colSpan={4} className="px-3 py-6 text-center text-[var(--wk-muted-fg)]">
                  {t('admin.rbac.permNone')}
                </td>
              </tr>
            )}
            {groups.map((g) => {
              const codes = g.items.map((p) => p.code);
              const count = codes.filter((c) => selected.has(c)).length;
              const open = isOpen(g.key);
              const Chevron = open ? ChevronDown : ChevronRight;
              return (
                <React.Fragment key={g.key}>
                  <tr data-group={g.key} className="border-b border-[var(--wk-border)] bg-[var(--wk-subtle)]">
                    <td className="w-10 px-3 py-2 align-middle">
                      <TriStateCheckbox
                        aria-label={t('admin.rbac.permSelectModule', { module: g.label })}
                        checked={count === codes.length && codes.length > 0}
                        indeterminate={count > 0 && count < codes.length}
                        disabled={disabled}
                        onChange={() => toggle(codes, count < codes.length)}
                      />
                    </td>
                    <td colSpan={3} className="px-3 py-2 align-middle">
                      <div className="flex items-center gap-2 font-semibold text-[var(--wk-fg)]">
                        <button
                          type="button"
                          className="inline-flex items-center gap-1.5 rounded-[var(--wk-r-1)] px-1 py-0.5 text-left hover:bg-[var(--wk-surface)]"
                          aria-label={g.label}
                          aria-expanded={open}
                          onClick={() => setGroupOpen(g.key, !open)}
                        >
                          <Chevron className="h-4 w-4 text-[var(--wk-muted-fg)]" aria-hidden="true" />
                          <span>{g.label}</span>
                        </button>
                        {g.plugin ? <Badge>{t('rolePerm.pluginTag')}</Badge> : null}
                        {g.pluginDisabled && (
                          <Badge variant="warning" title={t('rolePerm.pluginOffHint')} data-testid="wk-perm-plugin-off">
                            {t('rolePerm.pluginOff')}
                          </Badge>
                        )}
                        <span className="ml-auto font-mono text-[length:var(--wk-text-xs)] font-normal text-[var(--wk-muted-fg)]">
                          {count}/{codes.length}
                        </span>
                      </div>
                    </td>
                  </tr>
                  {open &&
                    g.items.map((p) => {
                      const cid = `${baseId}-${p.code}`;
                      return (
                        <tr
                          key={p.code}
                          className="border-b border-[var(--wk-border)] last:border-b-0 hover:bg-[var(--wk-subtle)]/50"
                        >
                          <td className="w-10 px-3 py-2 align-middle">
                            <Checkbox
                              id={cid}
                              aria-label={p.code}
                              checked={selected.has(p.code)}
                              disabled={disabled}
                              onChange={(e) => toggle([p.code], e.target.checked)}
                            />
                          </td>
                          <td className="whitespace-nowrap px-3 py-2 align-middle">
                            <label
                              htmlFor={cid}
                              className={`cursor-pointer font-mono text-[length:var(--wk-text-xs)]${p.is_plugin_disabled ? ' line-through text-[var(--wk-muted-fg)]' : ''}`}
                            >
                              {p.code}
                            </label>
                          </td>
                          <td className="px-3 py-2 align-middle text-[var(--wk-muted-fg)]">
                            <label htmlFor={cid} className="block cursor-pointer">
                              {loc(p.description)}
                            </label>
                          </td>
                          <td className="whitespace-nowrap px-3 py-2 text-right align-middle">
                            <span className="inline-flex flex-wrap justify-end gap-1">
                              {p.is_global_only && (
                                <Badge variant="warning" title={t('admin.rbac.globalOnlyHint')}>
                                  {t('admin.rbac.globalOnly')}
                                </Badge>
                              )}
                              {p.is_plugin_disabled && (
                                <Badge variant="warning" title={t('rolePerm.pluginOffHint')}>
                                  {t('rolePerm.pluginOff')}
                                </Badge>
                              )}
                              {!p.is_global_only && !p.is_plugin_disabled && (
                                <span className="text-[length:var(--wk-text-xs)] text-[var(--wk-muted-fg)]">—</span>
                              )}
                            </span>
                          </td>
                        </tr>
                      );
                    })}
                </React.Fragment>
              );
            })}
            {unknown.length > 0 && (
              <>
                <tr className="border-b border-[var(--wk-border)] bg-[var(--wk-subtle)]">
                  <td colSpan={4} className="px-3 py-2 font-semibold text-[var(--wk-fg)]">
                    {t('admin.rbac.permUnknown')}
                  </td>
                </tr>
                {unknown.map((c) => {
                  const cid = `${baseId}-unk-${c}`;
                  return (
                    <tr key={c} className="border-b border-[var(--wk-border)] last:border-b-0">
                      <td className="w-10 px-3 py-2 align-middle">
                        <Checkbox id={cid} aria-label={c} checked disabled={disabled} onChange={() => toggle([c], false)} />
                      </td>
                      <td colSpan={3} className="px-3 py-2 align-middle font-mono text-[length:var(--wk-text-xs)]">
                        <label htmlFor={cid}>{c}</label>
                      </td>
                    </tr>
                  );
                })}
              </>
            )}
          </tbody>
        </table>
      </div>
    </div>
  );
}
