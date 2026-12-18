# Plan v2: quyết định còn mở và việc còn tồn

Ghi lại các câu hỏi cần chủ dự án quyết và các hạn chế đã biết khi thực hiện plan v2 (Plugin Platform & Core API V2),
cập nhật tới PR-13 (2026-12-18). Mỗi mục ghi: hiện trạng, lựa chọn đang áp dụng, việc cần làm khi quyết. Khi một mục
được quyết hoặc xử lý, chuyển nó sang `docs/DECISIONS.md` (nếu là quyết định) hoặc xoá khỏi đây trong cùng PR.

Liên quan: `plugin-gap-analysis.md` (G1–G18), `plugin-access-matrix.md`, `docs/guides/plugin-isolation.md`,
`docs/guides/plugin-security-rules.md`, `docs/guides/core-api/directory.md`.

## A. Cần chủ dự án quyết

Các mục này động tới ranh giới tin cậy hoặc hợp đồng công khai, nên chưa làm. Lựa chọn hiện tại là lựa chọn bảo thủ.

### A1. Quyền SELECT trên view core_api theo manifest hay theo bản duyệt (PR-04)

**Đã quyết (2026-12-18):** giữ SELECT theo manifest đã provision và cổng dòng `core.plugin_may_read`; SDK phân biệt permission denied với kết quả rỗng. Đang làm: PR-15A (lỗi permission_denied của SDK, `Capabilities.Has`/`Require`).

- **Hiện tại:** SELECT theo manifest đã provision. Bản duyệt chỉ là cổng theo dòng (`core.plugin_may_read`): plugin chưa
  duyệt đọc view nhận 0 dòng. EXECUTE trên hàm thì đã theo bản duyệt.
- **Phương án khác:** SELECT theo bản duyệt (một dòng trong `core.plugin_core_api_allowed`). Hệ quả: plugin trusted
  chưa duyệt bị 42501 ngay trong `Init` và chuyển sang `failed` thay vì `pending_approval`
  (`TestR_1_UnapprovedTrustedInitHasNoCapability`).
- **Cần quyết:** giữ như hiện tại, hay đổi và sửa lại vòng đời khởi động.

### A2. Plugin chưa có dòng `core.plugins` (lần khởi động đầu) vẫn được phép như trước (PR-04, G3)

**Đã quyết (2026-12-18):** resolve và lưu approval trước `Plugin.Init`; không cấp quyền nghiệp vụ chỉ vì chưa có `core.plugins`. Đang làm: PR-14B.

- **Hiện tại:** `Init` chạy trước `plugins.Sync`, nên lúc đó chưa có dòng `core.plugins`; khi đó quyền đã provision áp
  dụng đầy đủ, kể cả `notify` và các view chỉ cho plugin active. Có test.
- **Cần quyết:** có siết không. Siết thì phải đổi thứ tự `Init` / `Sync`.

### A3. Directory SDK cho plugin trusted (PR-10)

**Đã quyết (2026-12-18):** Directory SDK cho trusted qua adapter dùng core repository và quyền hiện có, không mở thêm quyền role ứng dụng. Đang làm: PR-15A.

- **Hiện tại:** không có. `Deps.Directory` rỗng (`Available()` = false), `Deps.CoreStats` = nil; plugin trusted đọc
  `core.*` bằng SQL như module core.
- **Lý do:** các hàm core_api thuộc role migrate, role app không có quyền trên schema core_api khi tách role; các hàm
  thống kê từ chối role core.
- **Cần quyết:** nếu muốn có, phải có migration cấp EXECUTE cho role app (thay đổi quyền).

### A4. Integration profile (PR-13, thiết kế trong `docs/guides/plugin-security-rules.md`)

**Đã quyết (2026-12-18):** hỗ trợ integration profile; đổi đích, port, private access hoặc tăng quyền xác thực thì duyệt lại; cho `allow_private` theo integration; rotation secret không cần duyệt lại. **Đã làm: PR-16A** (`feat/integration-policy`).

Bằng chứng (PR-16A):
- Manifest: `capabilities.integrations` (`go/module/plugin.go`, `tools/webkit-plugin/lib/capabilities.mjs`, schema), trong
  approval hash, bỏ qua khi rỗng (hash inventory không đổi; fixture `profiles/integrations.yaml` khoá parity Go/CLI).
- Cấu hình: `webkit.yaml plugins.integrations.<id>` decode chặt (`go/platform/config`), kiểm ở
  `plugins.PolicyFromConfig`: host DNS chính xác, `allow_private` bắt buộc kèm `allowed_cidrs` (không rộng hơn /8, IPv6
  /32), `secret_ref` là tên biến môi trường ngoài `WEBKIT_*` (trừ `WEBKIT_INTEGRATION_*`), giới hạn timeout/phản hồi.
- Duyệt riêng: bảng `core.plugin_integrations` (migration `202612281000`), `GET /integration-policies`,
  `POST /integration-policies/{id}:approve` (super admin, phiên nâng cấp, `policy_hash` khớp, audit
  `plugin.integration_policy_approved`), NOTIFY `webkit_plugins`. Plugin dùng `EffectivePolicy` = giao của chính sách
  đã duyệt và cấu hình hiện tại (`TestA4_ChangeMatrix` phủ từng dòng ma trận A4.1; `TestA4_DBIntegrationPolicyApproval`).
- Transport (`pluginiso.NewIntegrationClient`, dùng lại egress): IP kiểm lúc dial và ở socket (CIDR, private,
  metadata, dải đặc biệt), redirect kiểm lại, credential do transport thêm chỉ cho đích trong policy, `resp.Request`
  không chứa credential, HTTPS mặc định (`TestA4_IntegrationTransport`).

`capabilities.integrations`, operator ánh xạ id sang host và secret trong `webkit.yaml`, dùng chung transport egress.

- **A4.1:** operator đổi host của một integration có bắt duyệt lại plugin dùng nó không? Nếu không, egress của mọi
  plugin dùng id đó âm thầm mở rộng.
- **A4.2:** có cho `allow_private` theo từng integration không? Nếu có, một id đã duyệt đi được vào mạng nội bộ.

### A5. Workspace riêng có quota cho plugin (PR-13, thiết kế trong cùng guide)

**Đã quyết (2026-12-18):** giữ tương thích `os.MkdirTemp`; khuyến nghị `Deps.Workspace` (quota, TTL, cleanup) cho plugin mới. Đang làm: PR-16B.

`capabilities.workspace` (quota, TTL), `Deps.Workspace` dựa trên `os.Root`, có tiến trình dọn.

- **Cần quyết:** khi có workspace, có giữ quyền dùng thư mục tạm hiện nay (`os.MkdirTemp`) không. Bỏ thì plugin đang
  dùng sẽ hỏng.

### A6. Vị trí bộ giả lập cho test plugin (PR-10)

**Đã quyết (2026-12-18):** tạo `go/module/moduletest`; giữ `go/testkit` cho integration test và wrapper tương thích cho API test hiện tại. Đang làm: PR-16B.

- **Hiện tại:** `go/testkit` (`testkit.NewDirectory()`, `testkit.CoreStats`). `testkit` kéo theo core, nặng nhưng chỉ
  dùng trong test.
- **Phương án khác:** package công khai nhẹ, ví dụ `go/module/moduletest`. Phải cập nhật allow-list X8
  (`go/internal/apisurface`), `docs/guides/public-api.md` và `docs/DECISIONS.md`.

### A7. Khi xoá `stats_audit_daily` / `stats_logins_daily` (PR-16)

**Đã quyết (2026-12-18):** chưa DROP hai view `stats_*`; tách logical capability khỏi tên SQL object, giữ alias; chỉ loại bỏ sau thời gian deprecation và kiểm tra consumer. Đang làm: PR-15E.

- Hai hàm `stats_*_range` được cấp theo tên `core_read` của view chúng thay thế. Xoá view thì tên đó rời catalog và
  manifest còn khai nó sẽ không hợp lệ.
- **Cần quyết trong PR-16:** giữ tên làm capability không có view, hoặc cho hai hàm capability riêng kèm migration duyệt
  lại. Giữ hai view ở trạng thái deprecated thì không tốn gì.

### A8. Dataset lõi (`core.*`) chưa có trong catalog

**Đã quyết (2026-12-18):** bổ sung năm core datasets vào catalog, chia bundle `reporting.iam`, `reporting.security`, `reporting.operations`; giữ actor RBAC và scope, không âm thầm đổi quyền profile đã phát hành. Đang làm: PR-15C.

- `datasets_read` của dataset lõi chưa có mức rủi ro, nên bundle `reporting.read` bị từ chối trong profile.
- **Cần làm:** thêm mục catalog (mức rủi ro, dữ liệu cá nhân) trước khi đưa vào profile.

## B. Hạn chế đã biết (có chủ ý, đã ghi tài liệu)

- **Tìm kiếm danh bạ (PR-07):** chưa tìm theo từ ở giữa tên ("Văn An"); thành viên nhóm không sắp theo tên (lấy theo id
  rồi lấy tên bằng `= ANY`); bỏ dấu không đổi ø, æ, ß. Hai hàm search đặt `enable_seqscan = off` và
  `enable_bitmapscan = off` ở mức hàm.
- **Phân trang SDK (PR-10):** trang đầy luôn trả `Next`, nên có thể có một trang rỗng cuối.
- **Thống kê 366 ngày (PR-09):** hàm không dùng được worker song song trong plpgsql, chậm khoảng 1,8 lần so với truy vấn
  bảng gốc (1,56 s). Có giới hạn khoảng ngày, không nằm trong mục tiêu.
- **Thu hồi quyền trong transaction đang mở (PR-05):** theo cache của PostgreSQL; chỉ ghi log trong test, không assert.
  Câu lệnh đầu tiên sau transaction nhận 42501.
- **Drill-down audit:** trang audit lọc theo ngày giờ địa phương, dataset gom theo ngày UTC.

## C. Việc còn tồn

| Mục | Nguồn | Việc cần làm | Ai |
|---|---|---|---|
| Chưa đo cỡ dữ liệu Large | PR-07, PR-09 | Chạy `tools/core-api-bench/run.sh large` cho các hàm mới | Agent 11 / 12 |
| Hàm directory và stats vẫn `experimental` | PR-10 | Chuyển `stable` sau khi SDK đã dùng một bản phát hành | chủ catalog |
| `make core-api-compat BASE=<merge-base>` chưa chạy trong CI | PR-03 | Thêm vào CI | Agent 11 |
| Lint chưa có "ghi dữ liệu mà không audit" | PR-13 | Cần thiết kế cùng bên audit; tĩnh sẽ báo nhầm nhiều | — |
| Lint chưa có "JOIN có thể chậm" | PR-13 | Cần EXPLAIN trên DB có dữ liệu mẫu (CI hiệu năng, PR-14) | Agent 11 |
| SQL trong chuỗi Go (`Deps.DB.Query("…")`) chưa lint | PR-13 | Có thể dùng lại `lintSql`; hiện role DB là lớp kiểm soát | — |
| `perf/n-plus-one` chỉ thấy vòng lặp trong cùng hàm | PR-13 | Ví dụ `plugins/inventory/backend/ext.go` `parseRow` không bị bắt | — |
| `check --skip <step>` bỏ được bước bảo mật khi chạy trên máy | PR-13 | CI chạy mọi bước và hiện `skipped`; cân nhắc cấm skip bước bảo mật | Agent 09 / 10 |
| Bảng `check` trong `docs/guides/plugins.md` còn ghi "`lo_*`", chưa link guide mới | PR-13 | Sửa khi merge PR CLI | người merge |
| Schema cho phép duration là số nguyên, Go (yaml.v3) từ chối | PR-06 | Thống nhất schema với Go | — |
| `catalog.schema.json` giới hạn `personal_data`, loader Go không | PR-03 | Thống nhất | — |
| `make core-api-gen` chạy docker bằng root, file mới có thể thuộc root | PR-03 | Chạy với `--user` | — |
| `docs/plans/plugin-contract.md:501` vẫn ghi "`CoreViews` là danh sách duy nhất" | PR-03 | Sửa khi được phép sửa `docs/plans/` | chủ plan |
| `TestP_5_EvilPluginBlocked` thỉnh thoảng fail (assert metrics ở `p5_evil_test.go:180`) | CI | Tìm nguyên nhân gốc | — |
| Gitleaks bắt nhầm tên DB có số sau "api-bench results:" | PR-07 | Đặt tên DB benchmark không có hậu tố số | Agent 11 |
