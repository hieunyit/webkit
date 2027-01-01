# Plugin

Plugin là module gắn thêm, nằm trong `plugins/<id>/` và có manifest `plugin.yaml`. Thiết kế: docs/plans/PLATFORM-EXT-PLAN.md; hợp đồng: docs/plans/plugin-contract.md.

Hướng dẫn liên quan: [plugin-isolation.md](plugin-isolation.md) (role database, core_api, egress, secret), [module-authoring.md](module-authoring.md) (API module mà plugin dùng), [plugin-profiles.md](plugin-profiles.md) (profile quyền `standard@1` / `internal@1`, `capabilities.use`, thay đổi quyền so với thay đổi metadata), runbook §2.1b (vận hành).
Nên viết plugin hay module thường? Xem [module-vs-plugin.md](module-vs-plugin.md).
Cho công cụ AI truy cập webkit do triển khai quản lý: xem [mcp.md](mcp.md).
Plugin tham chiếu là `plugins/inventory` (CRUD, scope, import/export CSV, tìm kiếm, thao tác hàng loạt, DSAR, chuyển quyền sở hữu); `examples/hello` là module thường nhỏ nhất.

## Bố cục

```
plugins/<id>/
  plugin.yaml          # manifest: định danh, requires, limits, capabilities (thứ duy nhất core tin)
  manifest.go          # sinh ra: go:embed plugin.yaml (package <id>)
  openapi.go           # tuỳ chọn: go:embed api/<id>.openapi.yaml (inventory: gộp vào /api/docs, x-plugin: <id>)
  api/<id>.openapi.yaml
  backend/             # Go package: Module cài đặt module.Plugin; migrations/ (chỉ schema <id>), queries/, store/
  frontend/            # npm workspace @webkit-plugin/<id>: index.ts = defineModule, pages/, slots/, i18n/
  README.md
```

`cmd/server/plugins_gen.go` (`app.UsePlugin(<id>backend.New())`) và `web/apps/<app>/src/plugins_gen.ts` (`export const plugins: PluginLoader[]`, mỗi plugin một dynamic import) do `webkit-plugin sync` sinh ra; ứng dụng nạp chúng trước: `loadPlugins(plugins).then((loaded) => createApp({ modules, plugins: loaded }))`.
Thư mục bắt đầu bằng `_` là fixture (`plugins/_evil`, `plugins/_e2edep`): `sync`, `go build ./...` và mọi mẫu `./...` đều bỏ qua.

## Vòng đời

| Bước | Ở đâu | Điều gì xảy ra |
|---|---|---|
| Viết | `webkit-plugin new <id> [--crud]` | Tạo khung trống hoặc ví dụ CRUD (Go, OpenAPI, migration, frontend, i18n, test), rồi chạy `sync`. |
| Review | Job CI `plugins` + CODEOWNERS | `check` (file sinh ra, SQL, analyzer Go, ESLint, `go vet`/gosec/govulncheck, npm audit, license); thay đổi `plugins.capabilities.json` cần CODEOWNERS duyệt. |
| Triển khai | Job migrate của Helm | Migration của core và plugin, rồi `pluginiso.Provision`: role `webkit_plugin_<id>`, grant, `core.plugin_grants`. Role migrate cần `CREATEROLE` (runbook §2.1b). |
| Lần chạy đầu | mọi pod | Trước `Init` của bất kỳ plugin nào, registry thêm dòng vào `core.plugins` với `enabled = default_enabled`; lần cài đầu chỉ được duyệt khi có mục khớp đã commit trong `plugins.capabilities.json`, nếu không plugin bắt đầu ở `pending_approval` và chưa được duyệt gì ([Lần cài đầu](#mức-cách-ly-tier-và-phê-duyệt)). Đặc quyền theo dòng đó trước khi `Init` chạy. |
| Kiểm tra lúc khởi động | mỗi lần khởi động | Đăng ký nằm ngoài `capabilities`, tên core đã sở hữu, `webkit_compat` không khớp, thiếu `requires`, lỗi `Init`/DB → `failed` (core vẫn chạy; `critical: true` thì dừng core). |
| Chạy | `enabled` | Route được phục vụ sau các lớp recover, concurrency, timeout, rate limit và breaker; job/event được nhận theo `job_workers`. |
| Tắt | Admin › System › Plugins (cần nâng quyền, If-Match, audit `plugin.disabled`) | 404 `plugin_disabled`, ẩn menu/slot/tìm kiếm/import/export (từ chối import `:commit` và job import/export đang chờ), không nhận job, event giữ ở `pending`, `Runner` dừng (chạy lại khi bật), không tìm thấy service, bỏ thông báo đang chờ, settings chỉ còn qua `/plugins/{id}/settings`. Plugin có `requires` bị chặn cũng bị chặn y như vậy ở mọi nơi (route, menu, `/meta`, job). `Init` vẫn chạy lúc khởi động với plugin đã tắt: các nghĩa vụ dữ liệu cần Deps của nó. Dữ liệu, role và nghĩa vụ dữ liệu (DSAR, ẩn danh, lưu giữ, chuyển tiếp audit, chuyển quyền sở hữu) vẫn còn. Bị chặn bằng 409 `plugin_required_by` khi còn plugin đang bật cần tới nó. |
| Ngắt | lúc chạy | Đủ `plugins.breaker.threshold` panic/5xx trong cửa sổ → `tripped` trên mọi pod (NOTIFY), audit `plugin.tripped`, alert `WebkitPluginTripped`. Thời gian ngắt kéo dài một khoảng chờ (`plugins.breaker.cooldown`, mặc định 5 phút, từ 30 giây tới 1 giờ); sau đó một pod đưa plugin trở lại phục vụ (audit `plugin.recovered`). Ngắt lại trong `plugins.breaker.reset_after` (30 phút) thì khoảng chờ tăng gấp đôi, tới `plugins.breaker.max_cooldown` (1 giờ); sau `plugins.breaker.max_recoveries` (5) lần ngắt liên tiếp thì chỉ `:enable` mới gỡ được (`state_reason: breaker_exhausted`). `:enable` luôn phục hồi ngay; `:disable` kết thúc lần ngắt và plugin giữ trạng thái tắt. `plugins.breaker.auto_recover: false` trả về cách chỉ người vận hành mới phục hồi được. |
| Đổi capability | lần triển khai sau | Hash khác với hash đã duyệt → `pending_approval` (bị chặn) cho tới khi super admin xem diff và duyệt (`plugin.capabilities_approved`). |
| Gỡ bỏ | bản build không có nó | `missing`: dòng, schema, role và dữ liệu được giữ (runbook §2.1b bước 6 để xoá). |

## Bốn quy tắc an toàn

1. **Khai báo mọi thứ.** Route, route công khai (kèm lý do), permission, audit action, event, job, setting, view của core, host egress, secret, thông báo, dữ liệu cá nhân, loại CSV, tìm kiếm, bộ lọc đã lưu, slot: bất cứ thứ gì đăng ký mà không khai báo đều làm plugin hỏng lúc khởi động (kể cả slot ở frontend: `sync` chuyển các slot đọc từ `frontend/index.ts` sang server qua `plugins_gen.go`, và `check` so chúng trong CI); capability đã khai báo mà thay đổi thì cần duyệt lại (super admin). Đừng bao giờ dùng lại tên của core hay của plugin khác.
2. **Schema riêng, chỉ tới core qua `core_api`.** Bảng nằm trong schema `<id>`; SQL không bao giờ nêu tên `core.*` (kể cả khoá ngoại: inventory kiểm chủ sở hữu qua `core_api.users_public`). Đọc dữ liệu core qua các view `core_read` đã khai báo (danh sách: `contracts/core-api/catalog.yaml`, [plugin-isolation.md](plugin-isolation.md), mục `core_api`), ghi qua `Deps.Audit/Events/Jobs/Notify` (các hàm SECURITY DEFINER kiểm lại mọi tên).
3. **Không có quyền ngầm.** `Deps.DB` (pool riêng), `Deps.HTTP` (allowlist egress), `Deps.Secrets` (`WEBKIT_PLUGIN_<ID>_*`), `Deps.Go` (goroutine). Không `os.Getenv`, `net.Dial`, `http.DefaultClient`, `os/exec`, `database/sql` hay pool pgx tự tạo, `unsafe`, `syscall`, không ghi file ngoài thư mục tạm; ở frontend: chỉ dùng client có kiểu, không `fetch`/XHR, `eval`, `dangerouslySetInnerHTML`, điều hướng ra ngoài, `localStorage` ngoài `wk:<id>:`. `webkit-plugin check` từ chối tất cả trong CI.
4. **Hỏng thì hỏng nhỏ, và chịu được việc bị tắt.** Giữ request và giao dịch ngắn (watchdog của core kết thúc phiên DB của plugin nằm chờ trong giao dịch hoặc giữ khoá quá trần), viết handler nghĩa vụ (ẩn danh, chuyển quyền sở hữu, lưu giữ) idempotent, và chấp nhận có thể bị tắt hoặc ngắt bất cứ lúc nào: event chờ ở `pending`, job giữ `queued`, dữ liệu không bị đụng tới.

## Plugin là code tin cậy, không phải sandbox

Plugin được biên dịch vào binary của server và chạy **trong cùng tiến trình** với core. Các lớp cách ly là phòng thủ nhiều lớp để giới hạn thiệt hại của một lỗi; chúng không phải sandbox, và cài một plugin nghĩa là tin code của nó như tin code của core. Hãy review nó (CODEOWNERS), ghim phiên bản (`plugins.lock`) và giữ `check` xanh.

Nói thẳng: plugin trong tiến trình mà lách được phân tích tĩnh (`unsafe`, `//go:linkname`, cgo, dependency độc hại hoặc bị chiếm quyền, lỗ hổng của analyzer) **có thể đọc và ghi bộ nhớ của cả tiến trình**: pool DB của core, khoá HMAC của audit, khoá session và token, các plugin khác. Các kiểm soát ở database bên dưới bảo vệ **đường dữ liệu** mà một plugin đúng mực sử dụng; chúng không bảo vệ tiến trình. Ranh giới thật cho code không tin cậy là **ngoài tiến trình** (một tiến trình hoặc container riêng với credential riêng, nói chuyện với core qua API có xác thực); chế độ này đã được duyệt và nằm trong kế hoạch (DECISIONS 2026-12-12). Trong lúc chưa có, đừng cài plugin mà bạn sẽ không merge vào core.

Các lớp này đảm bảo những điều sau với plugin nằm trong khuôn khổ `check` (được kiểm bằng bộ test chống khai thác và `go/internal/platform/pluginiso/plugin_escape_test.go`, trên database thật):
- `Deps` chỉ chứa closure: không field nào tới được service của core, pool core, khoá hay cấu hình;
- migration chạy khi đăng nhập bằng role của chính plugin; `DO`, `EXECUTE`, dollar quoting, `SECURITY DEFINER`, `GRANT`/`REVOKE`, đổi role đều bị `check` và job migrate từ chối;
- capability do bản cập nhật thêm vào không dùng được cho tới khi duyệt (ở Go và ở database), Deps.Go chỉ chạy khi plugin đang hoạt động, Init có hạn chót (`plugins.init_timeout`, 30 giây);
- plugin không bao giờ giữ đầu chuỗi audit; dòng audit của nó mang actor do core xác thực;
- role database không đọc hay ghi được `core.*`, không đổi được role, không giả mạo được tên audit/event/job/thông báo;
- client egress không tới được metadata, địa chỉ riêng, host chưa khai báo hay đích redirect;
- `Deps.Secrets` chỉ trả về biến của plugin đã khai báo, không bao giờ là của core hay mật khẩu DB của chính nó;
- panic, treo, giữ pool hoặc widget bị crash chỉ ảnh hưởng tới plugin đó (500/503/`tripped`/thông báo crash).

Rủi ro còn lại (đã chấp nhận và ghi nhận):
1. **Chung không gian địa chỉ.** Go không thể chặn một lời gọi lúc chạy: code lọt qua phân tích tĩnh (`unsafe`, `go:linkname`, cgo, dependency có lỗ hổng hoặc độc hại) đọc được bộ nhớ tiến trình, biến môi trường (khoá, DSN của core) hoặc mở socket, và khi đó các kiểm soát ở database không áp dụng. Chỉ giảm thiểu được: `check` (analyzer với allowlist import webkit, gosec, govulncheck, diff dependency bên thứ ba) là bắt buộc trong CI, dependency được ghim và kiểm license, `go.mod`/`go.sum`/`go/platform/**`/`go/module/**`/`go.mod` của plugin do CODEOWNERS review, và review bao trùm toàn bộ cây plugin. Code không tin cậy cần chế độ ngoài tiến trình (trong kế hoạch).
2. **Chung CPU và bộ nhớ.** Giới hạn đồng thời, timeout, kích thước pool và số worker chặn phần của plugin, nhưng vòng lặp bận không để ý context hoặc rò rỉ bộ nhớ sẽ ảnh hưởng cả pod. Giảm thiểu: breaker, metric và alert theo plugin, giới hạn của pod; tắt plugin từ giao diện.
3. **Không thể giết goroutine.** Handler không để ý context giữ chỗ trong semaphore cho tới khi trả về (bên gọi nhận 503 `plugin_unavailable`, core không bị ảnh hưởng).
4. **Quy kết audit.** Core chỉ nối mục audit của plugin vào chuỗi khi MAC của mục (do dịch vụ audit của core tính) hợp lệ, và actor là người core đã xác thực. Phần còn lại: chỉ là đường thoát cùng không gian địa chỉ ở điểm 1.
5. **Thao tác qua hai pool không nguyên tử.** Dòng dữ liệu của plugin và sổ sách của core là hai giao dịch trên hai pool: import CSV commit dữ liệu plugin (kèm audit) trước, rồi mới tới trạng thái import; chuyển quyền sở hữu và ẩn danh chạy dưới dạng job nghĩa vụ sau giao dịch của core. Crash ở giữa để lại trạng thái thử lại được, không bao giờ là một giao dịch plugin ghi dở.
6. **Frontend.** Bundle của plugin chạy trong origin của ứng dụng: ESLint và CSP chặn các đường hiển nhiên, ErrorBoundary khoanh vùng crash, mỗi plugin có cache React Query riêng, nhưng bundle độc hại vẫn gọi được API với tư cách người dùng. Mức tin cậy giống backend.

## Mức cách ly, tier và phê duyệt

Mỗi manifest chọn một mức (`isolation:`, DECISIONS 2026-12-12 "Ba mức cách ly plugin", hợp đồng §R). Recover, breaker, giới hạn và timeout, cổng chặn cùng nghĩa vụ dữ liệu, audit, CSP và chặn SSRF ở egress áp dụng cho tất cả.

| | `trusted` | `isolated` (mặc định) | `remote` |
|---|---|---|---|
| Dành cho | phần mở rộng core do nhóm tự viết | plugin nội bộ hoặc đã review | bên thứ ba / không tin cậy (bản build này chưa có runtime) |
| Database | role core trên pool riêng gồm `db_pool` kết nối: JOIN, FK và chung giao dịch với `core.*`; migration chạy bằng role migrate | role `webkit_plugin_<id>` và pool riêng; thêm `plugin_read`, `core_references`, nhiều view `core_api` hơn | không có (API token) |
| `pluginlint` / ESLint | chỉ cảnh báo | chỉ báo lỗi với nhóm nguy hiểm (unsafe, linkname, cgo, env/config/file của core, kết nối DB, mạng thô và HTTP client mặc định, `ServerContextKey`, reflect, và những gì dừng hay thay đổi cả tiến trình: `os.Exit`, `log.Fatal*`, `go` trần, `os/signal`, `os.Chdir`, giới hạn runtime); quy tắc khác là cảnh báo | không áp dụng |
| `dependencies:` | không cần (review go.sum) | không cần (review go.sum; module chưa khai báo là cảnh báo) | bắt buộc |
| Phê duyệt | chỉ `git`, và `check` hỏng nếu không có quy tắc CODEOWNERS có chủ bao phủ `plugins/<id>/` | `git` (mặc định) hoặc `ui` | `ui` |

```yaml
isolation: isolated          # trusted | isolated | remote
approval_mode: git           # git (mặc định khi chạy trong tiến trình) | ui (mặc định và là giá trị duy nhất cho remote)
tier: standard               # light | standard | heavy
requires: [inventory]
capabilities:
  plugin_read: [inventory.resources_summary]   # SELECT trên inventory_api.resources_summary (inventory phải export nó)
  exports: [totals]                            # view trong schema <id>_api mà plugin khác được đọc
  core_references: [users]                     # FK: REFERENCES core.users(id) ON DELETE CASCADE | SET NULL
```

**Chế độ duyệt `git`.** `webkit-plugin sync` ghi các field manifest liên quan tới phê duyệt của mọi plugin vào `plugins.capabilities.json` (CODEOWNERS) và nhúng file đó vào `cmd/server/plugins_gen.go` (`app.PluginGitApprovals`). Lúc khởi động, plugin có manifest trùng với mục đã commit được duyệt bởi chính lần triển khai: không qua `pending_approval`, audit `plugin.capabilities_approved` với `approved_by: deploy`, sha256 của file và commit của bản build. Nếu không, plugin chờ ở `pending_approval`; plugin cô lập khi đó duyệt được trên giao diện (super admin), còn plugin trusted chỉ được duyệt bằng triển khai (`:approveCapabilities` → 409 `capability_not_approved`, `approval_mode: git`). Trong lúc chờ, plugin có `plugin.yaml` ghi `trusted` vẫn chạy cô lập: role riêng, chốt chặn migration của plugin. Phê duyệt chính là lượt review pull request, nên branch protection phải yêu cầu job CI `plugins` và review của code owner ([plugin-isolation.md](plugin-isolation.md), mục "Ai quyết định một plugin là trusted").

**Lần cài đầu.** Plugin cài lần đầu chỉ được duyệt nhờ mục khớp đã commit trong `plugins.capabilities.json` (`approval_mode: git`). Nếu không có (không có mục, manifest khác, hoặc `approval_mode: ui`), nó bắt đầu ở `pending_approval` và chưa được duyệt gì (không route, job, event hay `core_api`), bất kể mức cách ly, cho tới khi super admin duyệt plugin cô lập ở System › Plugins hoặc một lần triển khai mang tới mục khớp (plugin trusted: chỉ bằng triển khai). Khi phát triển trên máy và trong bộ test, `plugins.approval.dev_auto_approve: true` (hoặc `WEBKIT_PLUGINS_APPROVAL_DEV_AUTO_APPROVE=true`, mặc định false) duyệt lần cài đầu của plugin cô lập theo manifest của nó; plugin trusted vẫn cần mục đã commit. Server từ chối khởi động với thiết lập này ở production (`app.deploy_env: production`). Plugin đã duyệt giữ phê duyệt qua các lần nâng cấp và khởi động lại: hash duyệt không đổi thì không cần gì, hash đổi thì chờ ở `pending_approval`.

**Cổng lúc build.** Chạy `webkit-plugin check` trong repo build image server (ở repo này là job CI `plugins`). Lệnh báo lỗi khi `plugins.capabilities.json` không khớp manifest, ví dụ plugin xin thêm capability mà chưa ai chạy `sync`, hoặc file bị sửa tay. Thiếu cổng này thì chỉ sau khi deploy mới thấy lệch: plugin nằm ở `pending_approval` và chỉ giữ capability cũ. Job CI nào chép plugin vào bản checkout Webkit rồi chạy `sync` thì sinh lại file, nên không kiểm được gì: hãy chạy `check` trên cây đã commit dùng để build image.

**Tier** đặt các giới hạn mặc định; mọi `limits.*` đều ghi đè được, luôn nằm trong trần của core:

| tier | db_pool | concurrency | job_workers | rate_limit req/s | burst |
|---|---|---|---|---|---|
| light | 2 | 16 | 1 | 200 | 400 |
| standard (mặc định) | 4 | 64 | 2 | 500 | 1000 |
| heavy | `plugins.max_db_pool` | `plugins.max_concurrency` | `jobs.concurrency` | 2000 | 4000 |

`plugins.max_rate_limit` nay mặc định là 5000 (trước là 1000); mặc định cũ 50 req/s mỗi plugin đã bóp inventory trong bài test tải (docs/PERF.md). Burst tối đa bằng hai lần `plugins.max_rate_limit`. Plugin đang chờ duyệt chạy với tier standard.

**Cấp phát** `plugins.provisioning: managed | external` (webkit.yaml): với `external`, job migrate không tạo role và không cấp gì trên core/core_api; `server migrate --plugin-sql <file|->` (hoặc `webkit-plugin sync --dba-sql <file>`) ghi script cho DBA, và job migrate kiểm lại role. Bảng cho RDS / Cloud SQL / Azure: [plugin-isolation.md](plugin-isolation.md), mục "Postgres được quản lý sẵn".

## Viết plugin

```sh
make plugin-sync                         # sau mỗi lần đổi manifest/spec; commit các file sinh ra
node tools/webkit-plugin/bin/webkit-plugin.mjs new billing --name "Billing"
```

- Backend: cài đặt `module.Plugin` (`Module` + `Manifest() []byte { return <id>.Manifest }`), với hàm khởi tạo nêu ở `backend.constructor`. Phần còn lại là API module trong module-authoring.md; code không đổi giữa module thường và plugin (`module.Write`, `Deps.Record`, `Deps.Audit.InTx` giữ nguyên chữ ký).
- Nhận event theo lô: type-assert `Deps.Events` sang `SetBatchHandler(name, size, maxAttempts, fn)` (cách mà audit forwarder dùng). Chỉ nhận các subscription của chính plugin; batch handler có cùng mức cách ly với subscription đơn (recover, `job_workers`, breaker, `panics_total{kind="event"}`) và chạy trên pool của plugin.
- Chủ sở hữu và người dùng khác: `Deps.Users` (cần `core_read: [users_public]`; thêm `users_contact` khi API trả `UserRef` kèm e-mail).
- Ô chọn, danh bạ, nhóm và thành viên (plugin cô lập): `Deps.Directory` (`Users`, `Groups`, `Memberships`: tìm kiếm, trang keyset, `GetMany` theo lô, `module.LoadUsers` / `module.UserNames` để lấy tên cho một trang dữ liệu của bạn) và `Deps.CoreStats` (thống kê audit / đăng nhập, mặc định 30 ngày); bản giả cho unit test: `moduletest.NewDirectory`, `moduletest.CoreStats` (`go/module/moduletest`). Hướng dẫn: [core-api/directory.md, mục SDK Go](core-api/directory.md#sdk-go-depsdirectory).
- Frontend: `frontend/index.ts` export `defineModule({ id: '<id>', ... })`. `plugins_gen.ts` liệt kê mỗi plugin thành một chunk nạp lười (`() => import('@webkit-plugin/<id>')`); điểm vào của ứng dụng gọi `loadPlugins(plugins)` (webkit-core) trước `createApp`, nên thêm plugin không làm bundle ban đầu lớn lên. Trang, slot và bộ hiển thị nặng vẫn nên nạp lười.
- ESLint chạy với `noInlineConfig`: chú thích `/* eslint-disable */` không tắt được quy tắc plugin.
- File: `Deps.Storage` cần `capabilities.storage: {quota_mb, max_object_mb, max_objects}` (bị kẹp theo `storage.max_*`, hiện trong diff phê duyệt; thiếu nó thì mọi lời gọi là `ErrStorageNotDeclared`). Object nằm trong namespace của plugin, core giữ client bucket và credential (không cần mục `egress`). Tải lên: `go/platform/upload` ở server, `api.upload` + `UploadField` ở web (`fetch`/`XMLHttpRequest` thô vẫn bị cấm); ghi nhiều bước an toàn khi crash: `go/platform/twophase`; phần sót lại: `Extensions.OrphanCollectors` (tên `<id>.*`). Việc nặng (ffmpeg, PDF, diệt virus) chạy trong sidecar: [plugin-sidecars.md](plugin-sidecars.md). Tham khảo: `plugins/inventory/backend/attachments.go`, [module-authoring.md](module-authoring.md), mục "Lưu trữ file".
- Giới hạn DB: `limits.db_pool` đặt kích thước pool riêng của plugin (mặc định theo [tier](#mức-cách-ly-tier-và-phê-duyệt): 4 với `standard`, 2 với `light`; trần của core `plugins.max_db_pool` là 8; pool không giữ kết nối nhàn rỗi và đóng kết nối nhàn rỗi sau 2 phút). `limits.statement_timeout`, `limits.lock_timeout` và `limits.idle_in_transaction_timeout` (thời lượng, ví dụ `2s`) được đặt trên role đăng nhập của plugin lúc migrate (`ALTER ROLE webkit_plugin_<id> SET ...`), bị kẹp theo trần của core (`db.statement_timeout` và `limits.timeout` cho câu lệnh, `plugins.max_lock_timeout` 10 giây, `plugins.max_idle_in_transaction_timeout` 1 phút); không đặt thì mặc định là trần câu lệnh, 5 giây và 30 giây. Truy vấn chờ khoá lâu hơn `lock_timeout` sẽ hỏng (SQLSTATE 55P03) thay vì dồn đống sau một giao dịch của core; giao dịch bỏ ngỏ bị server cắt. Hãy giữ giao dịch ngắn và chỉ tăng `db_pool` khi `webkit_db_pool_wait_*{plugin="<id>"}` cho thấy phải chờ. Mẫu test tải: `tools/perf/plugins-lt.sh` (5 plugin sinh tự động, docs/PERF.md).
- Kế hoạch truy vấn: pool plugin để `plan_cache_mode` cho server (`auto`), nên sau năm lần chạy PostgreSQL có thể dùng lại generic plan của prepared statement. Bộ lọc gộp `(@x IS NULL OR col = @x)` đi kèm con trỏ keyset không dùng được biên index trong generic plan, và trang sâu khi đó phải đọc mọi dòng phía trước. Hãy chạy các truy vấn này qua `db.CustomPlans`, ví dụ `store.New(db.CustomPlans(pool))` với sqlc, để mỗi lần chạy được lập kế hoạch theo giá trị. Cách này chỉ có tác dụng trên pool, kết nối hoặc giao dịch: kiểu bọc của riêng bạn (pool có tracing) được truyền qua nguyên trạng và không có custom plan, nên hãy bọc pool trước rồi mới đặt lớp bọc của bạn quanh kết quả.

## File tạm: `Deps.Workspace`

Plugin mới không nên gọi thẳng `os.MkdirTemp` / `os.CreateTemp`: analyzer sẽ báo `workspace/prefer-deps-workspace` (cảnh báo, không bao giờ là lỗi; tắt bằng `//webkit:allow workspace/prefer-deps-workspace <lý do>`). Ví dụ đầy đủ cho mọi phần của SDK v2 kèm unit test: [plugin-dx-verification.md](plugin-dx-verification.md).

`Deps.Workspace` (`module.Workspace`) là thư mục tạm riêng của plugin trên host ứng dụng: mỗi plugin một thư mục tại `<plugins.workspace.dir>/webkit-workspaces/<deployment>/<plugin id>` (dir mặc định `<tmp>/webkit-plugin-workspaces`), mode 0700 (file 0600), không cần capability trong manifest. Dùng nó cho những gì nằm trên đĩa một lúc (bản export đang dựng, bản import đang giải nén); thứ cần sống sót thì thuộc về `Deps.Storage`.

```go
f, err := deps.Workspace.Create("exports/2026-12.csv") // thư mục cha được tạo sẵn; Append mở để ghi nối
// ... ghi; Close
r, err := deps.Workspace.Open("exports/2026-12.csv")    // List, Stat, MkdirAll, Remove, Usage
```

| Quy tắc | Giá trị (key trong `webkit.yaml` dưới `plugins.workspace.`) |
|---|---|
| Quota mỗi plugin | 256 MB (`quota_mb`); `max_file_mb` giới hạn một file (mặc định = quota) |
| TTL | file có lần ghi cuối cũ hơn 1 giờ bị xoá (`ttl`) |
| Dọn dẹp | mỗi 10 phút (`cleanup_interval`) |
| Đường dẫn | tương đối, phân cách bằng dấu `/`, không có `..`, không có đoạn rỗng hay `.`, không có `\`; nếu không là `ErrWorkspacePath`. Được phân giải trong một `os.Root`: symlink đi ra ngoài thư mục cũng bị từ chối |
| Quota | mỗi byte được đếm trước khi ghi, nên `Create`, `Append`, cắt file (`Create` đè lên file mà nơi khác đang mở), các lượt ghi nối trên một file và các file mở cùng lúc dùng chung một bộ đếm; lượt ghi vượt quota không ghi gì và trả `ErrWorkspaceQuota`. File bị xoá khi đang mở từ chối ghi tiếp (`ErrWorkspaceClosed`); file đang mở để ghi không bị hết hạn. Bộ đếm tính theo tiến trình |
| Vòng đời | plugin đã tắt, bị ngắt, failed, missing (đã gỡ) hoặc không xác định: lời gọi trả `ErrWorkspaceClosed` và thư mục bị xoá ở lần làm mới cache hoặc lần dọn kế tiếp; bật lại thì bắt đầu trống |
| Quyền sở hữu | `plugins.workspace.dir` phải trống hoặc đã chứa `webkit-workspaces`: nếu không ứng dụng từ chối khởi động, nên trỏ nhầm vào thư mục có dữ liệu khác cũng không làm mất dữ liệu đó. Thư mục của triển khai mang file đánh dấu `.webkit-workspace`; việc dọn chỉ xoá thư mục thật (không bao giờ là symlink) có tên dạng id plugin bên trong nó, và không xoá gì khi file đánh dấu không còn |
| Triển khai | `deployment` (mặc định suy từ `app.name`): nhiều triển khai có thể dùng chung một `dir`, mỗi triển khai chỉ dọn thư mục của mình. Các replica của cùng triển khai trên một volume chung dùng chung thư mục, và plugin bị ngắt ở một replica sẽ xoá sạch nó cho tất cả: nên dùng volume riêng cho mỗi pod, hoặc `deployment` khác nhau cho mỗi replica |

`os.MkdirTemp` vẫn chạy (thư viện cần đường dẫn thật phải dùng nó) và plugin cũ không bị đụng tới; code mới nên dùng Workspace. Giới hạn của mô hình: code plugin chạy trong tiến trình và vẫn gọi được `os`, nên quota chỉ áp cho API Workspace; muốn chặn cứng dung lượng đĩa cho mọi code plugin thì cần hệ điều hành hoặc container (volume riêng, hoặc giới hạn `ephemeral-storage` cho `plugins.workspace.dir`). Workspace là nil với thành phần core và module thường.

## Unit test không cần database: `go/module/moduletest`

`moduletest` là package công khai nhẹ (chỉ import `go/module` và phần cài đặt workspace, không import core) chứa bản giả của SDK trong `Deps`. `go/testkit` vẫn dành cho test tích hợp (database thật, vòng đời ứng dụng).

```go
k := moduletest.New(t) // Directory, Capabilities, Datasets, Workspace, Clock, Stats, đã nối với nhau
k.Directory.AddUser("Nguyễn Văn An")
k.Capabilities.Revoke(module.CapUsersDirectory) // thu hồi phê duyệt: Directory và Require nay trả *PermissionError
k.Capabilities.Grant("datasets_read:inv.stock")  // dataset ngoài datasets_read bị ẩn (ErrNotFound)
k.Clock.Advance(2 * time.Hour)
deps := k.Deps() // module.Deps với các bản giả đó, logger bỏ qua mọi thứ, config rỗng, Go gắn với test
```

`NewDirectory`, `NewCapabilities` / `CapabilitiesFromManifest`, `NewDatasets`, `NewWorkspace` (workspace thật trên `t.TempDir()`, `Sweep()` theo đồng hồ của bạn), `NewClock` và `CoreStats` cũng dùng riêng được. `testkit.NewDirectory`, `testkit.CoreStats` và `testkit.FoldName` còn lại dưới dạng lớp bọc. `webkit-plugin new --crud` sinh `backend/directory_test.go` trên `moduletest`.

## Test

- Unit/HTTP test của backend chạy module như mọi module khác: `webkit.New(cfg).Use(<id>backend.Module())` với `testkit` và `contract.Middleware(t, "../api/<id>.openapi.yaml")` (plugins/inventory/backend/*_test.go).
- Test cách ly đăng ký nó dưới dạng plugin: `app.UsePlugin(<id>backend.New())` + `installCore` + `Start(ctx, true)` cấp phát role của nó trên database test (go/webkit/inventory_plugin_isolation_test.go và các file plugin_* bên cạnh: inventory trên pool riêng, import CSV, chuyển quyền sở hữu, DSAR, tắt/bật).
- Bộ test chống khai thác: `plugins/_evil` (chỉ để test) thử SQL trên `core.users`/`core.role_bindings`, đổi role, giả mạo tên audit/event/job/thông báo, egress tới metadata/mạng riêng/host chưa khai báo và redirect, đọc env của core qua `Deps.Secrets`, đăng ký chưa khai báo hoặc trùng tên với core, vòng lặp panic, giữ pool, request kẹt và treo, và widget ném lỗi: `go/webkit/evil_plugin_test.go`, các test web cho bản build production và widget crash, và `webkit-plugin check` chạy trên một bản sao của fixture.
- E2e thật (`web/e2e/real/run.sh`, server build với `-tags e2e`): tắt inventory trong giao diện Plugin (ban đầu bị `plugins/_e2edep` chặn vì cần tới nó), menu biến mất, `/api/v1/resources` trả 404 `plugin_disabled`, bật lại, dữ liệu còn nguyên.

## Triển khai

1. Thêm id vào `pluginDB.ids` của Helm (chart tham chiếu có sẵn `[inventory]`); chart sinh và giữ mỗi plugin một mật khẩu trong `<release>-plugin-db`, hoặc đặt `pluginDB.existingSecret` (bắt buộc với Argo CD và các công cụ `helm template` khác: chart từ chối sinh mật khẩu khi không đọc được cluster).
2. Role migrate cần `CREATEROLE` và quyền sở hữu database (không cần superuser; trên PostgreSQL 16+, role plugin đã tồn tại từ trước cần `GRANT webkit_plugin_<id> TO <migrate> WITH ADMIN OPTION` một lần, Job migrate in ra đúng câu lệnh).
3. Cộng số kết nối của role vào bảng tính kích thước: `CONNECTION LIMIT = db_pool × plugins.max_pods + 2`. Server kiểm toàn bộ ngân sách lúc khởi động (`db.expected_replicas` × số kết nối mỗi pod, docs/PERF.md) và cảnh báo khi `db.expected_replicas` vượt `plugins.max_pods`.
4. Sau khi rollout, xem Admin › System › Plugins (trạng thái, capability) và hàng "Plugin" trên dashboard Grafana; các alert `WebkitPluginFailed`, `WebkitPluginTripped`, `WebkitPluginBacklog`, `WebkitPluginPendingApproval` nằm trong PrometheusRule.

## CLI: `webkit-plugin`

`tools/webkit-plugin` là CLI viết bằng Node (Node ≥ 20). Trong checkout của webkit nó không có bước cài riêng, nhưng dùng `yaml`, ESLint và openapi-typescript từ `web/node_modules`: với checkout mới, chạy `(cd web && npm ci)` trước. Lệnh không có trên `PATH`; hãy chạy theo đường dẫn script từ gốc repo (từ thư mục con thì dùng đường dẫn tuyệt đối của script, nó tự tìm gốc repo):

```sh
node tools/webkit-plugin/bin/webkit-plugin.mjs <command>   # hoặc: make plugin-sync / make plugin-preflight / make plugin-check
```

| Lệnh | Tác dụng |
|---|---|
| `new <id> [--name "<display>"] [--crud [--fields <json-file>]]` | Tạo `plugins/<id>/` (bố cục bên dưới) rồi chạy `sync`. `--crud` thêm API tài nguyên OpenAPI có kiểu, migration, handler Go có audit trong giao dịch và bảo vệ bằng ETag, trang danh sách theo ngôn ngữ với hộp thoại tạo/sửa/xoá. `--fields` thêm tối đa 20 field string/integer/number/boolean/enum đã kiểm tra vào spec, lưu trữ JSONB, phép kiểm của API và form theo ngôn ngữ. Hãy xem lại scope, cách ly tenant và quy tắc nghiệp vụ trước khi lên production. `<id>` khớp `^[a-z][a-z0-9_]{1,30}$` và không được kết thúc bằng `_api` (dành cho schema export; `new` vẫn ghi file, sau đó `sync` từ chối). |
| `sync [--no-gen-api]` | Kiểm tra và sinh lại mọi thứ suy ra từ manifest. Chạy sau mỗi lần đổi manifest hoặc spec, rồi commit kết quả. |
| `add <git-url>@<tag\|commit> [--path <subdir>] [--force]` | Lấy một plugin **đã ghim phiên bản** vào `plugins/<id>/`, ghi vào `plugins.lock`, chạy `sync`. Nguồn: chỉ `https://`, `ssh://`, `git@host:path` (từ chối `file://`, `ext::`, `git://`, `http://`, đường dẫn trên máy); `--path` phải nằm trong checkout sau khi phân giải symlink. `plugins.lock` thuộc CODEOWNERS. |
| `check [--skip s,…] [--only s,…] [--go docker\|local] [--base <ref>] [--sbom <file>]` | Cổng CI. Thoát khác 0 khi có bước nào hỏng. |
| `new <id> --profile standard\|internal[@<n>]` | Ghi `profile: <id>@<phiên bản>` (luôn ghim phiên bản) và `capabilities.use`. Chỉ cho plugin `isolated`. Với `--crud`: `use: [iam.directory]` và bản mẫu lưu người tạo, hiển thị tên qua Directory SDK. Xem [Phát triển plugin với CLI](#phát-triển-plugin-với-cli). |
| `capabilities list \| describe <tên>` | Tra cứu profile, bundle, view `core_read`, hàm `core_api`: rủi ro, dữ liệu cá nhân, mở rộng thành gì, SQL/SDK nào dùng. |
| `add capability <tên>… [--plugin <id>] [--profile <ref>]` | Khai báo quyền trong `plugin.yaml` (giữ comment), chạy `sync`, in diff quyền và có cần duyệt lại không. |
| `explain [<id>] [--base <ref>]` | Tập quyền có hiệu lực, hash duyệt, so với snapshot đã review trong git. |
| `doctor [<id>] [--base <ref>]` | Môi trường, manifest, file sinh ra, lock, SQL, quyền mà code dùng nhưng chưa khai báo. Lỗi có mã. |
| `preflight [<id>] [--fast] [--go docker\|local]` | Kiểm tra trên máy cho một plugin. Dùng `--fast` để nhận phản hồi nhanh trong lúc sửa. |
| `dev [<id>] [--once]` | `sync` + `doctor`, rồi chạy lại mỗi khi nguồn plugin đổi. |

`--skip` / `--only` chỉ dành cho lượt chạy trên máy. Lượt chạy bỏ bớt bước sẽ in `PARTIAL CHECK: skipped …` và không phải là kiểm tra đầy đủ. Khi có `CI` hoặc `GITHUB_ACTIONS`, CLI từ chối (thoát 1, không chạy gì) việc bỏ bất kỳ bước nào trong `generated`, `sql`, `analyzer`, `go`, `eslint`, `audit`, `licenses`; ở đó chỉ được bỏ `capabilities` và `sbom`.

`make plugin-preflight` là vòng kiểm tra ngắn cho tác giả: file sinh ra và lock capability, sinh kiểu OpenAPI, i18n, và (khi đã có bản build demo) ngân sách bundle. Trên checkout sạch, bước ngân sách được báo là bỏ qua vì cần bản build production; chạy `npm run build` trước nếu bạn cần số đo mới. Target này không thay cho `make plugin-check` hay CI.

### Phát triển plugin với CLI

Quy trình chuẩn cho một plugin nghiệp vụ mới:

```sh
# từ gốc repo; với checkout mới, chạy trước: (cd web && npm ci)
webkit-plugin() { node "$REPO/tools/webkit-plugin/bin/webkit-plugin.mjs" "$@"; }   # không có trên PATH
REPO="$PWD"
webkit-plugin new assets --crud --profile internal   # plugins/assets, profile internal@2, use: [iam.directory]
go mod tidy                                          # thêm dependency Go của plugin vào go.mod
(cd web && npm install)                              # thêm workspace của plugin vào web/package-lock.json
cd plugins/assets
webkit-plugin add capability iam.groups              # thêm bundle, sync, in diff quyền
webkit-plugin doctor assets                          # kiểm tra cấu hình, có mã lỗi và gợi ý
webkit-plugin preflight assets                       # cổng local trước khi commit
```

`<id>` của plugin có thể bỏ khi chạy lệnh bên trong `plugins/<id>/`; `add capability` nhận `--plugin <id>`.

**`new --profile`.** `--profile internal` được ghi thành `profile: internal@<n>` với `<n>` là bản mới nhất lúc tạo
(hiện là `internal@2`; cần bản 1 thì ghi rõ `--profile internal@1`; profile đã phát hành không bao giờ đổi). Profile chỉ dành cho `isolation: isolated`: `--profile` cùng `--isolation trusted` bị từ chối
(`WEBKIT-CAP-005`) trước khi ghi file nào. Với `--crud`, plugin khai `use: [iam.directory]` và bản mẫu:

- cột `owner_id` (người tạo, lấy từ actor của request) trong migration CRUD; API trả `owner_id`, `owner_name`;
- `backend/directory.go`: `withOwnerNames` đọc tên người tạo của cả trang bằng **một** lệnh `module.UserNames`
  (batch, không N+1), kiểm `Deps.Directory.Available()` (Directory là zero trong
  `testkit.NewWithDB` và với module lõi; plugin trusted và isolated đều có: khi đó `owner_name` là `null`);
- `backend/directory_test.go`: test không cần DB với `moduletest.NewDirectory()` (tên, batch một lần gọi, quyền bị từ chối);
- trang danh sách có cột "Người tạo".

Không có `--profile` thì bản mẫu CRUD giữ nguyên như trước (không đọc dữ liệu core).

**`capabilities list | describe`.** Đọc `tools/webkit-plugin/capability-catalog.json` (sinh từ
`contracts/core-api/*.yaml` bằng `make core-api-gen`, có thêm summary, cột, hàm của từng view) và bảng SDK
`lib/sdk-map.mjs`. `describe` nhận bundle (`iam.directory`), view (`users_contact`, `core_read:users_contact`), hàm
(`users_search`), capability (`notify`) hoặc profile (`internal`, `standard@1`); tên không có thì gợi ý tên gần đúng.

**`add capability`.** Nhận một hoặc nhiều tên: bundle (vào `capabilities.use`, cần `profile`; plugin chưa có profile
thì thêm `--profile <ref>` hoặc khai view trực tiếp như gợi ý), view `core_read`, hàm đọc (quy về view của nó),
`notify`, hoặc `<trường>:<giá trị>` (`jobs:assets.reindex`, `audit_actions:…`, `events_publish:…`, `permissions:…`,
…). Lệnh sửa đúng chỗ trong file (giữ comment, thứ tự, kiểu viết), đọc lại và so với kết quả mong đợi: sửa không an
toàn được thì từ chối (`WEBKIT-MANIFEST-002`) và không ghi gì. Manifest sau khi sửa không hợp lệ (ví dụ job không có
tiền tố `<id>.`) thì khôi phục file cũ. Sau đó chạy `sync` và in diff quyền hiệu lực (kèm rủi ro, `!` cho L3/nhạy
cảm) và so với `HEAD`: "re-approval needed" hay "no re-approval". **Lệnh không bao giờ phê duyệt**: tập quyền mới vẫn
qua review CODEOWNERS của `plugins.capabilities.json` và admin duyệt lại sau deploy.

**`explain`.** In plugin, isolation, profile và các bundle; từng view Directory/Reporting ✓/✗ (qua bundle nào, rủi ro,
dữ liệu cá nhân, lệnh để thêm); hàm core; mạng (`egress`); hash duyệt; `plugins.capabilities.json` có cập nhật không;
và so với snapshot ở `--base` (mặc định `HEAD`): đã duyệt, chỉ đổi metadata, hay cần duyệt lại (kèm diff).

**`doctor`.** Chỉ đọc, không ghi file. Các nhóm: môi trường (Node ≥ 20, `web/node_modules`, docker hoặc go, git);
manifest (schema, profile/bundle, `requires`); file sinh và `plugins.lock` (gợi ý `webkit-plugin sync`, không bao giờ
sửa tay); workspace trong `web/package-lock.json`; trạng thái duyệt; quét SQL như `check`; code dùng quyền chưa khai
báo: lệnh SDK (`Directory.Users.Search` cần `users_directory`…, `WEBKIT-PERM-002`), `core_api.<object>` trong `.go`/
`.sql` (`WEBKIT-PERM-001`) hoặc dùng Directory SDK mà không kiểm
`Available()` (`WEBKIT-SDK-002`, cảnh báo). Gợi ý hiệu năng (N+1, quét tên…) là việc của analyzer trong `check`,
doctor không lặp lại. Thoát 1 khi có lỗi.

**`preflight`.** Các bước: `doctor`, kiểu API của frontend, analyzer, `go vet` + `go test` của plugin + `go build
./cmd/server`, `go` (vet, gosec, govulncheck), ESLint, `npm audit`, giấy phép, diff quyền. Go chạy trong `docker
golang:1.26` (hoặc `--go local`); đặt `WEBKIT_TEST_DB` để test DB của plugin chạy trên Postgres. Bước thiếu công cụ
được báo `skip` kèm lý do, không bao giờ báo `ok`; `doctor` lỗi thì các bước sau không chạy. Preflight không thay
`check`/CI. (`make plugin-preflight` là bước kiểm tra nhanh API/i18n/budget của cả repo, khác lệnh này.)

Chạy `webkit-plugin preflight <id> --fast` trong lúc sửa plugin. Chế độ này chạy `doctor`, kiểm tra kiểu API
do OpenAPI sinh, ESLint và diff quyền. Analyzer, build/test, công cụ Go, npm audit và kiểm tra giấy phép được
báo `skip`. Bỏ `--fast` để chạy bộ kiểm tra local đầy đủ trước khi commit.

**`dev`.** Chạy `sync` + `doctor`, in lệnh chạy backend/frontend, rồi theo dõi `plugins/<id>/` (manifest, spec, Go,
SQL, frontend) và chạy lại cả hai sau mỗi lần lưu, bỏ qua các file sinh (`manifest.go`, `frontend/api/`).
`--once`: một lượt rồi thoát. `dev` không tự phê duyệt quyền và không bỏ qua kiểm tra nào.

**Mã lỗi.** Lỗi có mã in theo dạng:

```
webkit-plugin: error WEBKIT-CAP-004: "iam.membership" is not in profile standard@1 (it is in internal@1; ...)
  hint: profiles offering it: internal@1, or without a profile: webkit-plugin add capability group_members_public group_member_counts
  docs: docs/vi/guides/plugin-profiles.md
```

| Mã | Ý nghĩa |
|---|---|
| `WEBKIT-CLI-001/002/003` | plugin không có / không xác định được plugin / giá trị option sai |
| `WEBKIT-ENV-001…005` | Node quá cũ / chưa `npm ci` trong `web/` / không có docker hay go / không phải git work tree / `go.mod` chưa `require` `dependencies` của plugin (chạy `go mod tidy`) |
| `WEBKIT-MANIFEST-001/002` | manifest không hợp lệ / không sửa tự động an toàn được |
| `WEBKIT-GEN-001`, `WEBKIT-LOCK-001` | file sinh, workspace lockfile hoặc `plugins.lock` chưa cập nhật: `webkit-plugin sync` |
| `WEBKIT-CAP-001…005` | tên quyền không có / không phải bundle / bundle cần profile / bundle không thuộc profile / profile cho plugin không isolated |
| `WEBKIT-PERM-001/002` | code dùng đối tượng `core_api` / lệnh SDK mà manifest chưa khai báo quyền |
| `WEBKIT-SDK-002` | Directory SDK dùng mà không kiểm `Available()` (cảnh báo) |
| `WEBKIT-SQL-001` | SQL của plugin bị từ chối (như bước `sql` của `check`) |
| `WEBKIT-APPROVAL-001` | tập quyền khác snapshot đã review: cần duyệt lại (thông tin) |

Lỗi cũ không có mã vẫn in như trước (`webkit-plugin: <thông báo>`).

### `new`

Để có ví dụ CRUD dựng từ metadata, tạo một file JSON như sau:

```json
{
  "fields": [
    { "name": "priority", "type": "enum", "required": true,
      "values": [{ "value": "normal", "label": { "vi": "Bình thường", "en": "Normal" } }, "urgent"],
      "label": { "vi": "Mức ưu tiên", "en": "Priority" } },
    { "name": "notes", "type": "string", "label": { "vi": "Ghi chú", "en": "Notes" } },
    { "name": "is_billable", "type": "boolean", "label": { "vi": "Tính phí", "en": "Billable" } }
  ]
}
```

Sau đó chạy `node tools/webkit-plugin/bin/webkit-plugin.mjs new help_desk --crud --fields ./fields.json`. Tên và giá trị enum phải là định danh hợp lệ; giá trị enum là một định danh trần hoặc `{ "value", "label": { "vi", "en" } }` (danh sách và form hiện nhãn). Field boolean có tên `is_*` hoặc `has_*` (quy tắc đặt tên API). Dữ liệu field được lưu trong cột JSONB `attributes` của bảng thuộc plugin. Bộ sinh không suy ra permission, quy tắc tenant hay SQL từ metadata của field.

`--crud` sinh ra những phần sau, và chúng đạt các phép kiểm dưới đây ở nguyên trạng (job CI `plugin-scaffold` chạy `tools/webkit-plugin/test/generated-e2e.sh` trên một plugin vừa sinh):

- **API**: danh sách với `page_size`/`page_token`/`include_total`, `order_by`, `q`, `status`, `created_at_*`, và `attrs.<field>` cho field enum và boolean; tạo (201 + `Location` + `ETag`, `Idempotency-Key`); đọc (`ETag`, `If-None-Match`); JSON Merge Patch và xoá bắt buộc có `If-Match`. Đạt Spectral theo `api/.spectral.yaml`.
- **Go**: `pagination.ServeList` + allowlist `query.Schema` cho danh sách, `module.Write` (một giao dịch cùng bản ghi audit) cho mọi lần ghi, kiểm field trong `backend/fields.go`. Đạt gofmt và golangci.
- **Test**: `backend/crud_test.go` chạy cả vòng đời trên `WEBKIT_TEST_DB` với `testkit.NewWithDBContract`, nên mọi response được đối chiếu với spec của plugin; `backend/plugin_test.go` kiểm manifest và chạy chốt chặn migration (`testkit.CheckPluginMigrations`) không cần database.
- **Web**: một route; tìm kiếm, bộ lọc, sắp xếp và trang nằm trong URL, bấm một dòng mở bản ghi dạng `?item=<id>` trong hộp thoại sửa (hộp thoại so sánh khi 412, xoá có xác nhận); lựa chọn và giá trị có/không hiện theo ngôn ngữ.

```
plugins/<id>/
  plugin.yaml                     manifest (capabilities mặc định là route [/<id>], permissions <id>:*, audit <id>.*)
  manifest.go                     sinh ra: package <id>, //go:embed plugin.yaml → var Manifest []byte
  api/<id>.openapi.yaml           OpenAPI (nguồn gốc)
  backend/plugin.go               module.Plugin: New(), Name(), Manifest(), Permissions, AuditActions, Migrations, Routes
  backend/handlers.go, plugin_test.go (manifest đọc được và bao phủ những gì module đăng ký)
  backend/migrations/<stamp>_init.sql, backend/queries/<id>.sql
  frontend/package.json           name @webkit-plugin/<id>; peerDependencies react + @hieunyit/webkit-*
  frontend/index.ts               defineModule; frontend/pages/, slots/, i18n/{vi,en}.json
  README.md
```

Spec, migration, trang danh sách và i18n lấy từ template của `create-webkit-app`.

`new <id> --isolation isolated|trusted --tier light|standard|heavy` ghi cả hai field (mặc định isolated, standard); `--isolation trusted` còn thêm `/plugins/<id>/ <chủ của /go/module/>` vào CODEOWNERS (và hỏng nếu không có file CODEOWNERS); `check` từ chối plugin trusted có file nào không được chủ sở hữu bao phủ. `check` theo đúng mức cách ly: pluginlint, ESLint và phần quét SQL chỉ cảnh báo với plugin trusted; với plugin cô lập, analyzer chỉ báo lỗi với nhóm nguy hiểm (`-webkitplugin.isolation`, còn lại là loại chẩn đoán `warning`).

### `sync`

1. Kiểm mọi `plugins/*/plugin.yaml` theo `tools/webkit-plugin/plugin.schema.json` (key lạ là lỗi, giống `module.ParseManifest`), cộng thêm: `id` = tên thư mục, `backend.package` nằm trong `plugins/<id>/`, tiền tố capability (`<id>:`, `<id>.` hoặc một resource đã khai báo), secret `WEBKIT_PLUGIN_<ID>_*`, `csv_lists ⊆ csv_exports`, tên package frontend.
2. Kiểm `webkit_compat` với phiên bản core (`web/packages/webkit-core/package.json`, hoặc `$WEBKIT_CORE_VERSION`); cùng ngữ pháp khoảng với `module.ParseSemverRange` (`>=1.2.0 <2.0.0`, `^1.2.0`, `~1.2.0`, dấu phẩy/dấu cách = AND).
3. Kiểm `requires`: mọi đích đều có trong `plugins/`, không có vòng lặp.
4. Chạy `web/scripts/gen-api.mjs --plugins-only`: `api/<id>.openapi.yaml` → `frontend/api/schema.d.ts` + `schema.zod.ts` (`npm run check:api` trong web/ cũng bao phủ plugin).
5. Ghi các file sau, sắp theo id và cho kết quả giống nhau từng byte:
   - `plugins/<id>/manifest.go`;
   - `cmd/server/plugins_gen.go`: `registerPlugins(app)` với một `app.UsePlugin(<id>backend.New())` cho mỗi plugin (`cmd/server/main.go` gọi nó);
   - `web/apps/<app>/src/plugins_gen.ts`: `export const plugins: PluginLoader[]` (chunk nạp lười). Hãy import nó **một lần bằng tay** ở điểm vào của ứng dụng, nạp bằng `loadPlugins(plugins)` từ `@hieunyit/webkit-core` và truyền kết quả vào `createApp({ modules: [...], plugins: loaded })` (xem `web/apps/demo/src/main.tsx`); sync cảnh báo khi điểm vào chưa import nó;
   - workspace `../plugins/<id>/frontend` trong `web/package.json` (sau đó chạy `npm install` trong web/ và commit lockfile; sync và check báo khi lockfile thiếu mục);
   - các glob `content` của Tailwind cho từng app, nằm giữa hai dấu `webkit-plugin:begin` / `webkit-plugin:end`;
   - `plugins/node_modules` → `../web/node_modules` (symlink được commit, để Vite và tsc phân giải import trần của plugin từ workspace web);
   - `plugins.lock` và `plugins.capabilities.json` (bên dưới).

Thư mục bắt đầu bằng `_` hoặc `.` (fixture như `plugins/_evil`) bị bỏ qua, giống cách `./...` của Go bỏ qua chúng.

### `add` và `plugins.lock`

`add` chỉ nhận tag semver (`v1.2.3`, phải tồn tại dưới `refs/tags/`) hoặc SHA commit đủ 40 ký tự; nhánh, SHA rút gọn và `HEAD` bị từ chối. Cây mã nguồn được chép không kèm `.git`; symlink bị từ chối. `plugins.lock`:

```json
{
  "lockfileVersion": 1,
  "plugins": {
    "billing": { "source": "https://git.example.com/acme/billing.git", "ref": "v1.0.0", "commit": "<sha>", "tree_sha256": "sha256:…" },
    "notes":   { "source": "local", "tree_sha256": "sha256:…" }
  }
}
```

`tree_sha256` băm mọi file của `plugins/<id>/` (đường dẫn, mode, nội dung; trừ `node_modules`/`dist`). Với plugin `local`, `sync` cập nhật nó. Với plugin đã ghim, nó cố định: bất kỳ thay đổi nào trên máy (hoặc cây tải về mà `sync` sinh lại ra khác) đều làm hỏng `sync`/`check`; `add` hoàn tác lượt tải. Muốn cố ý tách riêng một plugin đã ghim, đổi `source` thành `local`. Thay phiên bản ghim bằng `add … --force`.

### `check` (cổng CI)

| Bước | Hỏng khi |
|---|---|
| `generated` | manifest, compat hoặc requires không hợp lệ; bất kỳ file sinh ra nào, `plugins.lock`, liên kết node_modules, kiểu API của plugin hoặc mục workspace trong lockfile web bị cũ |
| `sql` | file `*.sql` nào của plugin (kể cả khi viết bằng `U&'…'`/`U&"…"`, vốn bị từ chối, hoặc escape `E'…'`, được giải mã trước khi quét) có chú thích goose khác `Up`, `Down`, `StatementBegin`, `StatementEnd` và `NO TRANSACTION` (`ENVSUB` sẽ mở rộng biến môi trường của job migrate; chốt chặn Go có cùng quy tắc), có `query_to_xml*`, hoặc nhắc tới `core.*`, `SET/RESET ROLE`, `SET SESSION AUTHORIZATION`, `RESET ALL`, `search_path`, `SECURITY DEFINER`, `DO`, `EXECUTE`, mọi đoạn dollar-quoted (`$$`, `$tag$`), `ALTER DEFAULT PRIVILEGES`, `LISTEN/NOTIFY`, advisory lock, gọi hàm `lo_*(…)`, `COPY … PROGRAM`, các hàm file trên server, `dblink`, `GRANT/REVOKE`, `CREATE/ALTER ROLE/SCHEMA/EXTENSION`. Thân hàm và đoạn dollar-quoted được quét như code. `CREATE FUNCTION` thường bằng `LANGUAGE sql`/`plpgsql` với thân `'...'` được phép: nó là `SECURITY INVOKER` và thuộc role plugin, cũng là role chạy migration |
| `analyzer` | bộ kiểm go/analysis (bên dưới); câu lệnh `go` trần là lỗi (dùng `Deps.Go`, nó recover panic) |
| `go` | `go vet`, `gosec` (v2.31.0), `govulncheck` (v1.11.0) trên `./plugins/<id>/...` |
| `eslint` | quy tắc frontend của plugin (bên dưới); cảnh báo được in ra và không làm hỏng. Cũng từ chối symlink, loại file không quy tắc nào đọc, CSS nạp từ origin khác và mục `package.json` nằm ngoài mã nguồn |
| `audit` | `npm audit --audit-level=high` cho từng workspace `@webkit-plugin/<id>` |
| `licenses` | dependency npm của workspace plugin, hoặc module Go mà package plugin dùng, có license không nằm trong `tools/webkit-plugin/license-allowlist.json` |
| `capabilities` | không bao giờ hỏng: in diff của `plugins.capabilities.json` so với `--base` (mặc định `origin/$GITHUB_BASE_REF`), cả trong phần tóm tắt bước của GitHub. File này có chủ trong `.github/CODEOWNERS`, nên thay đổi capability (hoặc plugin mới) cần code owner review |
| `sbom` | ghi SBOM CycloneDX 1.5 (plugin kèm hash cây/nguồn/commit, package npm và module Go của chúng) vào `dist/plugins.sbom.cdx.json` |

Các bước Go chạy trong `docker run golang:1.26` (image: `$WEBKIT_GO_IMAGE`, `make plugin-check` truyền `GO_IMG`) với volume cache `webkit-gomod`; CI dùng `--go local` với `actions/setup-go`. `npm audit`, `govulncheck` và việc tải `gosec` / `govulncheck` cần mạng; khi offline, bỏ chúng trên máy bằng `--skip audit,go`.

#### Analyzer Go (`tools/webkit-plugin/analyzer`)

Đây là một module Go riêng (giữ `golang.org/x/tools` ngoài `go.mod` của framework) với hai analyzer, được chạy bằng `webkit-plugin-lint -json -webkitplugin.deps=<id>=<mod>,… ./plugins/<id>/...` với `CGO_ENABLED=0 GOOS=linux GOARCH=amd64`, đúng cấu hình của image production (`go vet` cũng vậy). File `_test.go` không bị kiểm.

**Làm được gì và không làm được gì.** Analyzer bắt lỗi vô ý và các đường thoát hiển nhiên của plugin viết với thiện ý. Nó **không chặn được tác giả cố ý phá hoại**: dependency có thể giấu cùng những lời gọi đó, API mới có thể chạm tới cùng trạng thái, và Go không dùng `unsafe` vẫn có cách lách bộ kiểm tĩnh. Chế độ plugin ngoài tiến trình là để giải quyết việc đó; khi chưa có, chỉ cài plugin mà bạn sẵn sàng merge vào core.

Bị từ chối trong package của plugin:

- build constraint: mọi dòng `//go:build` / `// +build` hoặc hậu tố tên file `_<goos>`/`_<goarch>` trong file không phải test, và mọi file mà cấu hình production loại ra (trước đây file `//go:build !cgo` lọt vào image mà không bị kiểm);
- module bên thứ ba không có trong `dependencies:` ở mức cao nhất của manifest (mặc định từ chối; danh sách này thuộc hash duyệt nên dependency mới cần super admin duyệt). Từ chối cả khi đã khai báo: `prometheus/procfs`, `shirou/gopsutil`, `pressly/goose`, `golang-migrate/migrate`, `sqlx`, `gorm`, `bun`, `go-pg`, dialect của `ent` và driver SQL (tự mở kết nối hoặc đọc `/proc`); `oauth2.NewClient` (rơi về `http.DefaultClient`: hãy đặt `Deps.HTTP.StdClient()` vào context dưới khoá `oauth2.HTTPClient`); `http.ServerContextKey` và `http.LocalAddrContextKey` (`*http.Server` và listener của core lấy từ context của request);
- import: `os/exec`, `syscall`, `golang.org/x/sys/{unix,windows,execabs}`, `unsafe`, `plugin`, cgo (`import "C"`), `os/signal`, `database/sql[/driver]`, `pgx/v5/stdlib`, `lib/pq`, pgx v4, `net/http/pprof`, `net/smtp`, `net/rpc`, `log/syslog`, `reflect`, `net/http/httputil`, `net/http/httptest`, `runtime/debug`, `runtime/pprof`, `runtime/trace`, `debug/*`, `encoding/gob`, `expvar`, và package của plugin khác;
- package webkit: **chỉ** được dùng `go/module`, `go/platform/{errors,httpx,validate,crud,pagination,query,batch,etag,idempotency}` và các hàm thuần của `go/platform/db` (`NewID`, `IsNoRows`, `NotFound`, `IsUniqueViolation`, `Tx`, `WithTx`, `DefaultStatementTimeout`, `CustomPlans`, `CustomPlanQuerier`, `Querier`; không có `Connect*`/`Options`/`ListenConnConfig`). Mọi thứ khác, kể cả `go/platform/config`, `go/webkit`, `go/testkit` và `go/internal/...`, đều bị từ chối. Trong các package được phép, `pagination.KeyFor`/`SetMaxPageSize` và `errors.SetBaseURL` bị từ chối, còn `errors.Register`/`RegisterI18n` chỉ nhận mã hằng dạng `<id>.`;
- `net.FileConn`, `net.FileListener`, `net.FilePacketConn`, `os.NewFile`;
- môi trường: `os.Getenv/LookupEnv/Setenv/Unsetenv/Clearenv/Environ/ExpandEnv` (dùng `Deps.Secrets`);
- mạng: `net.Dial*`, `(*net.Dialer).Dial*`, `net.Listen*`, `net.Lookup*`, `tls.Dial*`, `http.DefaultClient`, `http.DefaultTransport`, `http.Get/Post/PostForm/Head`, `http.ListenAndServe*`/`Serve*`/`Handle*`, và việc tự tạo `http.Client`, `http.Transport`, `http.Server`, `net.Dialer`, `net.Resolver`, `tls.Dialer` (dùng `Deps.HTTP`), kể cả dưới dạng giá trị rỗng (`var c http.Client`), field hay field nhúng của struct, hoặc phần tử slice/map/array giữ theo giá trị (con trỏ như kết quả của `Deps.HTTP.StdClient()` thì được, đổi `Transport` của nó thì không); `net.DefaultResolver` và `(*net.Resolver).Lookup*`; `http.Dir(<đường dẫn host>)` và `http.ServeFile` (phục vụ `embed.FS` bằng `http.FileServerFS`);
- pgx trực tiếp: `pgx.Connect/ConnectConfig/ParseConfig`, `pgxpool.New/NewWithConfig/ParseConfig`, `pgconn.Connect*` (các kiểu như `pgx.Rows`, `pgtype.*`, `*pgxpool.Pool` từ `Deps.DB` thì được, nên code sqlc chạy bình thường);
- file: `os.WriteFile/Create/OpenFile/Open/ReadFile/ReadDir/DirFS/Mkdir*/Remove*/Rename/Symlink/Link/Chmod/Chown/…` trừ khi chứng minh được đường dẫn nằm trong thư mục tạm (`os.TempDir()`, `os.MkdirTemp`/`os.CreateTemp` với dir `""`, biến gán từ chúng và không bị gán lại, `filepath.Join(<temp>, "const", …)` / `<temp> + "const"` chỉ với hằng số và không có `..`). Dùng các hàm này như giá trị (`f := os.ReadFile`), `template.ParseFiles/ParseGlob`, `tls.LoadX509KeyPair` và `zip.OpenReader` theo cùng quy tắc. Với `Rename`/`Symlink`/`Link`, cả hai đường dẫn đều bị xét. Tên chỉ biết lúc chạy thì đi qua `os.OpenRoot(<temp>)` (`root.Create(name)`, `root.Open(name)`), nó giữ `..`, đường dẫn tuyệt đối và symlink trong phạm vi. File tĩnh thì đóng gói bằng `go:embed`;
- tiến trình/runtime: `os.Exit`, `os.Chdir`, `os.StartProcess/FindProcess`, `log.Fatal*`, `runtime.GOMAXPROCS`, `runtime/debug.Set*`/`WriteHeapDump`, `reflect.NewAt`, `reflect.Value.UnsafeAddr/UnsafePointer/Pointer`;
- `//go:linkname`, `//go:cgo_*`, và mã nguồn không phải Go (`.s`, `.c`, `.syso`, …) trong package plugin;
- mọi câu lệnh `go` (dùng `Deps.Go`; đây là lỗi).

Cài dependency test của CLI một lần bằng `npm ci --prefix tools/webkit-plugin --ignore-scripts` (gồm cả [client MCP cho developer](../../ai/DEVELOPER-MCP.md)). Chạy các test dạng bảng của nó (fixture tốt/xấu trong `analyzer/pluginlint/testdata`) bằng `make plugin-test`.

#### Quy tắc ESLint (`tools/webkit-plugin/eslint`)

`webkit-plugin check` chạy `web/node_modules/.bin/eslint -c tools/webkit-plugin/eslint/eslint.config.mjs` trên `plugins/*/frontend`. Dự án khác có thể dùng lại khối này bằng `pluginRules({ files, parser })` từ `tools/webkit-plugin/eslint/index.mjs`.

- `webkit-plugin/boundaries`: chỉ import từ `@hieunyit/webkit-{core,ui,app,testkit}` (gốc package; `@hieunyit/webkit-ui/styles.css`), `react`, `react-dom`, `react-i18next`, `i18next`, `zod`, `@tanstack/react-query`, `lucide-react`, dependency đã khai báo của plugin, và file tương đối bên trong `frontend/` của chính nó. Plugin khác (`@webkit-plugin/*`), import sâu, module có sẵn `node:`, URL và dynamic import không phải hằng đều bị từ chối;
- không `dangerouslySetInnerHTML`, gán `innerHTML`/`outerHTML`, `insertAdjacentHTML`, `document.write`, `eval`, `new Function`, URL `javascript:`;
- không `fetch`, `XMLHttpRequest`, `WebSocket`, `EventSource`, `navigator.sendBeacon`, `document.cookie`: dùng client có kiểu của `@hieunyit/webkit-core` (CSRF, If-Match, problem+json);
- `webkit-plugin/no-external-navigation`: `location = …`, `location.href = …`, `location.assign/replace(…)` và `window.open(…)` chỉ với hằng đường dẫn cùng origin (`"/…"`, không phải `"//host"`); `location.host` và tương tự thì không bao giờ;
- `webkit-plugin/storage-namespace`: `localStorage`/`sessionStorage` chỉ qua `getItem/setItem/removeItem` với key hằng bắt đầu bằng `wk:<id>:`; từ chối `clear()`, truy cập bằng tên tính toán và đặt alias cho đối tượng storage;
- `webkit-plugin/no-computed-global`, `webkit-plugin/no-global-alias`: `window`/`globalThis`/`self`/`document`/`top`/`parent`/`frames` chỉ ở dạng `window.<thành viên tĩnh>` (hoặc trong `typeof`): không `window[…]`, `Reflect.get(window, …)`, `const w = window`, `const { fetch } = window`, `x = globalThis` hay truyền chúng vào hàm;
- `webkit-plugin/no-beacon-element`: `src` của `Image` phải là hằng đường dẫn cùng origin (`"/…"`), và `createElement` với `script`, `iframe`, `link`, `object`, `embed`, `frame`, `base`, `meta` (hoặc với tag không phải hằng) bị từ chối; trong JSX cũng vậy, cùng với `<form action>` và `src` media là hằng trỏ sang origin khác;
- `Worker`, `RTCPeerConnection`, `WebTransport`, `indexedDB`, `caches`, `BroadcastChannel`, `serviceWorker`, `ownerDocument`, `contentWindow`, `.constructor`, `setHTMLUnsafe` và `srcdoc` bị từ chối; import có hậu tố của bundler (`?raw`, `?url`, `?worker`) hoặc đi qua đường dẫn `dist/` và `node_modules/` bị từ chối; không file nào của plugin được bỏ qua;
- `webkit-plugin/discouraged` chỉ cảnh báo: liên kết sang site khác, `createPortal`, `createRoot`.

`useQueryClient()` trong plugin trả về client riêng của plugin, dùng chung cho trang, slot và kết quả tìm kiếm của nó. Nó không invalidate được truy vấn của core; sau khi đổi dữ liệu core, hãy nạp lại qua truy vấn của chính plugin.

Các quy tắc này bắt những đường hiển nhiên lúc review; Content-Security-Policy (`connect-src 'self'`, `script-src`, `img-src`, `frame-src`) mới là kiểm soát thật trong trình duyệt.

### Target của make và CI

| Target | |
|---|---|
| `make plugin-sync` | `webkit-plugin sync` |
| `make plugin-preflight` | Kiểm tra nhanh API/file sinh ra/i18n và ngân sách bundle hiện tại nếu có |
| `make plugin-check [PLUGIN_BASE=origin/main] [PLUGIN_CHECK_ARGS=--skip audit]` | `webkit-plugin check` |
| `make plugin-test` | `node --test tools/webkit-plugin/test/*.test.mjs` + `go vet`/`go test` cho analyzer (docker) |

Job CI `plugins` (.github/workflows/ci.yml, action ghim theo SHA) gồm test của CLI và analyzer, Spectral trên spec của plugin, `webkit-plugin check --go local --base origin/<base>`, và SBOM tải lên dưới artifact `plugins-sbom`. `build-image` phụ thuộc vào job này.
