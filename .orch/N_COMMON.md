# Luật đợt N: đóng các vấn đề còn lại theo COMPLIANCE v5

Áp dụng .orch/L_COMMON.md, trừ phần riêng của đợt L:
- Go chạy qua docker.
- Không commit.
- Không sửa tay code sinh ra.
- Package public mới phải vào allow-list của apisurface.

## Đầu vào
- Bảng gap: docs/COMPLIANCE.md (v5), mục (b), lỗ hổng #1–#14. Mục #15 object_lock bị hoãn: không làm.
- Spec: docs/spec.txt.
- Các quyết định đã chốt: docs/DECISIONS.md.
- Lưu ý: commit `aa0a721` đã khai kiểu cho phần cài đặt hệ thống. Form cài đặt hệ thống đã dùng zod sinh ra.

## Ràng buộc môi trường
Một soak test đang chạy trên DB `webkit_soak`, cổng 28080/29090, thư mục .orch/soak. Không đụng vào ba thứ này. Không chạy k6 hay các bài tải nặng trong lúc soak test chưa xong.

## Bảng phân công
| Agent | Mục | DB test | Dải migration |
|---|---|---|---|
| N1 | #1, #2, #4 (A65 đếm chung), #11 | webkit_n1 | 202612161000–1099 |
| N2 | #5 (access log), #6 (CSV purge), #12 (IAM-11), #14 (OPS-03/08) | webkit_n2 | 202612161100–1199 |
| N3 | #7 (Deprecation/Sunset), #13 (304, fields/expand, thông điệp reqvalidate theo locale), #3 (enforce một phần ở production + cảnh báo trên trang Hệ thống), #8 (server/strict) | webkit_n3 | 202612161200–1299 |
| N4 | #10 (UI-07/UI-01/UI-05), test k4 Export CSV lỗi trên Node 22 | webkit_n4 | — |
| N5 | #9 (schemathesis bắt buộc, ma trận vai trò × endpoint), changesets trong CI, npm audit cho dev tooling, metadata publish của các gói npm (`files`/`publishConfig`/`repository`; chỉ chuẩn bị, KHÔNG publish) | webkit_n5 | — |

## Vùng sửa của từng agent
- **N1:** go/platform/batch, go/internal/core/audit, iam (groups), sso (scim, mapping IdP), cmd create-admin (đếm counter), go/internal/platform/ratelimit, go/internal/platform/log.
- **N2:** go/internal/platform/middleware (access log), go/internal/core/auth (actor holder), dataio (purge), auth/iam (token không dùng), go/platform/config (migrate.on_start), deploy/helm (dashboard SLO).
  - Phía web: phần danh sách token lâu không dùng trên trang Hệ thống. N3 cũng sửa trang này, nên chỉ sửa từng đoạn nhỏ và đọc lại file trước mỗi lần sửa.
- **N3:** go/internal/platform/reqvalidate, go/platform/etag, go/webkit (router, middleware deprecation), go/platform/pagination (fields/expand nếu cần), api/*.yaml, go/api.
  - Phía web: chỉ phần cảnh báo cấu hình nới lỏng trên trang Hệ thống.
- **N4:** chỉ web/packages/** (UI). Nếu cần thêm khoá `sidebar_collapsed` vào /me/preferences thì sửa spec bằng một Edit nhỏ, kèm handler Go nhỏ trong me/preferences.
- **N5:** .github/**, tools/contract/**, go/testkit (ma trận), web/package.json, package.json của các gói, web/.changeset.
  - Nâng version dev dependency phải pin chính xác, và phải là version phát hành ít nhất 2 tuần trước.
  - Không đổi dependency dùng lúc chạy, trừ khi bắt buộc.

## File dùng chung
Các file nhiều agent cùng sửa: api/core.openapi.yaml, docs/DECISIONS.md, deploy/helm/webkit/values.yaml, web/packages/webkit-app/src/pages/admin/AdminSystemPage.tsx, web/package.json.
- Chỉ sửa từng đoạn nhỏ bằng Edit.
- Đọc lại file ngay trước khi sửa.
- Sửa spec xong thì chạy `make gen-api` và `cd web && npm run gen:api`.
- Khi sửa spec, thêm một mục x-changelog.

## Hoàn thành khi
Toàn bộ các lệnh sau sạch:
- `go test -p 1 -count=1 ./... ../examples/...` (chạy trong thư mục go/)
- `make golangci`
- `make promtool`
- Spectral và `node --test api/spectral/rules.test.mjs`
- `cd web && npm run build && npm run verify`
- `helm lint`, nếu có sửa Helm

Ghi tiến độ vào docs/progress/<agent>.md. Đặt tên test theo dạng TestN_<mục>_*. Báo cáo cuối bằng tiếng Việt, tối đa 10 dòng, gửi đúng một lần.
