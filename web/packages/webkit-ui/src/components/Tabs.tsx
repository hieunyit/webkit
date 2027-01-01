import React, { useLayoutEffect, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import * as TabsPrimitive from '@radix-ui/react-tabs';
import { cn } from '../lib/cn';
import { Select } from './primitives';

export interface TabItem {
  id: string;
  label: string;
  content: React.ReactNode;
  badge?: string | number;
}

/** Tabs gạch chân theo mockup, dựa trên Radix Tabs (mũi tên điều hướng, roving tabindex). */
export function Tabs({
  tabs,
  activeId,
  onChange,
  className,
}: {
  tabs: TabItem[];
  activeId?: string;
  onChange?: (id: string) => void;
  className?: string;
}) {
  const [internalId, setInternalId] = useState(tabs[0]?.id ?? '');
  const requested = activeId ?? internalId;
  const currentId = tabs.some((t) => t.id === requested) ? requested : (tabs[0]?.id ?? '');
  const setCurrent = (id: string) => {
    setInternalId(id);
    onChange?.(id);
  };

  const { t } = useTranslation('core');
  const listRef = useRef<HTMLDivElement>(null);
  const [overflow, setOverflow] = useState(false);

  useLayoutEffect(() => {
    const list = listRef.current;
    if (!list) return;
    const measure = () => {
      setOverflow(list.scrollWidth > list.clientWidth);
    };
    measure();
    if (typeof ResizeObserver === 'undefined') return;
    const observer = new ResizeObserver(measure);
    observer.observe(list);
    for (const tab of Array.from(list.children)) observer.observe(tab);
    return () => observer.disconnect();
  }, [currentId, tabs.length, overflow]);

  return (
    <TabsPrimitive.Root value={currentId} onValueChange={setCurrent} className={cn('min-w-0', className)}>
      <div className="relative">
        {/* Keep measuring the full row while the select is visible so it switches back when there is room. */}
        <TabsPrimitive.List
          ref={listRef}
          aria-hidden={overflow || undefined}
          className={cn(
            'flex min-w-0 gap-1 overflow-hidden rounded-[var(--wk-r-3)] border border-[var(--wk-border)] bg-[var(--wk-surface)] p-1 [box-shadow:var(--wk-shadow-1)]',
            overflow && 'invisible absolute inset-x-0 top-0',
          )}
        >
          {tabs.map((tab) => (
            <TabsPrimitive.Trigger
              key={tab.id}
              value={tab.id}
              onClick={() => currentId !== tab.id && setCurrent(tab.id)}
              className={cn(
                'inline-flex shrink-0 items-center gap-2 whitespace-nowrap rounded-[var(--wk-r-2)] px-3 py-2.5 font-medium hover:bg-[var(--wk-subtle)] text-[length:var(--wk-text-sm)] text-[var(--wk-muted-fg)] transition-colors hover:text-[var(--wk-fg)] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-[var(--wk-focus)]',
                'data-[state=active]:bg-[var(--wk-primary-soft)] data-[state=active]:font-semibold data-[state=active]:text-[var(--wk-primary)]',
              )}
            >
              <span>{tab.label}</span>
              {tab.badge !== undefined && (
                <span className="rounded-full bg-[var(--wk-subtle)] px-2 text-[length:var(--wk-text-xs)] font-medium text-[var(--wk-muted-fg)]">
                  {tab.badge}
                </span>
              )}
            </TabsPrimitive.Trigger>
          ))}
        </TabsPrimitive.List>
        {overflow && (
          <Select aria-label={t('app.selectSection')} className="min-h-11" value={currentId} onChange={(e) => setCurrent(e.target.value)}>
            {tabs.map((tab) => (
              <option key={tab.id} value={tab.id}>
                {tab.label}{tab.badge === undefined ? '' : ` (${tab.badge})`}
              </option>
            ))}
          </Select>
        )}
      </div>
      {tabs.map((tab) => (
        <TabsPrimitive.Content key={tab.id} value={tab.id} className="pt-4 motion-safe:data-[state=active]:animate-[wk-fade-in_140ms_ease-out] focus-visible:outline-none">
          {tab.content}
        </TabsPrimitive.Content>
      ))}
    </TabsPrimitive.Root>
  );
}
