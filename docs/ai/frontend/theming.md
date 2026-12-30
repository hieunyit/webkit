# Token, giao diện sáng/tối và bố cục

Không viết màu cứng. Dùng component của `@hieunyit/webkit-ui`; khi cần style riêng thì dùng token `--wk-*`, để sáng/tối, mật độ và màu thương hiệu tự đúng.

## Cách dùng token

```tsx
<p className="text-wk-sm text-wk-muted-fg">…</p>
<p className="text-[length:var(--wk-text-sm)] text-[var(--wk-muted-fg)]">…</p>
```

Dạng đầu dùng [preset Tailwind](../../../web/tailwind.preset.js) (`bg-wk-surface`, `border-wk-border`, `text-wk-danger`, `p-wk-4`...). Cả hai dạng đều được.

| Nhóm | Token |
|---|---|
| Nền, chữ | `--wk-bg`, `--wk-surface`, `--wk-subtle`, `--wk-fg`, `--wk-muted-fg` |
| Viền | `--wk-border` (trang trí), `--wk-control-border` (ô nhập, đủ tương phản) |
| Ý nghĩa | `primary`, `success`, `warning`, `danger`, mỗi loại có `-fg` và `-soft` |
| Khung điều hướng | `--wk-frame`, `--wk-frame-active` (thanh bên, thanh trên; nền trang là `--wk-bg`) |
| Chuyển động | `--wk-motion-fast` (110ms), `-base` (150ms), `-slow` (240ms); chỉ khi nội dung hiện ra sau thao tác của người dùng |
| Môi trường | `--wk-env-dev`, `-staging`, `-prod` (dùng `<EnvBadge>`) |
| Chữ | `--wk-text-xs` (12px) đến `--wk-text-3xl`, `--wk-font-sans`, `--wk-font-mono` |

Danh sách đầy đủ ở [tokens.css](../../../web/packages/webkit-ui/src/styles/tokens.css).

## Sáng/tối và thương hiệu

- Chế độ `light`, `dark`, `system` và mật độ `comfortable`, `compact` do người dùng chọn. Plugin không tự xử lý.
- Màu thương hiệu khai ở `createApp({ brand: { name, primaryColor } })`: mã `#rgb`/`#rrggbb` và phải đạt tương phản 4.5:1 với chữ, nếu không app ném lỗi.

## Bố cục

Dùng [template trang](list-page.md) trước khi tự dựng. Cần khung riêng thì có `PageContainer`, `PageHeader`, `Card`. Kiểm ở màn hình hẹp (< 768px) và bàn phím.

## Kiểm tra

```bash
npm --prefix web run check:css-vars   # biến --wk-* gõ sai (vd. --wk-fg-muted)
npm --prefix web run check:contrast
```

`check:css-vars` quét cả `plugins/*/frontend`.
