# `go/webkit`: kernel của ứng dụng

Tier: stable. Nguồn: [app.go](../../../../go/webkit/app.go), [cli.go](../../../../go/webkit/cli.go), [router.go](../../../../go/webkit/router.go). Ví dụ chạy được: [example_test.go](../../../../go/webkit/example_test.go).

Dùng gói này ở `cmd/server` để dựng app từ cấu hình và các module. Module nghiệp vụ không import nó.

```go
func main() {
	webkit.New(webkit.MustLoadConfig()).Use(billing.Module()).UsePlugin(inventory.New()).Run()
}
```

## Hàm

| Chữ ký | Ý nghĩa |
|---|---|
| `func MustLoadConfig() *config.Config` | Đọc `$WEBKIT_CONFIG` (mặc định `./webkit.yaml`) cộng env `WEBKIT_*`. Lỗi thì thoát process. |
| `func New(cfg *config.Config) *App` | Tạo app. Logger JSON có che dữ liệu nhạy cảm của nó **thay luôn `slog.Default()`**. |
| `func StorageComponent() module.Module` | Component lưu trữ lõi cho app tự lắp lõi (testkit dùng). |

Biến `Version`, `Commit`, `BuildTime` do linker đặt (`-ldflags -X`).

## `*App`: đăng ký

Gọi trước `Run`/`Build`. Các hàm trả `*App` để nối chuỗi.

| Phương thức | Ý nghĩa |
|---|---|
| `Use(mods ...module.Module)` | Module thường. Thứ tự gọi là thứ tự `Init` và migrate (sau lõi). |
| `UsePlugin(ps ...module.Plugin)` | Plugin có `plugin.yaml`: lõi chặn theo trạng thái, kiểm capabilities và cách ly lỗi. Manifest không parse được, hoặc `id` khác `Name()`, làm `Build` lỗi. |
| `UseCore(mods ...module.Module)` | Component lõi (schema `core`). App thường không cần: `Run` tự cài lõi mặc định. |
| `Middleware(mws ...Middleware)` | Thêm middleware quanh `/api/v1`, ngoài cùng trước. |
| `Mount(pattern string, h http.Handler)` | Handler ngoài `/api/v1` (SPA, trang tĩnh). |
| `CSVList(path, permission string)` | Cho list endpoint của module nhận `Accept: text/csv`; `permission` khác rỗng là quyền export bắt buộc thêm. |
| `SetDeps(f func(d *module.Deps))` | Test điền sẵn `Deps` (ví dụ `Authz` giả). |
| `PluginFrontendSlots`, `PluginGitApprovals` | Do `webkit-plugin sync` sinh trong `cmd/server/plugins_gen.go`. Đừng viết tay. |

## `*App`: vòng đời

| Phương thức | Ý nghĩa |
|---|---|
| `Run()` | Điểm vào duy nhất: cài lõi và middleware chuẩn, chạy lệnh trong `os.Args`, thoát status 1 khi lỗi. Dừng êm khi nhận SIGINT/SIGTERM. |
| `RunCommand(ctx, cmd string, args []string) error` | Như `Run` nhưng trả lỗi. |
| `Start(ctx, migrate bool) error` | Validate cấu hình, nối DB, migrate (nếu `migrate`), `Build`. Không phục vụ HTTP. Gọi `Close` khi xong. |
| `Build(ctx) error` | Kiểm component (tên, trùng, route thiếu khai báo quyền), chạy `Init`, dựng handler. Không cần DB nếu component không dùng. |
| `Serve(ctx) error` | Chạy `Runner` và HTTP server tới khi `ctx` huỷ. |
| `Connect(ctx) error`, `Migrate(ctx) error`, `Close()` | Mở pool; chạy migration lõi rồi từng module (mỗi schema một bảng `goose_db_version`); đóng pool (chờ tối đa 5 giây). |
| `Handler()`, `Deps()`, `Pool()`, `Registry()`, `Routes(ctx)`, `Logger()`, `SetLogger` | Truy cập sau khi dựng, chủ yếu cho test và công cụ. |
| `SetDBTracer(t pgx.QueryTracer)` | Đếm query (`testkit.QueryCounter`). Gọi trước khi nối DB. |
| `PluginProvisionSQL() (string, error)` | Script SQL cho DBA khi `plugins.provisioning: external`. |

`ConnBudget` là phép tính số kết nối Postgres của cả deployment; `serve` cảnh báo trên 80% và từ chối trên 100% trừ khi cho phép vượt. Xem [PERF](../../../PERF.md).

## Lệnh CLI

`serve` (mặc định), `migrate` (`--plugin-sql <file|->`), `partitions`, `create-admin EMAIL [NAME]`, `reset-mfa EMAIL`, `anonymize-copy`, `rotate-keys`, `maintenance`, `audit-verify` (`--json`, `--anchor SEQ:HASH`, `--legacy-before SEQ`, `--first-seq SEQ`, `--accept-gap PREV:NEXT`, `--accept-unchained N`; mã thoát 3 khi [chuỗi hash audit](../../guides/audit-hash-chain.md#kiểm-chuỗi) sai, 1 khi chưa kiểm được hoặc chưa chứng minh được), `routes`. Lệnh `routes` in method, path, module, quyền của mọi route `/api/v1`.

## Test trong process

```go
app := webkit.New(&config.Config{}).Use(hello{})
if err := app.Build(context.Background()); err != nil {
	panic(err)
}
w := httptest.NewRecorder()
app.Handler().ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1/hello", nil))
// route Authenticated() mà request không có actor: 401
```

Thường bạn nên dùng [testkit](testkit.md) thay vì tự dựng.

## Bẫy thường gặp

- `New` đổi `slog.Default()`. Test cần logger khác thì gọi `SetLogger` và khôi phục default.
- Route thiếu `Require`/`Authenticated`/`Public`, hoặc khai hai loại cùng lúc, làm `Build` lỗi.
- `Deps()` chỉ đầy đủ sau `Build`. Service giữa các module chỉ tra được sau mọi `Init`.
