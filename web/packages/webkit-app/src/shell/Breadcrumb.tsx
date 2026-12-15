import React from 'react';
import { ChevronRight } from 'lucide-react';

export interface BreadcrumbItem {
  label: string;
  to?: string;
  current?: boolean;
}

export function Breadcrumb({
  items,
  label,
  onNavigate,
}: {
  items: BreadcrumbItem[];
  label: string;
  onNavigate: (to: string) => void;
}) {
  if (items.length === 0) return null;

  return (
    <nav
      aria-label={label}
      className="mb-4 flex flex-wrap items-center gap-1 text-[length:var(--wk-text-xs)] text-[var(--wk-muted-fg)]"
    >
      {items.map((item, index) => (
        <React.Fragment key={`${item.label}:${index}`}>
          {index > 0 && <ChevronRight className="h-3 w-3 shrink-0" aria-hidden="true" />}
          {item.current || !item.to ? (
            <span aria-current={item.current ? 'page' : undefined} className="max-w-full truncate">
              {item.label}
            </span>
          ) : (
            <button
              type="button"
              onClick={() => onNavigate(item.to!)}
              className="truncate hover:text-[var(--wk-fg)] hover:underline"
            >
              {item.label}
            </button>
          )}
        </React.Fragment>
      ))}
    </nav>
  );
}
