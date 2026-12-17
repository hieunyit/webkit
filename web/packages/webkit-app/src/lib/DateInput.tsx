import React, { useEffect, useState } from 'react';
import { Input } from '@hieunyit/webkit-ui';

type DateInputProps = Omit<React.InputHTMLAttributes<HTMLInputElement>, 'type'> & {
  type?: 'date' | 'datetime-local';
  chooseDate: string;
};

/** Native date control with a stable localized empty prompt; its value remains ISO for forms and APIs. */
export const DateInput = React.forwardRef<HTMLInputElement, DateInputProps>(
  ({ type = 'date', chooseDate, value, defaultValue, onChange, className, ...props }, ref) => {
    const [empty, setEmpty] = useState(!value && !defaultValue);
    useEffect(() => {
      if (value !== undefined) setEmpty(!value);
    }, [value]);

    return (
      <span className="relative block w-full">
        <Input
          {...props}
          ref={ref}
          type={type}
          lang="en-CA"
          value={value}
          defaultValue={defaultValue}
          onChange={(event) => {
            setEmpty(!event.currentTarget.value);
            onChange?.(event);
          }}
          className={`${className ?? ''} ${empty ? 'text-transparent' : ''}`}
        />
        {empty && (
          <span aria-hidden="true" className="pointer-events-none absolute inset-y-0 left-3 flex items-center text-[length:var(--wk-text-sm)] text-[var(--wk-muted-fg)]">
            {chooseDate}
          </span>
        )}
      </span>
    );
  },
);
DateInput.displayName = 'DateInput';
