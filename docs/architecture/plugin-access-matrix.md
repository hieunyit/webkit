# Ma trận truy cập plugin: đối tượng x quyền x cơ chế cấp x trạng thái x plugin dùng

Nguồn: `origin/master` 849c15f, đọc mã (không chạy). Chi tiết và dẫn chiếu gốc ở `core-api-current-state.md`.
Ký hiệu: OK = cho phép, CHẶN = bị chặn, NV = nhóm "nghĩa vụ dữ liệu" (xem mục 2). "Đã duyệt" = nằm trong `core.plugins.approved_capabilities`.

## 1. Đối tượng core_api

| Đối tượng | Loại | Quyền (capability) | Cơ chế cấp | Rủi ro hiện có | Gate SQL | Plugin dùng |
|---|---|---|---|---|---|---|
| users_public (id,name,status) | view | `core_read: users_public` | GRANT SELECT lúc migrate, theo manifest (`provision.go:305-307`) | thấp | NV | inventory (`plugins/inventory/plugin.yaml:53`) |
| users_contact (+email) | view | `core_read: users_contact` | như trên | PII (email); web gắn nhãn PII (`capabilities.tsx:72`) | NV | inventory |
| users_directory (id,name,status,created_at) | view | `core_read: users_directory` | như trên | thấp (không email) | NV | không plugin nào trong repo |
| groups_public (id,name,source) | view | `core_read: groups_public` | như trên | thấp | NV | không |
| group_members_public (group_id,user_id) | view | `core_read: group_members_public` | như trên | tổ chức (ai thuộc nhóm nào) | NV | không |
| group_member_counts (group_id,n) | view | `core_read: group_member_counts` | như trên | thấp | active-only | không (chỉ test `r1_security_test.go:410`) |
| stats_users_by_status | view | `core_read: stats_users_by_status` | như trên | thống kê toàn hệ thống, mọi scope | active-only | không (chỉ test) |
| stats_logins_daily | view | `core_read: stats_logins_daily` | như trên | như trên | active-only | không |
| stats_audit_daily | view | `core_read: stats_audit_daily` | như trên | như trên (đã bỏ cột scope: 231101) | active-only | không |
| stats_jobs | view | `core_read: stats_jobs` | như trên | như trên | active-only | không |
| stats_plugins | view | `core_read: stats_plugins` | như trên | như trên | active-only | không |
| audit_append | hàm | `audit_actions` (+ `AuditAction.Fields`) | GRANT EXECUTE cho **mọi** plugin (`provision.go:303`); allowlist trong `core.plugin_grants` | trung bình (ghi audit) | tiền tố + allowlist đã duyệt; không kiểm active | inventory (+ fixture `_evil`) |
| publish_event | hàm | `events_publish` | như trên | trung bình | như trên | inventory |
| enqueue_job | hàm | `jobs` | như trên | trung bình | như trên | inventory |
| notify_send | hàm | `notify: true` | như trên (EXECUTE cấp cho mọi plugin, hàm tự kiểm `g.notify`) | trung bình (gửi thông báo cho user) | cần enabled và active và đã duyệt | inventory (+ `_evil`) |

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
| chưa có dòng `core.plugins` | theo `plugin_grants` | theo `plugin_grants` | theo `plugin_grants` | theo `plugin_grants.notify` |
| thiếu dòng `plugin_grants` | **OK, không giới hạn** (`231005:62`) | **OK, không giới hạn** | 42501 | 42501 |
| quyền bị thu hồi (bỏ khỏi manifest, đã duyệt lại) | CHẶN mục đã thu hồi | CHẶN | CHẶN mục đã thu hồi | CHẶN |

Ghi chú:
- "Chặn" ở view nghĩa là view trả 0 dòng (điều kiện `WHERE` sai), không phải lỗi; quyền SELECT ở mức bảng vẫn còn đến lần migrate sau.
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
| Phát hiện SELECT view thừa | REVOKE ALL tất cả bảng core_api trước, rồi GRANT lại (`provision.go:301`) | `verifyExternal`, **chỉ duyệt `CoreViews`** (`external.go:180-192`) |
| EXECUTE 4 hàm | GRANT | kiểm |
| EXECUTE hàm core_api ngoài danh sách | **không kiểm** | kiểm (`external.go:166-179`) |
| `core.plugin_grants`, `plugin_read_grants` | migrate job ghi (`provision.go:264-274`) | migrate job ghi (như nhau) |
| Kiểm cuối | `verifyIsolation` (`provision.go:403-429`) | `verifyExternal` rồi `verifyIsolation` |

## 5. Gate theo isolation

| | isolated | trusted | remote |
|---|---|---|---|
| Role DB | `webkit_plugin_<id>` | role lõi, pool riêng (`builder.go:150-165`) | không có trong build (plugin bị `failed`) |
| core_api | theo bảng trên | không cần (đọc thẳng core) | n/a |
| Duyệt | git (mặc định) hoặc UI | chỉ git; UI trả 409 (`api.go:511-516`) | UI |
| Mức hiệu lực | `Manifest.EffectiveIsolation()` | chỉ khi hash khớp snapshot/DB, nếu không chạy isolated (`plugin_iso.go:79-114`) | n/a |
