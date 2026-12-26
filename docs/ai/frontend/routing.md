# Module, route, nav và slot

Frontend của plugin là một module do `defineModule` tạo, export mặc định từ `plugins/<id>/frontend/index.ts`. `webkit-plugin sync` ghi nó vào `plugins_gen.ts` của app; bạn không tự import.

## Ví dụ

```ts
import { defineModule } from '@hieunyit/webkit-core';

export default defineModule({
  id: 'tickets',
  routes: [
    { path: '/tickets', title: 'title', page: () => import('./pages/ListPage'), permission: 'tickets:read' },
    { path: '/tickets/$ticketId', page: () => import('./pages/DetailPage'), permission: 'tickets:read' },
  ],
  nav: [{ section: 'main', label: 'nav.tickets', icon: 'server', to: '/tickets', permission: 'tickets:read', order: 30 }],
  i18n: { vi: () => import('./i18n/vi.json'), en: () => import('./i18n/en.json') },
});
```

## Trường

Kiểu đầy đủ: [modules/types](../../../web/packages/webkit-core/src/modules/types.ts).

| Trường | Ghi chú |
|---|---|
| `id` | Bằng id plugin. `^[a-z][a-z0-9_-]{0,62}$` |
| `routes[]` | `{ path, page, title?, permission \| public: true }`. `page` là hàm `() => import(...)`, file export mặc định component |
| `nav[]` | `{ section: 'main' \| 'admin', label, to, icon?, order?, permission \| public: true }`. `label` là khoá i18n |
| `icons` | `{ tên: Component }` bổ sung cho `nav[].icon`. Có sẵn: `home`, `server`, `users`, `shield`, `settings`, `sliders`, `key` |
| `slots` | Đóng góp vào chỗ của shell, xem dưới |
| `contextSwitcher` | Component chọn ngữ cảnh trên topbar. Cả app chỉ một module được khai |
| `search.renderResult` | Vẽ kết quả tìm toàn cục: props `{ item, onSelect }`. Không lồng nút hay link bên trong |
| `i18n` | Loader bundle `vi`, `en` |

## Luật route (lỗi ngay khi khởi động)

- Bắt đầu bằng `/`, không được là `/`.
- Không dùng tiền tố dành riêng: `/login`, `/settings`, `/admin`, `/inbox`, `/forgot`, `/reset`, `/invite`, `/reactivate`, `/email`, `/session-expired`.
- Không trùng giữa các module; `$a` và `$b` ở cùng vị trí là trùng.
- Mỗi route và nav phải có đúng một trong `permission` hoặc `public: true`.

## Slot

| Slot | Chỗ hiện | Props nhận |
|---|---|---|
| `home.widgets` | Lưới trang chủ ([widget](widgets.md)) | — |
| `topbar.actions` | Thanh trên | — |
| `topbar.context` | Chọn ngữ cảnh (dùng `contextSwitcher`) | — |
| `user.detail.tabs` | Tab ở trang user (admin) | `user`, `tabId` |
| `settings.personal.tabs` | Tab cài đặt cá nhân | `activeId` |
| `settings.system.sections` | Mục cài đặt hệ thống | — |
| `list.bulkActions` | Nút hàng loạt của bảng ([chi tiết](bulk-actions.md)) | — |

Contribution: `{ id, component: () => import(...), title?, order?, permission? }`. `order` mặc định 100, nhỏ đứng trước. Thiếu `permission` thì ai cũng thấy. Mỗi contribution có ranh giới lỗi riêng.

Mỗi slot bạn đóng góp phải có trong `capabilities.slots` của `plugin.yaml`. Thiếu thì server đánh dấu plugin **failed** (vi phạm `slot`). Tên slot lạ làm `defineModule` ném lỗi.

## Khi plugin tắt

Route vẫn được đăng ký và hiện trang "Tính năng đang tắt" thay vì 404. Trạng thái bật lấy từ `GET /meta` (`enabled_plugins`). Lỗi render trong trang plugin chỉ làm hỏng trang đó, không làm trắng app.

## Import được phép

ESLint của plugin chỉ cho: entry gốc của `@hieunyit/webkit-{core,ui,app,testkit}`, `react`, `react-dom`, `react-i18next`, `i18next`, `zod`, `@tanstack/react-query`, `lucide-react`, gói khai trong `frontend/package.json`, và file tương đối **trong** `frontend/`. Không import plugin khác. Nguồn: [rules.mjs](../../../tools/webkit-plugin/eslint/rules.mjs).

Cũng bị chặn: `fetch`/`XMLHttpRequest`/`WebSocket` trực tiếp, khoá storage không bắt đầu bằng `wk:<id>:`, `dangerouslySetInnerHTML`, điều hướng ra ngoài origin.

## Kiểm thử

`checkRoutePermissions(module)` kiểm mọi route; `renderModule(module, { path })` mở một route ([testing](testing.md)).
