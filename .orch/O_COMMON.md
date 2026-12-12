# Luật đợt O: xác minh và sửa theo bản đánh giá số 5 (API và giao diện/UX)

Áp dụng .orch/L_COMMON.md, trừ phần riêng của đợt L. Tóm tắt:
- Go chạy qua docker.
- Không commit.
- Không sửa tay code sinh.

## Đầu vào
- docs/review-ext/EXTERNAL-5.md: bản đánh giá, **chưa xác minh**.
- Spec: docs/spec.txt.
- Mockup: "Mockup giao diện chuẩn webkit.html".
- Các quyết định đã chốt: docs/DECISIONS.md.

## Quyết định của người dùng
API chỉ dùng tiếng Anh. Các trường `title`, `detail` và `errors[].message` không đổi theo Accept-Language. UI tự dịch dựa trên `code` cùng pointer hoặc parameter.

## Cách làm từng mục
Mở code để xác minh trước, vì đợt N vừa sửa nhiều chỗ. Gán một trong bốn kết luận:

| Kết luận | Việc phải làm |
|---|---|
| ĐÚNG | Sửa theo spec, kèm test tên `TestO_<mã>` (Go) hoặc vitest |
| SAI | Ghi bằng chứng (file:dòng) |
| MỘT PHẦN | Sửa phần đúng |
| ĐÃ SỬA TRƯỚC | Ghi bằng chứng (file:dòng) |

Ghi kết luận từng mục vào docs/review-ext/O<n>.md.

## Môi trường
- Soak test đang chạy trên DB `webkit_soak`, cổng 28080/29090. Không được đụng vào.
- N5 còn đang sửa .github/**, tools/contract, go/testkit (ma trận vai trò), web/package.json và package.json của các gói, web/.changeset.
- Sửa các file trên thì chỉ sửa từng đoạn nhỏ và đọc lại file ngay trước khi sửa.

## Phân công
| Agent | Phạm vi | DB | Dải migration |
|---|---|---|---|
| O1 | Phần 1 (API) toàn bộ: B1–B5, C, D phía server | webkit_o1 | 202612171000–1099 |
| O2 | Hiển thị lỗi phía client theo `code`; i18n (mục C4 của phần 2); client.ts "Network error" | webkit_o2 | — |
| O3 | Phần 2 A, B: template, HubPage, bố cục, phân quyền trang, breadcrumb, lỗi hiển thị | webkit_o3 | — |
| O4 | Phần 2 C1–C3: DataTable, Dialog, xác nhận xoá, các luồng thao tác, Ctrl+K, Inbox, mobile | webkit_o4 | — |

O2, O3 và O4 cùng sửa web/packages/webkit-app và webkit-ui. Vì vậy:
- Chia file rõ ràng; trước khi sửa một file dùng chung thì đọc lại file.
- O3 sở hữu PageTemplates/AppShell/các trang hub.
- O4 sở hữu DataTable/Dialog/ConfirmDialog/GlobalSearch/Inbox/PersonalSettings.
- O2 sở hữu i18n/*, lib/mutationErrors.ts, DataStates (phần hiển thị lỗi) và api/client.ts.
- Nếu một chuỗi i18n mới cần thêm vào bundle mà O2 đang sửa, cứ thêm key, rồi kiểm lại bằng check:i18n.

## Hoàn thành khi
- `go test -p 1 -count=1 ./... ../examples/...` (chạy trong thư mục go/) pass.
- `make golangci` sạch.
- Spectral và `node --test api/spectral/rules.test.mjs` sạch.
- `cd web && npm run build && npm run verify` pass, bundle ≤ 152 KB.
- Storybook axe đạt.

Tiến độ ghi vào docs/progress/<agent>.md. Báo cáo cuối bằng tiếng Việt, tối đa 12 dòng, gửi một lần duy nhất. Báo cáo phải có số mục theo từng kết luận ĐÚNG / SAI / MỘT PHẦN / ĐÃ SỬA.
