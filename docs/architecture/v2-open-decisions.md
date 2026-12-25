# Plan v2: quyết định còn mở và việc còn tồn

Ghi lại các câu hỏi cần chủ dự án quyết và các hạn chế đã biết khi thực hiện plan v2 (Plugin Platform & Core API V2),
cập nhật tới PR-13 (2026-12-18). Mỗi mục ghi: hiện trạng, lựa chọn đang áp dụng, việc cần làm khi quyết. Khi một mục
được quyết hoặc xử lý, chuyển nó sang `docs/DECISIONS.md` (nếu là quyết định) hoặc xoá khỏi đây trong cùng PR.

Liên quan: `plugin-gap-analysis.md` (G1–G18), `plugin-access-matrix.md`, `docs/guides/plugin-isolation.md`,
`docs/guides/plugin-security-rules.md`, `docs/guides/core-api/directory.md`.

## A. Cần chủ dự án quyết

Các mục này động tới ranh giới tin cậy hoặc hợp đồng công khai, nên chưa làm. Lựa chọn hiện tại là lựa chọn bảo thủ.

### A1. Quyền SELECT trên view core_api theo manifest hay theo bản duyệt (PR-04)

**Đã quyết (2026-12-18):** giữ SELECT theo manifest đã provision và cổng dòng `core.plugin_may_read`; SDK phân biệt permission denied với kết quả rỗng. Đã làm (PR-15A): SDK trả `*module.PermissionError` (không bao giờ trang rỗng) khi thiếu quyền hiệu lực; thêm `Deps.Capabilities.Has`/`Require`. Bằng chứng: `TestPR10_PreCheckSendsNothing`, `TestPR10_DirectorySDKAsPluginRole` (`checkAll`), `TestA3_TrustedDirectoryParity` (nhánh "none"/"users_public"), `TestA1_SealedCapabilities`, `TestA1_CapabilitiesHas`, `TestPR03_InventoryApprovalHashUnchanged`.

- **Hiện tại:** SELECT theo manifest đã provision. Bản duyệt chỉ là cổng theo dòng (`core.plugin_may_read`): plugin chưa
  duyệt đọc view nhận 0 dòng. EXECUTE trên hàm thì đã theo bản duyệt.
- **Phương án khác:** SELECT theo bản duyệt (một dòng trong `core.plugin_core_api_allowed`). Hệ quả: plugin trusted
  chưa duyệt bị 42501 ngay trong `Init` và chuyển sang `failed` thay vì `pending_approval`
  (`TestR_1_UnapprovedTrustedInitHasNoCapability`).
- **Cần quyết:** giữ như hiện tại, hay đổi và sửa lại vòng đời khởi động.

### A2. Plugin chưa có dòng `core.plugins` (lần khởi động đầu) — đã quyết, đã làm phần chính (PR-14B)

- **Đã làm:** chủ dự án chọn siết (`docs/DECISIONS.md`, mục "v2 A2"). Lõi resolve, ghi và đối chiếu quyền DB cho bản
  duyệt của mọi plugin trước `Init` đầu tiên (`plugins.Manager.Prepare`), `plugins.Sync` thành bước finalize sau `Init`.
  Thiếu dòng `core.plugins` không còn được gì (migration `202612281000`). Bằng chứng: `TestA2_BootstrapLifecycle`,
  `TestA2_ConcurrentPrepare`, `TestA2_UnapprovedTrustedPendingBeforeInit`, `TestA2_GitApprovedFirstInstallAndMissingRow`,
  `TestPR05_LifecycleMatrix` (hàng "no core.plugins row"), `TestR_1_EmptyApprovalWithholdsEverything`.
- **A2.1 — đã quyết (2026-12-18, chủ dự án), đã làm (R-04, `docs/DECISIONS.md` "R-04"):** lần cài đầu chỉ được duyệt
  bởi mục khớp trong `plugins.capabilities.json` (`approval_mode: git`). Plugin `isolated` không có mục khớp (hoặc
  `approval_mode: ui`) vào `pending_approval`, không có quyền nào, cho tới khi super admin duyệt trong UI; plugin
  `trusted` luôn cần snapshot (UI vẫn từ chối, như R1). Công tắc `plugins.approval.dev_auto_approve` (mặc định false,
  production từ chối khởi động) trả lại việc deploy duyệt lần cài đầu của plugin `isolated` cho dev/harness. Bản duyệt
  đã có giữ nguyên qua nâng cấp (không đổi hash thì không duyệt lại; mở rộng thì chờ duyệt như trước); không migration.
  Bằng chứng: `TestR04_FirstInstallApproval` (không snapshot ⇒ pending, rồi duyệt UI ⇒ active, khởi động lại giữ bản
  duyệt; snapshot khớp ⇒ active; dev switch ⇒ active; trusted với dev switch vẫn pending; production + switch ⇒ Build
  lỗi).

### A3. Directory SDK cho plugin trusted (PR-10)

**Đã quyết (2026-12-18):** Directory SDK cho trusted qua adapter dùng core repository và quyền hiện có, không mở thêm quyền role ứng dụng. Đã làm (PR-15A): `Builder.BuildTrusted` nối `DirectorySDK{Direct: true}` đọc `core.users/groups/group_members` trên role core, cùng câu truy vấn, giới hạn và lỗi với hàm `core_api`; không migration, không GRANT (`noCoreAPI` trong `TestA3_TrustedDirectoryParity` không cho câu lệnh nào chứa `core_api`). Hợp đồng chạy trên cả hai adapter: `TestA3_TrustedDirectoryParity` (cùng kết quả, cùng lỗi, cùng con trỏ), `TestA3_BuildTrustedWiresDirectory`. `CoreStats` cho trusted: chưa làm (hàm thống kê từ chối role core). Kèm B2: phân trang đọc trước một dòng, `TestB2_PaginationEdges` (0, 1, 49, 50, 51, 99, 100, 101 dòng) và `TestB2_PagedLookAhead`.

- **Trước PR-15A:** không có. `Deps.Directory` rỗng (`Available()` = false), `Deps.CoreStats` = nil; plugin trusted đọc
  `core.*` bằng SQL như module core. Nay `Available()` = true cho plugin trusted, `CoreStats` vẫn nil.
- **Lý do:** các hàm core_api thuộc role migrate, role app không có quyền trên schema core_api khi tách role; các hàm
  thống kê từ chối role core.
- **Đã giải:** không cần EXECUTE cho role app, vì adapter đọc `core.*` trực tiếp thay vì gọi hàm `core_api`.

### A4. Integration profile (PR-13, thiết kế trong `docs/guides/plugin-security-rules.md`)

**Đã quyết (2026-12-18):** hỗ trợ integration profile; đổi đích, port, private access hoặc tăng quyền xác thực thì duyệt lại; cho `allow_private` theo integration; rotation secret không cần duyệt lại. **Đã làm: PR-16A** (`feat/integration-policy`).

Bằng chứng (PR-16A):
- Manifest: `capabilities.integrations` (`go/module/plugin.go`, `tools/webkit-plugin/lib/capabilities.mjs`, schema), trong
  approval hash, bỏ qua khi rỗng (hash inventory không đổi; fixture `profiles/integrations.yaml` khoá parity Go/CLI).
- Cấu hình: `webkit.yaml plugins.integrations.<id>` decode chặt (`go/platform/config`), kiểm ở
  `plugins.PolicyFromConfig`: host DNS chính xác, `allow_private` bắt buộc kèm `allowed_cidrs` (không rộng hơn /8, IPv6
  /32), `secret_ref` là tên biến môi trường ngoài `WEBKIT_*` (trừ `WEBKIT_INTEGRATION_*`), giới hạn timeout/phản hồi.
- Duyệt riêng: bảng `core.plugin_integrations` (migration `202612281100`), `GET /integration-policies`,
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

**Đã quyết (2026-12-18):** giữ tương thích `os.MkdirTemp`; khuyến nghị `Deps.Workspace` (quota, TTL, cleanup) cho plugin mới. Đã làm (PR-16B): `Deps.Workspace` dựa trên `os.Root` (`go/internal/platform/workspace`), 0700, quota 256 MB đếm khi ghi/append/truncate/file đồng thời, TTL 1 giờ, dọn mỗi 10 phút bằng đồng hồ tiêm được, xoá khi disable/uninstall/trip/fail; không thêm `capabilities.workspace` (không đổi hash duyệt). `os.MkdirTemp` giữ nguyên. **Xong (PR-16C):** analyzer cảnh báo `workspace/prefer-deps-workspace` cho `os.MkdirTemp`/`os.CreateTemp` gọi trực tiếp (cảnh báo, không phải lỗi; `//webkit:allow <rule> <lý do>` để tắt; `os.MkdirTemp` vẫn hợp lệ). Bằng chứng: `TestPR16C_WorkspaceHint` + fixture `wshint`, số chẩn đoán fixture analyzer đã cập nhật có chủ ý (xem `docs/DECISIONS.md` 2026-12-18 PR-16C), `plugins/_dxfix` dùng `Deps.Workspace` (`TestExportCSVQuotaAndTTL`). Bằng chứng: `TestA5_*` (`go/internal/platform/workspace`: `ModesRoundTripAndPerPluginDir`, `PathTraversalAndSymlinkEscapeRefused`, `QuotaCountsCreateAppendTruncateAndConcurrentFiles`, `SweepTTLWithInjectedClock`, `RunSweepsOnEveryTick`, `DisableUninstallAndLeftoversRemoved`), `TestA5_SealedWorkspaceFollowsPluginState` (`go/internal/plugins`). Hướng dẫn: `docs/guides/plugins.md` mục Deps.Workspace, `docs/guides/plugin-dx-verification.md`.

`Deps.Workspace` dựa trên `os.Root`, có tiến trình dọn.

### A6. Vị trí bộ giả lập cho test plugin (PR-10)

**Đã quyết (2026-12-18):** tạo `go/module/moduletest`; giữ `go/testkit` cho integration test và wrapper tương thích cho API test hiện tại. Đã làm (PR-16B): `go/module/moduletest` (Directory, Capabilities, Datasets, Workspace, Clock, CoreStats, Kit `New(t)`); `testkit.NewDirectory/CoreStats/FoldName` là alias; X8 allow-list và `docs/guides/public-api.md` đã cập nhật; generator `new --crud` dùng moduletest. Bằng chứng: `TestA6_*` (`go/module/moduletest`, `go/testkit`), `go/internal/apisurface`, `dx-commands.test.mjs`. Bổ sung (PR-16C): `moduletest.Integrations` và `moduletest.Config` (lấy từ điểm vướng khi viết plugin fixture). Bằng chứng: `TestA6_IntegrationsDeclaredApprovedUnavailable`, `TestA6_ConfigMap`, `plugins/_dxfix` (`go test ./plugins/_dxfix/backend/`), `TestPR16C_dxfixture_gate`; bảng điểm vướng trong `docs/guides/plugin-dx-verification.md`.

- **Trước đó:** `go/testkit` (`testkit.NewDirectory()`, `testkit.CoreStats`). `testkit` kéo theo core, nặng nhưng chỉ
  dùng trong test.
- **Phương án khác:** package công khai nhẹ, ví dụ `go/module/moduletest`. Phải cập nhật allow-list X8
  (`go/internal/apisurface`), `docs/guides/public-api.md` và `docs/DECISIONS.md`.

### A7. Khi xoá `stats_audit_daily` / `stats_logins_daily` (PR-16)

**Đã quyết (2026-12-18):** chưa DROP hai view `stats_*`; tách logical capability khỏi tên SQL object, giữ alias; chỉ loại bỏ sau thời gian deprecation và kiểm tra consumer. Phía catalog: PR-15C; phía DB: PR-15E (xem dưới). **Nền tảng catalog xong trong PR-15C:** `logical_capabilities` (5 alias `reporting.*.aggregate`, `maps_to` các view `stats_*` hiện tại), `Catalog.ResolveLogical`, đóng băng ánh xạ trong `capability-catalog.json`, test `TestCoreAPILogicalCapabilities`; chưa nối vào `use`/manifest, chưa DROP VIEW. Lộ trình deprecation: `docs/guides/plugin-profiles.md`.

**Phía DB xong trong PR-15E** (migration `202612281400_core_api_function_signatures.sql`): quyền EXECUTE khai theo chữ ký
đầy đủ (`core.core_api_function_grants`), capability của hàm là mục `core_read` đã duyệt chứ không phải sự tồn tại của
view. Bằng chứng: `TestPR15E_LogicalCapabilityGrantsExactly` (mỗi alias `reporting.*.aggregate` cấp đúng view + chữ ký
hàm đọc theo `ResolveLogical`, không rộng hơn; đổi tên view trong transaction thì hàm `stats_*_range` vẫn giữ quyền).
Không có DROP VIEW.

- Hai hàm `stats_*_range` được cấp theo tên `core_read` của view chúng thay thế. Xoá view thì tên đó rời catalog và
  manifest còn khai nó sẽ không hợp lệ (phía SQL không còn phụ thuộc vào view, xem trên).
- **Cần quyết trong PR-16:** giữ tên làm capability không có view, hoặc cho hai hàm capability riêng kèm migration duyệt
  lại. Giữ hai view ở trạng thái deprecated thì không tốn gì.

### A8. Dataset lõi (`core.*`) chưa có trong catalog

**Đã quyết (2026-12-18):** bổ sung năm core datasets vào catalog, chia bundle `reporting.iam`, `reporting.security`, `reporting.operations`; giữ actor RBAC và scope, không âm thầm đổi quyền profile đã phát hành. Đang làm: PR-15C.

- **Xong (PR-15C):** `datasets:` trong catalog (5 dataset, L2, quyền, scope), bundle `reporting.iam/security/operations` trong `internal@2` (`standard@1`/`internal@1` không đổi, freeze test không cần ALLOW_BREAKING), `reporting.read` vẫn bị từ chối. Bằng chứng: `TestCoreDatasetsMatchCatalog`, `TestPluginDatasetsReadNeverExceedsActor`, `TestCoreAPIDatasetBundles`, fixture `reports_use/explicit` (parity Go/CLI), hash inventory không đổi.

## B. Hạn chế đã biết (có chủ ý, đã ghi tài liệu)

- **Tìm kiếm danh bạ (PR-07; B1 đã sửa ở PR-15B):** hàm search nay tìm theo tiền tố của tên hoặc của bất kỳ từ nào
  (`202612281300`, bảng hậu tố từ). Còn lại: thành viên nhóm không sắp theo tên (lấy theo id rồi lấy tên bằng `= ANY`);
  bỏ dấu không đổi ø, æ, ß; hai hàm vẫn đặt `enable_seqscan = off` và `enable_bitmapscan = off` ở mức hàm (khoản nợ:
  trên Large, planner mặc định cho cùng độ trễ với ba loại tìm kiếm tiền tố, chỉ chậm hơn ở tìm theo từ; kiểm lại khi
  lên PostgreSQL major mới). Bằng chứng (`baselines/search-audit-pr15b/report.md`, 500.000 người dùng, 50.000 nhóm):
  FTS 120-160 ms và pg_trgm 123 ms cho từ có vài nghìn ứng viên (recheck 7-27 µs/dòng), bảng hậu tố từ 5-13 ms; nhóm
  26,0 -> 7,3 ms p95, người dùng theo từ cuối 15,2 -> 10,2. Giá: +182 MB (bỏ `users_name_last_idx` -60 MB), tạo/đổi
  tên người dùng +230-240 µs. Chưa đạt: hai từ phổ biến liền nhau (`Văn An`) 16,4 ms p95 (ngân sách 15); từ phổ biến mà
  khớp dồn về cuối thứ tự tên có thể vượt ngưỡng đi bộ và lùi về bảng hậu tố (đúng, chậm hơn: 25-45 ms cho 13.000 khớp).
- **Phân trang SDK (PR-10):** trang đầy luôn trả `Next`, nên có thể có một trang rỗng cuối.
- **Thống kê audit theo khoảng (PR-09; B3 đã xử lý ở PR-15B):** ngân sách riêng 7 / 30 / 90 / 366 ngày = 150 / 300 / 800 /
  2.500 ms (p95, Large). Trước: 209 / 390 / 813 / 2.531 ms (partition chỉ có index không chứa đủ cột, đọc heap 640 byte/dòng).
  Sau `202612281310` (index phủ `(occurred_at) INCLUDE (module, action, result)` + chi phí song song ở mức hàm): 89 / 278 /
  560 / 2.437 ms. 366 ngày sát ngưỡng (máy tải 47); nếu vượt, làm bảng tổng hợp theo ngày (`audit_daily_summary`) như
  quyết định B3, chưa làm vì chưa cần. Index tốn 547 MB ở 10 triệu sự kiện, ghi audit không đổi đo được, build 20 giây
  dưới SHARE lock (công thức không khoá trong header migration). Planning 70 ms ở phiên mới (29 partition), 5-8 ms ở
  phiên đã ấm; không đổi.
- **Thu hồi quyền trong transaction đang mở (PR-05):** theo cache của PostgreSQL; chỉ ghi log trong test, không assert.
  Câu lệnh đầu tiên sau transaction nhận 42501.
- **Drill-down audit (B5, đã sửa ở PR-15D):** drill-down truyền đúng khoảng UTC `[from, to)` của bucket dưới dạng
  timestamp RFC 3339 (`from=2026-12-17T00:00:00.000Z`, `to=2026-12-17T23:59:59.999999Z`; cận trên của API là bao gồm nên
  `to` là micro giây cuối), trang audit nhận timestamp này và vẫn nhận `from`/`to` dạng ngày cũ (giờ địa phương, ý nghĩa
  không đổi). API `occurred_after/before` vốn đã nhận RFC 3339 nên spec không đổi. Thẻ dashboard có cột ngày hiện nhãn
  "UTC". Dataset UTC đã phát hành không đổi nghĩa. Bằng chứng: `drill.test.ts`, `base1.screens.test.tsx`. Chưa làm:
  aggregation theo múi giờ người dùng (theo quyết định, làm sau và tương thích ngược).

## C. Việc còn tồn

| Mục | Nguồn | Việc cần làm | Ai |
|---|---|---|---|
| Đã đo cỡ dữ liệu Large (2026-12-18, PR-14D): 500k user, 2M membership, 10M audit, 5M plugin record; xem `tools/core-api-bench/baselines/large/report.md` | PR-07, PR-09, PR-14D | Đạt ngân sách §8.1 cho tìm user theo tiền tố, directory, membership, tra cứu; **không đạt**: tìm group (p95 30,5 ms so với 15), tìm user theo từ cuối (15,1 so với 15), thống kê audit 7/30/90 ngày (235/316/980 ms so với 150/300/800; 366 ngày đạt: 2330 so với 2500); partition tháng chỉ có index `(action, occurred_at)` nên quét tuần tự cả partition. Chuyển PR-15B | Agent 11 / PR-15B |
| Hàm directory và stats vẫn `experimental` | PR-10 | Chuyển `stable` sau khi SDK đã dùng một bản phát hành | chủ catalog |
| `make core-api-compat BASE=<merge-base>` chưa chạy trong CI | PR-03 | Thêm vào CI | Agent 11 | **Xong (PR-14A): job `core-api-compat` trong `.github/workflows/ci.yml`; bằng chứng: `make core-api-compat BASE=origin/master` pass, catalog hỏng thì make exit 1**
| Lint chưa có "ghi dữ liệu mà không audit" | PR-13 | Cần thiết kế cùng bên audit; tĩnh sẽ báo nhầm nhiều | — |
| Lint chưa có "JOIN có thể chậm" | PR-13 | Cần EXPLAIN trên DB có dữ liệu mẫu (CI hiệu năng, PR-14) | Agent 11 |
| SQL trong chuỗi Go (`Deps.DB.Query("…")`) chưa lint | PR-13 | Có thể dùng lại `lintSql`; hiện role DB là lớp kiểm soát | — |
| `perf/n-plus-one` chỉ thấy vòng lặp trong cùng hàm | PR-13 | Ví dụ `plugins/inventory/backend/ext.go` `parseRow` không bị bắt | — |
| `check --skip <step>` bỏ được bước bảo mật khi chạy trên máy | PR-13 | CI chạy mọi bước và hiện `skipped`; cân nhắc cấm skip bước bảo mật | Agent 09 / 10 | **Xong (PR-14A): `webkit-plugin.mjs` từ chối bỏ bước bảo mật khi CI/GITHUB_ACTIONS; local in `PARTIAL CHECK`; test `PR14A_checkSkip` (cli.test.mjs)**
| Bảng `check` trong `docs/guides/plugins.md` còn ghi "`lo_*`", chưa link guide mới | PR-13 | Sửa khi merge PR CLI | người merge |
| Schema cho phép duration là số nguyên, Go (yaml.v3) từ chối | PR-06 | Thống nhất schema với Go | — | **Xong (PR-14A): schema chỉ nhận chuỗi; test `TestPR14A_durationIsAString` và `TestP_PR14A_ManifestDurationIsString`**
| `catalog.schema.json` giới hạn `personal_data`, loader Go không | PR-03 | Thống nhất | — | **Xong (PR-14A): Go dùng `PersonalDataKinds`, từ chối giá trị lạ/trùng; test `TestCoreAPIPersonalDataMatchesSchema`, `TestCoreAPICatalogRejectsBadEntries`**
| `make core-api-gen` chạy docker bằng root, file mới có thể thuộc root | PR-03 | Chạy với `--user` | — |
| `docs/plans/plugin-contract.md:501` vẫn ghi "`CoreViews` là danh sách duy nhất" | PR-03 | Sửa khi được phép sửa `docs/plans/` | chủ plan |
| `TestP_5_EvilPluginBlocked` thỉnh thoảng fail (assert metrics ở `evil_plugin_test.go:180`) | CI | Tìm nguyên nhân gốc | — |
| Gitleaks bắt nhầm tên DB có số sau "api-bench results:" | PR-07 | Đặt tên DB benchmark không có hậu tố số | Agent 11 |
| Quyền hàm `core_api` theo tên (`p.proname`): overload sẽ thừa hưởng EXECUTE | Review §5.1 | Cấp/thu/kiểm theo chữ ký đầy đủ | — | **Xong (PR-15E): `core.core_api_function_grants` (chữ ký → oid qua `to_regprocedure`), overload không khai báo không bao giờ được cấp và làm verify của migrate job fail; bằng chứng: `TestPR15E_OverloadNeverInheritsGrant` (overload trong `core_api` và cùng tên ở schema khác), `TestPR15E_UpgradeKeepsPrivileges` (dump quyền trước/sau migration giống hệt, 21 EXECUTE), `TestCoreAPICatalogGrantsMatchSQL` (catalog ↔ DB theo từng chữ ký)**
