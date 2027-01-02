# Quy trình phát hành webkit

> Go module được cung cấp từ kho mã công khai. Job phát hành image chạy sau khi CI đạt trên tag phát hành đã push.
> Gói npm và Helm chart vẫn tạm dừng theo quyết định của chủ dự án: chưa có workflow publish trong `.github/workflows`.
> Không chạy các lệnh `publish`/`push` của npm và Helm bên dưới cho tới khi có quyết định kích hoạt.

Đích dự kiến:

| Sản phẩm | Nơi phát hành | Tên |
|---|---|---|
| Go module | GitHub repo public | `github.com/hieunyit/webkit` (tag `vX.Y.Z`) |
| Gói npm | GitHub Packages (`https://npm.pkg.github.com`) | `@hieunyit/webkit-core`, `@hieunyit/webkit-ui`, `@hieunyit/webkit-app`, `@hieunyit/webkit-testkit` |
| Scaffold CLI | GitHub Packages | `@hieunyit/create-webkit-app` (`tools/create-webkit-app`, ngoài workspaces) |
| Image | GHCR | `ghcr.io/hieunyit/webkit` |
| Helm chart | GHCR (OCI) | `oci://ghcr.io/hieunyit/charts/webkit` |

Version và quan hệ giữa các sản phẩm: [COMPATIBILITY.md](COMPATIBILITY.md#chính-sách-version).

## 0. Việc phải làm trước lần kích hoạt đầu

1. **Scope npm khớp chủ sở hữu:** đã xong (2026-12-12). GitHub owner và npm scope đều là `hieunyit`, gói tên `@hieunyit/webkit-*`.
2. **Metadata publish trong từng `web/packages/*/package.json`:** đã xong (2026-12-12). Mỗi gói có:
   ```json
   "repository": { "type": "git", "url": "git+https://github.com/hieunyit/webkit.git", "directory": "web/packages/<gói>" },
   "publishConfig": { "registry": "https://npm.pkg.github.com", "access": "restricted" },
   "files": ["dist", "!dist/**/*.test.*", "src", "!src/**/*.test.*", "!src/**/*.stories.*", "!src/stories"]
   ```
   Gói cũng có `description` và `license: "MIT"` (file `LICENSE` ở gốc repo).

   `src` phải có trong gói:
   - `@hieunyit/webkit-ui` export `./styles.css` từ `src/styles/tokens.css`;
   - Tailwind của dự án sinh bởi `create-webkit-app` quét `node_modules/@hieunyit/webkit-{ui,app}/src/**`;
   - source map trong `dist` trỏ về `src`.

   Sau `build`, mỗi gói chạy `postbuild`: `node ../../scripts/prune-dist.mjs` xoá file trong `dist` không còn source tương ứng
   trong `src`. Vì vậy file build cũ của source đã xoá không lọt vào gói (trước đây có `webkit-app/dist/pages/admin/groups/etag.*`).
   Không xoá cả `dist` trước khi build: như vậy `dist` luôn dùng được, và build song song của gói phụ thuộc không thấy nó biến mất.
   Muốn xoá sạch thì chạy `npm run clean -w <gói>`.

   Kiểm tra bằng:
   ```sh
   cd web && npm run build:libs
   npm pack --dry-run -w @hieunyit/webkit-ui   # tương tự cho core/app/testkit
   ```
   Kết quả kiểm ngày 2026-12-12: không có `*.test.*`, `stories` hay `storybook-static` trong 4 gói:

   | Gói | Số file |
   |---|---|
   | core | 97 |
   | ui | 117 |
   | app | 363 |
   | testkit | 6 |
3. **Workflow publish riêng** (`.github/workflows/release.yml`), chỉ chạy khi push tag `v*` hoặc `workflow_dispatch`,
   `needs` toàn bộ job của `ci.yml`, quyền tối thiểu `contents: write` + `packages: write`.

## 1. Go module

Repo public nên người dùng (dev, CI của dự án downstream) không cần `GOPRIVATE` hay token:

```sh
go get github.com/hieunyit/webkit@v1.0.0
```

Module đi qua `proxy.golang.org` và `sum.golang.org`: một version đã được tải thì được giữ vĩnh viễn, không dời tag sang
commit khác được. Bản lỗi thì phát hành version mới (và khai `retract` trong `go.mod` nếu cần).

Phát hành: go.mod ở gốc repo nên tag không có tiền tố thư mục.

```sh
git tag -a v1.0.0 -m "webkit 1.0.0"
git push origin v1.0.0          # đã làm: tag v1.0.0 có trên origin (commit 487f7e9); các bản sau push tag theo mục 4
```

Trước khi tag: `make lint`, `make test` (có DB), `make check-gen-api`, cập nhật `CHANGELOG.md`, `deploy/helm/webkit/Chart.yaml`
(`appVersion`) và version mặc định `webkitVersion` trong `tools/create-webkit-app/index.mjs` nếu đổi.

## 2. Gói npm bằng changesets

Cấu hình: `web/.changeset/config.json` (`access: restricted`, `baseBranch: master`, nhóm `fixed` cho `@hieunyit/webkit-*`,
gói private như `@hieunyit/webkit-demo` không được version/publish). CLI: `@changesets/cli` (devDependency của `web/`).

Trong lúc phát triển, mỗi PR đổi gói npm (`web/packages/**`) thêm một changeset. CI kiểm điều này: job `changesets` trong
`ci.yml` chạy `npx changeset status --since=origin/<nhánh gốc>`. Nếu thay đổi không cần phát hành, dùng
`npx changeset add --empty`.

Workflow `.github/workflows/version-packages.yml` ("Version Packages") đang **tắt**:
- chỉ chạy bằng tay (`workflow_dispatch`), không có trigger push;
- chỉ mở PR `changeset version`, không publish (không có `changeset publish` hay quyền `packages: write`);
- trong file có chú thích cách kích hoạt.

Các lệnh:

```sh
cd web
npm run changeset            # chọn gói, patch/minor/major, viết mô tả -> web/.changeset/<tên>.md
npx changeset status         # xem các gói sẽ được bump
```

`.npmrc` cho publish và cho người dùng (không commit token; đặt ở `~/.npmrc` hoặc sinh trong CI):

```ini
@hieunyit:registry=https://npm.pkg.github.com
//npm.pkg.github.com/:_authToken=${NODE_AUTH_TOKEN}
```

Người dùng cần token `read:packages`; CI publish cần `packages: write` (trong Actions có thể dùng `GITHUB_TOKEN` khi
package gắn với repo này qua trường `repository`). `actions/setup-node` với `registry-url: https://npm.pkg.github.com`
và `scope: '@hieunyit'` tự sinh file `.npmrc` này.

Phát hành:

```sh
cd web
npx changeset version        # tiêu thụ changeset, bump version, cập nhật CHANGELOG.md của từng gói và dependency nội bộ
npm install                  # cập nhật package-lock.json theo version mới
npm run verify
# commit "Version packages", rồi:
npm run build
npx changeset publish        # CHƯA KÍCH HOẠT: npm publish các gói chưa có trên registry + tạo git tag @hieunyit/webkit-*@X.Y.Z
git push --follow-tags       # CHƯA KÍCH HOẠT
```

**Lần đầu (1.0.0) không chạy `changeset version`.** Bốn gói đã ở `1.0.0`, và cho tới tag đầu tiên mọi changeset phải để
frontmatter rỗng (không bump): một changeset `patch`/`major` còn lại sẽ đẩy cả nhóm lên 1.0.1 hoặc 2.0.0. PR trước tag đầu
tiên đổi `web/packages/**` thêm changeset rỗng (`npx changeset add --empty`) rồi viết nội dung vào đó và vào CHANGELOG ở gốc
repo. `make release-check TAG=v1.0.0` (và gate `--tag` của CI) đỏ khi còn changeset có bump. Changeset rỗng bị xoá ở lần
`changeset version` đầu tiên; nội dung bản 1.0.0 nằm trong CHANGELOG ở gốc repo. Publish 1.0.0: `npm run build` rồi
`npx changeset publish`.

Bản phát hành publish gói npm phải đặt `WEB_PUBLISHED = true` trong `tools/create-webkit-app/index.mjs` (và sửa test
`R4-OPS-01` trong `test.mjs`) trong commit "Release vX.Y.Z", trước khi publish `create-webkit-app`. Chỉ đặt khi bản đó
thật sự publish npm: chừng nào còn `false`, scaffold chỉ sinh dự án với `--webkit-path` hoặc `--allow-unpublished`.

Có thể thay các bước tay bằng `changesets/action` trong workflow: nó mở PR "Version packages" và publish khi PR được merge.

`@hieunyit/create-webkit-app` nằm ngoài workspaces: tăng `version` trong `tools/create-webkit-app/package.json` theo bản
webkit rồi `npm publish` trong thư mục đó (cùng `.npmrc`).

## 3. Helm chart (OCI)

```sh
helm lint deploy/helm/webkit --strict
helm package deploy/helm/webkit --version 1.0.0 --app-version 1.0.0 -d dist/
echo "$GITHUB_TOKEN" | helm registry login ghcr.io -u <github-user> --password-stdin
helm push dist/webkit-1.0.0.tgz oci://ghcr.io/hieunyit/charts     # CHƯA KÍCH HOẠT
```

Cài từ OCI (Helm ≥ 3.8):

```sh
helm upgrade --install webkit oci://ghcr.io/hieunyit/charts/webkit --version 1.0.0 -n <ns> -f values.yaml
```

Có thể ký chart bằng cosign giống image: `cosign sign ghcr.io/hieunyit/charts/webkit@<digest>`.

## 4. Thứ tự một lần phát hành

Mọi PR thêm mục `### Breaking` vào CHANGELOG phải cập nhật [guides/upgrading.md](guides/upgrading.md) trong cùng PR (trước, sau, việc cần làm, rollback).

1. Mở PR phát hành: `CHANGELOG.md` chuyển `[Unreleased]` thành `[X.Y.Z] - <ngày>`. Gate release-consistency
   (`make release-check`, [ADR-release-state](../adr/ADR-release-state.md)) cho phép đúng version đích được ghi ngày khi chưa có
   tag; version cũ hơn có ngày mà không có tag vẫn đỏ. Kiểm trước bằng `make release-check TAG=vX.Y.Z`.
2. **1.0.0:** không chạy `changeset version` (mục 2); version trong `package.json` và `Chart.yaml` đã là `1.0.0`, chỉ
   `npm run verify`. **Các bản sau:** `cd web && npx changeset version`, `npm install`, `npm run verify`; sửa `Chart.yaml`
   (`version`, `appVersion`) và `webkitVersion` trong `tools/create-webkit-app/index.mjs`.
3. Commit "Release vX.Y.Z". Khi CI của PR xanh, merge bằng merge commit. Không tag trước khi merge: tag luôn gắn vào commit
   đã nằm trên `master`, vì Go proxy giữ một version mãi mãi và không dời tag được. Sau khi merge, chạy
   `Perf large (pre-release)` trên `master` (bắt buộc, xem dưới) và chờ CI của `master` xanh trên đúng merge commit đó.
4. Gắn tag `vX.Y.Z` cho merge commit đó rồi push. Job `build-image` kiểm tra commit của tag thuộc `master`, quét image cục bộ bằng Trivy và tạo SBOM SPDX. Sau khi `ci-gate` đạt, job `publish` kiểm tra các artifact của bản build và push image ứng viên. Job dùng Cosign để ký digest image và chứng thực SBOM, sau đó xác minh cả hai trước khi phát hành tag phiên bản, tag commit và `latest` cho bản ổn định.
5. Workflow release (cần viết; npm đang tạm dừng, xem `WEB_PUBLISHED` ở mục 2): `changeset publish`, publish `create-webkit-app`, `helm package` + `helm push`,
   tạo GitHub release kèm phần CHANGELOG.
6. Kiểm: `go list -m github.com/hieunyit/webkit@vX.Y.Z`, `npm view @hieunyit/webkit-core@X.Y.Z`,
   `helm show chart oci://ghcr.io/hieunyit/charts/webkit --version X.Y.Z`, rồi sinh một dự án bằng
   `create-webkit-app` và build thử.
7. Sau khi gắn tag, trong một PR: đổi `baseline` mặc định của `tools/contract/rolling-upgrade.sh` sang tag mới, và thêm
   migration core mới nhất cùng số migration của tag đó vào `r10Releases` trong `go/internal/platform/pluginiso/schema_upgrade_test.go`.

### Xác minh bản phát hành

| Bằng chứng | Cách xác minh |
|---|---|
| Tag Git | Kiểm tra tag có chú thích `vX.Y.Z` trỏ tới commit dự kiến trên `master`. Lệnh phát hành tạo tag có chú thích và CI kiểm tra commit thuộc nhánh này. |
| Go module | Tải `github.com/hieunyit/webkit@vX.Y.Z` khi bật cơ sở dữ liệu checksum mặc định của Go. Công cụ Go đối chiếu nội dung module với `sum.golang.org`. |
| Image | Lấy digest trên registry từ phần tóm tắt của job publish. Cosign xác minh chữ ký không dùng khoá dài hạn theo định danh workflow CI trên tag phát hành. |
| SBOM | Cosign xác minh chứng thực SPDX JSON cho cùng digest image và định danh workflow. Job publish đối chiếu nội dung chứng thực với tệp SPDX JSON được sinh từ image đã quét. |

### Kiểm hiệu năng Large (bắt buộc trước khi tag)

Ba tầng đo hiệu năng của bộ đọc `core_api` (`tools/core-api-bench`, ngân sách ở `tools/core-api-bench/budgets/`):

| Tầng | Khi nào | Dữ liệu | Ngân sách |
|---|---|---|---|
| Smoke | mỗi PR (job `perf-smoke` của `ci.yml`) | Small: 5.000 user, 100.000 sự kiện audit | `small.txt`, gấp khoảng 5 lần số đo trên máy dev; bắt lỗi lớn |
| Nightly | 20:17 UTC mỗi ngày (`perf-nightly.yml`), tay được | Standard: 50.000 user, 1 triệu sự kiện | `standard.txt` = ngân sách sản phẩm (spec 8.1) |
| Large | trước mỗi lần phát hành (`perf-large.yml`, chỉ `workflow_dispatch`) | Large: 500.000 user, 10 triệu sự kiện, 5 triệu bản ghi plugin | `large.txt` = ngân sách sản phẩm |

Trước khi tag `vX.Y.Z`: Actions, `Perf large (pre-release)`, Run workflow trên `master` (hoặc chạy cùng lệnh trên máy tham chiếu:
`tools/core-api-bench/run.sh large --check tools/core-api-bench/budgets/large.txt -- -stmt-timeout 120s`). Seed mất khoảng 70
phút. Tải artifact `perf-large-<run id>` (`results.json`, `summary.md`, `budgets.txt`, `explain/`) và ghi đường dẫn run vào
phần ghi chú release. Một ngân sách vượt thì không phát hành: sửa truy vấn hoặc index, không nâng ngân sách. Runner của GitHub
chậm hơn máy tham chiếu và có thể thiếu đĩa cho Large (cần khoảng 15 GB); nếu job hết đĩa hoặc vượt sát ngân sách thì chạy lại trên
máy tham chiếu và đính kèm kết quả đó. Workflow này không chạy theo tag và không publish gì.
