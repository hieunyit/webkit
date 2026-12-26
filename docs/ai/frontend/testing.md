# Kiểm thử frontend plugin

Ba lớp, rẻ trước: test component/hàm, test module với API giả, rồi e2e.

## Test module (Vitest)

File `*.test.tsx` cạnh mã trong `plugins/<id>/frontend` được cấu hình Vitest của `web/` tự nhận.

```tsx
/// <reference types="vitest/globals" />
import { checkRoutePermissions, renderModule } from '@hieunyit/webkit-testkit';
import tickets from '../index';

it('sends the approve request', async () => {
  const r = renderModule(tickets, {
    path: '/tickets',
    permissions: ['tickets:read', 'tickets:approve'],
    api: { 'POST /tickets/t1:approve': item, '/tickets': { items: [item] } },
  });
  (await r.findByRole('button', { name: 'Duyệt' })).click();
  await vi.waitFor(() => expect(r.api.calls.some((c) => c.method === 'POST' && c.path === '/tickets/t1:approve')).toBe(true));
});
```

Lưu ý:

- ESLint plugin chỉ cho import gói webkit và gói đã khai. Dùng truy vấn trên kết quả `renderModule` (`r.findByText`); muốn import `@testing-library/react` hay matcher `jest-dom` thì phải khai trong `package.json` của plugin.
- UI test chạy tiếng Việt: tên nút là chuỗi `vi`.

## API của testkit

Nguồn: [webkit-testkit](../../../web/packages/webkit-testkit/src/index.tsx).

| Hàm | Ý nghĩa |
|---|---|
| `renderModule(module, { path, permissions, user, api, extraModules })` | Mở app thật với API giả; trả kết quả Testing Library kèm `history`, `api` (`api.calls`) |
| `mockApi(routes)` | Khoá `"GET /path"` hoặc `"/path"`, khớp cả đường con `/path/...` và `/path:action`; GET không khai trả `{ items: [] }` |
| `jsonResponse(body, status, headers)` | Trả lỗi problem+json để test 412, 422... |
| `checkRoutePermissions(module, { api })` | Mỗi route: `deniedWithout`, `allowedWith` |

Khi nhiều khoá cùng khớp, khoá dài nhất thắng.

Ví dụ thật: [inventory.testkit.test](../../../web/apps/demo/src/inventory.testkit.test.tsx).

## E2E (Playwright)

`web/e2e/specs/` chạy trên bản build của app demo với API giả ([mockApi](../../../web/e2e/lib/mockApi.ts): `mockApi(context, { preAuthed, perms })`, rồi `context.route` cho endpoint của bạn).

```bash
npm --prefix web run build
npm --prefix web run test:e2e
```

Cần trình duyệt Playwright trên máy. `test:e2e:real` chạy với server và DB thật.

Mẫu: [r3-attachments.spec](../../../web/e2e/specs/r3-attachments.spec.ts).

## Lệnh trước khi nộp

```bash
npm --prefix web run typecheck
npm --prefix web test -- plugins/<id>
npm --prefix web run lint
npm --prefix web run check:i18n
node tools/webkit-plugin/bin/webkit-plugin.mjs preflight <id>
```

## Nên kiểm

Đang tải, rỗng, lỗi, 403; quyền đọc và ghi tách nhau; URL lạ; 412; hai ngôn ngữ.
