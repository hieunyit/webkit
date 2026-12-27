# webkit-plugin

**English** · [Tiếng Việt](README.vi.md)

The CLI for plugins: create, synchronize, check and explain their rights; it also contains the MCP server that coding agents use for lookups. The package is `private` and runs from a checkout.

```sh
npm ci --prefix tools/webkit-plugin
node tools/webkit-plugin/bin/webkit-plugin.mjs --help
```

Main commands: `new`, `sync`, `add`, `check`, `capabilities`, `explain`, `doctor`, `preflight`, `dev`, `context`, `developer-mcp`.

- [Plugin guide](../../docs/en/guides/plugins.md), [Developer MCP](../../docs/ai/DEVELOPER-MCP.md) (Vietnamese).
- Directories: `lib/` (commands), `analyzer/` (Go analysis), `eslint/` (frontend rules), `test/`.

Tests: `npm test --prefix tools/webkit-plugin`.
