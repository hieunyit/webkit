# Quy ước viết code (Go và web)

Áp dụng cho mọi component core và module. golangci-lint (`.golangci.yml`, `make golangci`) bắt buộc 0 issue.

| Chủ đề | Quy ước |
|---|---|
| Lỗi trả về | Chỉ `apierr` (`go/platform/errors`). Handler gọi `httpx.Fail(w, r, err)`. Không tự viết JSON lỗi. |
| Lỗi DB | `pgx.ErrNoRows` thành NotFound qua `db.NotFound(err)`. Unique violation thành `apierr.AlreadyExists(...)` qua `db.IsUniqueViolation(err)`. Không đọc SQLSTATE ở nơi khác. |
| Đọc lỗi apierr | `apierr.As(err)` / `apierr.HasCode(err, code)`, không type-assert `err.(*apierr.Error)` (errorlint). |
| Lỗi lưu hoặc trả ra ngoài | Chỉ `apierr.Public(err)` (code + detail 4xx). Lỗi driver chỉ vào log kèm id bản ghi (SEC-10). |
| Mã lỗi | Mã chuẩn đã có trong catalog của `apierr`; chỉ `apierr.Register` mã riêng của module, không đăng ký lại mã chuẩn. |
| Log | Một kiểu: `log/slog` JSON qua `platform/log` (tự che bí mật). Key snake_case: `request_id`, `job_id`, `import_id`, `error`. Không log token, mật khẩu, nội dung email, file. |
| Handler | Thứ tự: decode (`httpx.Decode*`), validate (`apierr.Validation`), authz (`Authz.Check`), tx, audit (trong tx), respond (`httpx.*`). |
| Transaction | Ghi nhiều bảng dùng `Tx.WithTx` (hoặc `withTx` của component), audit gọi `Audit.InTx(ctx, tx, entry)` trong cùng tx. Không `Begin` tay ngoài nơi cần khoá riêng (có `defer Rollback`). |
| SQL | SQL tĩnh trong `queries/*.sql` sinh ra `store/` (sqlc). SQL động gom vào `dynamic.go`, có comment lý do. |
| Tên file | `component.go` (đăng ký module, route), `handlers.go` hoặc `http.go` (HTTP), `service.go` (nghiệp vụ), `dynamic.go`, `queries/`, `store/`, `*_test.go` cạnh code. |
| Validate input | Tại biên HTTP; lỗi theo trường dùng `apierr.Field(pointer, code, message)`. Giới hạn kích thước qua `httpx`. |
| If-Match / ETag | Đọc bằng `etag.CheckIfMatch(r, version)` (428 thiếu, 412 lệch); phát bằng `etag.Set(w, version)`. Khi cần khoá hàng thì khoá rồi so (`ifMatchTx`). Không tự so chuỗi. |
| Phân trang | `platform/pagination` (keyset cho bảng lớn, `WriteSlice` cho danh sách nhỏ). |
| Web: gọi API | Chỉ qua `api.GET/POST/...` (client có kiểu sinh từ OpenAPI). Không `fetch` trực tiếp. |
| Web: lỗi | Mutation lỗi tự hiện toast `danger` qua `createMutationCache` (một chỗ). Lỗi theo trường của form dùng `applyProblemErrorsToForm`; mutation đó đặt `onError` hoặc `meta: { silent: true }`. |
| Web: dọn code | `npm run knip` phải sạch. |
