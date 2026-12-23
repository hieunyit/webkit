# 10 — Developer Experience (agent 10-dx, tiền tố DX)

> Nội dung do agent DX Engineer (sonnet) thực hiện; môi trường của agent không cho ghi file `.md`, nên agent điều phối
> lưu nguyên văn kết luận và thêm dấu tiếng Việt. Không thay đổi nhận định, số liệu hay mức độ.

## 1. Phạm vi và phương pháp

Đóng vai developer chưa từng dùng framework. Tài liệu đã đọc: `git show HEAD:README.md`, `docs/guides/module-authoring.md`
(592 dòng), `docs/COMPATIBILITY.md`, `CHANGELOG.md`, runbook, `examples/hello`, `plugins/inventory`.

Đã chạy thật, chỉ trong scratch (`/tmp/claude-1000/s/543029975273/scratchpad/10-dx/my-app`):

| Bước | Lệnh | Kết quả |
|---|---|---|
| Scaffold | `create-webkit-app my-app --module orders --webkit-path /home/sysadmin/webkit` | 0,18 s; 33 file, 1021 dòng |
| Build Go | `go mod tidy && go build ./... && go vet ./...` (Docker) | **PASS**, 1 phút 57 giây (gồm tải module) |
| Test | 1 test tự viết bằng `testkit.New` (module orders, `Allow("orders:read")`) | **PASS** |
| Lỗi guard | 1 module có route thiếu guard | Build lỗi đúng như mô tả (DX-05) |
| Web | `npm install` trong `my-app/web` (gói `file:` trỏ vào repo) | 59 s, **không cần credential** |
| Web build | `npm run build` (gen:api + tsc + vite) | **PASS**, 22 s |
| CLI | `go run ./cmd/server routes` không có env | Báo lỗi cấu hình (DX-04) |

Giới hạn:
- Không chạy `serve`, `migrate`, `create-admin` (cần DB). Một lần `go run ./cmd/server serve` (container do agent tạo)
  không trả kết quả sau 120 s và đã được agent dừng; nguyên nhân không rõ (có thể biên dịch chậm khi máy bận).
- Không nâng cấp thật, không đo hot reload thực tế.
- Thời gian là ước lượng từ các lần chạy trên; giả định đã có Docker, Node, mạng và checkout webkit đã build `dist` của web packages.

## 2. Tóm tắt

- Con đường "hello" **chạy được**: scaffold → `go mod tidy` → build → test → web build đều xanh; không cần token GitHub
  Packages khi dùng `--webkit-path`.
- Ước lượng time-to-first-success (build + test xanh, chưa tới đăng nhập thật): **~10–15 phút** nếu đã có checkout đã
  build `web/packages/*/dist` và có mạng; cộng vài phút cho DB/Redis.
- Project sinh ra **gắn cứng đường dẫn tuyệt đối** của máy tác giả (`replace`, `file:`, `PLUGIN_CLI`) — không chia sẻ/commit
  được khi chưa publish (DX-02).
- Scaffold chỉ có 1 route stub trả `{"items":[]}`, không CRUD, không test (DX-01).
- Guide viết module là phụ lục theo ticket (L1, M4, X8…), không có đường học tuyến tính (DX-03).
- Thông báo lỗi startup (config, route thiếu guard) **tốt** (gom nhiều lỗi, nêu tên env), nhưng thiếu hướng dẫn sửa (DX-04, DX-05).
- Không có hot reload cho Go (DX-06); web có Vite HMR và proxy `/api` sẵn (điểm cộng).
- Upgrade: COMPATIBILITY + CHANGELOG [Unreleased] ghi "Phá vỡ" khá chi tiết, nhưng không có bước nâng cấp cho project sinh từ scaffold (DX-07).

## 3. Điểm mạnh

- `examples/hello/hello.go` + `hello_test.go`: 56 dòng (cả hai file), test 401/403/200 bằng
  `testkit.New(t, testkit.Allow(...), mod)`, không cần DB; bản sao trong scratch chạy được.
- Route thiếu guard: Build **fail sớm**, có tên route —
  `route GET /api/v1/x: missing module.Require(...), module.Authenticated() or module.Public()` (go/webkit/router.go:94), hiện ngay trong `go test`.
- Lỗi config gom nhiều lỗi một lần, nêu tên env: `db.url: required (env WEBKIT_DB_URL); keys.page_token: requires env WEBKIT_KEYS_PAGE_TOKEN ...`.
- `make env` sinh `.env` với khoá ngẫu nhiên + `WEBKIT_APP_DEPLOY_ENV=dev`; `make db` dùng `docker compose up -d --wait`;
  README sinh ra có quy trình first-run 5 bước rõ ràng.
- Godoc có doc comment và example (ví dụ `go/platform/crud`); `docs/COMPATIBILITY.md` nêu từng phiên bản kèm file nguồn;
  bảng đo boilerplate của inventory (guide dòng 366+) là thông tin DX hiếm có.
- `webkit-plugin new <id> --crud --fields` sinh CRUD đầy đủ (Go, OpenAPI, migration, frontend, i18n, test) — đường ngắn nhất
  tới CRUD thật, nhưng nằm trong CLI plugin trong khi plugin đang tạm dừng (DX-01).
- Frontend: `createTypedClient<paths>` sinh type từ OpenAPI; `defineModule({routes, nav, i18n})` khai báo gọn; có `.d.ts` đi kèm gói.

## 4. Findings

### [DX-01] Scaffold không có CRUD, không có test, không chỉ đường tới CRUD
- Severity: Medium · Priority: P1 · Confidence: High · Status: Confirmed
- File: tools/create-webkit-app/index.mjs; output `my-app/modules/orders/module.go` · Lines: module.go 53-66 (sinh ra) · Component: create-webkit-app
- Evidence: route duy nhất `r.GET("/orders", m.handleList, ...)` trả `httpx.JSON(w, 200, map[string]any{"items": []any{}})`.
  Migration tạo bảng `orders.orders` nhưng không có code nào dùng. Không có `*_test.go` trong 33 file sinh ra. Sau khi thêm test
  import `testkit`, `go build` báo `go: updates to go.mod needed`, phải chạy lại `go mod tidy` (~2 phút).
- Root cause: scaffold tối thiểu; CRUD thật nằm ở `plugins/inventory` (2659 dòng Go kể cả test; 715 dòng viết tay theo guide
  dòng 366-404) và generator `webkit-plugin new --crud`, nhưng README/guide không nói rõ hai đường này.
- Impact: bước "làm CRUD đầu tiên" tốn thời gian nhất — phải đọc 592 dòng guide và chép từ inventory. Boilerplate ước tính
  cho một CRUD module thật: 500-700 dòng Go + migration + OpenAPI + trang list/form (ước lượng theo số liệu của guide, chưa đo).
- Recommendation: (1) scaffold sinh thêm `module_test.go` mẫu (401/403/200) và README sinh ra ghi "bước tiếp theo: thêm CRUD, xem …";
  (2) thêm cờ `--crud` cho create-webkit-app (tái dùng generator của `webkit-plugin new --crud`) hoặc link rõ từ guide.
- Alternative: chỉ thêm mục "Tutorial: CRUD đầu tiên trong 30 phút" vào guide.
- Effort: M · Breaking change: No
- Verification: dev mới đi từ scaffold tới một CRUD có test xanh mà không đọc code inventory.

### [DX-02] Project sinh ra ghim đường dẫn tuyệt đối của máy tác giả và tag chưa tồn tại
- Severity: Medium · Priority: P1 (chặn khi lên bản đầu tiên; hiện là chế độ dev nội bộ) · Confidence: High · Status: Confirmed
- File: my-app/go.mod, my-app/web/package.json, my-app/Makefile · Lines: go.mod 7; package.json 17-19; Makefile 6 · Component: create-webkit-app
- Evidence: `replace github.com/hieunyit/webkit => /home/sysadmin/webkit`;
  `"@hieunyit/webkit-app": "file:/home/sysadmin/webkit/web/packages/webkit-app"`;
  `PLUGIN_CLI ?= node /home/sysadmin/webkit/tools/webkit-plugin/bin/webkit-plugin.mjs`. `go.mod` yêu cầu `v1.0.0` nhưng chưa có tag.
  Build lần đầu: `missing go.sum entry for module providing package github.com/jackc/pgx/v5/stdlib ...` cho tới khi `go mod tidy`;
  bước này chỉ có trong README *của project sinh ra*, không có trong README gốc mục "5. Tạo dự án mới". Web cần
  `npm run build:libs` ở checkout trước (README gốc có nói nhưng dễ bỏ sót).
- Root cause: publish đang tạm dừng (README HEAD nói rõ) — hệ quả có chủ ý, nhưng vẫn là ma sát thật.
- Impact: không clone/chia sẻ project cho đồng đội được; CI của project sinh (`.github/workflows/ci.yml`) không thể xanh trên runner khác; đổi vị trí checkout là hỏng.
- Recommendation: khi dùng `--webkit-path`, ghi đường dẫn tương đối hoặc qua `go.work`/`.npmrc` riêng (không commit); cho
  `create-webkit-app` tự chạy `go mod tidy` (có cờ `--no-tidy`); đưa `go mod tidy` + `build:libs` vào README gốc; khi publish, go.mod trỏ vào tag thật.
- Alternative: dùng `go.work` và npm workspace trỏ vào checkout thay cho `replace`/`file:`.
- Effort: S · Breaking change: No
- Verification: clone project sang thư mục/máy khác, làm theo README, build xanh.

### [DX-03] Guide viết module là phụ lục theo ticket, không có đường học tuyến tính
- Severity: Medium · Priority: P1 · Confidence: High · Status: Confirmed
- File: docs/guides/module-authoring.md · Lines: 3, 5, 7-584 · Component: docs
- Evidence: dòng 5: `<!-- Các agent khác (L2, L3) thêm mục của mình bên dưới, mỗi mục một tiêu đề ## . -->`. Tiêu đề dạng `(L1)`,
  `(M4, RBAC-06/SEC-09)`, `(X8)`, `(J1)`; mỗi mục kết thúc bằng tên test `TestL_D1_*`. "Worked example" ở dòng 366, giữa tài liệu;
  không có mục "Bắt đầu" giải thích `Module`/`Routes`/`Init` và vòng đời `Init → Routes → Migrations` trước khi vào pagination.
- Root cause: tài liệu tích luỹ theo "wave" của agent, chưa được tổng hợp thành hướng dẫn.
- Impact: dev mới gặp `Deps.Pages` (mục 2) trước khi biết `module.Base`; mã ticket vô nghĩa với người ngoài.
- Recommendation: tách (a) "Quickstart: module đầu tiên" ~100 dòng dùng hello + CRUD tối thiểu; (b) "Tham chiếu theo chủ đề"
  (giữ các mục, bỏ mã ticket khỏi tiêu đề, chuyển tên test xuống cuối/bảng); (c) xoá comment dòng 5.
- Effort: M · Breaking change: No
- Verification: 3 developer mới đi từ quickstart tới route + permission + test mà không cần mở phần khác của guide.

### [DX-04] Thông báo lỗi config/startup tốt nhưng thiếu hướng dẫn sửa và lộ mã nội bộ
- Severity: Low · Priority: P2 · Confidence: High · Status: Confirmed
- File: validate config (go/platform/config) · Lines: n/a (chạy `go run ./cmd/server routes`) · Component: config / CLI
- Evidence: `error: invalid config: db.url: required (env WEBKIT_DB_URL); keys.page_token: requires env WEBKIT_KEYS_PAGE_TOKEN when app.deploy_env=production (SECREV L1)`,
  sau đó **in lại cùng lỗi** dưới dạng JSON log (`"msg":"webkit stopped"`). `webkit.yaml` sinh ra có `deploy_env: production`
  mặc định, nên lần chạy local đầu tiên luôn rơi vào nhánh production. Chưa xác minh validator có liệt kê đủ mọi khoá thiếu không.
- Root cause: validator mô tả kỹ thuật chính xác nhưng không có "làm gì tiếp".
- Impact: nhỏ; dev sẽ tìm ra `make env`, nhưng chỉ sau khi đọc README sinh ra.
- Recommendation: thêm gợi ý "Dev nhanh: chạy `make env` (tạo .env có khoá ngẫu nhiên, `WEBKIT_APP_DEPLOY_ENV=dev`)"; bỏ `(SECREV L1)`
  khỏi thông báo người dùng; chỉ in lỗi một lần.
- Alternative: lệnh `webkit doctor` kiểm tra mọi biến còn thiếu và in mẫu `.env`.
- Effort: S · Breaking change: No
- Verification: chạy `serve` không env → lỗi không lặp, có gợi ý, không có mã ticket.

### [DX-05] Lỗi "route thiếu guard" không có hướng dẫn sửa
- Severity: Low · Priority: P2 · Confidence: High · Status: Confirmed
- File: go/webkit/router.go · Lines: 91, 94 · Component: kernel
- Evidence: `route GET /api/v1/x: missing module.Require(...), module.Authenticated() or module.Public()` — đúng và cụ thể, nhưng
  `Public()` được liệt kê ngang hàng với `Require`, không ghi chú "Public bỏ qua mọi xác thực" (godoc router.go:74 chỉ nói "Use sparingly");
  không có tên module.
- Root cause: thông báo ngắn gọn.
- Impact: nhỏ, nhưng đây là lỗi thường gặp nhất của dev mới.
- Recommendation: `module "bad": route GET /x must declare an access guard. Usually: module.Require("<perm>"). module.Authenticated() = any logged-in user; module.Public() = no login (login/health only). See docs/guides/module-authoring.md#...`.
- Effort: XS · Breaking change: No (nếu test không so khớp chuỗi; cần grep test trước)
- Verification: `go test` với route thiếu guard → thông báo có tên module + gợi ý.

### [DX-06] Không có hot reload cho backend Go
- Severity: Low · Priority: P2 · Confidence: Medium · Status: Likely
- File: my-app/Makefile · Lines: target `dev-server` · Component: tooling
- Evidence: `dev-server: $(WITH_ENV) go run ./cmd/server serve`; không thấy `air`/`reflex`/watch trong Makefile, README, guides.
  Web: Vite HMR và proxy `/api` → `http://localhost:8080` có sẵn trong `web/vite.config.ts` của scaffold.
- Impact: mỗi lần sửa Go phải dừng và chạy lại server — thông lệ của Go, không phải lỗi, nhưng chậm với dev quen HMR.
- Recommendation: thêm target `dev-server-watch` dùng `air` hoặc `watchexec` (không thêm dependency vào go.mod), nếu muốn.
- Effort: XS · Breaking change: No
- Verification: sửa handler → server tự khởi động lại.

### [DX-07] Không có hướng dẫn nâng cấp cho project sinh từ scaffold
- Severity: Medium · Priority: P1 (trước khi có người dùng ngoài) · Confidence: Medium · Status: Likely
- File: CHANGELOG.md, docs/COMPATIBILITY.md, docs/RELEASING.md · Lines: CHANGELOG 8-38 · Component: docs/release
- Evidence: CHANGELOG `[Unreleased]` có nhiều mục "Phá vỡ" kèm cách chuyển (ví dụ Redis bắt buộc; T4 `Deps.HTTP.StdClient()`), nhưng
  chưa có tag `v*` nên không thể "nâng cấp" thật; README ghi "Phiên bản hiện tại: **1.0.0**" trong khi [Unreleased] chứa breaking changes.
  Không có công cụ nâng cấp project sinh (ví dụ `create-webkit-app upgrade` hay so sánh template `Makefile`, `ci.yml`,
  `vite.config.ts`, `webkit.yaml`) — các file này sinh một lần rồi thuộc về project.
- Root cause: chưa phát hành nên chưa cần; nhưng template drift là rủi ro DX cơ bản.
- Impact: sau 1.0, project cũ không biết thay đổi template nào áp dụng cho mình (ví dụ `WEBKIT_KEYS_AUDIT_HMAC` trong `make env`).
- Recommendation: khi có tag đầu tiên, thêm `docs/UPGRADING.md` (theo phiên bản, kèm checklist cho project sinh); có thể thêm
  `create-webkit-app --diff <version>`; sửa README thành "1.0.0 (chưa phát hành)".
- Alternative: chỉ thêm mục "Template changes" vào CHANGELOG.
- Effort: M · Breaking change: No
- Verification: nâng 1.0.0 → 1.1.0 trên project sinh chỉ bằng UPGRADING.md.

### [DX-08] `create-webkit-app --help` không liệt kê `--webkit-path`
- Severity: Low · Priority: P3 · Confidence: High · Status: Confirmed
- File: tools/create-webkit-app/index.mjs · Lines: 42 (parse `--webkit-path`), 835/841 (exit) · Component: CLI
- Evidence: `--help` in `Usage: create-webkit-app <app-name> [--module <name>] [--dir <path>] [--go-module <path>] [--base-url <url>] [--primary <#rrggbb>] [--owner <@org/team>]`
  — thiếu `--webkit-path`, cờ **duy nhất** dùng được khi chưa publish; không mô tả từng cờ.
- Impact: dev chạy `--help` không thấy lựa chọn cần thiết nhất.
- Recommendation: thêm `--webkit-path <dir>` vào usage + một dòng mô tả cho mỗi cờ.
- Effort: XS · Breaking change: No
- Verification: `--help` liệt kê đủ mọi cờ được parse.

## 5. Đề xuất điểm hạng mục: **6.5/10**

- Đạt: đường scaffold → build → test → web build chạy thật, không cần credential; lỗi startup cụ thể; testkit không cần DB;
  có generator CRUD; bản đồ tương thích rõ; vòng lặp web có HMR + proxy.
- Trừ: scaffold không có đường tới CRUD đầu tiên (DX-01); tài liệu viết module không có đường học (DX-03); ghim đường dẫn máy (DX-02);
  chưa có quy trình nâng cấp (DX-07); không hot reload Go.
- Confidence: Medium — chưa thử với developer mới thật (agent đóng vai); chưa chạy `serve`/`migrate`.
- Điều kiện nâng điểm: quickstart tuyến tính + scaffold có CRUD/test + project sinh không ghim đường dẫn + UPGRADING.md.

## 6. Chưa xác minh được

- `serve`, `migrate`, `create-admin`, đăng nhập lần đầu, `docker build deploy/Dockerfile`.
- Hot reload thực tế; độ chính xác của số liệu boilerplate trong guide (dòng 366-404).
- `webkit-plugin new --crud` (chỉ đọc `--help`, chưa chạy).
- Chất lượng thông báo lỗi cho các lỗi khác (thiếu từng `WEBKIT_KEYS_*` riêng lẻ, config sai kiểu).
- IDE/autocomplete: chỉ đọc mã nguồn; có `.d.ts` và godoc, chưa kiểm type hints của generics trong IDE.
- Time-to-first-success là ước lượng từ các lần chạy trên máy audit, không phải đo trên developer thật.
