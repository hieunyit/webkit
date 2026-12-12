import React, { useMemo, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Badge, Checkbox, ErrorState, Input, LoadingState } from '@hieunyit/webkit-ui';
import { groupByModule, useLocalized, usePermissionCatalog } from './permissions';

interface PermissionPickerProps {
  value: string[];
  onChange: (next: string[]) => void;
  disabled?: boolean;
  /** Chỉ cho chọn các mã này (vd. quyền người dùng đang có khi tạo API token cá nhân). */
  allowedCodes?: ReadonlySet<string>;
}

/** Bộ chọn quyền: nhóm theo module, có tìm kiếm, đánh dấu quyền chỉ toàn hệ thống (global-only). */
export function PermissionPicker({ value, onChange, disabled, allowedCodes }: PermissionPickerProps) {
  const { t } = useTranslation('core');
  const loc = useLocalized();
  const catalog = usePermissionCatalog();
  const [q, setQ] = useState('');
  const selected = useMemo(() => new Set(value), [value]);

  const filtered = useMemo(() => {
    const needle = q.trim().toLowerCase();
    const items = (catalog.data ?? []).filter((p) => !allowedCodes || allowedCodes.has(p.code));
    return needle
      ? items.filter((p) => `${p.code} ${p.module} ${loc(p.description)}`.toLowerCase().includes(needle))
      : items;
  }, [catalog.data, q, allowedCodes]);
  const groups = useMemo(() => groupByModule(filtered), [filtered]);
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

  if (catalog.isLoading) return <LoadingState rows={3} />;
  if (catalog.error)
    return <ErrorState error={catalog.error} title={t('admin.rbac.permLoadError')} onRetry={() => void catalog.refetch()} />;

  return (
    <div className="space-y-3">
      <div className="flex items-center gap-3">
        <Input
          type="search"
          aria-label={t('admin.rbac.permSearch')}
          placeholder={t('admin.rbac.permSearch')}
          value={q}
          onChange={(e) => setQ(e.target.value)}
          // Ô lọc nằm trong form tạo role/token: Enter chỉ lọc, không gửi form.
          onKeyDown={(e) => {
            if (e.key === 'Enter') e.preventDefault();
          }}
        />
        <span className="shrink-0 text-[length:var(--wk-text-xs)] text-[var(--wk-muted-fg)]" aria-live="polite">
          {t('admin.rbac.permSelected', { count: value.length })}
        </span>
      </div>
      <div className="max-h-[320px] space-y-4 overflow-y-auto rounded-[var(--wk-r-2)] border border-[var(--wk-border)] p-3">
        {groups.length === 0 && (
          <p className="text-[length:var(--wk-text-sm)] text-[var(--wk-muted-fg)]">{t('admin.rbac.permNone')}</p>
        )}
        {groups.map(([module, items]) => {
          const codes = items.map((p) => p.code);
          const all = codes.every((c) => selected.has(c));
          return (
            <fieldset key={module} className="space-y-1.5">
              <legend className="flex items-center gap-2 text-[length:var(--wk-text-sm)] font-semibold text-[var(--wk-fg)]">
                <Checkbox
                  aria-label={t('admin.rbac.permSelectModule', { module })}
                  checked={all}
                  disabled={disabled}
                  onChange={(e) => toggle(codes, e.target.checked)}
                />
                {module}
              </legend>
              {items.map((p) => (
                <label key={p.code} className="flex items-start gap-2 pl-6 text-[length:var(--wk-text-sm)]">
                  <Checkbox
                    aria-label={p.code}
                    checked={selected.has(p.code)}
                    disabled={disabled}
                    onChange={(e) => toggle([p.code], e.target.checked)}
                  />
                  <span className="min-w-0">
                    <span className="font-mono text-[length:var(--wk-text-xs)]">{p.code}</span>
                    {p.is_global_only && (
                      <Badge variant="warning" className="ml-2" title={t('admin.rbac.globalOnlyHint')}>
                        {t('admin.rbac.globalOnly')}
                      </Badge>
                    )}
                    <span className="block text-[var(--wk-muted-fg)]">{loc(p.description)}</span>
                  </span>
                </label>
              ))}
            </fieldset>
          );
        })}
        {unknown.length > 0 && (
          <fieldset className="space-y-1.5">
            <legend className="text-[length:var(--wk-text-sm)] font-semibold">{t('admin.rbac.permUnknown')}</legend>
            {unknown.map((c) => (
              <label key={c} className="flex items-center gap-2 pl-6 font-mono text-[length:var(--wk-text-xs)]">
                <Checkbox aria-label={c} checked disabled={disabled} onChange={() => toggle([c], false)} />
                {c}
              </label>
            ))}
          </fieldset>
        )}
      </div>
    </div>
  );
}
