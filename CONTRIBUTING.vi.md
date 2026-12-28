# Đóng góp cho webkit

[English](CONTRIBUTING.md) · **Tiếng Việt**

Repo phát hành theo giấy phép [MIT](LICENSE); đóng góp của bạn được phát hành theo cùng giấy phép. Lỗ hổng bảo mật báo theo [SECURITY.vi.md](SECURITY.vi.md), không mở issue.

## Chuẩn bị

Bạn cần Docker, Node.js ^22.22.2, ^24.15.0 hoặc ≥ 26 (CI dùng 26) và `make`. Các lệnh Go chạy trong image `golang:1.27`, nên không cần cài Go.
Phiên bản đầy đủ: [docs/vi/COMPATIBILITY.md](docs/vi/COMPATIBILITY.md). Dựng môi trường dev: [README](README.vi.md#bắt-đầu-nhanh).

Đọc [luật cứng hay vấp](docs/ai/RULES.md#luật-cứng-hay-vấp) trước khi sửa (áp dụng cho cả người và coding agent).
[docs/ai/INDEX.md](docs/ai/INDEX.md) chỉ tài liệu theo nhiệm vụ; coding agent bắt đầu từ [AGENTS.md](AGENTS.md).

## Quy trình

1. Tạo nhánh từ `master`. Không push thẳng lên `master`.
2. Sửa nguồn trước, rồi chạy generator ([lệnh theo phạm vi](docs/ai/TASKS.md)). Không sửa tay mã sinh, không sửa
   migration đã có.
3. Chạy kiểm tra sát thay đổi trên máy.
4. Mở pull request vào `master`. Mọi thay đổi đi qua PR, và mọi thảo luận trên PR phải được giải quyết trước khi merge.
5. Thay đổi chỉ được coi là đã kiểm chứng khi CI trên PR xanh. Kiểm tra trên máy không thay CI.

## Kiểm tra trên máy

| Phạm vi | Lệnh (chạy từ gốc repo) |
|---|---|
| Go: build, lint | `make build`, `make lint` |
| Go: test không cần database | `make test` |
| API lõi (`api/core.openapi.yaml`) | `make gen-api`, `make check-gen-api`, `npm --prefix web run gen:api`, `npm --prefix web run check:api` |
| Catalog `core_api` | `make core-api-gen`, `make core-api-check`, `make core-api-compat BASE=origin/master` |
| Web | `cd web && npm ci && npm run verify` |
| Plugin | `make plugin-sync`, `make plugin-preflight`, `make plugin-check` (tính năng plugin mới đang tạm dừng) |

Để chạy test cần database, tạo một database riêng cho test (tên phải chứa từ `test`, test sẽ xoá schema `core` trong đó).
`make` chạy container với `--network host` (biến `DOCKER_NET`), nên `localhost` trỏ tới Postgres và Redis của compose:

```sh
docker compose up -d db redis
docker compose exec -T db createdb -U webkit webkit_test   # một lần
WEBKIT_TEST_DB='postgres://webkit:webkit@localhost:5432/webkit_test?sslmode=disable' \
  WEBKIT_TEST_DB_URL='postgres://webkit:webkit@localhost:5432/webkit_test?sslmode=disable' \
  WEBKIT_TEST_REDIS='redis://localhost:6379/0' \
  make test                          # một phần: thêm PKG=./go/module/...
```

Trên Docker Desktop (macOS/Windows), mạng host hoạt động khác Linux: thêm `DOCKER_NET=` vào lệnh `make` và thay
`localhost` trong các URL trên bằng `host.docker.internal`.

Mỗi lượt test cần một cụm PostgreSQL riêng: role của plugin là đối tượng cấp cụm, nên hai lượt chạy cùng lúc trên hai database của cùng cụm có thể lỗi `tuple concurrently updated`.
Không trỏ `WEBKIT_TEST_DB` vào database `webkit` (dữ liệu dev). Test cần database bị skip khi thiếu biến này; thêm `-v`
để thấy.

## Pull request

- Một PR giải quyết một việc. Mô tả lý do, cách đã kiểm và phần chưa kiểm.
- Commit message ngắn, nói rõ thay đổi (tiếng Anh hoặc tiếng Việt).
- Thay đổi người dùng nhìn thấy: thêm một dòng tiếng Anh vào `CHANGELOG.md`, dưới `## [Unreleased]`, mục `### Added`,
  `### Changed`, `### Fixed`, `### Breaking` hoặc `### Migration notes`.
- Sửa `web/packages/**`: thêm changeset (`cd web && npm run changeset`, xem
  [docs/vi/RELEASING.md](docs/vi/RELEASING.md#2-gói-npm-bằng-changesets)).
- Sửa OpenAPI: thêm mục `x-changelog`.
- Thông điệp lỗi API viết bằng tiếng Anh, `code` ổn định.
- Quyết định thiết kế hoặc thay đổi phá vỡ: thêm mục mới ở cuối [docs/DECISIONS.md](docs/DECISIONS.md), không viết lại
  mục cũ.
- Không nới scanner hay lint để qua CI (allowlist, `|| true`, `continue-on-error`). Cần nới thì hỏi người duyệt trước.

## Tài liệu hai ngôn ngữ

Tài liệu cho người dùng webkit có hai bộ trang giống nhau: `docs/en/` tiếng Anh và `docs/vi/` tiếng Việt, cùng đường dẫn,
cùng thứ tự mục, cùng các khối mã. README, CONTRIBUTING và SECURITY ở gốc repo có thêm bản `.vi.md`.

- Sửa một trang thì sửa cả hai bản trong cùng PR. `make docs-check` báo lỗi khi thiếu trang, lệch số mục hoặc số khối mã,
  trang tiếng Anh có câu tiếng Việt, hoặc trang tiếng Việt chưa dịch.
- Trang tiếng Anh chỉ dẫn tới `docs/en/`, trang tiếng Việt chỉ dẫn tới `docs/vi/`.
- Hồ sơ nội bộ (`docs/ai`, `docs/adr`, `docs/architecture`, `docs/plans`, `docs/DECISIONS.md`...) chỉ có một ngôn ngữ mỗi file.

## CI

Branch protection của `master` yêu cầu 13 check của [ci.yml](.github/workflows/ci.yml) phải xanh. Danh sách lưu tại
[.github/branch-protection.json](.github/branch-protection.json):

- Lint (Go, Web, OpenAPI Spectral, Helm); actionlint
- OpenAPI Breaking Change Check (oasdiff); core_api catalog compatibility
- Rolling upgrade and image rollback
- Go Unit & Integration Tests
- Plugins (webkit-plugin check); Plugins (generated CRUD sample)
- Frontend Tests & Bundle Budget
- API Contract (Schemathesis) & E2E; E2E real; Contract fuzz (schemathesis)
- Security Scan (SEC-16 & SEC-24)

Dự kiến các check này sẽ gom vào một check `ci-gate`; cho đến khi đó, danh sách trên có hiệu lực. CI còn chạy các job
khác trên PR (changeset, build image, DAST). Chúng không nằm trong danh sách bắt buộc, nhưng job đỏ vẫn cần được xử lý.
