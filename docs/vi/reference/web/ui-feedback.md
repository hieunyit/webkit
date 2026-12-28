# webkit-ui: phản hồi, lớp phủ và token

Nguồn: [components](../../../../web/packages/webkit-ui/src/index.ts). Story: [Dialog](../../../../web/packages/webkit-ui/src/stories/Dialog.stories.tsx), [Toast](../../../../web/packages/webkit-ui/src/stories/Toast.stories.tsx), [Tabs](../../../../web/packages/webkit-ui/src/stories/Tabs.stories.tsx), [DropdownMenu](../../../../web/packages/webkit-ui/src/stories/DropdownMenu.stories.tsx), [Tooltip](../../../../web/packages/webkit-ui/src/stories/Tooltip.stories.tsx).

## Hộp thoại

`Dialog` (`DialogProps`): `open`, `onClose`, `title`, `children`, `description?`, `footer?`, `size?` (`DialogSize`: `sm`\|`md` mặc định\|`lg`\|`xl`\|`full`), `maxWidthClass?`, `onSubmit?` (bọc thân và chân trong `<form>`).

`ConfirmDialog` (`ConfirmDialogProps`) cho thao tác nguy hiểm: `open`, `onClose`, `onConfirm`, `title`, `description?`, `affectedCount?`, `affectedSummary?`, `requireConfirmText?` (người dùng phải gõ đúng), `confirmLabel?`, `cancelLabel?`, `danger?` (`true`), `loading?`, `error?`.

```tsx
import { useState } from 'react';
import { Button, ConfirmDialog, Dialog } from '@hieunyit/webkit-ui';

export function DeleteNote({ onDelete }: { onDelete: () => Promise<void> }) {
  const [open, setOpen] = useState(false);
  const [info, setInfo] = useState(false);
  return (
    <>
      <Button variant="danger" onClick={() => setOpen(true)}>Xoá</Button>
      <ConfirmDialog
        open={open}
        onClose={() => setOpen(false)}
        onConfirm={async () => {
          await onDelete();
          setOpen(false);
        }}
        title="Xoá ghi chú?"
        requireConfirmText="DELETE"
      />
      <Dialog open={info} onClose={() => setInfo(false)} title="Thông tin" footer={<Button onClick={() => setInfo(false)}>Đóng</Button>}>
        <p>Nội dung</p>
      </Dialog>
    </>
  );
}
```

## Toast

`ToastProvider` cần bọc app (`createApp` đã làm). `useToast().toast({title, description?, tone?, duration?})`: `tone` (`ToastTone`) `default`\|`success`\|`danger`\|`warning`, `duration` 5000ms. Thiếu provider thì lời gọi không làm gì. Kiểu: `ToastInput`, `ToastEntry`.

Trong app dựng bằng `createApp`, lỗi của mutation React Query tự hiện toast, trừ khi mutation có `onError` hoặc `meta: { silent: true }`.

```tsx
import { Button, useToast } from '@hieunyit/webkit-ui';

export function SaveButton({ save }: { save: () => Promise<void> }) {
  const { toast } = useToast();
  return (
    <Button
      onClick={async () => {
        await save();
        toast({ title: 'Đã lưu', tone: 'success' });
      }}
    >
      Lưu
    </Button>
  );
}
```

## Tab, menu, tooltip

- `Tabs`: `tabs` (`TabItem`: `id`, `label`, `content`, `badge?`), `activeId?`, `onChange?`, `className?`.
- `DropdownMenu`, `DropdownMenuTrigger`, `DropdownMenuContent`, `DropdownMenuItem`, `DropdownMenuCheckboxItem`, `DropdownMenuLabel`, `DropdownMenuSeparator`: Radix DropdownMenu có style, không modal.
- `Tooltip` (`content`, `children` chuyển được `ref`, `side?` `top`, `className?`), cần `TooltipProvider` ở ngoài.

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
      <Tooltip content="Thao tác khác">
        <span>?</span>
      </Tooltip>
      <DropdownMenu>
        <DropdownMenuTrigger asChild>
          <Button variant="ghost">Thao tác</Button>
        </DropdownMenuTrigger>
        <DropdownMenuContent>
          <DropdownMenuItem onSelect={() => undefined}>Sửa</DropdownMenuItem>
        </DropdownMenuContent>
      </DropdownMenu>
      <Tabs tabs={[{ id: 'a', label: 'Chung', content: <p>…</p> }]} />
    </TooltipProvider>
  );
}
```

## CSS và token

Nạp token một lần, trước Tailwind:

```css
@import '@hieunyit/webkit-ui/styles.css';
@tailwind base;
@tailwind components;
@tailwind utilities;
```

Tailwind của app phải dùng preset [web/tailwind.preset.js](../../../../web/tailwind.preset.js) (`darkMode: 'class'`) và quét mã nguồn của `webkit-ui`, `webkit-app` và plugin, nếu không component sẽ thiếu class. Mẫu: [apps/demo/tailwind.config.js](../../../../web/apps/demo/tailwind.config.js). Preset không nằm trong export của gói nào; `create-webkit-app` sinh cấu hình cho dự án mới.

`WEBKIT_TOKENS` là bảng tên biến CSS theo nhóm `color`, `typography`, `spacing`, `radius`, `shadow`, `layout` (kiểu `WebkitTokenGroup`). Dùng token thay cho mã màu cứng.

## Tiện ích

- `cn(...classes)`: `clsx` rồi `tailwind-merge`.
- `downloadBlob(blob, filename)`: tải xuống, làm sạch tên file (tối đa 180 ký tự, mặc định `download`).

```tsx
import { cn, downloadBlob } from '@hieunyit/webkit-ui';

export const cls = cn('p-2', false, 'p-4');
export const save = () => downloadBlob(new Blob(['a,b\n']), 'notes.csv');
```
