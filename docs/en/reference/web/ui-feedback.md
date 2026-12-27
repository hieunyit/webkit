# webkit-ui: feedback, overlays and tokens

Source: [components](../../../../web/packages/webkit-ui/src/index.ts). Stories: [Dialog](../../../../web/packages/webkit-ui/src/stories/Dialog.stories.tsx), [Toast](../../../../web/packages/webkit-ui/src/stories/Toast.stories.tsx), [Tabs](../../../../web/packages/webkit-ui/src/stories/Tabs.stories.tsx), [DropdownMenu](../../../../web/packages/webkit-ui/src/stories/DropdownMenu.stories.tsx), [Tooltip](../../../../web/packages/webkit-ui/src/stories/Tooltip.stories.tsx).

## Dialogs

`Dialog` (`DialogProps`): `open`, `onClose`, `title`, `children`, `description?`, `footer?`, `size?` (`DialogSize`: `sm`\|`md`, the default\|`lg`\|`xl`\|`full`), `maxWidthClass?`, `onSubmit?` (wraps the body and footer in a `<form>`).

`ConfirmDialog` (`ConfirmDialogProps`) is for dangerous operations: `open`, `onClose`, `onConfirm`, `title`, `description?`, `affectedCount?`, `affectedSummary?`, `requireConfirmText?` (the user must type it exactly), `confirmLabel?`, `cancelLabel?`, `danger?` (`true`), `loading?`, `error?`.

```tsx
import { useState } from 'react';
import { Button, ConfirmDialog, Dialog } from '@hieunyit/webkit-ui';

export function DeleteNote({ onDelete }: { onDelete: () => Promise<void> }) {
  const [open, setOpen] = useState(false);
  const [info, setInfo] = useState(false);
  return (
    <>
      <Button variant="danger" onClick={() => setOpen(true)}>Delete</Button>
      <ConfirmDialog
        open={open}
        onClose={() => setOpen(false)}
        onConfirm={async () => {
          await onDelete();
          setOpen(false);
        }}
        title="Delete this note?"
        requireConfirmText="DELETE"
      />
      <Dialog open={info} onClose={() => setInfo(false)} title="Information" footer={<Button onClick={() => setInfo(false)}>Close</Button>}>
        <p>Content</p>
      </Dialog>
    </>
  );
}
```

## Toast

`ToastProvider` must wrap the app (`createApp` does this). `useToast().toast({title, description?, tone?, duration?})`: `tone` (`ToastTone`) is `default`\|`success`\|`danger`\|`warning`, `duration` is 5000ms. Without the provider the call does nothing. Types: `ToastInput`, `ToastEntry`.

In an app built with `createApp`, a React Query mutation error shows a toast by itself, unless the mutation has `onError` or `meta: { silent: true }`.

```tsx
import { Button, useToast } from '@hieunyit/webkit-ui';

export function SaveButton({ save }: { save: () => Promise<void> }) {
  const { toast } = useToast();
  return (
    <Button
      onClick={async () => {
        await save();
        toast({ title: 'Saved', tone: 'success' });
      }}
    >
      Save
    </Button>
  );
}
```

## Tabs, menus, tooltips

- `Tabs`: `tabs` (`TabItem`: `id`, `label`, `content`, `badge?`), `activeId?`, `onChange?`, `className?`.
- `DropdownMenu`, `DropdownMenuTrigger`, `DropdownMenuContent`, `DropdownMenuItem`, `DropdownMenuCheckboxItem`, `DropdownMenuLabel`, `DropdownMenuSeparator`: a styled, non-modal Radix DropdownMenu.
- `Tooltip` (`content`, `children` that can forward a `ref`, `side?` `top`, `className?`); needs a `TooltipProvider` outside.

```tsx
import {
  Button,
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
  Tabs,
  Tooltip,
  TooltipProvider,
} from '@hieunyit/webkit-ui';

export function Menus() {
  return (
    <TooltipProvider>
      <Tooltip content="More actions">
        <span>?</span>
      </Tooltip>
      <DropdownMenu>
        <DropdownMenuTrigger asChild>
          <Button variant="ghost">Actions</Button>
        </DropdownMenuTrigger>
        <DropdownMenuContent>
          <DropdownMenuItem onSelect={() => undefined}>Edit</DropdownMenuItem>
        </DropdownMenuContent>
      </DropdownMenu>
      <Tabs tabs={[{ id: 'a', label: 'General', content: <p>…</p> }]} />
    </TooltipProvider>
  );
}
```

## CSS and tokens

Load the tokens once, before Tailwind:

```css
@import '@hieunyit/webkit-ui/styles.css';
@tailwind base;
@tailwind components;
@tailwind utilities;
```

The app's Tailwind must use the preset [web/tailwind.preset.js](../../../../web/tailwind.preset.js) (`darkMode: 'class'`) and scan the source of `webkit-ui`, `webkit-app` and the plugins, or components will be missing classes. Sample: [apps/demo/tailwind.config.js](../../../../web/apps/demo/tailwind.config.js). The preset is not exported by any package; `create-webkit-app` generates the configuration for a new project.

`WEBKIT_TOKENS` is the table of CSS variable names by group: `color`, `typography`, `spacing`, `radius`, `shadow`, `layout` (type `WebkitTokenGroup`). Use tokens instead of hard-coded colors.

## Utilities

- `cn(...classes)`: `clsx`, then `tailwind-merge`.
- `downloadBlob(blob, filename)`: downloads a file and cleans the file name (at most 180 characters, `download` by default).

```tsx
import { cn, downloadBlob } from '@hieunyit/webkit-ui';

export const cls = cn('p-2', false, 'p-4');
export const save = () => downloadBlob(new Blob(['a,b\n']), 'notes.csv');
```
