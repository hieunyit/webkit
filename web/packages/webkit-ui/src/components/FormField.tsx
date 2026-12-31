import React, { useId } from 'react';
import { AlertTriangle } from 'lucide-react';
import { Label } from './primitives';

export interface FormFieldProps {
  label: string;
  labelRight?: React.ReactNode;
  inputSuffix?: React.ReactNode;
  error?: string;
  description?: string;
  required?: boolean;
  htmlFor?: string;
  children: React.ReactElement;
}

export function FormField({
  label,
  labelRight,
  inputSuffix,
  error,
  description,
  required,
  htmlFor,
  children,
}: FormFieldProps) {
  const autoId = useId();
  const fieldId = htmlFor ?? autoId;
  const errId = `${fieldId}-error`;
  const descId = `${fieldId}-desc`;

  const child = React.cloneElement(children, {
    id: fieldId,
    'aria-invalid': error ? true : undefined,
    'aria-describedby': error ? errId : description ? descId : undefined,
  });

  return (
    <div className="flex min-w-0 flex-col gap-2">
      <div className="flex items-center justify-between gap-2">
        <Label htmlFor={fieldId}>
          {label}
          {required && (
            <span aria-hidden="true" className="ml-0.5 text-[var(--wk-danger)]">
              *
            </span>
          )}
        </Label>
        {labelRight}
      </div>
      {inputSuffix ? (
        <div className="relative min-w-0">
          {child}
          <div className="absolute right-3 top-1/2 -translate-y-1/2 text-[var(--wk-muted-fg)]">{inputSuffix}</div>
        </div>
      ) : (
        child
      )}
      {description && !error && (
        <p id={descId} className="text-[length:var(--wk-text-xs)] leading-5 text-[var(--wk-muted-fg)]">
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
