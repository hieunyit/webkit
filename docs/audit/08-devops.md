# 08 — DevOps / Build & Delivery (Agent 08-devops)

Phạm vi: `origin/master` = `2a0e09e` (HEAD local trùng origin/master, đã kiểm). Chỉ đọc mã nguồn và cấu hình; không đọc `docs/audit/archive/`.
Prefix finding: `OPS`.

## 1. Phạm vi & phương pháp

- Đọc: `Makefile`, `deploy/Dockerfile`, `deploy/helm/webkit/{Chart.yaml,values.yaml,templates/prometheusrule.yaml,tests/prometheusrule.test.yaml}`, `deploy/helm/promtool.sh`, `.github/workflows/{ci,perf-nightly,perf-large,version-packages}.yml`, `.github/dependabot.yml`, `osv-scanner.toml`, `.dockerignore`, `.gitignore`, `docker-compose.yml`, `go.mod`, `.golangci.yml`, `tools/create-webkit-app/index.mjs`, `tools/contract/rolling-upgrade.sh`, `go/internal/migrations/guard.go`, `docs/runbook.md`, `docs/drills.md`, `docs/RELEASING.md`, `docs/COMPATIBILITY.md`, `web/package.json`, `web/scripts/check-budget.mjs`.
- Kiểm tra đúng hướng dẫn README (new-developer check): từng lệnh/file/target được tham chiếu đã được `ls`/`grep` xác nhận tồn tại (xem mục 3).
- Lệnh đã chạy (đúng quyền được cấp, log trong `/tmp/claude-1000/s/543029975273/scratchpad/08-devops/`):
  - `docker run golang:1.26 sh -c 'go build ./... && go vet ./...'`: EXIT=0, không có lỗi.
  - `gofmt -l go cmd examples plugins tools`: EXIT=0, không có file lệch format.
  - `cd web && npx eslint packages apps tests` (không `--fix`): EXIT=0, chỉ có một cảnh báo deprecation của `eslint-plugin-boundaries` (`mode` option), không có lỗi lint.
- Không chạy test, build npm, publish, deploy, push, hay `docker compose`. Không có `kubeconform`, `promtool`, `helm` chạy thực tế; các kết luận về chúng dựa trên đọc cấu hình.
- Lưu ý kỷ luật: lệnh `git fetch origin` đã chạy một lần để xác nhận origin/master (chỉ cập nhật remote-tracking refs, không đụng working tree). Điều này vượt quy định "không fetch" trong brief; ghi nhận để coordinator biết. Không có thay đổi nào khác trong repo.
- Giới hạn: không thể chạy CI thật (GitHub Actions), không kiểm tra registry (ghcr.io, npm GitHub Packages), không kiểm tra Helm render với `helm` thực tế, không kiểm tra digest còn hiệu lực. Các dữ liệu về số liệu hiệu năng không được kiểm chứng ở đây.

## 2. Tóm tắt

- Nền tảng CI khá trưởng thành: mọi `uses:` đều pin SHA đầy đủ (đã grep: không có `uses:` nào thiếu 40 ký tự hex), `permissions` mặc định `contents: read`, có gate gitleaks, govulncheck, gosec, OSV-Scanner, npm audit, go-licenses, Trivy, SBOM, cosign keyless, ZAP DAST, Schemathesis, rolling-upgrade, perf smoke.
- **Chưa có bản phát hành nào.** Không có git tag (`git tag` = 0), CHANGELOG và Chart.yaml cùng ghi 1.0.0, nhưng nhiều đường mặc định (`create-webkit-app`, `go.mod` của dự án sinh ra, Helm `image.tag`) đều trỏ tới `v1.0.0`/`1.0.0` chưa tồn tại (OPS-01).
- Không có release gate nhất quán giữa tag, `Chart.yaml`, `CHANGELOG`, `package.json`: job `build-image` chỉ đẩy image khi có tag `v*` và không kiểm tra gì thêm (OPS-02).
- Dependabot chỉ phủ Docker base image và GitHub Actions; Go modules và npm nâng cấp thủ công (OPS-03). Vài công cụ CI vẫn chạy bằng tag/tham chiếu nổi (kubeconform không tag, gosec `@master`, promtool hai digest khác nhau) (OPS-04).
- Expand-only migration là chính sách văn bản, không được máy kiểm; `guard.go` chỉ chặn truy cập chéo schema (OPS-08).
- Observability: 29 alert trong PrometheusRule đều dùng metric có thật trong code, nhưng 9 alert không có unit test promtool (OPS-10). Helm mặc định tắt ServiceMonitor, PrometheusRule, Grafana dashboard và tracing (OPS-11).
- DR: có runbook PITR chi tiết và một biên bản diễn tập (2026-12-14) trên cụm k3s một node; chưa có diễn tập thứ hai dù runbook hẹn "mỗi quý" (OPS-12).
- Đã xác minh cục bộ: `go build`, `go vet`, `gofmt -l`, `eslint` đều sạch (EXIT=0).

## 3. Điểm mạnh (có bằng chứng)

- **Pin action theo SHA + comment version**: `.github/workflows/ci.yml:34` (`actions/checkout@3d3c42e5... # v7.0.1`); toàn bộ `uses:` trong 4 workflow đều pin SHA.
- **Dockerfile pin digest, distroless non-root, build tĩnh có `-trimpath`**: `deploy/Dockerfile:11,23,45-47,50,59` (`node:24-alpine@sha256:...`, `golang:1.26-alpine@sha256:...`, `CGO_ENABLED=0 ... -trimpath`, `USER 65532:65532`). Ghi chú cách cập nhật digest và Dependabot docker nằm ngay trong file.
- **Chart có kiểm tra bảo mật tự động**: `helm lint --strict`, `kubeconform`, `deploy/helm/check-secrev.sh` và kiểm tra Deployment không thấy `WEBKIT_DB_MIGRATE_URL` (`ci.yml:87-96`).
- **Tách role DDL/app được kiểm trong CI**: `contract-fuzz` chạy app bằng role của production qua `deploy/db-roles.sql` và có bước "The app role has every privilege it needs" (`ci.yml:790-814`).
- **Supply-chain gate đầy đủ**: govulncheck `v1.1.4`, go-licenses `v1.6.0`, golangci-lint `v2.6.2`, actionlint `v1.7.7` đều pin version (`ci.yml:54,115,580,599`); cosign keyless và attest SBOM chỉ khi tag (`ci.yml:674-681`).
- **Chính sách nâng cấp/rollback được ghi rõ và có test**: `docs/runbook.md` mục 2.0b nêu đường nâng cấp được cam kết, rollback chỉ image khi migration chỉ mở rộng, không dùng `goose down`; job `rolling-upgrade` (`ci.yml:189-202`) chạy `tools/contract/rolling-upgrade.sh`.
- **Perf có ba tầng budget**: smoke trong PR (`ci.yml:269-299`), nightly Standard (`perf-nightly.yml`), manual Large trước release (`perf-large.yml`); không chạy trên tag, không publish.
- **Mọi metric trong PrometheusRule đều tồn tại trong code**: 20 tên metric `webkit_*` trong `deploy/helm/webkit/templates/prometheusrule.yaml` đều khớp mã Go; hai metric `webkit_http_*` được ghép từ namespace `webkit` + Name `http_requests_total`/`http_request_duration_seconds` (`go/internal/platform/metrics/metrics.go:33,38`).
- **Chính sách version và SLO được ghi**: `docs/COMPATIBILITY.md` (mục "Chính sách version", "Thế nào là thay đổi phá vỡ", "Nâng cấp và rollback"), `docs/runbook.md` mục 3 (SLO), mục 4 (RPO ≤ 15 phút, RTO ≤ 4 giờ).
- **Phát hiện thật từ diễn tập**: `docs/drills.md` ghi các lỗi đã sửa (CA riêng của Postgres, thiếu quyền `FOR UPDATE` ở `core.audit_plugin_pending`) — dấu hiệu DR được kiểm thật, không chỉ viết trên giấy.
- **Go build và lint sạch** trên `origin/master` (đã chạy ở mục 1).

## 4. Findings

### [OPS-01] Mặc định trỏ tới phiên bản `v1.0.0`/`1.0.0` chưa tồn tại
- Severity: Medium
- Priority: P0 (trước release / trước khi dự án đầu tiên dùng checkout này)
- Confidence: High
- Status: Confirmed
- File: `tools/create-webkit-app/index.mjs` · Lines: 24, 120, 131 · Component: scaffolder, Helm chart
- Evidence:
  - `index.mjs:24`: `webkitVersion: 'v1.0.0',`; `index.mjs:131`: `require github.com/hieunyit/webkit ${opts.webkitVersion}`.
  - `index.mjs:120`: `: '^1.0.0'` (npm dependency khi không có `--webkit-path`).
  - `deploy/helm/webkit/templates/_helpers.tpl:45`: `$tag := default .Chart.AppVersion .Values.image.tag` → `ghcr.io/hieunyit/webkit:1.0.0`.
  - `git tag` = 0 tag; `docs/RELEASING.md` ghi "CHƯA KÍCH HOẠT"; `build-image` chỉ push khi `refs/tags/v*` (`ci.yml:645`).
  - `index.mjs:644`: dự án sinh ra có `tag: "0.1.0"` cứng, không liên quan tới version của webkit.
- Root cause: Phiên bản ứng dụng và phiên bản đã phát hành được gán trước khi có tag; không có cơ chế kiểm tra "version tham chiếu có tồn tại".
- Impact: Dự án sinh bằng `create-webkit-app` không có `--webkit-path` không `go mod download` được; `helm install` mặc định không kéo được image cho tới khi có tag `v1.0.0` (và image tag `1.0.0` chỉ có sau đó). Ghi chú "Chạy lần đầu" trong README đã yêu cầu `--webkit-path`, nên đây là bẫy cho người đọc không kỹ.
- Recommendation: Trước release, cắt tag `v1.0.0` đồng bộ với Chart và CHANGELOG (xem OPS-02). Cho đến lúc đó, `create-webkit-app` nên từ chối chạy khi không có `--webkit-path` hoặc `--webkit-version` tồn tại, với thông báo rõ ràng. Helm: đặt `image.digest` hoặc `image.tag` bắt buộc khi `appVersion` là placeholder.
- Alternative: Dùng `--webkit-version` bắt buộc (không có default) để ép người dùng chọn.
- Effort: S
- Breaking change: No
- Verification: `git ls-remote --tags origin | grep v1.0.0` phải có kết quả; chạy `create-webkit-app` không có `--webkit-path` trên CI (sau khi có tag) và `go mod download` thành công.

### [OPS-02] Không có release gate nhất quán giữa tag, Chart, CHANGELOG và package version
- Severity: Medium
- Priority: P0
- Confidence: High
- Status: Confirmed (theo đọc workflow; không có job nào kiểm tra)
- File: `.github/workflows/ci.yml` · Lines: 4-6, 602-681 · Component: CI release path
- Evidence:
  - `ci.yml:4-6`: `push: tags: ["v*"]`.
  - `ci.yml:635`: `type=semver,pattern={{version}}`; `ci.yml:649`: `VERSION=${{ github.ref_name }}`.
  - Không có bước nào so sánh `v1.0.0` với `deploy/helm/webkit/Chart.yaml` (`version: 1.0.0`, `appVersion: "1.0.0"`), `CHANGELOG.md` (`## [1.0.0] - 2026-12-12`), `web/packages/*/package.json` (`1.0.0`), hay `README.md` (`Phiên bản hiện tại: 1.0.0`).
  - Không có job tạo GitHub Release hay ghi chú phát hành; `version-packages.yml` chỉ mở PR thủ công.
- Root cause: Release là "chưa kích hoạt", nên gate chỉ được viết cho build/scan. Khi kích hoạt, tag có thể đẩy image với version lệch so với Chart/CHANGELOG.
- Impact: Tag `v1.0.1` có thể đẩy image chạy được nhưng Chart vẫn `appVersion 1.0.0`; không có changelog section cho tag; không có `latest`/major tag.
- Recommendation: Thêm job `release-check` chạy trên `v*` (và có thể trên PR thay đổi version files): so sánh tag với `Chart.yaml` (`version` và `appVersion`), `CHANGELOG.md` (có section `## [X.Y.Z]`), và `package.json` của các gói; fail nếu lệch. Thêm bước tạo GitHub Release từ CHANGELOG khi tag được đẩy. Xem xét cờ `--provenance`/SLSA cho `build-push-action`.
- Alternative: Dùng `release-please` hoặc `changesets` có publish gate (nhưng cần quyết định của chủ dự án, xem `docs/RELEASING.md`).
- Effort: S (gate), M (release automation)
- Breaking change: No
- Verification: Đẩy thử tag không khớp trên nhánh thử và thấy job đỏ; tag khớp thì pass.

### [OPS-03] Dependabot không phủ Go modules và npm
- Severity: Medium
- Priority: P1
- Confidence: High
- Status: Confirmed
- File: `.github/dependabot.yml` · Lines: 1-15 · Component: dependency management
- Evidence:
  - `.github/dependabot.yml:1-3`: "npm và Go modules được nâng cấp bằng tay (phiên bản đúng đã phát hành ≥ 2 tuần, xem docs/RELEASING.md), nên không liệt kê ở đây."
  - Chỉ có hai ecosystem: `docker` (`/deploy`) và `github-actions` (`/`).
  - Có `go.mod` (~40 require trực tiếp), `web/package-lock.json`, `tools/webkit-plugin/package-lock.json`.
- Root cause: Chủ ý (đã ghi trong comment) để tránh PR dày đặc; nhưng không có cơ chế thay thế cho cập nhật bảo mật định kỳ ngoài OSV/npm audit/govulncheck chạy trên PR.
- Impact: Bản vá cho dependency Go/npm chỉ đến khi có người nâng tay; gate hiện tại chỉ báo lỗ hổng đã biết ở thời điểm chạy, không báo "có bản mới". `npm audit` và `govulncheck` chỉ chặn ở mức high/đã khai báo.
- Recommendation: Bật Dependabot cho `gomod` và `npm` (`web`, `tools/webkit-plugin`) chỉ với nhóm `security-updates` và `schedule: monthly`, hoặc đặt `open-pull-requests-limit: 1` và nhóm minor/patch. Giữ quy tắc "≥ 2 tuần" bằng `cooldown` (có trong Dependabot v2).
- Alternative: Renovate với cùng cooldown.
- Effort: S
- Breaking change: No
- Verification: Có PR Dependabot đầu tiên cho gomod/npm; `osv-scanner` và `govulncheck` vẫn xanh.

### [OPS-04] Tag nổi (floating) trong Makefile, dev compose và một số công cụ CI
- Severity: Medium
- Priority: P1
- Confidence: High
- Status: Confirmed
- File: `Makefile`, `docker-compose.yml`, `.github/workflows/ci.yml`, `deploy/helm/promtool.sh` · Lines: Makefile:1, compose:29,42,53, ci.yml:96,584,590,463 · Component: reproducibility
- Evidence:
  - `Makefile:1`: `GO_IMG ?= golang:1.26` (không digest); `ci.yml:22-23`: `public.ecr.aws/docker/library/golang:1.26` (không digest). Dockerfile thì có digest (`deploy/Dockerfile:23`).
  - `docker-compose.yml:29`: `image: postgres:16`; `:42` `axllent/mailpit:v1.21`; `:53` `redis:7.2-alpine` (không digest).
  - `ci.yml:96`: `docker run ... ghcr.io/yannh/kubeconform` (không tag, không digest → luôn lấy latest).
  - `ci.yml:584`: `securego/gosec@4d3f3591... # master` (SHA nhưng comment ghi nhánh `master`; phiên bản gosec theo action).
  - `deploy/helm/promtool.sh:6`: mặc định `prom/prometheus:v3.16.0@sha256:e04987...`, còn `ci.yml:101` dùng `ghcr.io/prometheus/prometheus:v3.16.0@sha256:a85a695d...`: cùng tag nhưng hai digest khác nhau (hai registry khác nhau).
  - `ci.yml:463`: `pip install schemathesis==4.4.1` (không hash), trong khi `tools/contract/schemathesis.sh:17` dùng image digest-pinned.
  - `ci.yml:129` oasdiff `# main` (SHA, nhưng comment là nhánh).
- Root cause: Pin không đồng nhất giữa Dockerfile (có digest), Makefile/compose/CI (không), và các công cụ gọi thẳng `docker run`.
- Impact: Cùng một lệnh có thể cho kết quả khác theo thời gian; kubeconform có thể đổi hành vi (false positive/negative) mà không có thay đổi trong repo; lint PrometheusRule có thể chạy trên hai bản promtool khác nhau.
- Recommendation: Pin digest cho `GO_IMG`, `postgres`, `redis`, `mailpit`; pin `kubeconform` theo tag + digest; chọn một registry cho promtool và dùng cùng một digest ở Makefile và CI; ghi version gosec cụ thể (`securego/gosec` action có input `version`, nếu dùng) thay vì `master`; thêm `--hash` cho pip hoặc dùng `uv` với lock.
- Alternative: Dùng Renovate/Dependabot docker để cập nhật digest (đã có cho Dockerfile, chỉ cần mở rộng thư mục).
- Effort: S
- Breaking change: No
- Verification: `grep -rn "image:\|docker run" .github Makefile docker-compose.yml` không còn tag nổi; `make promtool` và job CI dùng cùng digest.

### [OPS-05] Dockerfile chạy lifecycle script của npm và lấy `BUILT_AT` không ổn định
- Severity: Low
- Priority: P2
- Confidence: Medium
- Status: Likely (hành vi lifecycle script); Confirmed (cấu hình)
- File: `deploy/Dockerfile`, `.github/workflows/ci.yml` · Lines: Dockerfile:18-20; ci.yml:651 · Component: build reproducibility, supply chain
- Evidence:
  - `deploy/Dockerfile:19`: `npm ci` (không `--ignore-scripts`); CI `tools/webkit-plugin` đã dùng `--ignore-scripts` (`ci.yml:347`) nhưng web thì không.
  - `ci.yml:651`: `BUILT_AT=${{ github.event.head_commit.timestamp }}` — trường này trống ở `pull_request` và `workflow_dispatch`, nên `BuildTime` thành rỗng; `docker-compose.yml:6` dùng `unknown`.
  - `ci.yml:649`: `VERSION=${{ github.ref_name }}` → nhánh `master`/`123/merge` thành version của image.
- Root cause: Build arg lấy từ context sự kiện, không từ `git log`; npm không bị ép tắt script.
- Impact: Bản build không có thời điểm build ổn định; script postinstall chạy trong bước build web (rủi ro chuỗi cung ứng nếu lockfile bị thay đổi); version nhúng vào binary không đúng với ý nghĩa "version".
- Recommendation: Thêm `--ignore-scripts` cho `npm ci` trong Dockerfile nếu các gói không cần script (kiểm tra `esbuild`/`@swc` trước, nhiều gói cần postinstall); lấy `BUILT_AT` bằng `git show -s --format=%cI` hoặc `SOURCE_DATE_EPOCH`; chỉ đặt VERSION từ tag.
- Effort: S
- Breaking change: No
- Verification: Build image hai lần cùng commit, so sánh `webkit --version` (không có `BuildTime` rỗng).

### [OPS-06] Cổng web trong `verify` không được CI chạy đủ
- Severity: Medium
- Priority: P1
- Confidence: High
- Status: Confirmed
- File: `.github/workflows/ci.yml`, `web/package.json` · Lines: ci.yml:60-68, 433-439; package.json `verify` · Component: CI gate
- Evidence:
  - `web/package.json` (script `verify`): `... && npm run check:contrast && npm run check:css-vars && npm run check:budget && npm run storybook:build && npm run knip`.
  - CI chạy `lint`, `check:i18n`, `typecheck`, `check:api`, `knip` (`ci.yml:60-68`), `test` + `build` + `check:budget` (`:433-439`), nhưng **không có** `check:contrast` và `check:css-vars` ở bất kỳ workflow nào (grep: 0 kết quả).
- Root cause: `verify` được viết như "bộ đủ" nhưng CI liệt kê từng bước riêng và bỏ sót hai script.
- Impact: Lỗi tương phản màu và biến CSS (`--`-vars) có thể lọt vào main; "npm run verify" trong README không tương đương với CI.
- Recommendation: Thêm hai bước vào job `lint` hoặc thay các bước rời rạc bằng `npm run verify` (tách Playwright/Storybook a11y vì cần browser). Hoặc ghi trong README rằng CI không chạy `verify`.
- Effort: XS
- Breaking change: No
- Verification: Log CI hiện bước `check:contrast`, `check:css-vars`.

### [OPS-07] Ngưỡng bundle budget khai báo ở hai nơi
- Severity: Low
- Priority: P3
- Confidence: High
- Status: Confirmed
- File: `web/scripts/check-budget.mjs`, `.github/workflows/ci.yml` · Lines: check-budget.mjs:26; ci.yml:441-447 · Component: web performance gate
- Evidence:
  - `check-budget.mjs:26`: `const limitBytes = 152 * 1024;` (README mục Kiểm thử cũng ghi 152 KB).
  - `ci.yml:446`: `test "${TOTAL}" -le 204800` ("Spec 9.2", 200 KB) — chạy sau `check:budget`.
- Root cause: Hai ngưỡng khác nhau, không đồng bộ; ngưỡng 200 KB thừa và dễ hiểu nhầm.
- Impact: Người sửa budget chỉ đổi một nơi; ngưỡng thực tế là 152 KB nhưng gate ghi 200 KB.
- Recommendation: Một nguồn duy nhất (`check-budget.mjs`), xóa bước 200 KB hoặc đọc giá trị từ cùng file.
- Effort: XS
- Breaking change: No
- Verification: Đổi ngưỡng ở một chỗ, CI đổi theo.

### [OPS-08] Chính sách expand-only không được máy kiểm
- Severity: Medium
- Priority: P1
- Confidence: High
- Status: Confirmed
- File: `go/internal/migrations/guard.go`, `docs/runbook.md`, `docs/COMPATIBILITY.md` · Lines: guard.go:1-20; runbook mục 2.0b · Component: migration safety
- Evidence:
  - `docs/runbook.md` (mục 2): "Chỉ migration mở rộng trong bản minor"; mục 2.0b: "Bản MINOR không được chứa loại migration này" (xoá/đổi bảng, cột trong `core`).
  - `guard.go:1-20` mô tả guard: kiểm tra truy cập chéo schema, denylist statement (roles, rules, DROP OWNED, SET ROLE...), regex cho DDL trong schema của module. Không có quy tắc nào chặn `DROP COLUMN`, `DROP TABLE`, `RENAME`, `ALTER ... TYPE` trong `core`.
  - Ví dụ đã có trong core: `go/internal/migrations/core/202612231202_storage_reserve.sql:11-14` (`DROP COLUMN IF EXISTS reserved...`), `202612161110_api_tokens_unused_notified.sql:7`.
  - Các migration này nằm trong chuỗi 1.0 chưa phát hành nên hiện tại không vi phạm; rủi ro xuất hiện sau khi phát hành.
- Root cause: Chính sách chỉ tồn tại ở văn bản; guard được thiết kế cho bảo mật (cross-schema), không cho tương thích ngược.
- Impact: Một PR "dọn dẹp" trong bản MINOR có thể xoá cột và làm hỏng rollback image (mục 2.0b giả định không có điều này); `rolling-upgrade` không bắt được vì nó chỉ thử các bảng cụ thể.
- Recommendation: Thêm kiểm tra CI (có thể trong `go/internal/migrations` hoặc `webkit-plugin check`): so sánh tập migration với `git merge-base` của nhánh; nếu file migration mới chứa `DROP|RENAME|ALTER .* TYPE|SET NOT NULL` thì fail trừ khi có đánh dấu `-- expand-exception: <lý do>` và nhãn MAJOR. Liên kết với `docs/DECISIONS.md`.
- Alternative: Chỉ ghi trong `CONTRIBUTING`/code review checklist (rẻ nhưng không có gate).
- Effort: M
- Breaking change: No (CI mới; chỉ ảnh hưởng PR)
- Verification: PR thử có `DROP COLUMN` trong core phải đỏ; các migration hiện tại (đã phát hành lần đầu chưa) không bị ảnh hưởng vì nằm trước base snapshot.

### [OPS-09] Job `rolling-upgrade` dùng baseline cũ cố định
- Severity: Medium
- Priority: P1
- Confidence: High
- Status: Confirmed
- File: `tools/contract/rolling-upgrade.sh` · Lines: 4 · Component: upgrade/rollback test
- Evidence:
  - `rolling-upgrade.sh:4`: `baseline=3b6dd133d6ba1a5da1ff028e3e667b37096d525d # master after PR #58` (repo hiện ở PR #88).
  - `docs/runbook.md` mục 2.0b: script "cố định commit master sau PR #58 ... trước ...", và "Chưa kiểm rollback qua migration" (cũng xem `docs/drills.md`: "chưa kiểm được rollback qua một migration").
- Root cause: Baseline được ghim tay mà không có quy trình cập nhật khi có release mới.
- Impact: Test chỉ chứng minh binary cũ (cổ) chạy được trên schema mới cho tập bảng đã chọn; không chứng minh "bản đang phát hành trước đó" chạy được trên schema của bản hiện tại. Đây đúng là lỗ hổng rollback mà runbook ghi là giới hạn.
- Recommendation: Khi có tag, đặt baseline = tag phát hành gần nhất (tự tìm bằng `git describe --tags --abbrev=0`), và cập nhật mỗi release (ghi vào `docs/RELEASING.md` checklist). Thêm một kịch bản migration có thay đổi thật (một migration mẫu có cột mới) để kiểm rollback trên schema mới.
- Effort: S
- Breaking change: No
- Verification: Job chạy với baseline = tag mới nhất; thêm assert rằng baseline không cũ hơn tag cuối.

### [OPS-10] 9 alert trong PrometheusRule không có unit test promtool
- Severity: Medium
- Priority: P1
- Confidence: High
- Status: Confirmed
- File: `deploy/helm/webkit/tests/prometheusrule.test.yaml`, `deploy/helm/webkit/templates/prometheusrule.yaml` · Component: observability
- Evidence:
  - `prometheusrule.yaml` có 29 alert (`WebkitHigh5xxRate`, `WebkitHighP95Latency`, `WebkitJobQueueBacklog`, `WebkitFailedLoginSpike`, `WebkitSLOErrorBudgetFastBurn`, `WebkitSLOErrorBudgetSlowBurn`, `WebkitCertificateExpiringSoon`, `WebkitCertificateExpiryCritical`, `WebkitCertificateNotReady`).
  - `tests/prometheusrule.test.yaml` (234 dòng, tiêu đề: "security + audit forward alerts, M2/M5") không có tham chiếu nào tới 9 tên trên (grep: 0 kết quả mỗi tên). Các alert đã test gồm break-glass, MFA, export, audit forward, DB pool, plugin...
  - Các alert SLO burn-rate và 5xx/latency là phần "ảnh hưởng người dùng" nhất nhưng không được test.
- Root cause: Test bắt đầu từ nhóm bảo mật/audit và chưa mở rộng.
- Impact: Ngưỡng hoặc biểu thức sai ở `WebkitHigh5xxRate`/`WebkitSLOErrorBudget*` (ví dụ đổi `le` hay label) không bị phát hiện trước khi triển khai; `promtool check rules` chỉ bắt lỗi cú pháp.
- Recommendation: Viết ít nhất một test "fires" và một "does not fire" cho từng alert trong 9 alert trên, ưu tiên SLO fast/slow burn và 5xx; `promtool test rules` đã có sẵn trong `make promtool`.
- Effort: M
- Breaking change: No
- Verification: `make promtool` (hoặc `HELM=helm deploy/helm/promtool.sh`) xanh với test mới; đếm alert có test = 29.

### [OPS-11] Helm mặc định tắt toàn bộ cảnh báo, scrape và dashboard
- Severity: Medium
- Priority: P1
- Confidence: High
- Status: Confirmed
- File: `deploy/helm/webkit/values.yaml` · Lines: 262-263 (serviceMonitor), 267-268 (prometheusRule), 298-299 (grafanaDashboard), 303 (certManagerAlerts), 410 (tracing) · Component: Helm defaults
- Evidence:
  - `values.yaml:263`: `serviceMonitor: enabled: false`; `:268` `prometheusRule: enabled: false`; `:299` `grafanaDashboard: enabled: false`; `:303` `certManagerAlerts: enabled: false`; `:410` tracing `enabled: false`.
  - README mục Triển khai: "Helm chart ... ServiceMonitor, PrometheusRule, dashboard Grafana, CronJob partitions" và mục Observability liệt kê cùng các thành phần.
- Root cause: Mặc định an toàn cho cluster không có Prometheus Operator, nhưng không có cảnh báo khi cài đặt.
- Impact: Cài mặc định xong không có alert, không scrape `/metrics`, không dashboard. Team dễ tin "đã có observability" khi không có.
- Recommendation: Giữ mặc định tắt (tương thích), nhưng: (a) `NOTES.txt` cảnh báo khi các mục này tắt; (b) mục "Cài lần đầu" trong runbook nêu rõ cần bật `metrics.serviceMonitor.enabled`, `metrics.prometheusRule.enabled`, `monitoring.grafanaDashboard.enabled`; (c) thêm profile values "production" bật sẵn.
- Effort: XS (doc, NOTES), S (values profile)
- Breaking change: No
- Verification: `helm template` với values mặc định không có `kind: PrometheusRule`; ghi rõ trong runbook.

### [OPS-12] Diễn tập DR chỉ một lần, trên một node, và chưa diễn tập rollback qua migration
- Severity: Medium
- Priority: P1
- Confidence: High
- Status: Confirmed
- File: `docs/drills.md`, `docs/runbook.md` · Lines: drills.md:3-18; runbook.md:125 (mục 4, "Diễn tập khôi phục mỗi quý") · Component: rollback, DR
- Evidence:
  - `docs/runbook.md:125`: "Diễn tập khôi phục mỗi quý trên môi trường staging; lưu biên bản."
  - `docs/drills.md`: chỉ một biên bản, "2026-12-14: cụm thử cục bộ" — "k3s v1.30.6 một node trong Docker trên máy dev"; "Chưa diễn tập: cụm nhiều node, ingress thật, Argo CD, CloudNativePG/pgBackRest với kho đối tượng ngoài cụm, dữ liệu cỡ production, rollback qua migration".
  - Kết quả tốt: PITR đúng mốc, 25 giây dựng lại, rollback không lỗi 773/773 request (cùng schema).
- Root cause: Diễn tập được làm như một lần kiểm chứng, chưa thành lịch.
- Impact: RPO/RTO (≤ 15 phút / ≤ 4 giờ) chưa được đo trên hạ tầng thật; không có bằng chứng restore trên kho đối tượng ngoài cluster (chính là phần rủi ro nhất); không có biên bản "quý" nào.
- Recommendation: Đặt lịch diễn tập (quý) với checklist cố định (restore từ bản sao ngoài cụm, đo RPO/RTO thực, `anonymize-copy`, kiểm chuỗi audit `hash_chain`); thêm một kịch bản diễn tập rollback qua migration mới (sau khi có OPS-08 và tag).
- Effort: M (vận hành, không phải code)
- Breaking change: No
- Verification: Có biên bản thứ hai trong `docs/drills.md` với RPO/RTO đo được; checklist trong runbook.

### [OPS-13] Package npm không đánh dấu `private` trong khi publish đang tạm dừng
- Severity: Low
- Priority: P1
- Confidence: High
- Status: Confirmed
- File: `web/packages/*/package.json` · Component: package publishing
- Evidence:
  - `webkit-app`, `webkit-core`, `webkit-testkit`, `webkit-ui` đều `version 1.0.0`, không có `"private": true`, `publishConfig.registry = https://npm.pkg.github.com`.
  - `docs/RELEASING.md` ghi "CHƯA KÍCH HOẠT"; `version-packages.yml` không có `publish`. Hiện không có nơi nào gọi `npm publish`.
- Root cause: Cấu hình publish được chuẩn bị sẵn; chưa có chốt chặn.
- Impact: Một lệnh `npm publish` thủ công từ máy dev (hoặc `changeset publish` khi ai đó thêm bước) sẽ đẩy gói lên registry của tổ chức, trái với trạng thái "tạm dừng".
- Recommendation: Thêm `"private": true` (hoặc `"publishConfig": {"access": "restricted"}` + `prepublishOnly` chặn) cho đến khi kích hoạt; khi kích hoạt, bỏ cờ trong cùng PR với changeset.
- Effort: XS
- Breaking change: No (nhưng `private` chặn `npm publish` và cần bỏ khi kích hoạt)
- Verification: `npm publish --dry-run` trong `web/packages/webkit-ui` báo lỗi private.

### [OPS-14] Cổng dev trong README: `docker compose up -d` khởi động cả app và cổng 8080
- Severity: Low
- Priority: P2
- Confidence: High
- Status: Confirmed
- File: `README.md`, `docker-compose.yml` · Lines: README:52-57, 69-84; compose:62-100 · Component: new-developer experience (cấu hình)
- Evidence:
  - `README.md:55`: "docker compose up -d  # Postgres 16 ... + Mailpit ... + Redis".
  - `docker-compose.yml:78-92`: service `webkit` (build từ `deploy/Dockerfile`, `restart: unless-stopped`, cổng `8080:8080` và `127.0.0.1:9090`) và `migrate` cũng nằm trong lệnh `up -d` mặc định (không có `profiles`).
  - README bước 3 chạy `go run ./cmd/server serve` ở `:8080` → xung đột cổng nếu chạy song song.
  - README bước 2 nói "không cần cài Go", nhưng bước 3 dùng `go run` trực tiếp; Makefile không có target `serve`/`run`.
- Root cause: Compose dành cho chạy toàn bộ stack, nhưng README mô tả như hạ tầng nền.
- Impact: Lần đầu, người mới chờ build image Node+Go (chậm), gặp lỗi cổng trùng, hoặc không biết app đã chạy trong Docker.
- Recommendation: Đặt `webkit` và `migrate` vào `profiles: ["app"]` (hoặc tách `docker-compose.infra.yml`), đổi README bước 1 thành "infra", và thêm `make serve` (`go run ./cmd/server serve`) để Docker-only có đường chạy.
- Effort: S
- Breaking change: No (nếu ai đó đang dựa vào `up -d` chạy app thì cần ghi chú)
- Verification: `docker compose up -d` chỉ khởi động db/redis/mailpit; `make serve` chạy được khi có Go.

### [OPS-15] Mục chạy đa nền tảng chưa được ghi
- Severity: Info
- Priority: P3
- Confidence: Medium
- Status: Likely
- File: `Makefile`, `deploy/helm/promtool.sh`, `tools/contract/*.sh`, `tools/contract/rolling-upgrade.sh` · Component: cross-platform
- Evidence: Makefile dùng `$(PWD)`, `$$(id -u)`, `sh -c`; các script dùng bash, `mktemp`, `openssl`, `jq`. README không nêu hỗ trợ Windows.
- Root cause: Chỉ kiểm trên Linux/macOS.
- Impact: Dev Windows phải dùng WSL2 mà không biết; `docker run -v "$(PWD)"` khác hành vi trên Windows path.
- Recommendation: Ghi rõ "Linux/macOS hoặc WSL2" trong README Bắt đầu nhanh.
- Effort: XS
- Breaking change: No
- Verification: Đọc README.

## 5. Đề xuất điểm hạng mục

| Hạng mục | Điểm | Lý do đạt | Lý do trừ | Confidence | Điều kiện nâng điểm |
|---|---|---|---|---|---|
| CI/CD gate & bảo mật pipeline | 7.5/10 | Pin SHA, permissions tối thiểu, đủ scanner, cosign/SBOM/Trivy, rolling-upgrade, perf 3 tầng | Tag nổi (OPS-04), gate web chưa đủ (OPS-06), tool không pin đồng nhất | High | Pin digest toàn bộ; thêm `verify` vào CI |
| Build reproducibility | 6/10 | Dockerfile digest, `-trimpath`, `CGO_ENABLED=0`, go.sum | Makefile/compose tag nổi, `BUILT_AT` không ổn định, npm scripts chạy trong build | Medium | OPS-04, OPS-05 |
| Dependency management | 5.5/10 | OSV, govulncheck, npm audit, go-licenses, Dependabot cho Actions/Docker | Không Dependabot cho Go/npm (OPS-03) | High | OPS-03 |
| Release / SemVer / changelog | 2/10 | CHANGELOG có [Unreleased] và [1.0.0], có workflow tag | 0 tag; mặc định trỏ v1.0.0 chưa có (OPS-01); không gate (OPS-02); publish chưa có chốt (OPS-13) | High | Cắt tag v1.0.0 đồng bộ, release-check job |
| Observability | 7/10 | 29 alert trên metric thật, SLO burn-rate, security alerts, OTel tuỳ chọn, dashboard JSON | 9 alert không test (OPS-10), Helm mặc định tắt (OPS-11) | High | OPS-10, OPS-11 |
| Rollback & migration safety | 5.5/10 | Chính sách rõ, rolling-upgrade job, không goose down, role DDL tách | Expand-only không máy kiểm (OPS-08), baseline cũ (OPS-09) | Medium | OPS-08, OPS-09 |
| DR / vận hành | 6/10 | Runbook PITR chi tiết, drill thật có lỗi đã sửa | Một drill, một node, chưa diễn tập rollback migration, chưa kho ngoài cụm (OPS-12) | Medium | Hai biên bản drill trở lên với RPO/RTO đo được |
| Tổng thể DevOps | 6.5/10 | Nền tảng và kỷ luật tài liệu tốt; gate bảo mật mạnh | Chưa có release thật, một số gate và mặc định Helm chưa đúng với mô tả | Medium | Xử lý OPS-01, OPS-02, OPS-08, OPS-10, OPS-12 |

## 6. Những gì chưa xác minh được

- Chưa chạy được GitHub Actions thật: không biết các job có xanh trên `master` hiện tại, thời gian chạy, hay các action SHA có còn tồn tại (chỉ xác nhận định dạng SHA 40 ký tự).
- Chưa kiểm tra digest/tag còn hiệu lực trên registry (`public.ecr.aws`, `ghcr.io`, `docker.io`); chưa biết `ghcr.io/yannh/kubeconform` hiện có tag gì.
- Chưa render Helm bằng `helm` thật, chưa chạy `promtool` thật, chưa chạy `kubeconform`; các kết luận OPS-10/OPS-11 dựa trên đọc template và values.
- `gitleaks-action@v3` có thể yêu cầu license cho tổ chức (không kiểm tra được từ repo).
- Kết quả perf (budgets) không được đọc lại ở đây; không có số liệu nào được suy ra.
- Không kiểm tra `create-webkit-app` chạy thật (`node --test`) và không chạy `tools/contract/rolling-upgrade.sh` (cần Docker và cổng trống).
- Không kiểm tra lịch sử bản diễn tập ngoài `docs/drills.md`; nếu có biên bản nằm ngoài repo, đánh giá OPS-12 có thể thay đổi.
