# Review ngoài #7: phần R3 (twophase, storage, upload/import web)

Phần giao cho R3 tách thành 13 ý, mỗi dòng một ý. Trạng thái: cây làm việc trên `wip/wave-r`, chưa commit.

| # | Điểm review nêu | Kết luận | Bằng chứng | Cách sửa | Test |
|---|---|---|---|---|---|
| 1.3a | twophase giữ transaction + `FOR UPDATE` trong lúc gọi `Undo` qua mạng | ĐÚNG | Bản sửa trước của R3 gọi `h.Undo` trong `r.Tx.WithTx` (`twophase.go`, `rollback`) | Thêm trạng thái `rolling_back`: transaction ngắn nhận quyền rollback, `Undo` chạy ngoài transaction, transaction ngắn thứ hai chạy `Rollback`. `Undo` lỗi hoặc crash thì reconciler làm tiếp. Migration inventory `202612231205` nới CHECK và index | `TestR_3_TwoPhaseUndoOutsideTransaction`, `TestR_3_TwoPhaseUndoFailureResumes`, `TestR_3_TwoPhaseConcurrentRollback`, `TestR_3_TwoPhaseRollbackVsCommit` |
| 1.3b | Reconcile không kiểm lại state trước `External` | ĐÚNG | `Reconcile` lease cả lô rồi xử lý lần lượt, op cuối có thể đã xong từ lâu | `holdLease`: so `state` và `updated_at` ngay trước từng op, khác thì bỏ qua. Còn khe nhỏ giữa lúc kiểm và lúc `External` chạy; hợp đồng `External` idempotent theo `Op.ID` vẫn là điều kiện bắt buộc | `TestR_3_TwoPhaseReconcileRechecksLease` |
| 1.3c | `Undo` bù trừ dùng ctx đã huỷ | ĐÚNG | `finish` gọi `h.Undo(ctx, op)` bằng ctx của request | `undo()` dùng `context.WithoutCancel` và hạn 1 phút. Bù trừ lỗi thì op được mở lại thành `rolling_back`, không chỉ ghi log | `TestR_3_TwoPhaseLateExternalIsCompensated` |
| 1.4a | Put chậm hơn `PendingTTL` đua với Reconcile làm rò blob | ĐÚNG | `discard` gặp `ErrNoRows` thì bỏ qua, và `storage_chunks` không có FK | `purgeDeleting` xoá blob cả khi dòng đã mất (id không bao giờ dùng lại). Mỗi bước giữ chỗ cũng cập nhật `updated_at`, nên upload còn chạy thì không bị dọn. Còn lại: process chết đúng giữa lúc PUT lên S3 xong và lúc `discard`, khi dòng đã bị dọn | `TestR_3_SlowPutReclaimed` |
| 1.4b | Một upload chậm không có `MaxSize` giữ trọn quota | ĐÚNG | Bản trước giữ `min(maxSize, free)` ngay từ đầu | `reservingReader` giữ chỗ dần theo byte tới: 256 KB đầu, tối đa 8 MB mỗi bước | `TestR_3_SlowUploadDoesNotHoldTheQuota`, `TestR_3_PendingBytesCountTowardQuota` |
| 1.4c | Ghi đè tính `oldSize` hai lần | ĐÚNG | Byte mới nằm trong `reserved_bytes` khi bản cũ còn trong `bytes` | Chỉ giữ phần lớn hơn bản cũ, cho lần ghi đè đầu tiên đang chạy của mỗi key. Đổi lại kho có thể chứa tạm tối đa gấp đôi quota | `TestR_3_ReplacementCountsOldSizeOnce` |
| 1.4d | Panic trong goroutine ClamAV làm treo `<-scanDone` và rò file tạm | ĐÚNG MỘT PHẦN | Panic không được recover trong goroutine thì cả process dừng, không phải treo. Panic ở reader của người gọi mới để lại goroutine quét kẹt ở pipe và file `/tmp/wk-s3-*` | `Service.scan` recover và từ chối upload (fail-closed). Put có defer đóng pipe và `Abort` blob trên mọi đường thoát | `TestR_3_PanicsDuringPut` |
| 1.4e | `PGBlobStore` ghi chunk trước khi quét xong | ĐÚNG, CHẤP NHẬN (chưa sửa) | `pgChunkWriter` flush mỗi 256 KB | Byte chưa quét nằm ở dòng `pending`, không API nào đọc được, và bị xoá khi từ chối. Vẫn còn dấu vết trong WAL và backup cho tới khi hết hạn giữ. Muốn tránh thì phải spool cả file ra `/tmp` cho backend mặc định (thêm tới `max_object_mb` mỗi upload). Cần người dùng quyết định | `TestR_3_AntivirusFailClosed` (không còn dòng hay chunk sau khi từ chối) |
| 4.6 | `http.Client{Timeout: 60s}` của S3Store cắt download dài | ĐÚNG | `Client.Timeout` tính cả lúc đọc body | Bỏ timeout tổng. Chờ header tối đa 60 giây; mỗi lần đọc body im lặng tối đa 60 giây; PUT có hạn 60 giây cộng kích thước chia 64 KB/s; DELETE 60 giây | `TestR_3_S3Timeouts` |
| 5.3a | URL tuyệt đối khác origin vẫn mang `Csrf-Token` và cookie | ĐÚNG | `path.startsWith('http') ? path : …` ở `client.ts` (3 chỗ) | `resolveUrl` từ chối URL khác origin cho request, download và upload | `upload.test.ts`, nhóm "R3 review #8" |
| 5.3b | `upload.ts` thiếu `PRIVACY_NOTICE_REQUIRED`, thiếu `ontimeout`, bỏ hook lỗi khi thử lại | ĐÚNG | `skipErrorHooks: true` ở lần gửi lại | Xử lý thông báo quyền riêng tư; `timeoutMs` và `ontimeout`; lần gửi lại chỉ tắt đúng hook vừa dùng. Phần code này đã có sẵn trong cây khi R3 quay lại làm; R3 rà lại và thêm test | `upload.test.ts`, nhóm "R3 external review #7" |
| 5.3c | `UploadFieldImpl` không huỷ khi unmount hoặc khi thay file | ĐÚNG | `UploadFieldImpl.tsx` bản commit 55e7535 | Huỷ qua `controllersRef`. Code đã có sẵn trong cây, R3 thêm test | `r3.upload.test.tsx`, 2 ca "aborts …" |
| 5.3d | `IMPORT_SETTLED` chứa `ready` nên báo hỏng sai sau commit | ĐÚNG MỘT PHẦN | Danh sách đúng là có `ready`, nhưng server chuyển sang `committing` trước khi trả 202 và không quay lại `ready` (`dataio.sql:120`), nên lỗi không xảy ra với server hiện tại | `waitImportCommit` không dừng ở `ready`. Code đã có sẵn trong cây, R3 thêm test | `dataio/r3.import.test.ts` |

## Dung lượng `/tmp` cho mỗi upload (cho T2)
- Idempotency spool toàn bộ body multipart khi request có `Idempotency-Key` (UI luôn gửi): tối đa `limits.upload_max_mb` + 1 MB.
- `storage.backend: s3` spool thêm một bản object: tối đa `min(upload_max_mb, max_object_mb của plugin, storage.max_object_mb)`.
- Mặc định (`upload_max_mb: 10`): **11 MB** mỗi upload với backend `db`, **21 MB** với `s3`.
- Công thức cho mỗi pod: `số upload đồng thời × (upload_max_mb + 1 + (s3 ? upload_max_mb : 0))`. Không có trần số upload đồng thời riêng.
- Put không qua HTTP (job sinh báo cáo) với `s3`: tối đa `storage.max_object_mb` (mặc định 100 MB) mỗi lần ghi.

## Các sửa web lúc 12:51-12:53 (không agent nào ghi lại)
Đã đọc diff từng file. Phần đúng giữ nguyên; phần sửa lại:

| File | Nhận xét | Kết quả | Test |
|---|---|---|---|
| `webkit-core/src/api/client.ts` | Cache ETag bỏ hậu tố `:action` cho mọi phương thức: ETag của `GET /x/1:count` ghi đè ETag của `/x/1`, lần ghi sau gửi sai `If-Match` | SỬA: GET có hậu tố không ghi vào khoá gốc | `upload.test.ts`, "a custom POST refreshes the ETag…" |
| `webkit-core/src/api/client.ts` | `isSamePageOrigin`, `fallbackErrorCode`, `sleep` bị xuất ra API public của gói | SỬA: chuyển sang `api/shared.ts`, không export | `tsc`, knip |
| `webkit-core/src/api/client.ts` | Abort không còn bị đổi thành lỗi mạng | GIỮ | "keeps an abort an abort…" |
| `webkit-core/src/api/upload.ts` | Phản hồi 2xx có JSON hỏng trả về chuỗi thô như kết quả hợp lệ | SỬA: ném lỗi như client fetch | "does not pass a broken JSON body off…" |
| `webkit-ui/src/components/SchemaForm.tsx` | Giá trị `null` không còn lùi về `default` | SỬA | `TestR_3_NullValueFallsBackToDefault` |
| `webkit-ui/src/components/SchemaForm.tsx` | Bỏ khoá `__proto__`/`constructor`; pattern hỏng không làm sập form (máy chủ vẫn kiểm) | GIỮ | `TestR_3_SchemaUnsafeKeysAndBrokenPattern` |
| `webkit-ui/src/components/Form.tsx` | 412 mà không tải được bản mới thì hiện lỗi | GIỮ | `TestR_3_Conflict412_LoadLatestFailureShowsTheError` |
| `dataio/api.ts`, `ImportWizard.tsx`, `UploadFieldImpl.tsx`, `uploadField.i18n.ts` | Đúng | GIỮ | xem 5.3c, 5.3d |

Bundle tải đầu đã lên 152,90 KB (trần 152). Chuyển 63 chuỗi chỉ trang `/settings` dùng từ i18n lõi sang bundle lười `settings`: còn 151,11 KB.

## Cần quyết định: byte chưa quét trong `core.storage_chunks` (1.4e)
- (a) Giữ nguyên và ghi tài liệu. Không API nào đọc được byte này và nó bị xoá khi từ chối, nhưng còn dấu vết trong WAL và backup.
- (b) Luôn spool ra `/tmp`, quét xong mới ghi DB. Không còn byte chưa quét trong DB; thêm tới `max_object_mb` `/tmp` mỗi upload và tăng độ trễ.
- (c) Như (b) nhưng là tuỳ chọn cấu hình, mặc định tắt.
- R3 đề xuất (a); làm (c) nếu có quy định cấm byte chưa quét nằm trong DB hoặc backup.
