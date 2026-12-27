# Release state check

`check-release-state.mjs` checks that every version is the same and that nothing claims a release that has no tag ([ADR](../../docs/adr/ADR-release-state.md)). It only reads.

```sh
make release-check                # pull request
make release-check TAG=vX.Y.Z     # before releasing a tag
```

The `--tag` gate also fails while `web/.changeset` holds a changeset with a bump (see section 2 of [releasing](../../docs/en/RELEASING.md)).
