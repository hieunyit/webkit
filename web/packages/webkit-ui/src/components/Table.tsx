import React from 'react';
import { cn } from '../lib/cn';

/** Bảng ngữ nghĩa theo mockup (.t): thead không tô nền, chữ 12px; bọc trong Card khi cần. */
export const Table = React.forwardRef<HTMLTableElement, React.TableHTMLAttributes<HTMLTableElement>>(
  ({ className, ...props }, ref) => (
    <div className="w-full overflow-x-auto">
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
  <thead {...props} className={cn('border-b border-[var(--wk-border)]', props.className)} />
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
      'border-b border-[var(--wk-border)] last:border-b-0 data-[state=selected]:bg-[var(--wk-primary-soft)]',
      className,
    )}
    {...props}
  />
);
export const TableHead = ({ className, ...props }: React.ThHTMLAttributes<HTMLTableCellElement>) => (
  <th
    className={cn(
      'px-3 py-2 text-left text-[length:var(--wk-text-xs)] font-medium text-[var(--wk-muted-fg)]',
      className,
    )}
    {...props}
  />
);
export const TableCell = ({ className, ...props }: React.TdHTMLAttributes<HTMLTableCellElement>) => (
  <td className={cn('px-3 py-3 align-middle text-[var(--wk-fg)]', className)} {...props} />
);
