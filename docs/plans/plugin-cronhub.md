# CronHub · Kế hoạch giao việc cho agent

**Trạng thái đề xuất, 20/12/2026.** Đã đối chiếu với Webkit `origin/master@0da5a86`. Chưa có plugin hay binary CronHub. Các tên bảng, route, ngưỡng và quyết định dưới đây là hợp đồng dự kiến. Trước mỗi PR, kiểm lại HEAD và ghi nhận sai khác. [Thiết kế UI](cronhub-ui.md) · [Nghiệm thu và vận hành](cronhub-acceptance.md) · [Tra cứu cho agent](../ai/INDEX.md).

## 1. Mục tiêu và giới hạn

Quản trị lịch nghiệp vụ trên Linux từ Webkit. Người trực phải biết lịch nào đáng lẽ đã chạy, máy nào đã xác nhận kết quả, máy nào chưa đối soát, phiên bản nào có hiệu lực và ai duyệt thay đổi. Khi trung tâm mất kết nối, lịch Local đã duyệt được tiếp tục trong hạn cho phép. Một lần bấm chạy lại không được làm thay đổi lịch sử cũ.

**Mốc đầu tiên** là nhập danh mục chỉ đọc từ dữ liệu đã lược thông tin nhạy cảm, hiển thị lịch và so sánh dự báo. **Mốc tiếp theo** dùng đồng hồ giả và bộ mô phỏng để chứng minh không chạy chồng. **Pilot** chỉ sử dụng tác vụ đã phê duyệt trên máy thử nghiệm có chủ sở hữu. Không sửa crontab tự động, không đưa lệnh gốc, biến môi trường hay bí mật lên UI. Giữ lịch hệ điều hành và ứng dụng do nhà cung cấp quản lý ở cơ chế gốc.

MVP có Local, Central, Manual, pinned và fan-out. Phạm vi pilot chỉ cho phép tham chiếu mã tác vụ trong danh mục cục bộ có phiên bản. Môi trường đích có quyền từ chối. Tách đánh giá riêng cho script tự do, Git, bundle, Docker, pool, DAG, webhook và SSH. MCP chỉ đọc dữ liệu tổng hợp có giới hạn quyền. Không mở quyền ghi từ MCP.

### Bản đồ trách nhiệm

| Thành phần dự kiến | Sở hữu | Khi mất kết nối |
|---|---|---|
| `plugins/cronhub/` | Hợp đồng OpenAPI, quản trị phiên bản, phê duyệt, danh sách đích, lịch Central, đối soát, giao diện | Hiển thị thời điểm dữ liệu cuối, không suy diễn kết quả |
| `cmd/webkit-runner/` và package riêng của binary | Trạng thái lịch Local, quan sát, nhật ký bền cục bộ, adapter tới bộ thực thi đã được đơn vị vận hành duyệt | Chỉ tiếp tục Local còn hạn, không nhận thay đổi mới |
| PostgreSQL schema `cronhub` | Sự thật phía trung tâm về cấu hình, lượt dự kiến, kết quả đã nhận và lịch sử | Không cấp thêm quyền thực thi khi trung tâm không ghi được |
| Storage | Bản lưu log đã lọc, có hạn lưu và đối soát | Hoãn lưu trữ, giữ riêng trạng thái thực thi |
| Webkit core | Authz, audit, notify, jobs nội bộ, storage, reporting | Giữ nguyên hợp đồng của các plugin hiện có |

Chọn một bộ tính lịch dùng chung thuần Go trong package công khai nếu qua được kiểm tra import của plugin. Nếu không, dùng bộ fixture chung và đối chiếu hai implementation. Binary phải build độc lập, không import server, cấu hình DB hoặc khóa của core. Bastion là đường truyền HTTPS tùy chọn, phải kiểm thử xác minh TLS hai chặng và mất kết nối. Một Bastion vẫn là điểm lỗi đơn.

## 2. Quy tắc thực thi cần khóa trước khi phát triển

### 2.1. Ai quyết định một lượt chạy?

| Chế độ | Chủ lịch | Quy tắc mặc định |
|---|---|---|
| Local | Máy đã nhận đúng revision có hiệu lực cho khoảng thời gian đó | Trung tâm tính lịch dự kiến để so sánh. Không tạo công việc thay cho máy mất mạng. |
| Central | CronHub | Chỉ lập lịch khi dịch vụ sẵn sàng. Máy offline không được máy khác chạy hộ. |
| Manual | Người có quyền yêu cầu chạy revision đã phát hành | Không tạo lịch lặp. Chặn khi đích không xác nhận sẵn sàng. |

Pinned gắn một UUID cố định. Fan-out chốt danh sách UUID khi duyệt revision, ghi lại từng đích cho mỗi lượt. Nếu chọn bằng tag, cho xem trước danh sách và diff khi tag thay đổi. Thêm máy, đổi môi trường hoặc mở rộng phạm vi cần duyệt lại. Máy mới không tự nhận lịch cũ. Tên và IP chỉ là thuộc tính hiển thị.

- Dùng khoảng hiệu lực nửa mở `[effective_from, valid_until)` theo từng máy. Chỉ đổi chủ khi đã xác nhận chủ cũ dừng và không còn lượt đang chạy hoặc bất định. Chặn chuyển giao nếu thiếu bằng chứng. Với crontab cũ, người vận hành chịu trách nhiệm xác nhận tắt lịch cụ thể. Lưu biên bản, mốc UTC và người xác nhận.
- Offline mặc định bị tắt với tác vụ nhạy cảm. Đề xuất pilot cho tác vụ ít rủi ro tối đa 4 giờ từ lần xác nhận gần nhất, kiểm thử cả sát hạn. Quá hạn dừng nhận lượt mới. Đồng hồ bất thường hoặc trạng thái bền bị mất thì chuyển sang cần đối soát. Không tự kéo dài hạn khi restart.
- Pause, disable và maintenance có hai mốc, yêu cầu tại trung tâm và xác nhận tại từng máy. Hiện rõ máy chưa nhận. Không hứa hủy tức thì lúc offline. Với tác vụ đòi hỏi thu hồi ngay, chọn Central và yêu cầu kiểm tra trực tuyến. Hết hạn không đồng nghĩa tác vụ đang chạy đã kết thúc.
- Một máy chỉ có một chủ cho mỗi lịch. Chuyển đổi từng máy, giữ trạng thái riêng khi fan-out mới chuyển được một phần. Khi nâng cấp, máy chưa hiểu phiên bản chính sách phải từ chối cấu hình mới.

### 2.2. Ngữ nghĩa thời gian

- Năm trường theo phút, timezone IANA, lưu instant UTC và giữ chuỗi gốc để giải thích. Mặc định đề xuất cho lịch mới là ngày trong tháng **hoặc** thứ khi cả hai bị giới hạn. [Parser core](../../go/internal/core/jobs/cron.go) dùng UTC và yêu cầu cả hai cùng khớp. Không thay đổi parser core để phục vụ plugin.
- Công bố dialect, phiên bản quy tắc và phiên bản dữ liệu múi giờ trong fixture. Múi giờ không hợp lệ hoặc cú pháp ngoài tập hỗ trợ phải báo không tương thích. So sánh tối thiểu 10 mốc sắp tới với nguồn trước khi chuyển. Nếu thiếu mốc do lịch thưa, yêu cầu review thủ công.
- Đề xuất DST cho lịch mới là bỏ mốc giờ địa phương không tồn tại và chỉ lấy lần đầu khi giờ lặp. Kiểm tra Asia/Ho_Chi_Minh, UTC, America/New_York, ngày 29/2, ngày 31 và đổi timezone. Lịch cũ khác quy tắc phải hiện cảnh báo.
- Misfire mặc định `skip`, ghi missed sau khoảng trễ được phép khi đủ bằng chứng. `run_latest` chỉ dành cho loại cho phép chạy bù, tối đa một lần trong cửa sổ. Maintenance đã xác nhận tạo `skipped_maintenance`, không chạy bù. Phân biệt chưa nhận dữ liệu với bỏ lỡ thực sự.
- Concurrency theo cặp job và máy. `forbid` mặc định ghi `skipped_overlap`. `queue` có giới hạn độ sâu và hạn chờ. Chặn chạy chồng khi lượt trước còn unknown. Chưa bật `allow` ở pilot.

### 2.3. Định danh và đối soát

Ba tầng **execution → target → attempt**. Một lượt theo lịch có định danh duy nhất theo job và mốc UTC, độc lập với replica, thời điểm nhận, revision và số retry. Với lịch Local, máy báo trước khi trung tâm tạo bản dự kiến vẫn ánh xạ cùng lượt. Xác định revision theo khoảng hiệu lực tại thời điểm dự kiến. Báo cáo khác revision đưa vào đối soát.

| Đối tượng | Bất biến |
|---|---|
| Lượt theo lịch | Unique có điều kiện `(job_id, scheduled_for_utc)` cho trigger schedule. `scheduled_for_utc` bắt buộc. |
| Lượt thủ công | Khóa idempotency theo scope, actor và thao tác, lưu dấu nội dung. Dùng lại khóa với nội dung khác trả conflict. |
| Đích | Unique `(execution_id, runner_id)`. Giữ snapshot tên, scope và revision. |
| Lần thử | Unique `(target_id, attempt_no)`. Lần thử cũ không được ghi đè kết quả lần mới. |
| Sự kiện | ID nguồn ổn định trong từng lần thử. Gửi lại cùng dữ liệu không tạo event, audit hoặc thông báo mới. Dữ liệu mâu thuẫn cần điều tra. |

Trạng thái dự kiến của lần thử là `queued → claimed → running → succeeded | failed | timed_out | cancelled`. Có thể từ chối trước khi bắt đầu bằng `policy_denied`. Hủy khi đang chạy là `cancel_requested` đến khi có bằng chứng. Mất xác nhận sau khi có thể đã bắt đầu dẫn tới `unknown`. Đánh dấu unknown khi hết lease chỉ là kết luận về quan sát. Không suy ra tiến trình đã dừng, không cấp lại lượt đó. Kết quả đến muộn đúng lần thử có thể giải quyết unknown, giữ lịch sử trước và sau. Kết quả cuối đã xác nhận không sửa âm thầm.

Retry tự động mặc định bằng 0. Chỉ cân nhắc với lỗi tạm thời đã xác nhận và tác vụ có bằng chứng lặp an toàn. Retry tạo attempt mới. Người dùng chủ động chạy lại máy lỗi tạo execution con liên kết bản gốc, lọc lại quyền và xác nhận lại revision. Không đưa unknown vào nhóm lỗi. Không cam kết tác động ngoài hệ thống chỉ xảy ra một lần.

Tổng hợp theo đích, ưu tiên hiện số chưa xác định, đang chờ và đang chạy. Khi tất cả đã xác nhận, thành công lẫn thất bại là `partial`. Tất cả bị bỏ qua là `skipped`. Không đích hợp lệ là lỗi cấu hình. Dashboard hiển thị riêng số chưa đối soát và mẫu số của tỷ lệ thành công.

## 3. Hợp đồng dữ liệu và tích hợp

### 3.1. Gợi ý schema tối thiểu

Migrations đặt tại `plugins/cronhub/backend/migrations/`. Dùng UUID cho ID, `timestamptz` cho thời điểm và version cho bản ghi có thể sửa. Không FK sang Inventory. Các ràng buộc duy nhất ở §2.3 nằm trên bảng thường. Chỉ partition lịch sử sau khi đo, không thêm timestamp tạo vào khóa chống trùng để lách giới hạn partition.

| Bảng dự kiến | Trường và đường truy vấn quan trọng |
|---|---|
| runners, observed_schedules | scope, env, UUID máy, tên, tags, nguồn, mã tham chiếu đã lọc, phiên bản quan sát, last_seen. Trạng thái quản trị, kết nối và sức khỏe độc lập. |
| jobs, job_revisions | Job có slug unique theo scope và env, version, active_revision, archived_at. Revision unique theo job và số phiên bản, lưu catalog ID/version, lịch, timezone, chế độ, đích, policy, tác giả, lý do. |
| job_approvals, schedule_assignments | Quyết định gắn đúng revision và danh sách đích. Mỗi cặp job/máy có lịch sử chủ, hạn, revision mong muốn và đã xác nhận, không cho hai khoảng chủ sở hữu giao nhau. |
| maintenance_windows | Scope và snapshot đích, từ/đến, lý do, trạng thái đồng bộ từng máy. |
| job_executions, execution_targets, execution_attempts | Định danh §2.3, trigger, parent, actor, expected_at, started_at, finished_at, result_code. Index lịch sử theo scope, thời điểm giảm dần và ID. Index riêng truy vấn đang chờ đối soát. |
| execution_events, execution_logs | Timeline theo attempt và thứ tự nguồn. Metadata log có key nội bộ, dung lượng, tính đầy đủ, thời hạn, trạng thái lưu riêng. Không nhúng log thô vào JSON sự kiện. |
| incidents | Khóa gộp sự cố theo phạm vi, loại và đối tượng. Lưu first_seen, last_seen, số lần, xác nhận, hồi phục. |

Dùng keyset cho lịch sử, lấy theo lô nhãn và đích, kiểm scope trước count. Đo plan dưới role plugin. Giữ bản ghi dedupe lâu hơn cửa sổ phát lại và thời gian máy có thể đối soát. Nếu lịch sử đã hết hạn, chuyển dữ liệu quá muộn sang review, không tái tạo lượt chạy mới. Quota, thời hạn theo loại dữ liệu và nghĩa vụ riêng tư phải được chủ dữ liệu chốt trước pilot.

### 3.2. OpenAPI và quyền

Nguồn dự kiến `plugins/cronhub/api/cronhub.openapi.yaml`, đường dẫn dưới `/cronhub` theo quy ước API v1. Đặt tên operation duy nhất. Đây là nhóm chức năng quản trị để agent viết contract, không phải endpoint đã có.

| Nhóm API | Quyền `cronhub:*` theo scope | Phải chứng minh |
|---|---|---|
| GET runners, observations, jobs, revisions, calendar | read | Không trả lệnh, secret, log, đường dẫn bí mật. Phân trang, preview có timezone và cảnh báo dialect. |
| Tạo job, tạo revision, submit | write | Draft mới khi đổi cấu hình. Không sửa revision cũ. |
| Approve/reject, publish, rollback | approve hoặc publish đúng thao tác | Người viết không tự duyệt. Prod yêu cầu phiên nâng cao. Rollback tạo revision mới theo policy hiện hành và duyệt lại. |
| Manual, cancel, re-run failed | run hoặc cancel đúng thao tác | Chốt danh sách đích và quyền từng máy trước mutation. Từ chối toàn yêu cầu vượt scope. Hủy có xác nhận riêng. |
| Quản trị máy, pause, maintenance, chuyển chủ | manage | Cần lý do, trạng thái từng máy và xác nhận thay đổi nhạy cảm. |
| GET executions, targets, attempts, incidents | read | Chỉ tổng hợp phần actor được thấy. Không lộ tổng toàn hệ thống qua count, filter, export. |
| Đọc log, tải log | read + logs, tải thêm download | Kiểm lại từng lần, audit truy cập theo chính sách. Không trả URL công khai kéo dài sau thu hồi quyền. |

Route có scope dùng [quy ước quyền](../ai/backend/permissions.md). Với production, yêu cầu step-up cho thay đổi có tác động vận hành, kể cả run, cancel và đổi phạm vi. Chặn nếu không có bằng chứng phiên phù hợp. Chỉ cấp cho người dùng quyền thao tác, danh tính máy không được duyệt hoặc quản trị. Tách trạng thái phê duyệt nghiệp vụ khỏi phê duyệt capability plugin.

Bản ghi có version dùng If-Match (428 khi thiếu, 412 khi cũ). 409 khi trạng thái hoặc khóa idempotency xung đột, 422 khi nội dung không hợp lệ, 503 khi phụ thuộc bắt buộc chưa sẵn sàng. Bám mã lỗi chung cho 401/403/404. Ghi diff được phép, actor, revision và lý do bằng [audit trong transaction](../ai/backend/audit.md). Không ghi heartbeat hoặc từng khối log vào audit chain. Sự kiện nghiệp vụ bắt buộc phải rollback khi audit lỗi.

### 3.3. Những giả định Webkit cần kiểm chứng

| Năng lực | Cách dùng và tiêu chí quyết định |
|---|---|
| [Jobs](../ai/backend/jobs.md) | Dùng handler định kỳ theo phút cho đối soát, monitor, retention. Tách ledger nghiệp vụ khỏi khóa dedupe tạm của queue. Không thay backend Jobs hoặc thêm tick 15 giây cho MVP. |
| [SDK](../../go/module/deps.go) | Chưa có contract chung để cấp danh tính máy, kiểm step-up và dùng Redis trực tiếp. ADR phải chọn tích hợp đã duyệt hoặc PR core riêng, có tests từ chối. Không mở bảng IAM cho plugin. |
| [Vòng đời](../ai/backend/plugin-lifecycle.md) | Isolated, khai báo tối thiểu theo từng PR. Không phụ thuộc `plugin_read` Inventory. Nếu cần liên kết, lưu ref tùy chọn và chỉ hiện liên kết khi có quyền. Tắt Inventory vẫn chạy được. |
| [Giới hạn HTTP](../ai/ARCHITECTURE.md) | Đo tải song song với UI, bảo đảm còn tài nguyên cho quản trị. Không mặc định dùng long-poll 25 giây ở tier standard. Tách hạn mức nếu kết quả đo yêu cầu. |
| [Storage](../ai/backend/storage.md) | Workspace chỉ là vùng tạm từng pod. ACK lưu bền chỉ sau khi dữ liệu đã vào nơi lưu chung bền vững. Archive bất đồng bộ, reconcile sau crash, chống lặp, kiểm tổng byte, số object và TTL. Không giả định Bastion cho phép URL `/files`. |
| [Reports](../ai/backend/datasets.md), [MCP nghiệp vụ](../guides/mcp.md) | Đăng ký datasets `cronhub.execution_daily`, `cronhub.runner_health`, `cronhub.schedule_compliance` theo scope. MCP chỉ tổng hợp lỗi và máy offline. Không trả log, secrets hoặc tool thay đổi trạng thái. |

Log trực tiếp là tính năng sau khi chứng minh archive bền. Có thể dùng cache ngắn hạn qua contract được duyệt. Giới hạn dung lượng cục bộ, cảnh báo trước đầy, đánh dấu truncated/gap rõ ràng. Khi không thể ghi bằng chứng bắt buộc, ngừng nhận công việc cần bằng chứng đó. Cảnh báo qua [Notify](../ai/backend/notifications.md) có gộp và hồi phục, thêm giám sát ngoài Webkit để phát hiện chính hệ thống ngừng hoạt động.

## 4. Chia PR và giao agent

Chạy tối đa ba agent con cùng lúc. Mỗi hàng là một nhiệm vụ độc lập trên nhánh riêng từ commit đã đạt điều kiện. Model gợi ý trong phiên này **L** = `gpt-6-luna` medium cho kiểm tra cơ học, **S** = `gpt-6.2-sol` medium cho triển khai có phạm vi hẹp, **A** = `gpt-6.3-astra` high cho quyết định xuyên hệ thống hoặc review rủi ro. Khi không có model tương ứng, dùng model gần nhất theo độ khó. Không gửi toàn bộ lịch sử chuỗi chat.

| PR | Model · sau PR | Phạm vi, nguồn đọc tối thiểu | Đầu ra phải kiểm chứng |
|---|---|---|---|
| CH00 | A · đầu tiên | §1–2, SDK, Jobs, vận hành | ADR chọn dialect, chủ lịch, danh mục tác vụ, thời hạn offline, hành vi revoke, engine đã duyệt, danh tính, step-up và tiêu chí dừng. Ghi câu hỏi chưa chốt. |
| CH01 | S · 00 | §3, [scaffold](../ai/backend/crud.md) | Khung isolated tắt mặc định, manifest, API chỉ đọc, migration đầu, fixture hai scope, client sinh, kiểm cài sạch và rollback app. |
| CH02 | S · 01 | backend observations, runners | Nhập snapshot đã lọc, ghi nguồn, phát hiện drift và trùng, giao diện đọc dữ liệu. Snapshot lặp không nhân đôi, thiếu quyền không trả dữ liệu. |
| CH03 | S · 01 | §2.2, fixture thời gian | Thư viện preview, test dialect, DST, timezone, clock skew. Sai khác với lịch gốc phải chặn chuyển tự động. |
| CH04 | S · 02,03 | [UI](cronhub-ui.md), frontend plugin | Hub đọc, Jobs, Runners, so sánh lịch và preview. E2E chứng minh không có mutation khi quan sát. **Mốc demo đọc.** |
| CH05 | A · 00 | SDK, auth, pluginiso | Đề xuất và kiểm tra ranh giới danh tính máy, thu hồi, phiên nâng cao, ma trận phiên bản. Nếu cần sửa core, tách PR riêng trước khi mở quyền thật. |
| CH06 | S · 01,03,05 | revisions, approval, maintenance, §3.2 | Tạo draft, duyệt, publish, rollback bằng revision mới, audit và version conflict. Test đồng thời và từ chối tự duyệt. |
| CH07 | A · 06 | §2–3, backend execution | Ledger, single owner, snapshot đích, trạng thái và đối soát bằng đồng hồ giả. Test hai replica, restart, sự kiện trễ, trường hợp bất định. |
| CH08 | S · 07 | package mô phỏng, fixtures | Mô phỏng 3 chế độ, hết hạn, pause, từ chối, chuyển chủ, retry an toàn và fan-out. CI không truy cập máy thật. **Mốc mô phỏng.** |
| CH09 | S · 07 | Storage, audit | Metadata, lưu bền, retention, quota, GC. Chuyển pod giữa chừng, lỗi archive vẫn giữ kết quả thực thi. |
| CH10 | S · 07 | frontend, [UI](cronhub-ui.md) | Editor, diff, approval, timeline, execution detail với dữ liệu giả. Agent không tự mở rộng API. |
| CH11 | S · 08,09,10 | API đã sinh, [UI](cronhub-ui.md) | Nối log, thao tác có quyền, console, lịch bảo trì, xử lý reconnect và 412. E2E mobile, bàn phím, vi/en. |
| CH12 | S · 08,09 | datasets, notify, MCP | Incidents, gộp cảnh báo, dashboard Home, MCP chỉ đọc. Test hai scope, người bị thu hồi quyền, bật/tắt Inventory. |
| CH13 | A · 05,08,09 | ADR đã duyệt, runner độc lập | Tích hợp adapter tác vụ được phép trong lab. Đánh giá quyền cục bộ, giới hạn tài nguyên, tương thích, phục hồi và quy trình cập nhật. Thiếu ADR an toàn thì giữ simulator. |
| CH14 | S + A review · 11–13 | [Ma trận nghiệm thu](cronhub-acceptance.md) | Kết quả 100 và 1.000 máy giả, rollback, test HA, review quyền độc lập, báo cáo giới hạn. Chặn release khi thiếu bằng chứng bắt buộc. |
| CH15 | L tổng hợp + chủ vận hành · 14 | Runbook, bằng chứng CH14 | Pilot có biên bản cho từng lịch, giám sát, kiểm tra chủ duy nhất và diễn tập hoàn trả. Chỉ chủ vận hành mở rộng rollout. |

### Phối hợp và chi phí

- Bắt đầu bằng CH00. CH01 và CH05 có thể song song. Sau CH01 chia CH02 và CH03. Sau CH07 chia CH08, CH09 và CH10. Tách người duyệt khỏi tác giả ở CH05, CH07 và CH13.
- Một đầu mối tích hợp quản lý `plugin.yaml`, file OpenAPI, số migration, registry, capability snapshot, lockfile và mã sinh. Mỗi PR có thay đổi hợp đồng phải đồng bộ trước merge. Không để hai nhánh đồng thời chỉnh cùng file sinh. Task gửi yêu cầu đổi API phải kèm ví dụ response và test bị ảnh hưởng.
- Mỗi agent nhận một hàng, các mục được dẫn, 1–2 chủ đề CLI và fixture liên quan. Khởi đầu khoảng 2–4k ký tự tài liệu, mở rộng theo symbol khi cần. Báo lại dưới 250 từ, đính kèm đường dẫn thay vì dán log. Chỉ nâng model khi phải giải quyết mâu thuẫn hợp đồng, race hoặc quyền.
- Để kiểm tra nhanh sau CH01 dùng `node tools/webkit-plugin/bin/webkit-plugin.mjs preflight cronhub --fast`. Xem [TASKS](../ai/TASKS.md) trước khi chọn gate đầy đủ. Agent L kiểm link, i18n, diff generated, tổng hợp PASS/FAIL/SKIP. Agent A chỉ đọc diff rủi ro và test chứng minh.

### Prompt giao ngay cho CH00

> Đọc AGENTS.md, docs/plans/plugin-cronhub.md §1–2, §3.3 và docs/plans/cronhub-acceptance.md. Tra context jobs,plugin-lifecycle và chữ ký Deps. Viết ADR trong docs/architecture cho CH00, chưa sửa runtime. Lập bảng người có quyền quyết định, rủi ro và phương án mặc định. Dùng một job ba máy để mô tả Local bị mất mạng, Central trùng tick và Manual gửi lại. Chỉ ra bằng chứng cần có trước khi chuyển một lịch gốc. Ghi rõ contract nào có thật, contract nào cần PR riêng. Không dùng máy thật. Báo file đã đổi, lệnh đã chạy và quyết định chưa chốt.

### Mẫu bàn giao các PR sau

> CHxx, base SHA, phụ thuộc đã merge, phạm vi file, hợp đồng đầu vào và fixture. Nêu mục tiêu, điều không được thay đổi, test dương/âm, lỗi phải mô phỏng, lệnh và tiêu chí đạt. Đầu ra gồm diff, bằng chứng hoặc artifact, test bị skip và lý do, rủi ro còn lại, cách rollback và SHA cho agent kế tiếp. Chưa merge hoặc triển khai production chỉ từ nội dung kế hoạch.

## 5. Điều kiện mở pilot

Chốt các giá trị dưới đây tại CH00 theo cấu hình lab. Đây là mục tiêu đề xuất, chưa phải số đo. Đo riêng lúc bình thường, burst và phục hồi. Với mỗi lớp công bố số mẫu, thời gian, p95, lỗi, CPU, RAM, DB pool, quota và điều kiện cache.

| Chỉ tiêu | Ngưỡng đề xuất |
|---|---|
| 100 và 1.000 máy giả, hai replica, mỗi cấu hình chạy ít nhất 30 phút sau warm-up | 0 lượt trùng, 0 sai đích, 0 thao tác vượt scope, 0 mất log đã xác nhận lưu bền |
| UI đồng thời với burst | p95 danh sách job ≤ 200 ms, lịch sử ≤ 300 ms, tổng quan ≤ 500 ms. 0 lỗi HTTP quản trị do cạn slot chờ máy. |
| Log khi kết nối ổn định | p95 hiển thị ≤ 3 giây nếu bật trực tiếp. Thử biên quota, mất pod và kho lưu trữ gián đoạn. |
| Frontend | JS khởi động ≤ 152 KB gzip theo [budget](../../web/scripts/check-budget.mjs), không có vi phạm axe trên luồng đã kiểm tra, rà bàn phím thủ công. |
| Pilot | Một máy thử và một tác vụ ít rủi ro trước, sau đó nhóm ba máy. Đối chiếu đủ một chu kỳ và diễn tập rollback trước khi tăng phạm vi. |

Nếu kết quả chưa rõ, có hai chủ, có sai quyền hoặc mất bằng chứng thì dừng mở rộng. Không khôi phục lịch gốc khi chưa xác nhận chủ mới đã ngừng và mọi lượt dở dang đã được xử lý. Xem [ma trận chi tiết](cronhub-acceptance.md).
