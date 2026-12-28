# Nâng cấp webkit

Tài liệu này dành cho người đang chạy webkit từ một commit `master` cũ hơn, hoặc đang duy trì ứng dụng, plugin và script dựa trên nó. Sau khi làm theo, bạn biết phải sửa gì trước khi triển khai bản mới, chạy theo thứ tự nào và quay lại bằng cách nào.

- Các mục dưới đây là thay đổi từ các commit `master` trước bản đầu tiên tới 1.0.0 (mục `[1.0.0]` của [CHANGELOG.md](../../CHANGELOG.md)). Từ sau 1.0.0, mỗi mục ghi version đưa nó vào.
- Nếu commit bạn đang chạy đã có một thay đổi, bỏ qua mục đó. Xem commit bạn đang chạy có gì bằng `git log <commit đang chạy>..<commit mới> -- CHANGELOG.md`.
- Chính sách version và phạm vi nâng cấp được kiểm trong CI: [COMPATIBILITY.md](../COMPATIBILITY.md#nâng-cấp-và-rollback). Vận hành chi tiết: [runbook.md](../runbook.md).

## Checklist trước khi nâng cấp

- [ ] Đã sao lưu database và biết cách khôi phục tới thời điểm ([runbook mục 4](../runbook.md#4-sao-lưu-và-khôi-phục)).
- [ ] Đã có Redis, `WEBKIT_REDIS_URL` trong Secret của app và đường mạng tới Redis ([mục 1](#1-redis-là-bắt-buộc)).
- [ ] Helm: đã có Secret migrate riêng, và `pluginDB.existingSecret` nếu bạn render bằng `helm template` hoặc Argo CD ([mục 2](#2-helm-secret-và-configmap)).
- [ ] `app.deploy_env` là một giá trị hợp lệ; `policies.inactive_lock_days` là `0` hoặc từ `8` ([mục 3](#3-appdeploy_env-chỉ-nhận-giá-trị-trong-danh-sách), [mục 4](#4-policiesinactive_lock_days-là-0-hoặc-từ-8)).
- [ ] Đã chạy `webkit-plugin sync`, commit kết quả, và biết plugin nào cần duyệt ([mục 5](#5-plugin-lần-cài-đầu-cần-được-duyệt), [mục 6](#6-plugin-role-migration-và-giới-hạn-mặc-định)).
- [ ] Đã sửa script gọi `anonymize-copy`, `rotate-keys` và `create-webkit-app` ([mục 7](#7-anonymize-copy-bắt-buộc---confirm-database), [mục 8](#8-rotate-keys-thoát-khác-0-khi-còn-dòng-không-giải-mã-được), [mục 9](#9-create-webkit-app-từ-chối-khi-chưa-có-bản-phát-hành)).
- [ ] Đã sửa code plugin, client API và giao diện dùng các API đã đổi ([mục 10](#10-code-plugin-client-api-và-giao-diện), [mục 14](#14-go-api-platformconfig-xoá-hai-field-đặt-tên-struct-observability), [mục 15](#15-schema-zod-settingspatchschema-nhận-null), [mục 16](#16-go-api-coreapi-object-lồng-nhau-có-kiểu-tên)).
- [ ] Đã kiểm quyền của job ẩn danh audit ([Thay đổi hành vi](#thay-đổi-hành-vi-cần-kiểm)).
- [ ] Bản đang chạy không còn cảnh báo `config <key>:` (thử bằng `WEBKIT_CONFIG_STRICT=true`), vì `config.strict` nay mặc định `true` ([mục 13](#13-configstrict-mặc-định-true)).
- [ ] Code Go của dự án không dùng `webkit.RotateKeys`, `webkit.RotateReport` hay `pagination.Codec` ([mục 14](#14-gỡ-api-xoay-khoá-và-paginationcodec)).

## Thứ tự nâng cấp

1. Chuẩn bị Secret, cấu hình và code theo checklist. Chưa triển khai.
2. **Chạy migration trước, rồi mới triển khai binary mới.** Với Helm, hook `pre-install,pre-upgrade` tự chạy Job `migrate` trước Deployment. Ngoài Helm, chạy `webkit migrate` bằng role migrate (`WEBKIT_DB_MIGRATE_URL`); `migrate.on_start` mặc định là `false`.
3. Triển khai rolling như bình thường. Đọc ngoại lệ về audit của plugin ở [mục 6](#6-plugin-role-migration-và-giới-hạn-mặc-định).
4. Kiểm: `/readyz` trả 200, Job migrate thành công, log không có `invalid config`, plugin ở trạng thái `active` trong System › Plugin.

### Migration cần chú ý

| Migration | Điều cần biết |
|---|---|
| `202612281300`, `202612290300` | Khoá bảng danh bạ trong lúc dựng index. Chọn giờ ít tải. |
| `202612281310` | Index audit: giữ `SHARE` lock trên các partition khoảng 20 giây ở 10 triệu sự kiện. Header của file có cách dựng trước không khoá. |
| `202612281400` | Migrate job báo lỗi nếu có hàm `core_api` nạp chồng chưa khai báo. |
| `202612290505` (`machine_tx`, thử nghiệm) | Phải chạy trước binary mới. File này đã được sửa tại chỗ khi chưa phát hành, và goose không chạy lại migration đã áp dụng: database dev hoặc staging đã chạy bản cũ của file thì tạo lại từ đầu. |
| `202612290506` | Thay thân hàm `core_api.machine_require`, giữ nguyên chữ ký, khoá và lỗi trả về. Chạy sau `202612290505` trong cùng lần `migrate`; không cần thao tác gì thêm. |
| `202612290601` | Thêm cột `tripped_until`, `trip_streak`, `recovered_at` cho cầu dao plugin. |
| `202612290701` | Chỉ thay thân `core_api.human_require` (giữ chữ ký và quyền); an toàn khi rolling deploy. |
| `202612290702` | Chỉ thay thân `core.plugin_approved_list` bằng plpgsql (giữ chữ ký, kết quả, quyền). |
| `202612290703` | `core.machine_tx_proofs` thành UNLOGGED: cần khoá ACCESS EXCLUSIVE ngắn trên bảng nhỏ. Thời gian chờ khoá bị chặn bởi `db.migrate_lock_timeout` (mặc định 5s); giữ timeout này. Nếu lỗi `55P03`, chạy lại. Sau crash hoặc failover bảng rỗng: request máy đang chạy lúc đó bị từ chối. |
| `202612290800` | `ALTER FUNCTION ... SET plan_cache_mode` cho `core_api.stats_logins_range` và `stats_audit_range`; không khoá bảng. |
| `202612290930` | `core_api.machine_require` (action `require`) chỉ khoá dòng credential; thêm trigger `fence_machine_*` trên `core.plugins`, `core.plugin_grants`, `core.permissions`, `core.role_permissions`, `core.role_bindings` để mọi thay đổi làm credential mất hiệu lực khoá dòng credential đó. Giữ chữ ký và lỗi trả về. Thay đổi trạng thái plugin, binding của service account hay quyền `<plugin>:runner` chờ transaction máy đang mở như trước. |
| `202612290931` | `core_api.audit_append` thôi gửi NOTIFY `webkit_audit_pending`. Host cũ vẫn chạy đúng: dòng audit của plugin được nối chuỗi sau commit `Deps.Tx` hoặc trong vòng một giây. |
| `202612291000` | `core.machine_tx_proofs.transaction_id` cho phép NULL (chỉ cho vé request `require`, ràng buộc `CHECK` mới) và thay thân `core_api.machine_require`: nhận thêm vé request mà host ghi cùng câu xác thực, và tự từ chối transaction không phải `READ COMMITTED`. Giữ chữ ký, quyền và lỗi trả về; binary cũ vẫn chạy đúng (vẫn ghi proof gắn transaction id). `ADD CONSTRAINT` cần khoá ACCESS EXCLUSIVE ngắn trên bảng nhỏ, thời gian chờ chặn bởi `db.migrate_lock_timeout`. Hạ cấp xoá các vé đang sống: request máy đang chạy lúc đó bị từ chối. |

Sau PgBouncer: nếu bạn đã cấu hình theo bản cũ của [pgbouncer.md](pgbouncer.md), chạy `ALTER ROLE <app role> RESET plan_cache_mode;` để bỏ `force_custom_plan` trên role của app.

Migration dài: tăng `helm upgrade --timeout` (mặc định 5 phút) và xem `migrate.activeDeadlineSeconds` ([runbook mục 2](../runbook.md#2-triển-khai-và-rollback)).

### `machine_tx` (thử nghiệm): `202612290505` và `202612290506`

Hai migration chạy cùng các migration khác, kể cả khi bạn không dùng `machine_tx`.

- `202612290505` thêm bảng `core.machine_credentials` và `core.machine_tx_proofs`, hàm `core_api.machine_require` và các trigger thu hồi credential. Nó cũng cập nhật `core_api.human_require`: thêm kiểm idle timeout và SQLSTATE `WK401` khi thiếu nâng quyền.
- Binary cũ hơn migration này không tạo credential máy.
- **Không dùng `machine_tx`:** không đặt khoá `tls.*`, `machine_ca.*`; app giữ listener HTTP như trước.
- **Dùng `machine_tx`:** đặt đủ cả bốn khoá `tls.cert_file`, `tls.key_file`, `machine_ca.file`, `machine_ca.key_file` ([tham chiếu cấu hình](../reference/config.md#tls-trực-tiếp-và-ca-máy-thử-nghiệm)), dùng cùng CA ký trên mọi replica, và duyệt capability `machine_tx` cho plugin. Xem [human-transaction-authorization.md](../architecture/human-transaction-authorization.md#machine-enrollment-and-authorization).
- **Hạ cấp schema** qua `202612290505` xoá mọi credential máy; sau khi nâng lại phải ghi danh runner từ đầu.

## Rollback

- **Được hỗ trợ:** chỉ rollback **image** (`helm rollback` hoặc đặt lại `image.tag`), schema giữ ở bản mới. Phạm vi đã kiểm: [runbook mục 2.0b](../runbook.md#20b-nâng-cấp-rollback-và-nhiều-replica).
- **Không hỗ trợ:** `goose down` trên database thật. Phần Down của `202612290505` xoá bảng credential máy. Muốn về trạng thái cũ thì khôi phục từ sao lưu hoặc PITR.
- Giữ các khoá mới trong Secret và cấu hình khi rollback image, trừ khi mục bên dưới nói khác.
- Nâng từ commit cũ hơn các thay đổi plugin ở [mục 6](#6-plugin-role-migration-và-giới-hạn-mặc-định) thì rollback image không đủ: lên kế hoạch khôi phục dữ liệu.

## Thay đổi phá vỡ

Mỗi mục tương ứng với một gạch đầu dòng trong `### Breaking` của CHANGELOG.

### 1. Redis là bắt buộc

- **Trước:** Redis là tuỳ chọn.
- **Sau:** `serve` không khởi động khi thiếu `WEBKIT_REDIS_URL`; `limits.rate_limit_store` mặc định là `redis`. Production dùng `rediss://`.
- **Việc cần làm:** thêm `WEBKIT_REDIS_URL` vào Secret của app, sửa `networkPolicy.egress.redis`, cấp ACL cho user Redis theo [redis.md](redis.md) (hàng đợi việc nền cần thêm các lệnh `x*`).
- **Rollback:** giữ khoá trong Secret; bản cũ không yêu cầu nó.

### 2. Helm: Secret và ConfigMap

- **Trước:** `WEBKIT_DB_MIGRATE_URL` có thể nằm trong Secret của app; chart tự sinh mật khẩu plugin kể cả khi không đọc được cluster.
- **Sau:** URL migrate nằm trong Secret riêng (`secrets.migrateSecret`, mặc định `webkit-migrate-secrets`). Với `helm template` và Argo CD, chart từ chối render nếu không đặt `pluginDB.existingSecret`. Pod app và CronJob mount ConfigMap `<fullname>-app-config`; `<fullname>-config` chỉ còn cho Job migrate.
- **Việc cần làm:**
  1. Tạo Secret migrate **trước** `helm upgrade` ([runbook mục 2.1](../runbook.md#21-nâng-cấp-lên-bản-có-secret-migrate-riêng)), rollout xong mới xoá khoá cũ.
  2. Với `helm template`, đặt `pluginDB.existingSecret` bằng tên Secret mật khẩu plugin đang dùng ([runbook mục 2.1b](../runbook.md#21b-plugin-login-role-riêng-cho-từng-plugin)). Đừng tạo mật khẩu mới.
  3. Sửa công cụ hoặc policy đang tham chiếu `<fullname>-config` cho pod app.
- **Rollback:** `helm rollback` khôi phục chart và values cũ. Nếu đã xoá `WEBKIT_DB_MIGRATE_URL` khỏi Secret cũ mà chart cũ đọc nó ở đó, thêm lại trước.

### 3. `app.deploy_env` chỉ nhận giá trị trong danh sách

- **Trước:** giá trị tự do; một số kiểm tra production chỉ khớp đúng chữ `production`.
- **Sau:** nhận `production` (mặc định, cả khi rỗng), `staging`, `test`, `ci`, `local`, `development`, `dev`; `prod` là bí danh của `production`. Không phân biệt hoa thường. Giá trị khác làm app từ chối khởi động; Helm `values.schema.json` cũng từ chối.
- **Việc cần làm:** sửa giá trị lạ. Nếu đang dùng `prod` hay `Production`, kiểm rằng cấu hình đạt đủ yêu cầu production (`sslmode=verify-full`, `WEBKIT_KEYS_PAGE_TOKEN`, `rediss://`, cookie Secure). Tiền tố Redis mặc định đổi từ `wk:<app>:prod:` thành `wk:<app>:production:`, nên cache và bộ đếm rate limit bắt đầu lại; cập nhật pattern key trong ACL Redis. Muốn giữ tiền tố cũ thì đặt `redis.prefix`.
- **Rollback:** không cần đổi dữ liệu; cache bắt đầu lại một lần nữa.

### 4. `policies.inactive_lock_days` là `0` hoặc từ `8`

- **Trước:** nhận mọi số không âm.
- **Sau:** `0` tắt khoá tự động. Giá trị `1`–`7` trong cấu hình làm app từ chối khởi động; giá trị `1`–`7` đã lưu trong settings được dùng như `8` khi chạy (có cảnh báo trong log). Người dùng chỉ bị khoá sau khi đã được cảnh báo ít nhất 7 ngày.
- **Việc cần làm:** đổi thành `0` hoặc `8` trở lên, ở cả `webkit.yaml`/values và trang Cài đặt.
- **Rollback:** giá trị mới vẫn hợp lệ với bản cũ.

### 5. Plugin: lần cài đầu cần được duyệt

- **Trước:** lần deploy tự duyệt quyền của plugin `isolated` mới.
- **Sau:** chỉ mục khớp trong `plugins.capabilities.json` (`approval_mode: git`) mới được duyệt lúc khởi động. Không có mục khớp, hoặc dùng `approval_mode: ui`, plugin ở `pending_approval` và không có quyền nào tới khi super admin duyệt. Bản duyệt đã có giữ nguyên; plugin `trusted` không đổi.
- **Việc cần làm:** commit `plugins.capabilities.json` khớp manifest, hoặc duyệt trong System › Plugin sau khi deploy. Dev có thể đặt `plugins.approval.dev_auto_approve: true`; production từ chối khởi động với công tắc này.
- **Rollback:** bản duyệt được giữ trong database.

### 6. Plugin: role, migration và giới hạn mặc định

- **Trước:** giới hạn mặc định thấp hơn (50 req/s, pool 2, 32 đồng thời); migration plugin được viết tự do hơn.
- **Sau:**
  - Mỗi plugin `isolated` (mức hiệu lực) đăng nhập bằng role `webkit_plugin_<id>`, kể cả lúc chạy migration; plugin `trusted` vẫn migrate bằng role migrate như module lõi. Migration của plugin `isolated` bị từ chối nếu có `DO`, `EXECUTE`, `$$`, `SECURITY DEFINER`, `GRANT`/`REVOKE`, `SET`/`RESET ROLE`, tham chiếu `core.*`, hoặc annotation goose ngoài `Up`, `Down`, `StatementBegin`, `StatementEnd`, `NO TRANSACTION`.
  - `core_api.audit_append` đổi chữ ký và `core_api.audit_chain_head` bị xoá. Hash duyệt chuyển sang `sha256v2:` (bản duyệt cùng năng lực tự chuyển).
  - `pluginlint` cấm `reflect`, `go/platform/config`, `go/webkit`, `httputil`, `httptest`, `go` trần, và chỉ cho import các gói webkit trong danh sách an toàn. Trong plugin `isolated`, `os.Exit`, `log.Fatal*`, `go` trần và `os/signal` là lỗi của `check`.
  - Giới hạn mặc định theo `tier`; `standard` (mặc định) là pool 4, 64 đồng thời, 500 req/s, burst 1000; `light` là pool 2, 16 đồng thời, 200 req/s, burst 400. Trần `plugins.max_rate_limit` là 5000.
  - Id plugin không được kết thúc bằng `_api`.
- **Việc cần làm:**
  1. Role migrate có `CREATEROLE` và là owner của database; `pg_hba` cho role plugin đăng nhập từ Job migrate.
  2. Đặt `WEBKIT_PLUGIN_<ID>_DB_PASSWORD` (từ 16 ký tự) cho cả Job migrate và pod app. Helm tự sinh, trừ trường hợp ở [mục 2](#2-helm-secret-và-configmap).
  3. Sửa code và migration plugin cho tới khi `webkit-plugin check` đạt, rồi chạy `webkit-plugin sync`.
  4. Plugin cần giới hạn cũ: đặt rõ `limits.db_pool: 2`, `limits.concurrency: 32`, `limits.rate_limit: 50`, `limits.burst: 100` (`tier: light` không trả lại giới hạn cũ). Tính lại ngân sách kết nối Postgres.
- **Trong lúc rolling upgrade:** pod bản cũ ghi audit của plugin sẽ lỗi cho tới khi được thay. Giữ thời gian rollout ngắn.
- **Rollback:** image cũ dùng hàm đã bị xoá, nên rollback image qua thay đổi này không được hỗ trợ.

### 7. `anonymize-copy` bắt buộc `--confirm-database`

- **Trước:** `webkit anonymize-copy`.
- **Sau:**

  ```sh
  webkit anonymize-copy --confirm-database=webkit_staging
  ```

  Tên phải trùng `current_database()`; thiếu hoặc sai thì lệnh thoát khác 0 và không đổi gì. Lệnh cũng thất bại khi login không xoá được `core.audit_plugin_quarantine`, trừ khi có `--allow-quarantine-left`. Khi hook của plugin lỗi, bản sao ở trạng thái `partial` và lệnh thoát khác 0.
- **Việc cần làm:** sửa script; chỉ mở bản sao cho người dùng sau khi lệnh thoát 0 ([runbook mục 4](../runbook.md#4-sao-lưu-và-khôi-phục)).
- **Rollback:** dữ liệu đã ẩn danh không khôi phục được; tạo lại bản sao.

### 8. `rotate-keys` thoát khác 0 khi còn dòng không giải mã được

CHANGELOG ghi mục này dưới `### Changed`, nhưng nó làm hỏng script cũ.

- **Trước:** luôn thoát 0 sau khi in báo cáo.
- **Sau:** thoát khác 0 nếu có dòng không giải mã được, kể cả với `--dry-run`.
- **Việc cần làm:** để script dừng trước bước gỡ khoá cũ. Lỗi thường là do keyring thiếu một phiên bản. Chỉ dùng `--allow-failures` khi bạn đã xem báo cáo và chấp nhận mất các dòng đó. Đọc thêm cảnh báo về mã khôi phục MFA ở [runbook mục 2.2](../runbook.md#22-xoay-khoá).
- **Rollback:** bản cũ không có cờ `--allow-failures`; bỏ cờ khỏi script.

### 9. `create-webkit-app` từ chối khi chưa có bản phát hành

CHANGELOG ghi mục này dưới `### Changed`.

- **Trước:** sinh dự án trỏ tới version chưa tồn tại.
- **Sau:** thoát mã 2 khi chưa có tag và không có `--webkit-path` hay `--webkit-ref`. `--webkit-path` được ghi thành đường dẫn tương đối.
- **Việc cần làm:** chạy từ gốc checkout webkit:

  ```sh
  node tools/create-webkit-app/index.mjs my-app --webkit-path .
  ```

  Khi gói npm chưa phát hành, `--webkit-ref <commit>` chỉ chạy được cùng `--allow-unpublished` (xem bên dưới); `--allow-unpublished` dùng khi bạn tự cung cấp bản phát hành. Cần đường dẫn tuyệt đối thì thêm `--absolute-paths`.
  Kể cả khi đã có tag, chừng nào gói npm chưa phát hành (đang tạm dừng) thì chỉ `--webkit-path` hoặc `--allow-unpublished`
  sinh được dự án.
  `--webkit-ref` chỉ ghim `go.mod`; `web/package.json` vẫn cần các gói npm `@hieunyit/webkit-*` `^1.0.0`. Khi các gói này chưa phát hành, `--webkit-ref` cũng thoát mã 2, trừ khi có `--allow-unpublished` (bạn tự cung cấp gói web).
- **Rollback:** dự án đã sinh không bị ảnh hưởng.

### 10. Code plugin, client API và giao diện

| Thay đổi | Trước | Sau và việc cần làm | Rollback |
|---|---|---|---|
| `Deps.HTTP` | `*http.Client` | `module.HTTPClient`. Nơi cần `*http.Client` (oauth2, SDK) dùng `Deps.HTTP.StdClient()`. | Revert code cùng lúc với phiên bản webkit |
| QueryClient của plugin | Dùng chung cache với lõi | Plugin có QueryClient riêng; `setHooks`, `setCsrfToken`, `getCsrfToken`, `setCachedEtag`, `clearEtagCache` của `useAuth().api` vẫn có trong type nhưng ném `Error` khi gọi (lỗi lúc chạy, không phải lúc biên dịch). Bỏ các chỗ gọi. | Revert code |
| Thao tác lô | `ids` hoặc `filter` | Hành động sửa đối tượng có version nhận `items: [{id, version}]`; gửi `ids`/`filter` nhận 428. Hành động không theo version vẫn nhận `ids` (ví dụ `members:batchAdd`) và từ chối `items`. Trong `webkit-core`, `batchTarget` đổi thành `batchItems`. | Client và server phải cùng phiên bản |
| Component `Alert` | Một `role` cho mọi biến thể | `role="alert"` chỉ với `danger` và `warning`, còn lại là `role="status"`. Sửa test truy vấn theo `role`, hoặc truyền `role`. | Revert code |
| npm scope | `@hieuny` | `@hieunyit`. Sửa `package.json`, import và cấu hình registry, rồi cài lại để cập nhật lockfile. | Revert `package.json` và lockfile |

### 11. `migrate.on_start` mặc định `false`

- **Trước:** app tự chạy migration lúc khởi động.
- **Sau:** chạy `webkit migrate`, hoặc đặt `WEBKIT_MIGRATE_ON_START=true`. Helm vẫn migrate qua Job.
- **Việc cần làm:** thêm bước migrate vào pipeline triển khai ngoài Helm.
- **Rollback:** không cần.

### 12. Plugin inventory chuyển sang `plugins/inventory`

- **Trước:** `examples/inventory`.
- **Sau:** gói Go `.../plugins/inventory/backend`, frontend `@webkit-plugin/inventory`. `inventory.resources` không còn FK sang `core.users` (migration `202612201201`). Production cần `WEBKIT_PLUGIN_INVENTORY_DB_PASSWORD`.
- **Việc cần làm:** sửa import, đặt mật khẩu (Helm tự sinh, trừ trường hợp ở [mục 2](#2-helm-secret-và-configmap)).
- **Rollback:** giữ mật khẩu trong Secret; schema giữ nguyên.

### 13. `config.strict` mặc định `true`

Thông báo trước đây hẹn thay đổi này cho bản major sau; nó có hiệu lực ngay trong bản này.

- **Trước:** cảnh báo cấu hình chỉ được ghi log (`config <key>: ...`), app vẫn khởi động.
- **Sau:** mỗi cảnh báo là lỗi khởi động `invalid config: ...` liệt kê đủ các key: key lạ trong `webkit.yaml`, biến `WEBKIT_*` lạ, giá trị sai kiểu, key không còn tác dụng (`http.max_body_bytes`, `seed.roles`, `observability.tracing.enabled`, `observability.tracing.endpoint`) và `WEBKIT_KEYS_PAGE_TOKEN` ngắn hơn 32 byte, ở mọi môi trường kể cả `dev`. Không bị tính: key và biến thuộc `modules.`, `features.`, `plugins.integrations.`, `sso.providers.`; key không còn tác dụng để giá trị rỗng hoặc 0; key và biến lạ khi `config.warn_unknown: false`. Thông điệp nêu key và dòng `webkit.yaml` hoặc tên env, không in giá trị.
- **Việc cần làm:** trước khi nâng cấp, chạy bản đang dùng với `WEBKIT_CONFIG_STRICT=true` (hoặc đọc các dòng `WARN config ...` trong log), rồi sửa từng key. Key của riêng dự án đặt dưới `modules.<name>`. Đổi `WEBKIT_KEYS_PAGE_TOKEN` ngắn bằng giá trị `openssl rand -base64 32`, theo hệ quả ở [runbook mục 2.2](../runbook.md#22-xoay-khoá). Dự án sinh bằng `create-webkit-app` trước bản này: xoá khối `seed: {roles: ...}` khỏi `webkit.yaml` (key không có tác dụng).
- **Đường lùi tạm thời:** `config.strict: false` (env `WEBKIT_CONFIG_STRICT=false`) trở lại hành vi cũ, chỉ ghi cảnh báo. Đây là lối thoát cho giai đoạn chuyển, không phải cấu hình lâu dài. Ngoại lệ: ở `deploy_env=production`, `WEBKIT_KEYS_PAGE_TOKEN` ngắn hơn 32 byte vẫn làm app từ chối khởi động dù `config.strict` là `false`; thay khoá trước khi nâng cấp.
- **Rollback:** đặt `WEBKIT_CONFIG_STRICT=false` (không áp dụng cho khoá page token ngắn ở production), hoặc quay về binary cũ. Không có dữ liệu bị ảnh hưởng.

### 14. `Idempotency-Key` không còn đoán route cấp secret theo path

- **Trước:** POST có path kết thúc bằng `/tokens`, `/api-tokens`, `/scim-tokens`, `/mfa-factors` hoặc `/recovery-codes:regenerate` không bao giờ được lưu; gửi lại cùng key thì handler chạy lại.
- **Sau:** chỉ `module.NoReplayStore()` quyết định. Route khác với path như trên nay được lưu và phát lại như mọi route. Các route lõi cấp secret đã bật tuỳ chọn.
- **Việc cần làm:** trước khi nâng cấp, rà các route POST của module và plugin có path như trên. Route nào trả secret dùng một lần thì thêm `module.NoReplayStore()`. Nếu tự bọc handler bằng `idempotency.Middleware`, đừng bọc route cấp secret.
- **Rollback:** quay về binary cũ.

### 14. Gỡ API xoay khoá và `pagination.Codec`

- **Trước:** `webkit.RotateKeys`, `webkit.RotateKeysInput` và `pagination.NewCodec` được export nhưng chữ ký đòi kiểu trong `go/internal`, nên code ngoài module webkit không tạo được giá trị để truyền vào. `webkit.RotateReport`, `pagination.Codec` và `pagination.Cursor` chỉ có ích cùng các hàm đó.
- **Sau:** cả sáu không còn trong API public.
- **Việc cần làm:** xoay khoá bằng lệnh `rotate-keys [--dry-run]` của app (không đổi, [runbook mục 2.2](../runbook.md#22-xoay-khoá)). Ký page token trong module bằng `Deps.Pages`, nơi khác bằng `pagination.NewKeysetCodec`. Token của `NewKeysetCodec` khác định dạng với `Codec` cũ.
- **Rollback:** quay về bản code cũ; không có dữ liệu bị ảnh hưởng.
### 14. Go API `platform/config`: xoá hai field, đặt tên struct observability

- **Trước:** `config.Config` có `HTTP.MaxBodyBytes` và `Seed.Roles`; `Config.Observability` là struct ẩn danh.
- **Sau:** hai field bị xoá (khoá tương ứng vốn không có tác dụng; giới hạn body JSON cố định 1 MiB, role không được seed từ cấu hình). `Config.Observability` có kiểu tên `config.ObservabilityConfig`, cùng các field.
- **Việc cần làm:** bỏ các chỗ đọc hai field. Code dùng reflection, type assertion hoặc type switch trên struct observability ẩn danh cần đổi sang `config.ObservabilityConfig`; truy cập field và literal không đổi.
- **Rollback:** revert code cùng lúc với phiên bản webkit.

### 15. Schema zod `Settings*PatchSchema` nhận `null`

- **Trước:** mọi `Settings*PatchSchema` của `@hieunyit/webkit-core` là `ZodObject`.
- **Sau:** schema của từng giá trị (`Brand`, `PasswordPolicy`, `Session`, `Smtp`, `Banner`, `Maintenance`, `Audit`, `Privacy`, `Mcp`) là `ZodNullable<ZodObject>`; `SettingsMessagePatchSchema`, `SettingsCorePatchSchema`, `SettingsPoliciesPatchSchema` và `SettingsPatchSchema` vẫn là `ZodObject`. gửi `null` cho một key của `PATCH /settings` xoá giá trị đã lưu. HTTP chỉ nới rộng.
- **Việc cần làm:** mã TypeScript đọc `.shape` của các schema nullable ở trên đổi thành `.unwrap().shape`; bốn schema còn lại giữ `.shape`.
- **Rollback:** quay về gói cũ. Không có dữ liệu bị ảnh hưởng.

### 16. Go API `coreapi`: object lồng nhau có kiểu tên

- **Trước:** model trong `go/api/coreapi` dùng struct ẩn danh cho object lồng nhau, ví dụ `User.Groups` là `*[]struct{Id Id; Name string}`. Thêm một trường tuỳ chọn vào object đó trong spec làm code Go dùng struct ẩn danh không còn biên dịch.
- **Sau:** mỗi object lồng nhau là schema có tên, field dùng kiểu Go có tên (`User.Groups` là `*[]coreapi.UserGroupRef`, `Job.Progress` là `coreapi.JobProgress`, `Plugin.Routes` là `[]coreapi.PluginRoute`...). Một số kiểu enum đổi tên theo, ví dụ `DatasetMetricsAggregation` thành `DatasetMetricAggregation`, ba kiểu role của cột gộp thành `DatasetColumnRole`. Hằng enum luôn mang tiền tố là tên kiểu, ví dụ `Pending` thành `IntegrationPolicyStatusStatusPending`, `Bar` thành `ChartTypeBar`. Danh sách đầy đủ ở CHANGELOG. HTTP API và kiểu TypeScript của các trường không đổi.
- **Việc cần làm:** thay literal và khai báo struct ẩn danh bằng kiểu có tên, đổi tên kiểu và hằng enum theo CHANGELOG. Trình biên dịch chỉ ra mọi chỗ cần sửa.
- **Rollback:** revert code cùng lúc với phiên bản webkit. Không có dữ liệu bị ảnh hưởng.

## Thay đổi hành vi cần kiểm

Các thay đổi này không nằm trong `### Breaking` nhưng có thể ảnh hưởng tới bản đang chạy.

| Thay đổi | Việc cần làm |
|---|---|
| Job ẩn danh audit chỉ chạy bằng quyền của role `webkit_privacy`. Không đặt `WEBKIT_DB_PRIVACY_URL` thì login của app phải là thành viên role này; nếu không job báo lỗi. `deploy/db-roles.sql` nay cấp quyền này cho `webkit_login`; database đã cài trước đó chưa có. | Đặt `WEBKIT_DB_PRIVACY_URL`, hoặc DBA chạy `GRANT webkit_privacy TO webkit_login WITH INHERIT FALSE, SET TRUE;` (thay bằng tên login của app). |
| Kiểm tra TLS production đọc cấu hình TLS mà driver thực sự dùng, trên `db.url`, `db.migrate_url`, `db.listen_url`. | Mỗi DSN có đúng một `sslmode=verify-full`, không kèm `ssl=true`. |
| Ngoài `deploy_env=dev`, issuer OIDC phải là `https`. | Sửa cấu hình SSO. |
| App kiểm ngân sách kết nối lúc khởi động và từ chối chạy khi vượt `max_connections`. Pool plugin mặc định theo `tier` (`standard` 4, `light` 2), trần 8. | Giảm pool hoặc replica, dùng [PgBouncer](pgbouncer.md), hoặc đặt `db.allow_overcommit: true`. |
| Metric `webkit_db_pool_*` có thêm nhãn `plugin`. | Lọc `{plugin=""}` trong truy vấn chỉ muốn pool lõi. |
| `plugins.workspace.dir` chứa dữ liệu không do webkit tạo làm app từ chối khởi động. | Trỏ tới thư mục riêng. |
| Helm đặt `GOMEMLIMIT` bằng 80% `resources.limits.memory` (409MiB với 512Mi). Tỷ lệ chưa đo dưới tải. | Theo dõi CPU do GC. Đổi bằng `runtime.goMemLimit`, tắt bằng `off`; `GOMEMLIMIT` trong `extraEnv` được giữ. Rollback chart bỏ biến này. |
| Handler job và subscriber event có thể đặt timeout. Mặc định vẫn không có. `jobs.handler_timeout` áp cho mọi handler không tự khai, kể cả job dài của lõi (export, import, dọn dữ liệu); quá hạn thì handler bị huỷ context. | Trước khi đặt, kiểm thời gian chạy thật của các job ([cách chọn](module-authoring.md#timeout-cho-job-và-subscriber)). Bỏ cấu hình để về hành vi cũ. |
| Route cấp secret (`POST /me/api-tokens`, `/me/mfa-factors`, `/me/recovery-codes:regenerate`, `/scim-tokens`, `/service-accounts/{service_account_id}/tokens`): gửi lại cùng `Idempotency-Key` sau khi đã thành công trả 422 `idempotency_key_reused`, không cấp secret mới. | Client retry xử lý mã này; muốn cấp secret khác thì gửi key mới. |
| `GET /me/personal-data` trả 500 và bật hoặc thêm MFA thất bại khi không ghi được audit. | Giám sát đường ghi audit. |
| `Build` dừng khi app có component audit lõi mà `Deps.Audit` bị bọc bởi lớp không chuyển tiếp đủ method. | Wrapper audit phải chuyển tiếp `RecordOutcome` và `RecordDenied`. |
| Đang bảo trì thì super admin vẫn đăng nhập được; có thêm lệnh `webkit maintenance on\|off\|status` ([runbook](../runbook.md)). | Không cần. |
| `human_tx`, `machine_tx`, `CoreStats` là Experimental. | Không dựa vào chúng ổn định qua các bản MINOR ([public-api.md](public-api.md)). |
| Hash audit tính số trong `changes` theo dạng PostgreSQL trả về từ `jsonb` ([DECISIONS](../DECISIONS.md)). Hàng cũ vẫn verify được. Trong lúc nâng cấp cuốn chiếu, kiểm chuỗi chạy trên pod bản cũ có thể báo `event_hash_mismatch` sai cho hàng mới có float từ 1e21 trở lên hoặc dưới 1e-6. Số trong `changes` mà một số mũ lớn làm nở quá 1024 chữ số bị từ chối khi ghi. | Kiểm chuỗi ([`audit-verify`](audit-hash-chain.md#kiểm-chuỗi), hoặc công cụ tự viết) chỉ chạy khi mọi pod đã lên bản mới. |
| Test tích hợp từ chối xoá schema `core`, và `testkit` (`ResetModuleSchema`, `NewWithDB`) từ chối xoá schema module, trên database có tên không giống DB test. | Đổi tên DB test, hoặc đặt `WEBKIT_TEST_ALLOW_DROP=1`. Dùng `WEBKIT_TEST_DB`. |


## Cấu hình khoá và page token

Bản hiện tại không đổi định dạng khoá. Production bắt buộc `WEBKIT_KEYS_PAGE_TOKEN`; ở mọi môi trường, giá trị ngắn hơn 32 byte làm app từ chối khởi động ([mục 13](#13-configstrict-mặc-định-true)); ở production điều này không phụ thuộc `config.strict`. Khoá này không theo keyring: đổi nó làm cursor phân trang và link tải đã ký hết hiệu lực. Cách xoay: [runbook mục 2.2](../runbook.md#22-xoay-khoá).

## Đang mở PR

Các thay đổi sau **chưa merge** khi viết mục này (2026-12-23). Kiểm trạng thái PR trước khi dựa vào chúng.

| PR | Thay đổi dự kiến | Chuẩn bị |
|---|---|---|
| [#121](https://github.com/hieunyit/webkit/pull/121) | Cảnh báo lúc khởi động khi `WEBKIT_KEYS_PAGE_TOKEN` ngắn hơn 32 byte. Từ bản này, khi `config.strict` mặc định `true`, khoá ngắn làm app từ chối khởi động ([mục 13](#13-configstrict-mặc-định-true)). | Dùng `openssl rand -base64 32`. |
| [#122](https://github.com/hieunyit/webkit/pull/122) | Cảnh báo `config <key>: ...` cho key lạ, biến `WEBKIT_*` lạ, giá trị sai kiểu và key không có tác dụng. Tắt cảnh báo key lạ bằng `config.warn_unknown: false`. | Đọc log sau khi nâng cấp và dọn cấu hình. |
| [#126](https://github.com/hieunyit/webkit/pull/126) | `Build` dừng khi `Deps.Audit` bị bọc bởi lớp không chuyển tiếp đủ method. | Wrapper audit phải chuyển tiếp `RecordOutcome` và `RecordDenied`. |
| [#127](https://github.com/hieunyit/webkit/pull/127) | `GET /me/personal-data` và bật MFA thất bại khi không ghi được audit. | Giám sát đường ghi audit. |
| [#136](https://github.com/hieunyit/webkit/pull/136) | Super admin đăng nhập được khi đang bảo trì; thêm `webkit maintenance on\|off\|status`. | Không cần. |
Bản hiện tại không đổi định dạng khoá. Production bắt buộc `WEBKIT_KEYS_PAGE_TOKEN`; ở mọi môi trường, giá trị ngắn hơn 32 byte làm app từ chối khởi động ([mục 13](#13-configstrict-mặc-định-true)). Khoá này không theo keyring: đổi nó làm cursor phân trang và link tải đã ký hết hiệu lực. Cách xoay: [runbook mục 2.2](../runbook.md#22-xoay-khoá).
