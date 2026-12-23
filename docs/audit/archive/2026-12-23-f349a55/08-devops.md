# 08 — DevOps, Build, Release và Vận hành

Agent: 08-devops (DevOps Automator) · Ngày: 2026-12-23 · Commit: `f349a55` (master) · Tiền tố finding: `OPS`
Chỉ đọc mã nguồn và cấu hình; không sửa file repo, không chạy test, không publish/deploy/push image, không `docker compose`.

## 1. Phạm vi & phương pháp

**Đã đọc:** `.github/workflows/ci.yml` (688 dòng, đọc toàn bộ), `.github/workflows/version-packages.yml`,
`.github/dependabot.yml`, `.github/CODEOWNERS`, `Makefile`, `deploy/Dockerfile`, `.dockerignore`, `.golangci.yml`,
`osv-scanner.toml`, `docker-compose.yml`, `deploy/helm/webkit/{Chart.yaml,values.yaml,templates/*}`,
`deploy/helm/webkit/tests/prometheusrule.test.yaml`, `web/package.json`, `web/eslint.config.js`, `web/packages/*/package.json`,
`CHANGELOG.md` (mục Unreleased), `docs/RELEASING.md`, `docs/COMPATIBILITY.md`, `docs/runbook.md`, `docs/drills.md`,
`git show HEAD:README.md` cùng các tài liệu README liên kết.

**Đã chạy (lệnh được phép, log trong `/tmp/claude-1000/s/543029975273/scratchpad/08-devops/`):**

| Lệnh | Kết quả |
|---|---|
| `docker run golang:1.26 sh -c 'go build ./... && go vet ./...'` | EXIT=0 |
| `gofmt -l go cmd examples plugins` (cùng image) | EXIT=0, không có file lệch format |
| `cd web && npx eslint packages apps tests` (chỉ lint) | EXIT=0; chỉ có cảnh báo deprecated `mode` của `eslint-plugin-boundaries` (không phải lỗi) |
| `git ls-remote --tags origin`, `git tag` | 0 tag ở cả local lẫn origin |

**Không chạy (có chủ đích):** `go test`, `npm test`, `npm run build/typecheck`, `helm lint/template`, `promtool`, `golangci-lint`,
`docker build`, `docker compose`, GitHub Actions. Mọi nhận định về các mục đó dựa trên đọc cấu hình và được đánh dấu
Likely/Unverified.

**Quy ước:** Confirmed = thấy trực tiếp trong file/lệnh; Likely = suy luận chắc từ cơ chế đã biết nhưng chưa chạy;
Unverified = cần chạy để xác nhận.

## 2. Tóm tắt

- Bảo mật CI ở mức tốt: 45 lần `uses:` đều pin theo commit SHA; `permissions: contents: read` mặc định; có gitleaks, gosec,
  govulncheck, OSV-Scanner, npm audit, Trivy, SBOM SPDX, cosign keyless (chỉ khi push tag `v*`), ZAP baseline, schemathesis.
- Image và chart có cấu hình an toàn: base image pin `tag@sha256`, `-trimpath`, `CGO_ENABLED=0`, distroless nonroot;
  Deployment có `runAsNonRoot`, `readOnlyRootFilesystem`, `drop: ALL`, probe, PDB, NetworkPolicy, `maxUnavailable: 0`.
- `gofmt`, `go build`, `go vet` và ESLint sạch ở HEAD (xác nhận bằng lệnh).
- **Chưa có release nào:** không có tag, không có workflow release, `docs/RELEASING.md` ghi "CHƯA KÍCH HOẠT", nhưng
  `CHANGELOG.md` và `Chart.yaml` đã khai báo `1.0.0`. Image mặc định của chart (`ghcr.io/hieunyit/webkit:1.0.0`) chưa từng được build.
- Rollback mới chỉ là quy trình trên giấy: `docs/drills.md` ghi rõ **chưa diễn tập rollback qua migration**, và cụm thử chỉ có 2 bản cùng schema.
- Tự động cập nhật phụ thuộc chỉ có cho Docker và GitHub Actions; Go modules và npm được nâng cấp bằng tay (có chủ đích, ghi trong `dependabot.yml`).
- Một số công cụ CI không pin version (`govulncheck@latest`, `go-licenses@latest`, `pip install schemathesis`, `npx --yes @stoplight/spectral-cli`).
- Developer onboarding có ba lỗi cụ thể: `docker compose up -d` khởi chạy cả service `webkit` (xung đột cổng với bước chạy server trên host);
  `make test` không tới được Postgres trên host qua `localhost`; README không có bước clone.
- Observability được viết đầy đủ (29 alert, Grafana dashboard, ServiceMonitor, OTel) nhưng **đều tắt mặc định** trong Helm values.
- Điểm DevOps đề xuất: **6/10** (xem mục 5).

## 3. Điểm mạnh (có bằng chứng)

1. **Pin action theo SHA, quyền tối thiểu.** `.github/workflows/ci.yml:1-20`: `permissions: contents: read` ở cấp workflow; job cần thêm
   quyền tự khai báo (ví dụ `security-scan` có `security-events: write`). Mọi `uses:` (45 dòng) khớp `@<40-hex>` (kiểm bằng grep).
   `oasdiff-action` dù ghi chú `# main` vẫn được pin SHA.
2. **Dockerfile có kiểm soát tái lập.** `deploy/Dockerfile:1-9` ghi rõ quy trình cập nhật digest; các base image đều có `@sha256`.
   `deploy/Dockerfile` (go-builder): `CGO_ENABLED=0 ... go build -trimpath -ldflags="-s -w -X ..."`. Runtime: `distroless/static-debian12:nonroot`, `USER 65532:65532`.
3. **Helm securityContext và độ sẵn sàng.** `deploy/helm/webkit/values.yaml:37-50` (`runAsNonRoot`, `seccompProfile: RuntimeDefault`,
   `readOnlyRootFilesystem: true`, `capabilities.drop: [ALL]`); `templates/deployment.yaml:10-14` (`maxUnavailable: 0`, `maxSurge: 1`);
   có startup/liveness/readiness probe, PDB, NetworkPolicy, ServiceAccount.
4. **Tách quyền DDL khỏi app.** `ci.yml` job `lint` kiểm `WEBKIT_DB_MIGRATE_URL` không lọt vào Deployment (grep `templates/deployment.yaml`);
   `ci.yml` job `contract-fuzz` chạy app bằng role ít quyền (`deploy/db-roles.sql`). Đây là kiểm thử cấu hình tự động, không chỉ tài liệu.
5. **Kiểm cảnh báo bằng unit test trong CI.** `deploy/helm/promtool.sh` + `deploy/helm/webkit/tests/prometheusrule.test.yaml` chạy trong job `lint`
   (`promtool check rules` và `promtool test rules`). Image Prometheus pin digest.
6. **Chặn breaking change API và thiếu changeset.** Job `api-breaking` chạy oasdiff trên PR; job `changesets` bắt buộc
   `web/.changeset/*.md` khi PR đổi `web/packages/**`.
7. **Build/vet/format và lint sạch.** `go build ./... && go vet ./...` (EXIT=0), `gofmt -l` (không có file lệch), `eslint packages apps tests` (EXIT=0).
8. **Vận hành có tài liệu và bằng chứng diễn tập một phần.** `docs/runbook.md` có SLO, PITR qua pgBackRest, xử lý sự cố, ngưỡng alert;
   `docs/drills.md` ghi số liệu cụ thể (773/773 và 265/265 yêu cầu 200 trong thử nghiệm nâng cấp/xoá pod).
9. **Cấu hình Helm được kiểm trong CI.** `helm lint --strict`, `helm template` + `kubeconform -strict`, `deploy/helm/check-chart.sh`, `check-secrev.sh`.

## 4. Findings

### [OPS-01] Rollback chưa được kiểm chứng cho thay đổi schema
- Severity: High
- Priority: P0 (trước release)
- Confidence: High
- Status: Confirmed (khoảng trống bằng chứng); cơ chế rollback chưa được thử
- File: `docs/runbook.md` · Lines: 14-17 · Component: Rollback / migration
- Evidence:
  ```
  3. Rollback: đưa `image.tag` về bản trước (schema tương thích vì chỉ mở rộng). Không chạy `goose down` trên production.
  ```
  `docs/drills.md`: "Hai bản có cùng schema, nên chưa kiểm được rollback qua một migration" và "Chưa diễn tập: ... rollback qua migration."
  Có 46 file migration core (`go/internal/migrations/core/*.sql`), tất cả có `-- +goose Down`, nhưng không có kịch bản hay CI nào chạy Down.
- Root cause: Việc "chỉ mở rộng schema" là quy ước (COMPATIBILITY.md, runbook) chứ không được máy kiểm tra; `CHANGELOG.md` mục Unreleased
  có nhiều thay đổi phá vỡ của bản chưa phát hành, và không có bản trước để rollback về.
- Impact: Sau bản 1.0.0 đầu tiên, nếu một migration không tương thích ngược được áp dụng, `helm rollback` có thể đưa image cũ chạy trên schema mới.
  Đây là kịch bản sự cố production không có quy trình được kiểm.
- Recommendation: (a) Thêm job CI "expand-only check" so sánh migration mới với bản tag trước (chặn DROP/RENAME/ALTER TYPE trong minor).
  (b) Diễn tập rollback qua ít nhất một migration thật trên staging và ghi vào `docs/drills.md`. (c) Ghi rõ trong runbook khi nào
  `goose down` là lựa chọn duy nhất.
- Alternative: Chỉ ghi quy trình "restore từ PITR" làm đường rollback cho migration phá vỡ (đã có trong runbook mục 4), và coi `helm rollback` chỉ hợp lệ với bản không đổi schema.
- Effort: M
- Breaking change: No
- Verification: Diễn tập trên staging: deploy bản N+1 có migration mở rộng, `helm rollback` về N, kiểm `/readyz` và luồng đăng nhập; CI job expand-only phải fail khi thêm `DROP COLUMN` vào migration.

### [OPS-02] Chưa có tag, release, và workflow phát hành, nhưng changelog và chart đã ghi version 1.0.0
- Severity: High
- Priority: P0 (trước release)
- Confidence: High
- Status: Confirmed
- File: `CHANGELOG.md`, `deploy/helm/webkit/Chart.yaml`, `docs/RELEASING.md`, `deploy/Dockerfile` · Lines: CHANGELOG 114; Chart.yaml 4-5; RELEASING.md đầu file · Component: Release
- Evidence:
  ```
  ## [1.0.0] - 2026-12-12          (CHANGELOG.md:114)
  version: 1.0.0 / appVersion: "1.0.0"   (Chart.yaml)
  > TRẠNG THÁI: CHƯA KÍCH HOẠT.  ... Chưa có workflow publish trong `.github/workflows`, chưa push tag  (RELEASING.md)
  ```
  `git tag` và `git ls-remote --tags origin`: 0 dòng. `ci.yml` build-image chỉ push image khi `refs/tags/v*`.
- Root cause: Version được khai báo trước khi phát hành; quy trình tag và workflow release còn là "cần viết" (RELEASING.md mục 4, bước 5).
- Impact: `helm install` theo README với `image.tag` mặc định (`appVersion` 1.0.0) sẽ kéo `ghcr.io/hieunyit/webkit:1.0.0`, tag này chưa tồn tại.
  Người đọc CHANGELOG tin rằng 1.0.0 đã phát hành. Chưa có điểm đo "bản đã ký, đã quét" nào để rollback về.
- Recommendation: Hoặc đổi trạng thái CHANGELOG thành `[1.0.0-rc.1]`/`Unreleased` cho đến khi có tag; hoặc viết `release.yml` (tag `v*`, `needs` toàn bộ `ci.yml`, `workflow_dispatch` để dry-run) theo mục 1 của RELEASING.md.
  Chạy thử ít nhất một tag RC trên một fork/branch riêng để kiểm pipeline image + cosign + SBOM (trước đây chưa có tag thật nào đi qua `build-image`).
- Alternative: Giữ 1.0.0 nhưng đặt `image.digest` bắt buộc trong values khi cài (xem OPS-13).
- Effort: S (đổi tài liệu) / M (release.yml + dry-run)
- Breaking change: No
- Verification: `git ls-remote --tags origin` có `v1.0.0` (hoặc RC) và run `build-image` xanh; `helm show chart` và `docker manifest inspect ghcr.io/hieunyit/webkit:<tag>` thành công.

### [OPS-03] `make test` không tới được Postgres trên host qua `localhost`
- Severity: Medium
- Priority: P1
- Confidence: Medium
- Status: Likely (chưa chạy test theo quy định)
- File: `Makefile` · Lines: 2 (`DOCKER_GO`), 4 (`test`) · Component: Developer workflow
- Evidence:
  ```
  DOCKER_GO = docker run --rm -v "$(PWD)":/src -w /src -v webkit-gomod:/go/pkg/mod -e WEBKIT_TEST_DB -e WEBKIT_TEST_REDIS $(GO_IMG)
  test: ; $(DOCKER_GO) go test ./...
  ```
  README (HEAD) mục Kiểm thử: "`make test` (test cần DB chạy khi có `WEBKIT_TEST_DB`)" và `docker compose up -d` mở Postgres ở `localhost:5432`.
- Root cause: Container có network riêng; `localhost` trong container là chính container. `DOCKER_GO` không có `--network host` và không đổi host. CI không bị ảnh hưởng vì chạy `go test` trực tiếp trên runner.
- Impact: Dev làm theo README sẽ có test tích hợp lỗi kết nối (hoặc bị skip nếu code kiểm tra khác), khó chẩn đoán vì môi trường tự nhiên "xanh" khi không đặt biến.
- Recommendation: Thêm `--network host` cho `DOCKER_GO` (Linux) hoặc đặt `WEBKIT_TEST_DB` trỏ `host.docker.internal` (macOS/Windows); ghi rõ trong README.
- Alternative: Chạy `go test` trên host khi có Go (README đã cho phép trong bước 3).
- Effort: XS
- Breaking change: No
- Verification: Với `docker compose up -d db` đang chạy và `WEBKIT_TEST_DB` trỏ localhost, `make test` kết nối được (không "connection refused"). Không chạy trong audit này.

### [OPS-04] `docker compose up -d` khởi chạy cả app, trái với hướng dẫn README
- Severity: Medium
- Priority: P1
- Confidence: High
- Status: Confirmed (đọc file); chưa chạy compose
- File: `docker-compose.yml` · Lines: 61-100 (services `migrate`, `webkit`); `git show HEAD:README.md` mục "1. Hạ tầng dev" · Component: Dev environment
- Evidence:
  ```
  # README: docker compose up -d   # Postgres 16 ... + Mailpit ... + Redis 7.2
  webkit:  image: ${WEBKIT_IMAGE:-webkit:local}   build: *webkit-build   command: ["serve"]   ports: "8080:8080", "127.0.0.1:9090:9090"
  ```
  Không có `profiles:` nào trong file. `migrate` và `webkit` không có profile nên được khởi chạy cùng lệnh.
- Root cause: Compose file dùng chung cho dev stack và "reference stack"; README chỉ mô tả 3 service.
- Impact: Lần đầu, lệnh build toàn bộ image (Node + Go). Bước 3 của README (`go run ./cmd/server serve`) sẽ đụng cổng 8080/9090 đang bị container giữ.
  Developer thấy "app chạy" nhưng đang là bản image, không phải code đang sửa.
- Recommendation: Đặt `profiles: [app]` cho `migrate` và `webkit` (hoặc tách `docker-compose.infra.yml`), và sửa README để lệnh mặc định chỉ bật hạ tầng.
- Alternative: Giữ nguyên và ghi rõ trong README rằng `docker compose up -d` bật cả app.
- Effort: XS
- Breaking change: No (thay đổi hành vi dev, không ảnh hưởng production)
- Verification: `docker compose config --services` (không chạy up) liệt kê đúng 3 service khi không có profile.

### [OPS-05] Dev fallback keys được commit và được inject vô điều kiện vào service `webkit`
- Severity: Low
- Priority: P2
- Confidence: Medium
- Status: Likely
- File: `docker-compose.yml` · Lines: 22-26 (`x-webkit-env`) · Component: Secrets / dev
- Evidence: `WEBKIT_KEYS_PAGE_TOKEN: ${WEBKIT_KEYS_PAGE_TOKEN:-1:<base64 cố định>}` (các khoá TOTP, CSRF, SSO cookie tương tự), kèm comment "NEVER use in production".
  Production guard (`docs/SECURITY-REVIEW.md`, README mục Bảo mật) chỉ kiểm sự tồn tại của khoá, không kiểm khoá có phải giá trị công khai hay không.
- Root cause: Fallback ở tầng compose làm đầy đủ biến mà guard yêu cầu.
- Impact: Nếu ai đó chạy compose với `WEBKIT_APP_DEPLOY_ENV=production` mà không đặt khoá, app có thể khởi động với khoá công khai. Chưa kiểm được vì không chạy app; cần đọc code guard để xác nhận.
- Recommendation: Bỏ fallback khoá khỏi compose (bắt buộc đặt qua `.env`), hoặc để app từ chối khoá có giá trị đã biết trong `deploy_env` không phải `dev`.
- Alternative: Giữ fallback nhưng ghi `WEBKIT_APP_DEPLOY_ENV` mặc định `dev` và thêm `WEBKIT_APP_DEPLOY_ENV` vào checklist.
- Effort: S
- Breaking change: No
- Verification: Với `WEBKIT_APP_DEPLOY_ENV=production` và không đặt khoá, `serve` phải thoát với lỗi cấu hình (kiểm bằng đọc code guard; không chạy trong audit).

### [OPS-06] Công cụ CI không pin version (`@latest`, `npx --yes`, `pip install`, kubeconform không digest)
- Severity: Medium
- Priority: P1
- Confidence: High
- Status: Confirmed
- File: `.github/workflows/ci.yml` · Lines: 79, 96, 266, 329, 446, 465 · Component: CI supply chain
- Evidence:
  ```
  npx --yes @stoplight/spectral-cli lint ...            (79, 266)
  docker run --rm ... ghcr.io/yannh/kubeconform ...     (96)
  pip install --quiet schemathesis                      (329)
  go install golang.org/x/vuln/cmd/govulncheck@latest   (446)
  go install github.com/google/go-licenses@latest       (465)
  ```
  Ngược lại, `tools/contract/schemathesis.sh` đã pin `schemathesis 4.4.1`; `Makefile` pin `golangci-lint v2.6.2` và `alpine/helm` theo digest.
- Root cause: Các bước phụ viết nhanh, không đồng bộ với quy ước pin đã có.
- Impact: Cùng một commit có thể đỏ hoặc xanh khác nhau theo ngày chạy. Công cụ quét bảo mật (`govulncheck`, `go-licenses`) thay đổi luật mà không có commit nào trong repo; khó truy vết khi một bản cập nhật làm lỗi gate. Trong `ci.yml`, job `test-contract` còn cài schemathesis khác phiên bản với `tools/contract`.
- Recommendation: Pin mọi tool theo version cụ thể (`govulncheck@v1.x.y`, `go-licenses@v2.x.y`, `schemathesis==4.4.1`, `@stoplight/spectral-cli@<ver>`), và pin image kubeconform theo digest. Thêm Dependabot `gomod` cho `tools/` nếu cần.
- Alternative: Dùng một file `tools/versions.env` làm nguồn chung cho CI và Makefile.
- Effort: S
- Breaking change: No
- Verification: `grep -n '@latest\|npx --yes\|pip install' .github/workflows/*.yml` không còn kết quả; các job vẫn xanh trên một lần chạy.

### [OPS-07] Go modules và npm không có cập nhật tự động; Dependabot chỉ quản lý Docker và Actions
- Severity: Medium
- Priority: P1
- Confidence: High
- Status: Confirmed
- File: `.github/dependabot.yml` · Lines: 1-18 · Component: Dependency management
- Evidence:
  ```
  # npm and Go modules are upgraded by hand (exact versions released >= 2 weeks earlier, see docs/RELEASING.md),
  # so they are not listed here.
  ```
  Repo có `go.mod`, `go.sum`, `tools/webkit-plugin/analyzer/go.mod`, `web/package-lock.json` (và `tools/webkit-plugin/package.json` không có lockfile riêng).
  `docs/RELEASING.md` không có quy trình nâng cấp tay được lập lịch, và không thấy `renovate.json`.
- Root cause: Quyết định có chủ đích (kiểm soát thay đổi phụ thuộc), nhưng không có nhắc việc định kỳ.
- Impact: Lỗ hổng trong dependency Go/npm chỉ được phát hiện bởi `govulncheck`/`npm audit` mỗi PR, không có PR cập nhật tự động. Dễ trôi phiên bản dài ngày.
- Recommendation: Giữ quyết định nhưng bật Dependabot `gomod` và `npm` ở chế độ chỉ mở PR security (hoặc `open-pull-requests-limit: 0` cho version update), hoặc đặt lịch đánh giá hằng tháng có checklist trong RELEASING.md.
- Alternative: Renovate với rule "minimum release age 14 days" giữ đúng ràng buộc hiện tại.
- Effort: S
- Breaking change: No
- Verification: Có PR security tự động cho một module có CVE thật (hoặc mô phỏng bằng cấu hình); lịch đánh giá được ghi.

### [OPS-08] Một số module không được quét bảo mật và license
- Severity: Low
- Priority: P2
- Confidence: High
- Status: Confirmed
- File: `.github/workflows/ci.yml` · Lines: 439-466 (govulncheck, gosec, OSV, go-licenses); `osv-scanner.toml` · Component: Security scanning
- Evidence: `govulncheck ./...`, `go-licenses check ./...`, và OSV `--lockfile=go.mod` chỉ chạy trên module gốc.
  `tools/webkit-plugin/analyzer/go.mod` và `go.sum` tồn tại (CI chỉ `go vet` + `go test` cho module này).
  `tools/webkit-plugin/package.json` khai báo `yaml: 2.9.1` nhưng không có lockfile riêng, nên `npm audit` không thấy nó.
- Root cause: Các công cụ được cấu hình theo module gốc; module phụ được thêm sau.
- Impact: Dependency của công cụ kiểm tra plugin (chạy trên máy dev và CI) không nằm trong phạm vi quét CVE/license. Tác động ở mức thấp vì đây là tooling, không vào image runtime.
- Recommendation: Thêm `./tools/webkit-plugin/analyzer/...` vào govulncheck/go-licenses (chạy trong thư mục module), thêm `--recursive` hoặc thêm `--lockfile` cho module phụ trong OSV, và đưa `tools/webkit-plugin/package-lock.json` vào repo nếu có dependency.
- Alternative: Ghi rõ đây là ngoại lệ có chủ đích trong `osv-scanner.toml`.
- Effort: XS
- Breaking change: No
- Verification: CI log có dòng govulncheck/go-licenses cho module analyzer.

### [OPS-09] Observability mặc định tắt: alert, ServiceMonitor, dashboard và tracing đều `enabled: false`
- Severity: Medium
- Priority: P1
- Confidence: High
- Status: Confirmed
- File: `deploy/helm/webkit/values.yaml` · Lines: 262-263 (serviceMonitor), 268 (prometheusRule), 298-299 (grafanaDashboard), 409-411 (tracing) · Component: Observability
- Evidence:
  ```
  serviceMonitor:  enabled: false     (262-263)
  prometheusRule:  enabled: false     (268)
  grafanaDashboard: enabled: false    (298-299)
  observability: tracing: enabled: false   (409-411)
  ```
  README (HEAD) viết "dashboard Grafana và PrometheusRule trong Helm chart" như thể có sẵn.
- Root cause: Mặc định an toàn để chart chạy ở cluster không có Prometheus Operator, nhưng không có values profile cho production.
- Impact: Một `helm install` "mặc định" không có cảnh báo nào, dù `docs/runbook.md` mục 3 và 10 mô tả SLO và alert như thể đang chạy. Lỗi production sẽ không được phát hiện nếu không ai bật tay.
- Recommendation: Thêm `values-production.example.yaml` bật ServiceMonitor, PrometheusRule, dashboard, và ghi rõ trong README/COMPATIBILITY đây là bước bắt buộc. Thêm một kiểm tra CI render chart với profile này (đã có `helm template` với `metrics.prometheusRule.enabled=true`, nên chỉ cần thêm vào checklist).
- Alternative: Đổi mặc định `prometheusRule.enabled` thành `true` khi `serviceMonitor` bật.
- Effort: S
- Breaking change: No (nếu chỉ thêm profile); Yes (nếu đổi mặc định)
- Verification: `helm template ... -f values-production.example.yaml` có đủ ServiceMonitor, PrometheusRule và ConfigMap dashboard.

### [OPS-10] Chỉ 20/29 alert được promtool kiểm thử
- Severity: Medium
- Priority: P1
- Confidence: High
- Status: Confirmed
- File: `deploy/helm/webkit/tests/prometheusrule.test.yaml`; `deploy/helm/webkit/templates/prometheusrule.yaml` · Component: Alerting
- Evidence: `grep -c 'alert:' templates/prometheusrule.yaml` → 29 alert; `grep -o 'alertname: ...' tests/prometheusrule.test.yaml | sort -u` → 20 tên.
  Không có unit test cho: `WebkitHigh5xxRate`, `WebkitHighP95Latency`, `WebkitJobQueueBacklog`, `WebkitFailedLoginSpike`,
  `WebkitSLOErrorBudgetFastBurn`, `WebkitSLOErrorBudgetSlowBurn`, `WebkitCertificateExpiringSoon`, `WebkitCertificateExpiryCritical`, `WebkitCertificateNotReady`.
- Root cause: Test được viết cho nhóm bảo mật/audit (header file ghi M2/M5); nhóm SLO và hạ tầng chưa có.
- Impact: Alert quan trọng nhất (5xx, SLO burn, latency) không được chứng minh là kích hoạt đúng ngưỡng `for:` và biểu thức. Sai một ký tự trong `expr` sẽ không bị phát hiện bởi CI nếu `promtool check rules` vẫn pass.
- Recommendation: Thêm test cho 9 alert trên, đặc biệt là hai SLO burn-rate (ngưỡng 14,4x và 6x) và 5xx.
- Alternative: Không cần; chi phí thấp.
- Effort: S
- Breaking change: No
- Verification: `make promtool` (hoặc job `lint`) xanh với test mới; cố ý đổi ngưỡng một alert làm test đỏ.

### [OPS-11] Liên kết runbook trong alert có anchor không khớp heading
- Severity: Low
- Priority: P3
- Confidence: Medium
- Status: Likely (quy tắc slug của GitHub; chưa kiểm bằng công cụ)
- File: `deploy/helm/webkit/templates/prometheusrule.yaml` (2 chỗ `runbook: "docs/runbook.md#pool-db-chờ-kết-nối"`); `docs/runbook.md` · Lines: 223 (`### 10.1 Pool DB chờ kết nối`) · Component: Docs
- Evidence: Heading `### 10.1 Pool DB chờ kết nối` tạo slug `101-pool-db-chờ-kết-nối` (số mục đứng đầu được giữ). Anchor trong alert là `#pool-db-chờ-kết-nối`.
  Các anchor khác (`#103-break-glass`, `#109-chuyển-audit-sang-siem`) đã dùng dạng có số, nên đây là lỗi lặp lại không đồng nhất.
- Impact: Liên kết trong Alertmanager/Slack mở đầu runbook nhưng không nhảy đúng mục.
- Recommendation: Đổi anchor thành `#101-pool-db-chờ-kết-nối` hoặc bỏ số khỏi heading; thêm link-checker vào CI cho `docs/`.
- Effort: XS
- Breaking change: No
- Verification: Link checker (ví dụ `lychee` pin version) báo không có anchor lỗi.

### [OPS-12] Makefile và CI dùng tag `golang:1.26` không digest; `build-image` không khai `platforms`
- Severity: Low
- Priority: P2
- Confidence: High
- Status: Confirmed
- File: `Makefile` (dòng 1 `GO_IMG ?= golang:1.26`); `.github/workflows/ci.yml` (env `GO_IMG`, `WEBKIT_GO_IMAGE`; job `build-image`, bước build) · Component: Reproducibility / platform
- Evidence: Dockerfile pin digest, nhưng Makefile/CI thì không. `build-push-action` không có khoá `platforms:`, nên chỉ build kiến trúc của runner (amd64).
  `deploy/Dockerfile` có `ARG TARGETARCH` nhưng không kiểm arm64. `docs/COMPATIBILITY.md` ghi "Kiến trúc image: linux/amd64".
- Impact: Lint/test của Go không tái lập tuyệt đối giữa hai thời điểm; developer dùng Apple Silicon build image native arm64 mà CI không kiểm.
- Recommendation: Pin `golang:1.26` theo digest trong Makefile (cùng env CI). Nếu cần arm64, thêm `platforms: linux/amd64,linux/arm64` và chạy smoke test; nếu không, ghi rõ là không hỗ trợ.
- Effort: XS (pin) / M (arm64)
- Breaking change: No
- Verification: `docker buildx imagetools inspect` cho digest; Trivy/SBOM tồn tại cho cả hai platform nếu bật multi-arch.

### [OPS-13] Chart không pin image theo digest mặc định, và Deploy không kiểm chữ ký
- Severity: Low
- Priority: P2
- Confidence: High
- Status: Confirmed
- File: `deploy/helm/webkit/values.yaml` · Lines: 17-21; `deploy/helm/webkit/templates/_helpers.tpl` · Lines: 44-51 · Component: Deployment supply chain
- Evidence: `image.tag: ""`, `image.digest: ""` mặc định; `webkit.image` dùng digest nếu có, không thì `repository:tag`.
  CI ký cosign ở `build-image`, nhưng chart không có admission/verify (không có Kyverno/Sigstore policy trong repo).
- Impact: Cài mặc định kéo tag có thể bị ghi đè trên registry. Chữ ký tồn tại nhưng không được áp dụng.
- Recommendation: Yêu cầu `image.digest` trong `values-production.example.yaml` (OPS-09), và tài liệu hoá lệnh `cosign verify` cho người vận hành.
- Effort: S
- Breaking change: No
- Verification: `helm template` với `image.digest` rỗng và profile production phải fail (`required`).

### [OPS-14] Không có HPA; số replica cố định
- Severity: Low
- Priority: P3
- Confidence: High
- Status: Confirmed
- File: `deploy/helm/webkit/values.yaml` (`replicaCount: 2`); `templates/` không có `horizontalpodautoscaler.yaml` · Component: Scalability
- Evidence: `grep -rn autoscal deploy/helm/webkit` → không có kết quả. `config.db.expected_replicas` được tính từ `replicaCount + 1` (`templates/deployment.yaml:73`).
- Impact: Ngân sách kết nối DB (`WEBKIT_DB_EXPECTED_REPLICAS`) giả định số pod cố định. Khi bật HPA, ngân sách sẽ sai nếu không cập nhật `expected_replicas`.
- Recommendation: Ghi rõ trong runbook giới hạn này; nếu thêm HPA, tính `expected_replicas` theo `maxReplicas`.
- Effort: S
- Breaking change: No
- Verification: Với HPA bật, `WEBKIT_DB_EXPECTED_REPLICAS` phản ánh `maxReplicas + 1`.

### [OPS-15] Rollout chưa có cổng triển khai và CD trong repo
- Severity: Low
- Priority: P2
- Confidence: High
- Status: Confirmed
- File: `.github/workflows/` (không có workflow deploy); `docs/runbook.md` mục 2 (Argo CD) · Component: CD
- Evidence: Không có workflow nào gọi `helm upgrade`, `kubectl`, hoặc `environment:` (không có approval gate). Runbook: "Argo CD áp values".
- Impact: Triển khai hoàn toàn ngoài repo; không có tham chiếu từ commit đến cluster, không có cổng approval trong GitHub. Đây là lựa chọn kiến trúc hợp lý (GitOps) nhưng chưa được ghi lại trong `docs/`.
- Recommendation: Ghi rõ trong RELEASING.md rằng CD là Argo CD và trỏ tới repo cấu hình; nếu dùng GitHub Environments, thêm `environment: production` cho bước release.
- Effort: XS
- Breaking change: No
- Verification: Tài liệu nêu rõ luồng từ tag đến cluster; không có bước deploy thủ công nằm ngoài tài liệu.

### [OPS-16] Dockerfile và CI có nhánh `npm install` khi thiếu lockfile
- Severity: Low
- Priority: P3
- Confidence: High
- Status: Confirmed
- File: `deploy/Dockerfile` · Lines: 17-18; `.github/workflows/ci.yml` (job `lint`, `test-web`, `test-contract`) · Component: Reproducibility
- Evidence: `if [ -f package-lock.json ]; then npm ci; else npm install; fi`. `web/package-lock.json` tồn tại nên nhánh `npm install` hiện là code chết, nhưng khi thiếu lockfile, `npm install` không tái lập.
- Impact: Hiện tại không gây lỗi. Rủi ro là một lần refactor xoá lockfile sẽ khiến build tái lập bị bỏ qua mà không báo lỗi.
- Recommendation: Thay bằng `npm ci` không điều kiện (fail nếu thiếu lockfile).
- Effort: XS
- Breaking change: No
- Verification: Đổi tên lockfile trong nhánh thử, build phải fail.

### [OPS-17] Job CI thiếu `timeout-minutes` (trừ `contract-fuzz`)
- Severity: Low
- Priority: P3
- Confidence: High
- Status: Confirmed
- File: `.github/workflows/ci.yml` · Component: CI
- Evidence: Chỉ `contract-fuzz` có `timeout-minutes: 15` (dòng 616). Các job `test-go` (có `-race` và `-coverpkg=./...`), `e2e-real`, `dast` không có timeout.
- Impact: Job treo (ví dụ migration lock hoặc Playwright) chiếm runner tới giới hạn mặc định 6 giờ.
- Recommendation: Thêm `timeout-minutes` theo kỳ vọng từng job (ví dụ 30 cho `test-go`, 30 cho `e2e-real`).
- Effort: XS
- Breaking change: No
- Verification: Cấu hình hợp lệ theo actionlint (job `actionlint` đã có trong CI).

### [OPS-18] Biến VERSION của image lấy từ tên ref, không phải semver, khi build từ nhánh
- Severity: Low
- Priority: P3
- Confidence: High
- Status: Confirmed
- File: `.github/workflows/ci.yml` (job `build-image`, `build-args: VERSION=${{ github.ref_name }}`) · `go/webkit/defaults.go:36-38` · Component: Build metadata
- Evidence: Với push vào `master`, `github.ref_name` là `master`, nên `webkit.Version` của image build từ nhánh là `master`. `Version` mặc định là `"dev"` khi build local.
- Impact: Image dev trên registry (chỉ có khi push tag, nên ít gặp) và báo cáo `/api/v1/meta` không mang version thật. Không ảnh hưởng tới image tag vì `metadata-action` dùng `type=sha`.
- Recommendation: `VERSION=${{ startsWith(github.ref,'refs/tags/v') && github.ref_name || format('dev-{0}', github.sha) }}`.
- Effort: XS
- Breaking change: No
- Verification: Build từ master cho `Version` là `dev-<sha>`; build từ tag cho `v1.0.0`.

### [OPS-19] Tài liệu và README: một số khẳng định không khớp hành vi mặc định
- Severity: Low
- Priority: P3
- Confidence: Medium
- Status: Confirmed (mâu thuẫn trong tài liệu)
- File: `git show HEAD:README.md` (mục Bắt đầu nhanh, mục 3); `docs/COMPATIBILITY.md` · Component: Docs
- Evidence:
  - README yêu cầu "Docker ... Go 1.26 (hoặc dùng image `golang:1.26` qua `make`)" và "Chạy trong Docker, không cần cài Go" (mục 2), nhưng mục 3 dùng `go run ./cmd/server ...` trực tiếp trên host.
  - Mục 3 dùng `openssl` (`k() { echo "1:$(openssl rand -base64 32)"; }`) nhưng không liệt kê `openssl` trong yêu cầu.
  - README không có bước clone (URL remote là `https://github.com/hieunyit/webkit.git`).
  - COMPATIBILITY.md: "Kiến trúc image linux/amd64" nhưng README không nói Windows không được hỗ trợ; Makefile dùng `sh`, `find`, `xargs -0`, `$(PWD)`, nên chỉ Linux/macOS.
- Impact: Developer mới mất thời gian ở bước đầu; không phải lỗi build.
- Recommendation: Thêm bước clone, liệt kê `openssl`, ghi "Go trên host là tuỳ chọn" và nêu rõ nền tảng được hỗ trợ (Linux/macOS, Docker Desktop).
- Effort: XS
- Breaking change: No
- Verification: Đọc lại README theo đúng từng bước trên một máy sạch (ngoài phạm vi audit).

## 4A. Kiểm tra new-developer (chỉ theo `git show HEAD:README.md` và tài liệu liên kết)

Không clone, không khởi động dịch vụ. Kiểm sự tồn tại bằng `ls`/`grep`.

| # | Bước trong README | Mục tiêu tham chiếu | Tồn tại? | Ghi chú |
|---|---|---|---|---|
| 0 | Clone repo | (không có lệnh) | Thiếu trong README | Xem OPS-19 |
| 1 | Cài Docker, Node ≥ 20, Go 1.26 (tuỳ chọn) | `docs/COMPATIBILITY.md` | Có | Node 24 trong CI, Go qua image |
| 2 | `docker compose up -d` | `docker-compose.yml` | Có, nhưng khởi cả `webkit` và `migrate` | OPS-04 |
| 3 | `make db` | `Makefile` target `db`, service `db` | Có | `docker compose up -d db` |
| 4 | `make build`, `make test`, `make lint`, `make tidy` | `Makefile` | Có | `make test` không tới DB trên host: OPS-03 |
| 5 | `make gen-api`, `make check-gen-api`, `make golangci` | `Makefile`, `go/api/coreapi/models.gen.go` | Có | |
| 6 | Khai báo env (`openssl rand`) và `go run ./cmd/server migrate` | `cmd/server/main.go`, `go/webkit/cli.go` | Có (`migrate`) | Cần Go trên host, mâu thuẫn với "không cần cài Go": OPS-19 |
| 7 | `create-admin`, `serve` (cổng 8080 và 9090) | `go/webkit/cli.go`, `go/platform/config/config.go:233` | Có | Trùng cổng với compose: OPS-04 |
| 8 | `cd web && npm ci && npm run build` | `web/package.json`, `web/package-lock.json` | Có | Lockfile lockfileVersion 3 |
| 9 | `npm run dev -w @hieunyit/webkit-demo`, `npm run storybook` | `web/apps/demo` (`@hieunyit/webkit-demo`), script `storybook` | Có | |
| 10 | `node e2e/real/serve.mjs` với `WEBKIT_APP_BASE_URL` | `web/e2e/real/serve.mjs` | Có | |
| 11 | `WEBKIT_WEB_DIR=web/apps/demo/dist` | `deploy/Dockerfile` (cùng biến) | Có | |
| 12 | `node tools/create-webkit-app/index.mjs ...` với các cờ `--module --dir --go-module --base-url --primary --owner --webkit-path` | `tools/create-webkit-app/index.mjs` | Có, đủ cờ | Các target `make env db migrate admin dev-server dev-web` thuộc dự án sinh ra, chỉ xác nhận `dev-server` có trong template |
| 13 | `npm run build:libs` (trước khi sinh app) | `web/package.json` | Có | |
| 14 | `helm lint deploy/helm/webkit --strict`, `helm template ... --set secrets.existingSecret=... pluginDB.existingSecret=...` | `deploy/helm/webkit`, `values.yaml` (`secrets.existingSecret`, `pluginDB.existingSecret`) | Có | Chưa chạy helm |
| 15 | `helm upgrade --install ... -f my-values.yaml` | chart + `docs/runbook.md` | Có | Image `1.0.0` chưa tồn tại: OPS-02 |
| 16 | `npm run verify` | `web/package.json` script `verify` | Có | Chưa chạy (theo quy định) |
| 17 | `npm run test:e2e`, `npm run test:e2e:real` (`E2E_RECREATE_DB`) | `web/e2e/playwright.config.ts`, `web/e2e/real/run.sh` (có `E2E_RECREATE_DB`) | Có | |
| 18 | `npm run test:storybook-a11y` | `web/e2e/storybook-axe.mjs` | Có | |
| 19 | `tools/contract/schemathesis.sh` với `TOKEN` | `tools/contract/schemathesis.sh` | Có | |
| 20 | `tools/perf/setup.sh`, `run.sh`, `soak.sh` | `tools/perf/` | Có | |
| 21 | `node --test tools/create-webkit-app/test.mjs` | file tồn tại | Có | |
| 22 | Liên kết tài liệu (ARCHITECTURE, COMPATIBILITY, COMPLIANCE, CONVENTIONS, DECISIONS, guides/*, PERF, RELEASING, runbook, SECURITY-REVIEW, spec) | `docs/` | Có, đủ | `docs/guides/siem.md` và `redis.md` có |

Kết luận: mọi lệnh và file được tham chiếu đều tồn tại; các lỗi nằm ở thứ tự, cổng và phạm vi (OPS-03, OPS-04, OPS-19), không ở tên lệnh.

## 5. Đề xuất điểm hạng mục

**DevOps / Build / Release / Vận hành: 6/10** · Confidence: Medium

- **Lý do đạt:** CI bảo mật và supply chain ở mức cao so với một dự án private chưa release (SHA pin, quyền tối thiểu, nhiều lớp quét, SBOM/cosign,
  `promtool`, `kubeconform`, oasdiff). Image và chart có cấu hình hardening tốt. Build/vet/format/lint sạch ở HEAD.
- **Lý do trừ:** (1) chưa có release/tag nhưng tài liệu đã ghi 1.0.0 (OPS-02); (2) rollback chưa được kiểm, và đây là điểm then chốt cho production (OPS-01);
  (3) observability tắt mặc định và alert chưa được kiểm thử toàn bộ (OPS-09, OPS-10); (4) công cụ CI chưa pin và phụ thuộc Go/npm không tự cập nhật (OPS-06, OPS-07);
  (5) trải nghiệm developer có lỗi thật (OPS-03, OPS-04).
- **Điều kiện nâng lên 8/10:** OPS-01 và OPS-02 được xử lý (có tag RC đi qua `build-image`, có diễn tập rollback qua một migration);
  OPS-06 và OPS-09 xong (pin tool; profile production bật alert); OPS-10 phủ đủ alert. Nâng lên 9/10 khi có release pipeline chạy thật và
  diễn tập rollback/PITR nhiều node ngoài cụm thử.

## 6. Những gì chưa xác minh được

- **Kết quả GitHub Actions:** không biết các job có đang xanh trên `master` hay không; không đọc được lịch sử run. Không chạy `ci.yml`.
- **Test và benchmark:** không chạy `go test`, `npm test`, Playwright, schemathesis. Không có số liệu coverage hay thời gian chạy.
- **Lint không nằm trong phạm vi cho phép:** `golangci-lint v2.6.2` (`.golangci.yml`) chưa chạy; `make lint` mới được đọc.
- **Build image và chart:** không `docker build`, không `helm lint/template`, không `promtool`, không `kubeconform`. Kết luận về chart dựa trên đọc template.
- **Tái lập build:** chưa so sánh hai lần build để xác nhận byte-for-byte. Dockerfile có `-trimpath` và pin digest, nhưng `BUILT_AT` lấy từ commit timestamp và VERSION từ ref nên chưa chắc tái lập.
- **Digest thực tế:** không đối chiếu digest trong Dockerfile/CI với registry; không xác nhận SHA của action đúng là phiên bản đã ghi chú.
- **Hành vi production guard** (OPS-05): cần đọc `go/webkit` để xác nhận guard có kiểm giá trị khoá hay không.
- **Diễn tập rollback và PITR:** chỉ có biên bản cụm thử một node (`docs/drills.md`); không kiểm chứng được số liệu RTO/RPO thực tế.
- **Chi tiết Helm chart:** `check-chart.sh` và `check-secrev.sh` không đọc chi tiết; `Job migrate` và `NetworkPolicy` chỉ đọc lướt.
- **Hiệu quả Alertmanager:** repo không chứa cấu hình receiver/route; không xác minh được việc cảnh báo có tới người trực.
- **Đa nền tảng:** không kiểm tra thực tế trên macOS/Windows hay arm64.
- **Dữ liệu nhạy cảm:** không đưa giá trị khoá, mật khẩu hay token vào báo cáo; các vị trí được tham chiếu theo file và dòng.
