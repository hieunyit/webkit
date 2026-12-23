# RISKS — Rủi ro, thay đổi hành vi và phương án rollback

Phạm vi: HEAD `725e3a8`. Gồm:
- rủi ro cấp chương trình;
- rủi ro kỹ thuật theo khu vực;
- sổ đăng ký thay đổi hành vi hoặc breaking;
- chiến lược rollback.

Rủi ro chi tiết từng task (mục "Rủi ro & giảm thiểu") nằm ở [TASKS.md](TASKS.md) Phần B.

Thang đánh giá: **Khả năng** C/TB/T (cao/trung bình/thấp); **Tác động** C/TB/T.

## 1. Rủi ro cấp chương trình

| ID | Rủi ro | Khả năng | Tác động | Giảm thiểu | Người theo dõi |
|---|---|---|---|---|---|
| R-P1 | **Owner review là nút cổ chai.** Khoảng 70 PR trong 6 tuần, mà CODEOWNERS chỉ có một người | C | C | PR nhỏ, một task mỗi PR; gom PR tài liệu XS; mỗi sprint chốt danh sách PR theo thứ tự (DEPENDENCIES §5); cân nhắc người duyệt thứ hai (TST-Q2) | Owner |
| R-P2 | **Branch protection chưa bật hoặc không bật được** (repo private có thể không hỗ trợ trên gói GitHub hiện tại), làm mọi gate chỉ còn tính trang trí | TB | C | TST-01 làm ngày đầu S1. Nếu API trả 403 thì dùng phương án thay thế: job `ci-gate` (TST-05) và kiểm định kỳ `git log --first-parent`, đồng thời ghi rõ là rủi ro còn lại | Testing |
| R-P3 | **Quyết định của owner đến trễ** (release-state, LICENSE, tầng API, fail-closed export) chặn đường găng | TB | C | Mỗi quyết định có phương án mặc định bảo thủ và hạn chót (MASTER_PLAN §6). Task tiếp tục theo mặc định, đổi khi có quyết định | Điều phối |
| R-P4 | **Xung đột merge ở hotspot** (`ci.yml`, `config.go`, `serve.go`, `CHANGELOG.md`, `apisurface`) làm CI đỏ dây chuyền | C | TB | Một người điều phối CI; thứ tự merge cố định; PR sau rebase và chạy lại CI; tách file test theo task | Điều phối CI |
| R-P5 | **Tính năng mới tiếp tục vào master song song** (như PR #89 machine_tx), làm kế hoạch lệch mã: đã xảy ra giữa audit và lập kế hoạch | C | TB | Mỗi sprint rà lại task bị ảnh hưởng. Chính sách "fix trước feature" do owner quyết (MASTER_PLAN §6, Q-PROG1). Từ S2, gate ARC-03 làm thay đổi API lộ ra | Owner |
| R-P6 | **Ước lượng effort sai** (bản nháp team đã quá tải S1–S3) | TB | TB | Lịch đã cân theo khoảng 5 ngày công mỗi làn mỗi sprint; P3 đưa xuống backlog; task trễ thì chuyển sprint, giữ nguyên DoD | Điều phối |
| R-P7 | **Gate mới làm đỏ CI của team khác** (skip-guard, errcheck ratchet, expand-only lint, docs-check, gate chữ ký) | C | TB | Chạy chế độ báo cáo trước rồi mới cưỡng chế. Có baseline hoặc allowlist kèm lý do. Hạ về `continue-on-error` chỉ bằng một dòng. Không nới scanner bảo mật | Testing / Arch |
| R-P8 | **Thêm dependency** (goleak, `@vitest/coverage-v8`) kéo theo cảnh báo OSV, licence hoặc npm audit | T | TB | Cần owner duyệt (TST-Q5); chạy trên PR trước; không nới scanner | Testing |
| R-P9 | **Agent hoặc người làm sai phạm vi:** sửa ngoài task, chạy lệnh trên DB dev | TB | C | Brief mỗi task ghi file được sửa; guard DB (TST-02, PRF-07); review diff đúng danh sách file trong TASKS | Điều phối |

## 2. Rủi ro kỹ thuật theo khu vực

### 2.1 Core / bảo mật

| ID | Rủi ro | Task | Giảm thiểu |
|---|---|---|---|
| R-C1 | `anonymize-copy` **sót bảng** (đã có tiền lệ: PR #89 thêm `machine_credentials`, `machine_tx_proofs`) hoặc **xoá thừa** làm hỏng bản staging | COR-01, COR-02 | COR-02 là guard trên catalog: bảng hoặc cột nhạy cảm mới mà chưa được xử lý thì test fail. Seed đầy đủ; chạy `--dry-run` trước; lệnh chỉ chạy trên bản sao |
| R-C2 | Config strict có **false positive** làm app không khởi động | COR-07, COR-08, COR-14 | Đi 3 bước: cảnh báo (COR-07), opt-in `config.strict` (COR-08), mặc định chỉ ở major (COR-14). Tắt được bằng config |
| R-C3 | Miễn maintenance cho đường auth **mở rộng bề mặt pre-auth** lúc bảo trì | COR-03 | Allowlist route tường minh; test cả đường bị từ chối (route quản trị vẫn 503 hoặc 403); review bảo mật |
| R-C4 | Timeout hoặc concurrency cho jobs **đổi ngữ nghĩa at-least-once và thứ tự** | COR-10, COR-11 | Mặc định giữ hành vi cũ (concurrency=1); chỉ subscription `Unordered` được chạy song song; baseline PRF-11 có trước; goleak sau đó |
| R-C5 | PAGE_TOKEN hoặc env plugin **phá deployment hiện có** nếu cưỡng chế ngay | COR-05, COR-06 | Giai đoạn 1 chỉ cảnh báo, kể cả ở production; lỗi khi khởi động chỉ ở giai đoạn 2 hoặc khi bật strict. Xác nhận độ dài khoá thật (COR-Q4). Test quét `plugins/*` cho cặp id lồng nhau |
| R-C6 | ARC-09 (ma trận Go↔SQL) phát hiện **lệch quyền thật** giữa `human_require`/`machine_require` và RBAC Go | ARC-09 | ARC-09 chỉ thêm test. Lệch phát hiện được thành task Core/bảo mật riêng có review của owner. Không sửa SQL quyền trong PR test. Không viết lại `human_require` lần 4 (nguy cơ deadlock, xem `arch` §2) |
| R-C7 | Log helper best-effort **lộ PII hoặc token** qua `attrs` | CQ-01…03 | Test khẳng định email và token không có trong log; label metric `op` là hằng số |

### 2.2 Kiến trúc / API

| ID | Rủi ro | Task | Giảm thiểu |
|---|---|---|---|
| R-A1 | Snapshot chữ ký **quá nhiễu** (mã sinh `coreapi`, kiểu TS suy luận dài) nên reviewer bỏ qua diff | ARC-03, ARC-04 | In theo tên symbol; phân loại `coreapi` theo oasdiff; rút gọn kiểu sinh |
| R-A2 | Nhãn **Experimental bị lạm dụng** để né cam kết SemVer | ARC-02 | ADR giới hạn thời gian và có issue theo dõi; danh sách Experimental hiện trong snapshot; chỉ hợp lệ trước tag đầu tiên |
| R-A3 | **Sửa migration tại chỗ khi "unreleased"** trong khi đã có môi trường chạy migration đó, gây drift schema | ARC-07, TST-04 | Owner trả lời ARC-Q3 trước khi chấp nhận ARC-07 §4. Đề xuất áp dụng lint expand-only ngay cho migration sau `202612290505` |
| R-A4 | ARC-06 kiểm lúc Build theo kiểu **fail-closed** chặn khởi động của app tự lắp Audit | ARC-06 | Chưa có downstream. Có đường hạ xuống Warn (ARC-Q6) |

### 2.3 Hiệu năng / vận hành

| ID | Rủi ro | Task | Giảm thiểu |
|---|---|---|---|
| R-O1 | **Đặt ngưỡng trước khi có baseline** làm gate flake hoặc vô nghĩa | PRF-08…10 | ≥10 lần chạy baseline; gate allocs/op trước, ns/op chỉ advisory cho tới khi CV < 10%; base và head chạy cùng job với benchstat |
| R-O2 | **Đo nhầm DB dev** | PRF-07, PRF-09…11 | Guard tên DB, từ chối host lạ, DB tạm tự xoá |
| R-O3 | **pprof lộ dữ liệu** | PRF-01 | Mặc định tắt; chỉ trên listener ops riêng (`server.ops_addr`); production từ chối cấu hình khác; giữ nguyên NetworkPolicy; có ADR |
| R-O4 | **GOMEMLIMIT sai** gây GC thrashing hoặc không ngăn được OOM | PRF-02 | 80% limit, ghi rõ "chưa đo"; hiệu chỉnh sau PRF-07; tắt được qua values |
| R-O5 | **BREACH** nếu thêm nén on-the-fly cho API | PRF-03, PRF-04 | ADR: không dùng gzip middleware cho API; nén ở ingress, loại trừ route chứa secret; trong app chỉ nén tĩnh asset |
| R-O6 | Budget bundle sát (headroom khoảng 3,5%, đo trên `2a0e09e`) làm PR vô hại đỏ | PRF-05, PRF-06 | Đo lại trên HEAD trong PRF-05. Muốn nâng budget thì cần ADR, không ép code |

### 2.4 Kiểm thử / CI

| ID | Rủi ro | Task | Giảm thiểu |
|---|---|---|---|
| R-T1 | Bật protection **khoá chính owner**: tác giả duy nhất không tự duyệt được code-owner review | TST-01 | Đầu tiên đặt `enforce_admins:false` và số approval theo TST-Q2; JSON khôi phục có sẵn trong repo |
| R-T2 | Required check **treo** khi đổi tên job | TST-05 | Job `ci-gate` gom; quy ước đổi tên kèm `.github/branch-protection.json` |
| R-T3 | Skip-guard sinh nhiễu vì có skip hợp lệ | TST-03 | Chế độ báo cáo 1 sprint; allowlist có lý do |
| R-T4 | Lint expand-only **chặn migration cần thiết** | TST-04 | Mốc cắt baseline và marker `-- expand-exception:` được duyệt qua CODEOWNERS |
| R-T5 | Chuyển 54 file test DB (TST-06) **xung đột với PR Core** | TST-06 | Chỉ chạm package không có PR Core đang mở; PR ≤ 5 file |

### 2.5 Tài liệu

| ID | Rủi ro | Task | Giảm thiểu |
|---|---|---|---|
| R-D1 | CHANGELOG **mất mục** khi tái cấu trúc | DOCP-07 | Đóng băng 1 ngày; script đếm mục trước và sau |
| R-D2 | Tài liệu **lệch lại** vì team khác đổi hành vi (PAGE_TOKEN, release-state, key config) | DOCP-04, 06, 11 | Viết theo "hiện trạng kèm link task"; config reference sinh từ registry; drift check trong CI |
| R-D3 | LICENSE bị coi là xong khi chỉ có placeholder | DOCP-08 | Không tạo LICENSE giả; ghi "chờ owner" trong DECISIONS và README |
| R-D4 | Di chuyển `docs/progress`, `review-ext` **phá link** của agent và quy trình | DOCP-12 | Phase A chỉ thêm banner; chỉ di chuyển sau khi khảo sát (phase B, backlog) |

## 3. Sổ đăng ký thay đổi hành vi / breaking

Kế hoạch **không có thay đổi phá vỡ public API**: 20 gói Go, 4 gói npm, HTTP `api/core.openapi.yaml`. Các thay đổi Go là additive và được snapshot (ARC-03) bắt. Bảng dưới liệt kê **thay đổi hành vi** mà người vận hành hoặc tích hợp có thể nhận thấy.

| Task | Thay đổi | Ai bị ảnh hưởng | Đường giảm nhẹ / additive | Ghi CHANGELOG |
|---|---|---|---|---|
| COR-04 | Inactivity lock chỉ khoá sau khi đã cảnh báo, nên người dùng không còn bị khoá bất ngờ | User và admin | Sửa lỗi; không đổi API; dùng cột `inactive_warned_at` có sẵn | Fixed |
| COR-05 | PAGE_TOKEN dưới 32 byte bị cảnh báo; giai đoạn 2 thì lỗi khi khởi động | Người vận hành có khoá ngắn | Giai đoạn 1 chỉ cảnh báo; giai đoạn 2 lỗi, hoặc lỗi ngay khi bật `config.strict` | Changed (+UPGRADING) |
| COR-06 | Manifest plugin có prefix env trùng lồng (`a` / `a_b`) hoặc khai secret DB của plugin khác bị từ chối | Tác giả plugin ngoài repo (hiện chưa có) | Không đổi regex id; test quét `plugins/*`; delimiter `__` chỉ ở major (COR-Q7) | Changed |
| COR-07/08 | Key config lạ hoặc chết thì cảnh báo; khi bật strict thì lỗi | Người vận hành | Cảnh báo trước; strict opt-in; mặc định strict chỉ ở major (COR-14) | Added / Changed |
| COR-10 | Handler job có timeout (opt-in); 1.x mặc định không timeout | Handler chạy lâu (privacy, dataio, storage) | Mặc định 0; chỉ đặt mặc định khác 0 sau khi có số đo PRF-11 | Changed (+UPGRADING) |
| COR-09 | `rotate-keys` thoát 1 nếu còn hàng không giải mã được | Script vận hành | Cờ `--allow-failures` (COR-Q5) | Changed (+UPGRADING) |
| CQ-10 (API) | Thông điệp problem `settings` (`/core/smtp/tls_mode`) bỏ "(SEC-18)" | Client hiển thị nguyên văn message | Error code giữ nguyên; UI bản địa hoá theo code | Changed |
| COR-11 | Dispatcher có thể chạy nhiều goroutine | Subscriber cần thứ tự | Mặc định concurrency=1; chỉ subscription `Unordered` mới chạy song song | Added |
| CQ-03 | Export dữ liệu cá nhân hoặc CSV trả 500 khi ghi audit lỗi (fail-closed), thay vì thành công im lặng | Người dùng export | Owner quyết (CQ-Q1). Dùng mã lỗi `internal` hiện có, hoặc thêm mã additive | Changed |
| CQ-04 | `dataio` trả lỗi có kiểm soát khi params JSONB hỏng, thay vì chạy với giá trị rỗng | Hiếm (dữ liệu hỏng) | Chỉ khi dữ liệu bất thường | Fixed |
| CQ-07/08 | `create-webkit-app` không `--webkit-path` thì từ chối, kèm cờ `--allow-unpublished`; đường dẫn ghi tương đối, kèm cờ `--absolute-paths` | Người dùng scaffold | Luồng cũ vốn đã hỏng (DX-01) | Changed |
| CQ-10 | Thông điệp lỗi config bỏ mã ticket (`SEC-18`…), chỉ in một lần, kèm hint | Người grep log | Giữ tên key ở đầu thông điệp; exit code không đổi | Changed |
| TST-04 | Lint expand-only cho migration mới | Người viết migration | Baseline và marker ngoại lệ | (quy trình) |
| ARC-02 | human_tx/machine_tx và một số symbol đánh dấu Experimental: thu hẹp cam kết SemVer **trước** tag | Người dùng Go API | Chỉ đổi comment và docs; hợp lệ trước tag đầu tiên (ARC-Q5) | Changed (docs) |

## 4. Chiến lược rollback

### 4.1 Cơ chế (chi tiết ở [TEST_STRATEGY.md](TEST_STRATEGY.md) §E)

| Loại thay đổi | Rollback mặc định | Điều kiện |
|---|---|---|
| Mã thuần (bug-fix, refactor, tooling) | `git revert` PR; CI xanh trên PR revert | Mỗi PR một task nên revert được độc lập |
| Hành vi mới có thể gây hại | Cờ config tắt được (`config.strict`, pprof, concurrency, skip idempotency); test cả hai chế độ | Khi tắt, hành vi phải bằng bản cũ |
| Migration DB | **Forward-fix**, không chạy Down trên production; migration expand-only để image cũ chạy được trên schema mới, có bằng chứng `rolling-upgrade` | Kế hoạch hiện **không tạo migration mới** (Core xác nhận). Nếu phát sinh thì phải qua TST-04 |
| Cổng CI mới | Hạ về chế độ báo cáo (`continue-on-error: true`) bằng một dòng; hoặc revert | Không áp dụng cho scanner bảo mật đang có; với gate P0 bắt buộc phải có owner duyệt (Q-PROG3) |
| Cài đặt GitHub (branch protection) | JSON trong repo; `gh api -X PUT/DELETE` để khôi phục; đã thử khôi phục một lần | Owner thực hiện |
| Helm / alert | `helm rollback`; `promtool test rules` trên bản cũ | |
| Tài liệu | Revert PR | CHANGELOG: kiểm đếm mục |
| Dữ liệu đã ẩn danh (COR-01) | **Không có đường quay lại dữ liệu**. Bản sao chỉ dùng cho staging: xoá rồi tạo lại từ backup | Bắt buộc `--dry-run` và xác nhận trước khi chạy |

### 4.2 Task rủi ro cao: điều kiện kích hoạt rollback

| Task | Kích hoạt rollback khi | Hành động |
|---|---|---|
| TST-01 | Owner bị khoá merge hotfix khẩn cấp | Tạm hạ `enforce_admins`/approval bằng JSON đã lưu; ghi lại vào DECISIONS |
| COR-01 | Bản sao staging thiếu dữ liệu cần cho kiểm thử | Revert hoặc sửa danh mục bảng; tạo lại bản sao từ backup |
| COR-03 | Có route quản trị trả lời khi maintenance bật | Revert ngay. Test đường bị từ chối phải bắt được trước khi merge |
| COR-07/08 | App ở môi trường nội bộ không khởi động sau khi nâng cấp | Tắt `config.strict`; nếu vẫn lỗi thì revert |
| COR-10/11 | Event giao trùng hoặc sai thứ tự; throughput giảm so với baseline PRF-11 | Đặt timeout về 0 (tắt), concurrency=1; revert nếu cần |
| CQ-03 | Export fail hàng loạt vì audit lỗi tạm thời | Hạ về log + metric bằng cờ, nếu owner chọn đường đó |
| TST-03/04, CQ-06, DOCP-13 | Gate báo sai nhiều, chặn PR hợp lệ | `continue-on-error` cho gate đó; sửa rule; bật lại |
| ARC-03/04/08, TST-05 (gate P0 bắt buộc) | Gate báo sai, chặn PR hợp lệ | **Không** tự hạ: owner duyệt (Q-PROG3) và ghi DECISIONS; ưu tiên sửa rule hoặc nhãn `api-break-approved` |
| PRF-01/02 | pprof lộ ra ngoài ops port; GC thrashing | Tắt qua values; revert |
