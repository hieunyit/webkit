import React, { Suspense, useEffect, useMemo, useRef, useState } from 'react';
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

/** Checkbox ba trạng thái (chọn hết / chọn một phần / không chọn) cho nút nhóm của cây quyền. */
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
 * Bộ chọn quyền dạng cây (kiểu cây quyền vai trò của Gin-Vue-Admin): nhóm theo module lõi rồi theo plugin, checkbox
 * ba trạng thái cho nhóm, thu gọn/mở từng nhóm, tìm kiếm, đánh dấu quyền chỉ toàn hệ thống và quyền của plugin đang
 * tắt (vẫn chọn được: quyền giữ trong vai trò, có tác dụng lại khi plugin bật).
 */
/** Bộ chọn quyền; tự nạp bundle i18n `admin` (dùng cả ở Cài đặt cá nhân › Token). */
export function PermissionPicker(props: PermissionPickerProps) {
  return (
    <Suspense fallback={<LoadingState rows={3} />}>
      <RequireBundle name="admin">
        <PermissionTree {...props} />
      </RequireBundle>
    </Suspense>
  );
}

function PermissionTree({ value, onChange, disabled, allowedCodes }: PermissionPickerProps) {
  const { t } = useTranslation('core');
  const loc = useLocalized();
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
  }, [catalog.data, q, allowedCodes]);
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
      <ul
        aria-label={t('rolePerm.tree')}
        className="max-h-[360px] space-y-2 overflow-y-auto rounded-[var(--wk-r-2)] border border-[var(--wk-border)] p-3"
      >
        {groups.length === 0 && (
          <li className="text-[length:var(--wk-text-sm)] text-[var(--wk-muted-fg)]">{t('admin.rbac.permNone')}</li>
        )}
        {groups.map((g) => {
          const codes = g.items.map((p) => p.code);
          const count = codes.filter((c) => selected.has(c)).length;
          const open = isOpen(g.key);
          const Chevron = open ? ChevronDown : ChevronRight;
          return (
            <li key={g.key} data-group={g.key}>
              <div className="flex items-center gap-2 text-[length:var(--wk-text-sm)] font-semibold text-[var(--wk-fg)]">
                <button
                  type="button"
                  className="rounded-[var(--wk-r-1)] p-0.5 text-[var(--wk-muted-fg)] hover:bg-[var(--wk-subtle)]"
                  aria-label={g.label}
                  aria-expanded={open}
                  onClick={() => setGroupOpen(g.key, !open)}
                >
                  <Chevron className="h-4 w-4" aria-hidden="true" />
                </button>
                <TriStateCheckbox
                  aria-label={t('admin.rbac.permSelectModule', { module: g.label })}
                  checked={count === codes.length && codes.length > 0}
                  indeterminate={count > 0 && count < codes.length}
                  disabled={disabled}
                  onChange={() => toggle(codes, count < codes.length)}
                />
                <span>{g.label}</span>
                {g.plugin ? <Badge>{t('rolePerm.pluginTag')}</Badge> : null}
                {g.pluginDisabled && (
                  <Badge variant="warning" title={t('rolePerm.pluginOffHint')} data-testid="wk-perm-plugin-off">
                    {t('rolePerm.pluginOff')}
                  </Badge>
                )}
                <span className="ml-auto text-[length:var(--wk-text-xs)] font-normal text-[var(--wk-muted-fg)]">
                  {count}/{codes.length}
                </span>
              </div>
              {open && (
                <ul className="mt-1.5 space-y-1.5">
                  {g.items.map((p) => (
                    <li key={p.code}>
                      <label className="flex items-start gap-2 pl-12 text-[length:var(--wk-text-sm)]">
                        <Checkbox
                          aria-label={p.code}
                          checked={selected.has(p.code)}
                          disabled={disabled}
                          onChange={(e) => toggle([p.code], e.target.checked)}
                        />
                        <span className="min-w-0">
                          <span className={`font-mono text-[length:var(--wk-text-xs)]${p.is_plugin_disabled ? ' line-through' : ''}`}>
                            {p.code}
                          </span>
                          {p.is_global_only && (
                            <Badge variant="warning" className="ml-2" title={t('admin.rbac.globalOnlyHint')}>
                              {t('admin.rbac.globalOnly')}
                            </Badge>
                          )}
                          {p.is_plugin_disabled && (
                            <Badge variant="warning" className="ml-2" title={t('rolePerm.pluginOffHint')}>
                              {t('rolePerm.pluginOff')}
                            </Badge>
                          )}
                          <span className="block text-[var(--wk-muted-fg)]">{loc(p.description)}</span>
                        </span>
                      </label>
                    </li>
                  ))}
                </ul>
              )}
            </li>
          );
        })}
        {unknown.length > 0 && (
          <li>
            <div className="text-[length:var(--wk-text-sm)] font-semibold">{t('admin.rbac.permUnknown')}</div>
            <ul className="space-y-1.5">
              {unknown.map((c) => (
                <li key={c}>
                  <label className="flex items-center gap-2 pl-6 font-mono text-[length:var(--wk-text-xs)]">
                    <Checkbox aria-label={c} checked disabled={disabled} onChange={() => toggle([c], false)} />
                    {c}
                  </label>
                </li>
              ))}
            </ul>
          </li>
        )}
      </ul>
    </div>
  );
}
