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

Mỗi mục có test hồi quy tái hiện PoC và nay thất bại khi khai thác. Chi tiết: docs/progress/P7.md, DECISIONS.md "2026-12-22 (P7)".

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

