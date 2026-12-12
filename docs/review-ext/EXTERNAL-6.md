# Đánh giá bên ngoài #6: nhánh Plugin, trước khi commit (người dùng gửi, 2026-12-12)

Người điều phối đã kiểm nhanh và xác nhận ĐÚNG các mục sau:
- P0-1: Dockerfile không COPY thư mục `plugins/`.
- P0-2: trong search.go, goroutine không có recover.
- P0-3: cấu hình ESLint chưa đặt `noInlineConfig`.
- P0-5: thư mục gốc có binary `server` (root, 48 MiB) và hai thư mục rỗng `ls/`, `sh/`; `_e2edep` thiếu build tag.

Các mục còn lại: agent được giao phải tự xác minh trước khi sửa.

## P0: phải sửa trước khi commit
1. **Dockerfile**
   - Stage web-builder cần workspace `../plugins/*/frontend`.
   - Stage go-builder cần `plugins/` để biên dịch được `cmd/server/plugins_gen.go`.
   - Dòng 32 copy cả `web/node_modules` sang go-builder; phần này thừa.
2. **search.go:140-159:** mỗi SearchProvider chạy trong goroutine không có recover. Một plugin panic sẽ làm sập cả process.
3. **ESLint của plugin:** chưa đặt `noInlineConfig: true`. Chỉ cần comment `/* eslint-disable */` là vượt hết luật (tools/webkit-plugin/eslint/index.mjs:20).
4. **Kẽ hở ở PluginGate**
   - Init() và Runner.Run() vẫn chạy với plugin đang ở trạng thái disabled, tripped hoặc pending_approval (go/webkit/plugins.go:136-204, app.go:225-233).
   - Không kiểm KindGate ở dataio `:commit` và các job ValidateImport/CommitImport/RunExport. Không kiểm gate ở notify.HandlePluginSend.
   - `/settings` của lõi (settings.go:243-550) đọc và ghi được setting của plugin, kể cả khi plugin đang tắt, và bỏ qua x-secret. Như vậy lách được quy tắc `secret_env_only`.
   - serviceRegistry.Lookup không kiểm gate. Plugin không thiết yếu nhưng lỗi Init có thể làm build.go:77 (resolve) sập, hoặc làm `/users/{id}/ownerships` trả 500 (users.go:1553).
   - Manager.Active() và EnabledIDs() không xét `requires` bắc cầu như WrapHTTP đang làm. Hậu quả: plugin A bị trip, plugin B phụ thuộc A vẫn hiện trên menu, bấm vào thì nhận 404.
5. **Dọn dẹp**
   - Thêm `//go:build e2e` cho `plugins/_e2edep/backend` để test `TestP_5_EvilNeverInProductionBuild` pass.
   - Bỏ 3 dependency thừa trong web/apps/demo/package.json (knip đang báo).
   - Xoá `/server`, `ls/`, `sh/`; thêm `/server` vào .gitignore và .dockerignore.

## P1: vá ngay sau P0
6. **pluginlint và CLI**
   - pluginlint chưa chặn:
     - `http.Client` hoặc `net.Dialer` khai bằng zero-value hay qua embedding;
     - `net.DefaultResolver`, `http.Dir`;
     - đích (tham số thứ 2) của `os.Rename`/`os.Symlink`/`os.Link`;
     - `filepath.Join` với tham số không phải hằng.
   - `capabilities.slots` chưa được kiểm ở đâu cả, trái với comment ở verify.go:21.
   - add.mjs:72-73 có lỗ path traversal và symlink escape. Cần thêm `+ path.sep` và `realpathSync`, đồng thời allowlist scheme `https://`, `ssh://`, `git@` để chặn `file://`.
   - CODEOWNERS chưa có `/plugins.lock`.
   - `checkSql` chưa quét SQL viết trên nhiều dòng.
7. **Lỗi runtime**
   - isolate.go:202-222: một lần panic bị đếm 2 lần (panic + 5xx). Nếu Trip() gặp lỗi DB thì `rt.tripping` không được reset.
   - api.go:388-418:
     - Requires/RequiredBy phải kiểm trong transaction DB, không đọc cache, để tránh race giữa nhiều pod.
     - Dùng `State == Enabled` thay cho `rr.Enabled`.
     - `:approveCapabilities` nên kiểm `actor.Super`.
   - Frontend:
     - PluginDetail.tsx:126 cần gọi refreshMeta() sau khi approve.
     - GlobalSearchModal.tsx:183 cần bọc trong PluginErrorBoundary.
   - Pool của plugin cần `idle_in_transaction_session_timeout`, để plugin không giữ khoá audit_chain_head vô hạn. Phần này trùng với Q2 mục 5.
8. **Bundle và bộ sinh dự án**
   - Initial JS đang ở 151,83/152 KB. Nguyên nhân: `plugins_gen.ts` import tĩnh `frontend/index.ts`, và inventory lại import tĩnh `bulk.ts`/`searchResult.ts`. Cần chuyển phần nặng sang lazy.
   - Đồng bộ create-webkit-app với webkit-plugin: dự án sinh ra dùng `web/src/main.tsx` nên `sync` không nhận ra, và báo lỗi coreVersion.
   - dataio.RunRetention (dataio.go:637-649) đang nuốt lỗi của `fileStore().Delete()`.
