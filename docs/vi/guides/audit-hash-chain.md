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
                    [--first-seq <seq>] [--accept-gap <prev>:<next>]... [--accept-unchained <n>]
```

Chạy với cùng cấu hình và env như pod app (`WEBKIT_DB_URL`, `WEBKIT_KEYS_AUDIT_HMAC`, `WEBKIT_KEYS_AUDIT_HMAC_PREVIOUS`...), ví dụ `kubectl exec deploy/<release> -- /webkit audit-verify`. Lệnh chỉ đọc: không migrate, không chạy worker, không ghi gì. Log ra stderr, kết quả ra stdout.

| Cờ | Ý nghĩa |
|---|---|
| `--json` | In đúng một object JSON. |
| `--anchor <seq>:<hash>` | Đầu chuỗi giữ [ngoài database](#neo-ngoài-database). Lặp lại được. |
| `--legacy-before <seq>` | Bạn xác nhận, từ nguồn ngoài database, rằng sự kiện có số thứ tự nhỏ hơn được phép mang [hash cũ không khoá](#sự-kiện-hash-không-có-khoá). |
| `--first-seq <seq>` | Bạn xác nhận, từ nguồn ngoài database, rằng các sự kiện trước số thứ tự này mất vì lý do hợp lệ: xem [thiếu phần đầu](#thiếu-phần-đầu). |
| `--accept-gap <prev>:<next>` | Bạn đã điều tra lỗ giữa hai sự kiện `prev` và `next`: xem [chấp nhận một lỗ](#chấp-nhận-một-lỗ). Lặp lại được. |
| `--accept-unchained <n>` | Bạn xác nhận, từ nguồn ngoài database, rằng các sự kiện không có `event_hash` được ghi lúc chuỗi tắt: chấp nhận tối đa `n` sự kiện như vậy. Xem [sự kiện ngoài chuỗi](#sự-kiện-ngoài-chuỗi). |

### Kết quả

Lệnh chỉ thành công với `valid`. Mọi kết quả khác đều là kiểm thất bại.

| `result` | Mã thoát | Ý nghĩa | Việc cần làm |
|---|---|---|---|
| `valid` | 0 | Mọi sự kiện trong chuỗi đều khớp. Những gì cờ của bạn đã chấp nhận vẫn được liệt kê (`prefix_accepted`, `accepted_gaps`, `legacy_unkeyed`). | Lưu `next_anchor`. |
| `invalid` | 3 | **Có dấu hiệu bị sửa** (hoặc sai khoá). Chỉ dùng cho trường hợp này. | [Khi kiểm thất bại](#khi-kiểm-thất-bại). |
| `empty` | 1 | Không có sự kiện nào trong chuỗi, nên chưa kiểm được gì. | Chỉ bình thường ngay sau khi bật chuỗi. Nếu chuỗi đã bật và có lưu lượng, coi là sự cố bảo mật: sự kiện và đầu chuỗi có thể đã bị xoá sạch. Kết quả là `empty` chỉ [cho tới khi app ghi sự kiện kế tiếp](#neo-ngoài-database). |
| `prefix_missing` | 1 | Sự kiện cũ nhất đã mất (`first_seq` lớn hơn 1) và sự kiện cũ nhất còn lại (`oldest_occurred_at`) còn quá mới để retention giải thích được. | Xem các nguyên nhân hợp lệ ở [thiếu phần đầu](#thiếu-phần-đầu). Nếu không phải, coi là bị sửa. |
| `unexplained_gap` | 1 | Có lỗ trong tháng cũ nhất mà retention có thể đã để lại, cũng có thể không (`unexplained_gaps`). | So `occurred_at` của sự kiện hai bên, tìm lệnh xoá trong log database, rồi [chấp nhận lỗ](#chấp-nhận-một-lỗ). |
| `legacy_unconfirmed` | 1 | Có sự kiện được chấp nhận bằng hash không khoá mà bạn chưa truyền `--legacy-before`. | [Xác nhận epoch](#sự-kiện-hash-không-có-khoá). |
| `unchained_unconfirmed` | 1 | Số sự kiện không có `event_hash` (`unchained_total`) nhiều hơn mức `--accept-unchained` cho phép. | Xem [sự kiện ngoài chuỗi](#sự-kiện-ngoài-chuỗi). Nếu chuỗi chưa từng tắt, coi là dấu hiệu bị sửa. |
| `anchor_retired` | 1 | Sự kiện được neo đã bị retention xoá, nên neo đó chưa được kiểm. Phần còn lại của chuỗi hợp lệ. | Thay bằng neo mới hơn (`next_anchor`). |
| `error` | 1 | Chưa kiểm được: sai cấu hình, không nối được database, chưa migrate, thiếu khoá HMAC. | Đọc `error`, sửa nguyên nhân, chạy lại. |

Sai tham số cũng thoát 1. Khi có nhiều lý do, `not_proven` liệt kê tất cả và `result` là lý do đầu tiên (`invalid` đứng trên mọi lý do).

Đầu ra cho người đọc có cùng thông tin. `--json` in: `result`, `not_proven`, `hint` (có khi nguyên nhân có thể là sai khoá), `tamper_evidence`, `checked`, `accepted_anonymized`, `accepted_anonymized_unchained`, `pii_removed_by_retention`, `retention_gaps`, `gaps[]` và `unexplained_gaps[]` (`prev_seq`, `next_seq`, `missing`), `accepted_gaps[]` (cùng các trường), `prefix_accepted`, `first_seq_confirmed`, `retention_months`, `retention_source`, `first_seq`, `oldest_occurred_at`, `hmac_from_seq`, `legacy_unkeyed`, `legacy_before`, `unchained_total`, `unchained_accepted`, `unchained_after_start`, `unchained_newest`, `head_seq`, `head_hash`, `next_anchor` (chỉ với `valid` và `anchor_retired`), `anchors[]` (`seq`, `status`), `mismatch_count`, `mismatches[]` (`seq`, `event_id`, `reason`, và `prev_seq` khi liên kết đứt hoặc số thứ tự nhảy cóc; 20 dòng đầu, đếm đủ tất cả), `error`.

Hai số đếm chỉ để biết, tự chúng không làm kiểm thất bại:

- `unchained_after_start`: phần của `unchained_total` có thời điểm sau khi chuỗi bắt đầu, kèm thời điểm mới nhất ở `unchained_newest`. Thời điểm do người chèn dòng tự ghi, nên không chứng minh được gì.
- `accepted_anonymized_unchained`: dòng được chấp nhận là đã ẩn danh mà sự kiện `privacy.anonymize` duy nhất không nằm trong chuỗi (chuỗi tắt lúc ẩn danh, hoặc ai đó chèn sự kiện vào). Sự kiện đó cũng được tính vào `unchained_total`.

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

**Không có neo thì việc xoá sạch hay cắt đuôi không bị phát hiện.** Xoá mọi sự kiện và đặt lại đầu chuỗi chỉ cho kết quả `empty` cho tới khi app ghi sự kiện kế tiếp; sau đó kết quả là `valid` với `first_seq` bằng 1. Xoá các sự kiện mới nhất rồi đặt đầu chuỗi lùi lại cũng cho `valid`. Chỉ `--anchor` phát hiện được hai việc này. Dấu hiệu chuỗi đã bị xoá sạch là `oldest_occurred_at` mới gần đây đi cùng `first_seq` bằng 1 trên một hệ thống đã chạy lâu hơn thế. CronJob không truyền neo nào nếu bạn không thêm vào `auditVerify.args`.

### Sự kiện hash không có khoá

Sự kiện vào chuỗi trước khi nâng cấp lên hash có khoá (migration `202612111300`) mang SHA-256 thường. `core.audit_hash_epoch.hmac_from_seq`, do migration đó đặt bằng đầu chuỗi cộng một, cho biết từ `seq` nào bắt buộc hash có khoá. Bản cài dùng hash có khoá ngay từ đầu có giá trị `1` và không có sự kiện loại này.

Login của app chỉ đọc được dòng đó, nhưng chủ bảng nâng được nó lên rồi dựng lại lịch sử bằng hash không khoá, không cần khoá. Vì vậy lệnh báo epoch (`hmac_from_seq`) và số dòng được chấp nhận theo cách đó (`legacy_unkeyed`); khi số này lớn hơn 0, kết quả là `legacy_unconfirmed` cho tới khi bạn truyền `--legacy-before <seq>`:

- Lấy con số từ nguồn mà người quản trị database không sửa được: log hoặc bản sao lưu lúc nâng cấp, hoặc `hmac_from_seq` của một lần kiểm trước mà bạn đã lưu ra ngoài. Đọc nó từ database đang chạy rồi truyền lại thì không xác nhận được gì.
- Số này phải bằng hoặc lớn hơn epoch. Epoch lớn hơn nó là sai lệch `epoch_above_confirmed` (mã thoát 3).

Kể cả khi đã xác nhận, các sự kiện đó vẫn yếu hơn: hash không khoá không phủ `module`, scope, `reason`, session, `batch_id`, `request_id`, và nếu sau chúng không có sự kiện hash có khoá nào thì viết lại được toàn bộ.

### Sự kiện ngoài chuỗi

Sự kiện không có `event_hash` hoàn toàn không được kiểm: app chỉ ghi loại này khi chuỗi tắt, nhưng ai có quyền `INSERT` (kể cả login của app) cũng chèn được, với thời điểm tuỳ ý. Nó vẫn hiện trong truy vấn audit. Vì vậy lệnh đếm mọi sự kiện như vậy (`unchained_total`), bất kể thời điểm, và kết quả là `unchained_unconfirmed` khi số này lớn hơn `--accept-unchained` (mặc định 0).

- **Bật chuỗi** trên hệ thống đã có sự kiện cũ: các sự kiện đó không có hash. Kiểm rằng `unchained_total` khớp với số sự kiện ghi trước lúc bật (ví dụ số đếm trên bản sao database của ngày hôm trước), rồi truyền `--accept-unchained <unchained_total>`.
- **Một giai đoạn tắt chuỗi**: tương tự, với các sự kiện của giai đoạn đó. Lấy mốc thời gian từ lần đổi `tamper_evidence` (values, log triển khai), không lấy từ chính các sự kiện.
- Retention xoá sự kiện cũ nên số này chỉ giảm: không cần hạ cờ xuống. Số tăng lên nghĩa là có sự kiện mới nằm ngoài chuỗi: nếu chuỗi không tắt, coi là dấu hiệu bị sửa.

Cờ chỉ chặn số lượng: ai xoá một sự kiện ngoài chuỗi rồi chèn sự kiện khác thế chỗ thì không bị phát hiện.

### Retention

`partitions` xoá cả tháng cũ nhất, nên phần đầu chuỗi biến mất là bình thường. Lệnh kiểm dùng giá trị **lớn hơn** giữa `audit.retention_months` trong cấu hình của nó và cài đặt `core.audit.retention_months`, rồi in giá trị và nguồn (`retention_source`): login của app ghi được cài đặt, và một giá trị ngắn sẽ biến việc xoá dữ liệu thành retention. **Giữ giá trị cấu hình bằng cài đặt.** Nếu chỉ hạ retention trong cài đặt, `partitions` làm theo cài đặt, còn lệnh kiểm báo `prefix_missing`, hoặc `invalid` với neo hay lỗ, vì cấu hình không giải thích được phần đã xoá.

#### Thiếu phần đầu

Lệnh báo `prefix_missing` khi phần đầu đã mất mà tháng cũ nhất còn lại bắt đầu sau mốc cắt retention. Nguyên nhân hợp lệ:

- Thời hạn lưu trữ được **tăng** sau một lần xoá trước đó.
- Không có sự kiện nào trong chuỗi thuộc tháng của mốc cắt (chuỗi tắt, hoặc hệ thống không hoạt động).

Xác minh từ nguồn ngoài database rằng đúng là một trong hai (lần đổi cài đặt hoặc values, log của lần chạy `partitions`, kết quả kiểm trước đó bạn đã lưu), rồi truyền `--first-seq <seq>` bằng `first_seq` trong báo cáo. Lệnh chấp nhận phần đầu bị thiếu chừng nào sự kiện đầu tiên còn lại có số **không lớn hơn** `<seq>`, báo `valid`, và in những gì đã chấp nhận (`prefix_accepted`, `first_seq_confirmed`).

- **Cờ chỉ phủ những gì đã mất sẵn.** Khi `<seq>` bằng đúng `first_seq` bạn đã thấy, xoá thêm một sự kiện ở đầu sẽ làm `first_seq` vượt nó, và kết quả lại là `prefix_missing`. Đừng truyền số lớn hơn số trong báo cáo: như vậy là cho phép xoá tới số đó. Số lớn hơn đầu chuỗi không có tác dụng.
- **Để nguyên cờ cũng được.** Khi retention xoá thêm các tháng sau, nó tự giải thích được và cờ không được dùng tới. Nếu lại có tháng không giải thích được (hệ thống lại nghỉ), `prefix_missing` quay lại với `first_seq` lớn hơn: điều tra lại và thay số.
- Neo trên sự kiện đã mất theo cách này vẫn báo `row_missing` (`invalid`): thay bằng neo mới hơn.

Không truyền cờ thì kết quả cũng tự hết khi mốc cắt tới tháng cũ nhất còn lại.

**Thiếu PII.** `partitions` xoá các dòng `audit_pii` của một tháng trước khi detach partition. Trong lúc nó chạy, hoặc sau khi nó bị ngắt giữa chừng, dòng của một tháng đã qua hẳn mốc cắt có thể không còn PII: chúng được đếm ở `pii_removed_by_retention`, hash và liên kết vẫn được kiểm. Thiếu dòng `audit_pii` ở chỗ khác là sai lệch `pii_missing`.

**Lỗ.** `seq` theo thứ tự nối chuỗi còn `occurred_at` được đóng dấu sớm hơn, nên một sự kiện của tháng cũ có thể nằm giữa hai sự kiện của tháng mới, thường là quanh nửa đêm (UTC) đầu tháng; xoá tháng cũ để lại một lỗ. Lỗ trong tháng cũ nhất còn lại, khi tháng trước đó đã hết thời hạn lưu trữ, được xét theo thời điểm đóng dấu của sự kiện hai bên:

- Cả hai trong giờ đầu tiên của tháng: chấp nhận và liệt kê ở `gaps[]`.
- Trường hợp còn lại (cả hai vẫn thuộc tháng đó): `unexplained_gap`, không bao giờ tự thành `valid`. Gồm cả sự kiện đóng dấu trước nửa đêm nhưng được nối chuỗi nhiều giờ sau.

Lỗ nào khác là `prev_hash_mismatch`, kể cả lỗ ở tháng mà tháng trước nó chưa hết thời hạn lưu trữ: vì vậy sau khi tăng retention, một lỗ do retention để lại trước đó sẽ bị báo sai; đối chiếu `occurred_at` của dòng được báo và dòng trước nó.

#### Chấp nhận một lỗ

Sau khi đã điều tra một lỗ, truyền `--accept-gap <prev>:<next>` bằng số thứ tự hai bên: `prev_seq` và `next_seq` của `unexplained_gaps[]`, hoặc `prev_seq` và `seq` của sai lệch. Cờ chỉ chấp nhận lỗ nằm đúng giữa hai sự kiện đó; mọi phép kiểm khác trên hai sự kiện vẫn chạy, và lỗ vẫn được liệt kê ở `accepted_gaps[]`. Xoá thêm một sự kiện cạnh lỗ thì số đổi và cờ không còn khớp. Khi retention đã xoá tháng đó thì cờ không được dùng nữa, bỏ đi được. Neo trên sự kiện nằm trong lỗ không được chấp nhận theo: nó báo `row_missing`, `retired` hoặc `unexplained_gap` như khi không có cờ.

#### Partition mặc định

Sự kiện mà tháng của nó chưa có partition lúc ghi nằm ở `core.audit_events_default`. `partitions` không bao giờ xoá chúng, cũng không xoá PII của chúng. Một sự kiện cũ ở đó mãi là sự kiện cũ nhất, và khi các tháng sau bị xoá thì lỗ phía sau nó không nằm ở đầu chuỗi: lệnh báo `prev_hash_mismatch`. Luôn tạo trước partition (cảnh báo `WebkitAuditPartitionMissing`).

Có hai cách xử lý:

- Không đụng dữ liệu: `--accept-gap`. Số hai bên lỗ đổi mỗi lần retention xoá thêm một tháng, nên lần nào cũng phải cập nhật cờ.
- Xoá các dòng trong partition mặc định đã quá thời hạn lưu trữ, đúng việc retention sẽ làm. Đây là xoá dữ liệu audit: sao lưu trước, và xin phê duyệt theo quy định của bạn. Chạy các câu lệnh bằng chủ sở hữu bảng (role migrate), thay 12 bằng thời hạn lưu trữ của hệ thống. Chúng không xoá gì khi các dòng đó không phải phần đầu chuỗi (dấu thời gian cũ nhưng nối chuỗi sau sự kiện mới hơn); khi đó dùng `--accept-gap`. Muốn thử mà không đổi gì, kết thúc bằng `ROLLBACK` thay vì `COMMIT`. Trong lúc chạy, thao tác ghi vào partition mặc định phải chờ. Xong thì chạy `audit-verify`; neo trên sự kiện đã xoá sẽ báo `retired`.

<!-- default-partition-cleanup -->
```sql
BEGIN;
SET LOCAL timezone = 'UTC';
LOCK TABLE core.audit_events_default IN SHARE ROW EXCLUSIVE MODE;
-- 12 = the retention in months (the larger of the configuration and the setting).
CREATE TEMP TABLE old_default ON COMMIT DROP AS
  SELECT id, occurred_at, seq, event_hash FROM core.audit_events_default
  WHERE occurred_at < date_trunc('month', now() - interval '12 months');
-- Stops unless every chained row to delete comes before every chained row that stays.
DO $$ BEGIN
  IF ((SELECT max(seq) FROM old_default WHERE event_hash IS NOT NULL) >=
      (SELECT min(e.seq) FROM core.audit_events e WHERE e.event_hash IS NOT NULL
         AND NOT EXISTS (SELECT 1 FROM old_default o WHERE o.id = e.id AND o.occurred_at = e.occurred_at))) IS NOT FALSE
  THEN RAISE EXCEPTION 'these rows are not the start of the chain: nothing was deleted';
  END IF;
END $$;
DELETE FROM core.audit_pii p USING old_default o WHERE p.audit_event_id = o.id AND p.occurred_at = o.occurred_at;
ALTER TABLE core.audit_events_default DISABLE TRIGGER audit_events_append_only;
DELETE FROM core.audit_events_default d USING old_default o WHERE d.id = o.id AND d.occurred_at = o.occurred_at;
ALTER TABLE core.audit_events_default ENABLE TRIGGER audit_events_append_only;
COMMIT;
```

## Lập lịch

Với Helm:

```yaml
config:
  audit:
    tamper_evidence: hash_chain
auditVerify:
  enabled: true
  schedule: "47 3 * * *"   # lệch giờ partitions.schedule
  args: ["audit-verify", "--json"]   # thêm "--anchor", "<seq>:<hash>", "--legacy-before", "<seq>", "--first-seq", "<seq>" "--accept-gap", "<prev>:<next>" hoặc "--accept-unchained", "<n>"
  staleAfterSeconds: 176400   # lớn hơn hai chu kỳ của schedule
metrics:
  prometheusRule:
    enabled: true
```

Không có `--anchor` trong `args` thì CronJob không phát hiện được [chuỗi bị xoá sạch hay bị cắt đuôi](#neo-ngoài-database).

**Khi tắt chuỗi**, đặt cả `auditVerify.enabled=false`. Không có sự kiện nào trong chuỗi thì lần chạy nào cũng thất bại; còn sự kiện cũ thì kiểm vẫn qua mà không phủ được gì mới, và khi tất cả đã quá thời hạn lưu trữ thì kết quả là `invalid` (cảnh báo critical).

CronJob chạy bằng Secret và ConfigMap của app (không có quyền DDL). Mã thoát 3 làm Job thất bại ngay (`podFailurePolicy`); lỗi khác được chạy lại hai lần, để một lỗi thoáng qua không làm Job thất bại. `activeDeadlineSeconds` tính chung cho mọi lần thử.

Cảnh báo đọc metric của **kube-state-metrics**: cluster không có nó thì không có cảnh báo, phải tự theo dõi Job.

| Cảnh báo | Mức | Khi nào |
|---|---|---|
| `WebkitAuditChainInvalid` | critical | Job thất bại với mã thoát 3. Phân biệt nhờ nhãn `reason` của `kube_job_status_failed`: kube-state-metrics không đặt reason (hoặc `PodFailurePolicy`) cho trường hợp này. |
| `WebkitAuditVerifyFailed` | warning | Job thất bại vì lý do khác (`BackoffLimitExceeded`, `DeadlineExceeded`): chưa kiểm được hoặc chưa chứng minh được. |
| `WebkitAuditVerifyStale` | warning | Không lần chạy nào thành công trong `staleAfterSeconds` (`kube_cronjob_status_last_successful_time`): kiểm cứ thất bại, bị treo hoặc không chạy. |

Nếu Prometheus của bạn bỏ `kube_job_status_failed`, chuỗi sai chỉ phát `WebkitAuditVerifyFailed`: đọc log của Job. `WebkitAuditChainInvalid` còn cho tới khi Job thất bại bị xoá (`kubectl delete job <tên>`) hoặc bị CronJob dọn khi có thêm Job thất bại (giữ 3); lần chạy thành công sau đó không tắt nó. `WebkitAuditVerifyFailed` còn tắt khi lần thành công gần nhất của CronJob mới hơn lúc Job thất bại bắt đầu (metric `kube_job_status_start_time`). `WebkitAuditVerifyStale` tắt ở lần chạy thành công kế tiếp. Ngoài Helm, chạy lệnh bằng cron hay scheduler của bạn và báo động khi mã thoát khác 0.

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
| `seq_gap` | Dòng nối đúng với dòng trước nhưng số thứ tự không liền: có sự kiện bị xoá và đầu chuỗi bị sửa để che đi. App không bao giờ ghi ra như vậy. |
| `seq_invalid` | Sự kiện trong chuỗi có số thứ tự nhỏ hơn 1: không phải do app ghi. |
| `chain_head_mismatch` | Đầu chuỗi không khớp dòng cuối: đuôi bị xoá hoặc thêm. Cũng xảy ra khi mọi sự kiện trong chuỗi đã hết hạn lưu trữ (chuỗi tắt lâu hơn thời hạn đó). |
| `epoch_above_confirmed` | `hmac_from_seq` lớn hơn `--legacy-before` của bạn. |
| `anchor_mismatch`, `anchor_head_behind`, `anchor_row_missing` | Xem bảng trạng thái neo. |

## Kiểm chuỗi không chứng minh được gì

- Sự kiện không có `event_hash`: ghi lúc chuỗi tắt, hoặc do ai đó có quyền `INSERT` (kể cả login của app) chèn vào. Chúng hiện trong truy vấn audit nhưng chỉ được đếm: một sự kiện bị thay bằng sự kiện khác vẫn nằm trong mức `--accept-unchained`.
- `id` của sự kiện: HMAC không phủ cột này.
- Xoá các sự kiện **mới nhất** kèm đặt lại đầu chuỗi, khi không có [neo](#neo-ngoài-database) mới hơn chúng. Việc này không cần khoá. Xoá sạch mọi sự kiện thì kết quả là `empty` (mã thoát 1) chỉ cho tới khi app ghi tiếp, sau đó là `valid`.
- Xoá trong tháng cũ nhất còn lại, khi tháng trước đó đã hết hạn, được báo là `unexplained_gap` (mã thoát 1, cảnh báo warning), không phải `invalid`: nó giống thứ retention có thể để lại. Đừng bỏ qua.
- Những gì bạn chấp nhận bằng `--first-seq` hoặc `--accept-gap`: lệnh tin lời bạn.
- Xoá các sự kiện **cũ nhất** khi phần còn lại đã cũ hơn thời hạn lưu trữ: không phân biệt được với retention.
- Các sự kiện nằm giữa hai sự kiện đóng dấu trong giờ đầu của tháng cũ nhất còn lại, và PII của sự kiện ở tháng đã hết hạn lưu trữ.
- PII bị cắt về dạng ẩn danh của người dùng đã có sự kiện `privacy.anonymize`. Với các role của `deploy/db-roles.sql`, **chỉ riêng login của app đã làm được**: nó được `SET ROLE webkit_privacy` để xoá trắng PII, và chèn được sự kiện `privacy.anonymize` không có hash. Sự kiện đó làm tăng `unchained_total` (`unchained_unconfirmed`) trừ khi `--accept-unchained` đã tính cả nó; `accepted_anonymized_unchained` lớn hơn 0 chỉ bình thường với các lần ẩn danh chạy lúc chuỗi tắt.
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
