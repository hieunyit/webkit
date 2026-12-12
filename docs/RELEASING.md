# Quy trình phát hành webkit

> **TRẠNG THÁI: CHƯA KÍCH HOẠT.** Đóng gói và publish đang tạm dừng theo quyết định của chủ dự án. Tài liệu này chỉ mô tả
> quy trình tương lai. Chưa có workflow publish trong `.github/workflows`, chưa push tag, chưa tạo GitHub release, chưa
> publish gói npm hay chart. Không chạy các lệnh `publish`/`push` bên dưới cho tới khi có quyết định kích hoạt.

Đích dự kiến:

| Sản phẩm | Nơi phát hành | Tên |
|---|---|---|
| Go module | GitHub private repo | `github.com/hieunyit/webkit` (tag `vX.Y.Z`) |
| Gói npm | GitHub Packages (`https://npm.pkg.github.com`) | `@hieuny/webkit-core`, `@hieuny/webkit-ui`, `@hieuny/webkit-app`, `@hieuny/webkit-testkit` |
| Scaffold CLI | GitHub Packages | `@hieuny/create-webkit-app` (`tools/create-webkit-app`, ngoài workspaces) |
| Image | GHCR | `ghcr.io/hieunyit/webkit` (CI hiện đã build/ký image khi push tag `v*`) |
| Helm chart | GHCR (OCI) | `oci://ghcr.io/hieunyit/charts/webkit` |

Version và quan hệ giữa các sản phẩm: [COMPATIBILITY.md](COMPATIBILITY.md#chính-sách-version).

## 0. Việc phải làm trước lần kích hoạt đầu

1. **Scope npm khớp chủ sở hữu.** GitHub Packages yêu cầu scope npm trùng tên user/org sở hữu package. Repo đặt ở
   `hieunyit` còn scope là `@hieuny`: publish `@hieuny/*` chỉ được khi tồn tại user/org GitHub `hieuny` mà token có quyền
   `write:packages`. Nếu không, chọn một trong hai: đổi scope thành `@hieunyit` (đổi tên gói, import, `create-webkit-app`),
   hoặc publish lên npmjs.com private scope `@hieuny`. Ghi quyết định vào `docs/DECISIONS.md`.
2. **Thêm metadata publish vào từng `web/packages/*/package.json`** (chưa làm, vì đang tạm dừng):
   ```json
   "repository": { "type": "git", "url": "git+https://github.com/hieunyit/webkit.git", "directory": "web/packages/webkit-core" },
   "publishConfig": { "registry": "https://npm.pkg.github.com", "access": "restricted" },
   "files": ["dist", "src", "!src/**/*.test.*", "!src/stories"]
   ```
   `src` phải có trong gói: `@hieuny/webkit-ui` export `./styles.css` từ `src/styles/tokens.css`, và Tailwind của dự án
   sinh bởi `create-webkit-app` quét `node_modules/@hieuny/webkit-{ui,app}/src/**`. Hiện chưa có `files`, `npm pack`
   kèm cả test và stories. Kiểm bằng `npm pack --dry-run -w @hieuny/webkit-ui`.
3. **Workflow publish riêng** (`.github/workflows/release.yml`), chỉ chạy khi push tag `v*` hoặc `workflow_dispatch`,
   `needs` toàn bộ job của `ci.yml`, quyền tối thiểu `contents: write` + `packages: write`.

## 1. Go module (private)

Người dùng (dev, CI của dự án downstream):

```sh
go env -w GOPRIVATE=github.com/hieunyit/*      # bỏ qua proxy.golang.org và sum.golang.org cho repo private
git config --global url."https://${GITHUB_TOKEN}@github.com/".insteadOf "https://github.com/"
# hoặc SSH: git config --global url."git@github.com:".insteadOf "https://github.com/"
go get github.com/hieunyit/webkit@v1.0.0
```

`GOPRIVATE` đã bao gồm `GONOSUMDB`/`GONOPROXY`. Trong GitHub Actions dùng token có quyền `contents: read` trên repo
webkit (fine-grained PAT hoặc GitHub App), không dùng `GITHUB_TOKEN` của repo khác vì không đọc được repo private này.

Phát hành: go.mod ở gốc repo nên tag không có tiền tố thư mục.

```sh
git tag -a v1.0.0 -m "webkit 1.0.0"
git push origin v1.0.0          # CHƯA KÍCH HOẠT
```

Trước khi tag: `make lint`, `make test` (có DB), `make check-gen-api`, cập nhật `CHANGELOG.md`, `deploy/helm/webkit/Chart.yaml`
(`appVersion`) và version mặc định `webkitVersion` trong `tools/create-webkit-app/index.mjs` nếu đổi.

## 2. Gói npm bằng changesets

Cấu hình: `web/.changeset/config.json` (`access: restricted`, `baseBranch: master`, nhóm `fixed` cho `@hieuny/webkit-*`,
gói private như `@hieuny/webkit-demo` không được version/publish). CLI: `@changesets/cli` (devDependency của `web/`).

Trong lúc phát triển, mỗi PR đổi gói npm thêm một changeset:

```sh
cd web
npm run changeset            # chọn gói, patch/minor/major, viết mô tả -> web/.changeset/<tên>.md
npx changeset status         # xem các gói sẽ được bump
```

`.npmrc` cho publish và cho người dùng (không commit token; đặt ở `~/.npmrc` hoặc sinh trong CI):

```ini
@hieuny:registry=https://npm.pkg.github.com
//npm.pkg.github.com/:_authToken=${NODE_AUTH_TOKEN}
```

Người dùng cần token `read:packages`; CI publish cần `packages: write` (trong Actions có thể dùng `GITHUB_TOKEN` khi
package gắn với repo này qua trường `repository`). `actions/setup-node` với `registry-url: https://npm.pkg.github.com`
và `scope: '@hieuny'` tự sinh file `.npmrc` này.

Phát hành:

```sh
cd web
npx changeset version        # tiêu thụ changeset, bump version, cập nhật CHANGELOG.md của từng gói và dependency nội bộ
npm install                  # cập nhật package-lock.json theo version mới
npm run verify
# commit "Version packages", rồi:
npm run build
npx changeset publish        # CHƯA KÍCH HOẠT: npm publish các gói chưa có trên registry + tạo git tag @hieuny/webkit-*@X.Y.Z
git push --follow-tags       # CHƯA KÍCH HOẠT
```

Lần đầu (1.0.0): các gói đã ở `1.0.0` và `web/.changeset/webkit-1-0-0.md` là changeset rỗng (không bump), nên bỏ qua
`changeset version` và chạy thẳng `npm run build` rồi `npx changeset publish`. Changeset rỗng bị xoá ở lần
`changeset version` sau.

Có thể thay các bước tay bằng `changesets/action` trong workflow: nó mở PR "Version packages" và publish khi PR được merge.

`@hieuny/create-webkit-app` nằm ngoài workspaces: tăng `version` trong `tools/create-webkit-app/package.json` theo bản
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

1. Nhánh `master` xanh trên CI; `CHANGELOG.md` có mục version mới (chuyển `[Unreleased]` thành `[X.Y.Z] - <ngày>`).
2. `cd web && npx changeset version`, `npm install`, `npm run verify`; sửa `Chart.yaml` (`version`, `appVersion`).
3. Commit "Release vX.Y.Z".
4. Tag `vX.Y.Z` và push: CI hiện có build image `ghcr.io/hieunyit/webkit:X.Y.Z`, quét Trivy, SBOM, ký cosign.
5. Workflow release (cần viết): `changeset publish`, publish `create-webkit-app`, `helm package` + `helm push`,
   tạo GitHub release kèm phần CHANGELOG.
6. Kiểm: `go list -m github.com/hieunyit/webkit@vX.Y.Z` (với GOPRIVATE), `npm view @hieuny/webkit-core@X.Y.Z`,
   `helm show chart oci://ghcr.io/hieunyit/charts/webkit --version X.Y.Z`, rồi sinh một dự án bằng
   `create-webkit-app` và build thử.
