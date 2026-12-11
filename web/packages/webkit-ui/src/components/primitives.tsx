import React, { useEffect, useId, useState } from 'react';
import { cva, type VariantProps } from 'class-variance-authority';
import {
  AlertTriangle,
  Check,
  Copy,
  ExternalLink,
  Info,
  Lock,
} from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { formatDateTime, formatRelativeTime, useUserTimeZone } from '@hieuny/webkit-core';
import { cn } from '../lib/cn';
import { Dialog } from './Dialog';

const buttonVariants = cva(
  'inline-flex items-center justify-center gap-2 whitespace-nowrap font-medium transition-colors focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--wk-focus)] disabled:pointer-events-none disabled:opacity-55',
  {
    variants: {
      variant: {
        primary:
          'border border-[var(--wk-primary)] bg-[var(--wk-primary)] text-[var(--wk-primary-fg)] font-semibold [box-shadow:var(--wk-shadow-1)] hover:opacity-90',
        secondary:
          'border border-[var(--wk-border)] bg-[var(--wk-surface)] text-[var(--wk-fg)] hover:bg-[var(--wk-subtle)]',
        outline:
          'border border-[var(--wk-border)] bg-[var(--wk-surface)] text-[var(--wk-fg)] hover:bg-[var(--wk-subtle)]',
        ghost:
          'border border-transparent bg-transparent text-[var(--wk-fg)] hover:bg-[var(--wk-subtle)]',
        danger:
          'border border-[var(--wk-border)] bg-[var(--wk-surface)] text-[var(--wk-danger)] hover:bg-[var(--wk-danger-soft)]',
      },
      size: {
        sm: 'h-7 rounded-[var(--wk-r-1)] px-2 text-[length:var(--wk-text-xs)]',
        md: 'h-[var(--wk-control-h)] rounded-[var(--wk-r-2)] px-3 text-[length:var(--wk-text-sm)]',
        lg: 'h-10 rounded-[var(--wk-r-2)] px-4 text-[length:var(--wk-text-sm)]',
        icon: 'h-[var(--wk-control-h)] w-[var(--wk-control-h)] rounded-[var(--wk-r-2)] p-0',
      },
    },
    defaultVariants: {
      variant: 'primary',
      size: 'md',
    },
  },
);

export interface ButtonProps
  extends React.ButtonHTMLAttributes<HTMLButtonElement>,
    VariantProps<typeof buttonVariants> {
  disabledReason?: string;
  showDisabledReasonInline?: boolean;
}

export const Button = React.forwardRef<HTMLButtonElement, ButtonProps>(
  (
    {
      className,
      variant,
      size,
      disabled,
      disabledReason,
      showDisabledReasonInline = false,
      title,
      ...props
    },
    ref,
  ) => {
    const reasonId = useId();
    const isDisabled = Boolean(disabled || disabledReason);
    const button = (
      <button
        ref={ref}
        type={props.type ?? 'button'}
        disabled={isDisabled}
        aria-disabled={isDisabled || undefined}
        aria-describedby={disabledReason && showDisabledReasonInline ? reasonId : props['aria-describedby']}
        title={disabledReason ?? title}
        className={cn(buttonVariants({ variant, size }), className)}
        {...props}
      />
    );
    if (disabledReason) {
      return (
        <span
          className="inline-flex items-center gap-2"
          title={disabledReason}
          data-disabled-reason={disabledReason}
        >
          {button}
          {showDisabledReasonInline && (
            <span
              id={reasonId}
              className="inline-flex items-center gap-1 text-[length:var(--wk-text-xs)] text-[var(--wk-muted-fg)]"
            >
              <Lock className="h-3 w-3 shrink-0" aria-hidden="true" />
              <span>{disabledReason}</span>
            </span>
          )}
        </span>
      );
    }
    return button;
  },
);
Button.displayName = 'Button';

export const Input = React.forwardRef<
  HTMLInputElement,
  React.InputHTMLAttributes<HTMLInputElement>
>(({ className, ...props }, ref) => (
  <input
    ref={ref}
    className={cn(
      'flex h-[var(--wk-control-h)] w-full rounded-[var(--wk-r-2)] border border-[var(--wk-border)] bg-[var(--wk-surface)] px-3 py-1.5 text-[length:var(--wk-text-sm)] text-[var(--wk-fg)] placeholder:text-[var(--wk-muted-fg)] transition-shadow focus-visible:border-[var(--wk-primary)] focus-visible:shadow-[0_0_0_3px_var(--wk-primary-soft)] focus-visible:outline-none aria-[invalid=true]:border-[var(--wk-danger)] aria-[invalid=true]:shadow-[0_0_0_3px_var(--wk-danger-soft)] read-only:bg-[var(--wk-subtle)] read-only:text-[var(--wk-muted-fg)] disabled:cursor-not-allowed disabled:bg-[var(--wk-subtle)] disabled:text-[var(--wk-muted-fg)]',
      className,
    )}
    {...props}
  />
));
Input.displayName = 'Input';

export const Textarea = React.forwardRef<
  HTMLTextAreaElement,
  React.TextareaHTMLAttributes<HTMLTextAreaElement>
>(({ className, ...props }, ref) => (
  <textarea
    ref={ref}
    className={cn(
      'flex min-h-[84px] w-full rounded-[var(--wk-r-2)] border border-[var(--wk-border)] bg-[var(--wk-surface)] px-3 py-2 text-[length:var(--wk-text-sm)] text-[var(--wk-fg)] placeholder:text-[var(--wk-muted-fg)] transition-shadow focus-visible:border-[var(--wk-primary)] focus-visible:shadow-[0_0_0_3px_var(--wk-primary-soft)] focus-visible:outline-none aria-[invalid=true]:border-[var(--wk-danger)] aria-[invalid=true]:shadow-[0_0_0_3px_var(--wk-danger-soft)] disabled:cursor-not-allowed disabled:bg-[var(--wk-subtle)] disabled:text-[var(--wk-muted-fg)]',
      className,
    )}
    {...props}
  />
));
Textarea.displayName = 'Textarea';

export const Select = React.forwardRef<
  HTMLSelectElement,
  React.SelectHTMLAttributes<HTMLSelectElement>
>(({ className, ...props }, ref) => (
  <select
    ref={ref}
    className={cn(
      'flex h-[var(--wk-control-h)] w-full rounded-[var(--wk-r-2)] border border-[var(--wk-border)] bg-[var(--wk-surface)] px-3 py-1 text-[length:var(--wk-text-sm)] text-[var(--wk-fg)] transition-shadow focus-visible:border-[var(--wk-primary)] focus-visible:shadow-[0_0_0_3px_var(--wk-primary-soft)] focus-visible:outline-none aria-[invalid=true]:border-[var(--wk-danger)] aria-[invalid=true]:shadow-[0_0_0_3px_var(--wk-danger-soft)] disabled:cursor-not-allowed disabled:bg-[var(--wk-subtle)] disabled:text-[var(--wk-muted-fg)]',
      className,
    )}
    {...props}
  />
));
Select.displayName = 'Select';

export const Label = React.forwardRef<
  HTMLLabelElement,
  React.LabelHTMLAttributes<HTMLLabelElement>
>(({ className, ...props }, ref) => (
  <label
    ref={ref}
    className={cn('text-[length:var(--wk-text-sm)] font-medium text-[var(--wk-fg)]', className)}
    {...props}
  />
));
Label.displayName = 'Label';

export type CheckboxProps = Omit<React.InputHTMLAttributes<HTMLInputElement>, 'type'>;

export const Checkbox = React.forwardRef<HTMLInputElement, CheckboxProps>(
  ({ className, ...props }, ref) => (
    <input
      ref={ref}
      type="checkbox"
      className={cn(
        'h-4 w-4 rounded-[var(--wk-r-1)] border border-[var(--wk-border)] accent-[var(--wk-primary)]',
        className,
      )}
      {...props}
    />
  ),
);
Checkbox.displayName = 'Checkbox';

export interface SwitchProps {
  checked: boolean;
  onCheckedChange: (checked: boolean) => void;
  disabled?: boolean;
  id?: string;
  'aria-label'?: string;
}

export function Switch({ checked, onCheckedChange, disabled, id, 'aria-label': ariaLabel }: SwitchProps) {
  return (
    <button
      id={id}
      type="button"
      role="switch"
      aria-checked={checked}
      aria-label={ariaLabel}
      disabled={disabled}
      onClick={() => !disabled && onCheckedChange(!checked)}
      className={cn(
        'relative inline-flex h-6 w-11 shrink-0 cursor-pointer items-center rounded-full border border-transparent transition-colors disabled:cursor-not-allowed disabled:opacity-55',
        checked ? 'bg-[var(--wk-primary)]' : 'bg-[var(--wk-border)]',
      )}
    >
      <span
        className={cn(
          'pointer-events-none block h-5 w-5 rounded-full bg-[var(--wk-surface)] [box-shadow:var(--wk-shadow-1)] transition-transform',
          checked ? 'translate-x-5' : 'translate-x-0.5',
        )}
      />
    </button>
  );
}

const badgeVariants = cva(
  'inline-flex h-[22px] items-center gap-1.5 whitespace-nowrap rounded-[11px] px-2 text-[length:var(--wk-text-xs)] font-semibold',
  {
    variants: {
      variant: {
        default: 'bg-[var(--wk-subtle)] text-[var(--wk-muted-fg)]',
        primary: 'bg-[var(--wk-primary-soft)] text-[var(--wk-primary)]',
        success: 'bg-[var(--wk-success-soft)] text-[var(--wk-success)]',
        warning: 'bg-[var(--wk-warning-soft)] text-[var(--wk-warning)]',
        danger: 'bg-[var(--wk-danger-soft)] text-[var(--wk-danger)]',
      },
    },
    defaultVariants: {
      variant: 'default',
    },
  },
);

export interface BadgeProps
  extends React.HTMLAttributes<HTMLSpanElement>,
    VariantProps<typeof badgeVariants> {
  dot?: boolean;
}

export function Badge({ className, variant, dot = false, children, ...props }: BadgeProps) {
  return (
    <span className={cn(badgeVariants({ variant }), className)} {...props}>
      {dot && <span className="h-2 w-2 shrink-0 rounded-full bg-current" aria-hidden="true" />}
      {children}
    </span>
  );
}

export type StatusDotTone = 'success' | 'primary' | 'warning' | 'danger' | 'muted';

export function StatusDot({
  tone = 'muted',
  children,
  className,
}: {
  tone?: StatusDotTone;
  children: React.ReactNode;
  className?: string;
}) {
  const dotColor: Record<StatusDotTone, string> = {
    success: 'bg-[var(--wk-success)]',
    primary: 'bg-[var(--wk-primary)]',
    warning: 'bg-[var(--wk-warning)]',
    danger: 'bg-[var(--wk-danger)]',
    muted: 'bg-[var(--wk-muted-fg)]',
  };
  return (
    <span className={cn('inline-flex items-center gap-2 text-[length:var(--wk-text-sm)] text-[var(--wk-fg)]', className)}>
      <span className={cn('h-2 w-2 shrink-0 rounded-full', dotColor[tone])} aria-hidden="true" />
      <span>{children}</span>
    </span>
  );
}

export type TierEnvironment = 'dev' | 'staging' | 'prod';

export function EnvBadge({ env, className }: { env: TierEnvironment | string; className?: string }) {
  const normalized = env.toLowerCase();
  const tier: TierEnvironment =
    normalized === 'prod' || normalized === 'production'
      ? 'prod'
      : normalized === 'staging' || normalized === 'stg'
        ? 'staging'
        : 'dev';

  const known = ['dev', 'development', 'local', 'prod', 'production', 'staging', 'stg'].includes(normalized);
  const label = !known && normalized ? env.toUpperCase() : tier === 'prod' ? 'PROD' : tier === 'staging' ? 'STAGING' : 'DEV';
  const colorVar =
    tier === 'prod'
      ? 'var(--wk-env-prod)'
      : tier === 'staging'
        ? 'var(--wk-env-staging)'
        : 'var(--wk-env-dev)';

  return (
    <span
      data-env-tier={tier}
      style={{ color: colorVar, borderColor: colorVar }}
      className={cn(
        'inline-flex items-center rounded-[var(--wk-r-1)] border px-1 text-[length:var(--wk-text-xs)] font-semibold leading-4 tracking-[0.04em]',
        className,
      )}
    >
      {label}
    </span>
  );
}

export function Card({ className, ...props }: React.HTMLAttributes<HTMLDivElement>) {
  return (
    <div
      className={cn(
        'rounded-[var(--wk-r-3)] border border-[var(--wk-border)] bg-[var(--wk-surface)] [box-shadow:var(--wk-shadow-1)]',
        className,
      )}
      {...props}
    />
  );
}

export function CardHeader({
  className,
  bordered = false,
  ...props
}: React.HTMLAttributes<HTMLDivElement> & { bordered?: boolean }) {
  return (
    <div
      className={cn(
        'flex flex-col gap-1 px-5 py-4',
        bordered && 'border-b border-[var(--wk-border)]',
        className,
      )}
      {...props}
    />
  );
}

export function CardTitle({ className, ...props }: React.HTMLAttributes<HTMLHeadingElement>) {
  return (
    <h2
      className={cn('text-[length:var(--wk-text-base)] font-semibold leading-6 text-[var(--wk-fg)]', className)}
      {...props}
    />
  );
}

export function CardDescription({ className, ...props }: React.HTMLAttributes<HTMLParagraphElement>) {
  return <p className={cn('text-[length:var(--wk-text-sm)] text-[var(--wk-muted-fg)]', className)} {...props} />;
}

export function CardContent({ className, ...props }: React.HTMLAttributes<HTMLDivElement>) {
  return <div className={cn('px-5 py-4', className)} {...props} />;
}

export function CardFooter({ className, ...props }: React.HTMLAttributes<HTMLDivElement>) {
  return (
    <div
      className={cn('flex items-center justify-end gap-2 border-t border-[var(--wk-border)] px-5 py-4', className)}
      {...props}
    />
  );
}

export function Alert({
  variant = 'default',
  className,
  children,
  ...props
}: React.HTMLAttributes<HTMLDivElement> & {
  variant?: 'default' | 'info' | 'danger' | 'warning' | 'success';
}) {
  const styles: Record<string, string> = {
    default: 'bg-[var(--wk-subtle)] text-[var(--wk-fg)]',
    info: 'bg-[var(--wk-primary-soft)] text-[var(--wk-fg)]',
    danger: 'bg-[var(--wk-danger-soft)] text-[var(--wk-fg)]',
    warning: 'bg-[var(--wk-warning-soft)] text-[var(--wk-fg)]',
    success: 'bg-[var(--wk-success-soft)] text-[var(--wk-fg)]',
  };
  const iconColor: Record<string, string> = {
    default: 'text-[var(--wk-muted-fg)]',
    info: 'text-[var(--wk-primary)]',
    danger: 'text-[var(--wk-danger)]',
    warning: 'text-[var(--wk-warning)]',
    success: 'text-[var(--wk-success)]',
  };
  const Icon = variant === 'danger' || variant === 'warning' ? AlertTriangle : Info;
  return (
    <div
      role="alert"
      className={cn(
        'flex items-start gap-3 rounded-[var(--wk-r-2)] px-4 py-3 text-[length:var(--wk-text-sm)]',
        styles[variant],
        className,
      )}
      {...props}
    >
      <Icon className={cn('mt-0.5 h-4 w-4 shrink-0', iconColor[variant])} aria-hidden="true" />
      <div className="min-w-0 flex-1">{children}</div>
    </div>
  );
}

export function Skeleton({ className, ...props }: React.HTMLAttributes<HTMLDivElement>) {
  return (
    <div
      aria-hidden="true"
      className={cn('animate-pulse rounded-[var(--wk-r-1)] bg-[var(--wk-sk)]', className)}
      {...props}
    />
  );
}

export function Separator({ className }: { className?: string }) {
  return <hr className={cn('border-0 border-t border-[var(--wk-border)]', className)} />;
}

export function CopyableValue({
  value,
  className,
}: {
  value: string;
  className?: string;
}) {
  const { t } = useTranslation('core');
  const [copied, setCopied] = useState(false);

  const handleCopy = async () => {
    try {
      await navigator.clipboard?.writeText(value);
      setCopied(true);
      setTimeout(() => setCopied(false), 1500);
    } catch {
      // Clipboard API unavailable in non-secure context
    }
  };

  return (
    <span
      className={cn(
        'inline-flex items-center gap-1 font-mono text-[length:var(--wk-text-xs)] text-[var(--wk-muted-fg)]',
        className,
      )}
    >
      <span>{value}</span>
      <button
        type="button"
        onClick={handleCopy}
        aria-label={copied ? t('app.copied') : `${t('app.copy')} ${value}`}
        title={copied ? t('app.copied') : t('app.copy')}
        className="inline-flex h-6 w-6 items-center justify-center rounded-[var(--wk-r-1)] text-[var(--wk-muted-fg)] hover:bg-[var(--wk-subtle)] hover:text-[var(--wk-fg)]"
      >
        {copied ? <Check className="h-3.5 w-3.5 text-[var(--wk-success)]" /> : <Copy className="h-3.5 w-3.5" />}
      </button>
    </span>
  );
}

export function RelativeTime({
  value,
  timeZone,
  locale,
  className,
}: {
  value?: string | Date | null;
  timeZone?: string;
  locale?: string;
  className?: string;
}) {
  const { i18n } = useTranslation();
  const userTz = useUserTimeZone();
  if (!value) return <span className={cn('text-[var(--wk-muted-fg)]', className)}>—</span>;
  const lang = locale ?? i18n.language ?? 'vi';
  const full = formatDateTime(value, { locale: lang, timeZone: timeZone ?? userTz });
  const rel = formatRelativeTime(value, { locale: lang });
  return (
    <time
      dateTime={typeof value === 'string' ? value : value.toISOString()}
      title={full}
      className={cn('text-[var(--wk-muted-fg)]', className)}
    >
      {rel}
    </time>
  );
}

export function isSafeHttpUrl(url: string): boolean {
  try {
    const parsed = new URL(url);
    return parsed.protocol === 'http:' || parsed.protocol === 'https:';
  } catch {
    return false;
  }
}

export function SafeExternalLink({
  href,
  children,
  className,
}: {
  href: string;
  children: React.ReactNode;
  className?: string;
}) {
  if (!isSafeHttpUrl(href)) {
    return <span className={className}>{children}</span>;
  }
  return (
    <a
      href={href}
      target="_blank"
      rel="noopener noreferrer"
      className={cn(
        'inline-flex items-center gap-1 text-[var(--wk-primary)] underline-offset-2 hover:underline',
        className,
      )}
    >
      {children}
      <ExternalLink className="h-3.5 w-3.5" aria-hidden="true" />
    </a>
  );
}

export interface ConfirmDialogProps {
  open: boolean;
  onClose: () => void;
  onConfirm: () => void | Promise<void>;
  title: string;
  description?: string;
  affectedCount?: number;
  affectedSummary?: string;
  requireConfirmText?: string;
  confirmLabel?: string;
  danger?: boolean;
  loading?: boolean;
}

export function ConfirmDialog({
  open,
  onClose,
  onConfirm,
  title,
  description,
  affectedCount,
  affectedSummary,
  requireConfirmText,
  confirmLabel,
  danger = true,
  loading = false,
}: ConfirmDialogProps) {
  const { t } = useTranslation('core');
  const [typed, setTyped] = useState('');

  useEffect(() => {
    if (!open) setTyped('');
  }, [open]);

  const canSubmit = !loading && (!requireConfirmText || typed === requireConfirmText);

  return (
    <Dialog
      open={open}
      onClose={onClose}
      title={title}
      description={description}
      maxWidthClass="max-w-lg"
      footer={
        <>
          <Button variant="outline" onClick={onClose} disabled={loading}>
            {t('app.cancel')}
          </Button>
          <Button
            variant={danger ? 'danger' : 'primary'}
            disabled={!canSubmit}
            onClick={() => void onConfirm()}
          >
            {confirmLabel ?? t('app.confirm')}
          </Button>
        </>
      }
    >
      <div className="space-y-3">
        {affectedCount !== undefined && (
          <Alert variant={danger ? 'danger' : 'warning'}>
            {t('app.affectedCount', { count: affectedCount })}
            {affectedSummary ? `: ${affectedSummary}` : ''}
          </Alert>
        )}
        {affectedCount === undefined && affectedSummary && (
          <Alert variant={danger ? 'danger' : 'warning'}>{affectedSummary}</Alert>
        )}
        {requireConfirmText && (
          <div className="space-y-1.5">
            <Label htmlFor="wk-confirm-text">
              {t('app.typeToConfirm', { value: requireConfirmText })}
            </Label>
            <Input
              id="wk-confirm-text"
              value={typed}
              onChange={(e) => setTyped(e.target.value)}
              placeholder={requireConfirmText}
              autoComplete="off"
            />
          </div>
        )}
      </div>
    </Dialog>
  );
}
