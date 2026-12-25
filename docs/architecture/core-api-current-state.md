# core_api: hiện trạng (audit Phase 0, PR-01)

Phạm vi: đọc mã trên `origin/master` (849c15f). Không sửa code, migration hay spec. Mọi dẫn chiếu có dạng `file:dòng`.
Quy ước: **[ĐÃ XÁC NHẬN]** = đọc thẳng từ mã. **[GIẢ THUYẾT]** = suy ra từ cấu trúc hoặc từ phép đo trước đó, chưa chạy lại
(audit này không khởi động server và không chạm database).

Tài liệu đi kèm: `plugin-access-matrix.md` (đối tượng x quyền x trạng thái x plugin), `plugin-gap-analysis.md` (khoảng trống xếp hạng).

## 1. Luồng đầy đủ: manifest tới truy vấn của plugin

```
 plugins/<id>/plugin.yaml
   |  (1) webkit-plugin sync / check               tools/webkit-plugin/lib/{manifest,sync,gen,lock,check}.mjs
   |      - JSON schema: core_read chỉ kiểm regex ^[a-z][a-z0-9_]*$     plugin.schema.json:276-283
   |      - semanticErrors (id, own-prefix, isolation, plugin_read)      lib/manifest.mjs:76-140
   |      - sinh manifest.go, cmd/server/plugins_gen.go                  lib/gen.mjs:18-59
   |      - sinh plugins.capabilities.json (snapshot, mảng đã sort)      lib/gen.mjs:122-144
   |      - sinh plugins.lock (sha256 cây nguồn, KHÔNG phải hash quyền)  lib/lock.mjs:15-67
   v
 cmd/server/plugins_gen.go  -> app.UsePlugin(...) + app.PluginGitApprovals(<nội dung snapshot>)
   |  (2) Khởi động / build                                              go/webkit/plugin_approval.go:17-34
   |      ParseManifest (strict YAML + Validate; KHÔNG kiểm core_read)   go/module/plugin.go:244-376
   |      ParseGitApprovals: parse snapshot, tính ApprovalHash bằng Go   go/internal/plugins/approval.go:24-45
   |      ApprovalHash = sha256v2 của {capabilities chuẩn hoá + 13 trường} go/module/plugin.go:508-552
   v
 (3) Migrate job (server migrate)                                       go/webkit/migrate.go:58
   |   provisionPlugins: chỉ plugin có isolation hiệu lực = isolated    go/webkit/plugin_iso.go:169-193
   |   isolation hiệu lực: "trusted" chỉ khi hash khớp snapshot/DB       go/webkit/plugin_iso.go:79-136
   |   plugin chạy migration của mình bằng role của plugin (guard SQL)   go/internal/migrations/guard_plugin.go:15-23
   |
   +-- managed (mặc định): pluginiso.Provision                           go/internal/platform/pluginiso/provision.go:110-284
   |      CREATE/ALTER ROLE, search_path, guard timeout, REVOKE core,
   |      GRANT USAGE core_api, REVOKE ALL tables core_api,
   |      GRANT EXECUTE (4 hàm, mọi plugin), GRANT SELECT các view core_read   provision.go:288-314
   |      ghi core.plugin_grants (core_read, jobs, audit_actions, notify...)   provision.go:264-274
   |      verifyIsolation (không có đặc quyền trên core.*)                    provision.go:403-429
   |
   +-- external: DBA chạy script ProvisionSQL (cùng roleStatements)       pluginiso/external.go:27-80
          migrate job chỉ ghi plugin_grants và kiểm chứng: verifyExternal  external.go:104-204
   v
 (4) Khởi động ứng dụng: plugins.Manager.Sync                            go/internal/plugins/plugins.go:491-592
   |   hàng core.plugins mới: duyệt theo deploy (trừ trusted chưa có snapshot)      plugins.go:510-531
   |   hash lệch + GitApproved -> gitApprove (cập nhật approved_capabilities)       plugins.go:548-556
   |   hash lệch còn lại -> state pending_approval                                  plugins.go:563-565
   |   core.plugin_read_apply() (plugin_read theo trạng thái)                       plugins.go:586
   |   Go-side: Manager.Capabilities = manifest ∩ approved (Deps kiểm mỗi lần gọi) go/internal/plugins/caps.go:17-62
   |   Duyệt qua UI (super admin): ghi approved_capabilities canonical     go/internal/plugins/api.go:500-533
   v
 (5) Plugin gọi PostgreSQL bằng role webkit_plugin_<id>
   |   Deps.Users -> SELECT core_api.users_public|users_contact           pluginiso/deps.go:116-169
   |   SQL thô của plugin -> SELECT từ view core_api đã được cấp           (search_path = <id>, core_api)
   |   Deps.Audit/Events/Jobs/Notify -> SELECT core_api.<hàm>(...)         pluginiso/deps.go:56,96,218; audit.go:744
   v
 (6) PostgreSQL guard (SECURITY DEFINER, tra session_user)
       view:  WHERE (SELECT core.plugin_may_read('<view>'))               202612231005:60-71
       hàm:   g := core.plugin_caller()  (danh sách đã thu hẹp theo duyệt)  202612231005:30-53
              + core.plugin_name_allowed (tiền tố, allowlist)             202612201100:90-96
```

Hai cơ chế tách biệt, dễ nhầm: `plugins.lock` (hash cây nguồn, để tái lập) và `plugins.capabilities.json` (snapshot quyền, để duyệt qua git).
CLI không tự tính approval hash; chỉ Go tính (`module/plugin.go:533`), CLI chỉ xuất snapshot rồi Go parse lại (`approval.go:24-45`).
**[ĐÃ XÁC NHẬN]**

## 2. Danh mục đối tượng core_api (định nghĩa mới nhất)

Migration sau thay thế migration trước. Cột "Định nghĩa mới nhất" là file quyết định hình dạng hiện tại.

### 2.1 View (11), tất cả `security_barrier`, `REVOKE ALL ... FROM PUBLIC`

| View | Cột | Định nghĩa mới nhất | Gate trong view |
|---|---|---|---|
| users_public | id, name, status | 202612221000_p7_plugin_hardening.sql:119-120 | `plugin_may_read('users_public')` |
| users_contact | id, name, email, status | 202612221000:121-122 (tạo ở 202612201200:6-8) | `plugin_may_read('users_contact')` |
| groups_public | id, name, source | 202612221000:123-124 | `plugin_may_read('groups_public')` |
| group_members_public | group_id, user_id (chưa hết hạn) | 202612221000:125-126 | `plugin_may_read('group_members_public')` |
| users_directory | id, name, status, created_at | 202612231000_r1_isolation.sql:72-73 | `plugin_may_read('users_directory')` |
| group_member_counts | group_id, n | 202612231000:77-80 | `plugin_may_read('group_member_counts')` |
| stats_users_by_status | status, n | 202612231203_reporting_stats_guard.sql:6-10 | có guard |
| stats_logins_daily | day, result, n | 202612231203:12-19 | có guard |
| stats_audit_daily | day, module, action, result, n | 202612231203:21-25 (bản không scope: 202612231101:10-14) | có guard |
| stats_jobs | state, kind, n | 202612231203:27-31 | có guard |
| stats_plugins | state, n | 202612231203:33-39 | có guard |

Chuỗi migration của các view: `201100` (3 view đầu, chưa guard) -> `201200` (users_contact) -> `221000` (thêm guard H3) -> `231000` (2 view R1)
-> `231100` (5 view stats, chưa guard) -> `231101` (bỏ cột scope của stats_audit_daily) -> `231203` (guard cho cả 5 view stats).
`231101` tự chứa guard để đúng bất kể thứ tự goose (202612231101:7-9).

### 2.2 Hàm (4) trong core_api, `SECURITY DEFINER`, `search_path = pg_catalog, pg_temp`

| Hàm | Định nghĩa mới nhất | Kiểm tra chính |
|---|---|---|
| audit_append (23 tham số) | 202612221001_p7_audit_queue.sql:26 (thay bản 202612221000:134) | tiền tố + allowlist action, scope = chính plugin, occurred_at ±5 phút, AUD-04, MAC, hàng đợi tối đa `audit_max_pending` |
| publish_event(uuid,text,jsonb) | 202612201100_core_api.sql:270 | tiền tố + `events_publish`; fan-out tới subscription do core đăng ký |
| enqueue_job(uuid,text,jsonb,timestamptz,text,uuid) | 202612201100:294 | tiền tố + `jobs`; module bị ép = id plugin |
| notify_send(uuid,text,jsonb,jsonb,text,jsonb) | 202612201100:324 | `g.notify` (đã AND với trạng thái active), tiền tố, người nhận là user active, link tương đối, giới hạn tốc độ |

`audit_chain_head()` đã bị xoá ở P7 (202612221000:61). Mặc định `ALTER DEFAULT PRIVILEGES ... REVOKE EXECUTE ... FROM PUBLIC` ở
202612201100:16 (chỉ áp cho role chạy migration). Tài liệu nói "five functions" là sai, xem gap-analysis G9.

### 2.3 Hàm hỗ trợ ở schema `core` (plugin không gọi trực tiếp)

| Hàm | Định nghĩa mới nhất | Vai trò |
|---|---|---|
| core.plugin_approved_list(text[], jsonb) | 202612231005:17-24 | thu hẹp danh sách theo bản đã duyệt; mục thiếu = không duyệt gì |
| core.plugin_caller() | 202612231005:30-53 | tra `session_user` trong `core.plugin_grants`; thu hẹp theo `core.plugins.approved_capabilities`; `notify` yêu cầu active |
| core.plugin_may_read(text) | 202612231005:60-71 | cổng cả-view, xem 3.2 |
| core.plugin_name_allowed(...) | 202612201100:90-96 | kiểm tiền tố + allowlist |
| core.plugin_read_apply() | 202612231204_plugin_read_active.sql:6-47 | cấp/thu SELECT trên `<id>_api` giữa hai plugin |

### 2.4 Bảng cấu hình

`core.plugin_grants` (201100:20-32; thêm cột ở 221000, 221001) do migrate job ghi, ứng dụng chỉ đọc (201100:55).
`core.plugins` (202612201000_plugins.sql:8-22; `state IN active|failed|tripped|missing|pending_approval`).
`core.plugin_read_grants` (202612231000:9).

## 3. Cơ chế cấp quyền hiện tại

### 3.1 Cấp quyền PostgreSQL

- View: `REVOKE ALL ON ALL TABLES IN SCHEMA core_api FROM <role>` rồi `GRANT SELECT` đúng các view trong `core_read` của manifest
  (`provision.go:301,305-307`). Có phép kiểm tên view so với `CoreViews` (`provision.go:83-87`).
- Hàm: một danh sách cố định `coreAPIFuncs` (4 chữ ký) được `GRANT EXECUTE` cho **mọi** plugin role, không phụ thuộc manifest
  (`provision.go:303,316-321`). Việc "plugin này có được dùng hàm này không" do chính hàm kiểm trong SQL (vd `g.notify`, allowlist).
- Không có REVOKE EXECUTE nào cho hàm core_api khác trong chế độ managed. Chế độ external có kiểm thêm (3.3).
- `verifyIsolation` chỉ kiểm quyền trên schema `core`, không kiểm core_api (`provision.go:403-429`). **[ĐÃ XÁC NHẬN]**

### 3.2 Gate trong PostgreSQL (`plugin_may_read`, `plugin_caller`)

`core.plugin_may_read(view)` trả `true` trong các trường hợp (202612231005:62-67):

| Điều kiện | Kết quả |
|---|---|
| không có dòng `plugin_grants` cho `session_user` (role lõi, hoặc role plugin bị mất dòng) | `true` (mở toàn bộ) |
| có `plugin_grants`, chưa có dòng `core.plugins` (lần khởi động đầu) | view nằm trong `plugin_grants.core_read` |
| có cả hai | view nằm trong `core_read` đã duyệt VÀ (plugin enabled và state = active, HOẶC view thuộc nhóm nghĩa vụ) |

Nhóm nghĩa vụ (hard-code trong SQL, 202612231005:66): `users_public, users_contact, users_directory, groups_public, group_members_public`.
`group_member_counts` và 5 view stats không thuộc nhóm này, nên bị chặn khi disabled/tripped/failed/pending/missing.

`plugin_caller()` (202612231005:41-52): danh sách audit/events/jobs/core_read/resources thu hẹp theo bản đã duyệt, **không** kiểm active;
riêng `notify` yêu cầu `enabled AND state='active'` và `approved.notify = true`. Hàng `core.plugins` thiếu: ~~trả danh sách đã cấp (lần đầu)~~ từ A2 (`202612281000`) không được gì; lõi ghi hàng trước `Init`.

### 3.3 Managed và external

| | managed | external |
|---|---|---|
| Role, ALTER ROLE, search_path, guard | migrate job chạy (`provision.go:215-221,230-234`) | DBA chạy script (`external.go:27-80`); job chỉ kiểm |
| SELECT view khai báo | `provision.go:305-307` | kiểm có SELECT (`external.go:187-188`) |
| SELECT view không khai báo | bị REVOKE ALL (`provision.go:301`) | kiểm, báo drift, **chỉ cho `CoreViews`** (`external.go:180-192`) |
| EXECUTE 4 hàm | GRANT (`provision.go:303`) | kiểm (`external.go:160-165`) |
| EXECUTE hàm core_api khác | **không kiểm, không thu hồi** | kiểm, báo drift, kể cả PUBLIC (`external.go:166-179`) |
| REFERENCES core.users/groups | GRANT (`provision.go:310-312`) | kiểm (`external.go:193-198`) |

Hai chế độ **không nhất quán** ở hai dòng in đậm. [ĐÃ XÁC NHẬN]

## 4. Mọi nơi liệt kê đối tượng core_api (viết tay, không có test lệch)

| # | Nơi | Nội dung | Dẫn chiếu |
|---|---|---|---|
| 1 | `pluginiso.CoreViews` | 11 view | `go/internal/platform/pluginiso/names.go:45-47` |
| 2 | `coreAPIFuncs` | 4 chữ ký hàm | `pluginiso/provision.go:317-321` |
| 3 | Danh sách nghĩa vụ trong `plugin_may_read` | 5 view | `202612231005_plugin_core_api_approval.sql:66` |
| 4 | Mỗi view tự gọi `plugin_may_read('<tên>')` | 11 chuỗi tên | 202612221000:119-126, 231000:73,79, 231203:6-39 |
| 5 | `verifyExternal` lặp theo `CoreViews` | dùng danh sách 1 | `external.go:180` |
| 6 | JSON schema CLI | chỉ regex, không enum | `tools/webkit-plugin/plugin.schema.json:276-283` |
| 7 | `module.Capabilities.CoreRead` | không có validate tên | `go/module/plugin.go:106` (Validate: 268-376) |
| 8 | Web: nhãn PII | chỉ `users_contact` | `web/packages/webkit-app/src/pages/admin/plugins/capabilities.tsx:72` |
| 9 | OpenAPI core | `core_read: string[]` | `api/core.openapi.yaml:9733` |
| 10 | Tài liệu | 4 view / "five functions" | `docs/guides/plugin-isolation.md:146,214,227-231`, `docs/guides/plugins.md:54` |
| 11 | Hợp đồng | "`CoreViews` is the single list" (không đúng) | `docs/plans/plugin-contract.md:501` |

Test liên quan: chỉ có một test DB đếm "5 view stats đều có `plugin_may_read`" (`go/internal/core/reporting/core_datasets_db_test.go:222-229`) và test
drift của chế độ external (`pluginiso/external_provisioning_test.go:134`). Không có test nào so khớp danh sách DB với `CoreViews`, `coreAPIFuncs`,
danh sách nghĩa vụ hay tài liệu. **[ĐÃ XÁC NHẬN]** (grep `CoreViews|coreAPIFuncs` trong `*_test.go` không có kết quả).

## 5. Approval hash

- Một nơi tính duy nhất: `module.PluginManifest.ApprovalHash()` (`go/module/plugin.go:533-552`), tiền tố `sha256v2:`; hash cũ `sha256:` là
  `Capabilities.Hash()` (`plugin.go:497-502`) và chỉ được mang sang trong điều kiện hẹp (`internal/plugins/caps.go:133-142`).
- Nội dung hash: capabilities chuẩn hoá (sort, bỏ trùng, egress mặc định cổng 443, host viết thường: `plugin.go:451-495`) cộng `can_disable`, `critical`,
  `security_relevant`, `default_enabled`, `requires`, `provides/requires_services`, `dependencies`, `isolation`, `approval_mode`, `tier`, toàn bộ `limits`,
  `backend.csv_lists`, `webkit_compat` (`plugin.go:510-527`).
- `isolation`, `approval_mode`, `tier` lấy giá trị **như viết**, không dùng `Effective*` (`plugin.go:547`). [ĐÃ XÁC NHẬN]
- `Canonical()` không sắp xếp `MCPTools` (`plugin.go:462-474` không nhắc `MCPTools`), trong khi CLI sort mọi mảng của capabilities
  (`tools/webkit-plugin/lib/gen.mjs:132-134`). [ĐÃ XÁC NHẬN từ mã; hậu quả: **GIẢ THUYẾT** chưa có plugin nào khai `mcp_tools` để tái hiện]
- CLI: `capabilitiesJson` ghi snapshot với các trường trong `APPROVAL_FIELDS` (`gen.mjs:122-144`); Go dựng lại manifest từ snapshot
  (`approval.go:24-45`). Không có test chéo bảo đảm `APPROVAL_FIELDS` luôn khớp `approvalDoc` (chỉ có `go/internal/plugins/tier_limits_approval_test.go:89`).
  CI chặn snapshot cũ qua `webkit-plugin check` (`.github/workflows/ci.yml:228-279`).
- Cột `core.plugins.approved_capabilities` chỉ lưu `Capabilities.Canonical()` (`plugins.go:508`, `approval.go:70`, `api.go:524`), không lưu các trường ngoài
  capabilities. Hệ quả: đổi `limits` làm plugin sang `pending_approval`, nhưng phía SQL danh sách đã duyệt vẫn bằng danh sách khai báo (không có gì để thu hẹp).

## 6. Hành vi theo trạng thái plugin

Trạng thái ở DB: `active | failed | tripped | missing | pending_approval` cộng cờ `enabled` (`202612201000_plugins.sql:11-12`).
Trạng thái Go suy ra: `Manager.State` (`plugins.go:351-387`), `Active` = enabled và không bị `requires` chặn (`plugins.go:340-348`).

| Trạng thái | View nghĩa vụ (5) | View khác (6) | audit/events/jobs | notify_send | plugin_read |
|---|---|---|---|---|---|
| active + enabled, đã duyệt | cho phép (trong phần đã duyệt) | cho phép | cho phép | cho phép nếu đã duyệt `notify` | cho phép nếu cả hai bên duyệt |
| disabled (enabled=false) | cho phép | chặn | cho phép (trong phần đã duyệt) | chặn | thu hồi |
| tripped | cho phép | chặn | cho phép | chặn | thu hồi |
| pending_approval | cho phép, **chỉ phần cũ đã duyệt** | chặn | cho phép, chỉ phần cũ | chặn | thu hồi |
| failed | cho phép | chặn | cho phép | chặn | thu hồi |
| missing (rời bản build) | cho phép (nếu role còn dùng được) | chặn | cho phép | chặn | thu hồi |
| chưa có dòng core.plugins (A2, `202612281000`) | chặn | chặn | 42501 | 42501 | thu hồi |
| thiếu dòng plugin_grants | `plugin_may_read` = true; `plugin_caller` ném 42501 | true | 42501 | 42501 | n/a |

Nguồn: `202612231005:41-52,60-71`, `202612231204:13-16`, `plugins.go:578-585` (missing). Bảng này khớp tài liệu
`plugin-isolation.md:129-136`. **Không có trạng thái "revoked"** trong mã: thu hồi = bỏ mục khỏi manifest, đổi hash, `pending_approval`
đến khi duyệt, sau đó danh sách đã duyệt nhỏ hơn (thu hẹp tức thì ở SQL; GRANT SELECT chỉ gỡ ở lần migrate sau, `provision.go:301`).

Trạng thái ở phía Go (route, job, event, slot) dùng `plugingate`; audit này chưa duyệt từng điểm gate của HTTP/job (ngoài phạm vi đọc).

## 7. Giới hạn SDK hiện có

- `module.Deps` (`go/module/deps.go:34-71`): DB, Tx, Authz, Audit, Users, Jobs, Events, Notify, Settings, Config, Log, Clock, Pages, Services,
  HTTP, Secrets, Go, Storage, Datasets. **Không có `Directory`, `Groups`, `Membership`.**
- `UserReader` chỉ có `Get` và `GetMany` (`deps.go:164-167`); `GetMany` không giới hạn số id (`pluginiso/deps.go:147-169`).
  Không có tìm kiếm, phân trang, lọc theo nhóm.
- `Users` chọn view theo `core_read`: `users_contact` > `users_public` > `PermissionError`. Khai `users_directory` mà không khai hai view kia vẫn bị từ chối
  (`pluginiso/deps.go:116-129`). Trường `Locale`, `Version` của `module.User` không bao giờ được điền (`deps.go:155-162`). [ĐÃ XÁC NHẬN]
- Nhóm và thành viên: chỉ có view, plugin phải tự viết SQL (`group_members_public`, `group_member_counts`); không có hàm SDK.
- `Deps.Datasets` yêu cầu actor trong ctx và quyền của actor (`go/internal/core/reporting/reporting.go:4-7`): không dùng được cho job nền không có actor.
- Reporting: dataset lõi đã lọc thời gian trên cột thô, UTC, mặc định 30 ngày, tối đa 366 ngày, `[from, to)`
  (`reporting/core_datasets.go:13-16,95-114`; `go/platform/dataset/dataset.go:104`). View `stats_*` **không có consumer nào trong repo** ngoài test
  (grep `stats_` ngoài migrations/docs: chỉ `plugin_approval_security_test.go:410`, `core_datasets_db_test.go`). [ĐÃ XÁC NHẬN]
- Plugin dùng gì (xem `plugin-access-matrix.md` mục 3): chỉ `inventory` khai `core_read` thật (`plugins/inventory/plugin.yaml:53`).

## 8. Trường hợp thật sự cần `isolation: trusted`

Theo mã hiện tại, isolated chạm được lõi qua: 11 view (SELECT), 4 hàm, `REFERENCES (id)` trên `core.users`/`core.groups`, `plugin_read` giữa plugin.
Cần trusted khi plugin phải:

1. Đọc dữ liệu core ngoài 11 view (roles, permissions, role bindings, sessions, settings, audit thô, các cột như `locale`, `last_login_at`, `description` của nhóm).
2. Ghi trực tiếp bảng core hoặc dùng service core không được bọc (isolated chỉ có 4 hàm; `SharedDeps` cho trusted: `pluginiso/builder.go:132-148`).
3. FK tới bảng core khác `users(id)`/`groups(id)`, hoặc không phải `ON DELETE CASCADE|SET NULL` (`guard_plugin.go:20-23`).
4. Migration dùng cấu trúc guard cấm: `DO`, `EXECUTE`, `$$`, `SECURITY DEFINER`, `GRANT/REVOKE`, `SET ROLE`, `LISTEN/NOTIFY`, advisory lock, `lo_*` (`guard_plugin.go:15-23`).
5. JOIN/transaction chung với bảng core (`docs/plans/plugin-contract.md:434-436`).

KHÔNG cần trusted (làm được ở isolated hôm nay): tra user theo id/lô, JOIN `core_api.users_directory`/`users_public` bằng SQL thô trong mã Go,
kiểm tra thành viên nhóm qua `group_members_public`, báo cáo qua `Deps.Datasets`. Hiệu năng của các đường này là **GIẢ THUYẾT** (mục 9).
Lưu ý: SQL tham chiếu `core_api.*` bị guard từ chối **trong migration** của plugin (`guard_plugin.go:222`), chỉ dùng được trong truy vấn lúc chạy.

## 9. Giả thuyết hiệu năng (chưa xác minh trong audit này)

Dựa trên cấu trúc view và phép đo trước đó; Agent 02 sẽ đo.

- H-P1: `stats_audit_daily`, `stats_logins_daily` cột `day` là biểu thức `(occurred_at AT TIME ZONE 'UTC')::date` và view có `GROUP BY`
  (`231203:12-25`); view không lộ `occurred_at`, nên bộ lọc theo `day` không thể thành điều kiện partition của `core.audit_events`
  (`PARTITION BY RANGE (occurred_at)`, `202612010004_audit.sql:29`). Cấu trúc ủng hộ; kế hoạch thực chưa chạy lại.
- H-P2: JOIN, `ILIKE`, keyset trên view `security_barrier` có thể seq-scan `core.users`: toán tử không leakproof không được đẩy xuống dưới rào,
  trong khi index tồn tại (`users_name_trgm` gin, `users_name_sort_idx (lower(name), id)`: `202612211000_q1_indexes.sql:53-54`, `202612111350_perf_indexes.sql:5`).
- H-P3: `(SELECT core.plugin_may_read(...))` là InitPlan, dự kiến chạy một lần mỗi câu lệnh; chưa đo.

## 10. Ghi chú phương pháp

Đã đọc: `go/module`, `go/webkit`, `go/internal/platform/pluginiso`, `go/internal/migrations/core`, `go/internal/core/reporting`,
`go/internal/plugins` (cần cho hash/trạng thái), `tools/webkit-plugin`, `plugins/`, `docs/guides`, `.github/workflows`. Không chạy test, server hay database.
