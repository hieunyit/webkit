# docs-check

Checks every Markdown file tracked by git, without dependencies:

- every internal link and anchor resolves (external URLs are not checked);
- documents for readers contain no internal work IDs;
- the two languages stay in step: `docs/en` and `docs/vi`, and every `X.md` that has an `X.vi.md`, have the same pages, the same heading levels and the same number of code blocks; each page is written in its own language and links to pages of its own language.

```sh
make docs-check
node tools/docs-check/docs-check.mjs
node --test tools/docs-check/docs-check.test.mjs
```
