import React, { useEffect, useId, useRef } from 'react';
import { AlertTriangle } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { cn } from '../lib/cn';
import { Label } from './primitives';

export interface OtpFieldProps {
  label: string;
  value: string;
  onChange: (value: string) => void;
  length?: number;
  /** true: chỉ nhận chữ số (mặc định). */
  numeric?: boolean;
  description?: string;
  error?: string;
  autoFocus?: boolean;
  disabled?: boolean;
}

/**
 * Ô nhập mã một lần: N ô rời, tự chuyển ô, dán cả mã, Backspace lùi ô.
 * A11y: một label cho cả nhóm (role=group), từng ô có aria-label "Chữ số i/N".
 */
export function OtpField({
  label,
  value,
  onChange,
  length = 6,
  numeric = true,
  description,
  error,
  autoFocus,
  disabled,
}: OtpFieldProps) {
  const { t } = useTranslation('core');
  const uid = useId();
  const labelId = `${uid}-label`;
  const descId = `${uid}-desc`;
  const errId = `${uid}-err`;
  const refs = useRef<Array<HTMLInputElement | null>>([]);
  const chars = Array.from({ length }, (_, i) => value[i] ?? '');

  useEffect(() => {
    if (autoFocus) refs.current[0]?.focus();
  }, [autoFocus]);

  const clean = (s: string) => (numeric ? s.replace(/\D/g, '') : s.replace(/\s/g, ''));
  const focusAt = (i: number) => {
    const el = refs.current[Math.max(0, Math.min(length - 1, i))];
    el?.focus();
    el?.select();
  };
  const setAt = (i: number, ch: string) => {
    const next = chars.slice();
    next[i] = ch;
    onChange(next.join('').slice(0, length));
  };

  const onInput = (i: number, raw: string) => {
    const s = clean(raw);
    if (!s) {
      setAt(i, '');
      return;
    }
    if (s.length === 1) {
      // Thay ký tự tại ô i
      const next = chars.slice();
      next[i] = s;
      onChange(next.join(''));
      focusAt(i + 1);
      return;
    }
    // Nhiều ký tự (gõ đè vào ô đã có / autofill): trải từ ô i
    const next = chars.slice();
    const take = s.slice(0, length - i);
    for (let k = 0; k < take.length; k++) next[i + k] = take[k]!;
    onChange(next.join(''));
    focusAt(i + take.length);
  };

  const onPaste = (e: React.ClipboardEvent<HTMLInputElement>) => {
    const s = clean(e.clipboardData.getData('text')).slice(0, length);
    if (!s) return;
    e.preventDefault();
    onChange(s);
    focusAt(s.length >= length ? length - 1 : s.length);
  };

  const onKeyDown = (i: number, e: React.KeyboardEvent<HTMLInputElement>) => {
    if (e.key === 'Backspace') {
      if (chars[i]) {
        e.preventDefault();
        setAt(i, '');
      } else if (i > 0) {
        e.preventDefault();
        const next = chars.slice();
        next[i - 1] = '';
        onChange(next.join(''));
        focusAt(i - 1);
      }
    } else if (e.key === 'ArrowLeft') {
      e.preventDefault();
      focusAt(i - 1);
    } else if (e.key === 'ArrowRight') {
      e.preventDefault();
      focusAt(i + 1);
    }
  };

  return (
    <div className="flex flex-col gap-1.5">
      <Label id={labelId}>{label}</Label>
      <div
        role="group"
        aria-labelledby={labelId}
        aria-describedby={error ? errId : description ? descId : undefined}
        className="flex items-center gap-3"
      >
        {chars.map((ch, i) => (
          <React.Fragment key={i}>
            <input
              ref={(el) => {
                refs.current[i] = el;
              }}
              value={ch}
              disabled={disabled}
              inputMode={numeric ? 'numeric' : 'text'}
              pattern={numeric ? '[0-9]*' : undefined}
              autoComplete={i === 0 ? 'one-time-code' : 'off'}
              aria-label={t('auth.otpDigit', { n: i + 1, total: length })}
              aria-invalid={error ? true : undefined}
              onChange={(e) => onInput(i, e.target.value)}
              onKeyDown={(e) => onKeyDown(i, e)}
              onPaste={onPaste}
              onFocus={(e) => e.currentTarget.select()}
              className={cn(
                'h-[54px] min-w-0 flex-1 rounded-[var(--wk-r-2)] border border-[var(--wk-control-border)] bg-[var(--wk-surface)] p-0 text-center text-[length:var(--wk-text-xl)] font-medium tabular-nums text-[var(--wk-fg)] transition-shadow focus-visible:border-[var(--wk-primary)] focus-visible:shadow-[0_0_0_3px_var(--wk-primary-soft)] focus-visible:outline-none aria-[invalid=true]:border-[var(--wk-danger)] aria-[invalid=true]:shadow-[0_0_0_3px_var(--wk-danger-soft)] disabled:cursor-not-allowed disabled:bg-[var(--wk-subtle)]',
              )}
            />
          </React.Fragment>
        ))}
      </div>
      {description && !error && (
        <p id={descId} className="text-[length:var(--wk-text-xs)] leading-4 text-[var(--wk-muted-fg)]">
          {description}
        </p>
      )}
      {error && (
        <p
          id={errId}
          role="alert"
          className="flex items-center gap-1.5 text-[length:var(--wk-text-xs)] font-medium leading-4 text-[var(--wk-danger)]"
        >
          <AlertTriangle className="h-3.5 w-3.5 shrink-0" aria-hidden="true" />
          <span>{error}</span>
        </p>
      )}
    </div>
  );
}
