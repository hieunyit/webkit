# Luật đợt P: Plugin, cách ly chặt chẽ

Áp dụng toàn bộ quy định của .orch/L_COMMON.md, trừ phần dành riêng cho đợt L.

Thiết kế chuẩn: docs/plans/PLATFORM-EXT-PLAN.md, gồm mục 0, mục 1 (tất cả 1.1–1.9) và mục 9. Đọc kỹ trước khi làm. Chỗ nào trong thiết kế không khả thi thì ghi lý do vào docs/DECISIONS.md và báo người điều phối ("main"), không tự ý hạ mức bảo mật.

## Bất biến
- API chỉ dùng tiếng Anh; UI dịch theo `code`.
- Mọi thay đổi spec đều phải:
  - có `x-changelog`;
  - chạy lại `make gen-api` và `cd web && npm run gen:api`.
- Bundle tải đầu ≤ 152 KB (hiện ≈ 151,1 KB). Mọi phần mới đều nạp lười.
- Package Go public mới phải được thêm vào allow-list của apisurface, và ghi vào public-api.md.
- Không publish, không push, không commit.

## Phân công
| Agent | Phạm vi | DB | Dải migration |
|---|---|---|---|
| P1 | Manifest, registry, gate, API `/plugins`, kiểm năng lực lúc khởi động, cách ly lỗi (recover, semaphore, cầu dao, failed/tripped), NOTIFY, metric, cảnh báo | webkit_p1 | 202612201000–1099 |
| P2 | Cách ly DB (login role và pool riêng cho từng plugin, view `core_api`, hàm SECURITY DEFINER), Deps của plugin (DB, Audit, Events, Jobs, HTTP egress, Secrets), giữ nghĩa vụ dữ liệu khi tắt, Helm/runbook | webkit_p2 | 202612201100–1199 |
| P3 | CLI `tools/webkit-plugin` (new, sync, add, check), phân tích tĩnh Go (go/analysis), ESLint cho plugin, `plugins.lock`, CI | webkit_p3 | — |
| P4 | Frontend: lọc theo plugin đang bật, ErrorBoundary, trang quản trị Plugin, Danh mục API, cây quyền trong role editor | webkit_p4 | — |

Sau khi P1–P3 xong, P4 hoặc P5 chuyển inventory thành plugin, thêm `_evil` cùng bộ test chống khai thác, tài liệu và e2e.

## Hợp đồng chung
- P1 viết trước file docs/plans/plugin-contract.md, gồm:
  - kiểu Go của manifest và năng lực;
  - các interface nối với P2 (cách lõi dựng Deps cho plugin);
  - schema API `/plugins` (OpenAPI);
  - trạng thái plugin: `enabled`, `disabled`, `failed`, `tripped`, `missing`, `pending_approval`.
- Viết xong thì nhắn người điều phối ("main") để báo P2, P3, P4. Trước khi có file này, P2, P3, P4 làm phần độc lập và đọc lại file khi nó xuất hiện.
- Vùng file:
  - P1: go/module (phần manifest/plugin), go/webkit (registry/gate/router).
  - P2: go/internal/platform/pluginiso/**, go/internal/migrations (core_api), deploy/helm.
  - Cả P1 và P2 đều sửa go/webkit (phần dựng Deps). Sửa từng đoạn nhỏ, đọc lại file trước khi sửa, và thống nhất qua plugin-contract.md.
- File dùng chung: api/core.openapi.yaml, docs/DECISIONS.md, go/webkit/*.go, web/package.json. Chỉ sửa từng đoạn nhỏ và luôn đọc lại file ngay trước khi sửa.

## Hoàn thành khi
Toàn bộ các lệnh sau đều sạch:
- go test (`-p 1 -count=1 ./... ../examples/...`);
- golangci;
- promtool;
- Spectral, cùng rules test;
- `cd web && npm run build && npm run verify`;
- helm lint, nếu có sửa Helm.

Ghi tiến độ vào docs/progress/<agent>.md. Đặt tên test theo mẫu TestP_<mục>_*. Báo cáo cuối bằng tiếng Việt, tối đa 12 dòng, gửi một lần.
