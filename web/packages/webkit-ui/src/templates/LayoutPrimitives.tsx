import React from 'react';
import { cn } from '../lib/cn';

export function PageContainer({
  children,
  className,
}: {
  children: React.ReactNode;
  className?: string;
}) {
  return <div className={cn('mx-auto w-full max-w-[var(--wk-page-max-width)]', className)}>{children}</div>;
}

export interface PageHeaderProps {
  title: React.ReactNode;
  description?: React.ReactNode;
  actions?: React.ReactNode;
  headingLevel?: 1 | 2 | 3;
  className?: string;
}

export function PageHeader({
  title,
  description,
  actions,
  headingLevel = 1,
  className,
}: PageHeaderProps) {
  const Heading = `h${headingLevel}` as const;
  const headingClass =
    headingLevel === 1
      ? 'text-[length:var(--wk-text-2xl)] font-semibold leading-9 tracking-[-0.035em] text-[var(--wk-fg)]'
      : 'text-[length:var(--wk-text-md)] font-semibold leading-6 tracking-[-0.015em] text-[var(--wk-fg)]';

  return (
    <header
      className={cn(
        'flex flex-col gap-3 border-b border-[var(--wk-border)] pb-5 sm:flex-row sm:items-end sm:justify-between sm:gap-4',
        className,
      )}
    >
      <div className="min-w-0 space-y-1">
        <Heading className={headingClass}>{title}</Heading>
        {description && (
          <p className="max-w-[72ch] text-[length:var(--wk-text-sm)] leading-5 text-[var(--wk-muted-fg)]">{description}</p>
        )}
      </div>
      {actions && <div className="flex shrink-0 flex-wrap items-center gap-2 sm:ml-auto">{actions}</div>}
    </header>
  );
}
