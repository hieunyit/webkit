# TEST_STRATEGY — Chiến lược kiểm thử cho chương trình cải tiến

Phạm vi: HEAD `725e3a8`. Áp dụng cho mọi task trong [TASKS.md](TASKS.md).

- §0–§1 do điều phối viết.
- §A–§F lấy nguyên văn bản nháp của Testing team, có chỉnh nhỏ cho khớp ID cuối.
- §G là bảng kế hoạch kiểm thử và rollback cho từng task P0/P1, tóm từ bản nháp của 6 team. Chi tiết đầy đủ ở TASKS.md Phần B.

## 0. Nguyên tắc

1. **"Đã xác minh" nghĩa là CI GitHub Actions xanh trên PR**, với đủ 13 job bắt buộc; sau TST-05, 13 job này gom vào job thứ 14 `ci-gate`, là required check duy nhất. Kết quả chạy cục bộ chỉ là bước phụ.
2. **Mỗi PR sửa một N-ID phải có test hồi quy đỏ trên master cũ và xanh sau PR.** Mô tả PR ghi lệnh chạy và kết quả đỏ/xanh (§B).
3. **Không nới scanner** (gosec, govulncheck, OSV, Trivy, gitleaks, ZAP) để làm xanh CI. Muốn nới phải có phê duyệt rõ ràng của owner.
4. **Kiểm cả đường bị từ chối** với mọi thay đổi quyền (AGENTS.md): actor thiếu quyền, scope sai, plugin bị trip, token sai loại.
5. **Bảo toàn public API:**
   - từ S2 (sau ARC-03), mọi thay đổi chữ ký Go public hiện trong diff snapshot; từ S3 (ARC-04) với TS;
   - thay đổi chỉ được additive; nếu không additive thì phải có đường deprecation và nhãn duyệt (ARC-Q4);
   - HTTP vẫn qua `api-breaking` (oasdiff) và `core-api-compat`.
6. **Không bao giờ chạy integration test trên DB dev có dữ liệu:**
   - fixture `DROP SCHEMA core CASCADE` chỉ chạy được sau khi có guard của TST-02;
   - trước TST-02, test DB mới của Core chạy trên DB tạm có tên riêng;
   - perf/k6 chỉ dùng DB có tên khớp `webkit_(perf|bench|soak)*` (PRF-07).
7. **Đo trước khi đặt ngưỡng:**
   - skip-guard chạy chế độ báo cáo ở S1, cưỡng chế ở S2;
   - coverage web dùng ngưỡng ratchet;
   - benchmark cần ≥10 lần chạy baseline; allocs/op là gate cứng, ns/op chỉ advisory cho tới khi CV < 10%.

## 1. Môi trường kiểm thử

| Môi trường | Dùng cho | Ghi chú |
|---|---|---|
| CI service containers Postgres 16 + Redis 7.2 (ghim digest) | `test-go`, `plugins`, `rolling-upgrade`, `e2e-real`, `test-contract` | DB mới cho mỗi job; `-p 1` cho package dùng chung schema `core` (TST-02) |
| Cục bộ: `go test` không DB | Unit, golden snapshot, lint expand-only, fuzz seed | Go chạy qua Docker `golang:1.26` nếu host không có Go |
| Cục bộ: DB thử có tên `*_test` | Integration trước khi mở PR | Guard của TST-02 từ chối DB không khớp tên hoặc thiếu cờ |
| DB tạm cho đo hiệu năng | PRF-07, PRF-09, PRF-10, PRF-11 | Script có guard tên DB, tự dọn; ghi môi trường (CPU, Go, Node, load) |
| Node | `node --test` cho tools (create-webkit-app, webkit-plugin, apisurface classify, release gate), vitest | `npm ci` theo lockfile; lockfile chỉ đổi ở task được duyệt (TST-08) |
| GitHub settings | TST-01 | Lưu JSON cấu hình trong repo; đã thử khôi phục một lần |

## 2. Trọng tâm kiểm thử theo sprint

| Sprint | Trọng tâm | Bằng chứng cuối sprint |
|---|---|---|
| S1 | Test DB an toàn (TST-02); test integration anonymize-copy (COR-01); node test scaffold (CQ-07/08); test drift số gói (ARC-01) | Branch protection 200; số đo skip ở chế độ báo cáo; COR-01 xanh |
| S2 | Golden snapshot Go + bằng chứng âm (ARC-05 → ARC-03: thêm method vào `module.Machines` xanh, vào `module.Module` đỏ); maintenance/inactivity integration (COR-03/04); skip-guard cưỡng chế; test helper best-effort không lộ PII (CQ-01, CQ-02) | PR thử làm đỏ gate; CI DB job fail khi có skip |
| S3 | Gate TS (ARC-04); audit fail-closed (CQ-03); release-consistency gate (ARC-08); bảng ca config (COR-05/07); lint expand-only (TST-04) | Ba gate P0 trong required checks |
| S4 | Plugin env collision (COR-06); strict config opt-in (COR-08); config messages (CQ-10); promtool (TST-07); test ma trận Go↔SQL (ARC-09, bắt đầu) | Checklist ứng viên tag (MASTER_PLAN §7) |
| S5 | Timeout handler opt-in, mặc định 0 + test treo subscriber (COR-10); coverage web (TST-08); bench ghi (PRF-09); drift config reference (DOCP-04) | Số đo coverage và bench lưu artifact |
| S6 | Dispatcher (COR-11); fuzz (TST-10); docs-check (DOCP-13); errcheck ratchet (CQ-06) | Audit rút gọn theo N-ID |

---


Áp dụng cho cả chương trình cải tiến, mọi team. "Xác minh" nghĩa là CI GitHub Actions xanh trên PR (memory dự án, owner quyết định); kết quả cục bộ chỉ là bước phụ.

## A. Kim tự tháp theo loại thay đổi

| Loại thay đổi | Unit | Integration (DB thật) | Contract/E2E | CI job phải xanh | Ghi chú |
|---|---|---|---|---|---|
| Sửa lỗi trong core (N-01, N-06, N-07, N-10...) | **Bắt buộc**: test tái hiện lỗi (đỏ trước, xanh sau) | **Bắt buộc** nếu lỗi nằm ở SQL/phiên/quyền | Contract nếu đổi response/problem code | `lint`, `test-go`, `test-contract`, `security-scan`, `api-breaking`, `core-api-compat` | Kiểm cả đường bị từ chối cho quyền (AGENTS.md) |
| Migration DB | Unit lint expand-only (TST-04), guard module | **Bắt buộc**: migrate lên trên DB trống và trên bản trước | `rolling-upgrade` | `test-go`, `rolling-upgrade`, `e2e-real`, `plugins` | Quy tắc forward-fix, xem mục D |
| Thay đổi cấu hình/config (N-05, N-09, N-11) | Bảng ca: key hợp lệ/lạ/thiếu/giá trị xấu; fuzz seed | Một test khởi động server với cấu hình mới | Không | `test-go`, `lint`, `rolling-upgrade` | Chế độ mới ở dạng cảnh báo trước, lỗi sau (giữ tương thích) |
| Refactor (N-18, N-21, N-22) | Test hiện có phải **không đổi** và xanh; thêm characterization test trước khi đụng | Như trước refactor | `apisurface` không đổi | `test-go`, `plugins`, `test-web`, `lint` | PR refactor không lẫn thay đổi hành vi; diff test = rỗng |
| Cổng CI / workflow (N-02, N-04, N-16, N-20) | Test script (Python/shell) cho logic cổng | Không | PR thử làm đỏ cổng (bằng chứng âm) | `actionlint`, `lint`, cả CI | Nhánh thử không merge, ghi liên kết vào PR |
| Frontend (N-19 nén, N-20 bundle, TST-08) | Vitest + thêm test cho lỗi 401/403/429 | Không | Playwright mock/real, axe | `test-web`, `test-contract`, `e2e-real` | `npm run check:budget` giữ nguyên |
| Hạ tầng triển khai (Helm, alert) | `promtool test rules`, `helm template` | Không | `rolling-upgrade` | `lint`, `rolling-upgrade` | Mỗi alert mới có ca fires/không fire |
| Tài liệu (N-03, N-13, N-15, N-17) | Test drift (số gói public, danh sách) nếu đổi số liệu | Không | Link check nếu có | `lint` (+ test drift trong `test-go`) | Số liệu trong tài liệu phải sinh/kiểm từ mã, không gõ tay |

## B. Test hồi quy bắt buộc cho từng N-ID đã sửa

Quy tắc: mỗi PR sửa N-ID phải có ít nhất một test **đỏ trên master cũ, xanh sau PR**. PR mô tả lệnh và kết quả đỏ/xanh. Mapping tối thiểu (tên file đề xuất, team Core/Architecture quyết định tên cuối cùng):

| N-ID | Test hồi quy tối thiểu | Loại |
|---|---|---|
| N-01 anonymize-copy | Sau `anonymize-copy`, bảng credential/MFA/recovery/token/identities rỗng; hook ẩn danh của module được gọi | integration (DB) |
| N-02 | `gh api .../protection` = 200; PR đỏ không merge được | kiểm tay có bằng chứng |
| N-03 | Test scaffold: mặc định không resolve phiên bản chưa có tag; `create-webkit-app/test.mjs` | node test |
| N-04 | Snapshot chữ ký Go/TS; đổi chữ ký công khai làm gate đỏ | CI gate test |
| N-05 | Key lạ/gõ sai trong `webkit.yaml`/env được báo; getter không im lặng | unit (`platform/config`) |
| N-06 | Job khoá user: cảnh báo gửi trước khi khoá; không đánh dấu "đã cảnh báo" trước khi gửi thành công | integration |
| N-07 | Maintenance mode: super admin đăng nhập được; CLI tắt maintenance | integration + CLI test |
| N-08 | Handler job/event quá timeout bị huỷ; dispatcher không kẹt | integration + goleak (TST-11) |
| N-09 | `PAGE_TOKEN` quá ngắn bị từ chối khi khởi động; runbook rotation được kiểm | unit |
| N-10 | Lỗi từ mail mời/`Events.Publish`/`json.Unmarshal` được xử lý và ghi nhận (không nuốt) | unit với lỗi tiêm |
| N-11 | Hai plugin `a` và `a_b` không đọc nhầm env của nhau | unit |
| N-12 | `expand_test.go` (TST-04) | unit |
| N-13 | Test drift: số gói public trong tài liệu = `apisurface` | unit |
| N-14 | `testdb_test.go` (TST-02); `make test` không skip auth/sso/me | unit + CI |
| N-15 | Tệp LICENSE/SECURITY/CONTRIBUTING tồn tại (kiểm trong `lint`) | script |
| N-16 | Cấu hình dependabot hợp lệ; ghim digest (`check-pins.sh`) | script |
| N-17 | `create-webkit-app` sinh dự án build được sau `new` | node test |
| N-18 | Test cưỡng chế biên core↔core (import graph test) | unit |
| N-19 | Header nén/pprof/GOMEMLIMIT theo cấu hình | unit/integration |
| N-20 | Gate bundle một nguồn ngưỡng; test đỏ khi vượt | CI gate test |
| N-21 | Không đổi hành vi: test hiện có không đổi | — |
| N-22 | Test đồng bộ Go và SQL cho quyền `human_tx`/`machine_tx` (cùng ma trận, cả hai phía) | integration |

## C. Job CI bắt buộc xanh theo loại PR

- Mọi PR: 13 job bắt buộc ở TST-01 (qua `CI gate` sau TST-05). Không bỏ qua bằng `[skip ci]`.
- PR đụng `go/internal/migrations/**` hoặc `deploy/**`: bắt buộc `rolling-upgrade` xanh (đã có trong 13).
- PR đụng `api/core.openapi.yaml`: `api-breaking` và `core-api-compat` xanh; nếu breaking, cần phê duyệt owner và đường deprecation.
- PR đụng `web/packages/**`: `changesets` (nếu bắt buộc) + `test-web` + `test-contract`.
- PR đụng `.github/workflows/**`: `actionlint` + PR thử chứng minh cổng (đỏ khi cần).
- Không bao giờ nới `gosec`, OSV, ZAP, Trivy, gitleaks để làm xanh; cần phê duyệt rõ ràng của owner.

## D. Integration test có DB dùng một lần thế nào

- **CI**: service container Postgres 16 và Redis 7.2 (đã ghim digest ở `ci.yml`), chạy `-p 1`; `WEBKIT_TEST_ALLOW_DROP=1`, `WEBKIT_TEST_REQUIRE_DB=1` (sau TST-06). DB mỗi job là mới tinh.
- **Cục bộ**: `make test-db` (compose, DB `webkit_test`), `make test-integration`. Guard của `testdb.ResetCore` chỉ cho phép reset khi tên DB khớp `test` hoặc có cờ `ALLOW_DROP`. Không trỏ vào DB dev có dữ liệu.
- **Mỗi test** tự tạo dữ liệu qua helper/API, không dựa dữ liệu của test khác, không dựa "seed user"; chạy tuần tự giữa các package (`-p 1`) vì dùng chung schema `core`. Nếu thời gian `test-go` vượt ngưỡng chấp nhận (cần số đo từ TST-03), cân nhắc template database hoặc schema theo package (L, không làm trước khi có số đo).
- Plugin test dùng schema riêng theo `id` (ví dụ `pluginiso/plugin_escape_test.go`); phần DROP của chúng đã cô lập theo tên.

## E. Xác minh rollback

| Cơ chế | Cách chứng minh | Công cụ |
|---|---|---|
| Revert PR (mã thuần) | `git revert` sạch, CI xanh trên PR revert | CI |
| Migration | Mặc định **forward-fix**, không chạy Down trên production. Migration expand-only để image cũ vẫn chạy trên schema mới; chứng minh bằng `rolling-upgrade` (image cũ + schema mới). Với migration có `-- +goose Down`, test Up/Down/Up trên DB thử cục bộ | `rolling-upgrade`, TST-04, DB thử |
| Feature flag/config tắt | Test hai chế độ (bật/tắt) bằng cấu hình; khi tắt, hành vi và đáp ứng bằng bản cũ (test so sánh) | unit/integration |
| Cài đặt GitHub | JSON lưu trong repo; `gh api -X PUT/DELETE` khôi phục; đã thử khôi phục một lần trước khi coi là xong | `gh api` |
| Cổng CI mới | `continue-on-error: true` một dòng để hạ về chế độ báo cáo | CI |
| Helm/alert | `helm rollback` + `promtool test rules` trên bản cũ | `make promtool` |
| Dữ liệu (N-01 anonymize, job khoá user) | Thử trên bản sao DB; không có đường quay lại dữ liệu đã ẩn danh nên cần xác nhận + `--dry-run` trước | integration + dry-run |

Mỗi task của mọi team phải ghi đúng một trong các cơ chế ở trên trong mục "Rollback", và PR phải nêu bằng chứng (lệnh/kết quả) rằng cơ chế đó đã được thử khi thay đổi chạm DB, cổng CI hoặc cài đặt.

## F. Đo và ratchet

- Số đo cần có ở cuối S2: số test Go pass/skip/fail, % skip thiếu env, coverage Go (gate 75% đã có), coverage web, thời gian `test-go` và từng job, tỉ lệ pass-on-rerun hàng tuần (`gh run list`).
- Ngưỡng chỉ nâng, không hạ; mọi ngoại lệ có lý do, người duyệt qua CODEOWNERS.
- Mục tiêu theo từng sprint: S1 có protection + helper DB + số đo skip; S2 cưỡng chế skip + expand lint + gate gom; S3 coverage web + supply chain; S4 fuzz; S5-S6 goleak, giảm sleep.


> Ghi chú điều phối cho §A–§F: tên biến `WEBKIT_TEST_ALLOW_DROP` và `WEBKIT_TEST_REQUIRE_DB` là **đề xuất** của TST-02 và TST-06, chưa tồn tại
> trong mã. Lịch đo ở §F theo sprint đã chốt trong [SPRINT_PLAN.md](SPRINT_PLAN.md): goleak (TST-11) và giảm sleep (TST-12) nằm ở backlog.

## G. Kế hoạch kiểm thử và rollback cho từng task P0/P1

Bảng dưới đây tóm tắt; bản đầy đủ ở TASKS.md Phần B. Cơ chế rollback phải là một trong các cơ chế ở §E, và PR phải có bằng chứng đã thử cơ chế đó nếu thay đổi chạm DB, cổng CI hoặc cài đặt.

| Task | Priority | Sprint | Kế hoạch kiểm thử (tóm từ bản nháp team) | Rollback |
|---|---|---|---|---|
| ARC-01 | P0 | S1 | unit `go/internal/apisurface/docs_test.go` (không cần DB) chạy trong job `test-go`; mutation thủ công trong PR: sửa bảng → đỏ, khôi phục → xanh (ghi vào mô tả PR). | revert PR (chỉ test + docs, không dữ liệu). |
| ARC-02 | P0 | S1 | unit `experimental_test.go` (không DB), job `test-go`. Không có test hành vi vì không đổi code. | revert PR. |
| ARC-03 | P0 | S2 | unit golden test (`surface_test.go`) trong `test-go`; test cho `classify.mjs` bằng `node --test tools/apisurface/classify.test.mjs` với fixture diff (xoá, đổi, thêm, exp, impl:framework); chạy trong job `api-breaking`. | revert PR; hoặc tắt riêng step phân loại (để lại snapshot) nếu báo nhầm nhiều — không ảnh hưởng runtime. |
| ARC-04 | P0 | S3 | `node --test web/scripts/api-surface.test.mjs` với một gói fixture nhỏ (`web/scripts/__fixtures__/api-surface/`); chạy trong `test-web`. | revert PR; script độc lập, không ảnh hưởng build. |
| ARC-05 | P1 | S2 | unit `interfaces_test.go` (không DB) trong `test-go`; ARC-03 PR thử thêm method vào interface user-implemented → đỏ. | revert PR. |
| ARC-07 | P0 | S1 | không có code; được kiểm gián tiếp bởi ARC-08. | chuyển Status → Superseded bằng ADR mới. |
| ARC-08 | P0 (PR) / P1 (tag) | S3 | `node --test tools/release/*.test.mjs` (fixture thư mục tạm, git init cục bộ) — thêm vào job `changesets` hoặc `plugin-scaffold`; review YAML bằng `actionlint` (job đã có). | revert PR hoặc xoá step; không ảnh hưởng runtime/dữ liệu. |
| ARC-09 | P1 | S4–S5 | integration `WEBKIT_TEST_DB` trong job `test-go` (job đã có Postgres service). Chạy `-race` không bắt buộc. | revert PR (chỉ test). |
| COR-01 | P0 | S1 | integration (WEBKIT_TEST_DB) `go/internal/core/privacy/anonymize_copy_full_test.go` seed mọi bảng liệt kê rồi kiểm; mở rộng `personal_data_providers_test.go` (provider được gọi), `notice_gate_scrub_test.go` (rollback); unit cho thứ tự tx. Chạy CI jobs go-test/integration. Cần WEBKIT_TEST_DB: tất cả test mới ở đây. | revert PR (lệnh CLI offline, không ảnh hưởng runtime). Nếu lệnh đã chạy trên copy: copy chỉ dùng cho staging, xoá và tạo lại từ dump; không có rollback dữ liệu (cố ý, trong tx một lần). |
| COR-02 | P0 | S2 | integration (WEBKIT_TEST_DB); chạy trong CI go integration job. | revert PR (chỉ test). |
| COR-03 | P1 | S2 | unit cho `Maintenance` (bảng cases đường dẫn x actor), integration (WEBKIT_TEST_DB) cho CLI + settings; e2e Playwright tuỳ chọn: đăng nhập khi maintenance bật (thuộc Testing, tham chiếu). | revert PR; cấu hình khẩn cấp: sửa trực tiếp `core.settings` hoặc `WEBKIT_` env nếu có. Không dữ liệu bị đổi. |
| COR-04 | P1 | S2 | integration (WEBKIT_TEST_DB) dùng `s.now` giả để tiến thời gian; unit cho Notify lỗi; mở rộng test IAM hiện có. | revert PR (query + logic). Dữ liệu: `inactive_warned_at` chỉ thêm thông tin, an toàn. Feature flag không cần. |
| COR-05 | P1 | S3 | unit (không cần DB) config tests; unit storage sign/verify. Không cần WEBKIT_TEST_DB. | revert PR; hoặc đặt cờ cấu hình `keys.page_token_min_len=0` (opt-out tạm; giá trị mặc định 32) - thêm nếu owner cần. |
| COR-06 | P1 | S4 | unit (không DB) `module` + `pluginiso` secrets; thêm cặp `inv`/`inv_x` vào `go/internal/platform/pluginiso/` test adversarial (cạnh `machine_enrollment_test.go`); test quét `plugins/*/plugin.yaml`. CI: go-test, plugin catalog contract (`catalog_contract_test.go`). Không cần WEBKIT_TEST_DB trừ test provision. | revert PR; hoặc cờ `plugins.strict_env_namespace=false` (mặc định true sau giai đoạn quan sát) để hạ thành cảnh báo. Không dữ liệu. |
| COR-07 | P1 | S3 | unit (không DB); test "registry khớp mã"; helm/yaml fixture. CI go-test. | revert PR; không có dữ liệu. Warnings ồn -> cờ `config.warn_unknown=false` (env `WEBKIT_CONFIG_WARN_UNKNOWN`) để tắt. |
| COR-08 | P1 | S4 | unit; một job e2e hiện có khởi động app với strict (đề xuất cho Testing, TST-xx). | đặt `strict=false` hoặc revert; không dữ liệu. |
| COR-09 | P1 | S1 | integration (WEBKIT_TEST_DB) trong `go/webkit/` (seed hàng với key lạ); unit cho `HasFailures`. | revert PR hoặc dùng `--allow-failures`. |
| CQ-01 | P1 | S1 | unit `besteffort_test.go` (nil err không log/không đếm; err log + đếm; context không logger dùng default; không panic khi ctx nil logger); test metric bằng `testutil.ToFloat64`. Không cần DB. | revert PR (gói mới, chưa ai dùng). Không có data impact. |
| CQ-02 | P1 | S2 | unit với fake `module.Mailer`/`auth.Service.Mailer` trả lỗi; integration (WEBKIT_TEST_DB) qua test iam hiện có (`iam_test.go`, `batch_invite_roundtrips_test.go` mở rộng); bắt log bằng slog buffer handler; assert counter. | revert PR (hành vi API không đổi). |
| CQ-03 | P1 | S3 | unit/integration (WEBKIT_TEST_DB) mở rộng `privacy_test`, `dataio` tests (tên file hiện có theo mã đợt — thêm file mới `audit_failclosed_test.go` mỗi gói), `me` test MFA; fault injection bằng `Audit` interface giả; test golden: response body rỗng khi audit lỗi. | revert PR; không migration. Nếu fail-closed gây sự cố vận hành audit => feature flag cấu hình `audit.export_fail_closed` (mặc định true) — chỉ thêm nếu owner yêu cầu (thêm key mới phải được Core team ghi trong config … |
| CQ-04 | P1 | S4–S5 | unit bảng-theo-site với raw hỏng; integration dataio với params hỏng chèn trực tiếp qua DB; chạy toàn bộ test gói liên quan. | revert PR; không migration, không dữ liệu bị đổi. |
| CQ-06 | P1 | S6 | chạy golangci-lint cục bộ/CI job lint; negative test bằng nhánh thử (không merge). | revert `.golangci.yml` (1 file). Nếu CI đỏ do dependency của team khác: tạm hạ phạm vi path-except (không tắt errcheck). |
| CQ-07 | P0 | S1 | `node --test tools/create-webkit-app/test.mjs` thêm test spawn CLI (exit code + stderr); CI job node tools tests hiện có. | revert PR (1 file + test). Hành vi cũ quay lại. |
| CQ-08 | P1 | S1 | test.mjs mở rộng: assert chuỗi tương đối, assert không có path tuyệt đối; test e2e hiện có dùng docker Go image (`WEBKIT_GO_IMAGE`) — chạy lại. | revert PR. Rủi ro: relative sai khi `--dir` lồng sâu => test với dir lồng 3 cấp và dir ngoài cây. |
| CQ-09 | P1 | S2 | node tests với fixture project (go.mod thiếu/đủ require); `generated-e2e.sh` (nếu chạy trong CI) kiểm lại. | revert PR. Rủi ro: parse go.mod sai với `require (...)` block/replace => dùng tách dòng đơn giản + test block, indirect. |
| CQ-10 | P1 | S4 | unit `config_test.go` (bảng lỗi nhiều cùng lúc, thứ tự ổn định, không lộ secret); `go/webkit` test chạy `RunCommand` bắt stderr/log (không in trùng); smtp test. Không cần DB. | revert PR (chỉ chuỗi/format); không data. |
| PRF-03 | P1 | S1 | không có code; kiểm tài liệu bằng link-check/`docs` lint hiện có của CI (job docs nếu có) và rà soát chéo bởi Security; chạy lệnh `curl` mẫu trong môi trường thật khi có (ghi vào PRF-07 như bước xác minh, không chặn). | revert PR tài liệu. |
| TST-01 | P0 | S1 | không có test mã. Kiểm chứng bằng `gh api`, một PR đỏ thử nghiệm và một PR xanh thật (ví dụ chính PR đổi `ci.yml`). `actionlint` (job có sẵn) kiểm cú pháp `ci.yml`. | `gh api -X DELETE repos/hieunyit/webkit/branches/master/protection` (tức thì, không đụng dữ liệu). Revert PR đổi `cancel-in-progress` bằng `git revert`. Nếu một required check bị treo vì job đổi tên, owner tạm gỡ … |
| TST-02 | P1 | S1 | - Unit: `go/internal/testdb/testdb_test.go` kiểm bảng chân trị (tên DB hợp lệ, cờ có/không, alias biến, REQUIRE_DB) bằng hàm tách rời không cần DB thật (nhận `dbName string`, `env func(string) string`); một test tích hợp dùng DB thật khi có. - Integration: chạy `auth`, `sso`, `me` với DB thật qua CI `test-go`. - CI: `test-go`, `lint` (golangci). | `git revert` PR (helper là mã thêm mới; 3 fixture quay về dạng cũ). Không đổi schema, không dữ liệu. |
| TST-03 | P1 | S1–S2 | unit Python cho script; kiểm tay trên PR thử; CI job `test-go`. | revert PR; hoặc đặt lại `continue-on-error: true` (một dòng) nếu cưỡng chế gây nhiễu; không ảnh hưởng mã sản phẩm. |
| TST-04 | P1 | S2–S3 | unit (`expand_test.go`) thuần chuỗi; chạy trong `test-go`. Tích hợp: job `rolling-upgrade` có sẵn là bằng chứng bổ sung (không sửa). | revert PR (file mới, không đổi hành vi runtime). Nếu lint chặn nhầm, thêm marker hoặc nâng mốc cắt trong một PR nhỏ. |
| TST-05 | P1 | S2 | PR thử (nhánh không merge) làm hỏng từng loại job; `actionlint`. | đặt lại `contexts` về danh sách tên job gốc (JSON trong repo) bằng `gh api -X PUT`; revert PR `ci-gate`. |
| DOCP-01 | P1 | S1 | script `tools/docs-check` (DOCP-13) chạy local + CI job docs; reviewer mở 3 link bất kỳ. | revert PR (docs-only, không dữ liệu); file archive còn trong git history. |
| DOCP-02 | P0 | S1 | docs-check (link), reviewer đối chiếu `git tag` rỗng. | revert PR. |
| DOCP-03 | P1 | S1 | docs-check script đếm tên component trong `defaults.go` so với bảng (DOCP-13, phần optional); review tay. | revert PR. |
| DOCP-04 | P1 | S5 | unit test của generator (golden file `testdata/`), CI step drift (`git diff --exit-code`), thử thêm key giả trong một PR nháp (đưa vào test bằng fixture, không sửa config thật). | revert PR; check có thể tắt riêng step CI (không đụng gate bảo mật). Không dữ liệu. |
| DOCP-05 | P1 | S1 | docs-check (so allow-list với bảng). | revert PR. |
| DOCP-06 | P1 | S1 | đọc đối chiếu code (reviewer nêu file:line); docs-check link. | revert PR. |
| DOCP-07 | P1 | S3 | script đếm bullet + diff từ-khoá (không mất mục); docs-check link. | revert PR (git history giữ bản gốc). |
| DOCP-08 | P1 | S2 | docs-check (lệnh trong CONTRIBUTING tồn tại trong Makefile target); reviewer Security cho SECURITY.md. | revert PR; LICENSE đã công bố khó thu hồi -> chỉ thêm sau khi owner chốt (không rollback pháp lý). |
| DOCP-09 | P1 | S2 | docs-check rule "no agent comment / no internal ID" (DOCP-13). | revert PR. |
| DOCP-11 | P1 | S4 | reviewer chạy đối chiếu 100% mục Breaking (script đếm); với Redis/migrate Secret, kiểm lại trên môi trường dev khi thực hiện. | revert PR. |

Các hiệu chỉnh ở TASKS.md **Phần C** cũng áp dụng cho bảng này:
- COR-06 thêm ca secret DB của plugin khác;
- COR-10 có test cho chế độ mặc định (không timeout) và chế độ opt-in;
- CQ-10 sửa assert ở `notify/smtp_test.go:65` và test API problem ở `settings`;
- DOCP-02 kiểm không còn heading `[1.0.0]` có ngày.

Task P2/P3: kế hoạch kiểm thử và rollback ở TASKS.md Phần B. Quy tắc giống trên. Riêng refactor (CQ-12…16, ARC-11): diff test phải rỗng và `apisurface` không đổi.
