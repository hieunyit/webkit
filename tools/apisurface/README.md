# apisurface

The compatibility gate of the public API: it compares the signature snapshots of a PR with the base branch. An incompatible change fails the CI job unless the PR has the label `api-break-approved` and adds a section to `docs/DECISIONS.md`.

```sh
node tools/apisurface/classify.mjs --base <git-ref> --dir <snapshot directory>
node --test tools/apisurface/classify.test.mjs
```

Update the Go snapshot with `make api-surface-update`. See [compatibility](../../docs/en/COMPATIBILITY.md).
