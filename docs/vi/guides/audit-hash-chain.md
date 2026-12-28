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
webkit audit-verify [--json] [--anchor <seq>:<hash>]... [--legacy-before <seq>]
```

Chạy với cùng cấu hình và env như pod app (`WEBKIT_DB_URL`, `WEBKIT_KEYS_AUDIT_HMAC`, `WEBKIT_KEYS_AUDIT_HMAC_PREVIOUS`...), ví dụ `kubectl exec deploy/<release> -- /webkit audit-verify`. Lệnh chỉ đọc: không migrate, không chạy worker, không ghi gì. Log ra stderr, kết quả ra stdout.

| Cờ | Ý nghĩa |
|---|---|
| `--json` | In đúng một object JSON. |
| `--anchor <seq>:<hash>` | Đầu chuỗi giữ [ngoài database](#neo-ngoài-database). Lặp lại được. |
| `--legacy-before <seq>` | Bạn xác nhận, từ nguồn ngoài database, rằng sự kiện có số thứ tự nhỏ hơn được phép mang [hash cũ không khoá](#sự-kiện-hash-không-có-khoá). |

### Kết quả

Lệnh chỉ thành công với `valid`. Mọi kết quả khác đều là kiểm thất bại.

| `result` | Mã thoát | Ý nghĩa | Việc cần làm |
|---|---|---|---|
| `valid` | 0 | Mọi sự kiện trong chuỗi đều khớp. | Lưu `next_anchor`. |
| `invalid` | 3 | **Có dấu hiệu bị sửa** (hoặc sai khoá). Chỉ dùng cho trường hợp này. | [Khi kiểm thất bại](#khi-kiểm-thất-bại). |
| `empty` | 1 | Không có sự kiện nào trong chuỗi, nên chưa kiểm được gì. | Chỉ bình thường ngay sau khi bật chuỗi. Nếu chuỗi đã bật và có lưu lượng, coi là sự cố bảo mật: sự kiện và đầu chuỗi có thể đã bị xoá sạch. |
| `prefix_missing` | 1 | Sự kiện cũ nhất đã mất (`first_seq` lớn hơn 1) và sự kiện cũ nhất còn lại (`oldest_occurred_at`) còn quá mới để retention giải thích được. | Xem hai nguyên nhân hợp lệ ở [retention](#retention). Nếu không phải, coi là bị sửa. |
| `unexplained_gap` | 1 | Có lỗ ở đầu tháng cũ nhất mà retention có thể đã để lại, cũng có thể không (`unexplained_gaps`). | So `occurred_at` của sự kiện hai bên, tìm lệnh xoá trong log database. |
| `legacy_unconfirmed` | 1 | Có sự kiện được chấp nhận bằng hash không khoá mà bạn chưa truyền `--legacy-before`. | [Xác nhận epoch](#sự-kiện-hash-không-có-khoá). |
| `anchor_retired` | 1 | Sự kiện được neo đã bị retention xoá, nên neo đó chưa được kiểm. Phần còn lại của chuỗi hợp lệ. | Thay bằng neo mới hơn (`next_anchor`). |
| `error` | 1 | Chưa kiểm được: sai cấu hình, không nối được database, chưa migrate, thiếu khoá HMAC. | Đọc `error`, sửa nguyên nhân, chạy lại. |

Sai tham số cũng thoát 1. Khi có nhiều lý do, `not_proven` liệt kê tất cả và `result` là lý do đầu tiên (`invalid` đứng trên mọi lý do).

Đầu ra cho người đọc có cùng thông tin. `--json` in: `result`, `not_proven`, `hint` (có khi nguyên nhân có thể là sai khoá), `tamper_evidence`, `checked`, `accepted_anonymized`, `accepted_anonymized_unchained`, `pii_removed_by_retention`, `retention_gaps`, `gaps[]` và `unexplained_gaps[]` (`prev_seq`, `next_seq`, `missing`), `retention_months`, `retention_source`, `first_seq`, `oldest_occurred_at`, `hmac_from_seq`, `legacy_unkeyed`, `legacy_before`, `unchained_after_start`, `unchained_newest`, `head_seq`, `head_hash`, `next_anchor` (chỉ với `valid` và `anchor_retired`), `anchors[]` (`seq`, `status`), `mismatch_count`, `mismatches[]` (`seq`, `event_id`, `reason`; 20 dòng đầu, đếm đủ tất cả), `error`.

Hai số đếm chỉ để biết, không làm kiểm thất bại:

- `unchained_after_start`: sự kiện không có `event_hash` xảy ra sau khi chuỗi bắt đầu, kèm thời điểm mới nhất ở `unchained_newest`. Chúng **không được kiểm**. Chúng đến từ lúc chuỗi tắt, nhưng ai có quyền `INSERT` (kể cả login của app) cũng thêm được dòng như vậy. Nếu chuỗi chưa từng tắt, hãy điều tra.
- `accepted_anonymized_unchained`: dòng được chấp nhận là đã ẩn danh mà sự kiện `privacy.anonymize` duy nhất không nằm trong chuỗi (chuỗi tắt lúc ẩn danh, hoặc ai đó chèn sự kiện vào).

Sự kiện đã ghi từ trước khi tắt chuỗi vẫn được kiểm khi `tamper_evidence: none`.

### Thời gian và tài nguyên

Lệnh đọc toàn bộ chuỗi bằng một truy vấn trong một snapshot (`REPEATABLE READ`), nên app vẫn ghi trong lúc kiểm mà không gây báo sai. Thời gian chạy tăng tuyến tính theo số sự kiện, bộ nhớ của lệnh không tăng theo. Đo trên máy 4 vCPU, PostgreSQL 16 cùng máy, cấu hình mặc định, 12 partition tháng, sự kiện nhỏ:

| Số sự kiện | Thời gian | Bộ nhớ đỉnh của lệnh |
|---|---|---|
| 200.000 | 2,1 giây | 38 MB |
| 1.000.000 | 10,5 giây | 40 MB |

PostgreSQL sắp xếp kết quả bằng file tạm, khoảng 0,85 GB cho 1.000.000 sự kiện trong lần đo đó. Chừa đủ đĩa, và `temp_file_limit` (nếu đặt) phải cho phép.

Phiên của lệnh tắt `statement_timeout` và `idle_in_transaction_session_timeout`; `transaction_timeout` đặt ở server (PostgreSQL 17) vẫn cắt được, khi đó lệnh thoát 1. Trong lúc kiểm, DDL trên `core.audit_events` (lệnh `partitions`) phải chờ và có thể thất bại, còn thao tác ghi audit có thể bị giữ vài giây sau DDL đang chờ: đừng chạy trùng giờ với `partitions`.

### Neo ngoài database

Ai ghi được vào bảng (chủ bảng, superuser) đều xoá được các sự kiện mới nhất rồi đặt đầu chuỗi lùi về một sự kiện cũ hơn. **Việc này không cần khoá**, và phần chuỗi còn lại vẫn hợp lệ. Người có thêm khoá thì viết được một lịch sử khác. Cách phát hiện cả hai là giữ một **neo** ở nơi họ không sửa được:

1. Sau mỗi lần kiểm thành công, lấy `next_anchor` (dạng `<seq>:<hash>`). Với chuỗi chưa được chứng minh, lệnh không in neo và ghi đầu chuỗi là `head (not an anchor)`.
2. Lưu vào SIEM hoặc kho object lock, ngoài quyền của người quản trị database. Log của [CronJob](#lập-lịch) chỉ là neo khi log được chuyển đi đủ sớm tới nơi như vậy.
3. Lần kiểm sau truyền `--anchor <seq>:<hash>` (lặp lại được). Lệnh kiểm dòng `seq` đó vẫn có đúng hash và đầu chuỗi không lùi xuống dưới nó.

Neo chỉ bảo vệ phần chuỗi tới vị trí của nó: sự kiện ghi sau neo mới nhất vẫn cắt hoặc viết lại được. Kiểm và lưu neo càng dày thì khoảng này càng nhỏ. `--anchor` cố định trong lịch chạy sẽ hết tác dụng khi retention xoá sự kiện của nó: lệnh báo `anchor_retired`, và bạn phải thay neo mới hơn.

| Trạng thái neo | Ý nghĩa |
|---|---|
| `ok` | Khớp. |
| `mismatch` | Dòng đó nay có hash khác: lịch sử đã bị viết lại. |
| `head_behind` | Đầu chuỗi thấp hơn neo: đuôi đã bị cắt, hoặc database được khôi phục về thời điểm cũ hơn neo. |
| `row_missing` | Dòng không còn và retention không giải thích được. |
| `retired` | Dòng không còn, nằm ở phía mà retention xoá, và dữ liệu còn lại đã cũ hơn thời hạn lưu trữ. Neo này không chứng minh được gì nữa. |
| `unexplained_gap` | Dòng nằm trong một lỗ không giải thích được. |

### Sự kiện hash không có khoá

Sự kiện vào chuỗi trước khi nâng cấp lên hash có khoá (migration `202612111300`) mang SHA-256 thường. `core.audit_hash_epoch.hmac_from_seq`, do migration đó đặt bằng đầu chuỗi cộng một, cho biết từ `seq` nào bắt buộc hash có khoá. Bản cài dùng hash có khoá ngay từ đầu có giá trị `1` và không có sự kiện loại này.

Login của app chỉ đọc được dòng đó, nhưng chủ bảng nâng được nó lên rồi dựng lại lịch sử bằng hash không khoá, không cần khoá. Vì vậy lệnh báo epoch (`hmac_from_seq`) và số dòng được chấp nhận theo cách đó (`legacy_unkeyed`); khi số này lớn hơn 0, kết quả là `legacy_unconfirmed` cho tới khi bạn truyền `--legacy-before <seq>`:

- Lấy con số từ nguồn mà người quản trị database không sửa được: log hoặc bản sao lưu lúc nâng cấp, hoặc `hmac_from_seq` của một lần kiểm trước mà bạn đã lưu ra ngoài. Đọc nó từ database đang chạy rồi truyền lại thì không xác nhận được gì.
- Số này phải bằng hoặc lớn hơn epoch. Epoch lớn hơn nó là sai lệch `epoch_above_confirmed` (mã thoát 3).

Kể cả khi đã xác nhận, các sự kiện đó vẫn yếu hơn: hash không khoá không phủ `module`, scope, `reason`, session, `batch_id`, `request_id`, và nếu sau chúng không có sự kiện hash có khoá nào thì viết lại được toàn bộ.

### Retention

`partitions` xoá cả tháng cũ nhất, nên phần đầu chuỗi biến mất là bình thường. Lệnh kiểm dùng giá trị **lớn hơn** giữa `audit.retention_months` trong cấu hình của nó và cài đặt `core.audit.retention_months`, rồi in giá trị và nguồn (`retention_source`): login của app ghi được cài đặt, và một giá trị ngắn sẽ biến việc xoá dữ liệu thành retention. **Giữ giá trị cấu hình bằng cài đặt.** Nếu chỉ hạ retention trong cài đặt, `partitions` làm theo cài đặt, còn lệnh kiểm báo `prefix_missing`, hoặc `invalid` với neo hay lỗ, vì cấu hình không giải thích được phần đã xoá.

Lệnh báo `prefix_missing` khi phần đầu đã mất mà tháng cũ nhất còn lại bắt đầu sau mốc cắt retention. Hai nguyên nhân hợp lệ:

- Thời hạn lưu trữ được **tăng** sau một lần xoá trước đó. Kết quả giữ nguyên cho tới khi dữ liệu cũ nhất còn lại cũ hơn thời hạn mới; không có cờ để xác nhận bỏ qua. Neo trên sự kiện đã bị xoá trước đó sẽ báo `row_missing` (`invalid`) cho tới khi bạn thay nó.
- Không có sự kiện nào trong chuỗi thuộc tháng của mốc cắt (chuỗi tắt, hoặc hệ thống không hoạt động). Kết quả tự hết khi mốc cắt tới tháng cũ nhất còn lại.

**Thiếu PII.** `partitions` xoá các dòng `audit_pii` của một tháng trước khi detach partition. Trong lúc nó chạy, hoặc sau khi nó bị ngắt giữa chừng, dòng của một tháng đã qua hẳn mốc cắt có thể không còn PII: chúng được đếm ở `pii_removed_by_retention`, hash và liên kết vẫn được kiểm. Thiếu dòng `audit_pii` ở chỗ khác là sai lệch `pii_missing`.

**Lỗ.** `seq` theo thứ tự nối chuỗi còn `occurred_at` được đóng dấu sớm hơn, nên quanh nửa đêm (UTC) đầu tháng một sự kiện của tháng cũ có thể nằm giữa hai sự kiện của tháng mới; xoá tháng cũ để lại một lỗ. Lệnh chấp nhận lỗ đó khi nó nằm trong tháng cũ nhất còn lại, tháng đó đã hết thời hạn lưu trữ, và sự kiện hai bên đều được đóng dấu trong giờ đầu tiên của tháng; mọi lỗ được chấp nhận đều liệt kê ở `gaps[]`. Khi chỉ một bên nằm trong giờ đó và cả hai thuộc tháng đó, kết quả là `unexplained_gap`. Lỗ nào khác là `prev_hash_mismatch`, kể cả lỗ ở tháng chưa hết thời hạn lưu trữ: vì vậy sau khi tăng retention, một lỗ do retention để lại trước đó sẽ bị báo sai; đối chiếu `occurred_at` của dòng được báo và dòng trước nó.

**Partition mặc định.** Sự kiện mà tháng của nó chưa có partition lúc ghi nằm ở `core.audit_events_default`. `partitions` không bao giờ xoá chúng, cũng không xoá PII của chúng. Một sự kiện cũ ở đó mãi là sự kiện cũ nhất, và khi các tháng sau bị xoá thì lỗ phía sau nó không nằm ở đầu chuỗi: lệnh báo `prev_hash_mismatch`. Luôn tạo trước partition (cảnh báo `WebkitAuditPartitionMissing`).

## Lập lịch

Với Helm:

```yaml
config:
  audit:
    tamper_evidence: hash_chain
auditVerify:
  enabled: true
  schedule: "47 3 * * *"   # lệch giờ partitions.schedule
  args: ["audit-verify", "--json"]   # thêm "--anchor", "<seq>:<hash>" hoặc "--legacy-before", "<seq>"
  staleAfterSeconds: 176400   # lớn hơn hai chu kỳ của schedule
metrics:
  prometheusRule:
    enabled: true
```

CronJob chạy bằng Secret và ConfigMap của app (không có quyền DDL). Mã thoát 3 làm Job thất bại ngay (`podFailurePolicy`); lỗi khác được chạy lại hai lần, để một lỗi thoáng qua không làm Job thất bại. `activeDeadlineSeconds` tính chung cho mọi lần thử.

Cảnh báo đọc metric của **kube-state-metrics**: cluster không có nó thì không có cảnh báo, phải tự theo dõi Job.

| Cảnh báo | Mức | Khi nào |
|---|---|---|
| `WebkitAuditChainInvalid` | critical | Job thất bại với mã thoát 3. Phân biệt nhờ nhãn `reason` của `kube_job_status_failed`: kube-state-metrics không đặt reason (hoặc `PodFailurePolicy`) cho trường hợp này. |
| `WebkitAuditVerifyFailed` | warning | Job thất bại vì lý do khác (`BackoffLimitExceeded`, `DeadlineExceeded`): chưa kiểm được hoặc chưa chứng minh được. |
| `WebkitAuditVerifyStale` | warning | Không lần chạy nào thành công trong `staleAfterSeconds` (`kube_cronjob_status_last_successful_time`): kiểm cứ thất bại, bị treo hoặc không chạy. |

Nếu Prometheus của bạn bỏ `kube_job_status_failed`, chuỗi sai chỉ phát `WebkitAuditVerifyFailed`: đọc log của Job. Hai cảnh báo đầu còn cho tới khi Job thất bại bị xoá (`kubectl delete job <tên>`) hoặc bị CronJob dọn khi có thêm Job thất bại (giữ 3); lần chạy thành công sau đó không tắt chúng. `WebkitAuditVerifyStale` tắt ở lần chạy thành công kế tiếp. Ngoài Helm, chạy lệnh bằng cron hay scheduler của bạn và báo động khi mã thoát khác 0.

## Khi kiểm thất bại

Mã thoát 1: chuỗi chưa được kiểm hoặc chưa được chứng minh. Làm theo bảng [kết quả](#kết-quả).

Mã thoát 3:

1. Giữ nguyên bằng chứng: lưu đầu ra, sao lưu hoặc snapshot database, giữ log database. Không sửa bảng audit, không đổi khoá. Nếu chỗ sai nằm gần phần cũ nhất, tạm dừng CronJob `partitions` để retention không xoá mất.
2. Loại nguyên nhân vận hành: khoá không đúng hoặc thiếu trong `WEBKIT_KEYS_AUDIT_HMAC_PREVIOUS` (thường là `event_hash_mismatch` và `pii_digest_mismatch` hàng loạt); database vừa được khôi phục (`head_behind`); database là bản sao đã chạy `anonymize-copy` (`pii_digest_mismatch`, chuỗi của bản sao không kiểm được); `--legacy-before` sai; retention được hạ trong cài đặt mà chưa hạ trong cấu hình.
3. Nếu không giải thích được, coi là [sự cố bảo mật](../runbook.md#5-sự-cố-bảo-mật): ai có quyền ghi database (superuser, chủ bảng) và có đọc được khoá không.

| `reason` | Nghĩa |
|---|---|
| `event_hash_mismatch` | Nội dung sự kiện khác với lúc ký (hoặc sai khoá). |
| `pii_digest_mismatch` | IP, user agent, tên hoặc email bị đổi mà không phải do ẩn danh hoá. Ẩn danh hoá để trống user agent, tên, email, cắt IP còn /24 (IPv4) hoặc /48 (IPv6) và ghi `privacy.anonymize`; mọi kiểu sửa khác đều bị báo. |
| `pii_missing` | Dòng `audit_pii` của sự kiện đã mất. |
| `prev_hash_mismatch` | Có sự kiện bị xoá hoặc chèn ngay trước dòng này. |
| `seq_invalid` | Sự kiện trong chuỗi có số thứ tự nhỏ hơn 1: không phải do app ghi. |
| `chain_head_mismatch` | Đầu chuỗi không khớp dòng cuối: đuôi bị xoá hoặc thêm. Cũng xảy ra khi mọi sự kiện trong chuỗi đã hết hạn lưu trữ (chuỗi tắt lâu hơn thời hạn đó). |
| `epoch_above_confirmed` | `hmac_from_seq` lớn hơn `--legacy-before` của bạn. |
| `anchor_mismatch`, `anchor_head_behind`, `anchor_row_missing` | Xem bảng trạng thái neo. |

## Kiểm chuỗi không chứng minh được gì

- Sự kiện không có `event_hash`: ghi lúc chuỗi tắt, hoặc do ai đó có quyền `INSERT` (kể cả login của app) chèn vào. Chúng hiện trong truy vấn audit nhưng chỉ được đếm.
- `id` của sự kiện: HMAC không phủ cột này.
- Xoá các sự kiện **mới nhất** kèm đặt lại đầu chuỗi, khi không có [neo](#neo-ngoài-database) mới hơn chúng. Việc này không cần khoá. Xoá sạch mọi sự kiện thì kết quả là `empty` (mã thoát 1).
- Xoá các sự kiện **cũ nhất** khi phần còn lại đã cũ hơn thời hạn lưu trữ: không phân biệt được với retention.
- Các sự kiện nằm giữa hai sự kiện đóng dấu trong giờ đầu của tháng cũ nhất còn lại, và PII của sự kiện ở tháng đã hết hạn lưu trữ.
- PII bị cắt về dạng ẩn danh của người dùng đã có sự kiện `privacy.anonymize` (cần quyền `UPDATE` trên `audit_pii`: role privacy hoặc chủ bảng).
- [Sự kiện hash không có khoá](#sự-kiện-hash-không-có-khoá).
- Người có khoá, khi không có neo ngoài: viết lại lịch sử.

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
