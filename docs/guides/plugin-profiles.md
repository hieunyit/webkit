# Profile năng lực của plugin (PR-06)

Thiết kế: plan v2 §2.1–2.2, §3.3, §9, §10. Nguồn: `contracts/core-api/profiles.yaml` (gói quyền),
`contracts/core-api/catalog.yaml` (mức rủi ro). Mã: `go/module/plugin.go` (`ExpandProfile`, `Canonical`,
`ApprovalHash`), `tools/webkit-plugin/lib/profiles.mjs` và `capabilities.mjs`. Liên quan:
[plugins.md](plugins.md), [plugin-isolation.md](plugin-isolation.md).

## Ý tưởng

Thay vì liệt kê từng view `core_read`, plugin có thể chọn một **profile có phiên bản** rồi khai các **gói quyền**
(bundle) cần dùng:

```yaml
id: assets
isolation: isolated          # profile chỉ dùng cho plugin isolated
profile: internal@1          # bắt buộc ghi phiên bản
capabilities:
  use: [iam.directory, iam.groups, iam.membership, notify.send]
  core_read: [users_contact] # e-mail (L3): luôn khai riêng, không có trong gói nào
  jobs: [assets.reindex]     # job, storage, dataset, event...: vẫn khai như cũ
```

Framework (Go khi khởi động, CLI khi `sync`/`check`) **mở rộng** `use` thành đúng các trường tường minh đang có. Sau
bước này không phần nào khác nhìn thấy `profile` hay `use`: quyền DB, `plugins.capabilities.json`, hash duyệt và màn
hình duyệt của admin chỉ thấy tập quyền đã mở rộng.

Vẫn có thể bỏ `profile`/`use` và khai từng trường như trước. Hai cách viết cho cùng một tập quyền cho ra **cùng một
snapshot và cùng một hash duyệt**.

## Các profile hiện có

Profile tự nó không cấp quyền gì: nó là "bộ từ vựng" của `use`. Mức rủi ro lấy từ catalog (plan §3.3).

| Gói (`use`) | Mở rộng thành | Rủi ro | `standard@1` | `internal@1` |
|---|---|---|---|---|
| `iam.directory` | `core_read: [users_public, users_directory]` | L1 | có | có |
| `iam.groups` | `core_read: [groups_public]` | L1 | có | có |
| `notify.send` | `notify: true` | L2 | có | có |
| `iam.membership` | `core_read: [group_members_public, group_member_counts]` | L2 | không | có |

`internal@2` (PR-15C, A8) = `internal@1` giữ nguyên + ba gói dataset lõi (chỉ có trong `internal@2`; `standard@2` không được cung cấp vì `standard` là plugin thường, còn các dataset này là số liệu bảo mật/vận hành L2):

| Gói (`use`) | Mở rộng thành | Rủi ro | Quyền của người dùng hiện tại |
|---|---|---|---|
| `reporting.iam` | `datasets_read: [core.users_by_status]` | L2 | `user:manage` |
| `reporting.security` | `datasets_read: [core.logins_daily, core.audit_daily]` | L2 | `audit:read` (`core.audit_daily` còn bị giới hạn theo scope) |
| `reporting.operations` | `datasets_read: [core.jobs, core.plugins]` | L2 | `system:manage` |

Gói chỉ cho plugin quyền **hỏi** dataset. Ba lớp kiểm tra áp dụng mỗi lần truy vấn: `datasets_read` đã duyệt của plugin, rồi quyền của **người dùng hiện tại**, rồi scope của provider. Plugin không bao giờ đọc được thứ người dùng đó không được đọc (xem `TestPluginDatasetsReadNeverExceedsActor`). Không có gói cấp cả năm dataset. Mỗi dataset có mục `datasets:` trong `contracts/core-api/catalog.yaml` (rủi ro, quyền, scope), khớp với provider qua `TestCoreDatasetsMatchCatalog`. Manifest `datasets_read` viết tay hoạt động như cũ.

## Logical capability (A7, chuẩn bị chuyển đổi)

`logical_capabilities` trong catalog là tên theo nhu cầu nghiệp vụ, tách khỏi tên SQL object: `reporting.audit.aggregate`, `reporting.logins.aggregate`, `reporting.users.aggregate`, `reporting.jobs.aggregate`, `reporting.plugins.aggregate`. Mỗi alias khai `maps_to` (view `stats_*` hiện tại, kèm hàm đọc đi cùng view như `stats_audit_range`) và `scope` bằng lời cho người duyệt. Quy tắc:

- Alias **không cấp nhiều hơn** thứ nó ánh xạ tới (`Catalog.ResolveLogical`); không alias nào ánh xạ tới L3+.
- Ánh xạ được ghi trong `capability-catalog.json` và đóng băng như phiên bản profile. Đổi `maps_to` cần `WEBKIT_CORE_API_ALLOW_BREAKING=1`. Nếu ánh xạ mới rộng hơn thì tập hiệu lực đổi, hash duyệt đổi, plugin phải được duyệt lại; nếu chỉ đổi cách cài đặt mà phạm vi tương đương thì cập nhật `maps_to` và `scope` giữ nguyên ý nghĩa, không cần duyệt lại vô lý.
- Chưa nối vào `capabilities.use` (nhóm gói) trong PR này; chưa có `DROP VIEW`.
- Lộ trình: V2 hiện tại giữ hai view deprecated; V2.x thêm alias (đã có) và nối vào manifest; V2.x tiếp theo CLI cảnh báo và tự migrate; sau tối thiểu **hai minor release** kiểm tra consumer thực tế; xoá view ở một breaking release khi không còn phụ thuộc.

Những tên sau **bị từ chối** (có thông báo hướng dẫn), vì chưa có thứ gì cụ thể để mở rộng thành:

| Tên | Viết thay bằng |
|---|---|
| `iam.contact` | `core_read: [users_contact]` (L3, khai và duyệt riêng) |
| `storage.files` | `storage: {quota_mb: ..., max_object_mb: ...}` |
| `jobs.background` | `jobs: [<id>.<job>]` |
| `reporting.publish` | `datasets: [<id>.<name>]` |
| `reporting.read` | `reporting.iam`, `reporting.security`, `reporting.operations` (`internal@2`) hoặc `datasets_read: [...]`; không có gói cấp cả năm dataset |
| `events.publish`, `audit.write` | `events_publish`, `audit_actions` với tên của plugin |
| `reporting.system_stats` | `datasets_read` với dataset lõi; hoặc khai rõ `core_read` các view `stats_*` (các view này quét toàn bộ lịch sử audit và sẽ được thay, kế hoạch v2 §4.4) |

## Quy tắc

- **Ghi rõ phiên bản**: `profile: internal` bị từ chối, phải là `internal@1`. Một phiên bản đã phát hành **không bao
  giờ đổi** (không âm thầm thêm hay bớt quyền khi nâng cấp framework). Muốn đổi thì thêm `internal@2`. Có hai lớp
  chặn: test `TestCoreAPIProfilesReleasedVersionsUnchanged` ghi tay nội dung từng phiên bản, và `make core-api-gen`
  từ chối ghi đè bản mở rộng đã lưu trong `tools/webkit-plugin/capability-catalog.json` (trừ khi đặt
  `WEBKIT_CORE_API_ALLOW_BREAKING=1`).
- **Không gói quyền nhạy cảm**: gói chỉ chứa đối tượng rủi ro tối đa L2. L3 trở lên (`users_contact`, e-mail) luôn
  khai tường minh và được duyệt riêng.
- **Một tên gói, một nghĩa**: cùng tên gói ở hai profile phải mở rộng giống hệt nhau.
- **Không đổi mức tin cậy**: profile chỉ dùng với `isolation: isolated`. Không có đường nào từ profile sang `trusted`,
  không có tự duyệt.
- `use` mà không có `profile`, gói không thuộc profile đã chọn, hay tên không tồn tại: đều là lỗi, không bị bỏ qua.

## Hash duyệt và snapshot

- Hash duyệt (`sha256v2:`) **vẫn bao trùm đúng những gì trước đây** (review M1): tập năng lực, `limits`, `tier`,
  `isolation`, `approval_mode`, phụ thuộc, các cờ... Chỉ khác là phần năng lực được tính trên tập đã mở rộng. `profile`
  và `use` không nằm trong hash (chỉ là cách viết).
- Không đổi hash của plugin hiện có: `plugins/inventory` vẫn là `sha256v2:1422d4a9…cba4` (test
  `TestPR03_InventoryApprovalHashUnchanged`, `TestPR06_inventory_hash_unchanged`).
- Chuẩn hoá thêm (gap G8), không ảnh hưởng plugin nào trong repo: `mcp_tools` được sắp xếp như mọi danh sách khác;
  hai luật `egress` cùng host hoặc hai `public_routes` cùng method+path được sắp theo cổng/lý do. Một plugin ngoài repo
  từng khai `mcp_tools` không theo thứ tự sẽ phải duyệt lại một lần; trước đây nó cũng không bao giờ khớp snapshot git.
- `plugins.capabilities.json`: khối `capabilities` được chuẩn hoá (sắp xếp, bỏ trùng, bỏ danh sách rỗng và cờ `false`,
  host egress viết thường, cổng mặc định 443). Các trường khác giữ như viết, vì Go băm chúng như viết.
- CLI tính hash duyệt giống hệt Go (`approvalHash` trong `capabilities.mjs`). Bộ fixture chung
  `tools/webkit-plugin/test/fixtures/profiles/` (inventory, profile, tường minh, YAML đảo thứ tự, `mcp_tools`) được cả
  `node --test` và `go test ./go/internal/plugins` kiểm.

## Khác biệt quyền: thay đổi quyền hay chỉ metadata

`webkit-plugin sync` (khi `plugins.capabilities.json` đổi) và `webkit-plugin check --base <ref>` in khác biệt cho người
duyệt, mỗi giá trị kèm mức rủi ro trong catalog:

```
assets: permission change, re-approval needed (approval hash sha256v2:<cũ>… -> sha256v2:<mới>…)
    + core_read: stats_jobs  [L2]
    + core_read: users_contact  [L3; personal data: name, email] !
```

- **Thay đổi quyền**: hash duyệt đổi. Sau khi deploy plugin vào `pending_approval` (hoặc được deploy duyệt nếu
  `approval_mode: git` và snapshot khớp).
- **Chỉ metadata**: đổi `version`, `name`, `description`, thứ tự khai báo, chú thích, viết `use` thay cho trường tường
  minh: hash không đổi, không cần duyệt lại.

Màn hình duyệt của admin dùng cùng catalog: mỗi view `core_read` và `notify` có nhãn "Rủi ro L2/L3" và loại dữ liệu cá
nhân (`web/.../plugins/coreApiCatalog.gen.ts`, sinh bởi `make core-api-gen`, không sửa tay).

## Thêm hoặc đổi profile

1. Sửa `contracts/core-api/profiles.yaml`: thêm **phiên bản mới** (`internal@2`), không sửa phiên bản cũ.
2. `make core-api-gen` (ghi lại `capability-catalog.json`, enum `profile` trong `plugin.schema.json`, file TS của web).
3. Thêm phiên bản mới vào `releasedProfiles` trong `contracts/core-api/profiles_test.go`.
4. `go test ./contracts/core-api`, `node --test tools/webkit-plugin/test/*.test.mjs`.

## Rollback

Plugin dùng `profile`/`use` có thể đổi sang khai tường minh (bảng trên) bất cứ lúc nào: hash không đổi nên không cần
duyệt lại. Gỡ hẳn tính năng chỉ cần các plugin không còn dùng `profile`/`use`.
