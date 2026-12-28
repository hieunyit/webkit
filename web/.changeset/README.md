# Changesets

This directory is managed by `@changesets/cli`. Every notable change of the `@hieunyit/webkit-*` packages needs a changeset file:

```sh
cd web
npm run changeset          # choose packages, the bump (patch/minor/major) and write a description
```

The configuration is in `config.json`: the `@hieunyit/webkit-*` packages share one version (`fixed`), are published with `access: restricted`, and the base branch is `master`.
Release process: `docs/en/RELEASING.md`.
