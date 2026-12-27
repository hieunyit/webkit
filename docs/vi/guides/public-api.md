# Public Go API của webkit

Module Go: `github.com/hieunyit/webkit`. App và module nghiệp vụ ở downstream **chỉ** được import các gói dưới đây.
Mọi gói khác nằm trong `go/internal/...`; quy tắc `internal` của Go chặn import từ ngoài cây `go/` (kể cả `examples/`,
`cmd/` và project sinh bởi `create-webkit-app`).

## Danh sách gói public

Tham chiếu chi tiết từng gói: [docs/reference/go](../reference/go/README.md).

Cột **Tier** là nguồn tầng ổn định ([ADR](../../adr/ADR-api-stability-tiers.md); symbol Experimental trong gói `stable` xem mục Experimental bên dưới): `stable` (mặc định, áp dụng đủ cam kết bên dưới), `experimental` (có thể đổi ở MINOR), `test-support` (hàm/kiểu export theo SemVer, bản giả có thể thêm method ở MINOR). Danh sách này phải khớp từng dòng với `public` trong `go/internal/apisurface/apisurface_test.go`; số gói không ghi bằng chữ ở nơi khác, hãy trỏ về bảng này.

| Gói | Tier | Dùng cho |
|---|---|---|
| `go/webkit` | stable | `webkit.New(webkit.MustLoadConfig()).Use(mods...).Run()`, `UsePlugin(plugins...)` (plugin drop-in), `PluginFrontendSlots(id, slots...)` (do `webkit-plugin sync` sinh), `PluginGitApprovals(capabilitiesJSON)` (do sync sinh: duyệt theo git) và `PluginProvisionSQL()` (script cho DBA, `migrate --plugin-sql`), CLI, `App.Build/Handler` cho test, `StorageComponent()` (component lưu trữ cho app tự lắp lõi, như testkit) |
| `go/module` | stable | Hợp đồng module: `Module`, `Base`, `Router` (kể cả `Batch`), `Require/Public/Authenticated/Scoped`, `Deps` và interface dịch vụ, `Extensions`, `OpenAPIProvider`, helper ghi (`write.go`), services; plugin: `Plugin`, `PluginManifest`, `Capabilities` (+ `Hash`, `Canonical`, `AllowsRoute`, `AllowsPublicRoute`), `PluginManifest.ApprovalHash` + `ApprovalHashPrefix`, `PublicRoute`, `EgressRule`, `PluginLimits`, `ParseManifest`, `MatchCapability`, `ParseSemverRange`, `IsReservedPluginName`, `SecretReader`, `ErrSecretNotDeclared`, `PluginGoFunc`, `Deps.HTTP/Secrets/Go`, `HTTPClient` + `NewHTTPClient` (kiểu của `Deps.HTTP`), `JobHandler.Obligation`; lưu trữ: `Storage` (`Deps.Storage`), `PutOptions`, `PresignOptions`, `ObjectInfo`, `ObjectPage`, `StorageUsage`, `StorageCapability` (`Capabilities.Storage`), `OrphanCollector` (`Extensions.OrphanCollectors`), `ErrStorage*`/`ErrObjectTooLarge`/`ErrInvalidObjectKey`/`ErrInfected`/`ErrScanUnavailable`; dataset: `DatasetProvider`, `DatasetRegistry` (`Deps.Datasets`, `Extensions.Datasets`), `DatasetSpec` (+ `Validate`, `Normalize`, `Columns`, `Metric/Dimension/Filter`, `EffectiveMaxRows/EffectiveTimeout`), `DatasetMetric/Dimension/Filter/Query/FilterValue/Order/Column/Result`, `DatasetQueryError`, `DatasetFieldType`/`DatasetAggregation` constants, `Filter*`, `Dataset*` limits, `NormalizeDatasetValue`, `Capabilities.Datasets/DatasetsRead`; cách ly: `PluginManifest.Isolation/ApprovalMode/Tier` (+ `EffectiveIsolation/EffectiveApprovalMode/EffectiveTier`), hằng `Isolation*`, `Approval*`, `Tier*`, `Capabilities.PluginRead/Exports/CoreReferences`, `PluginReadTarget`; thư mục tạm: `Workspace` (`Deps.Workspace`), `WorkspaceEntry`, `WorkspaceUsage`, `ErrWorkspacePath/Quota/Closed` |
| `go/platform/batch` | stable | Thao tác hàng loạt `POST /<collection>:batch<Action>`: `Handler(Spec)`, `Mode` (`AllOrNothing`/`PerItem`), `MaxItems`, `FilterFunc`, `AfterCommit`, `ID`, `TooLarge`; đăng ký bằng `Router.Batch` (xem bulk-actions.md) |
| `go/platform/config` | stable | `config.Config` (tham số của `webkit.New`), section cấu hình module |
| `go/platform/db` | stable | `Connect`, `WithTx`, `Tx`, `IsNoRows`, `IsUniqueViolation`, `NewID` |
| `go/platform/errors` (bí danh `apierr`) | stable | Lỗi problem+json: mã ổn định dành cho module, `New/Register/RegisterI18n`, `Validation/Field/Param`, `NotFound`, `AlreadyExists`, `ETagMismatch`... (facade) |
| `go/platform/httpx` | stable | `Decode`, `DecodeOptional`, `DecodeMergePatch`, `JSON`, `Created`, `NoContent`, `Fail`, `RequireActor`, `ValidateLabels`, `ValidateURL` (facade) |
| `go/platform/validate` | stable | Validate struct tag → 422 |
| `go/platform/crud` | stable | `Apply` (merge-patch), `Diff`, `ImportKind` |
| `go/platform/etag` | stable | `If-Match` / `ETag` |
| `go/platform/query` | stable | `Schema`, `FieldSpec`, `SortTerm` (allowlist lọc/sắp xếp) |
| `go/platform/dataset` | stable | SQL của một `module.DatasetProvider`: `Source` (ánh xạ chỉ số/chiều/bộ lọc sang biểu thức SQL tin cậy; `MinCount` bỏ các nhóm có ít dòng hơn ngưỡng), `Build`, `Run`, `Querier`; mọi giá trị người dùng là tham số bind (docs/en/guides/reporting.md) |
| `go/platform/pagination` | stable | `ServeList`, `RunList`, `Page`, page token |
| `go/platform/idempotency` | stable | Middleware `Idempotency-Key` (dùng trong test/app tự lắp) |
| `go/platform/upload` | stable | Nhận file từ multipart/form-data theo luồng (stream): `Store`, `Receive`, `Options` (giới hạn dung lượng, allowlist MIME đoán từ magic bytes, `Scan`), `Sniff`, `SanitizeFilename`, `Problem`, `Images`, `Documents` |
| `go/platform/twophase` | experimental | Thao tác hai pha pending → committed có idempotency key: `Runner` (`Run`, `Abort`, `Reconcile`, `Job`), `Handler`, `Op`, `Schema` (DDL của bảng trong schema riêng của module) |
| `go/module/moduletest` | test-support | Bộ giả lập nhẹ để unit test plugin không cần DB: `New(t)` (Kit: `Directory`, `Capabilities`, `Datasets`, `Workspace`, `Integrations`, `Config`, `Clock`, `Stats`; `Deps()`), `NewDirectory`, `NewCapabilities`, `NewDatasets`, `NewWorkspace`, `NewIntegrations`, `NewConfig`, `NewClock`, `CoreStats`, `FoldName` |
| `go/testkit` | test-support | Test module: `testkit.New/NewWithDB`, `AuditCore`; integration test với DB thật và vòng đời ứng dụng (`NewDirectory`, `CoreStats`, `FoldName` còn là wrapper của `moduletest`) |
| `go/testkit/contract` | test-support | Kiểm tra hợp đồng OpenAPI của module |
| `go/api/coreapi` | stable | Model Go sinh từ `api/core.openapi.yaml` |

`go/platform/errors` và `go/platform/httpx` là **facade**: cùng kiểu (`type Error = ...`) với bản cài đặt ở
`go/internal/platform/{errors,httpx}`, nhưng chỉ export phần module cần. Phần dành riêng cho khung không có ở đây:
`SetBaseURL`, `WithRequestID`, `Public`, `SetRouterFallbacks`, `Gate`, `NotFoundHandler`, `MethodNotAllowedHandler`,
`MapJSONError`, và constructor/mã của lõi (đăng nhập, MFA, CSRF, SSO, `LastSuperAdmin`, `IdPManaged`, idempotency...).
Module vẫn nhận các lỗi đó qua `apierr.As/HasCode` vì kiểu là một.

### Ghi chú về plugin mẫu (không thêm gói public)

- Plugin mẫu `plugins/inventory` chỉ import gói public ở trên (kiểm bằng `webkit-plugin check`, analyzer). Gói của nó
  (`plugins/inventory`, `plugins/inventory/backend`, `.../store`) là code ứng dụng, không phải API của khung.
- `go/platform/idempotency`: không lưu (nên không phát lại) phản hồi 401, 403 và 429, như 5xx. Client gửi lại cùng
  `Idempotency-Key` sau khi xác thực lại (403 `reauthentication_required`) giờ chạy handler thật. Chỉ thêm hành vi, không đổi chữ ký.
- `Deps.Events` của plugin có thêm `SetBatchHandler(name, size, maxAttempts, fn)` (type assertion, như audit forwarder),
  chỉ nhận subscription của chính plugin. `Deps.Users` của plugin khai `core_read: [users_contact]` thì trả cả email.
- Fixture `plugins/_evil` và `plugins/_e2edep` (thư mục bắt đầu bằng `_`) không bao giờ nằm trong bản build: chỉ file
  `*_test.go` hoặc file có build tag `e2e` import chúng.

## Experimental

Chính sách tầng: [docs/adr/ADR-api-stability-tiers.md](../../adr/ADR-api-stability-tiers.md). Symbol dưới đây có dòng
`// Experimental:` trong doc comment, **không** nằm trong cam kết SemVer bên dưới: có thể đổi hoặc xoá ở bản MINOR và phải
ghi vào mục "Experimental" của CHANGELOG. Cho đến khi có tag `v1.0.0` (ADR-release-state) việc thu hẹp cam kết này là
hợp lệ; sau tag, thêm marker mới vào symbol đã stable là thay đổi phá vỡ. Test `go/internal/apisurface/experimental_test.go`
(`go/internal/apisurface/experimental_test.go`) giữ danh sách này khớp với marker trong mã.

- `module.Human`: xác thực lại người dùng cookie trong giao dịch của plugin (`human_tx`)
- `module.HumanFunc`
- `module.HumanIntent`
- `module.HumanRef`
- `module.Deps.Human`
- `module.Capabilities.HumanTx`
- `module.Machines`: kiểm tra credential máy trong giao dịch (`machine_tx`)
- `module.MachineIntent`
- `module.MachineRef`
- `module.EnrollmentIntent`
- `module.EnrollmentRef`
- `module.Deps.Machines`
- `module.Capabilities.MachineTx`
- `module.MachineOnly`
- `module.TransactionalReplay`
- `module.RouteSpec.Machine`
- `module.RouteSpec.TransactionalReplay`
- `module.CoreStats`: thống kê hệ thống không có actor (catalog đã đánh dấu `experimental`)
- `module.Deps.CoreStats`

## Bên trong (`go/internal`, không ổn định)

`go/internal/core/*` (auth, iam, rbac, audit, notify, jobs, dataio, search, settings, privacy, sso, me, system và
`store` sqlc), `go/internal/migrations`, `go/internal/plugins` (registry, gate, cách ly lỗi, API /plugins của plugin),
`go/internal/platform/*` (plugingate, pluginiso, csvlist, keys, log, longop, mail, metrics,
middleware, ops, otel, ratelimit, bản cài đặt errors/httpx), `go/internal/cmd/hashpw` (công cụ perf).
Lõi được cài qua `webkit.New(...)`; module dùng lõi qua interface trong `module.Deps`, không import trực tiếp.

## Cam kết ổn định

- Trong một bản major, gói public chỉ **thêm** (tên mới, trường mới, interface tuỳ chọn mới); không đổi chữ ký, không xoá.
  Xoá/đổi phải deprecate (`// Deprecated:`) ít nhất một bản minor trước và ghi vào `docs/DECISIONS.md`.
- Mã lỗi `apierr.Code*` / `Field*` và JSON của problem+json là hợp đồng API, không đổi trong bản major.
- Interface export có một trong hai loại ([ADR](../../adr/ADR-interface-evolution.md), nguồn:
  `go/internal/apisurface/kinds_test.go`): `impl:framework` (chỉ khung cài đặt, ví dụ `module.Machines`, `module.Router`;
  được thêm method ở MINOR) và `impl:user` (downstream cài đặt, ví dụ `module.Module`; không bao giờ thêm method trong
  một major, mở rộng bằng interface tuỳ chọn). Code downstream không tự cài interface `impl:framework`, trừ qua fake của
  `moduletest`/`testkit` hoặc bằng cách nhúng interface đó.
- `go/internal/...` có thể đổi bất kỳ lúc nào, không báo trước.
- Chữ ký export của mọi gói public được chụp ở `go/internal/apisurface/testdata/api/`. Đổi API thì chạy
  `make api-surface-update` và commit snapshot (`go test` đỏ khi lệch). Job CI `api-breaking` so snapshot với nhánh
  đích và từ chối xoá, đổi chữ ký, hoặc thêm method vào interface `impl:user`; ngoại lệ cần cả nhãn PR
  `api-break-approved` lẫn mục mới trong `docs/DECISIONS.md`.
- Chữ ký public không được dùng kiểu trong `go/internal` (code ngoài module không tạo được), trừ `errors.Error` và
  `errors.FieldError` mà `go/platform/errors` xuất lại bằng alias. Test `go/internal/apisurface/internaltypes_test.go` giữ
  điều này.
- Thêm gói public mới là quyết định có chủ đích: cập nhật danh sách trong `go/internal/apisurface/apisurface_test.go`
  (kèm Tier; test trong `apisurface_test.go` fail khi có gói ngoài `internal` chưa khai báo,
  test trong `docs_test.go` fail khi bảng ở file này lệch), file này và `docs/DECISIONS.md`.
