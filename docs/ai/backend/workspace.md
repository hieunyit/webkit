# Workspace: tệp tạm của plugin

Dùng cho tệp sống ngắn trên đĩa (đang dựng export, đang giải nén import). Dữ liệu phải giữ lại thì dùng [Storage](storage.md). Không cần capability. `Deps.Workspace` là nil với core và module thường.

## API

```go
w, err := d.Workspace.Create("exports/2026-12.csv") // tạo cả thư mục cha
// ghi rồi Close
r, err := d.Workspace.Open("exports/2026-12.csv")
d.Workspace.Append(name); Stat(name); List("exports"); MkdirAll(dir); Remove(name); Usage()
```

Đường dẫn tương đối, phân cách `/`, không `..`, không đoạn rỗng hay `.`, không `\`.

## Giới hạn

| Quy tắc | Giá trị (`plugins.workspace.*`) |
|---|---|
| Quota mỗi plugin | 256 MB (`quota_mb`); `max_file_mb` cho một tệp |
| TTL | tệp không ghi quá 1 giờ bị xoá (`ttl`), quét mỗi 10 phút |
| Vòng đời | plugin tắt, trip, lỗi, missing: thư mục bị xoá, bật lại là trống |

Thư mục là `<dir>/webkit-workspaces/<deployment>/<plugin>`, quyền 0700. Đặt `dir` và volume: [Vòng đời plugin](plugin-lifecycle.md#workspace).

## Lỗi

`module.ErrWorkspacePath` (đường dẫn sai), `ErrWorkspaceQuota` (không ghi gì khi vượt), `ErrWorkspaceClosed` (plugin không active hoặc tệp đã bị xoá khi đang mở), `ErrNotFound`.

## Test

`moduletest.New(t)` cho workspace thật trên `t.TempDir()`; `Clock.Advance` và `Sweep()` để thử TTL.

## Sai lầm hay gặp

- `os.CreateTemp` thay vì Workspace: `check` cảnh báo `workspace/prefer-deps-workspace`.
- Giả định tệp còn sau khi request khác chạy ở replica khác.

## Nguồn

[`workspace.go`](../../../go/module/workspace.go), [hướng dẫn](../../en/guides/plugins.md#scratch-files-depsworkspace).
