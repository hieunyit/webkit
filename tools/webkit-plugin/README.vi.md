# webkit-plugin

[English](README.md) · **Tiếng Việt**

CLI quản lý plugin: tạo, đồng bộ, kiểm tra và giải thích quyền; kèm MCP server tra cứu cho coding agent. Gói `private`, chạy từ checkout.

```sh
npm ci --prefix tools/webkit-plugin
node tools/webkit-plugin/bin/webkit-plugin.mjs --help
```

Lệnh chính: `new`, `sync`, `add`, `check`, `capabilities`, `explain`, `doctor`, `preflight`, `dev`, `context`, `developer-mcp`.

- [Hướng dẫn plugin](../../docs/vi/guides/plugins.md), [Developer MCP](../../docs/ai/DEVELOPER-MCP.md).
- Thư mục: `lib/` (lệnh), `analyzer/` (phân tích Go), `eslint/` (luật frontend), `test/`.

Test: `npm test --prefix tools/webkit-plugin`.
