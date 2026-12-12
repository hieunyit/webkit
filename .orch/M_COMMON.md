# Luật đợt M: đóng 8 lỗ hổng còn lại theo đánh giá tuân thủ v4

Áp dụng .orch/L_COMMON.md, trừ phần riêng của đợt L:
- Go chạy qua docker.
- Không commit.
- Không sửa tay code do sqlc sinh ra.
- Thêm package public mới thì phải cập nhật allow-list trong go/internal/apisurface và docs/guides/public-api.md.

## Đầu vào
- Đọc docs/COMPLIANCE.md (v4), mục "lỗ hổng" có đánh số 1–8. Đây là danh sách việc cần làm.
- Spec gốc ở docs/spec.txt.
- Các quyết định đã chốt ghi trong docs/DECISIONS.md.

## Bảng phân công
| Agent | Mục | DB test | Dải migration |
|---|---|---|---|
| M1 | #1, #3, #6 + metric cho #2 | webkit_m1 | 202612151000–1099 |
| M2 | #2 (luật cảnh báo), #5 | webkit_m2 | 202612151100–1199 |
| M3 | #4 | webkit_m3 | 202612151200–1299 |
| M4 | #7 | webkit_m4 | 202612151300–1399 |

Đặt tên test theo dạng TestM_<mục>_*.

## Vùng sửa của từng agent
### M1: audit
- **Phạm vi file:** go/internal/core/audit/**, go/webkit/router.go (phần audit khi bị từ chối), go/platform/errors và httpx (facade) cùng phần internal tương ứng, go/module (AuditEntry: allowlist trường), go/internal/core/jobs (đăng ký consumer outbox nếu cần).
- **Metric cho M2:** M1 thêm counter `webkit_security_events_total{action}`, tăng khi ghi audit các action: sso.break_glass, gán super_admin, tắt hoặc reset MFA, security.bulk_read, export dữ liệu, sso.id_token_invalid. M2 viết luật cảnh báo dựa trên counter này.
- **Phối hợp:** gửi tên metric và danh sách action cho người điều phối ("main") càng sớm càng tốt.

### M2: cảnh báo và giới hạn tần suất
- **Phạm vi file:** deploy/helm/** (PrometheusRule, values, schema), docs/runbook.md, go/internal/platform/ratelimit/**, go/webkit/serve.go (chỉ phần rate limit), go/platform/pagination (chỉ phần đếm số dòng trả về cho BulkReadAlert), docs/guides/siem.md (luật mẫu cho SIEM).
- **Phối hợp:** M4 cũng sửa go/platform/pagination. Đọc lại file ngay trước mỗi lần sửa và chỉ sửa từng đoạn nhỏ.

### M3: If-Match cho thao tác hàng loạt
- **Phạm vi file:** go/platform/batch/**, các file batch.go trong go/internal/core/{iam,rbac,jobs}, examples/inventory/batch*, phần batch trong api/core.openapi.yaml và examples/inventory/api/inventory.openapi.yaml, api/spectral/** (luật bắt custom method ở mức collection), web/packages/** (phần bulk) và examples/inventory/web (phần bulk).

### M4: hidden_count
- **Phạm vi file:** go/platform/pagination (ListSource/ServeList), go/internal/core/rbac (các danh sách), examples/inventory (danh sách), phần schema danh sách trong các file OpenAPI, và phần hiển thị trong web.

## File dùng chung
Các file sau có nhiều agent cùng sửa: các file OpenAPI, deploy/helm/webkit/templates/prometheusrule.yaml, go/platform/pagination, docs/DECISIONS.md.
- Chỉ sửa từng đoạn nhỏ bằng Edit.
- Đọc lại file ngay trước khi sửa.
- Sửa OpenAPI xong thì chạy `make gen-api` và `cd web && npm run gen:api`.

## Hoàn thành khi
- Đạt các điều kiện ở mục "Hoàn thành khi" của L_COMMON.
- Spectral sạch.
- `cd web && npm run verify` pass, nếu có sửa web.
- `helm lint` sạch, nếu có sửa Helm.

Ghi tiến độ vào docs/progress/<agent>.md. Báo cáo cuối bằng tiếng Việt, tối đa 10 dòng, gửi đúng một lần.
