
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
- **Spec sai lệch phát hiện khi bật enforce cho toàn bộ test Go và e2e thật:** xem docs/progress/M5.md (mục "Sửa lệch spec").
- **Kiểm response chỉ trong test** (`go/testkit/contract`), không đưa vào production: tốn bằng hoặc hơn bước kiểm request ở mỗi response, và lỗi response là lỗi của server, test bắt được.
- **Zod sinh từ spec.** Bộ chuyển đổi nhỏ trong repo (`web/scripts/openapi-zod.mjs`, chạy trong `gen:api`/`check:api`) thay vì openapi-zod-client (chỉ sinh zod v3, không còn bảo trì) hay orval (cây phụ thuộc lớn, zod theo operation, không có `strictObject`). Mỗi schema một export bọc `/* @__PURE__ */` để tree-shake; chỉ form import. `SettingsPatch` là record không kiểu nên form cài đặt hệ thống vẫn viết tay.
- **Changelog: `info.x-changelog` trong spec**, không sinh từ git log. Git log của api/*.yaml lẫn thay đổi không ảnh hưởng client (mô tả, ví dụ) và cần lịch sử git đầy đủ lúc build (CI checkout nông, binary build từ tarball thì không có). `x-changelog` nằm cạnh thay đổi trong cùng PR, Spectral `wk-changelog` kiểm (có, mới nhất trước, mục đầu = `info.version`), `MergeOpenAPI` hiển thị thành mục "Changelog" trong `info.description` của /api/docs, gồm changelog lõi và của từng module.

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
