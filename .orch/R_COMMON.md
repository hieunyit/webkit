# Luật đợt R: dịch vụ nền cho plugin và 3 mức cách ly

Áp dụng .orch/L_COMMON.md, trừ phần dành riêng cho đợt L:
- chạy Go qua docker;
- không commit;
- không sửa tay code do sqlc sinh ra;
- thông điệp API viết bằng tiếng Anh;
- mọi thay đổi spec đều có x-changelog;
- bundle tải đầu ≤152 KB;
- package public mới phải được thêm vào apisurface allow-list và public-api.md.

## Đọc trước khi làm
- docs/DECISIONS.md, các mục 2026-12-12 "Hai chế độ plugin" và "Ba mức cách ly plugin".
- docs/plans/plugin-contract.md (bản mới nhất).
- docs/guides/plugins.md và docs/guides/plugin-isolation.md.
- docs/review-ext/PLUGIN-SECURITY-REVIEW.md: các lỗ đã đóng KHÔNG được mở lại cho mức `isolated`.

## Phân công
| Agent | Phạm vi | DB | Dải migration |
|---|---|---|---|
| R1 | 3 mức cách ly (trusted / isolated / remote-placeholder): manifest, provisioning, nới DB cho isolated (`plugin_read` qua grant, REFERENCES tới core.users(id) và core.groups(id), mở rộng view core_api), chế độ duyệt `approval_mode: git\|ui`, provisioning `managed\|external` (sinh script SQL cho DBA), phân hạng `tier`, nâng rate limit mặc định | webkit_r1 | 202612231000–1099 |
| R2 | Dữ liệu cho báo cáo: hợp đồng `module.DatasetProvider` (chỉ số, chiều, bộ lọc, quyền; provider tự áp quyền theo người xem) và registry; view thống kê của lõi không có PII, mỗi view là một năng lực; view công khai do plugin xuất; plugin mẫu `plugins/reports` (một báo cáo ghép 2 nguồn) | webkit_r2 | 202612231100–1199 |
| R3 | Lưu trữ và nhất quán: `Deps.Storage` (dùng `dataio.FileStore`, prefix và quota riêng cho từng plugin), endpoint upload stream (giới hạn dung lượng, kiểm MIME bằng magic bytes, hook quét virus), `api.upload` có onProgress trong webkit-core, helper pending→committed có idempotency, đăng ký job dọn mồ côi, mẫu saga, tài liệu sidecar và mẫu Helm | webkit_r3 | 202612231200–1299 |

## Lưu ý cho R1
- Mức `trusted` nới pluginlint và ESLint xuống chỉ cảnh báo.
- Mức `isolated` chỉ báo lỗi với nhóm nguy hiểm thật, các luật còn lại chỉ cảnh báo.
- CLI phải tôn trọng mức cách ly khi chạy `check`.

## File dùng chung
Các file sau có nhiều agent cùng sửa: go/module/plugin.go, go/internal/plugins/**, go/internal/platform/pluginiso/**, api/core.openapi.yaml, DECISIONS, plugins.md.
- Hợp đồng chung do R1 viết, ở mục "R" trong plugin-contract.md. R1 viết mục này trước, rồi báo cho "main".
- Mỗi lần sửa chỉ sửa đoạn nhỏ, và đọc lại file ngay trước khi sửa.

## Hoàn thành khi
Tất cả các mục sau đều sạch:
- go test (`./... ../examples/... ../plugins/...`);
- golangci;
- promtool;
- helm lint;
- Spectral cùng rules test;
- plugin-check và plugin-test;
- `npm run build` và `npm run verify` trong web;
- e2e mock và e2e thật;
- `docker build`.

Ghi tiến độ vào docs/progress/<agent>.md. Đặt tên test theo mẫu TestR_<n>_*. Báo cáo cuối viết bằng tiếng Việt, tối đa 12 dòng, gửi một lần.
