# @hieunyit/create-webkit-app

**English** · [Tiếng Việt](https://github.com/hieunyit/webkit/blob/master/tools/create-webkit-app/README.vi.md)

Generates the repository of a new project that uses webkit (Go backend, web, a first module, CI).

> **Not published yet** (npm publishing is on hold, git tag or not). Run it from a checkout with `--webkit-path`. Without that flag
> the tool refuses (exit code 2), because `web/package.json` needs npm packages that do not exist yet, unless you add `--allow-unpublished` (you then
> provide the packages yourself).

```sh
node tools/create-webkit-app/index.mjs my-app --webkit-path . --dir ../my-app
node tools/create-webkit-app/index.mjs --help
```

| Flag | Meaning |
|---|---|
| `--module <name>` | the first module (default `items`) |
| `--dir`, `--go-module`, `--base-url`, `--primary`, `--owner` | target directory, Go module path, URL, brand color, owner in CODEOWNERS |
| `--webkit-path <dir>` | use a local checkout (`replace` in `go.mod`, `file:` dependencies); `--absolute-paths` writes absolute paths |
| `--webkit-ref <commit>` | use a commit without a tag (pins `go.mod` only; the web part still needs the npm packages, so for now add `--allow-unpublished`) |
| `--webkit-version <tag>` | the webkit tag to use (default `v1.0.0`) |
| `--allow-unpublished` | generate even when the tag or the npm packages do not exist |

Requires Node >= 20. Tests: `node --test tools/create-webkit-app/test.mjs`.
