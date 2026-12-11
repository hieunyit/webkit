# Quy tắc chung cho mọi agent (đọc kỹ trước khi làm)
Dự án: hiện thực repo khung **webkit 1.0** theo đặc tả `docs/spec.txt` (tiếng Việt, mỗi dòng 1 đoạn). CHỈ đọc các khoảng dòng được giao (dùng `sed -n 'A,Bp' docs/spec.txt`) để tiết kiệm token; muốn tra thêm thì `grep -n` trước.
Mục 1-11 (dòng 1-1209) là chuẩn khung; từ dòng 1210 là tab "Chuẩn API" (quy ước API, mã lỗi, danh mục endpoint lõi).

## Công nghệ (KHÔNG đổi)
Go 1.26 + chi + pgx/v5 + sqlc + goose; slog; Prometheus; OpenTelemetry. React+TS+Vite, Tailwind+shadcn/ui, TanStack Table/Query/Router, react-hook-form+zod, i18next (vi mặc định, en). PostgreSQL 16 (ltree, pg_trgm). Không Redis, không broker. Thư viện bảo mật: coreos/go-oidc, x/oauth2, go-webauthn, x/crypto/argon2, pquerna/otp.

## Bố cục repo (Go module path: `github.com/fci/webkit`, go.mod ở gốc repo)
- `go/module`      hợp đồng Module/Deps/Router/Permission/Extensions (mục 4.1) — do A0 tạo
- `go/webkit`      App: New(cfg).Use(mods...).Run() — A0 tạo, A7 hoàn thiện wiring
- `go/platform/*`  nền tảng kỹ thuật + middleware — A1
- `go/core/auth`, `go/core/sso`, `go/core/me` (phần phiên/MFA/token) — A2
- `go/core/iam`, `go/core/rbac` — A3
- `go/core/{audit,notify,jobs,dataio,search,settings,privacy,system}` — A4
- `go/migrations/core/*.sql` (goose, schema `core`). Dải số file: A0 00001-00099, A1 00100-00199, A2 00200-00299, A3 00300-00399, A4 00400-00499.
- `api/` (core.openapi.yaml, .spectral.yaml), `deploy/helm/webkit`, `.github/workflows`, `tools/create-webkit-app`, `examples/inventory` — A6
- `web/` npm workspaces: `web/packages/webkit-{core,ui,app}`, `web/apps/demo` — A5

## Luật làm việc
1. CHỈ sửa file trong thư mục mình sở hữu. Cần thứ của agent khác: dùng interface trong `go/module` hoặc ghi yêu cầu vào `docs/progress/<tên-agent>.md` mục "Cần từ agent khác". Không sửa go.mod của người khác trừ thêm dependency (`go get`).
2. Mỗi gói core cung cấp `func Component() module.Module` (hoặc theo hướng dẫn trong `docs/ARCHITECTURE.md` do A0 viết) để A7 ghép vào app.
3. Không có Go cục bộ: build/test bằng Docker:
   `docker run --rm -v "$PWD":/src -w /src -v webkit-gomod:/go/pkg/mod golang:1.26 go build ./... && ... go test ./<pkg>/...`
   Postgres cho test: `docker compose up -d db` (A0 tạo docker-compose.yml).
   Node: có sẵn node 24 + npm (không có pnpm).
4. Viết test cho phần mình (bảng test theo mã tính năng như AUTH-01). Mã gọn, không chú thích thừa.
5. Kết thúc: ghi `docs/progress/<tên-agent>.md` NGẮN (≤40 dòng): đã làm gì theo mã tính năng, còn thiếu gì, lệnh test, yêu cầu tới agent khác. Không in lại code vào output cuối; câu trả lời cuối ≤10 dòng.
6. A0 (Foundation) có thể VẪN ĐANG CHẠY song song. Nếu `docs/ARCHITECTURE.md` chưa có: đọc đặc tả + làm phần không phụ thuộc trước (SQL migration, logic thuần, test, frontend/yaml), rồi chờ bằng vòng `for i in $(seq 30); do [ -f docs/ARCHITECTURE.md ] && break; sleep 30; done` trước khi viết code import `go/module`/`go/webkit`. KHÔNG tự tạo file trong `go/module`, `go/webkit`, go.mod gốc, docker-compose.yml, Makefile.
7. Môi trường headless: chỉ các lệnh sau được phép: docker npm npx node python3 sed grep cat ls find mkdir head tail wc awk cp mv sleep test diff sort cut tr touch echo cd pwd xargs uniq. Không có go/git/rm/curl cục bộ — dùng `docker run ... golang:1.26 ...` cho Go. Ưu tiên công cụ ghi/sửa file có sẵn của bạn thay vì heredoc.
8. (B6) Toolchain Go 1.26; deps đã nâng lên bản vá. Test cần DB: thêm `--network host` và env `WEBKIT_TEST_DB=postgres://webkit:webkit@localhost:5432/webkit?sslmode=disable`.
9. CẢNH BÁO: một lệnh/ghi file bị từ chối sẽ làm phiên của bạn DỪNG NGAY. Chỉ ghi file trong /home/sysadmin/webkit (file tạm: `.orch/tmp/`, KHÔNG dùng /tmp). Chỉ dùng lệnh trong danh sách mục 7 cộng: printf true which env basename dirname stat file tee jq chmod tar gzip make realpath date nl seq. KHÔNG dùng: rm, git, go (trực tiếp), curl, wget, bash -c, sh -c, pnpm, yarn. Xoá file: ghi đè rỗng hoặc bỏ qua.
10. KHÔNG dùng vòng lặp/cấu trúc shell (for, while, if, $(...), subshell) trong lệnh — sẽ bị từ chối và phiên DỪNG. Mỗi lệnh là một lệnh đơn (được nối bằng && giữa các lệnh trong danh sách). Chờ DB: chạy `docker compose up -d --wait db`.
11. Nếu thư mục của bạn đã có code từ lần chạy trước (bị ngắt), ĐỌC và LÀM TIẾP, không viết lại từ đầu.
