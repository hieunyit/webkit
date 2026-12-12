---
---

Thay đổi chưa phát hành của đợt M và N trong `@hieunyit/webkit-core`, `@hieunyit/webkit-ui`, `@hieunyit/webkit-app` và `@hieunyit/webkit-testkit`.

Bản 1.0.0 chưa publish, nên các thay đổi này gộp vào 1.0.0, giống `webkit-1-0-0.md`. Changeset này để frontmatter rỗng, tức **không bump** version: thay đổi phá vỡ trước lần publish đầu không cần lên 2.0.0. Từ sau lần publish đầu, mỗi PR sửa `web/packages/**` thêm changeset có mức bump thật (`npm run changeset`), và CI chặn bằng `changeset status --since=origin/master`.

**Phá vỡ** (so với các commit trước đợt M; chỉ ảnh hưởng người dùng bản chưa phát hành):
- `@hieunyit/webkit-core`: `batchTarget` đổi thành `batchItems`. Thao tác lô gửi `items: [{id, version}]`; chế độ `filter` đã bỏ.
- npm scope đổi từ `@hieuny` sang `@hieunyit`.

**Thêm và sửa:**
- `@hieunyit/webkit-core`:
  - schema zod sinh từ OpenAPI (`schema.zod.ts`), gồm kiểu cho phần cài đặt hệ thống;
  - client đọc `hidden_count`;
  - tuỳ chọn người dùng mới trong `/me/preferences` (đợt N).
- `@hieunyit/webkit-ui`:
  - `HiddenCountNote`;
  - `Conflict412Dialog` dùng chung;
  - Form cảnh báo khi rời trang mà chưa lưu (đợt N);
  - Storybook nâng lên 10.
- `@hieunyit/webkit-app`:
  - form cài đặt hệ thống dùng zod sinh ra;
  - thao tác lô có If-Match theo từng mục;
  - danh sách token lâu không dùng và cảnh báo cấu hình nới lỏng trên trang Hệ thống;
  - chặn điều hướng khi còn thay đổi chưa lưu (đợt N).
- Cả bốn gói:
  - thêm metadata publish (`repository.directory`, `publishConfig` cho GitHub Packages, `files` không kèm test và stories);
  - sau `build`, file `dist` không còn source sẽ bị xoá (`scripts/prune-dist.mjs`), để file cũ không lọt vào gói.
