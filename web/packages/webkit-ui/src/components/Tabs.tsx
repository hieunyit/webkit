import React, { useState } from 'react';
import * as TabsPrimitive from '@radix-ui/react-tabs';
import { cn } from '../lib/cn';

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

  return (
    <TabsPrimitive.Root value={currentId} onValueChange={setCurrent} className={className}>
      {/* Không gãy dòng: hẹp (tablet) thì cuộn ngang. Vạch dưới vẽ bằng inset shadow để tab active (viền 2px) phủ lên
          mà không tràn khung cuộn. */}
      <TabsPrimitive.List className="flex gap-1 overflow-x-auto [box-shadow:inset_0_-1px_0_var(--wk-border)] [scrollbar-width:thin]">
        {tabs.map((tab) => (
          <TabsPrimitive.Trigger
            key={tab.id}
            value={tab.id}
            onClick={() => currentId !== tab.id && setCurrent(tab.id)}
            className={cn(
              'inline-flex shrink-0 items-center gap-2 whitespace-nowrap border-b-2 border-transparent px-3 py-2 text-[length:var(--wk-text-sm)] text-[var(--wk-muted-fg)] transition-colors hover:text-[var(--wk-fg)] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-[var(--wk-focus)]',
              'data-[state=active]:border-[var(--wk-primary)] data-[state=active]:font-semibold data-[state=active]:text-[var(--wk-fg)]',
            )}
          >
            <span>{tab.label}</span>
            {tab.badge !== undefined && (
              <span className="rounded-[var(--wk-r-1)] bg-[var(--wk-subtle)] px-1.5 tabular-nums text-[length:var(--wk-text-xs)] font-medium text-[var(--wk-muted-fg)]">
                {tab.badge}
              </span>
            )}
          </TabsPrimitive.Trigger>
        ))}
      </TabsPrimitive.List>
      {tabs.map((tab) => (
        <TabsPrimitive.Content key={tab.id} value={tab.id} className="wk-anim-fade pt-4 focus-visible:outline-none">
          {tab.content}
        </TabsPrimitive.Content>
      ))}
    </TabsPrimitive.Root>
  );
}
