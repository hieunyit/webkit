# Đánh giá bảo mật hệ thống plugin (độc lập, 2026-12-12)

Các test hiện có đều pass: pluginiso, internal/plugins, `TestP_5_Evil*`, `TestP_6_*` (DB `webkit_psr`). PoC đặt trong scratchpad.

## Critical

**C1. Migration plugin chạy bằng migrate role; bộ quét SQL bị vượt.**
- Vị trí: `go/webkit/migrate.go:24-27`, `tools/webkit-plugin/lib/check.mjs:60-84`.
- `stripSql` xoá trắng nội dung chuỗi, nên câu sau lọt qua: `DO $$ BEGIN EXECUTE 'INSERT INTO core.role_bindings …'; EXECUTE 'GRANT webkit_app TO …'; END $$;`.
- Đã kiểm: `scanSql` trả `[]`.
- Hậu quả: plugin tự gán super_admin, tạo trigger trên `core.*` hoặc tạo login role mới.
- Sửa:
  - chạy migration dưới `SET LOCAL ROLE webkit_plugin_<id>`;
  - cấm `DO`, `EXECUTE` và `$$` trong migration.

**C2. pluginlint bị vượt bằng package public của framework và reflection.**
- Vị trí: `pluginlint.go:25-29`, `go/platform/config/config.go:321`, `go/platform/db/db.go:75`, `pluginiso/builder.go:89`.
- Analyzer trả `{}` (không bắt được gì) với plugin PoC dùng:
  - `config.MustLoad()` lấy `DB.MigrateURL` và các khoá, rồi `db.Connect`;
  - `reflect.ValueOf(d.Audit).FieldByName("Core")…FieldByName("DB"/"HMACKey")`;
  - `httputil.NewSingleHostReverseProxy` (dùng `DefaultTransport`) tới 169.254.169.254;
  - `p := os.TempDir(); p = "/proc/self/environ"; os.ReadFile(p)`;
  - `httptest.NewServer`, `net.FileConn(os.NewFile(fd))`.
- Đã kiểm: test `TestPSR_ReflectEscape` đọc được `core.users` bằng role `webkit` và lấy được HMAC key. Có key thì plugin ghi được audit có hash **hợp lệ** dưới actor bất kỳ.
- `plugins.md:64` nói plugin là code tin cậy. Nhưng các câu "checks hold regardless" và "cannot produce a valid hash" (`plugin-isolation.md:115-119`) là **sai**.
- Sửa:
  - cấm `go/platform/config`, `db.Connect*`, `httputil`, `httptest`, `net.FileConn`, `os.NewFile` và `reflect`;
  - Deps chỉ giữ closure;
  - sửa tài liệu.

## High

**H1. Plugin tự gỡ guard và giữ khoá đầu chuỗi audit.**
- Vị trí: `pluginiso/guards.go:73-85`, `core_api.sql:176`.
- Guard chỉ đặt bằng `ALTER ROLE … SET`, nên plugin `SET statement_timeout=0` được.
- Đã kiểm: plugin giữ `audit_chain_head()` 8 giây; mọi lệnh ghi audit của lõi nhận lock timeout.
- Sửa: watchdog `pg_terminate_backend` các backend `webkit_plugin_%` giữ khoá quá N giây.

**H2. Advisory lock chặn việc tắt plugin.**
- Vị trí: `internal/plugins/api.go:339`.
- Plugin gọi `pg_advisory_lock(hashtext('webkit_plugins_state'))` ở mức session. Sau đó `:enable`, `:disable` và `:approveCapabilities` đều timeout.
- Đã kiểm.
- Rủi ro tương tự với `webkit.plugins.sync` và `rbac.sync_permissions`.
- Sửa: thay bằng khoá hàng `FOR UPDATE`.

**H3. Năng lực chưa duyệt vẫn dùng được.**
- Vị trí: `builder.go:86-112`, `webkit/plugins.go:138-165`, `isolate.go:374`.
- Deps dựng từ manifest. Init vẫn chạy khi plugin `pending_approval`. `Deps.Go` không kiểm gate.
- Khai thác: bản cập nhật thêm `users_contact` và `egress: evil.com`; Init đọc e-mail rồi gửi ra ngoài trước khi admin duyệt.
- Xác minh bằng đọc code.
- Sửa:
  - Deps và Provision dùng `approved_capabilities`;
  - ctx của `Deps.Go` bị huỷ khi plugin hết Active.

**H4. `resources` không kiểm trùng giữa các plugin.**
- Vị trí: `module/plugin.go:246-252`, `jobs.go:326`.
- Plugin B khai `resources: ["inventory"]` thì:
  - phát được event `inventory.*` giả;
  - enqueue được job `inventory.*`, và handler của inventory chạy với payload của B;
  - chiếm được namespace setting và permission của inventory.
- Xác minh bằng đọc code.
- Sửa: cấm resource trùng id hoặc resource của plugin khác.

## Medium

- **M1.** Hash duyệt bỏ sót `can_disable`, `critical`, `requires`, `*_services` và `limits` (`module/plugin.go:299-330`). Đổi sang `can_disable: false` không cần duyệt lại.
- **M2.** `serviceRegistry.Lookup` (`webkit/build.go:125`) không kiểm `requires_services` của bên gọi.
- **M3.** Lệnh `go` trần chỉ bị cảnh báo; một panic trong đó làm sập process.
- **M4.** Egress (`egress.go:55-60`) chưa chặn hẳn `169.254.0.0/16` (có EKS Pod Identity `169.254.170.23`), `fd00:ec2::/64` và Azure `168.63.129.16`. Các phần rebinding, redirect, proxy env và IPv4-mapped đã đạt.
- **M5.** CODEOWNERS không phủ `go.mod/go.sum` và `go/platform/**`. Analyzer không phân tích dependency.
- **M6.** Init không có timeout.

## Low

- Role plugin xem được `pg_roles.rolconfig`, `prosrc` và `pg_stat_activity`. Plugin tạo được bảng TEMP và large object bằng `lo_create` (đã kiểm).
- Plugin gửi được NOTIFY giả, chỉ gây refresh.
- Actor và `created_by` do plugin tự đặt.
- `Deps.Settings` đọc được setting của lõi.
- ESLint bị vượt bằng `window['fe'+'tch']`; CSP `connect-src 'self'` vẫn chặn kênh gửi ra ngoài.

Đã kiểm và đạt: COPY PROGRAM, dblink, CREATE trong schema, SET ROLE, search_path, `users_contact` khi không khai, Secrets, `add` URL/symlink, noInlineConfig, recover ở search, secret_env_only, gate của notify và Lookup.

## Kết luận

**Chưa sẵn sàng commit** với mô hình (b), plugin độc. Mô hình (a), plugin lỗi, đạt sau khi sửa H1 và H2.

Phải sửa trước khi commit:
1. C1
2. C2
3. H1 và H2
4. H3 và H4

Sửa tiếp theo: M1 và M3.

## Trạng thái sửa (P7, 2026-12-22)

Mỗi mục có test hồi quy tái hiện PoC và nay thất bại khi khai thác. Chi tiết: docs/internal/progress/P7.md, DECISIONS.md "2026-12-22 (P7)".

| Mục | Trạng thái | Cách sửa | Test hồi quy |
|---|---|---|---|
| C1 | Đã sửa | Migration plugin đăng nhập bằng `webkit_plugin_<id>` (`pluginiso.MigrateAsPlugin`), CREATE/DML goose chỉ cấp tạm; cấm `DO`, `EXECUTE`, `$$`, `SECURITY DEFINER`, `GRANT/REVOKE`, `ALTER DEFAULT PRIVILEGES`, `SET/RESET ROLE`, tham chiếu `core.*` ở cả Go guard (`CheckPluginSchema`) và `webkit-plugin check` (lexer mới quét thân hàm và `$$`). CREATE FUNCTION sql/plpgsql thân `'...'`, SECURITY INVOKER: cho phép | `TestP_7_MigrationsRunAsPluginRole`, `TestP_7_PluginGuard`, `TestP_7_sql_review_poc` |
| C2 | Đã sửa (trong giới hạn in-process) | Deps niêm phong bằng closure (`Manager.Seal`), không còn `Core/DB/HMACKey`, `config.RootOf`; pluginlint cấm `reflect`, `platform/config`, `go/webkit`, `httputil`, `httptest`, `net.File*`, `os.NewFile`, `runtime/debug`, `debug/*`, `encoding/gob`, gán lại biến temp; allowlist gói webkit (+ `pagination.KeyFor` bị cấm). Tài liệu nói rõ: plugin lách phân tích tĩnh đọc được bộ nhớ process; ranh giới thật là out-of-process | `TestP_7_ReflectEscape` (PoC `TestPSR_ReflectEscape`), `TestP_7_SealedDepsHaveNoCoreHandles`, `TestP_7_AnalyzerReviewPoC` |
| H1 | Đã sửa | Audit plugin xếp hàng `core.audit_plugin_pending` (MAC do lõi tính), lõi nối chuỗi trên pool lõi; `audit_chain_head` bị xoá. Watchdog ngắt phiên plugin idle-in-tx/chạy quá trần/chặn lõi/giữ advisory lock; metric, alert, cầu dao | `TestP_7_PluginNeverHoldsChainHead`, `TestP_7_WatchdogTerminatesIdleTransaction` |
| H2 | Đã sửa | Khoá lõi dùng hàng `core.locks`; thu hồi `pg_advisory_*` khỏi PUBLIC khi role migrate là superuser, còn lại watchdog | `TestP_7_StateWriteIgnoresAdvisoryLock`, `TestP_7_AdvisoryLocksAreNotAPluginTool` |
| H3 | Đã sửa | Năng lực hiệu lực = manifest ∩ bản duyệt, ở Go (động) và DB (`plugin_caller`, `plugin_may_read`); Init chạy với Deps theo bản duyệt; `Deps.Go` chỉ chạy khi active | `TestP_7_PendingApprovalNarrowsDeps`, `TestP_7_ApprovedCapabilitiesBindTheDatabase`, `TestP_7_EgressFollowsApproval` |
| H4 | Đã sửa | Tiền tố (id + resources) duy nhất: khởi động, provision, `plugin_caller`; dispatcher chỉ chạy job cho module sở hữu | `TestP_7_ResourceNamespaceIsOwned`, `TestP_7_PrefixesBelongToOnePlugin`, `TestP_7_JobRunsOnlyForItsOwner` |
| M1 | Đã sửa | `ApprovalHash` (`sha256v2:`) phủ can_disable, critical, requires, *_services, limits, egress, core_read, notify, secrets, routes… | `TestP_7_ApprovalHashCoversSecurityFields` |
| M2 | Đã sửa | `Deps.Services` chỉ resolve `requires_services` | `TestP_7_SealedServicesAndSettings` |
| M3 | Đã sửa | `go` trần là lỗi pluginlint | fixture `goroutines` |
| M4 | Đã sửa | Chặn cả 169.254.0.0/16, fe80::/10, fd00:ec2::/64, 168.63.129.16, 100.100.100.200, 192.0.0.192 | `TestP_7_MetadataAlwaysBlocked` |
| M5 | Đã sửa | CODEOWNERS phủ go.mod/go.sum, go/platform, go/module, plugins/*/go.mod; `check` liệt kê dependency bên thứ ba và báo dependency mới cạnh capability diff (govulncheck đã có) | `TestP_7_deps_diff` |
| M6 | Đã sửa | `plugins.init_timeout` (30s), quá hạn thì `failed` | `TestP_7_InitTimeout` |
| Low: actor | Đã sửa | Actor lấy từ `actorctx` (lõi đặt), không từ `module.WithActor` | `TestP_7_PluginCannotForgeActor` |
| Low: Settings | Đã sửa | Chỉ khoá của plugin | `TestP_7_SealedServicesAndSettings` |
| Low: TEMP, lo_* | Một phần | Thu hồi khỏi PUBLIC khi role migrate là superuser (TEMP cả khi là owner DB); runbook 2.1c cho DBA | `TestP_7_AdvisoryLocksAreNotAPluginTool` (cùng cơ chế) |
| Low: pg_settings/pg_roles/pg_stat_activity, LISTEN/NOTIFY | Không sửa được, đã ghi | Postgres không cấp quyền theo role cho các catalog này; kênh của lõi không mang dữ liệu được tin | — |
| Low: ESLint `window['fe'+'tch']` | Đã sửa | Rule `webkit-plugin/no-computed-global` | ca "P7 …" trong `eslint.test.mjs` |

Kết luận sau P7: mô hình (a) plugin lỗi: đạt. Mô hình (b) plugin độc: plugin tuân thủ `check` không còn đường leo
quyền đã biết; plugin lách được phân tích tĩnh vẫn đọc được bộ nhớ process, nên plugin không tin cậy phải chờ chế độ
out-of-process (PLATFORM-EXT-PLAN §10).


## Re-review (sau P7)

Bản sao cây làm việc hiện tại, DB `webkit_psr2`. Test pluginiso, plugins, audit, jobs, migrations và go/webkit (gồm `TestP_7_*`) đều pass. PoC đặt ở `scratchpad/psr`.

| Mục | Kết quả | Bằng chứng |
|---|---|---|
| C1 | ĐÃ ĐÓNG | Migration chạy bằng role plugin. Lexer còn sót `U&'\0045XECUTE'` và `E'\105XECUTE'` (đã kiểm `scanSql`), nhưng chỉ chạy với quyền plugin. |
| C2 | **CÒN LỖ** | Ghi chú 1 |
| H1 | ĐÃ ĐÓNG, có **MỚI** | `audit_chain_head` đã bị xoá (psql). Ghi chú 2 và 3. |
| H2 | ĐÃ ĐÓNG, còn lỗ nhỏ | Plugin không đọc được `core.locks`; `pg_advisory`/`lo_*`/TEMP bị từ chối (psql, role migrate là superuser). Khi role migrate không phải superuser: khoá advisory của goose (migrate lõi) vẫn chiếm được, và plugin né watchdog bằng hai backend thay nhau giữ, mỗi lần dưới 30s. |
| H3, H4 | ĐÃ ĐÓNG | Lấy giao ở cả Go và DB; `pluginGo` chờ Active; `jobs.go:327-340` chỉ chạy job cho module sở hữu. |
| M1 | Đóng phần lớn | `critical`/`limits` vẫn có hiệu lực trước khi duyệt (`webkit/plugins.go:120,167`): đặt `critical: true` cùng Init lỗi thì server không khởi động. |
| M2–M4, M6, Low DB/actor/Settings | ĐÃ ĐÓNG | Test P7, psql |
| M5 | Một phần | Chỉ báo dependency **mới** (ghi chú 1). |
| Low ESLint | CÒN LỖ | `const w=window; w.fetch` không bị bắt (đã chạy eslint); CSP vẫn chặn kênh ra ngoài. |

**Ghi chú 1 (C2, MỚI).** Analyzer không báo gì (`{}`) với PoC dùng:
- `procfs.Self().Environ()` để đọc env;
- `goose.OpenDBWithDriver("pgx", url)` mở DB lõi;
- `oauth2.NewClient(ctx, nil)` gọi tới 169.254.169.254;
- `r.Context().Value(http.ServerContextKey)` lấy `*http.Server` lõi (`Close()`, `Handler`).

`TestPSR2_EnvAndCoreDB` đọc được `core.users`.

File `//go:build !cgo` vào image production (`CGO_ENABLED=0`) nhưng bị `check` bỏ qua, vì `check` chạy với `CGO_ENABLED=1` (đã kiểm cả hai cách).

Seal đạt: nếu không dùng reflect/unsafe thì Deps không dẫn tới pool, config hay khoá.

Sửa:
- allowlist import bên thứ ba;
- cấm `ServerContextKey`;
- chạy analyzer với `CGO_ENABLED=0 GOOS=linux GOARCH=amd64`.

**Ghi chú 2 (MỚI, High). Replay làm tắc hàng đợi audit.**
- Plugin bọc `pgx.Tx`, bắt lời gọi `audit_append` đã có MAC, rồi gửi lại trong vòng 5 phút.
- Drain gặp lỗi `23505` mãi mãi, và mục của **mọi** plugin xếp sau bị kẹt (`TestPSR2_AuditReplayStallsQueue`: `pending=2`).
- Một plugin lỗi gửi trùng cũng gây ra như vậy.
- Sửa: bỏ qua `id` đã có trong `audit_events`; cô lập dòng lỗi.

**Ghi chú 3 (AUD-02/05).**
- Pending ghi cùng transaction với dữ liệu, nên không có audit cho thay đổi đã rollback, và không mất audit sau commit.
- Còn ba rủi ro:
  - mục MAC sai bị **xoá**: lệch khoá HMAC giữa các pod làm mất audit thật và trip plugin;
  - pending chưa có tamper-evidence khoảng 1s;
  - không giới hạn flood.
- Đề nghị: cách ly thay vì xoá, và rate limit.

**Watchdog (MỚI, Medium).** `xactSecs` không được dùng (`watchdog.go:122`). Chạy `pg_sleep(50)` liên tục giữ transaction (xmin) vô hạn, làm bloat lõi. Thêm trần tuổi transaction.

**Kết luận.**
- Plugin tin cậy in-process: **sẵn sàng commit sau khi sửa ghi chú 2**. Nên sửa trần tuổi transaction cùng đợt.
- Ghi chú 1 không chặn commit theo mô hình tin cậy, nhưng CI phải dùng `CGO_ENABLED=0` và tài liệu không được ngụ ý `check` ngăn được tác giả có ý xấu.
- Plugin không tin cậy chờ chế độ out-of-process.

## Trạng thái sửa vòng 2 (sau re-review, 2026-12-22)

| Mục re-review | Trạng thái | Cách sửa | Test hồi quy |
|---|---|---|---|
| Ghi chú 2: replay làm tắc hàng đợi audit (HIGH) | Đã sửa | Id dùng một lần (append từ chối 23505 khi id đã xếp hàng, đã ghi hoặc đã cách ly); drain bỏ qua id đã có (metric `webkit_audit_plugin_duplicates_total`), xử lý theo lô trong savepoint rồi từng dòng, dòng lỗi chuyển sang `core.audit_plugin_quarantine` kèm lý do; lỗi tạm thời giữ lại trong hàng | `TestP_7_AuditReplayCannotStallQueue` (PoC `TestPSR2_AuditReplayStallsQueue`) |
| Ghi chú 3: MAC sai bị xoá, lệch khoá, flood | Đã sửa | Cách ly thay vì xoá + alert `WebkitAuditPluginQuarantined`/`Forged`; chấp nhận `WEBKIT_KEYS_AUDIT_HMAC_PREVIOUS` khi kiểm MAC; `audit_max_pending` mỗi plugin (54000), drain ≤500/lô và ≤200/plugin/lô. Khoảng ~1s pending chưa tamper-evident: chấp nhận, ghi tài liệu | `TestP_7_AuditQuarantineAndKeyRotation`, `TestP_7_AuditQueueDepthLimit` |
| Watchdog: `xactSecs` không dùng; pid tái dùng; chuyền khoá giữa hai kết nối | Đã sửa | Trần `max_transaction_age` (5m); `core.plugin_migrating` theo (pid, backend_start), dọn dòng của backend đã mất; advisory lock và chặn lõi tính theo role | `TestP_7_WatchdogTransactionAge`, `TestP_7_WatchdogLockPassedBetweenConnections` |
| H2: advisory lock của goose khi role migrate không phải superuser | Đã sửa | Migration lõi/module khoá bằng hàng `core.locks` (goose `WithLocker`) | `TestP_7_CoreMigrationsIgnoreAdvisoryLock`, `TestP_5_ProvisionNonSuperuserMigrate` (role migrate không superuser) |
| M1: `critical`/`limits` trước khi duyệt | Đã sửa | Khi pending: critical = false, limits = mặc định lõi | `TestP_7_UnapprovedCriticalDoesNotStopStartup` |
| Ghi chú 1: build tag, `ServerContextKey`, procfs/goose/oauth2, dependency | Đã sửa (giới hạn) | Analyzer chạy với `CGO_ENABLED=0 GOOS=linux GOARCH=amd64`, file plugin có build constraint là lỗi; cấm `http.ServerContextKey`/`LocalAddrContextKey`; allowlist import bên thứ ba theo `dependencies:` của manifest (nằm trong hash duyệt), luôn cấm procfs, goose, `oauth2.NewClient`… Tài liệu nói rõ phân tích tĩnh không ngăn được tác giả cố ý | `TestP_7_AnalyzerReReviewPoC`, `TestP_7_AnalyzerBuildConstraints` |
| C1 lexer `U&''`/`E''` | Đã sửa | `check` giải mã `E''` và cấm `U&` (Go guard đã có) | `TestP_7_sql_escaped_keywords` |
| Low ESLint alias `const w = window` | Đã sửa | Rule `no-global-alias`, `no-beacon-element`: bắt alias, `new Image().src` tuyệt đối, `createElement('script'/'iframe'/'link'…)`; CSP vẫn là chốt chặn thật | ca "P7 …" trong `eslint.test.mjs` |


## Đợt R (wip/wave-r, 55e7535 + cây làm việc)

DB `webkit_psr3`. Các test `TestR_1_*`, `TestP_7_InitTimeout`, `TestP_7_PendingApprovalNarrowsDeps`, `TestP_7_UnapprovedCriticalDoesNotStopStartup` đều pass. PoC đặt ở `scratchpad/psr/r1`, `r2`.

### High
**R-H1. `isolation: trusted` lấy từ manifest đã biên dịch, không lấy từ bản đã duyệt.**
- Vị trí: `go/webkit/plugins.go:231`, `go/webkit/plugin_iso.go:54-77`, `go/webkit/migrate.go:33`.
- Hậu quả: plugin isolated bị sửa `plugin.yaml` thành trusted sẽ chạy migration bằng migrate role, tức DDL tự do trên `core`. Init của nó cũng nhận pool lõi, ngay cả khi đang `pending_approval`.
- Hệ quả: lớp chặn duy nhất là CI (`check` so `plugins_gen.go` với `plugins.capabilities.json`) cùng CODEOWNERS của `plugins.lock`. Trong khi đó `cmd/server/plugins_gen.go` và `plugins/*/plugin.yaml` không thuộc CODEOWNERS. Chỉ cần sửa đồng bộ yaml và JSON nhúng là `GitApproved` cũng khớp.
- Xác minh bằng đọc code.
- Sửa:
  - chỉ coi plugin là trusted khi `GitApproved(id)` hoặc bản duyệt ghi `isolation: trusted`, nếu không thì hạ về isolated hoặc failed;
  - thêm `/cmd/server/plugins_gen.go` và `/plugins/*/plugin.yaml` vào CODEOWNERS;
  - ghi trong tài liệu rằng branch protection phải bắt buộc job `plugins` và review của code owner.

**R-H2. FK `core_references` chặn được việc xoá group lõi, kể cả SCIM deprovision.**
- Vị trí: `go/internal/migrations/guard_plugin.go:80-100`, `iam/queries/groups.sql:24`, `sso/queries/scim.sql:68`.
- Guard cho qua:
  - `g uuid NOT NULL REFERENCES core.groups(id) ON DELETE SET NULL`;
  - `ON DELETE SET NULL` đi kèm `CHECK (g IS NOT NULL)`;
  - FK CASCADE sang bảng A, trong khi bảng B của plugin tham chiếu A với mặc định NO ACTION.
- Đã kiểm: guard trả `nil` (test `psr3_guard_test.go`), và `DELETE FROM core.groups` báo lỗi `null value … violates not-null constraint`. DETAIL của lỗi còn lộ dòng dữ liệu của plugin vào log lõi.
- Users chỉ bị anonymize bằng UPDATE nên không bị ảnh hưởng.
- Sửa:
  - guard từ chối `NOT NULL`/`CHECK` trên cột SET NULL;
  - mọi FK nội bộ trỏ tới bảng có `core_references` phải là CASCADE;
  - provision kiểm lại bằng `pg_constraint`.

### Medium
- **R-M1. Plugin trusted dùng pool lõi mà không có trần.**
  - `max_conns` mặc định là 10, trong khi tier standard cho `concurrency` 64 (`plugins.go:144-147`, `budget.go:103`).
  - Một plugin trusted chạy truy vấn chậm sẽ chiếm hết pool lõi, trái với mục tiêu (a).
  - Sửa: dùng semaphore theo `db_pool` của tier quanh mọi lần acquire của plugin trusted.
- **R-M2. Egress SSRF qua thư viện bên thứ ba vẫn chỉ là cảnh báo.**
  - Analyzer báo `otlptracehttp.New(WithEndpointURL("http://169.254.169.254"))` và `push.New(...)` chỉ ở mức `[warning] not declared`, và không báo gì khi module đã khai trong `dependencies:`.
  - Đã kiểm bằng analyzer. Các PoC cũ (procfs, goose, oauth2 nil, ServerContextKey, reflect, file `!cgo`) nay đều là **error**.
  - Sửa: thêm các client HTTP thường gặp vào denylist, hoặc chặn ở mức process (proxy và NetworkPolicy chặn metadata).
- **R-M3. Registry dataset dùng chung một semaphore 8 suất.**
  - Vị trí: `reporting.go:40`, không có trần theo actor.
  - Đã kiểm (subagent R2): 8 truy vấn chậm làm truy vấn của người khác chờ 4,8/5s rồi nhận 503.
  - Sửa: giới hạn theo actor và rate limit cho route `/datasets`.

### Low
- `plugin_read_apply` chỉ xét `enabled` và `missing`, nên khi target hoặc reader ở trạng thái `tripped`, `pending_approval` hay `failed` thì quyền vẫn còn. `Trip()` cũng không gọi apply.
- `checkGenerated` chỉ đòi CODEOWNERS phủ `plugins/<id>/plugin.yaml`, chưa đòi phủ cả cây plugin.
- `verifyExternal` không phát hiện EXECUTE thừa trên `core_api.*` ngoài danh sách. Phần còn lại đạt: quyền thừa trên view, thiếu/thừa REFERENCES qua `verifyIsolation`, mật khẩu bằng biến psql, `ON_ERROR_STOP`.
- Dataset: kết quả row-level không kiểm cột (`reporting.go:316`); `stats_audit_daily` có `scope_id` cùng số đếm nhỏ.
- `users_directory` (id, name, status, created_at) và `group_member_counts` không có dữ liệu liên lạc, đạt.
- Lỗi FK `23503` cho plugin biết một UUID user có tồn tại hay không (rủi ro thấp).

### Đã kiểm và đạt
- `:approveCapabilities` từ chối trusted (409).
- Manifest buộc trusted đi với git.
- ApprovalHash phủ `isolation`, `approval_mode` và `tier`.
- Disable/enable thu hồi `plugin_read`.
- Trigger (`EXECUTE PROCEDURE`) và RULE bị guard chặn.
- Phía R2: cache chỉ dùng chung cho người giữ quyền toàn hệ thống, và không tiêm SQL được qua tên dimension/filter/sort (đã chạy).
- Gate `datasets_read` hoạt động; plugin reports truy vấn dưới quyền của người xem.
- **TestP_7 (100 thay cho 64):** trần `max_concurrency` là 256 nên giá trị 100 không bị kẹp; test vẫn chứng minh được `critical`/limits chưa duyệt không có hiệu lực.

### R3 (storage/upload)
Review đã xong. Trạng thái dưới đây do bên sửa (R3) tự ghi, chưa được rà soát lại. Đã kiểm rằng các test nêu tên bắt được lỗi: chạy trên code cũ, hoặc đưa từng lỗi trở lại code mới.

| Finding | Mức | Trạng thái | Cách sửa | Test |
|---|---|---|---|---|
| R3-M1. Byte đang tải lên không tính vào quota (PoC: quota 1 MB giữ 6,29 MB) | Medium | Đã sửa | Giữ chỗ dần dưới khoá dòng namespace (migration `202612231202`) | `TestR_3_PendingBytesCountTowardQuota` |
| R3-M2a. Reconcile/discard xoá được byte của object đang dùng | Medium | Đã sửa | UPDATE có điều kiện `pending → deleting` trước khi chạm blob | `TestR_3_ReconcileNeverTouchesCommitted`, `TestR_3_SlowPutReclaimed` |
| R3-M2b. twophase chạy `Undo` trước khi kiểm state | Medium | Đã sửa | Nhận quyền bằng state `rolling_back` trong transaction ngắn, `Undo` ngoài transaction | `TestR_3_TwoPhaseConcurrentRollback`, `TestR_3_TwoPhaseRollbackVsCommit` |
| R3-M2c. `PGBlobStore.Open` không phát hiện chunk thiếu | Medium | Đã sửa | Kiểm dãy chunk liên tục và tổng kích thước | `TestR_3_MissingChunksDetected` |
| R3-L3. Phân trang List bỏ sót key | Low | Đã sửa | `key COLLATE "C" > $3` | `TestR_3_ListPagesEveryKey` |
| R3-L4. Khoá ký download là hằng số khi thiếu env | Low | Đã sửa | Khoá dẫn xuất riêng; thiếu env thì ngẫu nhiên theo process | `TestR_3_DownloadKeyNotConstant` |
| R3-L5. Download không kiểm gate của plugin | Low | Đã sửa | 404 khi plugin tắt, tripped, chưa duyệt hoặc đã gỡ | `TestR_3_DownloadChecksGate`, `TestR_3_InventoryAttachmentsPlugin` |
| R3-L6. clamd trả OK cho file không quét hết | Low | Đã ghi tài liệu | `AlertExceedsMax`, `AlertEncrypted` và các giới hạn trong plugin-sidecars.md; đã thử với clamd 1.4 thật. Lõi không tự phát hiện được cấu hình sai | không có test tự động |
| R3-L7. Tên file còn ký tự bidi/format | Low | Đã sửa | Bỏ mọi ký tự Cc, Cf, Zl, Zp | `TestR_3_Sniff` |
| R3-L8. Client gửi cookie và CSRF tới origin khác | Low | Đã sửa | `resolveUrl` từ chối URL khác origin | `upload.test.ts` |

Phần bổ sung từ review ngoài #7: xem EXTERNAL-7-R3.md.

### Kết luận
**Chưa merge vào master được.** Phải sửa trước:
1. R-H1 (trusted theo bản duyệt, cộng CODEOWNERS)
2. R-H2 (FK chặn xoá group)
3. Hoàn tất review R3

R-M1 và R-M3 nên sửa cùng đợt. R-M2 chấp nhận được theo mô hình tin cậy, nhưng phải ghi rõ trong tài liệu.

### Trạng thái sửa phần R1 (bên sửa tự ghi, chưa được rà soát lại)

| Mục | Trạng thái | Cách sửa | Test |
|---|---|---|---|
| R-H1 trusted theo manifest | Đã sửa | `App.pluginIsolation` chỉ trả `trusted` khi hash manifest khớp bản commit hoặc hash đã duyệt trong `core.plugins`; không khớp hay không đọc được thì chạy isolated. Cài lần đầu mà chưa duyệt: `pending_approval`, không tự duyệt. CODEOWNERS thêm `cmd/server/plugins_gen.go`, `plugins/*/plugin.yaml`. Branch protection ghi trong plugin-isolation.md, **phải bật tay trên GitHub** | `TestR_1_TrustedOnlyWhenApproved`, `TestR_1_UnapprovedTrustedMigrationCannotTouchCore`, `TestR_1_repo_codeowners` |
| R-H2 FK chặn xoá group | Đã sửa (có phần còn lại) | Guard tĩnh `checkPluginForeignKeys`; provision kiểm catalog bằng `verifyCoreDeletes`; `webkit-plugin check` bắt ca cùng một cột; logger không ghi `DETAIL`. Còn lại: ca chỉ lộ ở bước catalog thì ràng buộc đã tồn tại cho tới khi chạy lệnh `DROP CONSTRAINT` in trong lỗi; log của chính PostgreSQL vẫn có `DETAIL` nếu không đặt `log_error_verbosity = terse`; FK của plugin trusted không bị kiểm | `TestR_1_PluginGuardForeignKeysNeverBlockCore` (gồm PoC), `TestR_1_ProvisionRefusesBlockingConstraints` (có `DELETE FROM core.groups` thật), `TestR_1_PluginRowDataStaysOutOfCoreLogs`, `TestR_1_sql_set_null_not_null` |
| R-M1 pool lõi không trần | Đã sửa | Pool riêng trên role lõi, `max_conns` = `db_pool` của tier (thay cho semaphore, vì `Deps.DB` là `*pgxpool.Pool`); tính vào ngân sách kết nối | `TestR_1_TrustedPluginCannotStarveCorePool` |
| R-M2 egress qua thư viện | Chấp nhận | Ghi trong plugin-isolation.md kèm biện pháp bù; analyzer vẫn cảnh báo | không có test mới |
| Low `plugin_read` | Đã sửa | Migration `202612231204`: chỉ cấp khi cả hai plugin `active`; `Trip()` gọi apply trong cùng transaction (savepoint) | `TestR_1_PluginReadFollowsState` |
| Low CODEOWNERS cả cây | Đã sửa | `check` đòi mọi file (cả file thêm sau) của plugin trusted có owner | `TestR_1_trusted_codeowners_whole_tree` |
| Low `verifyExternal` | Đã sửa | Từ chối EXECUTE thừa trên `core_api`, kể cả qua PUBLIC | `TestR_1_ExternalProvisioning` |
| Low `23503` | Chấp nhận | Ghi trong plugin-isolation.md | không có test mới |
| Bổ sung: `-- +goose ENVSUB ON` chép biến môi trường của job migrate vào bảng plugin | Đã sửa ("main" sửa) | `badGooseAnnotation` trong `guard_plugin.go`: chỉ cho Up, Down, StatementBegin, StatementEnd, NO TRANSACTION | `TestT_PluginGuardGooseEnvsub` |

### Trạng thái sửa phần R2 (bên sửa tự ghi, chưa được rà soát lại)

| Mục | Trạng thái | Cách sửa | Test |
|---|---|---|---|
| R-M3 semaphore dataset chung | Đã sửa trong một pod; trần toàn cụm vẫn nhân theo số pod | Tối đa 2 truy vấn mỗi actor trong 8 suất của process; `/datasets` và `:query` 60 lần/phút mỗi actor. Trần toàn cụm và phương án: reporting.md "Cluster-wide ceiling" | `TestR_2_PerActorConcurrency`, `TestR_2_DatasetsRateLimited` |
| Low cột của kết quả row-level | Đã sửa | `checkResult` chỉ nhận chiều/chỉ số đã khai, đúng kiểu | `TestR_2_RowLevelColumns` |
| Low `stats_audit_daily` | Đã sửa (có phần còn lại) | Migration `202612231101` bỏ cột phạm vi; `core.audit_daily` bỏ nhóm dưới 5 sự kiện với người xem theo phạm vi. Còn lại: so hai truy vấn chồng nhau vẫn suy ra được số nhỏ | `TestR_2_CoreDatasetsHTTP`, `TestR_2_MinCountHaving` |

## Rà soát lại trước khi merge (đợt T)

Bản "new" chép từ working tree lúc **2026-12-14 02:41:12 (+07)**; bản "old" là commit 55e7535. Cuối đợt đã so lại: `go/` và `tools/` của cây thật vẫn trùng với bản chép. DB riêng: `webkit_psr4_old`, `webkit_psr4_new`.

**Kết luận: chưa merge.** R-H1, R-H2 và 8 mục HIGH của EXTERNAL-7 đã sửa thật ở đúng kịch bản được báo. Cần sửa T-1 trước khi merge; T-5 là lỗi mới do đợt này tạo ra, nên sửa cùng lúc. Các mục Thấp có thể để sau.

### Phát hiện

- **[Cao] T-1. Mục 2.6 còn hở với tài khoản SCIM** (`go/internal/core/sso/sso.go:295`, `mayLinkByEmail`). Điều kiện `active && scim_managed && !is_super_admin` không kiểm "chưa từng đăng nhập" như chú thích của hàm nói. Kịch bản: tài khoản SCIM có mật khẩu, đã từng đăng nhập; admin gọi `:resetMfa` (xoá mật khẩu); người khác có cùng email đã xác minh ở IdP đăng nhập SSO thì danh tính của họ được gắn vào tài khoản và họ nhận cookie phiên, không qua bước xác nhận. Đã chạy: thành công trên cả old và new; trước khi reset thì bị chuyển tới `/login/link`. Điều kiện cần: kẻ tấn công có danh tính ở IdP được tin, mang email đó. Đọc code, chưa chạy: super admin nhận quyền qua group không được nhận ra, vì hàm chỉ xem cột `is_super_admin`. Hướng sửa: đòi `last_login_at IS NULL` và dùng `UserHoldsSuperAdmin` như khi gỡ liên kết.
- **[Trung bình] T-5. Vượt quota lưu trữ bằng credit của bản bị thay** (`go/internal/core/storage/service.go:246`). Lần ghi đè được dùng `oldSize` mà không giữ chỗ; xoá object cũ khi ghi đè còn chạy thì chỗ đó được giải phóng, lặp lại với key khác được. Đã chạy với quota 1 MiB: old từ chối cả 6 lần ghi đè; new cho 6 lần cùng chạy, kho giữ 4.718.592 byte (4,5 lần quota) trong khi usage báo 0. Chú thích "nhiều nhất gấp đôi quota" vì vậy sai. Khi commit quota vẫn đúng: chỉ 1 trong 6 thành công. Hướng sửa: khi `Delete` hoặc khi bản cũ bị thay, chuyển credit của lần ghi đè đang chạy thành giữ chỗ.
- **[Thấp] T-2. `PUT /me/password` đang chạy ghi lại mật khẩu sau `:resetMfa`** (`go/internal/core/auth/login.go:432`). Đã chạy trên old và new, cửa sổ race được kéo dài bằng transaction giữ khoá. Có từ trước.
- **[Thấp] T-3. Đăng nhập bằng mật khẩu cũ, đang chạy khi mật khẩu được đặt lại, vẫn nhận phiên.** Chạy như T-2. Có từ trước.
- **[Thấp] T-4. Plugin isolated vẫn `ALTER TABLE ... SET NOT NULL` được lúc chạy** vì sở hữu bảng của mình, nên vẫn chặn được `DELETE FROM core.groups`. Đã chạy trên old và new.
- **[Thấp] T-6. pluginlint không báo `go/parser.ParseFile("/proc/self/environ")`.** Đã chạy linter trên new. Chưa thử đọc dữ liệu; theo API thì chỉ lộ một phần nhỏ qua thông báo lỗi cú pháp.
- **[Thấp, chỉ đọc code] Jobs:** `WorkerID` dùng chung cho cả tiến trình và `:retry` đặt `attempt` về 0, nên handler cũ có thể trùng fencing token với lần chạy mới trên cùng pod (cần mất lease mà tiến trình còn sống). Event delivery không có fencing.
- **[Thấp, chỉ đọc code] rediskit (chưa nối vào app):** lỗi hết pool cũng bật cooldown và chuyển sang cửa sổ đếm của fallback, nên tải cao có thể nới giới hạn. Khoá chứa SHA-256 không có secret của IP, dò ngược được; nên dùng HMAC.

### Tấn công đã chạy trên old và new

| Mục | old | new |
|---|---|---|
| R-H1: migration và `Deps.DB` của plugin | chạy bằng role `webkit`, ghi được `core.users` | role `webkit_plugin_<id>`, bị từ chối, `pending_approval` |
| R-H2: plugin chặn xoá group | NOT NULL, đổi tên cột, chuỗi FK: xoá bị chặn | bị từ chối bởi guard tĩnh hoặc bước kiểm catalog |
| 2.1 đến 2.8 | tấn công thành công | bị chặn (trừ biến thể T-1) |
| 2.2: 40 vòng khoá và đăng nhập đồng thời | 33 phiên sống của user đã khoá | 0 |
| 2.3: token scope B trên mọi route GET | `/role-bindings` lộ scope A | không lộ |
| 2.8: proxy IPv4-mapped, có zone | sai | đúng |
| SSO với email chưa xác minh | không liên kết | không liên kết |
| Idempotency: token yếu dùng lại key; user đã mất quyền | nhận phản hồi cũ | 403 |
| Idempotency: 30 request song song; user khác cùng key | 1 dòng; không nhận được | 1 dòng; không nhận được |
| 7 biến thể `goose ENVSUB`, NOTIFY gắn nhãn, `pg_notify` | được nhận | bị từ chối |

Đính chính R-H1 của đợt R: guard module cũ đã từ chối DDL tĩnh lên `core`, nên "DDL tự do trong migration" là nói quá. Lỗi thật là role được dùng. Sau khi bước kiểm catalog từ chối, ràng buộc đã nằm trong DB, nên việc xoá group vẫn lỗi tới khi có người gỡ nó.

**"Replay bỏ qua kiểm tra theo object" là Thấp.** Chỉ cùng người gọi, cùng credential, cùng body, trong 24 giờ, nhận lại đúng phản hồi cũ của mình; không có hành động mới. Chỉ quan sát được với một phản hồi 422 đã lưu trên `/role-bindings`. Theo code, chạy hai lần vẫn có thể xảy ra khi `completeLease` lỗi sau khi thao tác đã xong, khi gia hạn lease gián đoạn quá 90 giây, hoặc khi đồng hồ các pod lệch hơn khoảng 60 giây.

### Luồng hợp lệ (chỉ chạy trên new)

Đạt toàn bộ test có sẵn của: `core/{auth,sso,iam,rbac,privacy,dataio,jobs,storage}`, `platform/{idempotency,twophase,middleware,ratelimit,pluginiso,rediskit}` (rediskit với Redis 7.2 thật), `internal/{migrations,plugins}`, `module`, `webkit`. Trong đó có lời mời, SSO lần đầu, break-glass, đăng ký MFA, và xuất hoặc ẩn danh dữ liệu của plugin đã tắt. Thay đổi hành vi (đọc code): user active không mật khẩu, không thuộc SCIM, bị gỡ liên kết IdP thì phải đặt lại mật khẩu trước khi liên kết lại.

### Chưa kiểm

UI và e2e; S3 thật; migrate lock với nhiều tiến trình và race của twophase bằng PoC riêng (chỉ đọc code và chạy test có sẵn); egress/`Deps.HTTP` bằng PoC riêng ngoài test có sẵn; bước sau `/login/mfa` của T-1; race của `confirmLink` với khoá tài khoản; toàn bộ test của pluginlint (chỉ chạy `TestT_4_*`).

### Đã xử lý sau rà soát (main, 2026-12-14)

| Mục | Trạng thái | Test (đã thử bỏ bản sửa: test đỏ) |
|---|---|---|
| T-1 | Đã sửa: tài khoản SCIM đã từng đăng nhập, hoặc có `super_admin` qua nhóm, không được liên kết chỉ bằng email. Nhận lời mời không cần MFA nay cũng ghi `last_login_at` | `TestT_1_NoSilentLinkToUsedSCIMAccount`, `TestT_1_FirstSSOLogin` |
| T-5 | Đã sửa: migration `202612231206`, credit chuyển thành giữ chỗ khi bản cũ bị xoá hoặc thu nhỏ | `TestT_CreditFollowsTheReplacedVersion` |
| T-2 | Đã sửa: đổi mật khẩu chỉ ghi khi hash cũ còn nguyên | `TestT_ChangePasswordRacingReset` |
| T-3 | Đã sửa: tạo phiên kiểm lại hash đã dùng để đăng nhập, vẫn trong một câu SQL | `TestT_LoginRacingPasswordReset` |
| rediskit | Đã sửa: hết pool không bật cooldown; khoá dùng HMAC | `TestRedis_BusyPoolIsNotAnOutage`, `TestRedis_KeysHideTheirInputAndDoNotCollide` |
| T-4 | Chưa sửa: plugin sở hữu bảng của mình nên DDL lúc chạy không chặn được trong cùng database; cần mức `remote` | |
| T-6 | Đã sửa 2026-12-14: cấm import `go/*` trong plugin | `TestP_P3_Analyzer` (badimports) |
| Fencing của job khi `:retry` | Đã sửa 2026-12-14: mỗi lần nhận job có mã riêng trong `worker_id`; `UpdateProgress`/`SetResult` trả `ErrClaimLost` cho lần chạy cũ | `TestU_RetriedJobIsFencedFromItsOldRun` |
| Fencing của event delivery | Đã sửa 2026-12-14: kết quả chỉ ghi khi `started_at` còn là của lần nhận đó. Vẫn là giao ít nhất một lần, người nhận khử trùng theo event id | `TestU_LateDeliveryOutcomeIsIgnored` |
