# 10 — Developer Experience (DX)

Agent 10-dx (DX Engineer, sonnet) · Phạm vi: `origin/master` 2a0e09e · Prefix: DX

> Môi trường của agent không cho ghi file `.md`; agent điều phối lưu nguyên văn báo cáo agent trả về.

## 1. Phạm vi & phương pháp

Đóng vai developer chưa từng dùng framework:

- Đọc `README.md`, `AGENTS.md`, `plugins/AGENTS.md`, `docs/COMPATIBILITY.md`, `docs/guides/module-authoring.md` (mục lục),
  `examples/hello`, `docs/ai/DEVELOPER-MCP.md`, `CHANGELOG.md` (grep).
- Chạy `create-webkit-app --help`; sinh 2 dự án trong `/tmp/claude-1000/s/543029975273/scratchpad/10-dx/`: `a1` (không
  `--webkit-path`) và `a2` (`--webkit-path /home/sysadmin/webkit`).
- `go mod tidy`, `go build`, `go vet`, `go test` cho `a2` qua Docker `golang:1.26` (mount webkit `:ro`).
- `webkit-plugin new tickets --crud --root a2` rồi `doctor`; `context list` và `--help`.
- Chạy binary `serve` của `a2` trong container với env sai/thiếu để xem thông báo lỗi cấu hình (Redis/DB trỏ `127.0.0.1:1` trong
  container — không kết nối DB/Redis thật; không start server thật; không để lại container nào).
- Không đụng repo, không `npm install`, không chạm DB.
- Giới hạn: không đo UI/web, không đo hot reload, không chạy test cần DB. Thời gian đến thành công là ước lượng (giả định ghi kèm).

## 2. Tóm tắt

- Hai công cụ CLI làm rất tốt: `webkit-plugin new --crud` sinh plugin đầy đủ trong 0,4 s; `doctor` có mã lỗi + hint; `context` chạy ngay không cần cài.
- Với `--webkit-path`, dự án sinh ra build/vet sạch (`go mod tidy` → `build` → `vet`; lần đầu cache lạnh 2 phút 19 giây). Không có
  `--webkit-path` thì không dựng được: `v1.0.0` chưa có tag (DX-01).
- Sau `webkit-plugin new`, `go build` lỗi "updates to go.mod needed" trong khi `doctor` báo OK và `next:` không nhắc `go mod tidy` (DX-03).
- Lỗi cấu hình gom nhiều lỗi một lượt và có gợi ý dev cho Redis, nhưng chứa mã nội bộ (`SECREV L1`, `SEC-18`), không nói định dạng khoá, và in hai lần (DX-04).
- `module-authoring.md` là nhật ký tích luỹ theo ticket (X8, L1, M4…), không phải hướng dẫn tuần tự; thiếu hướng dẫn nâng cấp (DX-05, DX-06).
- Không hot reload cho Go; chạy UI với server thật phải qua HTTPS + proxy tự dựng (DX-07).
- Hướng dẫn tự mâu thuẫn: scaffolder sinh module (`--module orders`), còn AGENTS.md bảo viết nghiệp vụ mới bằng plugin (DX-08).
- Đề xuất điểm: **6,5/10**.

## 3. Điểm mạnh

- **Scaffold plugin có chiều sâu:** `new tickets --crud` sinh 19 file / 1459 dòng (backend, OpenAPI, migration, frontend, i18n, test,
  README) rồi tự `sync`; output hiện diff capability, trạng thái "needs approval" và dòng `next:`. Boilerplate viết tay gần như bằng 0.
- **`doctor` đạt chuẩn DX:** chia nhóm (Environment, Manifest, Approval, SQL…), mỗi cảnh báo có mã (`WEBKIT-ENV-002`), `hint:`, `docs:`.
  Ví dụ: `warn WEBKIT-ENV-002: web/node_modules is not installed ... hint: cd web && npm ci`.
- **`context` chạy ngay:** `webkit-plugin context list` 0,24 s, không cần cài — tra cứu SDK tiện cho cả người và agent.
- **Hello world nhỏ gọn:** `examples/hello/hello.go` 56 dòng, một permission, một route; `testkit.New(t, testkit.Allow("greeting:read"), hello.Module())`
  test route/401/403 không cần Postgres; `go/testkit/testkit.go:1-6` ghi rõ `New` (không DB) và `NewWithDB` (cần `WEBKIT_TEST_DB`).
- **Lỗi cấu hình gom nhiều vấn đề:** `invalid config: db.url: required (env WEBKIT_DB_URL); keys.page_token: requires env WEBKIT_KEYS_PAGE_TOKEN when app.deploy_env=production ...; redis.url: must be rediss://`;
  lỗi Redis có gợi ý "dev: docker compose up -d redis, then redis://localhost:6379/0".
- **Chính sách tương thích rõ:** `docs/COMPATIBILITY.md` có SemVer, định nghĩa thay đổi phá vỡ, bảng nâng cấp/rollback, test chứng minh (`TestR10_UpgradeFromFirstRelease`).
- **Có MCP/Context CLI cho AI agent** và bảng tra theo nhiệm vụ (`docs/ai/INDEX.md`).

## 4. Findings

### [DX-01] Scaffold mặc định (không `--webkit-path`) không resolve được dependency
- Severity: Medium · Priority: P1 · Confidence: High · Status: Confirmed
- File: `tools/create-webkit-app/index.mjs` · Lines: n/a (sinh `go.mod`, `web/package.json`) · Component: create-webkit-app
- Evidence: `a1/go.mod` chỉ có `require github.com/hieunyit/webkit v1.0.0`; `a1/web/package.json:15-17` pin `"@hieunyit/webkit-app": "^1.0.0"`.
  `go mod tidy` cho a1: `reading github.com/hieunyit/webkit/go.mod at revision v1.0.0: unknown revision v1.0.0` (lặp cho từng package).
  README sinh ra bảo `go mod tidy # ... export GOPRIVATE=...` và `npm install # cần token read:packages` — cả hai thất bại khi chưa có tag/bản publish.
- Root cause: release chưa kích hoạt nên không có tag (README, RELEASING có ghi); scaffolder vẫn mặc định đường không dùng được, đường dùng được (`--webkit-path`) là tuỳ chọn.
- Impact: người mới theo README gặp `unknown revision` ngay bước đầu, không có lời giải thích.
- Recommendation: khi không có `--webkit-path` và webkit chưa publish, in cảnh báo rõ hoặc từ chối ("webkit v1.0.0 chưa được publish; dùng --webkit-path <checkout>"), hoặc tự phát hiện checkout lân cận; giữ mặc định hiện tại sau khi release kích hoạt.
- Alternative: phát hành tag `v1.0.0` private (quyết định ngoài phạm vi DX).
- Effort: XS · Breaking change: No
- Verification: `create-webkit-app x` không kèm path in cảnh báo; có test trong `tools/create-webkit-app/test.mjs`.

### [DX-02] `--webkit-path` ghi đường dẫn tuyệt đối vào `go.mod` và `package.json`
- Severity: Medium · Priority: P2 · Confidence: High · Status: Confirmed
- File: `a2/go.mod` · Lines: 7 · Component: create-webkit-app
- Evidence: `replace github.com/hieunyit/webkit => /home/sysadmin/webkit`; `"@hieunyit/webkit-app": "file:/home/sysadmin/webkit/web/packages/webkit-app"`.
- Root cause: scaffolder dùng nguyên đường dẫn nhập, không chuyển sang tương đối.
- Impact: commit dự án sinh ra lên git thì máy đồng nghiệp/CI không build được; phải sửa tay.
- Recommendation: ghi đường dẫn tương đối so với `--dir` (`../webkit`); nếu không thể, nêu ràng buộc trong README sinh ra.
- Effort: XS · Breaking change: No
- Verification: sinh app ở hai thư mục khác nhau, copy sang máy khác, `go build` vẫn qua.

### [DX-03] Sau `webkit-plugin new`, `go build` lỗi mà `doctor` báo OK
- Severity: Medium · Priority: P1 · Confidence: High · Status: Confirmed
- File: `tools/webkit-plugin/lib/new.mjs`, `doctor.mjs` · Component: webkit-plugin
- Evidence: `go build ./...` ngay sau `new tickets --crud`: `go: updates to go.mod needed; to update it: go mod tidy`. Sau `go mod tidy`, `go.mod` thêm
  `chi/v5`, `google/uuid`, `pgx/v5` làm direct dependency. Dòng `next:` chỉ nhắc `npm install`; `doctor tickets` báo `0 error(s), 2 warning(s)` (không cảnh báo go.mod).
- Root cause: `plugin.yaml` khai `dependencies` nhưng `sync` không cập nhật `go.mod` của dự án, và `doctor` không kiểm go.mod tidy.
- Impact: lỗi Go không nói nguyên nhân; người mới mất vài phút, lặp lại mỗi lần thêm plugin.
- Recommendation: thêm `go mod tidy` vào `next:`, hoặc `doctor` báo `WEBKIT-ENV-xxx: go.mod chưa đủ dependency của plugin` kèm hint.
- Effort: S · Breaking change: No
- Verification: chạy lại `new` → `doctor` → `go build`; `doctor` phải báo trước khi `go build` lỗi.

### [DX-04] Thông báo lỗi cấu hình: mã nội bộ, thiếu hướng dẫn tạo khoá, in trùng
- Severity: Medium · Priority: P2 · Confidence: High · Status: Confirmed
- File: `go/webkit` (config validation), `go/platform/config` · Component: config
- Evidence (chạy thật): `keys.page_token: requires env WEBKIT_KEYS_PAGE_TOKEN when app.deploy_env=production (SECREV L1); db.url: sslmode must be verify-full ... (SEC-18)`.
  - Cùng nội dung in hai lần: dòng `error: ...` và dòng JSON `"msg":"webkit stopped","err":...`.
  - Trước lỗi có `WARN server.trusted_proxies is empty while running behind a proxy/ingress ... (SECREV-M7)` dù đang chạy dev.
  - Redis được kiểm trước và riêng (lần 1 chỉ báo Redis); các lỗi khác chỉ lộ ra sau khi sửa Redis → cần ít nhất 3 vòng thử.
- Root cause: thông báo viết cho người đã đọc SECURITY-REVIEW, tham chiếu ticket nội bộ thay vì giải thích; thiếu định dạng khoá (`<version>:<base64 32 byte>`, có trong README nhưng không trong lỗi).
- Impact: người mới khó hiểu "tại sao"; mặc định `app.deploy_env=production` khiến lần chạy dev đầu tiên luôn dính nhiều lỗi TLS.
- Recommendation: thêm "dev: đặt WEBKIT_APP_DEPLOY_ENV=dev" vào lỗi TLS; với key thiếu in lệnh `openssl rand -base64 32` và định dạng `1:<base64>`; bỏ mã ticket khỏi thông điệp (chuyển sang link `docs:`); gộp validate Redis vào cùng lượt, in một lần, ẩn WARN `trusted_proxies` khi `deploy_env=dev`.
- Effort: S · Breaking change: No
- Verification: chạy lại các kịch bản trên; mỗi lỗi có hành động tiếp theo cụ thể.

### [DX-05] `module-authoring.md` là nhật ký tích luỹ, không phải hướng dẫn tuần tự
- Severity: Medium · Priority: P1 · Confidence: High · Status: Confirmed
- File: `docs/guides/module-authoring.md` · Lines: 5, 7-592 · Component: tài liệu
- Evidence: dòng 5 còn comment nội bộ `<!-- Các agent khác (L2, L3) thêm mục của mình bên dưới... -->`; heading mang mã ticket ("Bề mặt API được phép import (X8)",
  "Danh sách có phân trang (L1)", "Thao tác hàng loạt (J1)", "Đếm dòng bị ẩn do phạm vi (M4, RBAC-06/SEC-09)"); "Worked example: inventory" nằm ở dòng 366, giữa tài liệu.
- Root cause: tài liệu lớn lên theo từng đợt phát triển, không có bước biên tập lại.
- Impact: người mới không biết thứ tự đọc; README, `docs/ai/INDEX.md`, AGENTS.md đều trỏ vào nó.
- Recommendation: thêm "Hello module" tuần tự ở đầu (hello → route có DB → quyền → audit → test), đưa worked example lên đầu, đổi heading theo chủ đề, xoá comment nội bộ; phần còn lại làm tham chiếu.
- Effort: M · Breaking change: No
- Verification: một developer mới làm theo; đo thời gian tới route đầu tiên có test.

### [DX-06] Không có hướng dẫn nâng cấp riêng; CHANGELOG khó dùng để nâng cấp
- Severity: Medium · Priority: P2 · Confidence: Medium · Status: Confirmed
- File: `CHANGELOG.md` · Lines: 8-253 (`[Unreleased]`) · Component: upgrade
- Evidence: không có UPGRADING (ls gốc, grep docs). `[Unreleased]` ~245 dòng, mỗi dòng một đoạn dài (ví dụ dòng 17: migration `202612290504`, quyền, job, audit trong một mục).
  Chỉ một mục có nhãn "**Thay đổi hành vi (R-04, A2.1):**" (dòng 43) cần hành động thủ công (`dev_auto_approve`); các mục tương tự (migration khoá bảng dòng 45, 68) không gom lại.
- Root cause: chưa release; thông tin nâng cấp rải ở COMPATIBILITY, runbook 2.0b và CHANGELOG — trạng thái dự kiến trước release (DECISIONS chấp nhận break trong `[Unreleased]`).
- Impact: khi có bản đầu tiên, người dùng không có danh sách việc phải làm khi lên version; tác giả plugin ngoài càng khó.
- Recommendation: trước release tách `[Unreleased]` thành Added/Changed/Breaking/Migration notes; thêm `docs/UPGRADING.md` (nâng version, `migrate`, lệnh với plugin như `webkit-plugin sync`, kiểm re-approval, tương thích client npm).
- Effort: M · Breaking change: No
- Verification: một lần nâng cấp thử từ snapshot cũ chỉ cần theo UPGRADING.md.

### [DX-07] Không hot reload; chạy UI với server thật cần dựng HTTPS thủ công
- Severity: Medium · Priority: P2 · Confidence: Medium · Status: Confirmed (Makefile/README); chưa đo thực tế
- File: `a2/Makefile` (`dev-server`, `dev-web`), `README.md` mục 4 · Component: dev loop
- Evidence: `dev-server:` chạy `go run ./cmd/server serve`, không air/watch; `webkit-plugin dev` chỉ chạy lại `sync` + `doctor` khi file đổi.
  README: "vite.config không proxy /api" và "cookie phiên luôn Secure/__Host-, nên phục vụ SPA qua HTTPS cùng origin" → cần `web/e2e/real/serve.mjs` + `WEBKIT_APP_BASE_URL`.
- Root cause: cookie `__Host-` an toàn (có chủ đích); công cụ dev chưa bù lại.
- Impact: mỗi lần đổi Go phải dừng/chạy lại; luồng "đổi UI → thấy ngay với dữ liệu thật" nhiều bước.
- Recommendation: `make dev` chạy server Go với `air`/`watchexec` và target `dev-web-https` bọc `serve.mjs`; ghi trong README dự án sinh.
- Effort: M · Breaking change: No
- Verification: đo thời gian từ lưu file `.go` đến phản hồi mới.

### [DX-08] Hai con đường "viết nghiệp vụ" gây mâu thuẫn cho người mới
- Severity: Medium · Priority: P2 · Confidence: Medium · Status: Confirmed (văn bản); hành vi approval chưa chạy thử
- File: `AGENTS.md`, `plugins/AGENTS.md`, `tools/create-webkit-app/index.mjs`, `README.md` · Component: onboarding
- Evidence: `AGENTS.md`: "Nghiệp vụ mới dùng plugin"; `plugins/AGENTS.md`: "Plugin mới luôn bắt đầu bằng `webkit-plugin new <id> --crud`". README mục "Viết module" vẫn dẫn
  module trước (`examples/hello`, `app.Use`). Scaffolder sinh `modules/orders` (66 dòng, list trả `{"items":[]}`) cộng thư mục `plugins/`. Plugin sinh ra có
  `default_enabled: false` và lần cài đầu của plugin `isolated` ở `pending_approval` (CHANGELOG dòng 43) — cần super admin duyệt hoặc `plugins.approval.dev_auto_approve`.
- Root cause: chuyển hướng sang plugin diễn ra sau; README và scaffolder chưa đồng bộ; không có đoạn "chọn module hay plugin khi nào".
- Impact: người mới không biết bắt đầu từ đâu; lần chạy đầu có thêm bước duyệt capability README không báo trước.
- Recommendation: bảng quyết định một đoạn trong README ("module = mã tin cậy cùng binary; plugin = có cô lập và duyệt"); `create-webkit-app --plugin <id>`; ghi bước duyệt dev trong "Chạy lần đầu".
- Alternative: giữ module làm đường nhanh nhất, plugin là bước nâng cao.
- Effort: S · Breaking change: No
- Verification: người mới chọn đúng con đường sau khi đọc README.

### [DX-09] `--help` thiếu cờ; `go test` xanh che việc test bị skip
- Severity: Low · Priority: P3 · Confidence: High (help) / Medium (skip) · Status: Confirmed (help); Likely (skip)
- File: `tools/create-webkit-app/index.mjs:833` · Component: CLI, testkit
- Evidence: `--help` chỉ in `Usage: create-webkit-app <app-name> [--module <name>] [--dir <path>] [--go-module <path>] [--base-url <url>] [--primary <#rrggbb>] [--owner <@org/team>]`,
  thiếu `--webkit-path` (xử lý ở dòng 42) — cờ duy nhất giúp dự án dựng được hiện nay. `go test ./plugins/...` in `ok ... 0.094s` nhưng `crud_test.go` chạy trên
  `WEBKIT_TEST_DB` và bị skip khi chưa đặt (`go/testkit/testkit.go:106-108`; template `crud-template.mjs:779`); chưa chạy `-v` để thấy SKIP.
- Impact: người mới tưởng đã test xong trong 0,09 s; không biết cờ `--webkit-path`.
- Recommendation: thêm `--webkit-path` và mô tả từng cờ vào help; `testkit.ConnectDB` in thông điệp skip kèm cách bật, hoặc README plugin ghi "go test -v để thấy SKIP".
- Effort: XS · Breaking change: No
- Verification: `--help` liệt kê đủ cờ; test không DB in dòng skip có hướng dẫn.

## Ước lượng thời gian đến thành công

Giả định: thành thạo Go/React, Docker sẵn, đọc README, có checkout webkit.

| Mốc | Ước lượng | Cơ sở |
|---|---|---|
| `create-webkit-app --webkit-path` + `go mod tidy` + `go build` | ~5 phút | đo thật 2 phút 19 giây (cache lạnh) + đọc README |
| Chạy server + đăng nhập (compose, 6 env, migrate, create-admin, serve) | 20–40 phút (Likely) | số bước README mục 3; ít nhất 2–3 vòng lỗi cấu hình (DX-04) |
| Đưa plugin CRUD đầu tiên lên UI | thêm 10–20 phút (Unverified) | `new --crud` rất nhanh; cộng `go mod tidy` (DX-03), `npm install`, duyệt capability (DX-08) |

Mục tiêu "≤10 phút đến lệnh gọi API đầu tiên" chưa đạt trong luồng đầy đủ; hello world không DB (testkit) đạt trong ~10 phút.

## Boilerplate

- Module hello: 56 dòng. Module scaffold: 66 dòng + một migration.
- Plugin CRUD: 1459 dòng sinh ra, gồm frontend (~560 dòng TSX/TS), OpenAPI 258 dòng, handler backend 256 dòng.
- Người dùng viết tay gần như chỉ phần nghiệp vụ; khối lượng mã sinh lớn cần review (capability approval có hash `sha256v2`).

## 5. Đề xuất điểm hạng mục: 6,5/10

- **Đạt:** CLI plugin và `doctor` rất tốt; scaffold plugin nhanh; hello world và testkit không cần DB; context CLI/MCP cho agent; chính sách tương thích rõ; lỗi cấu hình gom nhiều lỗi.
- **Trừ:** đường mặc định chưa dùng được (DX-01, DX-02); friction ngay sau `new` (DX-03); lỗi cấu hình khó đọc với người mới (DX-04); tài liệu module dạng nhật ký (DX-05);
  thiếu UPGRADING (DX-06); không hot reload (DX-07); hai con đường module/plugin chưa thống nhất (DX-08).
- **Confidence:** Medium — có chạy thật scaffold, build, plugin, config; chưa đo UI/server thật/hot reload; không có session người dùng mới.
- **Điều kiện nâng điểm:** sửa DX-01…DX-05 → ~7,5; thêm UPGRADING và dev loop (DX-06, DX-07) → ~8; cần session với developer mới để đo thật.

## 6. Những gì chưa xác minh được

- Frontend của plugin/scaffold: chưa `npm install`, chưa biết `npm run build` và gen-api của dự án sinh ra có chạy không.
- Giai đoạn chạy thật sau validate config (migrate, create-admin, đăng nhập, plugin `pending_approval`).
- Thông báo khi key sai định dạng (`WEBKIT_KEYS_*`) — validate dừng sớm ở lỗi Redis/DB/TLS.
- `go test -v` (skip) và độ phủ test plugin khi có DB.
- `deploy/Dockerfile` và build image (chỉ build binary dự án sinh ra).
- Developer MCP: chỉ xác nhận `context list`; chưa chạy `developer-mcp` hay `sdk/ui/api/example` (cần `npm ci --prefix tools/webkit-plugin`).
- Mọi con số thời gian là ước lượng của một người đóng vai.
