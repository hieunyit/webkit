import { Server } from 'lucide-react';
import type { SearchResultRenderProps } from '@hieunyit/webkit-core';

// Lazy chunk (index.ts wraps it in its own Suspense): it stays out of the initial bundle.
export default function ResourceSearchItem({ item, onSelect }: SearchResultRenderProps) {
  return (
    <button
      type="button"
      onClick={onSelect}
      className="flex w-full items-center justify-between gap-2 px-2 py-2 text-left hover:bg-[var(--wk-muted)]"
    >
      <div className="flex items-center gap-2">
        <Server className="h-4 w-4 text-[var(--wk-muted-fg)]" />
        <div>
          <div className="text-[length:var(--wk-text-sm)] font-medium">{item.title}</div>
          {item.subtitle && (
            <div className="font-mono text-[length:var(--wk-text-xs)] text-[var(--wk-muted-fg)]">
              {item.subtitle}
            </div>
          )}
        </div>
      </div>
    </button>
  );
}
