# docs-check

Kiểm mọi liên kết nội bộ và anchor trong file Markdown được git theo dõi, và chặn mã công việc nội bộ trong tài liệu cho người đọc. Không kiểm URL ngoài, không dùng dependency.

```sh
make docs-check
node tools/docs-check/docs-check.mjs
node --test tools/docs-check/docs-check.test.mjs
```
