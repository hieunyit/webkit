import React from 'react';
import { cn } from '../lib/cn';

/** Bảng ngữ nghĩa theo mockup (.t): thead nền subtle, chữ 12px; bọc trong Card khi cần. */
export const Table = React.forwardRef<HTMLTableElement, React.TableHTMLAttributes<HTMLTableElement>>(
  ({ className, ...props }, ref) => (
    <div className="relative w-full overflow-x-auto rounded-[var(--wk-r-2)]">
      <table
        ref={ref}
        className={cn('w-full border-collapse text-left text-[length:var(--wk-text-sm)]', className)}
        {...props}
      />
    </div>
  ),
);
Table.displayName = 'Table';

export const TableHeader = (props: React.HTMLAttributes<HTMLTableSectionElement>) => (
  <thead {...props} className={cn('bg-[var(--wk-subtle)]', props.className)} />
);
export const TableBody = (props: React.HTMLAttributes<HTMLTableSectionElement>) => <tbody {...props} />;
export const TableRow = ({
  className,
  selected,
  ...props
}: React.HTMLAttributes<HTMLTableRowElement> & { selected?: boolean }) => (
  <tr
    data-state={selected ? 'selected' : undefined}
    className={cn(
      'border-b border-[var(--wk-border)] last:border-b-0 transition-colors hover:bg-[var(--wk-subtle)] data-[state=selected]:bg-[var(--wk-primary-soft)]',
      className,
    )}
    {...props}
  />
);
export const TableHead = ({ className, ...props }: React.ThHTMLAttributes<HTMLTableCellElement>) => (
  <th
    className={cn(
      'px-4 py-3 text-left text-[length:var(--wk-text-xs)] font-semibold tracking-[0.015em] text-[var(--wk-muted-fg)]',
      className,
    )}
    {...props}
  />
);
export const TableCell = ({ className, ...props }: React.TdHTMLAttributes<HTMLTableCellElement>) => (
  <td className={cn('px-4 py-3.5 align-middle text-[var(--wk-fg)]', className)} {...props} />
);
