# Quy tắc bảo mật cho plugin: danh mục, mức độ, ngoại lệ

Trang này liệt kê mọi quy tắc mà `webkit-plugin check` (CI) và runtime plugin áp dụng cho một plugin, kèm mức độ, thứ được bảo vệ và các trường hợp báo nhầm đã biết. Liên quan: [plugins.md](plugins.md) (CLI, danh sách analyzer), [plugin-isolation.md](plugin-isolation.md) (runtime), [core-api/directory.md](core-api/directory.md) (SDK).

Lint không phải sandbox: plugin Go chạy trong tiến trình vẫn có thể gây hại theo cách mà kiểm tra tĩnh không thấy. Các quy tắc bắt lỗi vô ý và những lối thoát hiển nhiên; role database, lớp egress và việc duyệt mới là các kiểm soát đứng vững trước một plugin cố tình.

## Các mức độ

| Mức | Ý nghĩa | Áp dụng cho |
|---|---|---|
| **Error** | Làm hỏng `check` (CI) hoặc bị từ chối lúc chạy. Bảo vệ dữ liệu: dữ liệu core, đặc quyền, secret, egress, tính toàn vẹn của tiến trình. | plugin cô lập (mặc định) |
| **Warning** | Được in ra, không bao giờ làm hỏng. Gợi ý hiệu năng và quy ước, cùng mọi phát hiện trên plugin `trusted` (chạy bằng role core và được CODEOWNERS review như code core). | tất cả |
| **Không chặn** | Không có quy tắc. Dùng SQL thô trên `core_api` thay cho SDK, không dùng template CRUD, bố trí thư mục khác. | tất cả |

**Ngoại lệ.** Chỉ tắt được quy tắc mức Warning, mỗi lần một quy tắc trên một dòng, kèm lý do; phát hiện bị tắt vẫn được in ra (`suppressed: <file>:<line>: [<rule>] <reason>`, và được đếm trong ghi chú của bước):

```sql
-- webkit:allow perf/offset-pagination admin export, at most 3 pages
SELECT id FROM crm.items ORDER BY id OFFSET $1;
```

```go
for _, id := range ids[:3] {
	//webkit:allow perf/n-plus-one at most three ids
	u, err := deps.Directory.Users.Get(ctx, id)
```

Chú thích có tác dụng với chính dòng của nó và dòng kế tiếp. `webkit:allow` nêu một quy tắc mức Error, một quy tắc không tồn tại, hoặc không có lý do thì bản thân nó là một **Error**, và phát hiện vẫn còn. `webkit:allow` không tắt được gì là một Warning. Không có công tắc toàn cục: chỉ thị inline của ESLint luôn tắt (`noInlineConfig`), analyzer không có cờ "ignore", và bước `sql` không có danh sách ngoại lệ. `check --skip <bước>` dành cho lượt chạy trên máy (offline `audit,go`); CI chạy mọi bước, và dòng kết quả của bước bị bỏ qua ghi `skipped`.

## Danh mục quy tắc

"Trước" là mức độ với plugin cô lập trước đợt siết quy tắc; "Sau" là mức hiện tại. Dòng không đổi được ghi rõ. Cột bằng chứng nêu test chốt hành vi đó.

### Bước `sql` (`tools/webkit-plugin/lib/check.mjs`: `scanSql`, `lintSql`)

Bước này đọc mọi file `.sql` của plugin. Phân loại: `backend/sqlc/**` là prelude (chỉ sqlc đọc), `backend/queries/**` và các đường dẫn `queries:` trong `backend/sqlc.yaml` (trừ khi cũng là đường dẫn `schema:`) là query, còn lại là migration (`Module.Migrations` có thể embed từ bất kỳ thư mục nào).

| Mã quy tắc | Trước → Sau | Bảo vệ | Báo nhầm / bằng chứng |
|---|---|---|---|
| `sql/forbidden`: `core.*` (trừ `REFERENCES core.users/groups(id) ON DELETE CASCADE/SET NULL`) | Error, không đổi | truy cập thẳng core | alias tên `core` (`FROM t core`) bị từ chối ở đây và ở chốt chặn migrate: hãy đổi tên alias. `p6.test.mjs` |
| `sql/forbidden`: SET/RESET ROLE, SESSION AUTHORIZATION, RESET ALL, `search_path`, `set_config()`, các thiết lập đọc từ chuỗi | Error, không đổi | đổi role | `t4.test.mjs`, `p7.test.mjs` |
| `sql/forbidden`: GRANT/REVOKE, ALTER DEFAULT PRIVILEGES, CREATE/ALTER ROLE/USER/SCHEMA/EXTENSION/LANGUAGE/EVENT TRIGGER, ALTER SYSTEM, catalog về role | Error, không đổi | đặc quyền | `cli.test.mjs` |
| `sql/forbidden`: DO, EXECUTE, dollar quoting, chuỗi `U&`, `query_to_xml`/`ts_stat`, LANGUAGE khác sql/plpgsql, SECURITY DEFINER, chú thích goose ENVSUB | Error, không đổi | SQL giấu khỏi review, injection qua SQL động | `t4.test.mjs` |
| `sql/forbidden`: COPY PROGRAM, `pg_read_file` và họ hàng, `dblink`, advisory lock, `pg_notify`, LISTEN/NOTIFY | Error, không đổi | file trên server, kết nối, kênh của core | `cli.test.mjs` |
| `sql/forbidden`: large object `lo_*` | **Error với mọi định danh `lo_*` → Error với lời gọi `lo_*(…)`** (giống chốt chặn migrate) | file trên server qua large object | trước đây cột `lo_limit` / `lo_price` bị từ chối. `pr13-policy.test.mjs` (trước/sau + `lo_import(`, `"lo_export"(`, `pg_catalog.lo_import /**/ (`, `lo_creat` trong thân hàm) |
| `sql/forbidden`: `CREATE SCHEMA core_api` | **Error ở mọi nơi → chỉ được phép trong prelude của sqlc** | — (prelude không bao giờ chạy; migration vẫn không được phép và bị chốt chặn migrate từ chối) | sqlc cần schema này để suy ra kiểu khi đọc `core_api`. `pr13-policy.test.mjs` (trước/sau + `CREATE SCHEMA core`, `GRANT` trong prelude, `core.*` trong view của prelude, cùng file đó khi là migration) |
| `core-api/in-migration` | **mới, Error** | migration mà `server migrate` sẽ từ chối (trước đây check xanh nhưng migrate hỏng) | `pr13-policy.test.mjs` |
| `core-api/unknown-object` | **mới, Error** | gõ sai tên hoặc đối tượng ngoài hợp đồng (tên lấy từ `contracts/core-api/catalog.yaml`) | `pr13-policy.test.mjs` |
| `core-api/not-declared` | **mới, Error** | truy cập vượt manifest, ví dụ `users_contact` (nơi duy nhất có e-mail) mà không có `core_read: [users_contact]`. Cùng quy tắc với `pluginiso.Provision`: `core_read:<view>` cho các view và hàm directory, một capability không rỗng cho `publish_event` / `enqueue_job` / `audit_append` / `notify_send` | trước đây chỉ database từ chối lúc chạy. `pr13-policy.test.mjs`: mọi view **và** hàm trong catalog đạt khi đã khai báo và hỏng khi chưa |
| `perf/users-name-scan` | **mới, Warning** | LIKE/ILIKE/regex hoặc ORDER BY trên `name` của `core_api.users_public` / `users_directory` (quét mọi người dùng) → dùng `users_search` / `users_page` | JOIN được đối chiếu theo alias; cột `name` của chính plugin không bị báo. `pr13-policy.test.mjs` |
| `perf/offset-pagination` | **mới, Warning** | `OFFSET` với tham số hoặc ≥ 1000 → dùng keyset | `pr13-policy.test.mjs` |
| `policy/suppression` / `policy/unused-suppression` | **mới, Error / Warning** | xem phần Ngoại lệ | `pr13-policy.test.mjs` |

Với plugin trusted, mọi dòng đều là Warning (`r1.test.mjs`). Chốt chặn migrate (`go/internal/migrations/guard_plugin.go`) chạy cùng các quy tắc về cấu trúc câu lệnh lúc migrate; đợt siết quy tắc không thay đổi nó.

### Bước `analyzer` (`tools/webkit-plugin/analyzer/pluginlint`)

Mức độ với plugin cô lập là `pluginlint.Severity`. Đợt siết quy tắc không đổi mức của dòng nào trong bảng này.

| Quy tắc | Mức | Bảo vệ |
|---|---|---|
| import `os/exec`, `syscall`, `x/sys/*`, `unsafe`, `plugin`, cgo/`C`, `os/signal`, `reflect`, `database/sql`, `lib/pq`, `pgx/stdlib`, `pgx/v4`, `net/smtp`, `net/rpc*`, `httputil`, `httptest`, `x/net/proxy`, `go/*`, cây internal của webkit, `go/webkit`, `go/platform/config`, `go/testkit`, các module nguy hiểm (procfs, gopsutil, goose, migrate, sqlx, gorm, bun, go-pg, dialect của ent, driver SQL) | Error | tiến trình, bộ nhớ, tự mở kết nối DB, các handle của core |
| `os.Getenv` và họ hàm về env | Error | secret nằm ngoài `Deps.Secrets` |
| mạng thô: `net.Dial*`, listener, tra DNS, `http.DefaultClient/Get/Post`, tự tạo hoặc dùng giá trị rỗng của `http.Client`/`Transport`/`net.Dialer`/`Resolver`/`tls.Dialer`/`http.Server`, thay Transport của client, `oauth2.NewClient`, `oauth2.HTTPClient` không phải `*http.Client` | Error | allowlist egress |
| truy cập file ngoài thư mục tạm (`os.Open`, `ReadFile`, `http.Dir`, template, `tls.LoadX509KeyPair` …), gán lại đường dẫn tạm | Error | file trên host (`/proc/self/environ`, secret được mount) |
| `os.Exit`, `log.Fatal*`, `runtime.GOMAXPROCS`, `debug.Set*`, `os.Chdir`, câu lệnh `go` trần | Error | cả tiến trình (panic trong goroutine trần làm chết server) |
| `//go:linkname`, mã nguồn không phải Go, build constraint | Error | code mà analyzer không bao giờ thấy |
| `http.ServerContextKey`, `LocalAddrContextKey`, `pagination.KeyFor`, `errors.Register` cho mã lỗi của nơi khác, các hàm kết nối của `go/platform/db` | Error | server core, khoá, danh mục lỗi core, kết nối |
| module bên thứ ba chưa khai báo | Warning (báo cáo capability cũng liệt kê module mới; go.mod/go.sum thuộc CODEOWNERS) | review dependency |
| package webkit công khai ngoài danh sách an toàn cho plugin, import một plugin cô lập khác, `runtime/debug`/`pprof`/`trace`, `encoding/gob`, `expvar`, `debug/*`, `http.Handle*`, `SetMaxPageSize`, `errors.SetBaseURL` | Warning | quy ước (được review, không có đường ra dữ liệu) |
| `perf/n-plus-one`: `Directory.Users.Get`, `Directory.Groups.Get`, `Directory.Memberships.HasMember`, `Deps.Users.Get` trong thân `for`/`range` | **mới, Warning** | N+1 → `module.LoadUsers` / `LoadGroups` / `GetMany` / `MembersPage`. `hints_test.go`, fixture `plugins/hints` |
| `workspace/prefer-deps-workspace`: gọi thẳng `os.MkdirTemp` / `os.CreateTemp` trong code không phải test | **mới, Warning** | vẫn được phép (để tương thích), không bao giờ là lỗi; plugin mới dùng `Deps.Workspace` (quota, TTL, dọn dẹp). Tắt bằng `//webkit:allow workspace/prefer-deps-workspace <lý do>`. `TestPR16C_WorkspaceHint`, fixture `plugins/wshint` |
| `webkit:allow` nêu quy tắc không phải gợi ý, thiếu lý do, hoặc không dùng tới | **mới, Error / Warning** | xem phần Ngoại lệ. `hints_test.go` (allow trên `os.Getenv` là lỗi và phát hiện `os.Getenv` vẫn còn) |

### Bước `go`

`go vet`, `gosec` (loại trừ G104, G115, G304, G404; G201/G202 về ghép chuỗi SQL được bật để bắt SQL injection), `govulncheck`. Tất cả là Error, không đổi.

### Bước `eslint` (`tools/webkit-plugin/eslint`)

Tất cả là Error với plugin cô lập, Warning với plugin trusted; `webkit-plugin/discouraged` luôn là Warning. Không đổi.

| Quy tắc | Bảo vệ |
|---|---|
| `boundaries` | import: chỉ `@hieunyit/webkit-*`, file của chính plugin và các package đã khai báo; không dùng export nội bộ của core |
| `storage-namespace` | key `localStorage`/`sessionStorage` phải nằm dưới tiền tố của plugin |
| `no-external-navigation`, `no-beacon-element` | điều hướng và phần tử gửi dữ liệu sang origin khác |
| `no-computed-global`, `no-global-alias`, các global/thuộc tính bị hạn chế | mạng thô (`fetch`, XHR, WebSocket, EventSource, WebRTC, beacon), worker, storage dùng chung, cookie, eval/Function |
| cú pháp bị hạn chế | `dangerouslySetInnerHTML`, `innerHTML`, `insertAdjacentHTML`, `.constructor` |
| `discouraged` (Warning) | liên kết ra ngoài, `createPortal`/`createRoot` (các mẫu cần review, `t4.test.mjs`) |
| `scanFrontend` (check.mjs) | symlink, loại file không quy tắc nào đọc, CSS từ origin khác, mục trong `package.json` nằm ngoài mã nguồn |

### Các bước khác

`generated` (schema manifest gồm cả `core_read` từ catalog, file sinh ra, lock, CODEOWNERS cho plugin trusted), `audit` (npm từ mức high), `licenses` (allowlist): Error, không đổi. `capabilities`: chỉ báo cáo.

### Runtime (`go/internal/platform/pluginiso`)

Đây không phải lint: các kiểm soát này giữ nguyên hiệu lực dù lint nói gì, và đợt siết quy tắc không thay đổi chúng.

| Kiểm soát | File | Hành vi |
|---|---|---|
| Egress | `egress.go` | chỉ host:port trong `capabilities.egress` đã duyệt; phân giải DNS và kiểm IP lúc kết nối (chặn rebinding); mọi redirect được kiểm lại (tối đa 5); loopback/mạng riêng chỉ cho quy tắc `localhost`/`*.svc`/`*.cluster.local`; dải metadata và dải chuyển tiếp luôn bị chặn; timeout 30 giây, body 10 MiB; không lấy proxy từ môi trường |
| Secret | `secrets.go` | chỉ `WEBKIT_PLUGIN_<ID>_*` trong `capabilities.secrets` đã duyệt; không bao giờ có `_DB_PASSWORD` / `_DB_URL` |
| Giới hạn DB | `guards.go` | timeout câu lệnh / lock / idle-in-transaction bị kẹp theo trần của core, đặt trên role và trên pool |
| Route | `go/module/router.go` | mỗi route phải có `Require`, `Authenticated` hoặc `Public`, nếu không ứng dụng từ chối khởi động ("missing module.Require(...), module.Authenticated() or module.Public()") |
| Audit | `go/module/write.go` | `Deps.Write` / `Record` commit bản ghi audit trong cùng giao dịch với thao tác ghi; có allowlist `audit_actions` |

## Các mối đe doạ được bao phủ

| Kiểm tra theo kế hoạch | Mức | Ở đâu |
|---|---|---|
| Plugin cô lập dùng thẳng `core.*` | Error | `sql/forbidden`, role DB, chốt chặn migrate |
| Đổi role DB trái phép | Error | `sql/forbidden` |
| Đọc secret ngoài quyền | Error | quy tắc env của analyzer, `Deps.Secrets` |
| Route nghiệp vụ thiếu phân quyền | Error | kiểm tra lúc khởi động router (runtime) |
| Thay đổi nghiệp vụ thiếu audit bắt buộc | Error | chưa có lint (xem phần Còn mở) |
| SQL injection qua dữ liệu nhập | Error | từ chối SQL động (`sql/forbidden`), gosec G201/G202 |
| Quyền vượt manifest đã duyệt | Error | `core-api/not-declared` (mới), enum `core_read` trong schema, duyệt lúc chạy |
| Import package nội bộ bị cấm | Error | phần import của analyzer |
| Dependency Go mới thông thường | Warning + review | Warning "not declared" của analyzer, báo cáo capability |
| JOIN có thể chậm | Warning | chưa có lint (cần EXPLAIN: CI hiệu năng) |
| Phân trang offset lớn | Warning | `perf/offset-pagination` (mới) |
| Không nạp theo lô / nguy cơ N+1 | Warning | `perf/n-plus-one` (mới) |
| SQL thô trên `core_api` thay cho SDK | Không chặn | `pr13-policy.test.mjs` |
| Không dùng template CRUD / bố trí khác | Không chặn | không có quy tắc nào |

## Thư viện bên thứ ba

- Go: khai báo module trong `dependencies:` của `plugin.yaml` (thuộc hash duyệt; báo cáo capability liệt kê mọi module mới; go.mod/go.sum do CODEOWNERS review). Thư viện tự mở kết nối database, đọc `/proc` hoặc chạy migration bị từ chối kể cả khi đã khai báo (xem bảng analyzer). Thư viện thuần (Excel, PDF, CSV, phân tích cú pháp) không cần gì thêm; hãy đưa cho chúng đường dẫn trong thư mục tạm hoặc `io.Reader`.
- Thư viện cần HTTP client: truyền `deps.HTTP.StdClient()` (một bản sao chạy trên transport có kiểm soát). Đừng đặt `Transport` của nó. SDK nhận `option.WithHTTPClient(c)` / `Config.HTTPClient` dùng được trực tiếp.
- oauth2: `ctx = context.WithValue(ctx, oauth2.HTTPClient, deps.HTTP.StdClient())`, rồi `cfg.Client(ctx, tok)` / `cfg.TokenSource(ctx, tok)`; đừng bao giờ gọi `oauth2.NewClient(ctx, nil)` (nó rơi về `http.DefaultClient`).
- Thư viện tự mở kết nối (TCP thô, SMTP, gRPC, driver database, DNS riêng) không dùng được từ plugin cô lập: allowlist egress chỉ bao phủ `Deps.HTTP`. Hãy dùng HTTP API của dịch vụ đó, `Deps.Notify` cho e-mail, hoặc một sidecar ([plugin-sidecars.md](plugin-sidecars.md)).
- Credential: `capabilities.secrets` + `Deps.Secrets.Get`; không bao giờ để trong `plugin.yaml`, code hay log.
- Frontend: package npm khai báo trong `package.json` của workspace plugin (allowlist license, `npm audit`); chỉ gọi mạng qua client của `@hieunyit/webkit-core`.

## Các thiết kế cần quyết định

Cả hai thiết kế dưới đây đều thay đổi một ranh giới tin cậy (capability egress / hệ thống file mới).

### Integration profile

```yaml
# plugin.yaml
capabilities:
  integrations: [company_erp]

# webkit.yaml (người vận hành)
plugins:
  integrations:
    company_erp:
      hosts:
        - host: erp.company.internal   # tên DNS chính xác, không wildcard hay IP
          ports: [443]                 # mặc định [443]
      allow_private: true              # mặc định false; cần allowed_cidrs
      allowed_cidrs: [10.20.30.0/24]   # các dải mạng riêng duy nhất tới được (metadata vẫn bị chặn)
      allow_http: false                # mặc định: chỉ HTTPS
      auth:
        type: bearer                   # bearer | basic (+ username) | header (+ header)
        secret_ref: ERP_API_TOKEN      # tên biến env; từ chối WEBKIT_* trừ WEBKIT_INTEGRATION_*
      timeout: 10s                     # mặc định 30s, tối đa 10m
      max_response_mb: 10              # mặc định 10, tối đa 1024
```

- Plugin gọi `deps.Integrations.Client("company_erp")` và gửi URL đầy đủ tới các host của profile. Transport chỉ gắn credential vào request nằm trong policy; plugin không bao giờ đọc được secret (`resp.Request` là request của chính nó). `capabilities.integrations` thuộc hash duyệt (không xuất hiện khi rỗng, nên các hash cũ không đổi).
- Hai lần duyệt: duyệt plugin bao gồm id; policy của profile được super admin duyệt riêng (System › Plugin › Integration policies, `POST /integration-policies/{id}:approve`, audit `plugin.integration_policy_approved`). Profile chưa từng được duyệt thì không dùng được.
- Policy có hiệu lực = phần đã duyệt ∩ cấu hình hiện tại, đọc lại ở mỗi request. Mở rộng (thêm host, hostname, port, `allow_private`, CIDR rộng hơn, `allow_http`, đổi loại `auth`/secret_ref/header/username, timeout dài hơn, trần response lớn hơn) phải chờ duyệt, trong lúc đó plugin giữ phần đã duyệt; thu hẹp (bỏ host hoặc port, CIDR hẹp hơn, tắt mạng riêng, bỏ auth, timeout ngắn hơn) và xoay secret dưới cùng `secret_ref` có hiệu lực ngay. Khi thay đổi auth đang chờ duyệt, không credential nào được gửi.
- Transport (chính là transport egress của `Deps.HTTP`, `pluginiso.NewIntegrationClient`): phân giải và kiểm mọi IP lúc kết nối rồi kiểm lại trên socket (chống DNS rebinding), địa chỉ riêng chỉ khi có `allow_private` và nằm trong `allowed_cidrs`, dải metadata và dải đặc biệt luôn bị chặn, mọi redirect được kiểm lại theo policy (redirect ra ngoài bị từ chối nên credential không bao giờ đi theo), từ chối giả mạo header Host, không proxy, kết nối trong pool bị đóng khi policy có hiệu lực thay đổi.
- CLI chỉ kiểm tra định dạng id (profile do hạ tầng định nghĩa).

### Workspace của plugin

- `capabilities.workspace: {quota_mb: 256, ttl: 1h}` → `Deps.Workspace` = một `*os.Root` trên `<data>/plugin-workspace/<id>/<random>` (core tạo, mode 0700), với `Create`/`Open`/`Remove` tính dung lượng vào quota, và một tiến trình dọn xoá thư mục cũ hơn TTL cũng như toàn bộ lúc khởi động.
- Analyzer sẽ chấp nhận đường dẫn của `Deps.Workspace` như cách nó đang chấp nhận `os.MkdirTemp` (không có quy tắc đường dẫn host mới).
- Không phải sandbox: plugin trong tiến trình nào cũng đã ghi được vào thư mục tạm; workspace thêm quota, dọn dẹp và tách riêng từng plugin. **Cần quyết định**: có giữ quyền dùng thư mục tạm sau khi có workspace hay không (siết lại sẽ làm hỏng plugin đang dùng `os.MkdirTemp`).

## Còn mở

- Thay đổi dữ liệu thiếu audit chưa có lint: quy tắc tĩnh (ghi qua `Deps.DB` ngoài `Deps.Write`/`Record`) sẽ báo cả những lần ghi bảng riêng vốn không cần audit; cần thiết kế cùng nhóm phụ trách audit.
- SQL trong chuỗi Go (`Deps.DB.Query("…")`) không được `check` quét; kiểm soát ở đây là role database. Sau này có thể lint các chuỗi truy vấn hằng bằng chính `lintSql`.
- "JOIN có thể chậm" cần EXPLAIN trên database đã có dữ liệu mẫu (CI hiệu năng), không phải quy tắc tĩnh.
