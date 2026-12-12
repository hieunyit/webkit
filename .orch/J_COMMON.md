# Luật đợt J: chọn nhiều và thao tác hàng loạt, dùng lại được cho mọi module

Áp dụng mọi điều trong .orch/L_COMMON.md, trừ phần riêng của đợt L.
- Gọi Go qua docker.
- Không commit.
- Không sửa tay code sinh ra.
- Đặt tên test theo dạng TestJ_<mã>.

## DB và migration
| Agent | DB test | Dải migration |
|---|---|---|
| J1 | webkit_j1 | 202612131000–1099 |
| J2 | webkit_j2 | 202612131100–1199 |

## Bối cảnh
- API public của Go đã thu hẹp; xem docs/guides/public-api.md.
- Package public mới phải được thêm vào allow-list trong go/internal/apisurface/apisurface_test.go, và ghi vào docs/guides/public-api.md.
- Hướng dẫn viết module nằm ở docs/guides/module-authoring.md.

## Thiết kế chung (đã chốt với người dùng)
### Backend
- Thêm package public go/platform/batch và route helper `r.Batch`.
- Endpoint có dạng `POST /<collection>:batch<Action>`, body `{ "ids": [...], ...params }`.
- Tối đa 200 id mỗi lần; quá thì trả 422.
- Chế độ `all_or_nothing` (mặc định) chạy trong 1 transaction. Có lỗi thì trả 422 kèm `errors[]` theo từng id: `{id, code, message}`.
- Chế độ `per_item` (opt-in theo action) trả 200 với `results[]` theo từng id: `{id, status: ok|error, code, message}`.
- Kiểm quyền và scope cho TỪNG id, giống hệt endpoint đơn lẻ. Không được nới quyền.
- Audit: mỗi item một sự kiện, cùng chung một `batch_id`.
- Hỗ trợ Idempotency-Key.
- Chặn tự tác động lên chính mình và lên super admin, giống endpoint đơn lẻ.
- Khai báo trong OpenAPI, kể cả spec của module.

### Endpoint lõi
- users: `:batchDisable`, `:batchEnable`, `:batchResendInvitation`
- group members: `:batchAdd`, `:batchRemove`
- role-bindings: `:batchDelete`
- jobs: `:batchCancel`, `:batchRetry`
- inventory (module mẫu): `:batchUpdate` (labels/status), `:batchDelete`

### Frontend (webkit-ui và webkit-app)
- Bảng có cột checkbox.
- Chọn cả trang, và "chọn tất cả N kết quả" khớp bộ lọc. Khi đó server nhận filter thay vì danh sách id, nếu action cho phép. Không có thì giới hạn ở danh sách id đã tải.
- `BulkActionBar` dính dưới bảng: số mục đã chọn, các nút action, nút bỏ chọn.
- Có hộp xác nhận, có tiến độ khi chia lô lớn hơn 200.
- Hiện kết quả theo từng dòng, có nút thử lại cho các dòng lỗi.
- API mở rộng cho module:
  - `defineBulkAction({ id, label, icon, permission, mode, confirm, run })`
  - slot `list.bulkActions`
- Bố cục bảng (cột ẩn/hiện, thứ tự, độ rộng) lưu lên server qua `table_layouts` theo user và bảng. Nếu chưa có endpoint thì J1 tạo.
- Có Storybook, test vitest và test a11y. Bàn phím: Shift+click để chọn một dải, Esc để bỏ chọn.

## Vùng sửa
- **J1:** go/**, examples/inventory/*.go, api/**, examples/inventory/api/**, migrations.
- **J2:** web/** và examples/inventory/web/**.
- **Hợp đồng chung:** api/core.openapi.yaml do J1 viết trước, xong thì báo người điều phối. J2 có thể bắt đầu với mock theo đúng thiết kế ở trên.

## Hoàn thành khi
- Đạt đủ các điều kiện ở mục "Hoàn thành khi" của L_COMMON.
- `npm run verify` pass, bundle không vượt 152 KB.
- Ghi tài liệu vào docs/guides/bulk-actions.md.
- Ghi tiến độ vào docs/progress/<agent>.md.
- Báo cáo cuối bằng tiếng Việt, tối đa 12 dòng, gửi đúng một lần.
