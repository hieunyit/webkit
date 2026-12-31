import { useMemo, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Filter, X } from 'lucide-react';
import { Button, Input, Select } from '@hieunyit/webkit-ui';
import type { components } from '@hieunyit/webkit-core';
import type { Dataset, ReportSource } from './types';

export type DashboardFilter = components['schemas']['DashboardFilter'];

type Option = { name: string; label: string; values: string[] | null; valueLabels: Record<string, string> };

/**
 * Dashboard-wide filters: the filter fields of the dashboard's datasets (by name), one value each. The server applies
 * a field to every widget whose dataset declares it; the others are marked in their header (ignored_filters).
 */
export function dashboardFilterOptions(sources: ReportSource[], datasetByID: Map<string, Dataset>, lang: 'vi' | 'en'): Option[] {
  const by = new Map<string, Option>();
  for (const s of sources) {
    const ds = datasetByID.get(s.dataset_id);
    for (const f of ds?.filters ?? []) {
      const ops = f.ops?.length ? f.ops : ['eq', 'ne', 'in'];
      if (!ops.includes('eq') && !ops.includes('in')) continue;
      const dim = ds?.dimensions.find((d) => d.name === f.name);
      const labels = Object.fromEntries(Object.entries(dim?.value_labels ?? {}).map(([v, l]) => [v, l[lang] || v]));
      const prev = by.get(f.name);
      if (!prev) {
        by.set(f.name, { name: f.name, label: f.label?.[lang] || f.name, values: f.values?.length ? [...f.values] : null, valueLabels: labels });
        continue;
      }
      // One dataset takes any value: free text. Otherwise the union of the allowed values.
      prev.values = prev.values && f.values?.length ? [...new Set([...prev.values, ...f.values])] : null;
      prev.valueLabels = { ...labels, ...prev.valueLabels };
    }
  }
  return [...by.values()].sort((a, b) => a.label.localeCompare(b.label));
}

export function DashboardFilters({
  options,
  value,
  onChange,
}: {
  options: Option[];
  value: DashboardFilter[];
  onChange: (next: DashboardFilter[]) => void;
}) {
  const { t } = useTranslation('reports');
  const [pending, setPending] = useState<string | null>(null);
  const [text, setText] = useState('');
  const byName = useMemo(() => new Map(options.map((o) => [o.name, o] as const)), [options]);
  if (!options.length) return null;
  const active = value.filter((f) => byName.has(f.field));
  const free = options.filter((o) => !value.some((f) => f.field === o.name) && o.name !== pending);
  const pendingOpt = pending ? byName.get(pending) : undefined;
  const apply = (field: string, v: string) => {
    const val = v.trim();
    if (!val) return;
    onChange([...value.filter((f) => f.field !== field), { field, values: [val] }]);
    setPending(null);
    setText('');
  };

  return (
    <div role="group" aria-label={t('dashboard.filters')} className="flex flex-wrap items-center gap-2" data-testid="dashboard-filters">
      <span className="inline-flex items-center gap-1 text-[length:var(--wk-text-xs)] font-medium text-[var(--wk-muted-fg)]">
        <Filter className="h-3.5 w-3.5" aria-hidden="true" />
        {t('dashboard.filters')}
      </span>
      {active.map((f) => {
        const o = byName.get(f.field)!;
        const v = f.values[0] ?? '';
        return (
          <span
            key={f.field}
            className="inline-flex min-h-8 max-w-full items-center gap-1 rounded-full border border-[var(--wk-primary)] bg-[var(--wk-primary-soft)] pl-3 pr-1 text-[length:var(--wk-text-xs)] text-[var(--wk-fg)]"
          >
            <span className="text-[var(--wk-muted-fg)]">{o.label}:</span>
            <span className="truncate font-medium" title={o.valueLabels[v] ?? v}>{o.valueLabels[v] ?? v}</span>
            <button
              type="button"
              aria-label={t('dashboard.removeFilter', { field: o.label })}
              title={t('dashboard.removeFilter', { field: o.label })}
              onClick={() => onChange(value.filter((x) => x.field !== f.field))}
              className="grid h-6 w-6 shrink-0 place-items-center rounded-full hover:bg-[var(--wk-subtle)] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--wk-focus)]"
            >
              <X className="h-3 w-3" aria-hidden="true" />
            </button>
          </span>
        );
      })}
      {pendingOpt && (
        <span className="inline-flex min-w-0 max-w-full items-center gap-1">
          {pendingOpt.values ? (
            <Select
              autoFocus
              aria-label={t('dashboard.filterValue', { field: pendingOpt.label })}
              value=""
              onChange={(e) => apply(pendingOpt.name, e.target.value)}
              className="h-8 w-auto min-w-0 max-w-full text-[length:var(--wk-text-xs)]"
            >
              <option value="">{t('dashboard.filterValue', { field: pendingOpt.label })}</option>
              {pendingOpt.values.map((v) => (
                <option key={v} value={v}>
                  {pendingOpt.valueLabels[v] ?? v}
                </option>
              ))}
            </Select>
          ) : (
            <form
              className="inline-flex items-center gap-1"
              onSubmit={(e) => {
                e.preventDefault();
                apply(pendingOpt.name, text);
              }}
            >
              <Input
                autoFocus
                aria-label={t('dashboard.filterValue', { field: pendingOpt.label })}
                placeholder={t('dashboard.filterValue', { field: pendingOpt.label })}
                value={text}
                maxLength={200}
                onChange={(e) => setText(e.target.value)}
                className="h-8 w-44 min-w-0 text-[length:var(--wk-text-xs)]"
              />
              <Button type="submit" size="sm" className="h-7" disabled={!text.trim()}>
                {t('dashboard.applyFilter')}
              </Button>
            </form>
          )}
          <Button
            variant="ghost"
            size="icon"
            className="h-7 w-7"
            aria-label={t('dashboard.cancelFilter')}
            title={t('dashboard.cancelFilter')}
            onClick={() => {
              setPending(null);
              setText('');
            }}
          >
            <X className="h-3.5 w-3.5" aria-hidden="true" />
          </Button>
        </span>
      )}
      {free.length > 0 && !pendingOpt && (
        <Select
          aria-label={t('dashboard.addFilter')}
          value=""
          onChange={(e) => setPending(e.target.value || null)}
          className="h-8 w-auto min-w-0 max-w-full rounded-full border-dashed py-0 pl-3 pr-7 text-[length:var(--wk-text-xs)] text-[var(--wk-muted-fg)]"
        >
          <option value="">+ {t('dashboard.addFilter')}</option>
          {free.map((o) => (
            <option key={o.name} value={o.name}>
              {o.label}
            </option>
          ))}
        </Select>
      )}
      {active.length > 1 && (
        <Button variant="ghost" size="sm" className="h-7 text-[length:var(--wk-text-xs)]" onClick={() => onChange([])}>
          {t('dashboard.clearFilters')}
        </Button>
      )}
    </div>
  );
}
