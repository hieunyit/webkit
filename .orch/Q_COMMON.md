# Luật đợt Q: DB và hiệu năng, nhìn từ góc DBA

Đợt này áp dụng mọi quy định trong .orch/L_COMMON.md, trừ các phần chỉ dành riêng cho đợt L. Cụ thể:
- Chạy Go qua docker.
- Không commit.
- Không sửa tay code do sqlc sinh ra.
- API chỉ dùng tiếng Anh.
- Mọi thay đổi trong spec phải có x-changelog.

## Bối cảnh
- Các phát hiện ban đầu đã ghi trong docs/PERF.md (mục G6, K2, P1, Sizing, Soak 3 giờ).
- Người điều phối đã xác nhận thêm các điểm sau:
  1. `PGLimiter.Cleanup` (go/internal/platform/ratelimit/ratelimit.go:233) không có chỗ nào gọi, nên bảng core.rate_limits phình mãi.
  2. `BulkReadAlertCounter` UPSERT vào core.rate_limits mỗi khi có request danh sách (ratelimit/routes.go ~97).
  3. Pool của plugin mặc định 4, trần 16 (pluginiso/pool.go ~88, Helm `plugins.max_db_pool: 16`). Tổng số kết nối = replica × (max_conns + 1 + Σ pool plugin), dễ vượt `max_connections` khi có nhiều plugin.
  4. Audit `include_total` tốn 90–175 ms ở 200k dòng và tăng tuyến tính; search pg_trgm có p95 khoảng 180 ms.
  5. Hash chain audit tuần tự hoá mọi thao tác ghi khi tamper_evidence=hash_chain (mặc định là none).
- Spec cấm thêm Redis nếu không có ADR.

## Môi trường
- Agent P5 đang chạy song song. P5 chuyển examples/inventory sang plugins/inventory, sửa go/internal/platform/pluginiso (phần provisioning), web/e2e/real, docs/runbook, Helm notes.
  - Mỗi lần sửa một file thuộc các vùng này: đọc lại file ngay trước khi sửa, và chỉ sửa đoạn nhỏ.
  - Không đổi cấu trúc thư mục inventory.
- Đo tải bằng tools/perf. Seed bằng tools/perf/setup.sh với PERF_DB và PERF_OUT riêng, cổng riêng: Q1 dùng 28580/29590, Q2 dùng 28680/29690.
- Máy đo có chạy kèm container khác. Mỗi số đo chạy 3 lần, báo trung vị, và ghi rõ điều kiện đo.

## Phân công
| Agent | DB | Dải migration |
|---|---|---|
| Q1 (DBA review) | webkit_q1 + webkit_q1perf | 202612211000–1099 |
| Q2 (sửa và vận hành) | webkit_q2 + webkit_q2perf | 202612211100–1199 |

## Hoàn thành khi
Toàn bộ các mục sau đều sạch:
- go test (`-p 1 -count=1 ./... ../examples/...`; nếu P5 đã chuyển inventory thì thêm `../plugins/...`)
- golangci
- promtool
- Spectral cùng rules test
- `cd web && npm run build && npm run verify`, nếu có sửa web
- helm lint

Ghi tiến độ vào docs/progress/<agent>.md. Kết quả đo thêm vào docs/PERF.md (mục "Q — DBA"). Báo cáo cuối bằng tiếng Việt, tối đa 12 dòng, gửi một lần.
