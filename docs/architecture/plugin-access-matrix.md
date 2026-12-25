# Ma trận truy cập plugin: đối tượng x quyền x cơ chế cấp x trạng thái x plugin dùng

Nguồn: `origin/master` 849c15f, đọc mã (không chạy). Chi tiết và dẫn chiếu gốc ở `core-api-current-state.md`.

**Cập nhật PR-04/PR-05 (nhánh `feat/core-api-grants`, migration `202612261000_core_api_grants.sql`).** Mô hình cấp quyền
mới thay cho các dòng "GRANT EXECUTE cho **mọi** plugin" và "thiếu dòng `plugin_grants` = OK, không giới hạn" bên dưới:

| Đối tượng | Trước | Sau |
|---|---|---|
| view `<v>` | SELECT theo manifest, chỉ gỡ ở lần migrate sau | Không đổi về quyền: SELECT theo `core_read` của manifest (gỡ khi manifest thu hẹp, ở migrate job); phần duyệt vẫn là cổng theo dòng (0 dòng), để plugin chờ duyệt không fail `Init`/nghĩa vụ dữ liệu vì 42501 |
| `publish_event` ... `notify_send` (chung) | | Quyền EXECUTE theo manifest **và** duyệt; gỡ/cấp lại ngay khi duyệt thay đổi (`core.plugin_core_api_apply`) |
| `publish_event` / `enqueue_job` / `audit_append` | EXECUTE cho mọi plugin role | EXECUTE chỉ khi `events_publish` / `jobs` / `audit_actions` đã duyệt khác rỗng |
| `notify_send` | EXECUTE cho mọi plugin role | EXECUTE chỉ khi `notify: true` được khai và duyệt |
| hàm/bảng core_api khác (thêm sau) | cấp nếu thêm vào danh sách Go | không bao giờ, tới khi catalog (`grant: capability`) và `core.core_api_function_grants` ánh xạ |
| PUBLIC trên core_api | managed không kiểm | thu hồi và kiểm ở cả hai chế độ |
| role `webkit_plugin_*` không có dòng `plugin_grants` | `plugin_may_read` = true (mọi view được GRANT) | `plugin_may_read` = false, mọi quyền core_api bị thu hồi |

Trạng thái plugin (disabled, tripped...) không đổi quyền; vẫn chặn theo dòng như mục 2 (nghĩa vụ dữ liệu giữ nguyên).
Kiểm chứng: `TestPR05_LifecycleMatrix` (sinh từ catalog), `TestPR05_G3_OrphanRole`, `TestPR05_RevocationOnOpenConnection`,
`TestPR04_InventoryKeepsItsGrants`, `TestCoreAPICatalogGrantsMatchSQL`, `TestR_1_ExternalProvisioning`.
**Cập nhật PR-09 (nhánh `feat/core-api-reporting-range`, migration `202612271100_core_api_reporting_range.sql`).** Hai hàm
theo khoảng thời gian thay cho hai view audit; năm view `stats_*` được phân loại là thống kê **toàn hệ thống** (không actor,
không scope), bản theo actor là dataset (`docs/guides/reporting.md` §3):

| View | Phân loại | Bản cho người dùng (actor) | Quyết định |
|---|---|---|---|
| `stats_users_by_status` | toàn hệ thống | `core.users_by_status` | giữ (view = bảng gốc, chi phí là aggregate) |
| `stats_logins_daily` | toàn hệ thống | `core.logins_daily` | thay bằng `stats_logins_range`; deprecate ở PR-16 |
| `stats_audit_daily` | toàn hệ thống, mọi module | `core.audit_daily` (scope, ẩn nhóm < 5) | thay bằng `stats_audit_range`; deprecate ở PR-16 |
| `stats_jobs` | toàn hệ thống, mọi module | `core.jobs` | giữ (view = bảng gốc) |
| `stats_plugins` | toàn hệ thống | `core.plugins` | giữ (chỉ tốn cổng `plugin_may_read`) |

Hai hàm mới không mở thêm quyền: EXECUTE chỉ khi `core_read` đã cấp **và** đã duyệt có đúng view mà hàm thay thế
(`capability: core_read:<view>`); trong hàm kiểm `core.plugin_caller()` và `core.plugin_may_read('<view>')` (active-only như
view). Plugin không khai view đó không có gì mới (`TestPR04_InventoryKeepsItsGrants`, `TestPR05_LifecycleMatrix`,
`TestPR09_StatsRangeFunctions`).

Ký hiệu: OK = cho phép, CHẶN = bị chặn, NV = nhóm "nghĩa vụ dữ liệu" (xem mục 2). "Đã duyệt" = nằm trong `core.plugins.approved_capabilities`.

## 1. Đối tượng core_api

| Đối tượng | Loại | Quyền (capability) | Cơ chế cấp | Rủi ro hiện có | Gate SQL | Plugin dùng |
|---|---|---|---|---|---|---|
| users_public (id,name,status) | view | `core_read: users_public` | GRANT SELECT lúc migrate, theo manifest (`provision.go:305-307`) | thấp | NV | inventory (`plugins/inventory/plugin.yaml:53`) |
| users_contact (+email) | view | `core_read: users_contact` | như trên | PII (email); web gắn nhãn PII (`capabilities.tsx:72`) | NV | inventory |
| users_directory (id,name,status,created_at) | view | `core_read: users_directory` | như trên | thấp (không email) | NV | không plugin nào trong repo |
| groups_public (id,name,source) | view | `core_read: groups_public` | như trên | thấp | NV | không |
| group_members_public (group_id,user_id) | view | `core_read: group_members_public` | như trên | tổ chức (ai thuộc nhóm nào) | NV | không |
| group_member_counts (group_id,n) | view | `core_read: group_member_counts` | như trên | thấp | active-only | không (chỉ test `plugin_approval_security_test.go:410`) |
| stats_users_by_status | view | `core_read: stats_users_by_status` | như trên | thống kê toàn hệ thống, mọi scope | active-only | không (chỉ test) |
| stats_logins_daily | view | `core_read: stats_logins_daily` | như trên | như trên | active-only | không |
| stats_audit_daily | view | `core_read: stats_audit_daily` | như trên | như trên (đã bỏ cột scope: 231101) | active-only | không |
| stats_jobs | view | `core_read: stats_jobs` | như trên | như trên | active-only | không |
| stats_plugins | view | `core_read: stats_plugins` | như trên | như trên | active-only | không |
| stats_audit_range(p_from date, p_to date) | hàm (PR-09) | `core_read: stats_audit_daily` | EXECUTE khi view đó có trong `core_read` đã cấp và đã duyệt (`core.plugin_core_api_apply`) | như view, ẩn nhóm < 5, tối đa 366 ngày, tối đa 50000 nhóm | active-only (42501) | không |
| stats_logins_range(p_from date, p_to date) | hàm (PR-09) | `core_read: stats_logins_daily` | như trên | như view, tối đa 366 ngày | active-only (42501) | không |
| audit_append | hàm | `audit_actions` (+ `AuditAction.Fields`) | ~~GRANT EXECUTE cho **mọi** plugin~~ PR-04: chỉ khi `audit_actions` đã duyệt khác rỗng; allowlist trong `core.plugin_grants` | trung bình (ghi audit) | tiền tố + allowlist đã duyệt; không kiểm active | inventory (+ fixture `_evil`) |
| publish_event | hàm | `events_publish` | như trên | trung bình | như trên | inventory |
| enqueue_job | hàm | `jobs` | như trên | trung bình | như trên | inventory |
| notify_send | hàm | `notify: true` | PR-04: EXECUTE chỉ khi `notify: true` đã duyệt; hàm vẫn tự kiểm `g.notify` | trung bình (gửi thông báo cho user) | cần enabled và active và đã duyệt | inventory (+ `_evil`) |

Đối tượng cấp bằng cơ chế khác (không qua `core_api`, ghi để đủ ma trận):

| Đối tượng | Quyền | Cơ chế | Gate | Plugin dùng |
|---|---|---|---|---|
| `REFERENCES (id)` trên `core.users`, `core.groups` | `core_references` | GRANT cột lúc migrate (`provision.go:310-312`) | quyền cột, không qua `plugin_may_read` | không |
| `<target>_api.<object>` của plugin khác | `plugin_read` + bên kia `exports` | `core.plugin_read_apply()` (`231204:6-47`) | cả hai enabled và active, cả hai đã duyệt | không (inventory có `exports: resources_summary`: `plugin.yaml:67`, chưa có reader) |
| Dataset | `datasets`, `datasets_read` | in-process `Deps.Datasets`, không qua DB grant | actor và quyền của actor, module active (`reporting.go:4-7`) | inventory (`plugin.yaml:66`) |
| Storage | `storage` | quota trong Go (`module/storage.go`) | trạng thái Go | inventory (`plugin.yaml:50`) |

## 2. Hành vi theo trạng thái (đối tượng core_api)

Công thức: view = `plugin_may_read` (`202612231005:60-71`); hàm = `plugin_caller` (`202612231005:30-53`).
NV = {users_public, users_contact, users_directory, groups_public, group_members_public} (`202612231005:66`).

| Trạng thái | Nhóm NV | View khác | audit_append, publish_event, enqueue_job | notify_send |
|---|---|---|---|---|
| active + enabled, hash khớp | OK (phần đã duyệt) | OK | OK | OK |
| disabled | OK | CHẶN | OK (phần đã duyệt) | CHẶN |
| tripped | OK | CHẶN | OK | CHẶN |
| pending_approval | OK, **phần duyệt cũ** | CHẶN | OK, phần duyệt cũ | CHẶN |
| failed | OK | CHẶN | OK | CHẶN |
| missing | OK | CHẶN | OK | CHẶN |
| chưa có dòng `core.plugins` | ~~theo `plugin_grants`~~ A2: CHẶN (0 dòng) | CHẶN (0 dòng) | 42501 (không EXECUTE, `plugin_caller` rỗng) | 42501 |
| thiếu dòng `plugin_grants` | ~~OK, không giới hạn~~ PR-04: CHẶN (42501 sau apply; 0 dòng nếu còn GRANT cũ) | CHẶN | 42501 | 42501 |
| quyền bị thu hồi (bỏ khỏi manifest, đã duyệt lại) | CHẶN mục đã thu hồi (42501 sau migrate, PR-04) | CHẶN | CHẶN mục đã thu hồi (42501) | CHẶN |
| duyệt bị thu hẹp (manifest không đổi) | CHẶN: 0 dòng (quyền SELECT giữ) | CHẶN: 0 dòng | 42501 (quyền EXECUTE gỡ, PR-04) | 42501 |

Ghi chú:
- "Chặn" ở view nghĩa là view trả 0 dòng (điều kiện `WHERE` sai), không phải lỗi. Từ PR-04: hàm không được duyệt mất quyền
  EXECUTE ngay khi core chạy `core.plugin_core_api_apply()` (khởi động, enable/disable, duyệt, breaker trip); view bỏ khỏi
  manifest mất SELECT ở migrate job. Câu lệnh kế tiếp ngoài transaction trả 42501; trong transaction READ COMMITTED đang mở,
  PostgreSQL có thể vẫn cho qua kiểm quyền (đo trên PG16: chạy, 0 dòng), 42501 ở transaction sau. Trạng thái (disabled...)
  vẫn chỉ chặn theo dòng.
- A2 (migration `202612281000`): lõi ghi dòng `core.plugins` của mọi plugin đã biên dịch và chạy
  `plugin_core_api_apply()` trước `Init` (`plugins.Manager.Prepare`), nên thiếu dòng nghĩa là plugin chưa được lõi chuẩn bị
  (job migrate chạy trước lần khởi động đầu, dòng bị xoá tay) và không được gì. Test: `TestPR05_LifecycleMatrix`,
  `TestA2_GitApprovedFirstInstallAndMissingRow`.
- Plan v2 §9.2 liệt kê hàng "Revoked" như một trạng thái; trong mã không có trạng thái đó (`202612201000_plugins.sql:11-12`), chỉ có hiệu ứng thu hồi ở dòng cuối.
- Ở phía Go, `Capabilities(id)` trả giao của manifest và bản đã duyệt (`internal/plugins/caps.go:17-62`), nên `Deps.Users`, `Deps.Notify`,
  egress, secrets đều theo bản đã duyệt mỗi lần gọi (`pluginiso/builder.go:113-122`).

## 3. Plugin nào dùng gì

| Plugin | isolation | core_read | Hàm | Khác | Nguồn |
|---|---|---|---|---|---|
| inventory | isolated, tier standard (`plugin.yaml:32-33`) | users_public, users_contact (`:53`) | audit_append, publish_event, enqueue_job, notify_send (`:43-55`) | storage, datasets, exports (`:50,66,67`), personal_data (`:57`). Mã còn có đường dự phòng SQL thô `core_api.users_public` khi `Deps.Users == nil` (`plugins/inventory/backend/store.go:84-86`) | `plugins/inventory/plugin.yaml` |
| _evil (fixture, chỉ test) | isolated (mặc định) | không khai | gọi 4 hàm bằng SQL thô để thử vượt quyền (`plugins/_evil/backend/evil.go:213-226`) | egress localhost | `plugins/_evil/plugin.yaml` |
| _e2edep (fixture e2e) | isolated (mặc định) | không khai | không | `requires: [inventory]` | `plugins/_e2edep/plugin.yaml` |

Kết luận: chỉ `inventory` thực sự dùng core_api; 9 trong 11 view không có plugin nào khai báo. Không view nào trong 9 view còn lại có consumer trong `plugins/`; `Deps.Users` cũng không đọc chúng.

## 4. Provisioning: managed và external

| Hạng mục | managed | external |
|---|---|---|
| CREATE/ALTER ROLE, search_path, guard timeout | migrate job | DBA (`ProvisionSQL`) |
| GRANT SELECT view khai báo | migrate job | DBA, job kiểm |
| Phát hiện SELECT view thừa | REVOKE ALL tất cả bảng core_api trước, rồi GRANT lại; PR-04: thêm `core.plugin_core_api_apply` + `verifyCoreAPI` | PR-04: `core.plugin_core_api_apply` + `verifyCoreAPI` trên **mọi** quan hệ core_api (không chỉ `CoreViews`) |
| EXECUTE hàm | PR-04: GRANT theo capability của manifest, rồi thu hẹp theo duyệt | PR-04: DBA script GRANT theo capability; job apply + kiểm |
| EXECUTE hàm core_api ngoài danh sách, PUBLIC | PR-04: REVOKE + kiểm (trước: **không kiểm**) | REVOKE + kiểm (trước: chỉ kiểm) |
| `core.plugin_grants`, `plugin_read_grants` | migrate job ghi (`provision.go:264-274`) | migrate job ghi (như nhau) |
| Kiểm cuối | `verifyIsolation` (`provision.go:403-429`) | `verifyExternal` rồi `verifyIsolation` |

## 5. Gate theo isolation

| | isolated | trusted | remote |
|---|---|---|---|
| Role DB | `webkit_plugin_<id>` | role lõi, pool riêng (`builder.go:150-165`) | không có trong build (plugin bị `failed`) |
| core_api | theo bảng trên | không cần (đọc thẳng core) | n/a |
| Duyệt | git (mặc định) hoặc UI | chỉ git; UI trả 409 (`api.go:511-516`) | UI |
| Mức hiệu lực | `Manifest.EffectiveIsolation()` | chỉ khi hash khớp snapshot/DB, nếu không chạy isolated (`plugin_iso.go:79-114`) | n/a |
