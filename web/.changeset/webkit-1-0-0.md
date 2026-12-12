---
---

webkit 1.0.0: bản phát hành đầu tiên của `@hieunyit/webkit-core`, `@hieunyit/webkit-ui`, `@hieunyit/webkit-app` và `@hieunyit/webkit-testkit`.

Các gói đã ở version `1.0.0` trong `package.json`, vì vậy changeset này **không bump** version (frontmatter rỗng). Nó chỉ ghi lại nội dung bản 1.0.0 và sẽ bị xoá ở lần `changeset version` đầu tiên. Lần publish đầu dùng thẳng `changeset publish` (xem `docs/RELEASING.md`).

Nội dung 1.0.0:

- `@hieunyit/webkit-core`: client API có kiểu (sinh từ `api/core.openapi.yaml`), i18n (vi/en), hợp đồng module frontend (slot, route, quyền).
- `@hieunyit/webkit-ui`: bộ component theo mockup chuẩn (DataTable có chọn nhiều dòng, form, dialog, toast, tabs), Storybook kèm kiểm tra axe.
- `@hieunyit/webkit-app`: shell quản trị `createApp(...)` với đăng nhập/MFA/SSO, IAM, RBAC, audit, jobs, import/export, privacy, thao tác hàng loạt.
- `@hieunyit/webkit-testkit`: helper render và mock cho test module.
