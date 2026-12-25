# Khoảng trống plugin/core_api, xếp theo mức độ nghiêm trọng

Nguồn: `origin/master` 849c15f. Phase 0, chỉ đọc mã. Nhãn: **[XÁC NHẬN]** đọc thẳng từ mã (có file:dòng);
**[GIẢ THUYẾT]** suy luận hoặc dựa trên phép đo trước, chưa chạy lại. "Agent" là người sở hữu trong plan v2 §12.
Mức: Cao = chặn thiết kế plan v2 hoặc mở quyền ngoài ý định; Trung bình = sai lệch/rủi ro vận hành; Thấp = tài liệu, dọn dẹp.

**Trạng thái sau PR-04/PR-05 (nhánh `feat/core-api-grants`, migration `202612261000_core_api_grants.sql`):**
G1 đóng (EXECUTE theo capability của manifest và duyệt, catalog `grant: capability`); G2 và G12 đóng (managed và external
cùng chạy `core.plugin_core_api_apply` rồi `verifyCoreAPI` trên mọi đối tượng core_api, kể cả PUBLIC); G3 đóng (role
`webkit_plugin_*` thiếu dòng `plugin_grants` đọc 0 dòng, mất mọi quyền core_api; "thiếu dòng `core.plugins`" giữ nguyên
có chủ ý, có test); G14 có test (`TestPR05_LifecycleMatrix`); G16: EXECUTE gỡ ngay khi duyệt thu hẹp, SELECT view gỡ khi
manifest thu hẹp (duyệt view vẫn là cổng theo dòng); G17: duyệt trên UI cấp lại EXECUTE ngay (trong giới hạn
`plugin_grants`). Chi tiết: `plugin-access-matrix.md`, `docs/guides/plugin-isolation.md`.

Quyết định còn mở và việc còn tồn sau các PR của plan v2: `v2-open-decisions.md`.

## Cao

### G1. Không có cơ chế cấp hàm theo capability; mọi hàm trong `coreAPIFuncs` cấp cho mọi plugin role [XÁC NHẬN]
- `pluginiso/provision.go:303` `GRANT EXECUTE ON FUNCTION <coreAPIFuncs> TO <role>` không phụ thuộc manifest; danh sách ở `provision.go:317-321`.
- Hiện vô hại vì cả 4 hàm tự kiểm quyền bằng `core.plugin_caller()` (`202612231005:30-53`). Hàm tìm kiếm mới (plan v2 §4.2) không có kiểm tra
  kiểu này, nên thêm vào `coreAPIFuncs` là cấp cho tất cả plugin (đúng cảnh báo plan §3.1).
- Việc cần: danh sách hàm theo capability, cấp theo manifest, kiểm ở cả hai chế độ provisioning. Agent 03/04.

### G2. Managed và external không nhất quán về EXECUTE thừa [XÁC NHẬN]
- external: kiểm và báo "EXECUTE on undeclared" kể cả qua PUBLIC (`external.go:166-179`). managed: không REVOKE, không kiểm (`provision.go:288-314`,
  `verifyIsolation` chỉ nhìn schema `core`: `provision.go:403-429`).
- Hàm core_api tạo bởi role khác role chạy migration không chịu `ALTER DEFAULT PRIVILEGES` (`202612201100:16`) và có thể mặc định PUBLIC-executable
  [GIẢ THUYẾT, phụ thuộc cấu hình role]. Plan §16 yêu cầu "managed và external nhất quán". Agent 04.

### G3. `plugin_may_read` mở hoàn toàn khi role không có dòng `core.plugin_grants` [XÁC NHẬN từ mã; khả năng khai thác là GIẢ THUYẾT]
- `202612231005:62`: `WHEN g.plugin_id IS NULL THEN true` (nhánh dành cho role lõi). Role plugin còn SELECT trên view nhưng mất dòng `plugin_grants`
  sẽ đọc mọi view mình được GRANT, không giới hạn duyệt/trạng thái.
- Runbook hướng dẫn gỡ plugin: `DELETE FROM core.plugin_grants ...; DROP ROLE ...` (`docs/runbook.md:56`), và message của `provision.go:257-258`
  cũng khuyên xoá dòng cũ. Một role mồ côi giữ mật khẩu và SELECT là điều kiện cần. Chưa có test cho "thiếu `plugin_grants`" (plan §9.2 đòi test).
- Việc cần: phân biệt role lõi với role plugin (vd theo tiền tố `webkit_plugin_` hoặc bảng role lõi) và fail-closed; thêm test. Agent 04/12.

### G4. Danh sách đối tượng core_api viết tay ở 11 nơi, không có test chống lệch [XÁC NHẬN]
- Xem `core-api-current-state.md` mục 4. Đặc biệt: danh sách nghĩa vụ hard-code ở `202612231005:66`; `CoreViews` ở `names.go:45-47`;
  `plugin_may_read('<tên>')` lặp trong từng view. Chỉ có một test đếm view stats (`core_datasets_db_test.go:222-229`).
- Một view mới thiếu `plugin_may_read` hoặc tên sai chính tả sẽ lọt mà không CI nào bắt. Quên thêm vào `CoreViews` -> `Provision` từ chối ở runtime migrate, không phải CI (`provision.go:83-87`).
- Việc cần: catalog là nguồn duy nhất + contract test so khớp DB (`pg_views`, `pg_proc`), Go, schema, docs. Agent 03/11.

### G5. SDK không có Directory; `Deps.Users` chỉ Get/GetMany và tự từ chối nếu thiếu 2 view cụ thể [XÁC NHẬN]
- `go/module/deps.go:164-167` (chỉ `Get`, `GetMany`); `pluginiso/deps.go:116-129`: khai `users_directory` mà không khai `users_public`/`users_contact` vẫn
  `PermissionError`; `GetMany` không giới hạn kích thước (`deps.go:147-169`); `module.User.Locale/Version` không bao giờ được điền (`module/deps.go:155-162`).
- Nhóm/thành viên không có API Go; plugin phải viết SQL thô. Plan §5. Agent 05/07.

## Trung bình

### G6. View thống kê không prune partition audit [XÁC NHẬN cấu trúc; kế hoạch thực thi là GIẢ THUYẾT]
- `stats_audit_daily` và `stats_logins_daily` nhóm theo biểu thức `(occurred_at AT TIME ZONE 'UTC')::date` và không lộ `occurred_at`
  (`202612231203:12-25`); `core.audit_events` partition theo `occurred_at` (`202612010004_audit.sql:29`). Bộ lọc theo `day` của plugin không chuyển được
  thành điều kiện partition. Dataset lõi làm đúng (lọc thô `a.occurred_at >= .. AND < ..`: `platform/dataset/dataset.go:104`, `core_datasets.go:13-16`).
- Không có consumer nào của 5 view stats trong repo ngoài test (`grep stats_` chỉ ra `plugin_approval_security_test.go:410`, `core_datasets_db_test.go`), nên có thể thay bằng dataset/hàm theo khoảng thời gian
  hoặc loại bỏ (PR-16). Agent 02 đo, Agent 06 quyết định.
- PR-09 (Agent 06): `core_api.stats_audit_range` / `stats_logins_range` (migration `202612271100`) lọc `occurred_at` thô trước khi
  nhóm, nên chỉ đọc partition của khoảng; hai view giữ nguyên cho giai đoạn chuyển đổi, kế hoạch deprecate ở
  `docs/guides/reporting.md` §3. Số đo trước/sau: `tools/core-api-bench/baselines/standard-pr09/summary.md`.

### G7. JOIN/ILIKE/keyset qua view `security_barrier` có thể seq-scan `core.users` [GIẢ THUYẾT]
- Index có sẵn (`users_name_trgm` gin, `users_name_sort_idx (lower(name), id)`: `202612211000:53-54`, `202612111350:5`) nhưng toán tử không leakproof không
  xuống được dưới rào bảo mật. Đã có phép đo trước (không được chạy lại ở đây). Cần EXPLAIN trước khi đổi thiết kế (plan §8.3, "không xoá security_barrier hàng loạt"). Agent 02/05.

### G8. Approval hash chưa chuẩn hoá theo "quyền hiệu lực" như plan §2.2 yêu cầu [XÁC NHẬN]
- `isolation`, `approval_mode`, `tier` hash theo giá trị như viết (`go/module/plugin.go:547`), nên `tier: standard` tường minh khác hash với bỏ trống dù hiệu lực như nhau.
- Toàn bộ `limits` nằm trong hash (`plugin.go:524,547`): chỉnh `timeout` cũng đưa plugin vào `pending_approval`.
- `Canonical()` không chuẩn hoá `MCPTools` (`plugin.go:462-474`), còn snapshot CLI sort mọi mảng (`tools/webkit-plugin/lib/gen.mjs:132-134`): plugin khai `mcp_tools`
  không theo thứ tự sort sẽ không bao giờ khớp snapshot git [XÁC NHẬN logic; chưa tái hiện vì chưa plugin nào dùng `mcp_tools`].
- `core.plugins.approved_capabilities` không lưu các trường ngoài capabilities (`plugins.go:508`, `api.go:524`), nên SQL không thể thu hẹp theo `limits`/`isolation` đã duyệt.
- Plan §2.2 đòi: hash trên tập quyền hiệu lực chuẩn hoá; đổi tên/thứ tự không phải review lại; manifest cũ giữ nguyên hash. Cần thiết kế tương thích (Agent 08, PR-06).

### G9. Tài liệu sai/thiếu [XÁC NHẬN]
- `docs/guides/plugin-isolation.md:214` "five `core_api` functions", mã có 4 (`provision.go:317-321`), và dòng 146 của chính file này nói "four".
- `plugin-isolation.md:227-231` mục "core_api > Views" chỉ liệt kê 4 view; mã có 11 (dòng 123-126 liệt kê phần còn lại ở chỗ khác). Dòng 3 liệt kê migration không đủ
  (thiếu 202612231005, 231203, 231204...).
- `docs/guides/plugins.md:54` chỉ nêu 4 view trong `core_read`. `docs/plans/plugin-contract.md:501` nói "`pluginiso.CoreViews` is the single list" (không đúng, xem G4).
- Thiếu: hướng dẫn khi nào JOIN trực tiếp và khi nào lấy danh sách id trước (plan §4.1); không tài liệu nào nói 5 view stats chưa có consumer;
  không tài liệu nào nêu rõ `plugin_may_read` thiếu-`plugin_grants` = true (G3).
- Việc cần: sinh tài liệu từ catalog. Agent 03/12.

### G10. Hai kiểm tra SQL của CLI và Go không đồng nhất cho `core_api` trong migration [XÁC NHẬN]
- CLI `scanSql` cho phép `core_api.*` (test khẳng định: `tools/webkit-plugin/test/p6.test.mjs:67`; regex chỉ bắt `core.`: `lib/check.mjs:132`) và quét cả
  `backend/migrations` (`check.mjs:404`). Go guard từ chối mọi tham chiếu `core_api.*` trong migration (`go/internal/migrations/guard_plugin.go:222`).
- Hệ quả: `webkit-plugin check` xanh, nhưng `server migrate` fail. Thông điệp `check.mjs:132` ("use core_api views") và `new.mjs:85` làm dễ hiểu nhầm. Agent 09/10.

### G11. Lint manifest không biết danh sách view; lỗi `core_read` chỉ lộ ở migrate [XÁC NHẬN]
- `plugin.schema.json:276-283` chỉ regex; `PluginManifest.Validate` không kiểm `core_read` (`plugin.go:268-376`); chỉ `Grants.validate` kiểm (`provision.go:83-87`).
  Gõ nhầm `users_publc` qua `check`, qua build, qua startup, chỉ chết ở migrate job. Agent 03/09.

### G12. `verifyExternal` chỉ kiểm view trong `CoreViews` [XÁC NHẬN]
- `external.go:180-192`. Một view mới ngoài `CoreViews` mà role còn SELECT (hoặc PUBLIC) không bị phát hiện ở chế độ external. Liên quan G4. Agent 04.

### G13. Phân loại rủi ro chưa phản ánh: chỉ `users_contact` được gắn nhãn PII [XÁC NHẬN]
- `capabilities.tsx:72`. `group_members_public` (ai thuộc nhóm nào) và 5 view stats (toàn hệ thống, nhiều module; `docs/guides/reporting.md:142`) không có nhãn L2/L3 trong UI duyệt. Plan §3.3. Agent 03/08.

## Thấp

### G14. Nhóm "nghĩa vụ" của `plugin_may_read` hard-code, và chưa có test cho "thiếu `core.plugins`"/bootstrap [XÁC NHẬN]
- `202612231005:63` (nhánh `p.id IS NULL` dùng toàn bộ `core_read` đã cấp, không thu hẹp) đúng theo thiết kế "lần đầu khởi động duyệt theo deploy", nhưng plan §9.2 đòi test riêng.
  Test hiện có: `TestR_1_InactivePluginKeepsObligationsOnly` (`go/webkit/plugin_approval_security_test.go:405`), `TestR_1_EmptyApprovalWithholdsEverything`. Agent 04/12.

### G15. `stats_*` và `group_member_counts` không có consumer; thiết kế lại hay loại bỏ chưa được quyết [XÁC NHẬN không có consumer]
- Xem G6. Giữ chúng tốn bảo trì (11 nơi liệt kê) mà không có lợi ích đo được. Agent 06 (PR-09, PR-16).
- PR-09: quyết định cho từng view (giữ `stats_users_by_status`, `stats_jobs`, `stats_plugins`: view = bảng gốc; thay hai view
  audit bằng hàm theo khoảng) ở `docs/guides/reporting.md` §3 và `plugin-access-matrix.md`.

### G16. Thu hồi quyền không gỡ SELECT ngay [XÁC NHẬN cơ chế; tác động nhỏ]
- Bỏ view khỏi manifest + duyệt lại: SQL trả 0 dòng ngay (`plugin_approved_list`), nhưng `GRANT SELECT` chỉ bị gỡ ở lần `Provision` sau (`provision.go:301`). Defense in depth vẫn đúng.
  Plan §16: "Thu hồi capability được kiểm chứng ở cả Go và SQL" cần test cụ thể. Agent 12.

### G17. Duyệt UI một `core_read` mới không tự cấp SELECT [GIẢ THUYẾT]
- `GRANT SELECT` chỉ do migrate job (`provision.go:305-307`); `handleApprove` chỉ cập nhật `core.plugins` (`api.go:524-528`). Vì thay manifest cần build + migrate mới, đường UI-only hầu như không xảy ra.

### G18. CI chưa có cổng hiệu năng/EXPLAIN cho core_api [XÁC NHẬN]
- `.github/workflows/ci.yml`: job Go test (169-215) chạy PG16 nhưng không có bước EXPLAIN/benchmark; `tools/perf` chạy tay. Plan §11. Agent 02/11.

## Mâu thuẫn giữa plan v2 và mã

1. §9.2 có hàng "Revoked" như một trạng thái vòng đời. Mã không có trạng thái này (`202612201000_plugins.sql:11-12`); đồng thời bảng plan thiếu trạng thái `failed` (có trong mã, hành vi giống disabled).
2. §2.2: "Approval hash tính trên tập quyền hiệu lực đã chuẩn hóa" và §3.3 "phê duyệt theo rủi ro". Hiện hash gần như nguyên văn manifest cộng cả `limits`, `tier`... (G8); đây là kết quả có chủ ý của PLUGIN-SECURITY-REVIEW M1 (`docs/internal/review-ext/PLUGIN-SECURITY-REVIEW.md:107`), nên thu hẹp hash là thay đổi hành vi bảo mật cần quyết định rõ, không chỉ là refactor.
3. §4.4 đề xuất tạo `stats_audit_range`/`stats_logins_range`. Dataset lõi đã thoả các yêu cầu (UTC, mặc định 30 ngày, tối đa 366, `[from,to)`, lọc trên `occurred_at`:
   `core_datasets.go:95-116`, `dataset.go:104`); khoảng trống thật là đường **không có actor** (job nền), vì `Deps.Datasets` cần actor (`reporting.go:4-7`).
4. §3.1 nói danh sách "được quản lý ở nhiều nơi": đúng nhưng nhẹ; có 11 nơi (G4), và `docs/plans/plugin-contract.md:501` còn khẳng định `CoreViews` là danh sách duy nhất.
5. §12 Agent 01 nhắc "approval hash trong CLI": CLI không tính approval hash, chỉ xuất snapshot `plugins.capabilities.json`; Go tính hash (`approval.go:24-45`). `plugins.lock` là hash cây nguồn, tự làm mới với plugin `local` (`lock.mjs:63`), không phải hash quyền.

## Giả thuyết chưa xác minh (tổng hợp)

- H1 (G6, G7): kế hoạch thực thi seq-scan/không prune partition. Cần EXPLAIN (Agent 02).
- H2 (G2): hàm core_api do role khác tạo có thể PUBLIC-executable. Cần kiểm trên PG thật.
- H3 (G3): khả năng khai thác role mồ côi (còn mật khẩu và SELECT) ngoài môi trường test. Cần thử bằng DB (Agent 04).
- H4 (G8): `mcp_tools` không sort gây lệch hash. Cần fixture manifest có `mcp_tools` không sort.
- H5 (G17): approve UI không kèm GRANT.
- H6: `(SELECT core.plugin_may_read(...))` chạy một lần mỗi câu lệnh (InitPlan), chưa đo.
