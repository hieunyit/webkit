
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
- **Thông điệp API chỉ tiếng Anh.** `title`, `detail`, `errors[].message` luôn tiếng Anh và không đổi theo Accept-Language. Catalog mã lỗi chỉ còn title tiếng Anh. `RegisterI18n` vẫn nhận title vi để không vỡ API Go, nhưng không render nữa. UI dịch theo `code` cùng pointer/parameter (danh sách mã: docs/review-ext/O1-codes.md). Không đưa `err.Error()` vào detail/message gửi client: gắn `.WithCause(err)` và/hoặc log.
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
- **ID sai định dạng trên path → 404 not_found** ở mọi handler và ở reqvalidate, ở mọi chế độ. Lý do: spec.txt không quy định, và một id không parse được cũng không trỏ tới đối tượng nào, giống id không tồn tại.
- **Vị trí `dry_run`.**
  - Custom method (POST `:verb`, ví dụ `:archive`) nhận `dry_run: true` trong body, theo spec 1.4.
  - PATCH nhận `?dry_run=true` trên query, vì body PATCH là merge patch của chính đối tượng nên không được chứa trường điều khiển (PATCH /roles).
- **CSV trực tiếp vượt 5.000 dòng trả 413 payload_too_large.** Quyền phụ của biến thể CSV khai bằng `x-csv-permission` (GET /audit-events: `audit:export`) và phải có trong catalog `x-permissions`. Spectral kiểm điều này.
- **Body của thao tác hàng loạt** đi qua decoder chung (`httpx.DecodeBatch`): 415, 413, giới hạn độ sâu, lỗi cú pháp 400. Không áp giới hạn 200 phần tử mỗi mảng ở bước decode, để số id/items vượt mức vẫn là 422 `batch_too_large` của action.
- **`:batchInvite` giữ 201 `{items}`.** Đây là thao tác tạo mới (x-batch-creates), không tác động lên đối tượng có sẵn theo id. Lỗi là 422 validation_failed với pointer `/items/<i>/...` như POST /users, và client cần các User vừa tạo (id, version). BatchResult (200, kết quả theo id có sẵn) không mô tả được việc này.
- **PATCH /role-bindings/{id}:** `expires_at` có ba trạng thái: không gửi là giữ nguyên, `null` là bỏ hạn, thời điểm là đặt hạn mới. `{}` trả binding hiện tại (vẫn kiểm quyền và If-Match).
- **GET /me/permissions:** `scope=<module>.<type>:<id>` như mọi endpoint, dạng cũ `module:type:id` vẫn nhận. Scope trả về là ScopeRef `{module, type, id, name, path?}`, trong đó `name` là `""` khi module không đặt tên.
- **POST /users/{id}:disable không có `dry_run`** (B1; N5 đã gỡ khỏi spec, O1 giữ nguyên). spec.txt 1.4 chỉ bắt buộc `dry_run` cho thao tác có hậu quả rộng như `:move`, `:archive`. `:disable` tác động lên một người dùng: hậu quả (binding, nhóm, quyền sở hữu bị gỡ) xem trước được qua GET /users/{id}/effective-permissions. Handler từ chối trường lạ (422 unknown_field), nên spec và handler khớp nhau. Nếu sau này cần thì thêm `dry_run` vào body theo quy tắc vị trí ở trên.
