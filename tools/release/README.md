# Kiểm trạng thái phát hành

`check-release-state.mjs` kiểm version nhất quán và không nói đã phát hành khi chưa có tag ([ADR](../../docs/adr/ADR-release-state.md)). Chỉ đọc.

```sh
make release-check                # pull request
make release-check TAG=vX.Y.Z     # trước khi phát hành một tag
```

Gate `--tag` cũng đỏ khi `web/.changeset` còn changeset có bump (xem RELEASING mục 2).
