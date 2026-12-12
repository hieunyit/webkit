# Kế hoạch: Plugin, Menu động, Dashboard động, Trường tuỳ biến

Ngày lập: 2026-12-12. Lập trên commit `eaf6b5e`.

Trạng thái: **ĐÃ DUYỆT 2026-12-12**: dùng các mặc định ở mục 8; plugin phải cách ly chặt (mục 1.9); UI tham khảo Gin-Vue-Admin (mục 9).

## 0. Mục tiêu và nguyên tắc chung

Bốn tính năng làm theo thứ tự P → M → D → F, vì M và D cần biết plugin nào đang bật:

| Mã | Tính năng | Nội dung |
|---|---|---|
| **P** | Plugin | Module dạng drop-in, có `plugin.yaml`, bật/tắt và cài đặt ngay trên UI, đồng bộ lúc build |
| **M** | Menu động | Admin tuỳ biến menu dựng sẵn từ code |
| **D** | Dashboard động | Widget do plugin đóng góp; sắp xếp, đổi kích thước và cấu hình được |
| **F** | Trường tuỳ biến | Mức A: thêm trường cho thực thể đã có (user, group, tài nguyên của plugin) |

Mọi giai đoạn phải giữ nguyên các bất biến sau:

**Bảo mật và dữ liệu**
- Quyền vẫn do code quyết định. Menu, dashboard và cấu hình **không bao giờ** nới quyền; chỉ được ẩn bớt.
- Pod app không có quyền DDL (SEC-14). Migration chỉ chạy ở bước deploy, không chạy khi bấm "Bật".
- Tắt plugin không xoá dữ liệu và không xoá role binding. Nghĩa vụ dữ liệu vẫn chạy kể cả khi plugin đang tắt, gồm:
  - DSAR, ẩn danh hoá và retention;
  - forward audit;
  - xoá file export hết hạn.
- Mọi thao tác ghi đòi phiên elevated (nếu là thay đổi cấp hệ thống) và đều ghi audit với allowlist trường.

**Hợp đồng API và frontend**
- Thông điệp API chỉ dùng tiếng Anh; UI dịch theo `code`.
- OpenAPI là nguồn chân lý: thêm `x-changelog`, chạy `gen-api`, kiểm Spectral và reqvalidate ở chế độ enforce.
- Bundle tải đầu ≤ 152 KB (hiện ≈ 151,1 KB). Mọi phần mới đều phải nạp lười.
- API public của Go chỉ mở rộng khi thật cần, và mỗi lần mở rộng phải cập nhật `apisurface` cùng `docs/guides/public-api.md`.

**Kiểm tra trước khi coi là xong**
- go test toàn bộ, golangci, promtool, Spectral cùng rules test;
- web verify, Storybook axe;
- e2e mock, e2e thật, schemathesis.

---

## 1. Giai đoạn P: Plugin (≈ 8–10 ngày công, chạy song song 4 agent → ≈ 4–5 ngày lịch)

### 1.1 Cấu trúc plugin

```
plugins/<id>/
  plugin.yaml
  api/<id>.openapi.yaml
  backend/      (Go package: migrations/, queries/, store/, plugin.go, handlers.go, *_test.go)
  frontend/     (package.json: peerDeps react + @hieunyit/webkit-*; index.ts = defineModule; pages/ slots/ i18n/)
  README.md
```

Ràng buộc:
- Go chỉ import các gói public (go/internal/apisurface sẽ chặn phần còn lại).
- Migration chỉ chạm schema `<id>` (guard hiện có).

### 1.2 `plugin.yaml` (schema JSON nằm ở `tools/webkit-plugin/plugin.schema.json`)

Các trường:
- `id`, `name{vi,en}`, `description{vi,en}`, `version`, `webkit_compat` (semver range);
- `default_enabled`, `can_disable`, `requires: [plugin ids]`;
- `backend.package`, `backend.constructor`, `backend.csv_lists[]`;
- `frontend.entry`;
- `openapi`;
- `provides_services[]` và `requires_services[]` (đối chiếu với `Provides()`/`Requires()` trong Go).

### 1.3 Backend: các agent P1 và P2

**Dữ liệu** (migration lõi mới):

Bảng `core.plugins`:

| Cột | Ghi chú |
|---|---|
| `id` text PK | |
| `enabled` bool | |
| `version_installed` text | |
| `updated_by` uuid | |
| `updated_at` | |
| `version` bigint | Phục vụ If-Match |

Cài đặt plugin lưu ở `core.settings` với khoá `plugins.<id>`. Phần này dùng lại cơ chế `Settings()` và `SettingDef` sẵn có, bổ sung JSON Schema để UI tự sinh form.

**Registry**:
- Lúc khởi động, so danh sách module đã biên dịch với `core.plugins`. Plugin mới thêm vào bảng với `enabled = default_enabled`.
- Plugin đã gỡ khỏi bản build nhưng còn trong DB thì đánh dấu `missing`.

**Gate** (thay đổi cốt lõi):

| Hạng mục | Khi plugin tắt | Lưu ý |
|---|---|---|
| Route `/api/v1` | 404 `plugin_disabled` | Bọc ở router, plugin không phải tự viết `if enabled` |
| Global search, import/export mới, saved filter, CSV list | Loại khỏi danh sách | |
| Job và cron mới | Không lấy ra chạy | Job đang chạy dở vẫn chạy cho xong |
| Event subscriber | Giữ `pending`, không bỏ | Có metric `webkit_plugin_backlog{plugin}` và cảnh báo khi tồn đọng quá ngưỡng |
| `PersonalData`, `Anonymize`, retention, audit forward | **Vẫn chạy** | Có test bắt buộc |
| Quyền của plugin | Giữ nguyên trong role | Trả thêm `plugin_disabled: true` cho UI đánh dấu |

**Đồng bộ giữa các pod**:
- Cache trạng thái trong RAM; cập nhật ngay qua LISTEN/NOTIFY (`webkit_plugins` channel).
- Cache tự hết hạn sau 30 giây để phòng mất notify.

**API** (đủ OpenAPI, quyền `system:manage`, các thao tác ghi đòi elevated và ghi audit):

| Endpoint | Ghi chú |
|---|---|
| `GET /plugins` | Danh sách kèm manifest, trạng thái, phụ thuộc, quyền, route, job, settings schema |
| `POST /plugins/{id}:enable` | Kiểm `requires` đều đã bật, nếu thiếu trả 409 `dependency_disabled`; If-Match |
| `POST /plugins/{id}:disable` | Chặn nếu `can_disable=false` hoặc đang bị plugin khác bật phụ thuộc, trả 409 `plugin_required_by` kèm danh sách; If-Match |
| `GET` / `PATCH /plugins/{id}/settings` | merge-patch, validate theo schema; **bí mật chỉ đặt qua env** (theo SEC-06) |
| `GET /meta` | Thêm `enabled_plugins[]` |

**Audit**:
- Thêm `plugin.enabled`, `plugin.disabled`, `plugin.settings_updated` vào allowlist.
- Thêm cảnh báo bảo mật khi tắt plugin có gắn cờ `security_relevant`.

### 1.4 CLI và đồng bộ lúc build: agent P3

Công cụ `tools/webkit-plugin` (Node, không thêm dependency nặng), gọi qua `npx webkit-plugin`. Có 4 lệnh:

1. **`new <id>`** sinh khung plugin đầy đủ: Go, OpenAPI, migration, frontend, i18n, test, README. Tận dụng template sẵn có của `create-webkit-app`.
2. **`sync`** đọc `plugins/*/plugin.yaml` rồi làm:
   - validate manifest theo schema;
   - kiểm `webkit_compat` với version lõi;
   - kiểm `requires` không vòng và đều tồn tại;
   - sinh `cmd/server/plugins_gen.go` và `web/apps/<app>/src/plugins_gen.ts`;
   - gọi `gen-api` cho từng spec plugin;
   - cập nhật `content` của Tailwind;
   - thêm workspace npm.
3. **`add <git-url>@<tag|commit>`** bắt buộc pin version, chép vào `plugins/<id>`, rồi chạy `sync`. Ghi nguồn và commit vào `plugins/<id>/.origin`.
4. **`check`** dùng trong CI: báo lỗi nếu file `*_gen` lệch với manifest, giống `check-gen-api`.

Thêm `make plugin-sync` và `make plugin-check`. Bổ sung bước CI và test `node --test`.

**Giới hạn hiện tại:** plugin nằm ở repo riêng cần lõi đã phát hành dạng Go module và gói npm, mà phần phát hành đang tạm dừng. Vì vậy trước mắt chỉ hỗ trợ plugin nằm trong `plugins/` của dự án, hoặc lấy về bằng `add`.

### 1.5 Frontend và UI quản trị: agent P4

**Lọc theo plugin đang bật:**
- `createApp` lấy `enabled_plugins` từ `/meta`. Route, nav, slot, search và i18n chỉ kích hoạt cho plugin đang bật.
- Route của plugin tắt hiện trang "Tính năng đang tắt" (ErrorShell), không phải 404 trắng.
- Sau khi bật/tắt, invalidate `/meta` để menu đổi ngay, không cần F5.

**Trang Quản trị › Hệ thống › tab "Plugin":**
- Dựng bằng `ListPage`. Các cột: tên, version, mô tả, phụ thuộc, "được dùng bởi", trạng thái, nút bật/tắt.
- Thao tác bật/tắt đi qua ConfirmDialog và re-auth.
- Gặp lỗi 409 thì hiện rõ "Đang được dùng bởi: …".

**Trang chi tiết plugin** (`DetailPage`):
- Các tab: Tổng quan, Quyền, Route và Job, Cài đặt.
- Tab Cài đặt là form tự sinh từ JSON Schema. Cần thêm renderer schema → `FormPage`, dùng lại zod và generator `openapi-zod`.

**Trình sửa role:** đánh dấu những quyền thuộc plugin đang tắt.

**i18n:** đủ vi/en. Bundle chính không được tăng quá 0,5 KB; trang Plugin nạp lười.

### 1.6 Chuyển đổi và tài liệu: agent P4 làm sau khi P1–P3 xong

- Chuyển `examples/inventory` thành `plugins/inventory` (plugin mẫu), tạo thêm `plugins/hello`. Giữ nguyên hợp đồng HTTP và các test INV/L3/L4/M.
- Tài liệu cần viết:
  - `docs/guides/plugins.md`, gồm vòng đời, 4 quy tắc an toàn, và mục "plugin là code tin cậy, không sandbox";
  - cập nhật `module-authoring.md`, `public-api.md`, README;
  - DECISIONS.
- E2E thật cho các luồng: tắt inventory thì menu mất và `/resources` trả 404; bật lại thì dữ liệu còn nguyên. Thêm 1 e2e cho chặn tắt theo phụ thuộc.

### 1.7 Tiêu chí nghiệm thu P

- [ ] Tạo plugin bằng `new`, rồi `sync`; build và test chạy được mà không sửa dòng nào trong lõi.
- [ ] Tắt và bật trên UI; các pod khác cập nhật trong vòng 1 giây.
- [ ] DSAR và ẩn danh vẫn gom đủ dữ liệu của plugin đang tắt (có test).
- [ ] Event của plugin tắt được giữ lại, và xử lý hết sau khi bật lại (có test).
- [ ] CI báo lỗi khi `plugins_gen` lệch với manifest.
- [ ] Toàn bộ bộ kiểm tra ở mục 0 xanh.

### 1.8 Rủi ro P

| Rủi ro | Cách giảm |
|---|---|
| Plugin truy cập `core.*` trực tiếp, vì dùng chung role DB | Ghi rõ giới hạn. Giai đoạn sau: tạo role DB riêng cho từng plugin |
| Gate bỏ sót một đường gọi (job, search, export…) | Viết test ma trận "plugin tắt × từng loại đóng góp" |
| Bundle vượt trần | `plugins_gen.ts` chỉ import `index.ts` siêu nhẹ; trang Plugin nạp lười |
| Đổi tên `examples/inventory` làm vỡ test và đường dẫn sqlc | Dùng `git mv` và chạy lại sqlc; e2e bắt lỗi |

---

## 2. Giai đoạn M: Menu động (≈ 3 ngày công)

**Mô hình:** menu gốc vẫn do `nav[]` trong code của từng plugin định nghĩa. Phía trên có thêm một **lớp ghi đè** do admin chỉnh.

**Dữ liệu:** bảng `core.nav_overrides`:
- `scope`: `global` hoặc `role:<code>`;
- `items` (jsonb, có version);
- các trường audit.

Mỗi item gồm:
- `ref`: id của nav gốc, hoặc `custom:<uuid>`;
- `hidden`, `order`, `group`;
- `label{vi,en}`, `icon`;
- `href`, chỉ dùng cho link custom.

Ràng buộc với `href`:
- link nội bộ phải bắt đầu bằng `/`;
- link ngoài phải là https và nằm trong allowlist domain (`nav.external_link_domains`).

**Thuật toán dựng menu (phía client):**
1. Lấy nav gốc từ các plugin đang bật.
2. Lọc theo quyền.
3. Áp override toàn cục, rồi override theo role (nếu người dùng có nhiều role thì chọn theo `priority`).
4. Áp tuỳ chỉnh cá nhân nếu Q2 chốt có: ghim, ẩn và thứ tự lưu ở `/me/preferences.nav`.

Link custom không bao giờ vượt qua route guard.

**API:**
- `GET`/`PUT /nav-overrides/{scope}`: If-Match, `system:manage`, elevated, audit.
- `GET /me/nav`: tuỳ chọn, trả menu đã dựng sẵn cho client mỏng.

**UI:** Quản trị › Hệ thống › "Menu":
- trình chỉnh dạng cây, kéo thả bằng bàn phím được;
- xem trước theo vai trò;
- nút đặt lại về mặc định.

**Nghiệm thu:**
- Ẩn hoặc đổi tên một mục có hiệu lực cho mọi người dùng.
- Link custom bị chặn nếu không qua allowlist.
- Không có cách nào khiến người không có quyền thấy được trang (có test).

---

## 3. Giai đoạn D: Dashboard động (≈ 5 ngày công)

**Hợp đồng widget:** mở rộng slot `home.widgets` (thêm field là thay đổi minor):
- `id`, `title{vi,en}`, `permission`;
- `defaultSize {w,h}`, `minSize`, `maxSize`;
- `settingsSchema` (JSON Schema, tuỳ chọn);
- `component`, nạp lười.

**Dữ liệu:** bảng `core.dashboard_layouts`:
- `scope`: `global`, `role:<code>` hoặc `user:<id>`;
- `widgets[]`: `{instance_id, widget_id, x, y, w, h, settings}`;
- `version`.

Luật chọn layout: user (nếu Q2 cho phép) → role → global → mặc định từ code.

**API:**
- `GET /me/dashboard`: layout đã chọn, đã lọc widget không đủ quyền hoặc thuộc plugin đang tắt.
- `PUT /me/dashboard` và `DELETE /me/dashboard`: reset về mặc định.
- `GET`/`PUT /dashboard-layouts/{scope}`: dành cho admin.
- Tất cả đều có If-Match và validate `settings` theo schema của widget.

**UI:**
- Lưới 12 cột.
- Chế độ "Sửa dashboard": kéo thả, đổi kích thước, thêm widget từ thư viện, chỉnh cài đặt bằng form tự sinh, xoá widget.
- Kéo thả phải dùng được bằng bàn phím, đạt yêu cầu a11y.
- Thư viện grid được chọn khi làm (react-grid-layout hoặc tự viết bằng CSS grid kèm dnd-kit). Pin đúng version, nạp lười trong chunk trang chủ.
- Trên mobile chuyển thành 1 cột.

**Widget lõi đi kèm:** đọc từ API sẵn có, không thêm query nặng:
- số user theo trạng thái;
- job lỗi gần đây;
- audit gần đây (chỉ hiện khi có `audit:read`);
- token sắp hết hạn;
- thông báo chưa đọc.

**Nghiệm thu:**
- Người không có quyền không thấy widget và không gọi được API của widget.
- Widget thuộc plugin đã tắt tự ẩn.
- Layout lưu và khôi phục được; khi xung đột thì hiện hộp 412.
- Bundle đầu không đổi.

---

## 4. Giai đoạn F: Trường tuỳ biến, mức A (≈ 5–6 ngày công)

**Phạm vi:** thêm trường cho thực thể đã có: `user`, `group`, và thực thể của plugin nếu plugin opt-in qua `module.CustomFieldTarget`. **Không** tạo thực thể hay API mới.

**Dữ liệu:**

Bảng `core.custom_field_defs`:
- `entity`, `key` (`^[a-z][a-z0-9_]{0,40}$`);
- `label{vi,en}`;
- `type`: string, text, number, bool, date, enum, multi_enum, email, url;
- `required`, `constraints` (min/max/pattern/options), `default`;
- `read_permission`, `write_permission`;
- `pii` (bool);
- `order`, `archived`, `version`.

Cột `custom jsonb NOT NULL DEFAULT '{}'`:
- thêm cho `core.users` và `core.groups` qua migration lõi;
- plugin tự thêm vào bảng của nó.
- Có index GIN cho các trường cần lọc.

**Server:**
- Validate theo định nghĩa trường khi POST/PATCH; trường lạ trả 422.
- Trường không có quyền đọc thì không trả; không có quyền ghi mà gửi lên thì trả 403.
- Audit dùng allowlist động theo key, chỉ ghi các trường `pii=false`.
- Trường `pii` đi vào DSAR và ẩn danh hoá.
- Export CSV thêm cột theo trường mà người export có quyền đọc.
- Lọc danh sách qua `cf.<key>=...` (chỉ áp cho trường được đánh dấu `filterable`).
- OpenAPI: `custom` là object có `additionalProperties`, kèm endpoint `GET /custom-fields?entity=` để client lấy schema.
- Archive định nghĩa trường thì dữ liệu giữ nguyên nhưng ẩn đi. Không cho xoá cứng khi trường còn dữ liệu.

**UI:**
- Quản trị › Hệ thống › "Trường tuỳ biến":
  - danh sách theo thực thể;
  - form tạo và sửa;
  - kéo thả thứ tự;
  - xem trước.
- Form của user, group và plugin tự render thêm phần "Thông tin bổ sung" từ schema (zod sinh lúc chạy).
- Trang chi tiết thêm thẻ hiển thị; DataTable thêm cột tuỳ chọn.

**Nghiệm thu:**
- Tạo trường enum bắt buộc cho user: form tạo user đòi nhập trường đó; API trả 422 nếu thiếu.
- Trường pii không xuất hiện trong audit, nhưng có trong DSAR.
- Ma trận quyền đọc/ghi có test.
- Schemathesis vẫn xanh.

---

## 5. Lịch và phân công (đề xuất)

| Tuần | Việc | Agent (song song) |
|---|---|---|
| 1 | P1 registry + gate + API · P3 CLI/sync · P4a trang quản trị plugin (dựa trên spec P1 công bố sớm) | P1 (Opus), P3 (Sonnet), P4 (Sonnet) |
| 1–2 | P2 nghĩa vụ dữ liệu khi tắt + event backlog + NOTIFY · P4b chuyển inventory thành plugin, viết docs, e2e | P2 (Opus), P4 |
| 2 | Review bảo mật độc lập cho P (Opus) → sửa → commit đợt P | — |
| 2 | M menu động | M1 (Sonnet), backend nhỏ |
| 2–3 | D dashboard động | D1 backend (Sonnet), D2 frontend (Sonnet) |
| 3 | F trường tuỳ biến | F1 backend (Opus), F2 frontend (Sonnet) |
| 3 | Review bảo mật cho M/D/F, chấm lại tuân thủ, cập nhật CHANGELOG và changeset | — |

Tổng cộng khoảng 3 tuần lịch. Mỗi đợt kết thúc bằng: chạy lại toàn bộ kiểm tra trên DB mới, rồi commit ở máy (không push).

Dải migration dự kiến:
- P: `20261220xxxx`
- M: `20261221xxxx`
- D: `20261222xxxx`
- F: `20261223xxxx`

## 6. Thay đổi API public (cần bump minor)

**Go:**
- `module.PluginManifest` (đọc từ `plugin.yaml`, nhúng bằng `go:embed`);
- `module.CustomFieldTarget`;
- `SettingDef.Schema`;
- mở rộng `defineModule` ở web, gồm: `widgets` có metadata, `settingsSchema`, `customFieldEntities`.

**Slot:** `home.widgets` có thêm field, thay đổi minor.

**Endpoint mới:** `/plugins*`, `/nav-overrides*`, `/me/nav`, `/me/dashboard`, `/dashboard-layouts*`, `/custom-fields*`.

## 7. Không làm trong kế hoạch này

- Cài plugin lúc runtime hoặc nạp code động (Go không hỗ trợ an toàn; sai nguyên tắc distroless và read-only).
- Builder tạo thực thể mới (mức B).
- Chợ plugin công khai.
- Sandbox plugin bằng role DB riêng. Ghi thành việc sau.
- Publish lõi lên registry (đang tạm dừng).


## 1.9 Cách ly plugin và chống khai thác (bắt buộc, người dùng yêu cầu "làm chặt chẽ")

Mục tiêu có hai mặt:
- Một plugin lỗi (panic, treo, rò kết nối, tải nặng) **không được kéo sập** lõi hay các plugin khác.
- Một plugin có lỗ hổng, hoặc bị cài mã độc qua chuỗi cung ứng, **không được vượt** ra ngoài phạm vi quyền đã khai báo.

Gin-Vue-Admin (GVA) là ví dụ ngược: plugin tự gắn route gin, dùng biến DB toàn cục (gorm) và có toàn quyền trên mọi bảng. Webkit **không** đi theo mô hình đó.

### 1.9.1 Manifest khai năng lực (capabilities), kiểu quyền của app Android
`plugin.yaml` có thêm khối `capabilities` khai mọi thứ plugin được phép làm:
- `routes`: các tiền tố path, mặc định `/<id>`; nếu khai thêm tiền tố khác thì không được trùng lõi.
- `public_routes`: route không cần đăng nhập, mỗi route bắt buộc ghi `reason`. Mặc định rỗng.
- `permissions`: tiền tố `<id>:`, hoặc tên resource đã khai.
- `audit_actions`, `events_publish`, `jobs`: tiền tố `<id>.`.
- `events_subscribe`: danh sách event của lõi hoặc plugin khác mà plugin được nghe.
- `core_read`: các view chỉ đọc của lõi được dùng, ví dụ `users_public`, `groups_public`.
- `egress`: host/port được gọi ra ngoài (mặc định không được gọi đâu cả).
- `secrets`: tên biến môi trường `WEBKIT_PLUGIN_<ID>_*`.
- `personal_data` (bool), `csv_exports`, `search`, `slots`.

Cách thực thi:
- **Lúc khởi động:** những gì plugin thực sự đăng ký phải nằm trong tập đã khai. Đăng ký vượt khai báo thì plugin bị đánh dấu `failed` và lõi vẫn chạy tiếp.
- **Trên UI:** trang Plugin hiển thị danh sách năng lực. Nếu năng lực thay đổi so với lần duyệt trước, plugin **không tự bật lại**; super admin phải xem phần khác biệt và duyệt lại (phiên elevated, có audit `plugin.capabilities_approved`).
- **Trong CI:** khác biệt năng lực của plugin cần CODEOWNERS duyệt.

### 1.9.2 Cách ly dữ liệu ở tầng Postgres (lớp phòng thủ chính)
- Mỗi plugin có **login role riêng** `webkit_plugin_<id>` cùng mật khẩu riêng, cấp qua Secret Helm. Plugin có **pgx pool riêng**, kích thước lấy từ manifest và có trần.
- Role này chỉ sở hữu schema `<id>` và **không có quyền nào** trên `core.*`.
- Không dùng `SET ROLE`, vì plugin có thể `RESET ROLE` để thoát.
- Plugin chỉ đọc được lõi qua các **view** trong schema `core_api` (ví dụ `core_api.users_public(id, name, status)`), và chỉ những view đã khai trong `core_read`, qua `GRANT SELECT`.
- Thao tác ghi vào lõi chỉ đi qua **hàm SECURITY DEFINER** do lõi cấp:
  - `core_api.audit_append(...)`: kiểm action có tiền tố `<id>.` và nằm trong allowlist, giữ hash chain;
  - `core_api.publish_event(...)`;
  - `core_api.enqueue_job(...)`.
  Nhờ đó dữ liệu plugin và audit vẫn ghi trong **cùng một transaction** trên pool của plugin.
- `module.Write`, `Deps.Audit`, `Deps.Events`, `Deps.Jobs` mà plugin nhận được sẽ tự đi qua các hàm này. Code plugin không phải đổi.
- Job migrate tạo role, grant và view. Cần quyền `CREATEROLE` cho role migrate; ghi rõ trong Helm và runbook. Pod app vẫn không có DDL.
- Postgres cố định `search_path` của role plugin là `<id>, core_api`.
- Phòng thủ chiều sâu: guard migration hiện có, cộng thêm bước kiểm tĩnh SQL trong `queries/` lúc chạy `check`.

### 1.9.3 Cách ly lỗi và tài nguyên
- **Recover** quanh mọi handler, job và subscriber của plugin. Plugin panic chỉ làm request đó lỗi 500, có log kèm `plugin=<id>`.
- **Trần cho từng plugin:**
  - số request đồng thời (semaphore);
  - timeout của request (≤ trần của lõi);
  - kích thước pool DB;
  - số worker job;
  - rate limit cho nhóm route của plugin.
  Vượt trần thì trả 503 kèm `Retry-After`; lõi không bị ảnh hưởng.
- **Cầu dao (circuit breaker):** quá N lần panic hoặc lỗi 5xx trong một cửa sổ thời gian thì plugin tự chuyển sang trạng thái `tripped`, xử lý như đang tắt. Đồng thời phát cảnh báo `WebkitPluginTripped` và ghi audit `plugin.tripped`. Admin phải bật lại bằng tay.
- **Khởi động:** plugin lỗi ở `Init` hoặc kết nối DB thì bị đánh dấu `failed`, lõi và các plugin khác vẫn lên. Riêng plugin khai `critical: true` thì server dừng.
- **Metric theo plugin:** `webkit_plugin_requests_total{plugin,…}`, panics, tripped, pool, semaphore. Dashboard có một hàng riêng cho plugin.

### 1.9.4 Gọi ra ngoài, bí mật, tài nguyên hệ thống
- `Deps.HTTP` của plugin là client đã gắn allowlist theo `egress`:
  - chặn IP nội bộ, link-local và metadata (169.254.169.254, fd00:ec2::254);
  - kiểm IP ngay lúc dial, nên chống được DNS rebinding;
  - có timeout và trần kích thước response.
- `Deps.Secrets.Get(name)` chỉ trả các biến `WEBKIT_PLUGIN_<ID>_*` đã khai.
- Go không chặn được `os.Getenv` hay `net.Dial` lúc chạy. Vì vậy phần này do **phân tích tĩnh bắt buộc trong CI** đảm nhận (`webkit-plugin check`, dựa trên go/analysis). Trong code backend của plugin **cấm**:
  - các package `os/exec`, `syscall`, `unsafe`, `plugin`, `net` (dial trực tiếp), `database/sql`, `github.com/jackc/pgx` (dùng thẳng), `go/internal/...`;
  - các hàm `os.Getenv`/`Setenv`/`Environ`, `http.DefaultClient`, `http.Get/Post`, `os.WriteFile`/`Create` ngoài thư mục tạm, `runtime/debug.SetMaxThreads`…;
  - goroutine không gắn ctx, tức `go func` ngoài helper `Deps.Go`. Mục này chỉ cảnh báo.
- Chạy thêm `go vet`, `gosec`, `govulncheck` cho plugin; với frontend chạy `npm audit`. Tất cả đều chặn CI.

### 1.9.5 Frontend
- Mỗi route, slot và widget của plugin được bọc **ErrorBoundary** riêng. Plugin lỗi chỉ hiện "Plugin X gặp lỗi" kèm request id; app không trắng trang.
- Luật ESLint cho `plugins/*/frontend`:
  - `boundaries`: chỉ được import `@hieunyit/webkit-*` và mã của chính plugin;
  - cấm `dangerouslySetInnerHTML`, `eval`, `new Function`, gán `window.location` ra ngoài;
  - cấm `fetch`/`XMLHttpRequest` trực tiếp, phải dùng typed client để có sẵn CSRF và If-Match;
  - cấm `localStorage` ngoài namespace `wk:<id>:`.
- CSP hiện có đã chặn inline script và script khác origin. i18n của plugin nằm trong namespace `<id>`.

### 1.9.6 Chuỗi cung ứng
- `plugins.lock` ghi nguồn, tag, commit và sha256 của cây nguồn mỗi plugin. `add` và `check` đều đối chiếu file này.
- Có `go.sum` và lockfile npm. Sinh SBOM, kiểm license theo allowlist.
- CI chạy riêng phần kiểm tĩnh plugin. Lệnh `add` từ chối mọi nguồn không pin.

### 1.9.7 Bộ test chống khai thác (bắt buộc)
Thêm fixture `plugins/_evil` (chỉ build trong test) thử các trò sau; tất cả phải bị chặn:
- truy cập DB lõi: `SELECT core.users`, `RESET ROLE`, `SET ROLE`, ghi `core.role_bindings`;
- gọi ra ngoài trái phép: tới `169.254.169.254`, tới host không khai;
- vượt khai báo: route không có quyền, route public không khai, giả action audit `rbac.*`, publish event `core.*`;
- đọc biến môi trường của lõi;
- làm hỏng tài nguyên: vòng lặp panic, giữ kết nối pool, request treo;
- phía web: widget ném lỗi lúc render.

Kết quả mong đợi: lõi vẫn khoẻ, plugin bị `tripped` hoặc `failed`, đúng metric và cảnh báo, và có audit.

**Bổ sung nghiệm thu P:** toàn bộ test ở 1.9.7 xanh, và review bảo mật độc lập (Opus) không còn lỗ ở mức High hoặc Critical.

**Ước lượng P sau bổ sung:** khoảng 14–16 ngày công, chạy song song khoảng 6–7 ngày lịch.

## 9. UI tham khảo Gin-Vue-Admin (áp vào P/M/D/F)

| GVA | Webkit áp dụng | Giai đoạn |
|---|---|---|
| 菜单管理: cây menu, kéo thả, icon picker, ẩn/hiện, menu mặc định | Trang "Menu", dạng cây kéo thả, có icon picker | M |
| 角色权限: tab Menu / API / Tài nguyên, đánh dấu bằng checkbox cây | Role editor dạng **cây quyền nhóm theo plugin/module**, có tab "Menu thấy được" (xem trước) | P4/M |
| API管理: danh sách endpoint theo nhóm | Trang "Danh mục API" (chỉ đọc): method, path, permission, plugin, deprecated; lấy từ registry đối chiếu với spec | P4 |
| 插件管理/市场 | Trang "Plugin": danh sách, năng lực, phụ thuộc, bật/tắt, cài đặt, trạng thái tripped/failed, hướng dẫn cài (không có chợ) | P4 |
| 字典管理 | "Từ điển": danh mục giá trị dùng chung cho enum của trường tuỳ biến và bộ lọc | F |
| 操作历史 | Đã có: Audit | — |
| Thanh tab trang đã mở (tags view) | Tuỳ chọn cá nhân "Hiện thanh tab", nhớ tối đa 10 trang | M |
| Ngăn kéo cài đặt bố cục (màu, kiểu sidebar, tab) | Mở rộng Cài đặt › Giao diện: sidebar gọn/đầy đủ, bật/tắt thanh tab, màu nhấn (giữ kiểm tương phản) | M |
| 表单生成器 / 代码生成器 | Chỉ làm trường tuỳ biến (mức A); thay sinh code bằng `webkit-plugin new` | F/P3 |

## 8. Câu hỏi cần chốt (ĐÃ CHỐT: theo mặc định) trước khi bắt đầu

1. **Bộ tạo biểu mẫu:** chỉ làm mức A như mục 4? Mặc định của kế hoạch là **chỉ mức A**.
2. **Menu và dashboard:**
   - Chỉ admin cấu hình (toàn cục và theo role)?
   - Hay cho thêm người dùng tự chỉnh bản riêng (ghim/ẩn menu, sắp xếp dashboard)?

   Mặc định của kế hoạch là **có cả bản riêng của người dùng**, admin có thể khoá lại qua `nav.allow_personal` và `dashboard.allow_personal`.
3. (Phụ) Thư mục plugin đặt ở `plugins/` của gốc repo? Mặc định là **có**, và `examples/` chỉ còn giữ `hello`.

## 10. Chế độ plugin out-of-process (đã duyệt 2026-12-12), làm sau P7

**Mục tiêu:** code plugin không tin cậy không chạy trong process lõi, không chạy trong origin của UI quản trị, và không có kết nối nào tới DB lõi.

**Mô hình chạy:**
- Plugin là một service HTTP riêng (container). Nó tự khai `runtime: remote` và `endpoint` trong `plugin.yaml`.
- Lõi giữ registry, gate, cầu dao và bước duyệt năng lực như mode in-process.

**Route:**
- Lõi reverse-proxy các route đã khai (`/api/v1/<prefix>`) sang plugin.
- Lõi làm hết phần xác thực, If-Match/idempotency và kiểm `x-permission` theo từng route (dựa vào spec của plugin), trước khi request tới plugin.
- Plugin nhận request kèm JWT ngắn hạn do lõi ký. JWT ghi actor, quyền hiệu lực trong phạm vi plugin, scope và request_id.
- Plugin không bao giờ thấy cookie hay token gốc của người dùng.

**Plugin gọi lõi:**
- Qua "Plugin API" (`/plugin-api/v1/*`). Token là client credential riêng của plugin, có giới hạn đúng năng lực đã duyệt: audit append (lõi tự tính hash), publish event, enqueue job, notify, đọc users_public/users_contact, settings của chính plugin.
- Có rate limit và audit theo từng plugin.

**DB:**
- Plugin dùng DB hoặc schema riêng, chỉ có credential của riêng nó, và không thấy `core` theo bất kỳ đường nào.
- Migration nằm trong container của plugin. Lõi không chạy SQL của plugin.

**Job và event:**
- Lõi đẩy event và job tới endpoint của plugin: webhook có ký HMAC, giao ít nhất một lần, retry, có dead-letter.
- Nghĩa vụ dữ liệu (DSAR, ẩn danh, retention) gọi qua endpoint bắt buộc của plugin, có timeout và báo lỗi.

**Frontend:**
- UI của plugin không tin cậy chạy trong `<iframe sandbox>` ở **origin riêng**.
- Giao tiếp với shell qua `postMessage` có schema: điều hướng, toast, theme, lấy token hiển thị ngắn hạn.
- Plugin không đọc được DOM, cookie hay localStorage của app.
- Có CSP riêng cho origin plugin.

**Vận hành:**
- Helm có sub-chart hoặc values cho từng plugin remote, NetworkPolicy chỉ cho phép lõi ↔ plugin, và mTLS (tuỳ chọn).

**Kiểm tra:**
- Port `_evil` sang dạng remote, chứng minh rằng ngay cả code tuỳ ý trong container plugin cũng không làm được gì ngoài năng lực đã duyệt.
- e2e cho một plugin remote mẫu.

**Ước lượng:** khoảng 10–12 ngày công, chạy song song khoảng 1,5–2 tuần lịch.
