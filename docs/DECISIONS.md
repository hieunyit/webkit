## 2026-12-26 (owner): Trivy và ZAP chặn merge
- **Quyết định owner:** `ci-gate` cần thêm `build-image` (Trivy) và `dast` (ZAP baseline). Trước đây hai job này chạy nhưng không chặn, nên PR có quét image hay DAST đỏ vẫn merge được.
- **Đánh đổi:** registry hay báo `Data limit exceeded` hoặc 429, nên phải chạy lại job hỏng nhiều hơn. Lỗi hạ tầng thì rerun, không bỏ job khỏi gate.
- **Kèm theo:** `dast` bỏ điều kiện sự kiện để chạy cả trên tag và lần chạy tay, vì `gate.sh` chỉ chấp nhận skipped cho job chỉ chạy trên pull request.

## 2026-12-26 (owner): trần 1 MiB cho changes trong audit của plugin
- **Chủ dự án quyết:** `core_api.audit_append` từ chối `changes` lớn hơn 1 MiB (1048576 byte), SQLSTATE `22023`, thông báo `changes too large (max 1048576 bytes)`. Trần cố định, không có cấu hình: audit ghi điều đã đổi (id, trường, tóm tắt), không ghi nguyên tài liệu, và một entry quá lớn làm phình hàng đợi, chuỗi audit và mọi bản forward.
- **Cách đo.** `octet_length(p_changes::text)`: dạng text chuẩn của `jsonb`, cùng giá trị thì cùng số byte, không phụ thuộc nén hay TOAST như `pg_column_size`; một lượt tuyến tính, kiểm trước lượt quét từng trường.
- **Phạm vi.** Chỉ đường plugin (migration `202612291500_audit_append_changes_cap`, cùng chữ ký và quyền); writer audit lõi bằng Go không đổi. Phía Go không kiểm trước: byte JSON của Go khác dạng text của `jsonb`, nên chỉ có một nơi quyết định.
- Test: `TestP_AuditAppendCapsChangesSize` (`go/internal/platform/pluginiso`).

## 2026-12-26: tag gắn vào merge commit trên `master`
- **Vấn đề:** quy trình cũ tag commit của PR phát hành trước khi merge và trước khi CI của PR xanh. Gate `--tag` không kiểm commit có nằm trên `master` không. Go proxy giữ `vX.Y.Z` mãi mãi, gắn nhầm commit thì không dời được.
- **Quyết định:** PR phát hành được ghi ngày cho đúng version đích khi chưa có tag (`check-release-state.mjs --pr`), merge bằng merge commit, chạy Perf large trên `master`, rồi tag merge commit đó. Job `build-image` dừng trước khi build nếu commit của tag không nằm trên `master`. Version cũ hơn có ngày mà không có tag vẫn đỏ.
- **Còn lại (cài đặt repo, owner):** tag ruleset cho `v*`.

## 2026-12-23: cầu dao plugin tự phục hồi (CronHub CH14 F4)
- **Chủ dự án quyết:** cầu dao plugin tắt tạm rồi tự bật lại sau vài phút, thay cho "tripped đến khi quản trị viên `:enable`". Trước đây một đợt lỗi ngắn (DB chập chờn, deploy lỗi rồi rollback) để plugin bị chặn trên cả cụm cho tới khi có người vào bật.
- **Thiết kế.** `core.plugins` có thêm `tripped_until` (hạn), `trip_streak` (số lần ngắt liên tiếp) và `recovered_at` (migration `202612290601`, chỉ thêm cột, bản cũ bỏ qua). Trip vẫn lưu ở DB nên mọi pod thấy qua NOTIFY. Thời gian chờ = `plugins.breaker.cooldown` (mặc định 5 phút, ép vào 30 giây..1 giờ) nhân đôi mỗi lần ngắt lại liên tiếp tới `plugins.breaker.max_cooldown` (1 giờ): 5, 10, 20, 40, 60 phút. "Liên tiếp" là ngắt lại trong `plugins.breaker.reset_after` (30 phút) kể từ lần tự phục hồi trước; khoẻ lâu hơn thì đếm lại từ 1. Quá `plugins.breaker.max_recoveries` (5) lần liên tiếp: `tripped_until` null, `state_reason` `breaker_exhausted`, chỉ `:enable` gỡ. `plugins.breaker.auto_recover: false` giữ kiểu cũ. Số `5` và `30 phút` là mặc định hợp lý, vận hành chỉnh được.
- **HA.** Mỗi pod chạy `RecoverDue` mỗi 5 giây; chuyển trạng thái là một câu `UPDATE ... WHERE state='tripped' AND tripped_until <= $now` trên dòng, nên đúng một pod thắng (pod còn lại không thấy dòng), pod thắng ghi audit `plugin.recovered` và áp lại `plugin_read` trong cùng transaction; các pod khác thấy qua NOTIFY như mọi đổi trạng thái. Sai lệch đồng hồ giữa các pod chỉ làm lệch hạn cỡ giây. Khởi động lại giữa lúc ngắt giữ nguyên hạn vì hạn nằm ở dòng DB. Half-open: sau khi về `active` plugin nhận toàn bộ lưu lượng với cửa sổ lỗi rỗng; chạm lại ngưỡng thì ngắt lại với thời gian chờ gấp đôi. Không có "thăm dò một request": nó cần thêm trạng thái chung giữa các pod và gate hiện chỉ có đóng/mở.
- **Tắt tay không bao giờ tự bật.** `:disable` trên plugin đang ngắt xoá trạng thái ngắt (`active`, `enabled=false`, không hạn), nên tự phục hồi không có gì để làm. `:enable` phục hồi ngay và đặt lại streak. Chỉ plugin `active` mới bị ngắt (plugin `pending_approval`/`failed` đã bị chặn), và hết hạn thì plugin về `pending_approval` thay vì `active` nếu hash duyệt đã đổi trong lúc bị ngắt: cầu dao không vượt qua bước duyệt.
- **Hợp đồng HTTP.** Không đổi mã lỗi: route plugin lúc ngắt vẫn 404 `plugin_disabled`; `Plugin` có thêm `tripped_until` và `state_reason` có thêm `breaker_exhausted` (cộng thêm, `x-changelog`). 401 của runner `machine_tx` lúc ngắt đến từ `authenticateMachine` (`go/internal/core/auth/machine_credentials.go`: join `pl.state='active'` trong câu xác thực, không có dòng thì 401 chung, cùng đường với credential sai hoặc hết hạn). Phân biệt "plugin đang ngắt" để trả 503 + `Retry-After` cần thêm một truy vấn trên đường xác thực bảo mật và làm lộ cho người giữ credential hợp lệ rằng plugin đang ngắt; chưa làm. Runbook ghi 401 lúc plugin `tripped` là tạm thời (credential không bị thu hồi). Chủ dự án quyết giữ 401: credential không bị thu hồi, runner cần backoff rồi thử lại.
- **Quan sát.** Audit `plugin.tripped` có thêm `trip_streak`, `cooldown_seconds`, `auto_recover`; audit mới `plugin.recovered`. Metric `webkit_plugin_breaker_events_total{plugin,event=trip|exhausted|recover}` và `webkit_plugin_tripped_until_timestamp_seconds`; `webkit_plugin_tripped` giữ nguyên. Chủ dự án quyết: `WebkitPluginTripped` hạ xuống warning (mỗi lần ngắt, kể cả lần sẽ tự phục hồi); thêm `WebkitPluginTrippedRepeatedly` (critical, từ 3 lần ngắt trong 30 phút) và `WebkitPluginBreakerExhausted` (critical, bị ngắt mà `tripped_until` = 0, tức không tự phục hồi). Mặc định 5 lần ngắt liên tiếp rồi chỉ quản trị viên, `reset_after` 30 phút: giữ.
- **Rà soát bảo mật.** (1) Phục hồi gọi `resetBreaker()` của pod thắng và `Refresh` cũng đặt lại khi thấy `recovered_at` đổi, nếu không pod đó không bao giờ ngắt lại. (2) `UPDATE` phục hồi thêm `version_installed = <bản của pod>`, và `reconcile` ưu tiên `pending_approval` hơn `tripped` khi hash duyệt khác (xoá hạn), nên pod bản cũ trong rolling deploy không đưa plugin đổi capability về `active`. (3) Áp lại grant lỗi: trạng thái (cổng) vẫn đã đóng/mở đúng; lỗi được đếm (`webkit_plugin_grant_apply_failures_total{phase}`), cảnh báo `WebkitPluginGrantApplyFailed` và pod thử lại mỗi nhịp `breakerLoop` tới khi xong. (4) Hạn ghi và so sánh theo đồng hồ DB (`clock_timestamp()`), không theo đồng hồ pod; chỉ test gọi `SetClock` mới dùng đồng hồ giả. (5) `plugin.disabled` có `previous_state`; plugin bị bản cũ `:disable` khi đang ngắt được gỡ hạn âm thầm, không ghi `plugin.recovered`.
- **Không đổi:** ngưỡng, cửa sổ lỗi, cách đếm lỗi (panic, 5xx, watchdog), phép đọc trạng thái của gate, các hàm SQL `core_api` (chúng chỉ nhìn `state='active'`).
- **Nâng cấp cuốn chiếu.** Pod chạy bản cũ ngắt plugin không có `tripped_until` nên theo kiểu cũ (chỉ `:enable`); pod mới chỉ tự phục hồi dòng có hạn.
- Test: `go/webkit/breaker_recover_db_test.go` (`TestBreaker_*`, đồng hồ giả, DB thật), `go/internal/plugins/breaker_recover_test.go`.

## 2026-12-22: `machine_tx`, xác thực máy gắn với giao dịch ghi của plugin
- **Vì sao.** Runner của plugin (tiến trình máy, không có người) cần ghi qua API lõi với quyền hẹp, thu hồi được, mà vẫn nằm trong giao dịch domain của plugin như `human_tx`. Token bearer đơn thuần bị đánh cắp là dùng được, và không gắn với giao dịch. Chọn: chứng chỉ client mTLS do CA riêng của lõi ký (`machine_ca.*`) cộng bearer `wkmt_`, kiểm cùng nhau bởi `Deps.Machines.RequireInTx` ở bước cuối của giao dịch, giữ khoá credential, IAM và quyền tới commit. Capability `machine_tx` thử nghiệm, chỉ plugin `isolated`; quản lý (`CreateEnrollmentInTx`, `RevokeInTx`) cần thêm `human_tx` với ý định nâng quyền `<plugin>:manage`. Route ghi dùng `module.MachineOnly("<plugin>:runner")` và `module.TransactionalReplay()` (bỏ kho idempotency HTTP, `Cache-Control: no-store`, handler tự chống trùng trong giao dịch).
- **Phương án đã cân nhắc.** (1) Chỉ bearer/API token: không gắn với kênh, bị tái dùng khi lộ. (2) Chỉ mTLS (không bearer): chứng chỉ khớp nhưng không kiểm được thế hệ đã bị đổi mới, không khoá được giao dịch. (3) Lưu phản hồi gia hạn trong replay cache để runner phục hồi khi mất phản hồi: bí mật nằm lại trong kho dùng chung, bị từ chối. (4) Terminate TLS ở reverse proxy: lõi không thấy leaf, nên không hỗ trợ.
- **Hệ quả.** Gia hạn (sau 12 giờ, credential sống 24 giờ) đổi thế hệ trong một commit và loại ngay cặp cũ; nếu phản hồi hoặc việc cài đặt cục bộ bị mất thì runner bị khoá và admin được nâng quyền phải `RevokeInTx` rồi tạo enrollment một lần mới cho cùng định danh. Chấp nhận khoá này thay cho khả năng phục hồi từ replay cache. Credential chỉ bị thu hồi (H2) khi plugin bị disable hoặc mất duyệt `machine_tx`; breaker mở, lỗi khởi động, replica thiếu plugin lúc rolling deploy (`missing`) hay duyệt lại chỉ chặn dùng qua join `pl.state = 'active'` của `core_api.machine_require`, không đặt `revoked_at`. Gắn runner trùng trả 409. Hạ cấp xoá mọi binding và cần enroll lại.
- **Listener mTLS.** Phục vụ TLS 1.3 trực tiếp: `tls.cert_file`, `tls.key_file`, `machine_ca.file`, `machine_ca.key_file` (env `WEBKIT_TLS_*`, `WEBKIT_MACHINE_CA_*`), cả bốn cùng đặt hoặc cùng bỏ, tệp đọc được, nếu không thì khởi động lỗi (`Config.Validate`); bỏ trống giữ HTTP như cũ, listener HTTP không cấp hay nhận credential máy. Client cert tuỳ chọn (`VerifyClientCertIfGiven`) nên route người dùng vẫn chạy. CA dành riêng cho xác thực client, cùng signer trên mọi replica; reverse proxy phải chuyển nguyên kết nối TLS.
- **Nâng cấp cuốn chiếu.** Chạy migration `202612290505` trước khi chạy binary mới (bảng `core.machine_credentials`, `core.machine_tx_proofs`, `core_api.machine_require`, trigger thu hồi, `core_api.human_require` giữ khoá của `202612290504` và thêm kiểm idle timeout cùng SQLSTATE `WK401`). Binary cũ không bao giờ provision `machine_tx`. Trong lúc nâng cấp, binary cũ có thể trả 500 khi gặp `WK401` ở race step-up (nó chưa biết map về `ErrReauthenticationRequired`); client thử lại sau khi rollout xong. Không đổi tên migration cũ.
- **Review bảo mật (0dd9b33).** Ghi danh chỉ gắn runner vào service account do chính người ghi danh sở hữu (kiểm ở host và lại ở `machine_require`); `machine_require` kiểm proof người dùng (`<plugin>:manage`, đúng scope, nâng quyền) trước mọi ghi. Đổi hash manifest đưa plugin sang `pending_approval` nhưng `machine_tx` vẫn nằm trong `approved_capabilities`: credential được giữ, bị chặn trong lúc chờ và dùng lại được sau khi duyệt lại không cần enroll lại (tối đa 24 giờ tuổi thọ). Từ chối ở cổng chỉ log cảnh báo, không audit (không có actor đã xác thực, và bản ghi audit trong giao dịch plugin sẽ rollback cùng nó). Migration `202612290505` sửa tại chỗ vì mới nằm trên nhánh này, chưa phát hành.
- Nguồn: `docs/architecture/human-transaction-authorization.md`, mục Changelog "Unreleased", test `TestMachineCredentialsSurviveTransientPluginStates`.

## 2026-12-18: R-04 duyệt lần cài đầu của plugin (thay A2.1 "deploy duyệt lần cài đầu")
- Chủ dự án quyết (2026-12-18), thay quy tắc "lần deploy duyệt lần cài đầu của plugin `isolated`" (2026-12-20 P1, giữ ở v2 A2). Nay chỉ mục khớp với manifest đã biên dịch trong `plugins.capabilities.json` (`approval_mode: git`, CODEOWNERS) duyệt lần cài đầu. Không có mục khớp (thiếu mục, manifest khác, hoặc `approval_mode: ui`): `Prepare` ghi `pending_approval`, `approved_capabilities_hash` rỗng, `approved_capabilities` `{}` (cùng dạng dòng của plugin trusted chưa duyệt, nên SQL `core.plugin_caller`/`plugin_may_read`/`plugin_core_api_allowed` đã từ chối đúng, không cần migration). Plugin `isolated` được super admin duyệt trong UI; plugin `trusted` chỉ qua snapshot (UI vẫn 409 như R1, không mở rộng).
- Một điều kiện duy nhất `Manager.firstInstallUnapproved` dùng cho `Prepare` (dòng mới), `Capabilities`, `Pending` (giới hạn, critical trước Prepare) và `State` khi không có DB (harness).
- Dev: `plugins.approval.dev_auto_approve` (mặc định false; env `WEBKIT_PLUGINS_APPROVAL_DEV_AUTO_APPROVE`) cho deploy duyệt lần cài đầu của plugin `isolated` từ manifest như trước; không bao giờ duyệt plugin `trusted`. `app.deploy_env: production` với công tắc bật thì Build lỗi (từ chối thay vì lặng lẽ bỏ qua, để vận hành thấy cấu hình sai). Harness test (`p1App`, `p1DBApp`, `p5Keys`, `r02DBApp`) bật nó trừ khi test tự đặt; `web/e2e/real/run.sh` bật cho fixture `_e2edep` (deploy_env dev). `inventory` có mục trong snapshot nên server thật, DAST và compose không đổi.
- Không đổi: nâng cấp của plugin đã duyệt (cùng hash thì không duyệt lại, hash khác thì `pending_approval` với giao của manifest và bản duyệt cũ, snapshot khớp thì duyệt bởi deploy); không bản duyệt hợp lệ nào bị mất.
- Test: `TestR04_FirstInstallApproval`, `TestR04_NoDatabaseHarness`, `TestR04_DevSwitchRefusedInProduction`.

## 2026-12-22 (review3 backend, mức thấp): fail closed ở privacy, pluginiso, reporting, notifyutil, rolling-upgrade
- **Privacy:** `withPIITx` luôn `SET LOCAL ROLE webkit_privacy`, kể cả trên pool `WEBKIT_DB_PRIVACY_URL`. Trước đây URL đó được tin là login `webkit_privacy` mà không kiểm; trỏ nhầm vào login app thì job ẩn danh chạy với quyền của app. Login không phải thành viên role thì lỗi tiếng Anh nêu rõ điều kiện, giao dịch rollback.
- **pluginiso:** `URL` dùng `config.IsProductionEnv` (giá trị lạ = production), thay vì bỏ qua lỗi parse và bỏ `verify-full`.
- **reporting:** lần điền cache chung (coalesced) chia sẻ cả kết quả lẫn lỗi của leader cho mọi caller đang chờ lần đó; caller sau khi lần điền kết thúc mới bắt đầu lần mới. Không thử lại tuần tự (N caller chờ N lần timeout). Đổi lại: một lỗi tạm của leader (kể cả hết hạn ngữ cảnh của riêng leader) được chia cho các caller đồng thời đó.
- **notifyutil:** `tx` nil là lỗi lập trình nhưng thông báo là best effort, nên ghi log (`user_id`, `kind`) rồi bỏ qua, không panic.
- **rolling-upgrade.sh:** server thoát graceful khi SIGTERM trả 0 (`App.Serve` trả `runErr`, thường nil). Script chờ từng PID, chấp nhận 0 hoặc 143, mọi mã khác làm script hỏng, thay vì `wait` gộp bị `set -e` huỷ ngay khi một server thoát khác 0.

## 2026-12-18: R-02/R-03 ranh giới tin cậy và vòng đời plugin (review L1–L3)
- **L1.** `module.ServiceProvider` (`Provide` nhận con trỏ tới Deps dùng chung của core), `module.RegistryAware` và `plugingate.Aware` là hook chỉ của core component và module thường: Build không bao giờ gọi chúng trên plugin (`UsePlugin`). Plugin cài một trong ba hook bị đánh `failed` (`capability_violation`, kind `core_hook`) thay vì chạy trên trạng thái nó không nhận được; plugin `critical` dừng Build. Trước đó plugin nhận `Provide(&a.deps)` (Pool, Secrets, Authz... của core) trước mọi giới hạn. Test: `TestR02_L1_*`.
- **L2.** Một nguồn sự thật cho "active": khi có DB, thiếu dòng `core.plugins` nghĩa là không có bản duyệt, nên `State` = `disabled` (gate HTTP, `Claimable` của job, service registry, `enabled_plugins`, workspace) cùng với `Capabilities` rỗng như trước. Không DB (harness), plugin trusted chưa duyệt là `pending_approval` giống lần cài đầu của `Prepare`. Mọi kiểm tra cổng của core đều chạy lúc request, nên trước `Prepare` không ai thấy trạng thái này. Test: `TestR02_L2_MissingRowIsNotActive`.
- **L3.** `syncPlugins` chạy cả khi bản build không có plugin nào nhưng có component plugins của core: dòng của plugin vắng mặt chuyển `missing` (ngữ nghĩa sẵn có, không xoá dữ liệu hay bản duyệt); deploy mang plugin trở lại chạy trên bản duyệt cũ. Replica cũ còn chạy plugin vẫn coi dòng `missing` của pod khác là thông tin (không đổi). Test: `TestR02_L3_SyncWithoutPlugins` (1 → 0 → 1, hai app trên một DB).
- Không đổi: chính sách duyệt lần cài đầu (A2.1), không migration.
## 2026-12-18: R-01 Workspace dọn an toàn (W1, W2, W3)
- W1 (P0, tái hiện được): Sweep xoá mọi thứ trong `plugins.workspace.dir` không phải thư mục plugin đang chạy (file, thư mục tên lạ). Bố cục mới `<dir>/webkit-workspaces/<deployment>/<plugin>`, thư mục deployment mang file đánh dấu `.webkit-workspace`; dọn dẹp chỉ xoá thư mục thật (không symlink) tên hợp lệ trong thư mục có đánh dấu, mất đánh dấu thì không xoá gì. App từ chối khởi động (`workspace.ErrNotOwned`) khi `dir` không rỗng mà không có `webkit-workspaces`, hoặc thư mục deployment không rỗng mà không có đánh dấu. `deployment` mặc định suy từ `app.name` (`plugins.workspace.deployment` để đặt riêng): nhiều deployment chung một `dir` không xoá của nhau. Bản sao cùng deployment chung volume thì chung thư mục (trạng thái plugin theo từng process vẫn có thể purge thư mục của bản sao khác): khuyến nghị volume riêng mỗi pod hoặc `deployment` riêng. `workspace.New` trả lỗi; chưa phát hành nên không cần chuyển dữ liệu bố cục cũ.
- W2 (tái hiện được): truncate dưới writer khác đang mở và hai appender cùng file vượt quota/max_file; thêm: Sweep đếm lại giữa lúc giữ chỗ và lúc ghi làm mất byte đang ghi. Sửa: trạng thái chung theo file (kích thước là cận trên, mọi byte giữ chỗ trước khi ghi), recount lấy max(đĩa, giữ chỗ), không expire file đang mở ghi, `Remove` làm writer của file đã xoá trả `ErrWorkspaceClosed`. Quota vẫn theo một process.
- W3 (tái hiện được): `Close` chỉ đóng root gốc. Giờ đóng mọi root plugin, writer cũ bị từ chối, mọi lời gọi sau `Close` trả `ErrWorkspaceClosed`.

## 2026-12-18: PR-16C kiểm chứng DX bằng fixture `plugins/_dxfix`
- Fixture test-only (`plugins/_dxfix`, tiền tố `_` nên không vào sync, server, web, lock hay snapshot; hash duyệt của `inventory` và hành vi plugin khác không đổi). Sinh bằng `webkit-plugin new dxfix --crud --profile internal@2` rồi thêm tay `backend/sdk.go`: profile `internal@2` (`iam.directory`, `reporting.iam`), Directory search + phân trang limit+1, `Capabilities.Has/Require` (permission_denied), dataset theo actor, `Deps.Integrations` với server cục bộ (chưa duyệt chính sách thì `ErrIntegrationUnavailable`), `Deps.Workspace` (quota, TTL bằng đồng hồ tiêm được). Không thêm plugin nghiệp vụ, không sửa Core để fixture chạy, không chuyển sang trusted.
- Ghi 11 điểm vướng của người viết plugin trong `docs/guides/plugin-dx-verification.md`; sửa các điểm rẻ: `new` in thêm bước `npm install`; `add capability integrations:<id>` hết bị từ chối; `moduletest.Integrations` và `moduletest.Config` (Kit có `Integrations`, `Config`); comment template nhắc `Deps.Workspace`.
- A5 hoàn tất phần lint: gợi ý `workspace/prefer-deps-workspace` (cảnh báo, không bao giờ là lỗi, `//webkit:allow` có lý do để tắt) cho `os.MkdirTemp`/`os.CreateTemp` gọi trực tiếp ở code không phải test. `os.MkdirTemp` vẫn hợp lệ. Fixture analyzer: `good` đổi sang `os.TempDir()` để giữ 0 chẩn đoán (và bài `GoAnalyzer` không có `want`), `badfiles` +3, `t4poc` +1, `t4good` +1 chẩn đoán `want`, fixture mới `wshint` (2 cảnh báo, 1 suppressed); danh sách hint trong thông báo `webkit:allow` có thêm quy tắc mới.

## 2026-12-18: PR-16B Workspace và moduletest (A5, A6)
- `Deps.Workspace` (`module.Workspace`): thư mục tạm riêng theo plugin, mode 0700, quota 256 MB đếm trên mọi đường ghi (`Create`, `Append`, truncate, file mở đồng thời), TTL 1 giờ, quét mỗi 10 phút, đường dẫn dựa trên `os.Root` (từ chối `..` và symlink thoát), xoá khi plugin disable/uninstall/trip/fail. Không thêm capability vào manifest nên không đổi hash duyệt. `os.MkdirTemp` giữ nguyên; lint cảnh báo plugin mới dùng trực tiếp chưa làm (cần sửa fixture analyzer, để PR-16C). Quota chỉ cưỡng chế qua API Workspace; giới hạn đĩa cứng cho mọi code plugin cần hệ điều hành/container.
- `go/module/moduletest`: fake nhẹ (Directory, Capabilities, Datasets, Workspace, Clock, CoreStats, `New(t)` Kit và `Deps()`), không DB, không kéo core. `go/testkit` giữ cho integration test; `testkit.NewDirectory/CoreStats/FoldName` là alias tương thích. Generator `new --crud` dùng moduletest. Đã thêm vào allow-list X8 và `docs/guides/public-api.md`.


## 2026-12-18: Integration profile và duyệt chính sách tích hợp (A4, PR-16A)
- Hai lớp duyệt: plugin được duyệt quyền dùng id (`capabilities.integrations`, trong approval hash); operator sở hữu
  profile `plugins.integrations.<id>` và chính sách của nó được duyệt riêng (`core.plugin_integrations`, super admin,
  phiên nâng cấp, `policy_hash` khớp, audit `plugin.integration_policy_approved`). Chưa duyệt lần nào thì không dùng được.
- Hiệu lực = giao của chính sách đã duyệt và cấu hình hiện tại, tính ở mỗi request: thêm host/port, đổi hostname, bật
  `allow_private`, mở rộng CIDR, `allow_http`, đổi `auth` (type/secret_ref/header/username) → chờ duyệt, plugin giữ
  phần đã duyệt; bớt host/port, thu hẹp CIDR, tắt private, bỏ auth, giảm timeout/max_response_mb → áp dụng ngay. Xoay
  secret sau cùng `secret_ref` không cần duyệt. Thêm (ngoài ma trận, theo hướng không mở rộng mặc định): tăng timeout
  hoặc max_response_mb cũng chờ duyệt. Khi auth đang chờ duyệt, transport không gửi credential nào.
- `allow_private` chỉ khi có `allowed_cidrs`; `allowed_cidrs` chỉ giới hạn địa chỉ không công khai. Metadata
  (169.254.0.0/16, fd00:ec2::/64, ...) và dải đặc biệt vẫn chặn kể cả khi CIDR phủ.
- `secret_ref` là tên biến môi trường; cấm `WEBKIT_*` (secret lõi, secret plugin khác) trừ `WEBKIT_INTEGRATION_*`.
  Plugin không đọc được secret: transport thêm header, `resp.Request` là request gốc của plugin.
- Profile chỉ có host DNS chính xác (không wildcard, không IP); cấu hình không override bằng env. Thu hẹp rồi mở lại tới
  mức đã duyệt trước đó không cần duyệt lại (chính sách đã duyệt không tự co lại).

## 2026-12-18: Plan v2, quyết định A1–A8
Nguồn: `docs/architecture/v2-open-decisions.md` mục A. Chi tiết xem mục đó.
- **A1.** Giữ SELECT theo manifest đã provision, giữ cổng dòng `core.plugin_may_read`. SDK phân biệt permission denied với kết quả rỗng.
- **A2.** Resolve và lưu approval trước `Plugin.Init`, tách prepare/finalize khi cần. Không cấp quyền nghiệp vụ chỉ vì chưa có `core.plugins`; deployment đã duyệt vẫn tự khởi động.
- **A3.** Directory SDK cho plugin trusted qua adapter dùng core repository và quyền hiện có; không mở thêm quyền role ứng dụng. `CoreStats` cho trusted chưa bắt buộc.
- **A4.** Hỗ trợ integration profile. Đổi đích egress, port, private access hoặc tăng quyền xác thực thì duyệt lại; cho `allow_private` theo integration (hostname, port, CIDR, kiểm tra transport). Rotation secret không cần duyệt lại.
- **A5.** Giữ tương thích `os.MkdirTemp`; khuyến nghị `Deps.Workspace` cho plugin mới, có quota, TTL và cleanup.
- **A6.** Tạo `go/module/moduletest`; giữ `go/testkit` cho integration test và wrapper tương thích cho API test hiện tại.
- **A7.** Chưa DROP hai view `stats_*`. Tách logical capability khỏi tên SQL object, giữ alias; chỉ loại bỏ sau thời gian deprecation và kiểm tra consumer.
- **A8.** Bổ sung năm core datasets vào catalog, chia bundle `reporting.iam`, `reporting.security`, `reporting.operations`; giữ actor RBAC và scope, không âm thầm đổi quyền profile đã phát hành.

Lộ trình (PR tiếp theo, có thể song song khi không cùng sửa contract):
- PR-14A: compatibility gate, CI security, catalog validation
- PR-14B: bootstrap approval trước Init (A2)
- PR-14C: sửa flaky test `TestP_5_EvilPluginBlocked`
- PR-14D: benchmark Large và performance regression
- PR-15A: Directory trusted adapter và pagination (A3)
- PR-15B: tìm kiếm theo từ giữa tên, tối ưu directory
- PR-15C: dataset catalog và capability profiles (A8)
- PR-15D: audit timezone và drill-down
- PR-15E: function signature và logical capability (A7)
- PR-16A: integration policy và approval (A4)
- PR-16B: workspace quota và moduletest (A5, A6)
- PR-16C: deprecation, migration guide và DX verification

## 2026-12-18: PR-15C dataset lõi trong catalog và nền tảng logical capability (A7, A8)
- Catalog có mục `datasets:` (không phải SQL object nên không vào DB contract, compatibility.yaml hay grant) và `logical_capabilities:`. `internal@2` thêm `reporting.iam/security/operations` (field `datasets_read` của bundle); không có `standard@2`; profile đã phát hành không đổi.
- `datasets_read` thủ công vẫn như cũ. Ba lớp kiểm tra: datasets_read đã duyệt, quyền người dùng hiện tại, scope provider.
- Alias logic chỉ ánh xạ tới object hiện tại, không cấp thêm, đóng băng như profile; chưa nối vào manifest, chưa DROP VIEW.

## 2026-12-11 — audit.tamper_evidence = object_lock: hoãn
- Đặc tả (dòng 1001, AUD-07 tuỳ chọn) cho phép none | hash_chain | object_lock. Hiện chỉ triển khai none và hash_chain; object_lock được chấp nhận trong config nhưng log cảnh báo "unsupported, ignored" và dùng hash_chain.
- Quyết định của chủ dự án: giữ nguyên, làm sau khi có nhu cầu tuân thủ WORM. Hướng làm: forward audit ra S3/MinIO Object Lock qua interface FileStore (go/internal/core/dataio).

## 2026-12-11 — Audit hash-chain: khoá một dòng giữ ngắn, không dùng sealer bất đồng bộ
- Sealer bất đồng bộ cần UPDATE audit_events sau khi ghi, trái AUD-05 (bất biến). Thông lượng ghi khi bật hash_chain có trần; muốn gỡ cần đổi đặc tả (vd. chain theo shard).

## 2026-12-12 — Thu hẹp public Go API (X8)
- Trước: 51 gói dưới `go/` import được từ ngoài (13 core + 12 `store` sqlc, 22 platform, migrations...). Sau: 15 gói, liệt kê ở `docs/guides/public-api.md`; còn lại chuyển (git mv) vào `go/internal/{core,migrations,platform,cmd}`.
- `go/platform/errors` và `go/platform/httpx` giữ đường dẫn public nhưng thành facade (alias kiểu, hàm bọc) của bản cài đặt trong `go/internal/platform`; phần chỉ khung dùng (SetBaseURL, WithRequestID, SetRouterFallbacks, Gate, mã lỗi đăng nhập/MFA/SSO...) không còn export ra ngoài.
- `cmd/server` giữ nguyên chỗ: nó chỉ import `go/webkit` + `examples/inventory`, giống project sinh ra, nên không cần chuyển vào `go/`. `tools/perf/hashpw` (cần `auth.HashPassword`) chuyển thành `go/internal/cmd/hashpw`.
- Phá vỡ API (downstream): import `go/core/*`, `go/migrations`, `go/platform/{csvlist,keys,log,longop,mail,metrics,middleware,ops,otel,ratelimit}` không còn biên dịch. Thay thế: `system.OpenAPIProvider` → `module.OpenAPIProvider` (alias, module cũ không phải sửa code); `UseCore(audit.New())` trong test → `UseCore(testkit.AuditCore())`. Project sinh bởi create-webkit-app không bị ảnh hưởng.
- Guard: `go/internal/apisurface` (TestL_X8_*) fail khi xuất hiện gói ngoài `internal` chưa nằm trong allow-list, hoặc code ngoài `go/` import `go/internal`.

## 2026-12-12: Helm giữ `audit.tamper_evidence: none`
Người dùng quyết định giữ mặc định `none` theo spec, khác với đề xuất M8 của bản đánh giá bên ngoài.

Môi trường cần chống sửa log audit thì tự bật `hash_chain` và cấp `WEBKIT_KEYS_AUDIT_HMAC`.

## 2026-12-12: SCIM không khoá/mở tài khoản tạo cục bộ
SCIM chỉ được tác động lên tài khoản do chính SCIM cấp (`scim_managed`). Gồm:
- khoá hoặc mở;
- vô hiệu hoá, kèm gỡ quyền và nhóm theo IAM-03;
- đổi tên, đổi email.

Tài khoản tạo cục bộ, kể cả đã liên kết IdP, thì SCIM nhận về 403. Admin cục bộ vẫn quản lý các tài khoản này.

SCIM vẫn được thêm tài khoản đó vào nhóm, trong giới hạn `sso.scim_grantable_permissions`. Lệnh không đổi gì (ví dụ active=true trên tài khoản đang hoạt động) vẫn được chấp nhận, để lần đồng bộ toàn bộ từ IdP không lỗi.

Hệ quả: khi nhân viên nghỉ việc, tài khoản cục bộ có liên kết IdP phải được khoá thủ công trong webkit, vì IdP không tự khoá được. Họ cũng không đăng nhập được qua IdP nữa, do IdP đã tắt tài khoản phía IdP.

Test: `TestEXT_M4_SCIMSourceScope`.

## 2026-12-12: Thao tác hàng loạt (J1): `go/platform/batch` + `Router.Batch`
- Gói public mới `go/platform/batch` (gói thứ 16). Module khai báo việc làm trên MỘT đối tượng (`Spec.Apply`, dùng lại đúng hàm service của endpoint đơn lẻ) và quyền cần cho từng đối tượng; gói lo phần còn lại: ids hoặc filter, giới hạn 200 (422 `batch_too_large` kèm `count`, `max`), một transaction với savepoint cho từng đối tượng, kiểm quyền theo scope của từng đối tượng, `all_or_nothing` (422 `batch_failed`, `errors[]` `{id, code, message}`) hoặc `per_item` (200, `results[]`), audit chung `batch_id`.
- `module.Router` thêm phương thức `Batch(path, h, opts...)`: phá vỡ cho ai tự cài đặt `module.Router` (chỉ fake trong test; module chỉ GỌI Router nên không bị ảnh hưởng). Router.Batch KHÔNG tự nới quyền (không tự thêm AnyScope): route mang đúng option của endpoint đơn lẻ.
- Mã lỗi mới trong catalog: `batch_too_large`, `batch_failed` (422).
- ~~Không có If-Match theo từng đối tượng trong lô~~ — **thay bởi M3 (2026-12-15, mục dưới)**: lô sửa đối tượng đã có nhận `items: [{id, version}]` và so version như If-Match; chế độ `filter` bị bỏ ở mọi action đang có.
- Endpoint `/me/table-layouts/{key}` KHÔNG làm: bố cục bảng lưu qua `PATCH /me/preferences {table_layouts}` sẵn có; server kiểm tra kích thước (32 KB), số bảng (50), id cột, độ rộng 40-2000.
- Inventory `:batchDelete` chỉ xoá tài nguyên đã lưu trữ và không có DELETE đơn lẻ (luật x-has-history); audit `resource.delete` giữ lịch sử.

## 2026-12-12: npm scope `@hieunyit`
Tài khoản GitHub và npm của người dùng đều tên `hieunyit`. Vì vậy các gói npm đổi từ `@hieuny/webkit-*` sang `@hieunyit/webkit-*`, để khớp với điều kiện của GitHub Packages (scope phải trùng tên owner). Go module giữ nguyên `github.com/hieunyit/webkit`.

## 2026-12-15: Audit — từ chối ở handler, forwarder, allowlist, sự kiện bảo mật (M1)
- **AUD-02, thao tác ghi bị handler từ chối.**
  - `apierr.Write` ghi problem vào một `Outcome` trong ctx. Router tạo `Outcome` cho mọi route không public dùng POST, PUT, PATCH hoặc DELETE.
  - Sau khi handler trả về, nếu mã lỗi là `permission_denied` hoặc `self_action_forbidden` (chặn tự leo thang, IAM-09) thì router ghi `authz.permission_denied`. Entry ghi qua `RecordOutcome`, trong transaction riêng nên còn lại dù tx nghiệp vụ rollback. Changes gồm `route`, `code`, `permission`; target lấy từ `{x_id}` cuối của path.
  - Không ghi trùng: router đã từ chối thì không gọi handler. Handler nào tự ghi outcome denied thì được đánh dấu qua `MarkDeniedAudited`. Đọc bị từ chối thì không ghi audit.
- **AUD-05, forwarder.**
  - Subscription outbox `audit.forward` nhận event `core.audit.recorded`. Đích: `stdout` hoặc `http(s)`.
  - Jobs có thêm `SetBatchHandler` (nội bộ, gắn qua type assertion trên `Deps.Events`, không đổi `module.Subscription`). Dispatcher nhận cả lô delivery của cùng subscription. Lô thành công hay thất bại cùng nhau; từng delivery vào dead-letter khi hết `audit.forward_max_attempts`.
  - Bên nhận dedupe theo `idempotency_key` (id của event audit). Mặc định không gửi PII.
  - Định dạng `webkit.audit.v1`: xem docs/guides/audit-forward.md.
- **AUD-04/SEC-11, allowlist.**
  - Thêm `module.AuditAction.Fields` / `WithFields` và `module.AuditEntry.Fields` (đè allowlist của action). Allowlist của action lõi gom ở `coreAuditFields` để dễ review, không rải ra AuditActions của từng component. `settings.update` chỉ ghi các khoá setting đã đăng ký.
  - `settings.test_email` không còn ghi địa chỉ nhận (dữ liệu cá nhân trực tiếp).
  - Denylist vẫn là lớp thứ hai.
  - Action chưa khai allowlist: giữ giá trị vô hướng và cặp before/after; bỏ object lồng tự do, cảnh báo một lần. Đây là thay đổi hành vi: object lồng của action chưa khai báo không còn vào audit.
  - Log: denylist áp thêm vào map được log thành một thuộc tính. Không áp allowlist cho log, vì log không có schema theo action.
- **SEC-27.**
  - Thêm `webkit_security_events_total{action}`, đếm lúc ghi audit trong transaction. Tx rollback hiếm khi xảy ra nên có thể đếm dư; chấp nhận dương tính giả thay vì bỏ sót.
  - `role_binding.created` có thêm `role_code`.
  - Audit mới: `dataio.export.download` (AUD-02 yêu cầu ghi mọi lần xuất dữ liệu) và `sso.id_token_invalid` (actor system, result failure, giới hạn 10 bản ghi mỗi phút cho mỗi provider trên mỗi pod).

## 2026-12-15: hidden_count cho danh sách lọc theo phạm vi (M4, gap #7)
- **Cơ chế chung.** `pagination.List` tách điều kiện phạm vi (`AndScope`, `AndScopeCond`) khỏi bộ lọc. `HiddenWhere()` = bộ lọc `AND NOT COALESCE(<phạm vi>, FALSE)`, chạy bằng chính `ListSource.Count`. Đếm hoàn toàn trong SQL; chỉ con số rời server.
- **Chỉ tính khi được yêu cầu.** Tham số `include_hidden_count=true` (thêm vào khoá dành riêng của `query.Schema`, nên không đổi filter checksum của page_token). Lý do: một câu `count(*)` trên toàn bộ tập lọc ở mỗi trang là đắt với bảng lớn. Ngoại lệ: không cần truy vấn khi người gọi thấy hết (trả 0). `GET /service-accounts` giữ hành vi cũ (luôn trả, cùng câu đếm total). `GET /users/{id}/effective-permissions` luôn trả, vì tập nhỏ (binding của một subject).
- **Không lộ con số cho người không có quyền.** `ScopeSet` rỗng (không có phạm vi nào) thì bỏ trường. Role-bindings vẫn trả 403 khi không có member:manage ở đâu cả.
- **Đã bật:** `GET /role-bindings` (member:manage theo phạm vi; binding toàn hệ thống và phạm vi khác bị đếm), `GET /users/{id}/effective-permissions` (nguồn quyền ở phạm vi người gọi không có member:manage, gồm cả qua nhóm và toàn hệ thống; lọc bằng `restricted/visible_ids` trong câu sqlc), `GET /resources` của inventory, `GET /service-accounts` (đã có từ trước).
- **Thay đổi hành vi:** effective-permissions trước đây trả mọi nguồn quyền cho người có user:manage; nay chỉ trả nguồn ở phạm vi người gọi có member:manage (toàn hệ thống thì thấy hết), phần còn lại thành `hidden_count`. Lỗi khi tra phạm vi member:manage nay trả lỗi (fail closed) thay vì bỏ qua.

## 2026-12-15: If-Match cho thao tác hàng loạt (M3, gap #4, A54): `items [{id, version}]`, bỏ chế độ filter
Spec 5.1 "Thay đổi đối tượng đã có PHẢI gửi If-Match" áp cho cả lô; quyết định J1 "lô không có If-Match" bị thay.

- **Hợp đồng.** Action sửa đối tượng đã có nhận `items: [{id, version}]` (1-200, schema `BatchItems`); `version` là trường version của đối tượng (cùng nguồn với ETag `"v<version>"` của endpoint đơn lẻ). Gửi `ids`, `filter`, hoặc một mục thiếu `version` là **428 `if_match_required` cho cả request**, ở cả hai chế độ (mặc định: mọi action đổi đối tượng đã có đều cần version). `version` < 1, id trùng, trường lạ trong mục là 422.
- **So sánh.** Trên dòng đã khoá (`Spec.Lock`, id sắp xếp, `FOR UPDATE`), sau kiểm quyền của đối tượng, trước `Apply`. Version không còn hiện hành là lỗi của mục đó với mã **`precondition_failed`** (ngữ nghĩa 412; tách khỏi `etag_mismatch` của request đơn để client phân biệt "một mục cũ" với "cả request cũ"): `all_or_nothing` → 422 `batch_failed`, cả lô rollback; `per_item` → chỉ mục đó lỗi. Với action tự kiểm quyền trong `Apply` (`Permission ""`: thu hồi role binding, huỷ job), so version ở đúng chỗ endpoint đơn lẻ so If-Match, tức sau kiểm quyền/khả kiến, để version cũ không tiết lộ đối tượng người gọi không được thấy (`batch.CheckVersion`; gói báo 500 nếu `Apply` quên gọi).
- **Theo action.** Cần items: `/users:batchDisable`, `:batchEnable`, `:batchResendInvitation`, `/role-bindings:batchDelete`, `/jobs:batchCancel`, `:batchRetry`, inventory `/resources:batchUpdate`, `:batchDelete`. `/groups/{id}/members:batchRemove` nhận `ids` + header **If-Match của nhóm** (428/412 cho cả request), giống `DELETE /groups/{id}/members/{user_id}`: thành viên không có version riêng. `/groups/{id}/members:batchAdd` chỉ tạo thành viên mới (như `POST /groups/{id}/members`, không If-Match) nên giữ `ids`, khai `x-batch-creates: true`.
- **Bỏ chế độ filter (luồng hai bước), không ngoại lệ spec.** Filter không mang version nên không thoả 5.1. Phương án "chỉ cho filter với chuyển trạng thái idempotent (vô hiệu hoá user đang hoạt động)" bị loại: vẫn là ngoại lệ của một chữ PHẢI, và ghi đè thay đổi xen giữa (đổi tên, gán quyền) mà người duyệt không nhìn thấy; inventory `:batchUpdate` (nhãn) thì không idempotent. Thay vào đó "chọn tất cả N" ở client tải các dòng khớp qua endpoint danh sách (kèm version, `collectPages`, tối đa `BULK_RESOLVE_MAX = 1000`, vượt thì báo thu hẹp bộ lọc) rồi gửi items theo lô 200. Gói `batch` vẫn giữ `Spec.Filter` cho action không cần version (chưa có action nào dùng); action có `Versions`/`Versioned` luôn từ chối filter bằng 428.
- **Danh sách mang version.** `Job` và inventory `Resource` thêm trường `version` (trước chỉ có ở ETag của GET đơn lẻ); `User`, `RoleBinding` đã có.
- **Client.** `runBulk` gửi `items` với version của dòng (`version` hoặc `etag`); dòng thiếu version báo `if_match_required` mà không gửi. Mục `precondition_failed` hiện "Dữ liệu đã bị thay đổi, hãy tải lại"; "Thử lại" tải lại các dòng (version mới) qua `loadAll`/`reloadRows` của `useBulkTable` rồi mới gửi.
- **Spectral.** `wk-if-match` bắt custom method mức collection mang `x-batch-mode` (hoặc body có `ids`/`filter`) trên tập đối tượng có version (GET đối tượng trả `version`, hoặc thao tác đơn lẻ trên đối tượng đòi If-Match): phải nhận `items` có `version` bắt buộc + 428, hoặc header If-Match + 412/428; `x-batch-creates: true` miễn cho action chỉ tạo mới.
- Phá vỡ: client cũ gửi `ids`/`filter` nhận 428. `batchTarget` (webkit-core) thay bằng `batchItems`; `useBulkTable({filter})` thay bằng `loadAll`.

Test: `TestM_4_*` (go/platform/batch, iam, jobs, examples/inventory), vitest `TestM_4_*` (webkit-core bulk, webkit-app j2), e2e giả `bulk-actions.spec.ts`, e2e thật `app.spec.ts` (xung đột version rồi thử lại).

## 2026-12-15: Kiểm request theo OpenAPI lúc chạy, zod sinh từ spec, changelog (M5, gap #8: PLT-01, PLT-07, A01, A69)
- **Vị trí trong chuỗi (PLT-01).** `go/internal/platform/reqvalidate` (nội bộ, không public: module không cần gọi). Áp theo từng route trong `webkit.collector`: sau kiểm quyền và các precondition chỉ đọc request (415 merge-patch, 428 If-Match), trước `WithMiddleware` và handler. Route không khớp vẫn rơi về 404/405 của router. Spec dùng là spec gộp lõi + module (`system.MergeModuleSpecs`, chính là spec của /api/docs), nạp một lần lúc `Build`.
- **Cấu hình `api.validate_requests`: `off` | `log` | `enforce`.** Mặc định `enforce` khi `app.deploy_env` khác `production` (dev, test, staging, và app dựng từ `config.Config{}` trong test Go), `log` khi production. Lý do chọn `log` cho production ở bản đầu: spec mới được đối chiếu với handler qua bộ test và e2e, chưa qua lưu lượng thật của client bên ngoài (client tự viết, bản cũ của SPA còn trong cache). `log` ghi WARN kèm danh sách pointer/code (không ghi giá trị) và tăng `webkit_request_validation_failures_total{operation,mode}`, không chặn. Khi metric này về 0 qua một chu kỳ phát hành thì đặt `enforce` (Helm `config.api.validate_requests`). Giá trị khác ba giá trị trên làm config không hợp lệ.
- **Phạm vi.** Kiểm body JSON, query, path. Không kiểm: header/cookie (If-Match/Idempotency-Key giữ 428/400 theo spec 5.x), multipart và body không phải JSON (chỉ kiểm tham số, body không bị đọc), SCIM (schema RFC 7643 riêng), route `Streaming`, body của `r.Batch` (gói `batch` trả `batch_too_large` kèm count/max và 428 khi thiếu version theo M3; kiểm schema chung sẽ biến chúng thành 422 `validation_failed`). Không kiểm `format` (uuid, email, date-time): kin-openapi chỉ kiểm format đã đăng ký toàn cục, mẫu UUID có sẵn của nó chỉ nhận v1-v5 trong khi id của webkit là UUIDv7; handler vẫn parse như trước.
- **Lỗi.** 422 `validation_failed` như handler: `errors[]` có `pointer` (body) hoặc `parameter`, `code` theo bảng sẵn có (`required`, `too_short`, `too_long`, `out_of_range`, `not_in_enum`, `unknown_field`, `read_only_field`, `invalid_format`), thông điệp tiếng Việt nêu giới hạn khi biết (vd. "Tối đa 120 ký tự"). Những lỗi handler đã có ngữ nghĩa riêng thì cho đi qua để handler trả: Content-Type sai (415), JSON hỏng (400), body > 1 MB (413), thiếu body. Thay đổi hành vi: vài thông điệp riêng của handler (vd. inventory "Loại tài nguyên không hợp lệ") nay là thông điệp chung của bước kiểm; pointer và code giữ nguyên.
- **Spec sai lệch phát hiện khi bật enforce cho toàn bộ test Go và e2e thật:** xem docs/internal/progress/M5.md (mục "Sửa lệch spec").
- **Kiểm response chỉ trong test** (`go/testkit/contract`), không đưa vào production: tốn bằng hoặc hơn bước kiểm request ở mỗi response, và lỗi response là lỗi của server, test bắt được.
- **Zod sinh từ spec.** Bộ chuyển đổi nhỏ trong repo (`web/scripts/openapi-zod.mjs`, chạy trong `gen:api`/`check:api`) thay vì openapi-zod-client (chỉ sinh zod v3, không còn bảo trì) hay orval (cây phụ thuộc lớn, zod theo operation, không có `strictObject`). Mỗi schema một export bọc `/* @__PURE__ */` để tree-shake; chỉ form import. `SettingsPatch` là record không kiểu nên form cài đặt hệ thống vẫn viết tay.
- **Changelog: `info.x-changelog` trong spec**, không sinh từ git log. Git log của api/*.yaml lẫn thay đổi không ảnh hưởng client (mô tả, ví dụ) và cần lịch sử git đầy đủ lúc build (CI checkout nông, binary build từ tarball thì không có). `x-changelog` nằm cạnh thay đổi trong cùng PR, Spectral `wk-changelog` kiểm (có, mới nhất trước, mục đầu = `info.version`), `MergeOpenAPI` hiển thị thành mục "Changelog" trong `info.description` của /api/docs, gồm changelog lõi và của từng module.

## 2026-12-16: Production vẫn `log`, nhưng luôn từ chối trường chỉ đọc và trường lạ (N3, gap #3: PLT-01, A69, A19)
- **Giữ mặc định `api.validate_requests=log` ở production** theo lý do của M5. Ngoại lệ: ở chế độ `log`, request có vi phạm `read_only_field` hoặc `unknown_field` vẫn bị trả 422 `validation_failed` (kèm toàn bộ vi phạm của request đó). Hai lỗi này nghĩa là client gửi trường không bao giờ được gửi: spec mục 9 "readonly là server tự điền, gửi lên bị từ chối" (dòng ~2217), và schema request đều `additionalProperties: false`. Chặn chúng không phụ thuộc việc spec còn sai lệch nhỏ về giới hạn (min/max, enum) với client thật. Các vi phạm khác vẫn chỉ ghi WARN và đếm. `off` vẫn tắt hẳn (công tắc khẩn cấp).
- **readOnly được kiểm thật.** Validator JSON Schema 2020-12 của kin-openapi (tài liệu 3.1) không kiểm `readOnly` ở request, nên `read_only_field` trước đây không bao giờ xuất hiện. `reqvalidate` nay tự duyệt body theo schema (properties, allOf, items, additionalProperties; không đi vào nhánh oneOf/anyOf).
- **Cảnh báo "cấu hình nới lỏng".** Khi chế độ hiệu lực khác `enforce`, `GET /settings` trả thêm `warnings[]` (`request_validation_not_enforced` hoặc `request_validation_off`, setting `api.validate_requests`). Trang Hệ thống hiện mọi `warnings`, và banner "cấu hình bảo mật đang nới" của /meta cũng bật. Không đổi spec: `Settings.warnings` vốn là danh sách mở (SET-03).
- Lộ trình đổi production sang `enforce` giữ như M5: theo dõi `webkit_request_validation_failures_total` qua một chu kỳ phát hành.

## 2026-12-16: ADR: spec là nguồn chân lý, handler không sinh từ spec (N3, gap #8: PLT-07, A01)
- **Bối cảnh.** Spec 10.1 viết "oapi-codegen (strict server) cho Go". Lõi có 167 operation viết tay với các bước dùng chung (guard quyền theo `module.Require`, If-Match, Idempotency-Key, audit trong tx, `pagination.ServeList`, `batch`), cộng module ngoài viết theo `module.Router`.
- **Quyết định.** Sinh kiểu server bằng oapi-codegen v2.9.0 (`models` + `chi-server` + `strict-server`) vào gói nội bộ `go/internal/coreserver` (`make gen-api`, CI `check-gen-api` báo khi cũ). **Không** nối handler qua `StrictServerInterface`. Spec vẫn là nguồn chân lý nhờ ba lớp kiểm:
  1. Kiểm request lúc chạy (`reqvalidate`, M5 và mục trên): body, query, path theo spec gộp lõi + module.
  2. Test hợp đồng route (`TestRBAC07_XPermissionMatchesRouter`): mọi operation của spec lõi và inventory có route cùng method, path, x-permission, và mọi route /api/v1 đều có trong spec (hai chiều). Mọi method của `StrictServerInterface` phải ứng với một operation của spec và một route đã đăng ký (trừ x-root-path/SCIM), và ngược lại.
  3. Kiểm response theo spec trong test (`go/testkit/contract`).
- **Vì sao không nối handler.** Strict server buộc mọi handler đổi chữ ký sang request/response object sinh ra. Như vậy phải viết lại 167 handler, và các bước chung (guard quyền theo route, scope từ body, `Batch`, streaming, CSV qua `Accept`, multipart) phải dời vào strict middleware. Module bên thứ ba không dùng được vì spec của module được gộp lúc chạy. Rủi ro hồi quy lớn hơn lợi ích, trong khi ba lớp kiểm trên đã bắt được sai lệch spec ↔ code. Gói sinh ra là nội bộ, không nằm trong public API.
- **Hệ quả.** Sửa spec mà quên route (hoặc ngược lại) thì TestRBAC07 fail. Sửa spec mà không chạy `make gen-api` thì CI fail.

## 2026-12-16: Deprecation/Sunset, ETag chung, fields/expand (N3, gap #7, #13)
- **Ngừng hỗ trợ (spec 11, 3.3, A43).** Operation `deprecated: true` phải khai `x-deprecated-at` và `x-sunset` (YYYY-MM-DD, sunset cách ít nhất 6 tháng; Spectral `wk-deprecated-sunset`). Có thể khai thêm `x-replaced-by` (operationId cùng tài liệu hoặc URI). Router đọc từ chỉ mục operation của `reqvalidate` (chỉ mục có ở mọi chế độ, kể cả `off`), rồi trả `Deprecation: @<unix>` (RFC 9745), `Sunset: <HTTP-date>` (RFC 8594), `Link: <...>; rel="successor-version"`. Mỗi lần gọi tăng `webkit_deprecated_calls_total{operation,client}`. `client` là `token:<id token API>` (tối đa 200 token khác nhau mỗi tiến trình, sau đó là `token:other`), hoặc loại actor (`user`, `service_account`), hoặc `anonymous`. Không dùng user id vì không giới hạn được số series và là dữ liệu cá nhân. Mốc 6 tháng lấy theo spec 11 ("v1 chạy song song ít nhất 6 tháng"), chặt hơn mốc 3 tháng cho API Go/npm (spec dòng 1163).
- **ETag/304 chung (A34/A62).** `httpx.ConditionalGET` bọc mọi route GET không streaming. Response 200 JSON được đệm (tối đa 4 MiB) và nhận ETag: giữ ETag phiên bản `"vN"` nếu handler đã đặt, nếu không thì ETag yếu `W/"<sha256 128 bit>"` của body. If-None-Match khớp (so sánh yếu, `*`) thì trả 304. Không áp cho response lỗi, không phải JSON (CSV, file), `Cache-Control: no-store` (bí mật, phiên), hay handler gọi Flush. Hash là SHA-256, giống nhau giữa các pod. Chi phí là một lần hash body đã encode. Handler vẫn trả đủ body (không tiết kiệm truy vấn DB), chỉ tiết kiệm băng thông và công render phía client.
- **fields/expand (A50).** Theo opt-in của từng tài nguyên: `ListSource.Fields` và `pagination.ServeOne(..., One{Fields, Expand})`. Allowlist gồm tên trường JSON, đường dẫn có chấm, và `tên.*`. Trường ngoài allowlist trả 400 `invalid_request` (parameter `fields`), expand lạ cũng trả 400. `id` luôn có, trường được expand được giữ lại. Không khai allowlist thì giữ hành vi cũ (bỏ qua `fields`). Inventory dùng cho list và get. Lõi: `GET /users` dùng `pagination.ProjectItems` (envelope tự dựng) với allowlist theo schema User.
- **API messages are English-only; clients localize by code (A26/A35, quyết định của người dùng).** Mọi text trong problem+json (title, detail, `errors[].message`) là tiếng Anh, không phụ thuộc Accept-Language. Frontend dịch theo `code` và `pointer`. `reqvalidate` và các thông điệp mới của `pagination` (fields/expand) đã theo luật này. Các chuỗi `detail` tiếng Việt còn lại trong lõi sẽ được đổi ở đợt sau. Từ nay không thêm chuỗi API tiếng Việt mới.

## 2026-12-16: `migrate.on_start` mặc định false, token lâu không dùng, purge dữ liệu nhập khi hết hạn (N2, gap #5, #6, #12, #14)
- **OPS-03:** binary không tự migrate khi khởi động nữa (`migrate.on_start` mặc định `false`, khớp Helm, nơi Job migrate chạy với role DDL riêng). `webkit.yaml` dev của repo đặt `migrate.on_start: true`; dự án khác bật bằng `WEBKIT_MIGRATE_ON_START=true` hoặc chạy lệnh `migrate`. Đây là thay đổi hành vi, ghi trong CHANGELOG.
- **IAM-11:** `policies.unused_token_days` (mặc định 90, theo N của IAM-11; 0 = tắt) là khoá cấu hình (webkit.yaml/Helm), không phải setting runtime. `GET /unused-api-tokens` (user:manage) liệt kê token cá nhân và token service account còn hiệu lực có `COALESCE(last_used_at, created_at)` cũ hơn N ngày. Job `iam.unused_tokens` (02:30 hằng ngày) báo chủ token (chủ service account) và super admin, mỗi token một lần cho mỗi giai đoạn không dùng (`api_tokens.unused_notified_at`). Danh sách hiện ở tab "Token lâu không dùng" của trang Hệ thống khi có user:manage.
- **CSV-01 / 7.4:** dòng dữ liệu nhập (`import_rows`) bị xoá ngay khi `expires_at` qua (trừ import đang `committing`), job retention chạy 5 phút một lần. Bản ghi export đã hết hạn vẫn giữ metadata thêm 24 giờ (file đã xoá lúc hết hạn).
- **OPS-02:** access log có `user_id`, `subject_type`, `module` nhờ holder trong ctx (`middleware.LogFields`) mà auth/SCIM và router điền.
- **OPS-08:** histogram độ trễ thêm bucket `0.3` (ngân sách p95 của spec 9.2) để dashboard tính SLO độ trễ; dashboard có hàng "SLO và ngân sách lỗi" với biến `slo_availability`, `slo_latency_target`, `slo_latency_le`.

## 2026-12-16: Audit từ chối trong lô, gán super admin gián tiếp, đếm đọc hàng loạt chung, allowlist log (N1, gap #1, #2, #4, #11)
- **Từ chối theo từng mục của lô (AUD-02, gap #1).** `go/platform/batch` gom các mục bị từ chối với mã `permission_denied` hoặc `self_action_forbidden`, gồm cả khi lỗi do `checkPerms` của gói hay do `Apply` trả về. Sau khi tx lô kết thúc (commit hoặc rollback của all_or_nothing), gói ghi cho mỗi mục một `authz.permission_denied` (kết quả `denied`) bằng `RecordOutcome`. Mỗi entry nằm trong tx riêng, có `batch_id` của lô, target là đối tượng, scope của đối tượng và `{permission, route, code}` giống entry của router. `target_type` lấy từ `Spec.TargetType` (mới, tuỳ chọn), mặc định suy từ route (`/role-bindings:batchDelete` → `role_binding`).
  - Không ghi trùng: lô trả 422 `batch_failed` hoặc 200, không bao giờ 403, nên `serveAudited` của router không ghi lại. Từ chối ở router (thiếu quyền toàn hệ thống) xảy ra trước handler và chỉ router ghi. Mục nào mà `Apply` đã tự `RecordOutcome(denied)` (đánh dấu qua `apierr.Outcome` riêng của mục) thì gói bỏ qua.
  - Ghi bằng ctx của request cộng `batch_id`, không dùng ctx của lô: ctx của lô hoãn mọi lần ghi audit vào tx lô đã đóng.
  - Mục lỗi vì lý do khác (not_found, precondition_failed...) không được audit.
- **Gán super admin gián tiếp (SEC-27, gap #2).** Rule chung trong `securityEventLabel`: entry thành công có `changes.grants_super_admin == true` (kiểu bool) thì đếm `rbac.super_admin_granted`. Khoá này được thêm vào allowlist của `group.member_added` (cùng `source`), `user.invited` và `auth.admin_created`. Các nơi đặt khoá:
  - `addGroupMemberIn` (POST /groups/{id}/members, `:batchAdd`): đặt khi nhóm có binding `super_admin` còn hiệu lực (sqlc `GroupsGrantSuperAdmin`, một câu `EXISTS`). Hiện admin API vẫn từ chối thêm thành viên vào nhóm như vậy (SECREV H3, `checkGroupGrantable`), nên đây là lớp phòng thủ thêm. Nếu chặn đó bị nới hoặc có lối mới thì vẫn được đếm.
  - Lời mời (`POST /users`, `:batchInvite`): đặt khi lời mời gán thẳng `super_admin`. Trước đây lối này không ghi `role_binding.created` nên không được đếm. Cũng đặt khi `group_ids` có nhóm super admin, dù lối này hiện cũng bị chặn.
  - Đồng bộ nhóm IdP (`syncGroups`): mỗi membership MỚI (insert thật sự, `:execrows`) giờ ghi `group.member_added` với `source: idp`, kèm cờ khi nhóm có binding super admin. Trường hợp này xảy ra được: `createMapping` từ chối nhóm super admin, nhưng RBAC không cấm bind super_admin cho nhóm đã được ánh xạ. Đăng nhập không đổi membership thì không ghi gì.
  - SCIM: `addMembers` đã trả 403 cho nhóm có vai trò `super_admin` (EXT H1), nên không có lối gán. Không thêm cờ vào `scim.group_updated`.
  - CLI `create-admin`: `auth.admin_created` có `grants_super_admin: true`. Tiến trình CLI không phục vụ /metrics, nên lần tăng counter của nó không bao giờ được scrape. Bằng chứng là dòng audit, được forwarder chuyển đi như mọi entry khác. Chấp nhận, không dựng push-gateway.
- **Đếm 20.000 bản ghi/giờ dùng chung giữa các pod (A65, gap #4).** Thêm `ratelimit.Counter` (`Add(ctx, scope, key, n, window) total`). `PGLimiter.Add` là một upsert nguyên tử vào `core.rate_limits`, cộng `n`, và mở cửa sổ mới khi cửa sổ cũ đã hết. `MemoryLimiter.Add` đếm theo pod. `BulkReadAlertCounter` (scope `bulk_read`, key `<subject_type>:<id>`, cửa sổ 1 giờ) báo đúng một lần cho mỗi actor mỗi cửa sổ trên toàn cụm, tại lần cộng đẩy tổng vượt ngưỡng. Không cần cờ `alerted`.
  - `serve.go` dùng chính route limiter: `postgres` khi `rate_limit_store=postgres` (mặc định ở production), memory ở chỗ khác. Không cần migration.
  - Fail-open: lỗi DB thì `lazyPGLimiter.Add` đếm vào bộ nhớ của pod, như `Allow`.
  - Đánh đổi: mỗi GET danh sách trả về ≥ 1 dòng tốn thêm một upsert PG, chạy đồng bộ ở cuối handler.
- **Allowlist khoá log (SEC-11, gap #11; thay cho dòng "Không áp allowlist cho log" của M1).** `wklog.NewWithOptions(w, Options{Level, Allowlist, ExtraKeys})` cài `slog.HandlerOptions.ReplaceAttr`. Ở production (`app.deploy_env=production`), thuộc tính có khoá ngoài `DefaultAllowedKeys()` và `observability.log_allowlist_extra` (YAML list hoặc env `WEBKIT_OBSERVABILITY_LOG_ALLOWLIST_EXTRA`, phân tách bằng dấu phẩy) bị **che**, không bị bỏ.
  - Khoá giữ nguyên, giá trị đổi thành `"[FILTERED]"`, để người vận hành thấy ngay khoá nào cần thêm.
  - Khoá trong `slog.Group` và thuộc tính của `With` được kiểm từng cái. `time`/`level`/`msg` luôn qua.
  - Nội dung của map được log dưới một khoá đã cho phép thì không kiểm allowlist, chỉ áp denylist.
  - Denylist (`[REDACTED]`) vẫn là lớp 2, áp cả với khoá đã cho phép.
  - Ngoài production không lọc, để log dev đầy đủ.
  - Danh sách mặc định gồm mọi khoá literal mà framework, inventory và cmd đang log. `TestN_11_SourceLogKeysAllowlisted` quét AST mã nguồn (gọi Info/Warn/Error/Debug/With/Log trên receiver có "log", `slog.String/Int/...`, slice `[]any{"k", v}`, `append(attrs, "k", v)`) và fail khi có khoá log mới chưa nằm trong danh sách.
  - Helm chưa render `observability.*` vào configmap, nên trên Helm đặt bằng env qua `extraEnv`.

## 2026-12-12: Viết lại lịch sử git để xoá dữ liệu test nhạy cảm
Các đường dẫn `.orch/h3/` (trong đó có `hashpw` và `tokens.env` chứa token test), `.orch/contract/` và `web/test-results/` đã được xoá khỏi mọi commit bằng `git filter-branch`. Repo chưa có remote, nên không cần force-push. Nội dung tree ở HEAD không đổi.

Bảng đổi hash, dùng cho các tài liệu còn ghi hash cũ (COMPLIANCE v3–v5, progress):

| Hash cũ | Hash mới |
|---|---|
| 042bd33 | 94ba38f |
| afc5eeb | bea38c9 |
| f342ff9 | 7ea158f |
| 1e2428f | bf40522 |
| 2657719 | ce4939c |
| 86c6ccd | 6e02e0e |
| f9e254c | 1fe1201 |
| 68a5e58 | aa567e2 |
| 5310d86 | d600c7c |
| b397392 | d768b35 |

## 2026-12-16 (N6): EXTERNAL-4 mục 1–4, 7a
- **Super admin là đích bảo vệ ở mọi trạng thái.** Phía đích của `checkSuperAdminTarget` đọc `IsSuperAdminAnyStatus` (cờ `is_super_admin`, binding user super_admin còn hạn, hoặc thành viên còn hạn của nhóm giữ super_admin). Phía người gọi vẫn là "super admin đang active" (cờ hoặc binding trực tiếp), quy tắc super admin active cuối cùng giữ nguyên. Guard áp thêm cho :unlock, :revokeInvitation, :resendInvitation (cả :batchResendInvitation) và gỡ thành viên khỏi nhóm giữ super_admin. :enable không cần: :disable đã xoá cờ và binding.
- **grantCap theo scope và cho quyền cấp gián tiếp.** Binding toàn hệ thống chỉ tính grant toàn hệ thống của người cấp. Lời mời (role_bindings và group_ids, cả hai luôn vĩnh viễn) và thành viên nhóm (POST, :batchAdd, PATCH có expires_at) bị chặn 422 `out_of_range` khi vượt hạn quyền của người cấp với từng binding của nhóm, tại scope của binding. Lời mời không tự rút hạn thành viên về hạn của người cấp mà từ chối, vì spec không có expires_at cho thành viên trong lời mời.
- **groups.source** (manual | idp | scim) chỉ đọc. Spec không cấm admin sửa hoặc xoá nhóm do SCIM tạo (idp_managed chỉ nói về thành viên nguồn idp/scim và tên, email của user SCIM), nên chưa chặn.
- **confirmLink và throttle acct_ip.** Mật khẩu sai ở confirmLink được ghi vào throttle (email, IP) như Login, mật khẩu đúng thì xoá. Nhưng confirmLink không bị throttle này chặn, để giữ luật "5 lần sai thì huỷ phiên" (SSO-05) và MFAGate theo user. Liên kết thành công luôn xoá throttle MFA theo user, kể cả khi user chưa có MFA.
- **Không lộ binding nào tồn tại.** PATCH/DELETE /role-bindings/{id}, :batchDelete và /service-accounts/{id} trả 403 cho id không tồn tại, trừ khi người gọi có member:manage toàn hệ thống.

## 2026-12-17 (O1): EXTERNAL-5 phần 1, các quy tắc nhất quán của API
- **Thông điệp API chỉ tiếng Anh.** `title`, `detail`, `errors[].message` luôn tiếng Anh và không đổi theo Accept-Language. Catalog mã lỗi chỉ còn title tiếng Anh. `RegisterI18n` vẫn nhận title vi để không vỡ API Go, nhưng không render nữa. UI dịch theo `code` cùng pointer/parameter (danh sách mã: docs/internal/review-ext/O1-codes.md). Không đưa `err.Error()` vào detail/message gửi client: gắn `.WithCause(err)` và/hoặc log.
- **Một mã cho phiên bản cũ: `etag_mismatch`.** Dùng cho 412 của endpoint đơn lẻ và mã từng mục của thao tác hàng loạt. `batch.CodePreconditionFailed` giữ lại làm alias Go (deprecated, giá trị `etag_mismatch`). API không trả `precondition_failed` nữa.
- **`required_permission` luôn là permission.** Thao tác đòi vai trò (chỉ super admin mới đụng được super admin) trả 403 permission_denied kèm `required_role: "super_admin"`, tạo bằng `apierr.RoleRequired`.
- **Vị trí lỗi:**
  - Lỗi body dùng `pointer` theo RFC 6901. Gốc body là `""`, và FieldError luôn render `pointer` khi không có `parameter`.
  - Lỗi query/path dùng `parameter`.
  - Chính sách mật khẩu báo tại trường của endpoint gọi: `/new_password` cho đổi mật khẩu và reset, `/password` cho chấp nhận lời mời.
- **merge-patch chỉ cho PATCH.**
  - Mọi PATCH lõi gắn `module.MergePatch()`, nên `application/json` trả 415 (trừ SCIM, dùng `application/scim+json`).
  - `httpx.DecodeMergePatch` với method khác PATCH là `Decode`, nên POST/PUT không nhận `application/merge-patch+json`.
  - PATCH của module không gắn MergePatch vẫn nhận cả hai, để tương thích ngược.
- **ETag trên mọi phản hồi trả đối tượng có version,** gồm custom method (`:lock`, `:enable`...), service account `:enable/:disable`, POST /sso-group-mappings, GET/PUT /privacy-notice. Đối tượng không có version (thành viên nhóm, mapping sau khi tạo...) thì không có ETag.
- **If-Match:** spec khai 412/428 ở đâu thì handler kiểm ở đó.
  - Đã thêm cho POST /users/{id}:sendPasswordReset và PUT /privacy-notice.
  - Với PUT /privacy-notice, If-Match là version của thông báo hiện hành và được so dưới advisory lock. Lần phát hành đầu tiên (chưa có thông báo) không cần If-Match.
- **Idempotency:** dấu vân tay gồm method, path và query thô (khi có query), cùng caller và body.
- **ID sai định dạng trên path → 404 not_found** ở mọi handler và ở reqvalidate, ở mọi chế độ. Lý do: spec.md không quy định, và một id không parse được cũng không trỏ tới đối tượng nào, giống id không tồn tại.
- **Vị trí `dry_run`.**
  - Custom method (POST `:verb`, ví dụ `:archive`) nhận `dry_run: true` trong body, theo spec 1.4.
  - PATCH nhận `?dry_run=true` trên query, vì body PATCH là merge patch của chính đối tượng nên không được chứa trường điều khiển (PATCH /roles).
- **CSV trực tiếp vượt 5.000 dòng trả 413 payload_too_large.** Quyền phụ của biến thể CSV khai bằng `x-csv-permission` (GET /audit-events: `audit:export`) và phải có trong catalog `x-permissions`. Spectral kiểm điều này.
- **Body của thao tác hàng loạt** đi qua decoder chung (`httpx.DecodeBatch`): 415, 413, giới hạn độ sâu, lỗi cú pháp 400. Không áp giới hạn 200 phần tử mỗi mảng ở bước decode, để số id/items vượt mức vẫn là 422 `batch_too_large` của action.
- **`:batchInvite` giữ 201 `{items}`.** Đây là thao tác tạo mới (x-batch-creates), không tác động lên đối tượng có sẵn theo id. Lỗi là 422 validation_failed với pointer `/items/<i>/...` như POST /users, và client cần các User vừa tạo (id, version). BatchResult (200, kết quả theo id có sẵn) không mô tả được việc này.
- **PATCH /role-bindings/{id}:** `expires_at` có ba trạng thái: không gửi là giữ nguyên, `null` là bỏ hạn, thời điểm là đặt hạn mới. `{}` trả binding hiện tại (vẫn kiểm quyền và If-Match).
- **GET /me/permissions:** `scope=<module>.<type>:<id>` như mọi endpoint, dạng cũ `module:type:id` vẫn nhận. Scope trả về là ScopeRef `{module, type, id, name, path?}`, trong đó `name` là `""` khi module không đặt tên.
- **POST /users/{id}:disable không có `dry_run`** (B1; N5 đã gỡ khỏi spec, O1 giữ nguyên). spec.md 1.4 chỉ bắt buộc `dry_run` cho thao tác có hậu quả rộng như `:move`, `:archive`. `:disable` tác động lên một người dùng: hậu quả (binding, nhóm, quyền sở hữu bị gỡ) xem trước được qua GET /users/{id}/effective-permissions. Handler từ chối trường lạ (422 unknown_field), nên spec và handler khớp nhau. Nếu sau này cần thì thêm `dry_run` vào body theo quy tắc vị trí ở trên.

## 2026-12-20 (P2): Cách ly plugin ở tầng Postgres
- **Role plugin sở hữu các object trong schema `<id>`, không sở hữu chính schema.** Thiết kế 1.9.2 ghi "role chỉ sở hữu schema `<id>`". P2 chọn mức chặt hơn:
  - Mọi bảng, view, sequence, hàm, type trong schema (trừ `goose_db_version`) được giao cho `webkit_plugin_<id>` mỗi lần migrate. Nhờ vậy view hoặc hàm SECURITY DEFINER do migration plugin tạo (chạy bằng role migrate) chạy với quyền của plugin, không với quyền migrate.
  - Schema vẫn thuộc role migrate, role plugin chỉ có USAGE, không có CREATE. Pod plugin không có DDL tạo object (SEC-14) và không xoá được bảng version của goose.
- **Hash chain audit tính trong Go, trong transaction của plugin.** Khoá HMAC (`WEBKIT_KEYS_AUDIT_HMAC`) không bao giờ vào DB, nên `audit_append` không tự tính hash được. `audit.Service.InTxPlugin` khoá head bằng `core_api.audit_chain_head()`, tính HMAC rồi gọi `core_api.audit_append`. Hàm này kiểm lại tên, allowlist trường (AUD-04 bằng SQL), module, scope, thời điểm, tính liên tục của chuỗi, và từ chối dòng không vào chuỗi khi chuỗi đang dùng. Hash giả thì VerifyChain phát hiện. Rủi ro còn lại (actor do code trong tiến trình khẳng định; plugin dùng SQL thô có thể bỏ forward cho dòng của chính nó) ghi ở docs/guides/plugin-isolation.md.
- **Mật khẩu dev dẫn xuất từ id plugin, không từ mật khẩu DB chính.** Lệnh migrate thay `db.url` bằng `db.migrate_url`, nên hai tiến trình không có chung mật khẩu chính để dẫn xuất. Chỉ áp dụng khi `app.deploy_env` ∈ {dev, development, local, test, ci}. Production (kể cả deploy_env rỗng) bắt buộc có `WEBKIT_PLUGIN_<ID>_DB_PASSWORD`.
- **Anonymize của plugin chạy bằng job trên pool của plugin.** `AnonymizeProvider.AnonymizeUser` của plugin không thể chạy trong transaction lõi, vì bảng của plugin thuộc role plugin. Anonymize lõi xếp job `privacy.anonymize_plugin` (Obligation, thuộc lõi nên không bị gate) vào cùng transaction. Job retry tới khi pool plugin sẵn sàng. Đánh đổi: phần của plugin được xoá sau commit (vài giây) thay vì trong cùng transaction.
- **Notify của plugin đi qua job lõi.** `core_api.notify_send` kiểm năng lực, tiền tố `<id>.`, người nhận là user active, link tương đối, rate limit, rồi xếp job `notify.plugin_send`. Đường notify lõi (prefs, inbox, email, link base_url theo SEC-26) xử lý tiếp. Không chép lại logic prefs/email sang SQL. Inbox xuất hiện sau khi job chạy, không ngay lúc commit.
- **Fan-out event của plugin dùng bảng `core.event_subscriptions`**, đồng bộ từ registry của jobs lúc khởi động. Plugin không tự chọn được subscription nhận event. Khi rolling upgrade, pod khởi động sau cùng ghi đè; nếu delivery tới subscription mà một pod không biết thì delivery lỗi và retry.

## 2026-12-20 (P5): inventory thành plugin, cách ly batch, bộ test chống khai thác, provisioning production
- **Inventory bỏ FK `owner_user_id → core.users`.** Plugin không được tham chiếu schema lõi (luật `check` sql, role plugin
  không có quyền trên `core`). Người phụ trách kiểm bằng `Deps.Users` (`core_api.users_public`), giữ nguyên 422
  `not_found_reference`. Migration gốc `202612110001` được sửa để bản cài mới không tạo FK; bản cài cũ gỡ FK bằng
  `202612201201` (plugin migration). Sửa migration đã chạy là ngoại lệ có chủ đích: nội dung mới tương đương với bản cũ
  cộng migration gỡ.
- **View mới `core_api.users_contact(id, name, email, status)`** thay vì nới `users_public`. `owner_user` của inventory
  là `UserRef` có `email` bắt buộc trong hợp đồng HTTP; giữ hợp đồng nguyên vẹn thì cần email, nhưng mặc định plugin
  không đọc email. Đây là năng lực riêng, khai trong `core_read`, hiện trên trang Plugin như loại nhạy cảm.
- **Chuyển người phụ trách (IAM-04) và import CSV của plugin chạy trên pool plugin**, không trong transaction lõi.
  Bảng plugin thuộc role plugin, và `core_api.audit_append` chỉ nhận lời gọi từ role plugin, nên đường cũ hỏng ngay
  khi app chạy bằng role không phải superuser. Ownership: job nghĩa vụ `iam.transfer_plugin_ownership` (outbox trong
  transaction `:disable`, thử lại tới khi xong, giống `privacy.anonymize_plugin`); audit `user.ownership_transferred`
  ghi số đếm lúc xếp hàng. Import: commit các dòng (kèm audit) trên pool plugin trước, rồi mới ghi trạng thái và audit
  tổng ở lõi; hai transaction không lồng nhau vì cùng khoá đầu chuỗi audit. Không nguyên tử giữa hai pool, ghi rõ ở
  plugins.md (rủi ro còn lại 5).
- **Plugin trùng tên với lõi bị `failed`, không chặn khởi động.** Trước đây quyền/route/job trùng làm `Build` lỗi, tức
  một plugin có thể đánh sập server. Plugin trùng tên bị loại khỏi registry, được ghi `violations` có "already
  registered by …", lõi giữ nguyên quyền và route của mình.
- **Batch subscription của plugin**: plugin gọi `SetBatchHandler` qua `Deps.Events` của chính nó (bọc kiểm tên:
  chỉ subscription của plugin), dispatcher bọc handler bằng `WrapBatch` (recover, `job_workers`, breaker) lúc dispatch,
  nên thứ tự Init/SetPluginGate không quan trọng.
- **Idempotency không lưu 401/403/429.** Real e2e P5 phát hiện: client gửi lại `:disable` với cùng
  `Idempotency-Key` sau khi xác thực lại, middleware phát lại 403 `reauth_required` đã lưu. Đây là quyết định về người
  gọi tại thời điểm đó, không phải kết quả thao tác, nên không lưu (như 5xx).
- **Provisioning với role migrate không phải superuser** (CREATEROLE + chủ DB): không đặt lại
  `SUPERUSER/REPLICATION/BYPASSRLS/CREATEDB` khi ALTER role có sẵn (PG từ chối); cấp tạm `CREATE` trên schema `<id>`
  cho role plugin trong transaction để `ALTER … OWNER TO` chạy được, thu hồi trước commit; role plugin tạo bởi role khác
  cần `GRANT … WITH ADMIN OPTION` một lần (PG16), Job báo đúng lệnh.
- **Fixture trong `plugins/_evil`, `plugins/_e2edep`** (dấu `_`): `sync`, `go build ./...`, golangci đều bỏ qua; chỉ
  `*_test.go` (evil) hoặc file có build tag `e2e` (`cmd/server/extra_e2e.go`, e2edep) import. `check` trên bản sao
  `plugins/evil` chứng minh analyzer/ESLint/SQL bắt đúng mã xấu.
- **Review ngoài EXTERNAL-6 (P0) đã xử lý trong P5:**
  - Dockerfile copy `plugins/` vào cả web-builder (workspace frontend, tạo lại symlink `plugins/node_modules`) lẫn
    go-builder; go-builder không còn copy `web/`.
  - Search: mỗi provider có recover; panic của plugin được đếm (`panics_total{kind="search"}`) và tính vào cầu dao
    qua `plugingate.PanicReporter`.
  - ESLint plugin: `noInlineConfig: true`.
  - Gate: `Runner` của plugin chỉ chạy khi plugin active (dừng khi bị gate, chạy lại khi bật); `Active`/`EnabledIDs`
    xét `requires` bắc cầu như `WrapHTTP`; `:commit` và job validate/commit/export kiểm `KindGate` (job đánh dấu
    failed); `notify.plugin_send` bỏ thông báo của plugin bị gate; `/settings` của lõi không đọc/ghi setting của plugin
    và từ chối setting bí mật (`secret_env_only`); `Services.Lookup` trả `ErrServiceNotFound` cho service của plugin
    không active; plugin không critical có getter service lỗi/panic chỉ bị `failed`; `/users/{id}/ownerships` bỏ qua
    provider plugin lỗi thay vì 500.
  - **Không làm: bỏ `Init` cho plugin disabled/tripped/pending_approval.** Nghĩa vụ dữ liệu (DSAR, ẩn danh, chuyển
    người phụ trách, retention) chạy cả khi plugin tắt và cần Deps đã `Init`. Bật lại plugin không khởi động lại
    process, nên `Init` lười sẽ phải chạy giữa lúc đang phục vụ. `Init` chỉ gắn Deps, không phục vụ traffic; plugin
    `failed` vẫn không được `Init` (như P1).
  - Bundle: `plugins_gen.ts` liệt kê plugin dạng chunk lười, app gọi `loadPlugins` (webkit-core) trước `createApp`.
    Bundle tải đầu 151,86 → 150,43 KB.
- **Web demo**: bản `web/apps/demo/src/modules/inventory` (bản đã typecheck) thành `plugins/inventory/frontend`;
  bản `examples/inventory/web` bị xoá (trùng). Trang `/showcase` chỉ của demo nên tách thành module `showcase`.

## 2026-12-20 (P3): CLI `webkit-plugin`, phân tích tĩnh, chuỗi cung ứng
- **Analyzer Go là module riêng** (`tools/webkit-plugin/analyzer`, cần `golang.org/x/tools v0.54.0`). Lý do: không thêm dependency vào `go.mod` gốc, vốn là thứ dự án import. Hệ quả: `go test ./...` ở gốc không chạy test analyzer; `make plugin-test` và job CI `plugins` chạy riêng.
- **"Cấm pgx trực tiếp" nghĩa là cấm mở kết nối**, không cấm dùng kiểu. Analyzer cấm `pgx.Connect*`, `pgx.ParseConfig`, `pgxpool.New*`/`ParseConfig`, `pgconn.Connect*`, `pgx/v5/stdlib`, pgx v4. Kiểu (`pgx.Rows`, `pgtype`, `*pgxpool.Pool` nhận từ `Deps.DB`) vẫn dùng được, vì code sqlc cần chúng. Lớp chặn chính vẫn là role Postgres riêng (P2).
- **Cấm cả đọc file ngoài thư mục tạm** (`os.Open/ReadFile/ReadDir/DirFS`), không chỉ ghi, vì đọc `/proc/self/environ` hoặc Secret mount tương đương `os.Getenv`. File tĩnh dùng `go:embed`. "Trong thư mục tạm" là heuristic tĩnh (`os.TempDir`, `MkdirTemp`/`CreateTemp` với dir `""`, biến gán từ đó, `filepath.Join(temp, …)` không có `..` dạng literal), nên có thể báo nhầm. Không có cơ chế bỏ qua; muốn nới thì sửa analyzer, và CODEOWNERS sẽ duyệt.
- **Khác biệt năng lực cần CODEOWNERS duyệt qua file `plugins.capabilities.json`.** `sync` sinh file này, chứa năng lực đã sắp xếp của mọi plugin, và `.github/CODEOWNERS` sở hữu nó. GitHub chỉ gán reviewer theo đường dẫn, nên mọi thay đổi năng lực, hoặc thêm plugin, đều buộc file này đổi và cần code owner duyệt. `check --base` in bảng khác biệt vào step summary. `plugins.lock` không thuộc CODEOWNERS, vì hash cây của plugin local đổi ở mọi lần sửa code.
- **`plugins.lock` ghi cả plugin local** (`source: local`, `tree_sha256`; `sync` cập nhật). Plugin lấy bằng `add` có hash cố định: sửa tại chỗ thì `sync`/`check` báo lỗi. Thiết kế 1.4 có nhắc `plugins/<id>/.origin`; P3 không tạo file này, vì `plugins.lock` (theo 1.9.6) đã chứa nguồn, ref và commit.
- **`plugins/node_modules` là symlink tới `../web/node_modules`, được commit.** Vite và tsc resolve import trần của plugin (react, `@hieunyit/webkit-*`) theo đường dẫn thật `plugins/<id>/frontend`, nằm ngoài `web/`. Không có link thì build hỏng (đã thử). Pattern `./...` của Go không đi theo symlink. Hash cây plugin không tính file này.
- **Plugin frontend tên `@webkit-plugin/<id>`**, không dùng `@hieunyit/webkit-plugin-<id>`. Luật boundaries cho phép `@hieunyit/webkit-*`; nếu dùng tên thứ hai thì plugin có thể import plugin khác qua lỗ này.
- **`plugins_gen.ts` được import bằng tay một lần** trong entry của app (`createApp({ modules, plugins })`, do P4 nối). `sync` chỉ cảnh báo khi entry chưa import, không sửa `main.tsx`. `knip.json` thêm `src/plugins_gen.ts` làm entry để file không bị coi là thừa trước khi P4 nối.

## 2026-12-20 (P1): Registry plugin, gate, cách ly lỗi, API /plugins
- **Lần cài đầu tiên coi như đã duyệt năng lực.** Khi plugin lần đầu được thêm vào `core.plugins`, lõi ghi `approved_capabilities_hash` bằng hash hiện tại và đặt `enabled = default_enabled`.
  - Lý do: deploy đã qua CI, và CODEOWNERS đã duyệt `plugins.capabilities.json` (P3).
  - Từ lần sau, chỉ cần hash đổi là plugin chuyển `pending_approval`. Plugin không tự bật lại; super admin phải gọi `:approveCapabilities` (bước này giữ nguyên `enabled`).
- **`failed` được tính lại ở từng pod mỗi lần khởi động.** Trạng thái `failed` trong DB chỉ để hiển thị. Gate dựa vào kết quả kiểm của chính pod, nên một pod lỗi DB tạm thời không tắt plugin trên cả cụm. Ngược lại, `tripped` và `pending_approval` áp cho cả cụm và được đồng bộ qua NOTIFY.
- **Plugin `failed` không được gọi `Init`.** Route, job và event của plugin bị chặn. Job nghĩa vụ (`JobHandler.Obligation`, như retention) vẫn chạy khi plugin `disabled`, `tripped` hoặc `pending_approval`. Riêng plugin `failed` do `init_failed` hoặc `deps_failed` thì job nghĩa vụ cũng không chạy, vì handler không có Deps.
- **Gate route nằm ngoài cùng, trước bước kiểm quyền.** Plugin tắt trả 404 `plugin_disabled` kể cả với request chưa đăng nhập. Hệ quả là lộ tên plugin đang tắt, chấp nhận được vì tên plugin vốn đã có trong spec công khai.
- **Rate limit của plugin là token bucket trong RAM, tính theo pod**, không đồng bộ giữa các pod như `ratelimit.PGLimiter`. Mục tiêu là chặn quá tải cục bộ; trần toàn cụm xấp xỉ bằng `rate_limit × số pod`.
- **Cài đặt plugin lưu theo từng khoá SettingDef** (`<id>.<field>` trong `core.system_settings`), không gộp vào một dòng `plugins.<id>` như mục 1.3.
  - Lý do: dùng lại nguyên `Settings.Get`, cache, ETag phiên bản chung và validate JSON Schema.
  - Trường bí mật (`x-secret`, `writeOnly`, `format: password`) không trả ra qua API và bị từ chối khi ghi (`secret_env_only`).
- **Tên trường boolean trong JSON của `Plugin` có tiền tố `is_`** (`is_enabled`, `is_disableable`...) theo luật Spectral `wk-boolean-prefix`, khác tên P4 đề xuất (contract v1.3). Riêng `capabilities` giữ nguyên tên khoá của plugin.yaml (`x-config-keys`).
- **`App.UsePlugin` là cách đăng ký riêng** thay vì để `Use` tự nhận ra `module.Plugin`. Cách này giúp code tự sinh (`plugins_gen.go`) và người đọc thấy rõ module nào bị gate.

## 2026-12-21 (Q1): DBA review — include_total, partition DDL, login history, search, CONCURRENTLY
- **`include_total` của audit vẫn là đếm chính xác.** Spec mục 4 định nghĩa `total_size` là tổng số (Page<T>, "đếm tốn chi phí"), không có khái niệm "ước lượng" hay "đếm có trần". Phương án `count tới N` + `is_total_capped` là thêm trường vào hợp đồng API và đổi nghĩa `total_size`, nên không làm. Phương án "bắt buộc cửa sổ thời gian" đã có sẵn: mặc định 7 ngày, tối đa 92 ngày (spec dòng 2021), nên chi phí luôn bị chặn.
  - Làm rẻ hơn mà vẫn chính xác: khi trang đầu đã chứa toàn bộ kết quả thì số dòng của trang chính là tổng, không chạy `count(*)`. Áp cho audit và mọi danh sách dùng `pagination.RunList`. Phần lọc hẹp (target_id, request_id, batch_id, actor) thường rơi vào trường hợp này.
  - Khi phải đếm, câu đếm là index-only scan trên `audit_events_occurred` hoặc index của bộ lọc. Chi phí khoảng 0,35 µs mỗi event khớp: 7 ngày mặc định khoảng 90–120 ms, 92 ngày khoảng 0,4–0,5 s ở 2M event. Migration Q1 đặt autovacuum theo lượng insert cho từng partition để visibility map luôn mới, nên partition tháng hiện tại không phải đọc heap.
  - UI không gửi `include_total` cho audit. Client API cần tổng của cửa sổ lớn thì thu hẹp thời gian hoặc bộ lọc.
- **Giữ DEFAULT partition của audit_events, DETACH không CONCURRENTLY.** Postgres không cho `DETACH PARTITION CONCURRENTLY` khi có DEFAULT partition. Bỏ DEFAULT thì một lần CronJob `partitions` lỡ hẹn làm mọi ghi có audit thất bại (fail-closed toàn hệ thống). Giữ DEFAULT, và:
  - DDL partition chạy với `lock_timeout = 2s`, thử lại tối đa 5 lần, để không xếp hàng sau một truy vấn dài rồi chặn mọi ghi audit phía sau.
  - DETACH giữ ACCESS EXCLUSIVE trong lúc kiểm FK từ audit_pii, khoảng 1,6 s cho tháng 450k event. Chạy CronJob giờ thấp điểm (mặc định 02:17).
  - Thêm metric `webkit_audit_partition_coverage_seconds` và alert `WebkitAuditPartitionMissing` (spec 7.3: cảnh báo trước 7 ngày khi chưa có partition tháng tới).
- **Lịch sử đăng nhập (`core.login_events`) giữ 90 ngày.** Spec không ghi thời hạn; UI hiển thị 30 ngày ("Lịch sử đăng nhập 30 ngày"). Bảng chứa IP và user agent nên cần thời hạn; 90 ngày đủ cho điều tra. Sự kiện `session.login` trong audit vẫn giữ theo `audit.retention_months`. Cùng job retention hằng ngày còn xoá `auth_throttle` cũ hơn 48 giờ và không còn hạn chờ (cửa sổ dài nhất là 24 giờ), và token một lần (invitation, password reset, email change) quá hạn 24 giờ (spec 7.4).
- **Tìm kiếm user dùng GiST trigram thay GIN.** SearchUsers xếp hạng một tập ứng viên có giới hạn, lấy theo thứ tự similarity (`ORDER BY name <-> q LIMIT n`, KNN), mà chỉ GiST làm được. GiST vẫn phục vụ bộ lọc `ILIKE` của `GET /users?q=` với thời gian tương đương. Vì vậy mỗi cột chỉ cần một index trigram. Thứ tự kết quả chỉ có thể khác bản cũ ở các dòng có cùng điểm tại vị trí cắt.
- **Index trên bảng lớn: `CREATE INDEX CONCURRENTLY` trong migration `-- +goose NO TRANSACTION`** (spec 7.3; goose v3 chạy từng câu riêng, ngoài transaction). Mỗi index được `DROP INDEX CONCURRENTLY IF EXISTS` trước, để chạy lại sau một lần build hỏng (index INVALID) vẫn sạch. Ngoại lệ: `core.audit_events` là bảng partition, Postgres không hỗ trợ CONCURRENTLY trên bảng cha. Index mới cho audit phải build từng partition (`CREATE INDEX ... ON ONLY` + `CREATE INDEX CONCURRENTLY` trên partition + `ALTER INDEX ... ATTACH PARTITION`); tên partition phụ thuộc ngày cài nên không viết được bằng SQL tĩnh của goose. Q1 không thêm index nào cho audit_events.

## 2026-12-21 (P6): EXTERNAL-6 P1 (mục 6–8) và các việc theo sau
- **Slot của plugin kiểm lúc khởi động qua metadata do `sync` sinh.** `App.UsePlugin` đã là variadic nên không thêm
  option được; thêm `App.PluginFrontendSlots(id, slots...)` (public, public-api.md), `plugins_gen.go` gọi nó ngay sau
  `UsePlugin`. Slot đọc tĩnh từ `frontend/index.ts` (khoá của `slots`, `contextSwitcher` → `context.switcher`,
  `search` → `search.result`); spread/khoá tính toán bị `check` từ chối vì không kiểm tĩnh được. Đăng ký viết tay không
  gọi hàm này thì lõi không có metadata để kiểm (CI `check` vẫn kiểm mã nguồn).
- **pluginlint:** đường dẫn `filepath.Join(temp, x)` / `temp + x` chỉ còn tính là trong thư mục tạm khi mọi phần sau là
  hằng không chứa `..`; tên động phải đi qua `os.OpenRoot(temp)` (os.Root chặn `..`, đường tuyệt đối, symlink). Kiểu
  `http.Client`/`http.Transport`/`net.Dialer`/`net.Resolver`/`tls.Dialer`/`http.Server` giữ theo giá trị (biến zero,
  trường, trường nhúng, phần tử slice/map/mảng, `make`) đều bị chặn; con trỏ (Deps.HTTP) được phép.
- **add.mjs:** chỉ nhận `https://`, `ssh://`, `git@host:path`; `GIT_ALLOW_PROTOCOL=https:ssh` cho cả submodule.
  `file://` chỉ mở qua tham số `allowFile` của hàm `add()` cho test, CLI không có cờ này.
- **Bật/tắt plugin:** một advisory lock (`webkit_plugins_state`) tuần tự hoá mọi thao tác ghi trạng thái plugin trong
  cụm, cộng `FOR UPDATE` theo thứ tự id trên các dòng requires/required_by. Thao tác hiếm nên khoá toàn cục chấp nhận
  được và tránh deadlock giữa "bật A" và "tắt B".
- **`:approveCapabilities` chỉ super admin** (giống cấp super_admin): duyệt năng lực mở thêm dữ liệu cho code plugin
  (vd. `users_contact` có e-mail).
- **RunRetention của dataio:** file xuất xoá lỗi thì dòng export giữ nguyên trạng thái (không `expired`, không purge)
  để lần chạy sau thử lại; metric `webkit_export_file_delete_failures_total`.

## 2026-12-12: Hai chế độ plugin: in-process (tin cậy) và out-of-process (không tin cậy)
Review bảo mật độc lập (docs/internal/review-ext/PLUGIN-SECURITY-REVIEW.md) xác nhận giới hạn của plugin chạy chung process với lõi. Phân tích tĩnh không thể ngăn hết các cách lách: `unsafe`, `linkname`, cgo hay một dependency độc hại. Plugin nào lách được thì đọc được bộ nhớ của server, kể cả khoá HMAC và pool DB.

Người dùng đã chọn:
- **in-process**: chỉ dành cho plugin nội bộ hoặc đã review code. Cách ly ở mức "phòng lỗi và nâng rào", gồm role DB riêng, gate, cầu dao và phân tích tĩnh. P7 đóng các lỗ C1–H4.
- **out-of-process**: dành cho plugin bên thứ ba hoặc không tin cậy. Plugin chạy trong container riêng và chỉ giao tiếp với lõi qua mạng, bằng token giới hạn đúng năng lực đã duyệt. Xem kế hoạch, mục 10.

## 2026-12-22 (P7): Sửa review bảo mật plugin (C1–M6, Low)
Chi tiết và bảng trạng thái: docs/internal/review-ext/PLUGIN-SECURITY-REVIEW.md. Các quyết định:
- **Migration plugin đăng nhập bằng role plugin** (`pluginiso.MigrateAsPlugin`), không dùng `SET LOCAL ROLE`: với `SET ROLE`, session_user vẫn là role migrate nên `RESET ROLE`/`SET ROLE` trong migration thoát ra được. Role migrate cấp tạm `CREATE` trên schema và DML trên `goose_db_version`, thu hồi sau khi chạy. Không dùng session lock của goose (role plugin không được dùng advisory lock); khoá bằng hàng `core.locks 'plugins.migrate'`.
- **CREATE FUNCTION trong migration plugin**: cho phép `LANGUAGE sql/plpgsql`, thân viết bằng `'...'` (cấm `$$`), mặc định SECURITY INVOKER; cấm `SECURITY DEFINER`, `DO`, `EXECUTE`. Hàm thuộc role plugin nên không làm được gì hơn role plugin. Cấm mọi tham chiếu `core.*`/`core_api.*` trong migration plugin.
- **Audit của plugin xếp hàng, lõi nối chuỗi**: `core_api.audit_append` chỉ ghi `core.audit_plugin_pending` (không khoá đầu chuỗi); `audit.Service.DrainPlugin` nối chuỗi trên pool lõi sau mỗi commit `Deps.Tx` của plugin có xếp dòng audit qua `Deps.Audit`, và mỗi giây (từ 2026-12-24 `core_api.audit_append` không NOTIFY `webkit_audit_pending` nữa: NOTIFY làm mọi commit chờ một khoá toàn cluster; kênh vẫn được LISTEN). Mỗi dòng có MAC (khoá dẫn xuất từ khoá audit) do lõi tính; MAC sai thì bỏ, đếm và báo cầu dao. Đánh đổi: dòng audit của plugin vào `core.audit_events` sau commit (không cùng transaction), crash giữa chừng thì còn trong hàng đợi và được nối ở lần drain sau. `core_api.audit_chain_head` bị xoá.
- **Actor tin cậy**: `internal/platform/actorctx` (khoá context chỉ lõi đặt). Audit và `created_by` của job plugin lấy actor từ đây, không từ `module.WithActor`.
- **Deps niêm phong** (`plugins.Manager.Seal`): mọi trường là closure; `Config` không có `Root()`, `Settings` chỉ khoá của plugin, `Services` chỉ `requires_services`, `Go` chạy khi plugin active.
- **Năng lực hiệu lực = manifest ∩ bản đã duyệt**, ở Go (`Manager.Capabilities`, động theo cache) và ở DB (`core.plugin_caller`, `core.plugin_may_read`). Init vẫn chạy khi `pending_approval`, nhưng với Deps theo bản đã duyệt; route/job/runner/Deps.Go bị gate như trước.
- **Hash duyệt v2** (`sha256v2:`) phủ thêm can_disable, critical, security_relevant, default_enabled, requires, provides/requires_services, limits, csv_lists, webkit_compat. Bản duyệt cũ `sha256:` của đúng bộ năng lực hiện tại được tự chuyển sang v2 một lần (không bắt duyệt lại khi chỉ nâng cấp lõi).
- **Khoá lõi**: thay advisory lock bằng hàng `core.locks`. Không thu hồi được `pg_advisory_lock` riêng cho một role khi PUBLIC đang có quyền: provision thu hồi khỏi PUBLIC rồi cấp lại cho role lõi **chỉ khi role migrate là superuser**; còn lại dựa vào watchdog (runbook 2.1c).
- **Watchdog** trong `plugins.Manager.Run`: `pg_terminate_backend` phiên `webkit_plugin_*` idle-in-tx, chạy quá trần, chặn phiên lõi hoặc giữ advisory lock quá hạn; trừ phiên đang chạy migration (`core.plugin_migrating`). Postgres không cấm được `SET statement_timeout`.
- **Không làm được, ghi lại**: chặn đọc `pg_settings`, `pg_roles.rolconfig`, `pg_stat_activity` (chỉ thấy dòng, không thấy query của role khác) và `LISTEN/NOTIFY` theo kênh; kênh của lõi không mang dữ liệu được tin. Ranh giới thật cho code không tin cậy là chế độ out-of-process (quyết định 2026-12-12).

## 2026-12-22 (P7, vòng 2): Sửa theo re-review
- **Hàng đợi audit**: id dùng một lần (append từ chối id đã xếp hàng/đã ghi/đã cách ly, 23505); drain không bao giờ
  kẹt: dòng MAC sai, trùng id hoặc ghi lỗi (không phải lỗi tạm thời) chuyển sang `core.audit_plugin_quarantine` kèm lý
  do; lỗi tạm thời (lớp 40/53/55/57/08) giữ nguyên trong hàng. Khoá cũ `WEBKIT_KEYS_AUDIT_HMAC_PREVIOUS` được chấp nhận
  khi kiểm MAC (không bao giờ dùng để ký). Giới hạn: `audit_max_pending` mỗi plugin (đếm có LIMIT, không khoá hàng chung
  để không tuần tự hoá transaction của plugin); drain tối đa 500/lô, 200/plugin/lô. Không làm rate limit theo phút: một
  hàng đếm chung sẽ bị khoá tới khi transaction plugin kết thúc.
- **Watchdog**: trần tuổi transaction (`max_transaction_age`, 5m); advisory lock và chặn lõi tính theo role;
  `core.plugin_migrating` khoá theo (pid, backend_start).
- **Migration lõi/module** dùng goose `WithLocker` với hàng `core.locks` thay cho session advisory lock (bảng được tạo
  trước nếu chưa có).
- **M1 phần còn lại**: khi plugin `pending_approval`, `critical` coi là false và limits là mặc định của lõi (lõi chỉ lưu
  hash, không lưu các trường ngoài capabilities của bản đã duyệt; giá trị an toàn thay vì giá trị đã duyệt). Guard DB
  của role (provision lúc migrate) vẫn theo manifest nhưng luôn bị kẹp bởi trần của lõi.


## 2026-12-12: Ba mức cách ly plugin (`isolation:` trong plugin.yaml)
Người dùng đã duyệt. Triển khai trong đợt R.

**`trusted`:** plugin lõi mở rộng do chính đội viết.
- DB: dùng role và pool của lõi, được JOIN, FK và transaction chung với lõi.
- pluginlint, ESLint: chỉ cảnh báo, không chặn.
- Duyệt: tự duyệt qua git (CODEOWNERS).

**`isolated`:** mặc định, nới hơn bản trước.
- DB: role riêng. Được đọc thêm:
  - schema của plugin khác, nếu khai `plugin_read`;
  - FK tới `core.users(id)` và `core.groups(id)`;
  - nhiều view `core_api` hơn.
- Dependency: không cần khai `dependencies:`, chỉ review `go.sum`.
- pluginlint chỉ báo lỗi với nhóm nguy hiểm thật (unsafe, linkname, đọc env/config của lõi, tự mở kết nối DB, `http.DefaultClient`); các luật khác chỉ cảnh báo.
- Duyệt: tự duyệt qua git.

**`remote`:** out-of-process, bắt buộc cho plugin bên thứ ba hoặc không tin cậy. Duyệt trên UI. Plugin chạy trong container riêng; UI nằm trong iframe sandbox.

**Áp cho mọi mức:** recover, cầu dao, các giới hạn và timeout, gate cùng nghĩa vụ dữ liệu, audit, CSP và chặn SSRF ở `egress`.

## 2026-12-23 (R2): Dữ liệu báo cáo qua `module.DatasetProvider`
- Báo cáo đọc dữ liệu qua registry dataset của lõi (`Deps.Datasets`, `GET /datasets`, `POST /datasets/{id}:query`), không đọc thẳng bảng của module khác. Registry kiểm quyền của dataset cho người xem hiện tại, provider tự thu hẹp theo phạm vi; kết quả chỉ là dữ liệu gộp, cột khác truy vấn bị từ chối. Dòng chi tiết chỉ khi spec khai `RowLevelPermission` mạnh hơn.
- Package public mới `go/platform/dataset` (dựng SQL GROUP BY từ biểu thức tin cậy, mọi giá trị là tham số bind). Năng lực plugin mới `datasets` (cung cấp) và `datasets_read` (truy vấn), omitempty nên hash duyệt của plugin cũ không đổi.
- Cache kết quả 15 giây theo actor + truy vấn chuẩn hoá, chỉ khi actor giữ mọi quyền toàn hệ thống (kết quả không phụ thuộc phạm vi); quyền vẫn kiểm mỗi lần gọi. Không cache dòng chi tiết.
- View `core_api.stats_*` cho role plugin (mỗi view một năng lực `core_read`); dataset lõi đọc bảng gốc để lọc thời gian theo cột thô (cắt partition). Không thêm index (status, name) cho `core.jobs` (bảng ghi nhiều); thêm extended statistics cho `core.audit_events`.
- `migrations.Up` (module thường) tạo thêm schema `<id>_api` khi migration nhắc tới nó, để plugin xuất view vẫn chạy được ở chế độ module thường và trong test.
- Sau rà soát bảo mật đợt R: mỗi actor chạy tối đa 2 truy vấn dataset cùng lúc (8 suất cho cả process), route `/datasets` giới hạn 60 lần/phút mỗi actor; kết quả dòng chi tiết cũng chỉ được chứa cột đã khai; `core_api.stats_audit_daily` không còn cột phạm vi; `core.audit_daily` bỏ nhóm dưới 5 sự kiện với người chỉ có `audit:read` theo phạm vi.

## 2026-12-23 (R3): Lưu trữ file và nhất quán cho module và plugin
- **`Deps.Storage` (`module.Storage`) cho mọi module, không chỉ plugin.** Namespace là tên module hoặc id plugin.
  Metadata nằm ở `core.storage_objects`; byte nằm trong một BlobStore cùng hợp đồng với `dataio.FileStore`, có hai
  bản: `core.storage_chunks` (mặc định) và S3 tương thích. Key của object trong bucket là `<prefix><uuid phiên bản>`,
  không chứa namespace hay key (liệt kê bucket không lộ gì). Quota (byte và số object) được **giữ chỗ trước khi
  stream**, dưới khoá dòng `core.storage_namespaces` (`reserved_bytes`, `reserved_objects`), trả lại lúc commit
  hoặc discard, nên byte đang tải lên cũng tính vào quota. Chỗ được giữ theo từng bước bám sát byte thật sự tới (256 KB
  đầu, sau đó gấp đôi, tối đa 8 MB mỗi bước), nên một upload chậm không rõ kích thước không chiếm trọn quota. Ghi đè chỉ
  giữ phần lớn hơn bản cũ; đổi lại, trong lúc ghi đè kho có thể chứa tạm tối đa gấp đôi quota. Blob chỉ bị xoá sau khi dòng đã chuyển sang `deleting`
  bằng UPDATE có điều kiện. Mỗi Put là một phiên bản mới
  (`pending → committed → deleting`), ghi đè là nguyên tử, crash ở bất kỳ bước nào cũng được `storage.reconcile` dọn.
- **S3 dùng SigV4 tự viết bằng thư viện chuẩn, không thêm AWS SDK.** Đã kiểm với MinIO thật (`TestR_3_S3RealBucket`
  với `WEBKIT_TEST_S3`). Credential chỉ đọc từ env `WEBKIT_STORAGE_S3_*`; `config` từ chối các khoá này trong
  webkit.yaml. Lõi giữ client nên luật egress/SSRF của plugin không áp; plugin không thấy bucket. Bản S3 spool ra file
  tạm, vì S3 cần Content-Length và chunked signing thì phức tạp hơn cần thiết.
- **Tải xuống luôn đi qua lõi** (`GET /api/v1/files/{token}`, public, token HMAC gắn với id phiên bản, TTL ≤ 1 giờ).
  Không dùng URL ký sẵn của S3: trình duyệt không bao giờ gọi bucket, CSP không phải mở thêm, và object bị thay hay
  xoá thì URL cũ hết hiệu lực ngay. Đổi lại, băng thông tải xuống đi qua pod webkit. Khoá ký là
  HMAC-SHA256 của nhãn riêng `webkit/storage/download/v1` với `WEBKIT_KEYS_PAGE_TOKEN`; chưa đặt biến này (chỉ xảy ra
  ngoài production) thì dùng khoá ngẫu nhiên theo process, không dùng hằng số. Plugin sở hữu không hoạt động (tắt,
  tripped, chưa duyệt, đã gỡ) thì URL trả 404. Inline chỉ cho ảnh và PDF; phản hồi luôn có
  `nosniff` và CSP `sandbox`.
- **Năng lực `storage: {quota_mb, max_object_mb, max_objects}` là con trỏ với `omitempty`.** Nhờ vậy hash duyệt của
  plugin không khai storage giữ nguyên. Giao với bản đã duyệt bằng cách lấy giá trị nhỏ hơn ở từng trường, nên tăng quota
  phải chờ duyệt. Thêm tên dành riêng `storage` và prefix route lõi `/files`.
- **Quét virus nằm trong lõi (`PutOptions.Scan`, clamd INSTREAM) và fail-closed** khi `storage.scan.clamav_addr` đã đặt.
  Plugin không gọi ClamAV trực tiếp. Chưa cấu hình thì `Scan` không làm gì (ghi trong tài liệu).
- **Fingerprint Idempotency-Key của multipart tính theo từng phần, không theo byte thô.** Trình duyệt sinh boundary mới
  mỗi lần gửi, nên trước đây thử lại cùng khoá và cùng file bị trả 422 `idempotency_key_reused`. Sửa ở
  `go/platform/idempotency`.
- **Trần body multipart chuyển thành cấu hình** `limits.upload_max_mb` (mặc định `max(10, import_max_mb)`, trước đây
  viết cứng 10 MB). Idempotency spool tối đa bằng trần này cộng 1 MB.
- **`platform/twophase` đặt bảng operation trong schema của module**, vì role plugin không được ghi `core.*`. DDL lấy từ
  `twophase.Schema`; bảng được lease bằng `SKIP LOCKED`. Rollback gồm ba bước: transaction ngắn
  chuyển `pending → rolling_back` (từ đó không commit được nữa), `Undo` chạy ngoài transaction và không theo việc client
  huỷ, transaction ngắn thứ hai chạy `Rollback` và ghi `rolled_back`. Không giữ khoá hay transaction qua mạng; `Undo`
  lỗi thì dòng ở lại `rolling_back` cho reconciler. Bước ngoài chỉ chạy được trong request (stream upload) thì
  dùng `RunWith`; reconciler khi đó chạy `Handler.External`, ở đây là kiểm `Stat`: thấy object thì commit, không thấy thì
  `Permanent` → rollback.
- **Mã lỗi mới**: `storage_quota_exceeded` (409), `file_type_not_allowed` (415), `file_infected` (422).
- **Gói public mới**: `go/platform/upload`, `go/platform/twophase`; `webkit.StorageComponent()` dùng cho app tự lắp lõi
  (testkit).

## 2026-12-23 (R1): Triển khai ba mức cách ly plugin
Chi tiết: plugin-contract.md mục R.
- **`provisioning` nằm ở config (`plugins.provisioning`), không ở manifest.** Việc tạo role thuộc về người vận hành và DBA của từng nơi triển khai, không thuộc tác giả plugin.
- **`plugin_read` chỉ đọc được schema `<id>_api`**, không đọc schema gốc `<id>`. Plugin xuất dữ liệu bằng view do role của chính nó sở hữu. Quyền được cấp hay thu hồi theo trạng thái bật và theo bản duyệt (`core.plugin_read_apply()`).
- **FK tới lõi phải có `ON DELETE CASCADE` hoặc `SET NULL`**, để plugin không bao giờ chặn việc xoá ở lõi. USAGE trên schema `core` chỉ cấp trong lúc chạy migration.
- **Hash duyệt giữ ổn định:** trường mới để trống thì không đưa vào JSON, nên nâng cấp không bắt duyệt lại.
- **Tự duyệt khi dùng git:** bản manifest khớp `plugins.capabilities.json` đã commit (nhúng vào bản build qua `plugins_gen.go`) thì được coi là đã duyệt. Bản build và file cùng đi qua review CODEOWNERS.
- **Rate limit mặc định của plugin** tăng từ 50 lên 500 req/s (tier standard); trần tăng lên 5000.
- **Id plugin không được kết thúc bằng `_api`**, để không trùng với schema export của plugin khác.

## 2026-12-23 (R1): Sửa sau rà soát bảo mật đợt R
- **Mức `trusted` lấy từ bản duyệt, không lấy từ manifest đã biên dịch.** Manifest phải khớp `plugins.capabilities.json` đã commit, hoặc khớp hash đã duyệt trong `core.plugins`. Nếu không khớp (hoặc không đọc được), plugin chạy `isolated` và chờ duyệt. Chọn hạ mức thay vì dừng startup để một plugin sai không làm sập lõi; migration cần quyền lõi vẫn làm job migrate lỗi.
- **Plugin `trusted` có pool riêng trên role lõi, trần là `db_pool` của tier**, thay cho semaphore quanh pool lõi: `Deps.DB` là `*pgxpool.Pool` cụ thể nên không bọc semaphore được mà không đổi API public. Đánh đổi: thêm kết nối, đã tính vào ngân sách kết nối.
- **FK của plugin không được chặn việc xoá ở lõi**: guard tĩnh chặn trước khi chạy, provision kiểm lại `pg_constraint` và là chốt quyết định. Không tự xoá ràng buộc của plugin; job migrate lỗi và in câu lệnh sửa.
- **`core_api` theo bản duyệt và theo trạng thái plugin** (một định nghĩa cuối cho mỗi hàm: migration `202612231005`).
  - Luôn fail-closed theo bản duyệt: mục không có trong `approved_capabilities` thì không được cấp gì. Chỉ plugin chưa có dòng `core.plugins` (khởi động lần đầu, được duyệt bởi lần deploy) dùng danh sách đã provision.
  - Cần `enabled` và `state = 'active'`: view `stats_*`, `group_member_counts`, `notify_send`, quyền `plugin_read`, và mọi view thêm sau này cho tới khi được liệt kê trong `core.plugin_may_read`.
  - Không xét trạng thái, chỉ xét bản duyệt: `audit_append`, `publish_event`, `enqueue_job`, view `users_public`, `users_contact`, `users_directory`, `groups_public`, `group_members_public`. Lý do: plugin bị tắt, tripped, failed hay chờ duyệt vẫn phải xuất dữ liệu cá nhân, ẩn danh, chạy job retention và ghi audit; chặn ở đây thì yêu cầu xoá dữ liệu của người dùng bị treo. Request và job thường của plugin đã bị gate chặn.
- **Chấp nhận:** egress qua thư viện bên thứ ba chỉ cảnh báo (R-M2), và lỗi `23503` cho biết một UUID có tồn tại hay không. Lý do và biện pháp bù ở docs/guides/plugin-isolation.md.

## 2026-12-13 (T4): Deps.HTTP, mức lỗi của pluginlint, cache riêng cho plugin
- **`Deps.HTTP` đổi từ `*http.Client` sang interface `module.HTTPClient`** (`Do`, `Get`, `Head`, `Post`, `PostForm`, `StdClient`).
  Với con trỏ, một plugin gán `Deps.HTTP.Transport` là bỏ được allowlist; lint chỉ bắt được cách viết trực tiếp. Đây là thay đổi
  phá vỡ API công khai, chấp nhận vì `Deps.HTTP` chưa có trong bản phát hành nào. Lời gọi `Deps.HTTP.Do/Get/Post` giữ nguyên;
  thư viện cần `*http.Client` thì dùng `StdClient()` (bản sao, đổi transport của nó không ảnh hưởng client gốc).
- **Mức `isolated`: các lệnh dừng hoặc đổi cả tiến trình là lỗi** (`os.Exit`, `log.Fatal*`, `go` trần, `os/signal`, `os.Chdir`,
  `GOMAXPROCS`, `runtime/debug.Set*`). Lý do: chúng bỏ qua `recover`, breaker và shutdown, nên một plugin làm sập mọi plugin và lõi.
  Dependency chưa khai vẫn chỉ cảnh báo (người dùng đã yêu cầu nới; `go.sum` và CODEOWNERS là nơi duyệt). `trusted`: mọi thứ chỉ cảnh báo.
- **Mỗi plugin có QueryClient riêng và `useAuth().api` thu hẹp, làm lúc chạy**, không chỉ bằng ESLint. Đây không phải sandbox: cùng
  JavaScript realm. Cách ly thật cần origin khác (mức `remote`).

## 2026-12-13 (T2): Migrate, tắt êm, Helm (EXTERNAL-7 mục 4)
- **DETACH vẫn không `CONCURRENTLY`** (giữ quyết định 2026-12-21: Postgres từ chối khi có DEFAULT partition). Rút ngắn khoá bằng `VACUUM (ANALYZE)` chạy trước; DETACH và DROP chung một transaction để lần chạy bị ngắt không để lại bảng mồ côi.
- **`lock_timeout` cho DDL, trừ migration `NO TRANSACTION` có `CONCURRENTLY`.** CIC chờ khoá mà không chặn ai; cắt nó chỉ để lại index INVALID.
- **Trễ khi tắt pod nằm trong app (`server.shutdown_delay`), không dùng `preStop.sleep`**: `sleep` cần Kubernetes 1.30, chart hỗ trợ từ 1.26, image không có shell.
- **Job migrate có bản sao ConfigMap riêng dạng hook; pod app dùng ConfigMap thường.** Job chạy trước tài nguyên của release nên không bỏ hook được; pod app không được phụ thuộc thứ mà mỗi lần upgrade xoá đi.
- **Chart từ chối sinh mật khẩu plugin khi không đọc được cluster**, thay vì sinh ngẫu nhiên. Đánh đổi: Argo CD phải tự tạo Secret; đổi lại không lần sync nào làm pod đang chạy mất kết nối DB.
- **Chưa làm, chờ quyết định** (docs/internal/review-ext/EXTERNAL-7-T2.md › Phương án): trần cluster cho breaker, truy vấn báo cáo và rate limit API; tách chuỗi hash audit.

## 2026-12-13: Redis là kho tuỳ chọn của core
- Người dùng duyệt thêm Redis vào core (docs/adr/ADR-redis.md chuyển sang Accepted). Ngoại lệ có ADR của mục "Không dùng Redis" trong spec.
- **Tuỳ chọn, PostgreSQL vẫn là mặc định và là nguồn dữ liệu gốc.** Không cấu hình Redis thì mọi thứ chạy như cũ; Redis hỏng thì dùng
  bộ đếm trong bộ nhớ của từng pod, không làm hỏng request.
- **Mục đích chính là hiệu năng** (người dùng, 2026-12-13): cache đọc phiên và quyền, cache báo cáo, cache dùng chung cho core và plugin làm
  trước; bộ đếm giới hạn tần suất làm sau. Mỗi bước phải đo trước/sau bằng tools/perf.
- Phiên và quyền chỉ cache cho request đọc, tối đa 5 giây; mọi request ghi luôn đọc PostgreSQL. **Không dùng cho**: phiên đăng nhập gốc, bộ đếm đăng nhập/MFA,
  idempotency, job, audit, RBAC.

## 2026-12-14: Cache phiên và quyền bằng Redis
- **Trễ tối đa 5 giây cho request đọc** khi lệnh xoá cache không tới được Redis (người dùng duyệt). Request ghi luôn đọc PostgreSQL.
- **Xoá cache gắn vào kết nối database (pgx tracer), không gọi tay ở từng nơi ghi.** Đánh đổi: phải nhận dạng câu SQL; đổi lại đường ghi mới
  không thể quên xoá. Câu ghi không có trong danh sách thì xoá toàn bộ.
- **Nội dung cache được mã hoá bằng khoá dẫn xuất từ khoá CSRF**: ai ghi được vào Redis cũng không giả được phiên hay quyền.
- **Không hỗ trợ Redis Cluster**; dùng một endpoint có failover.

## 2026-12-14: Redis là thành phần mặc định, không còn tuỳ chọn
- Người dùng quyết định; thay cho mục 2026-12-13 ở trên. `serve` từ chối khởi động khi thiếu `WEBKIT_REDIS_URL`; chart, CI, E2E và bộ khung dự án mới đều có Redis.
- **Chỉ bắt buộc có địa chỉ, không bắt buộc Redis đang sống.** Redis hỏng, kể cả lúc khởi động, thì app dùng PostgreSQL. Đánh đổi: cấu hình sai địa chỉ không làm app dừng mà chỉ hiện ở cảnh báo `WebkitRedisFailing`.
- **Bộ đếm giới hạn tần suất mặc định ở Redis**, lùi về `core.rate_limits` rồi mới tới bộ nhớ từng pod, để giới hạn vẫn dùng chung khi Redis hỏng.
- Không đổi: phiên gốc, bộ đếm đăng nhập/MFA, idempotency, job, audit và quyền nằm ở PostgreSQL.

## 2026-12-18 (v2 A2): Bản duyệt plugin được xác định và ghi trước `Plugin.Init`
- **Quyết định của chủ dự án (P0):** không còn khoảng thời gian plugin dùng quyền vượt bản duyệt khi khởi động. Trước đây `Init` chạy trước `plugins.Sync`, chưa có dòng `core.plugins`, và SQL coi "thiếu dòng" là "lần đầu, deploy đã duyệt": `plugin_caller` trả danh sách đã provision (kể cả `notify`, không xét active), `plugin_may_read` cho đọc mọi view đã provision (cả view thống kê), `plugin_core_api_allowed` giữ EXECUTE mọi hàm.
- **Thứ tự mới:** đăng ký và kiểm manifest (`setupPlugins`, chỉ đọc `core.plugins`) → `Provide`/`SetRegistry`/`Init` của core → ngay trước `Init` plugin đầu tiên, `plugins.Manager.Prepare` (một transaction, khoá dòng `core.locks` `plugins.sync`): chèn dòng plugin mới với bản duyệt của deploy, áp snapshot Git khớp cho plugin nâng cấp (kèm audit `plugin.capabilities_approved`, `approved_by: deploy`), đặt `pending_approval` khi hash khác, rồi `plugin_read_apply()` và `plugin_core_api_apply()` → nạp lại cache và limits → `Plugin.Init` → `plugins.Sync` (finalize: lỗi `Init`, version, `missing`). Lỗi ở `Prepare` dừng khởi động.
  - Đặt `Prepare` sau `Init` của core vì audit của bản duyệt Git cần dịch vụ audit đã khởi tạo (hook do component `plugins` nối trong `Init`). Chưa có pool plugin nào trước đó (pool tạo trong `initPlugin`), nên role plugin chưa dùng được quyền gì.
  - Tách `Prepare`/`Sync` thay vì dời `Sync` lên trước: cả hai dùng chung một hàm đối chiếu; `Sync` cần kết quả `Init` để ghi `failed`.
- **Ma trận:** plugin mới có bản duyệt hợp lệ (snapshot Git khớp, hoặc lần cài đầu của plugin `isolated` theo quyết định P1) → đúng tập đã duyệt; plugin `trusted` chưa có mục Git → `pending_approval`, không có gì; nâng cấp → giao của bản duyệt cũ và manifest mới, `pending_approval` cho tới khi duyệt (hoặc snapshot Git khớp: tự duyệt, không cần admin); thiếu dòng `core.plugins` hoặc `core.plugin_grants` → không có gì (SQL và `Manager.Capabilities` khi có DB); trạng thái disabled/tripped/failed/missing giữ quy tắc nghĩa vụ dữ liệu cũ.
- **Migration mới `202612281000_plugin_bootstrap_approval.sql`** định nghĩa lại `core.plugin_caller`, `core.plugin_may_read`, `core.plugin_core_api_allowed` (thiếu dòng = bản duyệt rỗng, không active) và chạy `plugin_core_api_apply()`. Role plugin đã provision nhưng chưa được lõi chuẩn bị mất EXECUTE ngay, lấy lại ở lần khởi động kế (`Prepare`). Không sửa migration đã phát hành.
- **Nhiều replica:** `Prepare` và `Sync` lấy cùng dòng khoá, chèn `ON CONFLICT DO NOTHING`, và chỉ duyệt Git khi hash đã lưu khác: replica thứ hai thấy dòng đã chuẩn bị và không ghi gì, không audit lần hai (`TestA2_ConcurrentPrepare`).
- **Đổi kỳ vọng test có chủ đích:** `TestPR05_LifecycleMatrix` hàng "no core.plugins row" (trước: theo danh sách đã cấp; nay: view 0 dòng, hàm 42501); `TestR_1_EmptyApprovalWithholdsEverything` (thiếu dòng nay bị chặn như bản duyệt rỗng); `TestCoreAPICatalogGrantsMatchSQL` (thiếu dòng: chỉ SELECT view; có dòng duyệt đủ: toàn catalog); các test `pluginiso` gọi `core_api` ngay sau `Provision` nay ghi dòng như `Prepare` (helper `prepared`).
- **Chưa đổi (để chủ dự án quyết, `v2-open-decisions.md` A2.1):** lần cài đầu của plugin `isolated` không có mục Git khớp (hoặc `approval_mode: ui`) vẫn được deploy duyệt như quyết định P1, chỉ là được ghi trước `Init`.

## 2026-12-18 (v2 B1, B3): Tìm theo từ giữa tên; ngân sách thống kê audit 7/30/90 ngày
- **B1, quyết định:** `users_search` / `groups_search` tìm theo tiền tố của tên **hoặc của bất kỳ từ nào** trong tên (`van`, `van an` tìm `Nguyễn Văn An`); nhánh "từ cuối" của PR-07 là trường hợp riêng nên `users_name_last_idx` bị bỏ. Hợp đồng không đổi: thứ tự `(tên đã gấp, id)`, keyset, giới hạn 1..100, gấp dấu/hoa thường, uuid, 22023. Migration mới `202612281300_directory_word_search.sql`.
- **Chọn bằng benchmark** (500.000 người dùng, 50.000 nhóm; `tools/core-api-bench/baselines/search-audit-pr15b/report.md`). Ba phương án: FTS GIN, pg_trgm GIN, bảng hậu tố từ (tiền tố + token). GIN nhỏ (3-11 MB) và ghi rẻ, nhưng mỗi ứng viên phải recheck bằng cách tính lại tên đã gấp (7-27 µs/dòng): từ có vài nghìn ứng viên mất 120-160 ms. Bảng `core.user_name_words` / `core.group_name_words` (mỗi từ sau từ đầu một dòng: hậu tố từ vị trí đó, index `(suffix, key, id)`, trigger trên `name`) trả đúng, không recheck: từ hiếm 5-9 ms; từ phổ biến đi bộ theo thứ tự trên `users_name_fold_idx` (hàm đếm trước số mục của từ, tối đa 1.500 người dùng / 600 nhóm, để chọn đường), đủ `limit` kết quả là dừng, không đủ thì dùng bảng hậu tố nên luôn đúng.
- **Đánh đổi:** thêm 182 MB (bớt 60 MB do bỏ `users_name_last_idx`) ở 500.000 người dùng, và ghi chậm hơn: thêm khoảng 240 µs mỗi lần tạo người dùng, 230 µs mỗi lần đổi tên (260 -> 490 và 375 -> 600 µs/dòng trong benchmark một phiên). Chấp nhận vì tạo/đổi tên người dùng hiếm; nhập 100.000 người dùng một lượt thêm khoảng 25 giây. Không dùng `ILIKE '%x%'` (quét toàn bảng).
- **Kết quả (p95, nhóm tìm kiếm chính):** nhóm 26,0 -> 7,3 ms (ngân sách 15), người dùng theo từ cuối 15,2 -> 10,2 ms, từ giữa tên 5-13 ms. Tìm tiền tố thêm khoảng 2 ms (truy vấn đếm). Còn một số liệu vượt: hai từ phổ biến liền nhau (`Văn An`) 16,4 ms. Chi tiết, đường lùi và điểm yếu (từ phổ biến dồn về cuối thứ tự) trong `v2-open-decisions.md` B1.
- **B3, quyết định:** thêm index phủ `audit_events_range_idx ON core.audit_events (occurred_at) INCLUDE (module, action, result)` (547 MB ở 10 triệu sự kiện, 10% bảng và index; ghi audit không khác biệt đo được) và đặt chi phí song song/random_page_cost ở mức hàm cho `stats_audit_range` (migration `202612281310_audit_range_index.sql`). p95: 7 ngày 209 -> 89 ms (150), 30 ngày 390 -> 278 (300), 90 ngày 813 -> 560 (800), 366 ngày 2.531 -> 2.437 (2.500, sát ngưỡng). Chưa cần bảng tổng hợp theo ngày; giữ làm phương án nếu 366 ngày không còn đạt.
- **Lock khi build:** `CREATE INDEX` trên bảng phân vùng giữ SHARE lock các partition (khoảng 20 giây ở 10 triệu sự kiện): chạy migration trong cửa sổ bảo trì, hoặc dựng trước bằng `ON ONLY` + `CONCURRENTLY` từng partition + `ATTACH` (công thức trong header migration; `IF NOT EXISTS` khiến migration không làm gì thêm).
- Sửa kèm: `corebench provision` gọi `plugin_read_apply()` / `plugin_core_api_apply()` sau khi ghi `core.plugins` (sau A2, thiếu bước này mọi hàm `core_api` bị 42501 trong benchmark); fake `testkit.NewDirectory()` tìm theo từ như SQL.
## 2026-12-19 (v2 review R-09): ba tầng đo hiệu năng trong CI
- **Quyết định:** smoke mỗi PR (job `perf-smoke`, Small), nightly Standard (`perf-nightly.yml`, cron + dispatch, artifact 30 ngày), Large trước release (`perf-large.yml`, chỉ `workflow_dispatch`, bắt buộc theo `docs/RELEASING.md`; không có trigger tag, không publish). Dùng lại `tools/core-api-bench`; thêm `corebench check` và `run.sh --check` để một ngân sách vượt, lỗi truy vấn hoặc kết quả khác bản tham chiếu làm hỏng job.
- **Ngân sách smoke** gấp khoảng 5 lần p95 trên máy dev, vì runner 2 vCPU chậm và nhiễu và quy định cấm retry/sleep để che flaky; smoke bắt lỗi lớn (mất chỉ mục, quét bảng), độ chính xác do Standard/Large đảm nhiệm. Ngân sách Standard và Large là ngân sách sản phẩm của spec 8.1, không nới.
- Theo dõi riêng truy vấn tìm cụm từ và audit 366 ngày (xem mục R-09 trong `docs/PERF.md`). Giữ nguyên ngưỡng sản phẩm. Trên runner có ít dung lượng, kiểm tra đĩa trước khi tạo dữ liệu Large.
- Đo số partition thực sự được đọc bằng `auto_explain` trong phiên riêng của database thử nghiệm sau khi đã đo thời gian. Truy vấn audit 30 ngày phải trả dữ liệu và bỏ qua được partition cũ.

## 2026-12-18 (v2 A1, A3, B2; PR-15A): Directory SDK cho plugin trusted, lỗi permission_denied, phân trang đọc trước một dòng
- **A1.** SDK Directory vốn đã kiểm quyền hiệu lực (manifest thu hẹp theo bản duyệt) trước khi truy vấn và trả `*module.PermissionError` (`errors.Is(err, module.ErrPermissionDenied)`), không trả trang rỗng; giữ nguyên SELECT theo manifest và `core.plugin_may_read`. Bổ sung `Deps.Capabilities` (`module.CapabilitySet`): `Has(cap)` và `Require(cap) error` (cùng `PermissionError`), đọc quyền hiệu lực ở mỗi lần gọi nên bản duyệt mới hoặc thu hồi có hiệu lực ngay. Tên quyền là `core_read:<view>` (hằng `module.CapUsersDirectory`, `CapGroupsPublic`, `CapGroupMembers`, `CapUsersPublic`), cờ trần (`notify`, `search`, `personal_data`, `storage`) và `<trường>:<giá trị>` cho các danh sách khác. Chỉ báo cáo, không cấp gì; không đổi manifest, dạng chuẩn hay hash duyệt (`TestPR03_InventoryApprovalHashUnchanged` vẫn đạt). Giá trị zero (module lõi, plugin không phải) không giữ quyền nào. Chưa đưa tên `iam.directory` / `iam.membership` trong ví dụ của quyết định vì chúng không phải tên capability thật; dùng tên `core_read:*`.
- **A3.** Plugin trusted có `Deps.Directory` cùng interface, kiểu, phân trang, quy tắc tìm kiếm và hợp đồng lỗi. Adapter (`pluginiso.DirectorySDK{Direct: true}`, nối trong `Builder.BuildTrusted`) chạy trên pool của plugin trusted (role core) và đọc `core.users`, `core.groups`, `core.group_members` bằng đúng câu truy vấn của các hàm `core_api` (cùng `core.name_fold`, thứ tự, keyset, giới hạn 100/200, bỏ thành viên hết hạn, uuid tìm đúng một dòng). Cổng dòng là quyền `core_read` đã duyệt kiểm ở Go (đối ứng của `core.plugin_may_read`); chưa duyệt thì `permission_denied`. **Không migration, không GRANT mới cho role ứng dụng, không EXECUTE trên `core_api`** (test `noCoreAPI` bắt mọi câu lệnh có chữ `core_api`). Hai thay thế đã loại: cấp EXECUTE cho role app (đổi quyền, bị cấm), gọi qua role plugin (trusted không có role). Giữ nguyên: không trả e-mail (`users_contact` vẫn là `Deps.Users`).
  - Tìm kiếm trực tiếp chạy trong giao dịch với `SET LOCAL enable_seqscan/enable_bitmapscan = off` và câu lệnh không đặt tên, tái hiện cài đặt cấp hàm của `users_search`/`groups_search` (kế hoạch quét chỉ mục theo khoảng). Thêm một truy vấn nhỏ tính khoá tìm đã fold (`core.name_fold`) để kiểm 1..100 ký tự như `core.core_api_search_term`, vì hàm đó bị thu hồi quyền khỏi PUBLIC.
  - **`CoreStats` cho trusted: không làm.** Các hàm thống kê từ chối role core và quyết định cho phép chưa bắt buộc; báo cáo theo actor dùng `Deps.Datasets`.
- **B2.** Mọi trang Directory đọc thêm một dòng (limit+1, không COUNT): `Next` chỉ có khi còn dòng sau trang, không còn trang cuối rỗng. Khi cỡ trang bằng trần SQL (100 người dùng/nhóm, 200 thành viên) chưa thể hỏi n+1 qua hàm `core_api`, nên trang đầy được kèm một truy vấn dò 1 dòng sau dòng cuối (không đổi hàm SQL, không migration). Hợp đồng đổi: trước đây trang đầy luôn có `Next` ("trang kế có thể rỗng"); nay chỉ khi còn dữ liệu. Fake `testkit.Directory` theo cùng quy tắc.

## 2026-12-19 (review B4.1-B4.3): MCP với token khoá scope, tìm kiếm theo scope, phục hồi panic của công cụ
- **B4.2 (tái hiện):** `rbac.check` từ chối mọi kiểm tra toàn hệ thống (`scope == nil`) của token có `ScopeID`, nên `Check("mcp:connect", nil)` trả 403 cho mọi token khoá scope, dù `POST /me/api-tokens` cho tạo token đó (kiểm `Check(perm, scope)`). **Quyết định:** kiểm `mcp:connect` ở nơi token hoạt động: toàn hệ thống với token không khoá scope, tại scope của token với token khoá scope (đúng phép kiểm lúc cấp token). Token chỉ lưu `scope_module` + `scope_id`, nên thêm `rbac.Service.TokenScope` dựng lại `ScopeRef` đầy đủ bằng cách hỏi các ScopeProvider của module; không thấy hoặc thấy ở hai kind thì từ chối (fail closed). Đã loại: `HasAnyScopePermission` (rộng hơn: cho người chỉ giữ `mcp:connect` ở một scope bất kỳ kết nối bằng token không khoá scope).
- **Phạm vi từng công cụ không rộng hơn REST:** `webkit_me` như `GET /me`; dataset qua Dataset service (đã áp token); công cụ plugin vẫn kiểm `Check(perm, nil)` vì `MCPTool.Call` không nhận scope, nên token khoá scope không thấy công cụ plugin (hẹp hơn, an toàn; mở rộng cần hợp đồng `MCPTool` có scope).
- **B4.3:** MCP gọi thẳng `SearchProvider.Search` của mọi provider, nên với token khoá scope các provider không chứng minh được scope (core users/groups dùng "member:manage ở bất kỳ đâu") trả hit ngoài scope. **Quyết định:** `webkit_search` gọi `search.Service.Search` (cùng đường `GET /search`: plugin gate, cô lập panic, timeout, sắp xếp, trần 20); token khoá scope truyền scope của token, nên chỉ `ScopedSearchProvider.SearchIn` được hỏi và bị giới hạn trong scope đó (bằng `GET /search?scope=<scope token>`). Test `TestB43_SearchStaysInTokenScope`.
- **B4.1:** mỗi lần gọi công cụ chạy trong `recover`: panic thành kết quả lỗi `Tool execution failed` của riêng lần gọi đó, log kèm stack (plugin: `PanicReporter.RecordPanic(kind="mcp")`, breaker), audit `mcp.tool_call` `failure` + trường `panic` (thêm vào allowlist). Lần gọi sau vẫn chạy. Test `TestB41_ToolPanicIsRecovered`.

## 2026-12-18 (v2 PR-15E, review §5.1, A7): Quyền hàm `core_api` theo chữ ký đầy đủ
- **Vấn đề:** `core.core_api_function_capability` ánh xạ **tên** hàm sang capability; `plugin_core_api_allowed`/`plugin_core_api_apply` so `pg_proc.proname`. Một overload thêm sau trong `core_api` (khác danh sách tham số, có thể khác ngữ nghĩa dữ liệu) sẽ tự thừa hưởng EXECUTE của tên trùng mà không qua catalog hay duyệt. Đường provisioning (`GRANT ... ON FUNCTION <SQLSignature>`) vốn đã theo chữ ký; lỗ nằm ở đường apply/verify chạy sau mỗi lần duyệt và khởi động.
- **Quyết định:** mọi GRANT/REVOKE EXECUTE và mọi kiểm catalog ↔ DB nhận diện hàm bằng chữ ký đầy đủ (schema, tên, kiểu tham số), giải thành oid bằng `to_regprocedure` với `search_path = pg_catalog`. Migration mới `202612281400_core_api_function_signatures.sql`: `core.core_api_function_grants()` (chữ ký theo cách viết `SQLSignature` của catalog → oid → capability), `core.core_api_unexpected_functions()`; `plugin_core_api_allowed` trả view theo tên và hàm theo chữ ký; `plugin_core_api_apply` cấp đúng oid đó, thu EXECUTE của role plugin và PUBLIC trên mọi hàm `core_api` khác; bỏ `core_api_function_capability(text)` (Down khôi phục). Không sửa migration đã phát hành.
- **Overload không khai báo:** không bao giờ được cấp, mất quyền PUBLIC/role ở lần apply kế; `pluginiso.verifyCoreAPI` báo `undeclared overload` nên migrate job fail; apply chỉ `RAISE WARNING` (nếu raise lỗi thì các lệnh REVOKE ở trên bị rollback và overload giữ EXECUTE mặc định của PUBLIC). Test catalog fail. Hàm cùng tên ở schema khác không bao giờ được xét.
- **Không đổi quyền hiện có:** ánh xạ giống hệt 202612271100 (mỗi tên một hàm), nên mọi role plugin giữ đúng quyền: không mất bản duyệt, không rộng thêm. Bằng chứng `TestPR15E_UpgradeKeepsPrivileges`: DB migrate tới bản trước, 5 role ở các tình huống duyệt khác nhau, dump ACL + quyền hiệu lực trên `core`/`core_api` trước và sau migration (và sau một lần apply nữa, 0 lệnh) giống hệt.
- **A7, phía DB:** capability của hàm là mục `core_read` đã duyệt (nguồn của alias `reporting.*.aggregate`, PR-15C), không phải sự tồn tại của view; đổi/bỏ view sau này không đổi ai được gọi `stats_*_range`. Không DROP VIEW. `TestPR15E_LogicalCapabilityGrantsExactly`: mỗi alias cấp đúng view + chữ ký hàm đọc của nó, không rộng hơn.
- **Đổi kỳ vọng test có chủ đích:** `TestCoreAPICatalogGrantsMatchSQL` và `TestPR05_LifecycleMatrix` so `plugin_core_api_allowed` với view theo tên + hàm theo `SQLSignature`.

## 2026-12-19 (v2 review B2.1-B2.3): Privacy đóng khi lỗi, role ẩn danh tối thiểu
- **B2.1 (tái hiện):** không có `WEBKIT_DB_PRIVACY_URL`, job `privacy.anonymize_audit_pii` cập nhật `core.audit_pii` bằng login của app. Với `webkit_app` thì job hỏng vĩnh viễn (role này không có UPDATE trên audit); với login rộng hơn thì audit_pii bị sửa bằng quyền vượt spec 7.3. **Quyết định:** giữ fallback (compose, test và triển khai một login không cấu hình URL riêng) nhưng giao dịch scrub chạy `SET LOCAL ROLE webkit_privacy` trước mọi câu lệnh; login không phải thành viên role thì job báo lỗi chỉ rõ cần `WEBKIT_DB_PRIVACY_URL` hoặc `GRANT webkit_privacy TO <login app>`. Không cấp thêm quyền, không migration. Có `WEBKIT_DB_PRIVACY_URL` thì không `SET ROLE` (login đó vốn là role privacy). Test `TestB2_1_AuditPIIScrubRunsAsPrivacyRole` (trigger kiểm `current_user`).
- **B2.2 (tái hiện):** lỗi đọc phiên bản thông báo cho request đi qua; lỗi đọc xác nhận trả nhầm `privacy_notice_required`. **Quyết định:** cả hai trả 503 `unavailable` (mã có sẵn, `Retry-After: 1`), handler không chạy. Không đổi contract: mã và status đã có trong spec. Áp dụng cả cho cổng MCP (`SetPrivacyGate`).
- **B2.3 (tái hiện):** scrub audit_pii không trong giao dịch (lỗi giữa chừng để lại một phần đã scrub) và bỏ qua lỗi `CompleteAnonymizationRequests`; `AnonymizeCopy` bỏ qua lỗi từng bước và báo thành công; `:anonymize` bỏ qua lỗi các bước phụ và không ghi audit khi thất bại. **Quyết định:** scrub một giao dịch (all-or-nothing, job thử lại; scrub idempotent theo `anonymized_at IS NULL`), lỗi hoàn tất trả về; `AnonymizeCopy` một giao dịch, lỗi thì rollback và trả lỗi; `:anonymize` trả lỗi mọi bước, và lỗi không phải 4xx được ghi audit `privacy.anonymize` `result=failure` trong giao dịch riêng (`context.WithoutCancel`). Test `TestB2_3_*`.

## 2026-12-18 (v2 review R-05, D1/D2): Khoảng nửa mở `[from, to)` từ báo cáo tới audit
- **D1 (tái hiện):** drill-down của dòng có chiều ngày thay khoảng của báo cáo bằng cả ngày UTC. Nay là giao của bucket và `[start_at, end_at)` của kết quả; bucket nằm ngoài khoảng thì dòng không có link.
- **D2:** cận trên bao gồm (`occurred_before`, `<=`) buộc UI viết `23:59:59` (ngày chọn) hoặc `.999999Z` (drill-down): ngày chọn mất sự kiện trong giây cuối. Cột `occurred_at` là microsecond nên `.9999995` ns không tồn tại trong DB (không tái hiện được theo mô tả; lỗi thật là giây cuối của ngày chọn và sự lệch bao gồm/loại trừ).
- **Quyết định:** thêm tham số cộng thêm `occurred_until` (loại trừ; không dùng chung `occurred_before`, 400 nếu cả hai). Server quy về cận bao gồm tương đương trên microsecond nên con trỏ phân trang, hash lọc, giới hạn 92 ngày giữ nguyên. `occurred_before` không đổi. UI luôn gửi `occurred_until`; `to` dạng ngày = 00:00 ngày địa phương kế tiếp; `to` dạng instant = cận loại trừ, riêng link cũ kết thúc `.999999Z` (khi đó là bao gồm) được hiểu là +1 microsecond nên cùng tập sự kiện.

## 2026-12-19 (v2 review 2, A2/A3): lỗi bị nuốt và PATCH tuỳ chọn thông báo nguyên tử
- **A2.1 (`loadRole` khi xoá binding):** chọn **trả lỗi**. Bỏ qua lỗi khiến role admin bị coi là thường và bỏ thu hồi phiên; đây là quyết định bảo mật nên fail closed.
- **A2.3 (đếm khi `dry_run`):** chọn **trả lỗi**; số 0 giả làm bản xem trước sai.
- **A2.2 (`Notify.Send`):** chọn **ghi log, không rollback**. Thông báo là phụ so với thay đổi đã audit trong cùng tx. Vì lỗi SQL làm tx bị abort (commit sẽ rollback cả thay đổi), `internal/platform/notifyutil.SendBestEffort` chạy Send trong savepoint, rollback savepoint khi lỗi và log `user_id`, `kind`, `err`. Áp dụng cho `role_bindings` POST và `group.member_added`; các đường khác (jobs, unused tokens) đã trả lỗi nên không đổi.
- **A3:** `savePrefs` đọc mọi loại bằng một câu (`ListNotificationPrefsByTypes`) và ghi bằng một câu (`UpsertNotificationPrefsBatch`, `generate_series` vì sqlc 1.27 không hiểu `unnest` nhiều mảng) trong một transaction; mục trùng loại gộp theo thứ tự như upsert tuần tự. Lỗi đọc không còn lặng lẽ về mặc định. Không đổi OpenAPI. Chưa có test cho lỗi đếm dry_run / `loadRole` vì `Service.DB` là `*pgxpool.Pool` cụ thể, không tiêm được lỗi.

## 2026-12-18 (v2 review R-07/R-08: D3, G1, DX2): gấp khoảng trắng của tên, kiểm đối tượng core_api bị DROP, tra dataset trong DX
- **D3.** Câu truy vấn được gộp khoảng trắng (`\s+` thành một dấu cách) nhưng tên lưu trữ thì không, nên `Nguyễn  Văn` (hai dấu cách) hay tên chứa tab không bao giờ khớp `van an`; `\s` của Postgres lại theo locale (khớp U+2003, không khớp U+00A0) còn Go thì khác. **Quyết định:** một hàm duy nhất gấp cả hai phía: `core.name_fold` (migration mới `202612290300`) gộp lớp ASCII tường minh `[ \t\n\r\f\v]+` thành một dấu cách rồi `btrim`; `core_api_search_term` và adapter trusted gọi thẳng `name_fold`; `moduletest.FoldName` làm đúng như vậy (không dùng `unicode.TrimSpace`). Khoảng trắng Unicode khác (U+00A0) giữ nguyên ở mọi đường. Vì `name_fold` là khoá index nên migration `REINDEX` hai index tên và dựng lại `user_name_words` / `group_name_words`. Test: `TestA3_TrustedDirectoryParity` (so isolated/trusted trên tên nhiều khoảng trắng), `TestD3_FakeDirectoryWhitespace`.
- **G1.** `plugin_core_api_allowed` chỉ liệt kê đối tượng còn tồn tại nên view/hàm bị DROP không bị kiểm tra nào thấy. `verifyCoreAPI` giờ so thêm `core.plugin_grants` (core_read, audit_actions, events_publish, jobs, notify) với `core_api_function_grants()`; thiếu thì báo `dropped view X` / `dropped function sig`. Không cấp thêm quyền nào. Test: `TestG1_VerifyFailsOnDroppedObject`.
- **DX2.** `webkit-plugin context capabilities` và `webkit_capability_lookup` đọc thêm `datasets` và `logical_capabilities` từ `catalog.yaml` (cùng nguồn sinh `capability-catalog.json`). Test: `context.test.mjs`.

## 2026-12-19 (review2 B1): `app.deploy_env` là một enum chuẩn hoá, mọi kiểm tra production đi qua config
- **Vấn đề (tái hiện):** `Config.IsProduction()` chỉ khớp đúng `production`, nên `deploy_env: prod` hoặc `Production` bỏ qua `sslmode=verify-full`, `WEBKIT_KEYS_PAGE_TOKEN` và `rediss://`, trong khi audit (đọc thẳng `WEBKIT_APP_DEPLOY_ENV`), `anonymize-copy` và `pluginiso` tự chuẩn hoá theo cách riêng và coi đó là production. Giá trị gõ sai (`prd`, `uat`) được nhận im lặng.
- **Quyết định:** `config.ParseDeployEnv` là nguồn duy nhất: trim + lower-case; enum `production, staging, test, ci, local, development, dev`; `prod` và rỗng → `production` (fail closed). `config.Load` từ chối giá trị khác bằng lỗi tiếng Anh nêu khoá (và biến môi trường nếu có). `App.DeployEnv` luôn giữ giá trị chuẩn. Module hỏi `Config.IsProduction()` / `IsDev()`; code chỉ có chuỗi dùng `config.IsProductionEnv` (giá trị không hợp lệ = production) hoặc `DeployEnv.AllowsDerivedSecrets` (dev, development, local, test, ci). Không module nào đọc `WEBKIT_APP_DEPLOY_ENV` để quyết định production.
- **Không gộp `development`/`local` vào `dev`:** chỉ `dev` cho phép SMTP `tls=none` và IdP `http`; gộp sẽ nới quyền cho cấu hình đang chạy.
- **`Config{}` trống trong test Go** (chưa Load, deploy_env rỗng) vẫn không phải production, giữ quy ước `api.validate_requests` ở trên; audit vẫn coi deploy_env rỗng là production như trước.
- **Helm:** `values.schema.json` dùng enum gồm cả bí danh `prod`; JSON Schema phân biệt hoa thường nên `Production` bị Helm từ chối dù binary chấp nhận. `deploy/helm/check-chart.sh` kiểm cả hai chiều.

## 2026-12-18 (v2 review R-10): nâng cấp, rollback và nhiều replica
- **Bản "đã phát hành" để nâng cấp:** repo chưa có tag, nên test nâng cấp cắt tập migration nhúng theo tên file: schema 1.0 là mọi file trước `202612201000_plugins.sql`, rồi một điểm giữa trước `202612281000_plugin_bootstrap_approval.sql` (plugin và bản duyệt như trước các thay đổi A2). Khi có tag, thêm tập của tag mới nhất vào cùng test thay vì đổi các hằng này.
- **Rollback được hỗ trợ: chỉ image**, với migration mở rộng. Không viết Down cho migration đã phát hành và không hỗ trợ `goose down`; quay về trạng thái cũ là khôi phục sao lưu/PITR. Test chỉ xác nhận Job migrate của bản cũ là no-op trên schema mới; code bản cũ trên schema mới chưa được kiểm, runbook nói rõ.
- **Lỗi thật (tái hiện bằng test trước khi sửa):** hai migrator trên một database treo vĩnh viễn khi migrator giữ khoá chạy `CREATE INDEX CONCURRENTLY`: `INSERT ... ON CONFLICT` chờ khoá của bên chờ là câu lệnh có snapshot, CIC chờ mọi snapshot cũ. Vòng chờ nằm giữa hai session của cùng tiến trình nên Postgres không phát hiện. Sửa trong `migrations.rowLocker`: bên chờ thử khoá theo lần ngắn (`lock_timeout` 200 ms, SQLSTATE 55P03 thì thử tiếp ngay, không ngủ), không giữ snapshot cũ hơn 200 ms. Không đổi thứ tự khoá hay semantics: vẫn một migrator mỗi lần.
- **Plugin `missing` trên một replica:** hành vi hiện có được ghi lại và có test, không đổi. Pod thiếu plugin đánh dấu dòng `missing` cho cả cụm; pod có plugin giữ trạng thái theo kiểm tra khởi động của chính nó, nhưng `core.plugin_may_read` ở phía DB không coi dòng `missing` là `active`, nên plugin đọc view thống kê qua `core_api` bị từ chối tới khi một pod bản mới khởi động lại. Chấp nhận cho rolling update; chưa đổi vì tách trạng thái "đánh dấu bởi pod cũ" khỏi trạng thái thật là thay đổi thiết kế của A2.
- **Workspace volume dùng chung:** các pod cùng `plugins.workspace.deployment` trên một volume chia sẻ thư mục plugin, nên Sweep/Purge của một pod xoá file của pod khác (pod thiếu plugin coi thư mục của nó là không rõ chủ). Mặc định (`/tmp` của pod) không bị. Khuyến nghị một volume mỗi pod; không đổi code.
- **Tài liệu AI:** `docs/ai/` đối chiếu lại với master. `plugins.approval.dev_auto_approve` không có trên master (chỉ trên nhánh `fix/plugin-lifecycle-consistency`, chưa merge), nên không được ghi như đã có; `plugin-lifecycle.md` nói rõ điều đó.

## 2026-12-19 (review2 B3): Quan hệ "kiểm soát service account" là dữ liệu nghiệp vụ, không suy ra từ audit
- **Vấn đề:** luật tự cấp quyền IAM-09 / EXT3 R2-S2 (`checkNotOwnSubject`, POST/PATCH `/role-bindings`) coi một service account là "của mình" khi người gọi là owner hiện tại, **hoặc** có dòng audit `service_account.created` (target là SA) **hoặc** `service_account.token_created` (`changes.service_account_id` là SA), cả hai với `actor_type = 'user'`, `actor_id` = người gọi. Retention tách/xoá partition audit làm mất hai vế sau: người tạo SA hay người đã mint token cho SA tự gán role cho SA đó được (tái hiện: `TestB3_SAControlSurvivesAuditRetention` trên code cũ trả 201 sau khi drop partition).
- **Quyết định:** bảng mới `core.service_account_controllers(service_account_id, user_id, relation ∈ {creator, token_minter}, created_at)`, migration `202612290400`. POST `/service-accounts` ghi `creator`, POST `/service-accounts/{id}/tokens` ghi `token_minter`, trong cùng transaction với SA/token, chỉ khi actor là user có id (đúng điều kiện audit ghi `actor_type='user'` + `actor_id`). `ServiceAccountControlledBy` = owner hiện tại OR dòng trong bảng mới OR điều kiện audit cũ (hợp, union). Vì là hợp nên quyền kiểm soát không bao giờ hẹp hơn trước; retention chỉ làm co nửa audit, còn bảng giữ quan hệ. Nửa audit che cửa sổ rolling deploy: pod bản cũ chạy song song sau migration chỉ ghi audit, nên SA/token tạo trên pod đó vẫn được tính mà không cần chạy lại gì bằng tay. Nửa audit có thể bỏ ở một bản phát hành sau, khi mọi pod đều ghi bảng (backfill đã chép phần audit trước đó).
- **Ngữ nghĩa trước/sau (giữ nguyên):** controlled(user, sa) = `sa.owner_user_id = user` OR user đã tạo sa OR user đã mint token cho sa. Owner là owner **hiện tại** (không lưu vào bảng): chuyển owner thì owner cũ mất quyền kiểm soát (nếu không phải creator/minter), owner mới có. Creator/minter là **vĩnh viễn**: không mất khi chuyển owner, khi token bị thu hồi hay hết hạn. Xoá SA hoặc xoá user thì dòng đi theo (`ON DELETE CASCADE`). Người có `member:manage` nhưng chưa tạo/mint vẫn không "kiểm soát" SA.
- **Backfill:** migration chép đúng các dòng audit mà câu cũ khớp, giới hạn ở SA và user còn tồn tại (câu cũ chỉ được hỏi về SA còn tồn tại, bởi user đã xác thực). `TestB3_BackfillKeepsControl`: DB ở bản trước, nhiều dòng audit (lặp, actor không phải user, system, `service_account_id` rác hoặc viết hoa, sai target_type, SA đã xoá, action khác), so câu cũ và câu mới cho mọi cặp (user, SA): giống hệt; sau đó xoá hết audit, kết quả không đổi.
- **Khác biệt đã biết:** (1) Cấu hình không có `Deps.Audit` (chỉ test) trước đây không bao giờ có creator/minter; nay có, tức là chặt hơn, không rộng hơn. (2) Dòng audit `service_account.*` do code core khác ghi vẫn tạo quyền kiểm soát như trước, nhờ nửa audit (plugin không ghi được các action này). Test `TestEXT3_R2S2_NoSelfGrantViaGroupOrSA`: quan hệ chỉ có trong audit (không có dòng bảng), cả creator lẫn minter, vẫn bị chặn.

## 2026-12-22: review `human_tx` (6731ddc, c4076cc) và seal của storage (6043815)
- **Proof không giới hạn:** `Authz.Check` của host (và cửa sổ nâng quyền) chạy trong Go trước khi ghi proof, chỉ để người bị từ chối không tạo dòng; `core_api.human_require` vẫn là nơi quyết định (kiểm lại dưới khoá). `auth.Service.HumanForPlugin(id, authz)` nhận `Authz` core (nil = từ chối). Proof bị DB từ chối được xoá ngay bằng pool host với `FOR UPDATE SKIP LOCKED`; muốn vậy hàm SQL chỉ khoá proof khi xoá (bước cuối). Proof của lời gọi hợp lệ mà giao dịch rollback vẫn chờ hết hạn 15 giây; job dọn lặp lô 1000 tới khi hết (tối đa 30 giây mỗi lần).
- **Khoá:** chọn khoá nhẹ nhất vẫn chặn thu hồi. Phiên bị thu hồi bằng `DELETE` nên `FOR KEY SHARE` đủ và không chặn `last_seen_at`. Người dùng `FOR SHARE` (không `FOR KEY SHARE`): không phải mọi thay đổi trạng thái đều xoá phiên trong cùng giao dịch, nên cần chặn mọi `UPDATE` của dòng; insert có FK (`KEY SHARE`) vẫn qua. Thành viên nhóm và role binding `FOR SHARE` (cùng mức chặn với `FOR UPDATE` cho thu hồi, nhưng các kiểm tra đồng thời không chờ nhau). Đổi hàm bằng migration mới `202612290504`; `202612290503` chỉ thêm `IF NOT EXISTS` (DB đã chạy không chạy lại; DB chưa chạy có cùng kết quả). Chưa tag nào chứa 6731ddc.
- **Isolation:** chọn từ chối thay vì chỉ ghi tài liệu: `REPEATABLE READ`/`SERIALIZABLE` lấy snapshot trước khi proof được ghi ở kết nối khác, nên không bao giờ thành công; lỗi rõ ràng `auth.ErrHumanTxIsolation` (lỗi lập trình, không phải 403) trước mọi ghi.
- **Lỗi DB:** SQLSTATE 42501 của `human_require` thành `module.ErrPermissionDenied` (vẫn đóng khi lỗi); lỗi khác (deadlock, mạng) giữ nguyên.
- **Audit:** `auth.human_tx_authorized` / `auth.human_tx_denied` ghi sau khi handler trả về (middleware auth), mỗi mục một giao dịch, tối đa 16 mục mỗi request. Không ghi trong lúc giao dịch plugin đang mở: nó có thể giữ khoá chuỗi audit (plugin ghi audit trước `RequireInTx`), một kết nối thứ hai chờ khoá đó sẽ khoá chết với chính request. Không ghi khi chưa xác định được người dùng phiên cookie (bearer, job, thiếu route plugin).
- **Seal:** dòng `sealed` không bao giờ rời namespace nên có giới hạn riêng bằng `max_objects` (không trừ vào số object sống: seal không giữ byte), đếm ở `core.storage_namespaces.sealed` dưới khoá namespace. Seal mới (kể cả khoá chưa tồn tại) ghi audit `storage.object.seal`.

## 2026-12-22: trợ năng web (review 4)
- **Viền control:** token riêng `--wk-control-border` (light `#7b8494`, dark `#6b7686`, >= 3:1 trên bg/surface/subtle) chỉ cho ô nhập, checkbox và `Switch` tắt. Không làm đậm `--wk-border` vì thẻ và đường kẻ không phải ranh giới duy nhất của một control (WCAG 1.4.11 không đòi).
- **`Alert`:** role mặc định theo biến thể (`danger`/`warning` là `alert`, còn lại `status`); `role` do caller truyền vẫn thắng.
## 2026-12-22 (review 4): bỏ mockup HTML và bản docx khỏi repo
- `Mockup giao diện chuẩn webkit.html` (khoảng 8 MB, manifest nén, không diff hay review được) và `Bộ chuẩn khung web webkit 1.docx` (nguồn của `docs/spec.md`) không còn nằm trong cây làm việc. Văn bản chuẩn là `docs/spec.md`; khi mockup và văn bản khác nhau, văn bản đúng (spec.md mục mockup). Đối chiếu giao diện dùng `docs/ui-mockup-notes.md` và `docs/ui-mockup-gap.md`.
- Hai file vẫn còn trong lịch sử git (commit `d9ae689` trở về trước), nên kích thước clone không giảm; không viết lại lịch sử. Các nhắc tới tên file trong `docs/spec.md`, `docs/COMPLIANCE*.md` và `.orch/` là ghi chép lịch sử, giữ nguyên.
## 2026-12-22 (review 4): mã khôi phục MFA lưu bằng HMAC có khoá
- **Vấn đề:** `core.recovery_codes.code_hash` là sha256 không muối của mã ~49,5 bit (10 ký tự trên bảng 31); ai có bản dump DB brute-force offline được mã của mọi người dùng. Ký tự lấy bằng `byte % 31` bị lệch.
- **Khoá:** dùng keyring sẵn có của MFA (`WEBKIT_KEYS_TOTP`, `auth.Config.TOTPKeys`), không thêm secret mới hay biến môi trường mới. Khoá MAC là `HMAC(khoá thô phiên bản v, "webkit-recovery-code-v1")`, nên khoá AES niêm phong secret TOTP không trực tiếp MAC dữ liệu khác (cùng cách `keys.Keyring.Seal` dẫn khoá theo mục đích). Giá trị lưu: `HMAC-SHA256(khoá con, user_id 16 byte || mã chuẩn hoá)`; gắn user id để một dòng chép sang tài khoản khác không dùng được.
- **Xoay khoá:** dòng không ghi phiên bản khoá (không cần migration). Khi kiểm tra, server tính ứng viên dưới mọi phiên bản còn trong keyring cộng sha256 kiểu cũ và gửi một `UPDATE ... WHERE id = (SELECT ... code_hash = ANY(...) LIMIT 1 FOR UPDATE)`, tiêu thụ đúng một dòng. Mã mới dùng phiên bản hiện tại. Bỏ một phiên bản khỏi keyring làm mất mã tạo dưới phiên bản đó, giống secret TOTP niêm phong dưới nó: chỉ bỏ phiên bản cũ sau khi người dùng đã tạo lại mã (hoặc chấp nhận mất).
- **Mã cũ:** sha256 cũ vẫn được chấp nhận, mỗi mã một lần. Không "nâng cấp khi dùng" vì mã đã dùng là hết; không băm lại được các mã còn lại vì không có bản rõ. Dòng cũ biến mất khi được dùng, khi người dùng tạo lại mã, hoặc khi reset MFA. Có thể bỏ nhánh sha256 ở một bản phát hành sau, khi chấp nhận buộc người dùng còn mã cũ tạo lại.
- **Không có keyring** (`TOTPKeys` nil, chỉ có trong test dựng `Config` tay): tạo mã trả lỗi (đóng khi lỗi); kiểm tra chỉ còn nhánh sha256 cũ.
## 2026-12-23 (CQ-01): chính sách lỗi sau side-effect
- **Mặc định là trả lỗi.** Một bước sau side-effect chính cũng trả lỗi cho caller, trừ khi đủ cả ba điều ở mục 2.
- **Được log + metric (không trả lỗi) khi đồng thời:** bước phụ không đổi kết quả nghiệp vụ; side-effect chính đã commit và không hoàn tác được; có đường phục hồi (gửi lại, reconcile). Dùng `besteffort.Do` hoặc `besteffort.Tx` (`go/internal/platform/besteffort`): một dòng Warn (`op`, `err`, thuộc tính) và `webkit_best_effort_failures_total{op}` tăng một lần mỗi lỗi. `op` là hằng trong `platform/metrics/besteffort.go`, không bao giờ lấy từ dữ liệu người dùng (tránh cardinality); op lạ vào nhãn `other`. Thuộc tính chỉ là `user_id`/`kind`, không email, token, tên; helper che địa chỉ email trong nội dung lỗi.
- **Audit của thao tác trả dữ liệu ra ngoài (export) phải fail-closed:** audit chưa ghi được thì không gửi dữ liệu. Nếu dữ liệu đã gửi rồi, log + metric mức Error.
- **`_ =` chỉ hợp lệ** cho `Rollback` sau một lỗi khác, `Close`, và ghi vào `http.ResponseWriter`. Mọi `_ =` khác cần comment lý do (lint ép ở CQ-06).
- **Spam log:** khi SMTP hoặc hàng đợi hỏng, mỗi lỗi là một dòng Warn; giới hạn tần suất làm ở pipeline log, không ở helper. Cảnh báo dựa vào counter.

### Phân loại từng site ghi audit sau side-effect (CQ-03)

| Site | Khi ghi audit lỗi |
|---|---|
| Export dữ liệu cá nhân (`/me/personal-data`) | Fail-closed: 500 `internal` (503 nếu DB quá tải), không gửi bundle |
| CSV đồng bộ (`dataio.WriteSyncCSV`, `Accept: text/csv`) | Ngoại lệ của luật export ở trên, theo quyết định owner (CQ-Q1): vẫn trả file, log + metric `dataio.export_audit` |
| Bật MFA lúc đăng nhập (`ConfirmMFA`) | Factor, mã khôi phục và audit `auth.mfa_enrolled` cùng transaction: lỗi thì factor vẫn chờ, thử lại được |
| Thêm yếu tố MFA (`/me/mfa-factors/{id}:confirm`) | Audit và thông báo bảo mật cùng transaction với yếu tố: lỗi thì yếu tố không được xác nhận |
| Publish `core.audit.recorded` | Một savepoint cho mọi publish của một lần ghi (cả lô), dòng audit vẫn commit; `audit.publish_recorded` |
| Từ chối quyền (guard, handler, batch) | Vẫn trả 403/422; `audit.permission_denied` |
| Đọc hàng loạt (`security.bulk_read`) | `audit.bulk_read` |
| Đăng nhập/MFA thất bại, đăng xuất | `auth.outcome_audit`, `auth.logout_audit` |
| `sso.id_token_invalid` | `sso.id_token_audit` |
| `human_tx` bị từ chối | Giữ log Error sẵn có |

Đánh đổi của forward: lỗi publish **không còn rollback thao tác nghiệp vụ**. SIEM có thể thiếu sự kiện (một lỗi SQL làm mất sự kiện của cả lô trong lần ghi đó), tín hiệu duy nhất là `webkit_best_effort_failures_total{op="audit.publish_recorded"}` (kèm một dòng Warn). Cần đối soát với `core.audit_events` khi counter tăng.

## 2026-12-23: nén response (PRF-03)
- Không dùng gzip middleware on-the-fly cho API (BREACH, export streaming, CPU/RSS); nén ở ingress/CDN, loại trừ route chứa secret; asset tĩnh tiền nén ở build (PRF-04). Chi tiết và danh sách route: `docs/adr/ADR-response-compression.md`.
## 2026-12-23: một nguồn cho bundle budget (PRF-05)
- Gate duy nhất là `web/scripts/check-budget.mjs` (`npm run check:budget`, hằng `BUDGET_KB = 152`, tổng gzip từng file JS trong `index.html`). Bỏ step CI "200 KB" (đo `index-*.js` bằng một gzip gộp, lỏng hơn và trùng lặp). 152 KB là ngưỡng nội bộ chặt hơn spec 9.2 (200 KB), không mâu thuẫn.
- Nâng budget phải kèm mục giải trình trong file này (không đổi lặng lẽ trong CI). `BUNDLE_BUDGET_KB` chỉ để thử cục bộ và bị bỏ qua khi `CI` được đặt.
- Đo lại trên `725e3a8`: 146,69 KB gzip, headroom 5,31 KB (3,5%). Giữ 152 KB (PRF-Q8); tăng headroom là việc của PRF-06.

## 2026-12-23 (ARC-02): tầng ổn định API và đánh dấu Experimental
- **Quyết định (mặc định chờ owner xác nhận, ARC-Q5):** thêm tầng `stable` / `experimental` / `test-support` ([docs/adr/ADR-api-stability-tiers.md](adr/ADR-api-stability-tiers.md)). Bề mặt `human_tx`, `machine_tx` (PR #89) và `CoreStats` mang dòng `// Experimental:` trong doc comment, được liệt kê ở mục "Experimental" của `docs/guides/public-api.md`; test `TestARC02_ExperimentalMarkersMatchDocs` giữ hai bên khớp. Chỉ comment và tài liệu, không đổi chữ ký.

## 2026-12-23 (ARC-01, DOCP-05): một nguồn cho danh sách gói public và tầng
- **Quyết định:** `public` trong `go/internal/apisurface/apisurface_test.go` là nguồn duy nhất (20 gói, mỗi gói có Tier); bảng ở `docs/guides/public-api.md` có cột Tier và phải khớp, README/COMPATIBILITY/module-authoring trỏ về bảng thay vì ghi số. Test `docs_test.go` làm drift thành lỗi. Phân tầng theo mặc định ARC-Q1 (chờ owner xác nhận): `platform/dataset`, `platform/upload` stable; `platform/twophase` experimental; `module/moduletest`, `testkit`, `testkit/contract` test-support. Các dòng cũ trong file này nói "15 gói" là ghi chép lịch sử, giữ nguyên.

## 2026-12-23 (ARC-05): chính sách tiến hoá interface public
- **Quyết định:** mỗi interface export của gói public là `impl:framework` (khung cài đặt, được thêm method ở MINOR) hoặc `impl:user` (downstream cài đặt, không thêm method trong một major) ([docs/adr/ADR-interface-evolution.md](adr/ADR-interface-evolution.md)). Bảng phân loại ở `go/internal/apisurface/kinds_test.go`; test `TestARC05_EveryPublicInterfaceHasAKind` làm interface chưa phân loại thành lỗi. Không đổi chữ ký nào.
- **Lựa chọn phân loại:** khi không chắc chọn `impl:user` (`module.Clock`, `dataset.Querier`, `idempotency.Store`).

## 2026-12-23 (ARC-03): gate chữ ký Go
- **Quyết định:** snapshot chữ ký các gói public (`go/internal/apisurface/testdata/api/`, sinh bằng `make api-surface-update`, chỉ dùng thư viện chuẩn: export data của `go list` và `go/types`) và `tools/apisurface/classify.mjs` trong job `api-breaking`. Bỏ qua gate chỉ khi PR có nhãn `api-break-approved` và thêm mục mới vào file này (ARC-Q4, mặc định).
- **Phạm vi:** `api_coreapi.txt` sinh từ OpenAPI; khi `api/core.openapi.yaml` đổi trong cùng PR (oasdiff đã gate trước đó) thì thay đổi chỉ được báo, không chặn. Snapshot lấy theo linux/amd64, không cgo, không build tag; không ghi tên tham số và comment.
## 2026-12-23 (ARC-07): chính sách trạng thái phát hành
- **Quyết định (mặc định chờ owner xác nhận):** "đã phát hành X" khi và chỉ khi tag `vX` tồn tại trên origin; không tag thì `unreleased`. Giữ `1.0.0` làm version mục tiêu (ARC-Q2 phương án A); coi migration đã chạy ở môi trường nên cấm sửa migration tại chỗ (ARC-Q3). Chi tiết, hệ quả và điều kiện gắn tag: [docs/adr/ADR-release-state.md](adr/ADR-release-state.md) (Status: Proposed).

## 2026-12-23 (DOCP-08): file quản trị dự án và giấy phép
- **LICENSE chờ owner.** Chưa chọn giấy phép, nên không tạo file `LICENSE` (kể cả bản giữ chỗ); README ghi "chưa được cấp phép". `web/packages/*/package.json` giữ `UNLICENSED`. `CODE_OF_CONDUCT.md` chờ quyết định mở mã.
- **Kênh báo lỗ hổng (mặc định chờ owner xác nhận):** GitHub private vulnerability reporting của repo, không dùng email cá nhân. Owner phải bật tính năng này trong Settings → Code security; tại thời điểm viết nó đang tắt.
- **Chưa cam kết SLA** phản hồi hay sửa lỗ hổng; chỉ `master` nhận bản sửa vì chưa có bản phát hành.
## 2026-12-23 (PRF-01): `config.Config.Observability` gains `Pprof`
- **Decision (owner-delegated merge authority):** accept the signature change flagged by the Go API gate. `Observability` is an anonymous struct, so adding the `Pprof bool` field changes the field's type in the snapshot. In practice it is additive: code reading `cfg.Observability.*` keeps compiling; only a composite literal of the anonymous struct type itself would break, and no caller writes one. PR labelled `api-break-approved`.
- **Follow-up:** give `Observability` a named type before the first tag, so later fields are additive for the gate.

## 2026-12-24 (CQ-04 phần còn lại, CQ-06): errcheck `check-blank` ở gói nhạy cảm
- **Phạm vi (mặc định CQ-Q4: siết):** `go/internal/core/(iam|auth|sso|privacy|dataio|me|audit|settings|notify|jobs)/`. `_ =` trên lỗi bị golangci-lint chặn, trừ `Rollback`, `Close` và ghi response. Ngoài phạm vi giữ như trước; lời gọi không kiểm lỗi vẫn bị báo ở mọi nơi. Không dùng `exclude-functions` vì nó bỏ qua cả lời gọi không gán. Ngoại lệ còn lại là `//nolint:errcheck` kèm lý do (không dùng trong `core/auth`).
- **Dữ liệu đã lưu không đọc được:** giá trị dùng để quyết định thì từ chối (phiên: coi như không hợp lệ; liên kết SSO đang chờ: `invalid_state_transition`); GET cài đặt trả giá trị đang được áp dụng (phiên/mật khẩu: phía chặt; khoá khác: mặc định), ghi log và đếm `stored.decode`.
- **Chính sách phiên/mật khẩu không đọc được:** bắt buộc MFA; thời hạn và luật mật khẩu lấy giá trị chặt hơn giữa yaml và mặc định trong mã (idle 30 phút, tuyệt đối 12 giờ, tối thiểu 8/15, giữ kiểm mật khẩu lộ lọt).
- **Sửa qua API:** patch object được gộp lên đúng giá trị GET đang trả khi giá trị lưu không đọc được (phiên/mật khẩu: phía chặt; khoá khác: mặc định), nên patch một phần từ trang System không ghi ra chính sách lỏng hơn; patch không phải object thay thế giá trị; `null` xoá override.
- **Hợp đồng API (api-break-approved):** các schema `Settings*Patch` nhận `null` (xoá giá trị đã lưu). Phía TypeScript, `Settings*PatchSchema` của `@hieunyit/webkit-core` đổi từ `ZodObject` sang `ZodNullable<ZodObject>` (`inactive_lock_days` thành nullable): mã gọi `.shape` cần `.unwrap().shape`. Phía HTTP là nới rộng, không phá vỡ client.
- **Claim nhóm của IdP sai dạng** (không phải mảng chuỗi): không cấp nhóm nào, không lấy phần giải mã được; đăng nhập vẫn tiếp tục như trước để IdP gửi một chuỗi đơn không khoá người dùng.

## 2026-12-24 (S6, owner): thu hồi runner theo quyền manage trên scope
- **Quyết định owner:** giữ nguyên hành vi revoke runner: ai có `<plugin>:manage` trên scope thì thu hồi được mọi runner trong scope đó, không kiểm người sở hữu runner. Lý do: gỡ ngay máy bị lộ hoặc máy của người nghỉ việc mà không cần chủ sở hữu.
- **Cùng đợt:** `core_api.human_require` kiểm thêm `scope_module` của proof bằng plugin gọi (defence in depth, migration `202612290701`, giữ chữ ký).

## 2026-12-24 (N-15): giấy phép MIT
- Owner chọn MIT. Thêm `LICENSE` ở gốc repo; `web/packages/*`, `tools/webkit-plugin`, `tools/create-webkit-app` khai báo `license: "MIT"`; README bỏ dòng "chưa được cấp phép". Thay cho mục "LICENSE chờ owner" ở trên.

## 2026-12-24 (B7-OBS): kiểu có tên cho `Config.Observability`
- **Quyết định owner (api-break-approved):** field `config.Config.Observability` đổi từ struct ẩn danh sang kiểu có tên `config.ObservabilityConfig` (cùng field `Tracing`, `OTLPEndpoint`, `LogLevel`, `Pprof`), trước tag đầu tiên.
- **Tương thích mã nguồn:** hai kiểu gán qua lại được cho nhau (cùng kiểu nền, một phía không có tên); composite literal và truy cập field (`cfg.Observability.Tracing`) giữ nguyên.
- **Chỉ khác ở:** reflection `Type().Name()` (giờ là `ObservabilityConfig`), type assertion hoặc type switch sang struct ẩn danh cũ, và suy luận kiểu của generic (suy ra `ObservabilityConfig`). Gate ARC-03 báo là thay đổi không tương thích, nên cần nhãn.

## 2026-12-25 (COR-14, owner): `config.strict` mặc định `true` trước tag đầu tiên
- **Quyết định owner:** đổi mặc định `config.strict` thành `true` ngay trong bản này (trước tag `v1.0.0`), thay cho kế hoạch "bản major sau". Mọi cảnh báo cấu hình, kể cả `WEBKIT_KEYS_PAGE_TOKEN` ngắn hơn 32 byte, là lỗi khởi động ở mọi môi trường.
- **Đường lùi:** `config.strict: false` (env `WEBKIT_CONFIG_STRICT=false`) giữ hành vi chỉ ghi cảnh báo, dùng tạm trong giai đoạn chuyển. Bản sau có thể bỏ đường lùi này; khi đó ghi lại ở đây và trong CHANGELOG.
- **Dev:** cấu hình đi kèm repo (`docker-compose.yml`, `webkit.yaml`, Helm `values.yaml`) và template của `create-webkit-app` phải qua strict nguyên trạng; test `TestCOR14_*` và `TestCOR07_ShippedConfigsAreQuiet` giữ điều này. Không nới kiểm tra strict để dev chạy được.
- **Field cũ:** xem mục kế tiếp.

## 2026-12-25 (COR-14, owner): xoá `Config.HTTP.MaxBodyBytes` và `Config.Seed.Roles`
- **Quyết định owner:** xoá hai field (thay đổi không additive của `platform/config`, nhãn `api-break-approved`) trước tag `v1.0.0`, để bản 1.x không phải giữ chúng.
- Key `http.max_body_bytes`, `seed.roles` không có tác dụng và vẫn nằm trong danh sách key chết: còn đặt thì vẫn bị báo (lỗi khởi động dưới `config.strict` mặc định). Trong repo không còn chỗ đọc hai field này.

## 2026-12-25 (ARC4-01, owner): gỡ RotateKeys*, NewCodec và các kiểu đi kèm khỏi API public
- **Quyết định owner (api-break-approved):** xoá `webkit.RotateKeys`, `webkit.RotateKeysInput`, `webkit.RotateReport`, `pagination.NewCodec`, `pagination.Codec` và `pagination.Cursor` trước tag `v1.0.0`.
- **Lý do:** chữ ký đòi `*auth.Keyring` và `*keys.Keyring` trong `go/internal`. Downstream không tạo được các giá trị này, còn bản 1.x sẽ phải giữ ba khai báo và đóng băng chữ ký hai kiểu nội bộ.
- **Thay thế:** xoay khoá qua lệnh `rotate-keys` của app (hàm trở thành không export trong `go/webkit`). Page token dùng `Deps.Pages` hoặc `pagination.NewKeysetCodec`, cả hai chỉ nhận kiểu public; không thêm API mới.
- **Kiểu đi kèm:** `RotateReport`, `Codec` và `Cursor` không dùng kiểu nội bộ, nhưng sau khi gỡ các hàm trên thì không còn đường public nào trả về báo cáo hay tạo codec dùng được (zero value của `Codec` panic). Giữ lại là phải mang chúng suốt 1.x.
- **Kiểm:** `go/internal/apisurface/internaltypes_test.go` từ chối kiểu `internal` mới trong chữ ký public.

## 2026-12-25 (API4-01, API4-04): gate oasdiff chặn thật, phản hồi được mở rộng
- **Quyết định:** job `api-breaking` chạy oasdiff với `fail-on: ERR`, không tải spec lên oasdiff.com (`review: false`), và bỏ qua lỗi theo cùng điều kiện với gate chữ ký (nhãn `api-break-approved` + mục mới ở file này).
- **Phản hồi:** thêm trường hoặc giá trị enum chỉ là cảnh báo (`docs/spec.md` đã yêu cầu client chịu được cả hai). Xoá trường phản hồi tuỳ chọn, trường request hay tham số là lỗi (`api/oasdiff-severity.txt`).
- **Chưa làm:** spec của plugin tham chiếu (`plugins/inventory`) chưa qua oasdiff.

## 2026-12-25 (owner): object lồng nhau trong OpenAPI lõi là schema có tên
- **Quyết định owner (api-break-approved):** mọi object khai báo inline trong `api/core.openapi.yaml` (property kiểu object, phần tử mảng là object, nhánh object của `oneOf` với `null`) chuyển thành schema có tên trong `components/schemas`, tham chiếu bằng `$ref`, trước tag `v1.0.0`.
- **Lý do:** oapi-codegen sinh object inline thành struct ẩn danh trong `go/api/coreapi`. Thêm một trường tuỳ chọn vào object đó (thay đổi additive của HTTP) đổi danh tính của struct, nên literal, biến và chữ ký hàm của downstream dùng struct đó không còn biên dịch. Điều này trái với cam kết của gói stable `go/api/coreapi`. Với kiểu có tên, thêm trường chỉ thêm field.
- **HTTP không đổi:** cùng property, `required`, `additionalProperties`, format, ràng buộc và mô tả; `readOnly` và mô tả của property nằm cạnh `$ref`. Ba danh sách cột giống hệt nhau (`DatasetResult.columns`, `ReportSourceResult.columns`, `ReportSourceResult.previous.columns`) dùng chung `DatasetColumn`.
- **Go:** field của model dùng kiểu có tên mới; một số kiểu enum sinh theo tên cha đổi tên theo (ví dụ `DatasetMetricsAggregation` thành `DatasetMetricAggregation`, ba kiểu role của cột gộp thành `DatasetColumnRole`). Danh sách ở CHANGELOG. TypeScript chỉ thêm tên trong `components['schemas']`; kiểu của các trường không đổi.
- **Giữ luật:** `TestGeneratedModelsHaveNoAnonymousStructs` (`go/api/coreapi/named_types_test.go`) thất bại khi model sinh ra còn struct ẩn danh, kèm hướng dẫn đặt tên schema. Đặt tên theo schema cha cộng danh từ số ít (`PluginRoute`, `DatasetMetric`, `JobProgress`).
- **Hằng enum có tiền tố (owner):** `go/api/coreapi/oapi-codegen.yaml` bật `compatibility.always-prefix-enum-values`, nên hằng luôn bắt đầu bằng tên kiểu (`IntegrationPolicyStatusStatusPending`, `ChartTypeBar`). Không có tiền tố, hai enum cùng giá trị (`pending`, `users`) tranh một tên, và oapi-codegen đổi tên hằng của một enum khi enum kia được thêm vào. `TestEnumConstantsCarryTheirTypeName` thất bại khi tuỳ chọn bị bỏ.

## 2026-12-25: số trong `changes` của audit được hash theo dạng PostgreSQL trả về từ `jsonb`
- **Vấn đề:** writer core hash chữ số do Go viết (`1e+21`, `1e3` của `json.Number`), drain plugin hash chữ số PostgreSQL trả về từ `jsonb` (`1000000000000000000000`), còn `VerifyChain` decode mọi số thành `float64`. Ba bên không cùng một chuỗi: sự kiện không bị sửa vẫn báo `event_hash_mismatch` (int vượt 2^53, `1.10`, `1e3`), và entry plugin có float rất lớn hoặc rất nhỏ hỏng entry MAC, bị cách ly như giả mạo và làm ngắt breaker của plugin.
- **Quyết định (đổi đầu vào hash):** `CanonicalJSON` viết mọi số đúng như `numeric::text` của PostgreSQL: bỏ số mũ, giữ scale của literal (`1e3` → `1000`, `1e-7` → `0.0000001`, `1.10` → `1.10`, `12.3400e-1` → `1.23400`), số 0 không có dấu (`0e200000` → `0`). Writer core, entry MAC lúc ghi và lúc drain, hash của drain và `VerifyChain` đều dùng hàm này, nên hash trên đúng chuỗi đọc lại từ `jsonb`.
- **Giới hạn:** số vượt giới hạn `numeric` của PostgreSQL (131072 chữ số phần nguyên, scale 16383) bị từ chối ngay khi ghi, như `jsonb` vẫn từ chối. Một literal ngắn có số mũ lớn nở thành chuỗi dài (`1e131071` thành 128 KiB), nên phần nở thêm bị chặn ở 1024 byte mỗi số và 1 MiB mỗi tài liệu; quá mức thì lần ghi bị từ chối. Mọi `float64` và mọi kiểu số nguyên của Go nằm xa dưới mức này. Chuỗi PostgreSQL trả về không có số mũ, nên hàng đã lưu không bị giới hạn này chặn.
- **Dữ liệu cũ, không cần epoch hay migration:** hàng ghi trước thay đổi này được hash trên chuỗi của writer. Verifier và kiểm tra entry MAC thử dạng chuẩn trước. Chỉ khi dạng chuẩn không khớp mới dựng dạng cũ: từng số được viết lại như Go viết `float64` của nó (`1e+21`), **chỉ khi cách viết đó chuẩn hoá lại đúng bằng số đang lưu**. Số mà `float64` làm tròn hay làm mất scale (`9007199254740993`, `1.10`, `1000000000000000000000.0`) giữ nguyên chuỗi lưu. Vì vậy dạng cũ chỉ là cách viết khác của chính các số đã lưu. Không có hai giá trị lưu khác nhau nào có cùng dạng cũ, nên chấp nhận nó không mở đường sửa số: đổi `9007199254740992` thành `9007199254740993`, hay `1000000000000000000000` thành `1000000000000000000001` hoặc `1000000000000000000000.0`, vẫn bị phát hiện. Mọi hàng trước đây verify được vẫn verify được, kể cả tài liệu trộn float lớn với int lớn hay `1.10`. Không khôi phục được hai trường hợp, vì chuỗi gốc không còn: hàng mà writer đã hash `json.Number` dạng số mũ (`1e3`), và hàng mà writer đã hash một `json.Number` viết thường (`1000000000000000000000`) có float trùng giá trị nhưng viết dạng số mũ trong cùng tài liệu. Cả hai đã báo sai từ trước.
- **Nâng cấp cuốn chiếu:** pod bản cũ vẫn ghi theo dạng cũ. Hash và MAC float của chúng được dạng cũ chấp nhận. Entry do drain bản cũ chain đã được hash trên chuỗi PostgreSQL, tức dạng chuẩn. Chiều ngược lại thì không: verifier của bản cũ không biết dạng chuẩn. Chạy kiểm chuỗi (`GET /audit/verify`) trên pod bản cũ có thể báo `event_hash_mismatch` sai cho hàng mới có float từ 1e21 trở lên hoặc dưới 1e-6. Chỉ chạy kiểm chuỗi khi mọi pod đã lên bản mới ([upgrading.md](vi/guides/upgrading.md#thay-đổi-hành-vi-cần-kiểm)).
- **Phương án bỏ:** epoch theo `seq` (cột hoặc bảng `audit_hash_epoch` mới) cũng tách được hàng cũ khỏi hàng mới. Nhưng epoch cần migration, còn hàng do pod cũ ghi sau epoch trong lúc nâng cấp sẽ báo sai. Hash trên `INSERT … RETURNING changes::text` thì thêm một round trip và không hợp với đường batch.
- **Kiểm:** `TestNumbersInChangesVerifyAfterJSONB` (so với chính PostgreSQL), `TestLegacyHashedNumberEventStillVerifies` (kể cả sửa số trên hàng hash dạng cũ), `TestPluginEntryNumbersSurviveJSONB`, `TestQueuedEntryMACAcrossNumberForms`, `TestLegacyHashInputOnlyWhenExact`, `TestCanonicalNumberExpansionIsBounded`.

## 2026-12-28 (owner): danh tính runner `machine_tx` do core quản lý
- **Vấn đề:** để đăng ký runner, plugin phải nhờ người dùng tạo service account, tạo role chứa `<plugin>:runner` và gán role đó tại scope. Runner còn dừng khi người đăng ký bị vô hiệu hoá. Cách này rườm rà và dễ sai.
- **Quyết định (owner):**
  - Bỏ hẳn đường service account.
  - Credential máy chính là danh tính. Nó mang đúng `<plugin>:runner` tại scope của nó, không cần binding.
  - Ai giữ `<plugin>:manage` đúng scope đó thì được đăng ký và thu hồi runner.
  - Runner vẫn chạy khi người đăng ký bị vô hiệu hoá. Cột `enrolled_by` chỉ để ghi nhận ai đã đăng ký.
  - Runner dừng khi bị thu hồi, khi hết hạn, khi plugin thôi khai báo `<plugin>:runner`, hoặc khi operator tắt plugin hay rút quyền `machine_tx`.
  - Runner id gắn với scope, env và protocol đầu tiên của nó.
- **Đổi API (nhãn `api-break-approved`, owner duyệt):**
  - Go (experimental): `module.EnrollmentIntent` và `module.MachineRef` bỏ `ServiceAccountID`.
  - OpenAPI: `AuditActor.type` thêm giá trị `machine`, kèm schema zod `AuditActorSchema` sinh từ đó. Client nào kiểm enum chặt sẽ gặp giá trị mới này.
- **Migration:** `202612291600` và `202612291601`, chỉ mở rộng (expand). Các cột service account cũ vẫn còn, cho phép NULL và không còn được ghi. Chúng được xoá ở bản sau, khi không còn pod bản cũ nào ghi vào.
- **Kiểm:** `TestManagedRunnerIdentity`, `TestARC09_MachineRequireIgnoresBindings`, `TestARC09_EnrollRevokeMatchesHost`, `TestARC09_MachineAuthSQLMatchesMachineRequire`.
