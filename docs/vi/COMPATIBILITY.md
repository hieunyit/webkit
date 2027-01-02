# Ma trận tương thích (webkit 1.0.0)

Mọi giá trị dưới đây lấy từ file trong repo (cột "Nguồn"). Khi đổi các file đó, cập nhật bảng này cùng commit.
"Đã kiểm" là bản CI/dev thực sự chạy; "Hỗ trợ" là phạm vi được cam kết.

## Backend

| Thành phần | Hỗ trợ | Đã kiểm | Nguồn |
|---|---|---|---|
| Go | ≥ 1.26.0 | 1.26.0 (build server trong CI), 1.27 (`golang:1.27`, `golang:1.27-alpine`) | `go.mod` (`go 1.26.0`, `toolchain go1.27.5`), `Makefile` (`GO_IMG`), `deploy/Dockerfile`, CI `GO_VERSION` |
| golangci-lint | v2.16.0 | v2.16.0 | `Makefile` (`GOLANGCI_VERSION`), CI |
| PostgreSQL | 16 trở lên | 16 (`postgres:16`, `postgres:16-alpine`) | `docker-compose.yml`, CI service, `docs/spec.md` ("PostgreSQL 16+") |
| Extension Postgres | `ltree`, `pg_trgm`, `citext` (contrib) | như trên | `go/internal/migrations/core/202612010000_init.sql` |
| Driver / migration | pgx v5.13, goose v3.30 | | `go.mod` |
| Kiến trúc image | `linux/amd64`, binary tĩnh (`CGO_ENABLED=0`), runtime `distroless/static-debian12:nonroot` | | `deploy/Dockerfile` |

Lưu ý Postgres:
- Migration đầu (`CREATE EXTENSION IF NOT EXISTS ...`) chạy bằng role migrate (`WEBKIT_DB_MIGRATE_URL` trên Helm), nên
  role này cần quyền tạo extension, hoặc DBA tạo sẵn ba extension trước lần cài đầu. DB managed (RDS, Cloud SQL,
  Azure, CloudNativePG) đều có sẵn ba extension contrib này.
- Production bắt buộc `sslmode=verify-full` (`app.deploy_env=production`).
- Chưa kiểm trên Postgres 17/18; chưa có test ma trận nhiều phiên bản trong CI.

## Frontend (npm workspaces `web/`)

| Thành phần | Hỗ trợ | Đã kiểm | Nguồn |
|---|---|---|---|
| Node.js | `^22.22.2 \|\| ^24.15.0 \|\| >=26.0.0` cho workspace `web/` (CLI trong `tools/` khai báo ≥ 20) | 22.22.2 và 24.15.0 (build web và kiểm kiểu trong CI), 26 (CI, `node:26-alpine`) | `web/package.json` `engines` (theo `engines` của `jsdom`, `undici` trong `web/package-lock.json`), CI `NODE_VERSION`, `deploy/Dockerfile` |
| npm | ≥ 7 (workspaces, `lockfileVersion: 3`) | 10.9.7 đi kèm Node 22.22.2, 11.12.1 đi kèm Node 24.15.0, 11.x (Node 26 CI) | `web/package-lock.json` |
| React / React DOM | `^18.3.0 \|\| ^19.0.0` (peer của mọi gói `@hieunyit/webkit-*`) | 19.3.1 (workspace), 18.3.1 (`apps/demo`) | `web/packages/*/package.json`, `web/package-lock.json` |
| `@tanstack/react-query` | `^5.62.7` | 5.108.7 | `web/packages/webkit-app/package.json`, lockfile |
| `@tanstack/react-router` | `^1.93.2` | 1.171.0 | như trên |
| `@tanstack/react-table` | `^8.20.6` | 8.21.3 | `webkit-app`, `webkit-ui` |
| zod | `^4.6.7` | 4.6.7 | `webkit-app`, `webkit-ui` |
| react-hook-form | `^7.54.2` | 7.93.0 | `webkit-app`, `webkit-ui` |
| i18next / react-i18next | `^26.7.2` / `^16.6.6` | 26.7.2 / 16.6.6 | `webkit-core` |
| TypeScript | 5.9.3 (dev, pin) | 5.9.3 | `web/package.json`, lockfile |
| Vite | 6.4.6 (dev, pin) | 6.4.6 | như trên |
| Tailwind CSS | 3.4.19 (dev, pin; preset của ứng dụng) | 3.4.19 | như trên |
| Storybook | 10.6.9 (dev, không có addon-essentials: controls/actions có sẵn trong core) | 10.6.9 | như trên |
| Vitest / Playwright | 4.1.12 / 1.65.1 (dev) | 4.1.12 / 1.65.1 | như trên; Playwright docker `mcr.microsoft.com/playwright:v1.65.1-noble` |

Các gói `@hieunyit/webkit-*` phát hành dạng ESM (`"type": "module"`, `exports` → `dist/`), kèm `.d.ts`.

## Trình duyệt

Bundle build với `target: 'es2022'` (`web/apps/demo/vite.config.ts`, `web/tsconfig.base.json`), không có polyfill.

| Trình duyệt | Tối thiểu (theo ES2022) | Kiểm tự động |
|---|---|---|
| Chrome / Edge | 94+ | Chromium qua Playwright 1.65.1 (`npm run test:e2e`, `test:e2e:real`, axe Storybook) |
| Firefox | 93+ | không |
| Safari (macOS/iOS) | 16.4+ | không |

Passkey (WebAuthn) cần trình duyệt có WebAuthn Level 2; không dùng được thì vẫn đăng nhập bằng mật khẩu + TOTP.
Không hỗ trợ Internet Explorer và trình duyệt không có ES2022.

## Kubernetes / Helm

| Thành phần | Hỗ trợ | Nguồn |
|---|---|---|
| Kubernetes | ≥ 1.26 | `deploy/helm/webkit/Chart.yaml` (`kubeVersion: ">=1.26.0-0"`) |
| Helm | 3.x (chart `apiVersion: v2`); OCI registry cần Helm ≥ 3.8 | `Chart.yaml` |
| API dùng | `apps/v1`, `batch/v1` (Job, CronJob), `policy/v1` (PDB), `networking.k8s.io/v1` (Ingress, NetworkPolicy), `v1` | `deploy/helm/webkit/templates/` |
| Tuỳ chọn | `monitoring.coreos.com/v1` (ServiceMonitor, PrometheusRule): cần Prometheus Operator, bật bằng `metrics.serviceMonitor.enabled`, `metrics.prometheusRule.enabled`; dashboard Grafana bằng `monitoring.grafanaDashboard.enabled` | `values.yaml` |
| Kiểm trong CI | `helm lint --strict`, `helm template` + kubeconform `-strict` | `.github/workflows/ci.yml` |

Chart `webkit` 1.0.0, `appVersion: "1.0.0"`.

## Chính sách version

webkit dùng [SemVer 2.0](https://semver.org/). "Đã phát hành phiên bản X" nghĩa là tồn tại git tag `vX`. Bản đầu tiên là 1.0.0 (tag `v1.0.0`); các cam kết dưới đây có hiệu lực từ tag đó. Có ba thứ được phát hành:

| Sản phẩm | Version | Tag / nơi đặt |
|---|---|---|
| Go module `github.com/hieunyit/webkit` | `vMAJOR.MINOR.PATCH` | git tag `v1.0.0` ở gốc repo (go.mod ở gốc, nên không có tiền tố thư mục) |
| Gói npm `@hieunyit/webkit-core`, `-ui`, `-app`, `-testkit` | cùng một version (`fixed` trong `web/.changeset/config.json`) | quản lý bằng changesets |
| Helm chart `webkit` | `version` của chart; `appVersion` = version image | `deploy/helm/webkit/Chart.yaml` |

- Trong 1.x, Go module và các gói npm **đi cùng MAJOR.MINOR**: `@hieunyit/webkit-* 1.N.x` dùng được với server
  `github.com/hieunyit/webkit v1.N.x`. PATCH có thể lệch nhau (sửa lỗi riêng một phía).
- Gói npm luôn tăng version cùng nhau (một nhóm fixed), kể cả gói không đổi, để người dùng chỉ phải nhớ một số.
- Chart có thể tăng PATCH riêng khi chỉ sửa template; tăng MINOR khi thêm khoá values; `appVersion` theo bản Go.
- Lên MAJOR (`v2`) của Go module nghĩa là đổi import path thành `github.com/hieunyit/webkit/v2` theo quy tắc Go modules.

### Thế nào là thay đổi phá vỡ (cần MAJOR)

- Đổi chữ ký hoặc xoá định danh export trong các gói Go public thuộc tầng Stable và Test-support (bảng ở `docs/vi/guides/public-api.md`); symbol và gói Experimental ở cùng tài liệu được loại trừ (`docs/adr/ADR-api-stability-tiers.md`).
- Thêm method vào interface Go mà downstream cài đặt (`impl:user`). Thêm method vào interface chỉ khung cài đặt
  (`impl:framework`) là thay đổi MINOR; danh sách và quy tắc ở `docs/adr/ADR-interface-evolution.md`.
- Đổi hoặc xoá endpoint, trường, mã lỗi trong `api/core.openapi.yaml`. CI chạy oasdiff `breaking` trên PR và đỏ khi có
  thay đổi phá vỡ; chỉ bỏ qua khi PR có nhãn `api-break-approved` và mục mới trong `docs/DECISIONS.md`.
- **Không** phá vỡ: thêm trường vào phản hồi hoặc thêm giá trị enum. Client của REST API phải bỏ qua trường lạ và chịu được
  giá trị enum lạ (`docs/spec.md`); client sinh kiểu enum đóng hay từ chối trường lạ phải tự nới. CI chỉ cảnh báo các thay
  đổi này (`api/oasdiff-severity.txt`).
- Đổi hoặc xoá export của `@hieunyit/webkit-*`, đổi props bắt buộc của component, bỏ hỗ trợ một major React.
- Migration không chỉ mở rộng (xoá/đổi cột, bảng trong schema `core`). Bản MINOR chỉ có migration mở rộng để
  rollback image an toàn (`docs/vi/runbook.md` mục 2).
- Nâng phiên bản tối thiểu của Go, Postgres, Node, Kubernetes trong bảng trên.

### Nâng cấp và rollback

Các bước cho từng thay đổi phá vỡ: [hướng dẫn nâng cấp](guides/upgrading.md).

| | Cam kết | Đã kiểm |
|---|---|---|
| Nâng cấp | Từ schema tại tag `v1.0.0` lên bản hiện tại, một lần, giữ dữ liệu và bản duyệt plugin | `TestR10_UpgradeFromFirstRelease` (`go/internal/platform/pluginiso/schema_upgrade_test.go`) đi từ một schema cũ hơn, chưa có plugin (mọi migration trước `202612201000_plugins.sql`), lên bản hiện tại, có dừng ở schema đã phát hành trong `v1.0.0`; `TestR10_ReleasedSchemasArePrefixes` báo lỗi khi có migration được thêm với version bằng hoặc thấp hơn một bản đã phát hành. Job CI `rolling-upgrade` chạy server của tag mới nhất rồi nâng lên bản đang xét |
| Rollback image | Chỉ khi bản mới chỉ có migration mở rộng; Job migrate của bản cũ chạy trên schema mới mà không đổi gì | cùng test, bước cuối. CI còn kiểm đọc/ghi nhóm bằng binary cũ sau migration và khi khởi động lại ([runbook mục 2.0b](runbook.md#20b-nâng-cấp-rollback-và-nhiều-replica)) |
| `goose down` | Không hỗ trợ trên database đã phát hành | không |
| Nhiều replica | Migrate đồng thời, thông báo trạng thái plugin, plugin thiếu trên một pod; workspace dùng chung volume chia sẻ thao tác xoá (một volume mỗi pod) | `go/webkit/replicas_test.go`, `go/internal/platform/workspace/shared_volume_test.go`; chi tiết `docs/vi/runbook.md` mục 2.0b |

Schema mà test Go bắt đầu chưa từng được phát hành: tag `v1.0.0` đã gồm `202612201000_plugins.sql` và các migration sau nó. Mỗi schema đã phát hành có trong `r10Releases` (migration core mới nhất và số migration); gắn tag mới thì thêm vào đó.

### Cam kết ổn định API public

Theo `docs/vi/guides/public-api.md`:
- Trong một MAJOR, gói public chỉ **thêm** (tên mới, trường mới, interface tuỳ chọn mới); không đổi chữ ký, không xoá.
  Xoá hoặc đổi phải đánh dấu `// Deprecated:` ít nhất một bản MINOR trước và ghi vào `docs/DECISIONS.md`.
- Mã lỗi `apierr.Code*` / `Field*` và JSON problem+json là hợp đồng API, không đổi trong một MAJOR.
- `go/internal/...` không có cam kết nào, có thể đổi bất kỳ lúc nào.
- `go/api/coreapi` sinh từ `api/core.openapi.yaml`: mọi object lồng nhau (property kiểu object, phần tử mảng là object)
  phải là schema có tên trong `components/schemas`, tham chiếu bằng `$ref`. Nhờ vậy thêm trường tuỳ chọn vào object đó
  chỉ thêm field vào kiểu Go có tên, không đổi danh tính của struct ẩn danh. Test
  `TestGeneratedModelsHaveNoAnonymousStructs` (`go/api/coreapi`) từ chối struct ẩn danh trong model sinh ra.
- Gói public mới phải khai báo trong `go/internal/apisurface/apisurface_test.go`, `docs/vi/guides/public-api.md` và
  `docs/DECISIONS.md`.
- Với npm: chỉ những gì export từ entry của mỗi gói (`src/index.ts`, `src/index.tsx` với testkit) là public; import sâu vào `dist/...` không được cam kết.
