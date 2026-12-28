# Chuỗi hash audit (`audit.tamper_evidence`)

Bật chuỗi hash, mỗi sự kiện audit mới mang một HMAC nối với sự kiện trước. HMAC phủ các cột của sự kiện trong `core.audit_events`, trừ `id` (và chính `event_hash`); IP, user agent, tên và email người thực hiện được phủ qua `pii_digest`. Người sửa được bảng nhưng không có khoá thì không tính lại được chuỗi.

Hai giới hạn cần biết trước khi bật:

- Chuỗi chỉ gồm sự kiện ghi lúc đang bật. Sự kiện có sẵn (hoặc ghi lúc tắt) nằm ngoài chuỗi và không được kiểm.
- Bật chuỗi không tự phát hiện gì. Phải chạy [`audit-verify`](#kiểm-chuỗi) (hoặc [lập lịch](#lập-lịch) cho nó); không có API.

Mặc định là `none` (tắt): chuỗi cần một khoá, và mọi thao tác ghi có audit phải xếp hàng trên đầu chuỗi ([thông lượng](postgres-tuning.md#thông-lượng-của-chuỗi-hash-audit)).

## Bật

1. Tạo khoá: `openssl rand -base64 32`, đặt vào env `WEBKIT_KEYS_AUDIT_HMAC`. Khoá không được nằm trong `webkit.yaml`.
2. Đặt `audit.tamper_evidence: hash_chain` (hoặc env `WEBKIT_AUDIT_TAMPER_EVIDENCE=hash_chain`). Với Helm: `config.audit.tamper_evidence: hash_chain`; chart đọc khoá từ Secret (`secrets.auditHmacKey`).
3. Triển khai lại.

Không thay khoá một mình; xem [xoay khoá](#xoay-khoá). Bật chuỗi mà thiếu khoá thì app từ chối khởi động. `audit.tamper_evidence` được đặt nhưng rỗng (`""` hoặc null trong `webkit.yaml`, hay env `WEBKIT_AUDIT_TAMPER_EVIDENCE` rỗng) cũng bị từ chối: ghi `none` hoặc `hash_chain`, hoặc bỏ hẳn khoá và env.

## Kiểm chuỗi

```sh
webkit audit-verify [--json] [--anchor <seq>:<hash>]...
```

Chạy với cùng cấu hình và env như pod app (`WEBKIT_DB_URL`, `WEBKIT_KEYS_AUDIT_HMAC`, `WEBKIT_KEYS_AUDIT_HMAC_PREVIOUS`...), ví dụ `kubectl exec deploy/<release> -- /webkit audit-verify`. Lệnh chỉ đọc: không migrate, không chạy worker, không ghi gì. Log ra stderr, kết quả ra stdout.

Lệnh đọc toàn bộ chuỗi trong một snapshot (`REPEATABLE READ`), nên app vẫn ghi trong lúc kiểm mà không gây báo sai. Phiên của lệnh tắt `statement_timeout` và `idle_in_transaction_session_timeout`; `transaction_timeout` đặt ở server (PostgreSQL 17) vẫn cắt được, khi đó lệnh thoát 1. Trong lúc kiểm, DDL trên `core.audit_events` (lệnh `partitions`) phải chờ và có thể thất bại, còn thao tác ghi audit có thể bị giữ vài giây sau DDL đang chờ: đừng chạy trùng giờ với `partitions`. Thời gian chạy tỷ lệ với số sự kiện; chưa đo trên dữ liệu lớn.

| Mã thoát | Ý nghĩa |
|---|---|
| 0 | Chuỗi hợp lệ. Cũng là trường hợp `audit.tamper_evidence: hash_chain` mà chưa có sự kiện nào trong chuỗi (`empty`). |
| 3 | **Chuỗi sai.** Chỉ dùng cho trường hợp này. |
| khác (1) | Chưa kiểm được: sai tham số, sai cấu hình, không nối được database, chưa migrate, thiếu khoá HMAC; chuỗi tắt và không có sự kiện nào để kiểm; hoặc một neo đã bị retention xoá (`anchor_retired`). |

Đầu ra cho người đọc gồm số sự kiện đã kiểm, kết quả, đầu chuỗi `seq:hash` và 20 chỗ sai đầu tiên (đếm đủ tất cả). `--json` in đúng một object: `result` (`valid`, `invalid`, `empty`, `anchor_retired`, `error`), `tamper_evidence`, `checked`, `accepted_anonymized`, `retention_gaps`, `head_seq`, `head_hash`, `next_anchor`, `anchors[]` (`seq`, `status`), `mismatch_count`, `mismatches[]` (`seq`, `event_id`, `reason`), `error`.

Sự kiện đã ghi từ trước khi tắt chuỗi vẫn được kiểm khi `tamper_evidence: none`.

### Neo ngoài database

Người có khoá HMAC và quyền ghi database viết lại được cả đuôi chuỗi lẫn bảng đầu chuỗi mà chuỗi vẫn hợp lệ. Cách phát hiện là giữ một **neo** ở nơi họ không sửa được:

1. Sau mỗi lần kiểm thành công, lấy `next_anchor` (dạng `<seq>:<hash>`). Lệnh không in neo cho chuỗi sai.
2. Lưu vào SIEM hoặc kho object lock, ngoài quyền của người quản trị database. Log của [CronJob](#lập-lịch) chỉ là neo khi log được chuyển đi đủ sớm tới nơi như vậy.
3. Lần kiểm sau truyền `--anchor <seq>:<hash>` (lặp lại được). Lệnh kiểm dòng `seq` đó vẫn có đúng hash và đầu chuỗi không lùi xuống dưới nó.

Neo chỉ bảo vệ phần chuỗi tới vị trí của nó: sự kiện ghi sau neo mới nhất vẫn viết lại được. Kiểm và lưu neo càng dày thì khoảng này càng nhỏ.

| Trạng thái neo | Ý nghĩa |
|---|---|
| `ok` | Khớp. |
| `mismatch` | Dòng đó nay có hash khác: lịch sử đã bị viết lại. |
| `head_behind` | Đầu chuỗi thấp hơn neo: đuôi đã bị cắt, hoặc database được khôi phục về thời điểm cũ hơn neo. |
| `row_missing` | Dòng không còn và retention không giải thích được. |
| `retired` | Dòng không còn, nằm ở phía cũ mà retention xoá, và dữ liệu còn lại đã cũ hơn thời hạn lưu trữ. Neo này không chứng minh được gì nữa: thay bằng neo mới hơn. |

### Retention

`partitions` xoá cả tháng cũ nhất, nên phần đầu chuỗi biến mất là bình thường. Vì `seq` theo thứ tự nối chuỗi còn `occurred_at` được đóng dấu sớm hơn, quanh nửa đêm (UTC) đầu tháng một sự kiện của tháng cũ có thể nằm giữa hai sự kiện của tháng mới; xoá tháng cũ để lại một lỗ. Lệnh chấp nhận lỗ đó (`retention_gaps`) khi nó ở đúng đầu tháng cũ nhất còn lại và cả hai sự kiện hai bên được đóng dấu trong giờ đầu tiên của tháng. Nếu sau lỗ không có sự kiện nào trong giờ đầu đó, lệnh báo `prev_hash_mismatch` dù có thể là do retention: đối chiếu `occurred_at` của dòng được báo và dòng trước nó.

## Lập lịch

Với Helm:

```yaml
config:
  audit:
    tamper_evidence: hash_chain
auditVerify:
  enabled: true
  schedule: "47 3 * * *"   # lệch giờ partitions.schedule
  args: ["audit-verify", "--json"]   # thêm "--anchor", "<seq>:<hash>"
metrics:
  prometheusRule:
    enabled: true
```

CronJob chạy bằng Secret và ConfigMap của app (không có quyền DDL) và không chạy lại khi thất bại. Cảnh báo `WebkitAuditVerifyFailed` đọc metric `kube_job_failed` của **kube-state-metrics**: cluster không có nó thì không có cảnh báo, phải tự theo dõi Job. Cảnh báo cũng không báo khi CronJob bị treo (`suspend`) hay không còn chạy. Ngoài Helm, chạy lệnh bằng cron hay scheduler của bạn và báo động khi mã thoát khác 0.

## Khi kiểm thất bại

Mã thoát 1: đọc thông báo lỗi, sửa nguyên nhân rồi chạy lại. Chuỗi chưa được kiểm, chưa kết luận được gì.

Mã thoát 3:

1. Giữ nguyên bằng chứng: lưu đầu ra, sao lưu hoặc snapshot database, giữ log database. Không sửa bảng audit, không đổi khoá. Nếu chỗ sai nằm gần phần cũ nhất, tạm dừng CronJob `partitions` để retention không xoá mất.
2. Loại nguyên nhân vận hành: khoá không đúng hoặc thiếu trong `WEBKIT_KEYS_AUDIT_HMAC_PREVIOUS` (thường là `event_hash_mismatch` và `pii_digest_mismatch` hàng loạt); database vừa được khôi phục (`head_behind`); database là bản sao đã chạy `anonymize-copy` (`pii_digest_mismatch`, chuỗi của bản sao không kiểm được).
3. Nếu không giải thích được, coi là [sự cố bảo mật](../runbook.md#5-sự-cố-bảo-mật): ai có quyền ghi database (superuser, chủ bảng) và có đọc được khoá không.

| `reason` | Nghĩa |
|---|---|
| `event_hash_mismatch` | Nội dung sự kiện khác với lúc ký (hoặc sai khoá). |
| `pii_digest_mismatch` | IP, user agent, tên hoặc email bị đổi mà không phải do ẩn danh hoá. |
| `prev_hash_mismatch` | Có sự kiện bị xoá hoặc chèn ngay trước dòng này. |
| `chain_head_mismatch` | Đầu chuỗi không khớp dòng cuối: đuôi bị xoá hoặc thêm. Cũng xảy ra khi mọi sự kiện trong chuỗi đã hết hạn lưu trữ (chuỗi tắt lâu hơn thời hạn đó). |
| `anchor_mismatch`, `anchor_head_behind`, `anchor_row_missing` | Xem bảng trạng thái neo. |

## Kiểm chuỗi không chứng minh được gì

- Sự kiện ghi lúc chuỗi tắt. Ai có quyền `INSERT` (kể cả login của app) cũng thêm được dòng không có `event_hash`: chúng hiện trong truy vấn audit nhưng không được kiểm.
- `id` của sự kiện: HMAC không phủ cột này.
- Xoá các sự kiện **cũ nhất**: chuỗi còn lại vẫn hợp lệ. Neo trong phần bị xoá báo `row_missing`, trừ khi dữ liệu còn lại đã cũ hơn thời hạn lưu trữ: khi đó là `retired` (mã thoát 1), không phân biệt được với retention.
- Các sự kiện nằm giữa hai sự kiện đóng dấu trong giờ đầu của tháng cũ nhất còn lại ([retention](#retention)).
- Người có khoá, khi không có neo ngoài: viết lại lịch sử, hoặc xoá hết sự kiện và đặt lại đầu chuỗi (kết quả `empty`, mã thoát 0).

## Xoay khoá

Đặt khoá mới vào `WEBKIT_KEYS_AUDIT_HMAC` và khoá cũ vào `WEBKIT_KEYS_AUDIT_HMAC_PREVIOUS` (nhiều khoá phân cách bằng dấu phẩy; chỉ đặt qua env). Giữ mỗi khoá cũ chừng nào còn giữ sự kiện ký bằng nó, và bảo vệ như khoá hiện tại: app vẫn chấp nhận hash tính bằng khoá cũ. Thiếu khoá cũ thì các sự kiện đó không qua được kiểm chuỗi.

Với Helm, chart không map sẵn biến này. Thêm khoá vào Secret, rồi khai qua `extraEnv`:

```yaml
extraEnv:
  - name: WEBKIT_KEYS_AUDIT_HMAC_PREVIOUS
    valueFrom:
      secretKeyRef:
        name: webkit-secrets  # secrets.existingSecret
        key: WEBKIT_KEYS_AUDIT_HMAC_PREVIOUS
```

Cách khác là thêm tên biến vào `secrets.appKeys` (Helm thay cả danh sách, nên giữ lại các tên mặc định).

Khi có plugin ghi audit, pod chưa biết khoá mới sẽ cách ly entry plugin do pod đã đổi khoá xếp hàng. Để tránh, xoay qua hai lần rollout: lần đầu thêm khoá mới vào `WEBKIT_KEYS_AUDIT_HMAC_PREVIOUS` và giữ nguyên khoá hiện tại; lần sau đổi chỗ hai khoá.

## Cảnh báo lúc khởi động

Khi `app.deploy_env=production` và `audit.tamper_evidence` chưa được đặt ở cả `webkit.yaml` lẫn env, app ghi một dòng `WARN` bắt đầu bằng `config audit.tamper_evidence:`. Cảnh báo này không chặn khởi động, kể cả khi `config.strict=true`.

Dòng này, và việc từ chối giá trị rỗng, xảy ra khi app khởi tạo đầy đủ: `serve` (pod app) và các lệnh `create-admin`, `reset-mfa`, `maintenance`, `rotate-keys`, `routes`, `audit-verify`. Lệnh `migrate` và `partitions` (Job và CronJob của Helm) không kiểm khoá này.

| Giá trị | Chuỗi | Cảnh báo ở production |
|---|---|---|
| không đặt | tắt | có |
| `none` | tắt | không: bạn đã chọn tắt |
| `hash_chain` | bật | không |
| đặt nhưng rỗng | app từ chối khởi động | |

Với Helm, `config.audit.tamper_evidence: ""` (mặc định của chart) là "chưa đặt": khoá không được ghi vào `webkit.yaml`, và ghi chú sau `helm install` hoặc `helm upgrade` nói chuỗi chưa bật. Values cũ có `none` (chép từ mặc định trước đây, hoặc giữ lại bởi `helm upgrade --reuse-values`) được tính là đã chọn, nên không có cảnh báo: kiểm `helm get values <release> --all` nếu bạn chưa từng chủ động chọn.
