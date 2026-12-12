# Changesets

Thư mục này do `@changesets/cli` quản lý. Mỗi thay đổi đáng ghi nhận của các gói `@hieunyit/webkit-*` cần một file changeset:

```sh
cd web
npm run changeset          # chọn gói, mức bump (patch/minor/major) và viết mô tả
```

Cấu hình ở `config.json`: các gói `@hieunyit/webkit-*` có version cố định chung (`fixed`), publish với `access: restricted`, nhánh gốc `master`.
Quy trình phát hành (chưa kích hoạt): `docs/RELEASING.md`.
