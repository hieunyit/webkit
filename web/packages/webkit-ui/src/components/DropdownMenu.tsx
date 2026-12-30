import React from 'react';
import * as DropdownPrimitive from '@radix-ui/react-dropdown-menu';
import { cn } from '../lib/cn';

/** Menu không modal: không ẩn phần còn lại của trang khỏi cây trợ năng (tránh aria-hidden-focus). */
export function DropdownMenu(props: React.ComponentProps<typeof DropdownPrimitive.Root>) {
  return <DropdownPrimitive.Root modal={false} {...props} />;
}
export const DropdownMenuTrigger = DropdownPrimitive.Trigger;

export const DropdownMenuContent = React.forwardRef<
  React.ElementRef<typeof DropdownPrimitive.Content>,
  React.ComponentPropsWithoutRef<typeof DropdownPrimitive.Content>
>(({ className, sideOffset = 6, ...props }, ref) => (
  <DropdownPrimitive.Portal>
    <DropdownPrimitive.Content
      ref={ref}
      sideOffset={sideOffset}
      className={cn(
        'wk-anim-pop z-50 min-w-[200px] rounded-[var(--wk-r-2)] border border-[var(--wk-border)] bg-[var(--wk-surface)] p-1 text-[length:var(--wk-text-sm)] text-[var(--wk-fg)] [box-shadow:var(--wk-shadow-2)]',
        className,
      )}
      {...props}
    />
  </DropdownPrimitive.Portal>
));
DropdownMenuContent.displayName = 'DropdownMenuContent';

export const DropdownMenuItem = React.forwardRef<
  React.ElementRef<typeof DropdownPrimitive.Item>,
  React.ComponentPropsWithoutRef<typeof DropdownPrimitive.Item>
>(({ className, ...props }, ref) => (
  <DropdownPrimitive.Item
    ref={ref}
    className={cn(
      'flex h-8 cursor-pointer select-none items-center gap-2 rounded-[var(--wk-r-1)] px-2 outline-none data-[disabled]:pointer-events-none data-[disabled]:opacity-50 data-[highlighted]:bg-[var(--wk-subtle)]',
      className,
    )}
    {...props}
  />
));
DropdownMenuItem.displayName = 'DropdownMenuItem';

export const DropdownMenuCheckboxItem = React.forwardRef<
  React.ElementRef<typeof DropdownPrimitive.CheckboxItem>,
  React.ComponentPropsWithoutRef<typeof DropdownPrimitive.CheckboxItem>
>(({ className, children, ...props }, ref) => (
  <DropdownPrimitive.CheckboxItem
    ref={ref}
    className={cn(
      // `group`: Radix marks data-state on the item, not on the box drawn inside it.
      'group flex h-8 cursor-pointer select-none items-center gap-2 rounded-[var(--wk-r-1)] px-2 outline-none data-[highlighted]:bg-[var(--wk-subtle)]',
      className,
    )}
    {...props}
  >
    <span
      aria-hidden="true"
      className="flex h-4 w-4 items-center justify-center rounded-[var(--wk-r-1)] border border-[var(--wk-control-border)] group-data-[state=checked]:border-[var(--wk-primary)] group-data-[state=checked]:bg-[var(--wk-primary)]"
    >
      <DropdownPrimitive.ItemIndicator className="text-[10px] leading-none text-[var(--wk-primary-fg)]">
        ✓
      </DropdownPrimitive.ItemIndicator>
    </span>
    {children}
  </DropdownPrimitive.CheckboxItem>
));
DropdownMenuCheckboxItem.displayName = 'DropdownMenuCheckboxItem';

export const DropdownMenuLabel = React.forwardRef<
  React.ElementRef<typeof DropdownPrimitive.Label>,
  React.ComponentPropsWithoutRef<typeof DropdownPrimitive.Label>
>(({ className, ...props }, ref) => (
  <DropdownPrimitive.Label
    ref={ref}
    className={cn('px-2 py-1.5 text-[length:var(--wk-text-xs)] font-semibold text-[var(--wk-muted-fg)]', className)}
    {...props}
  />
));
DropdownMenuLabel.displayName = 'DropdownMenuLabel';

export const DropdownMenuSeparator = React.forwardRef<
  React.ElementRef<typeof DropdownPrimitive.Separator>,
  React.ComponentPropsWithoutRef<typeof DropdownPrimitive.Separator>
>(({ className, ...props }, ref) => (
  <DropdownPrimitive.Separator
    ref={ref}
    className={cn('-mx-1 my-1 h-px bg-[var(--wk-border)]', className)}
    {...props}
  />
));
DropdownMenuSeparator.displayName = 'DropdownMenuSeparator';
