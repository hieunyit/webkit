# Tài liệu webkit

[English](../en/README.md) · **Tiếng Việt**

Tổng quan, tính năng và cách cài: [README](../../README.vi.md). Đóng góp: [CONTRIBUTING](../../CONTRIBUTING.vi.md).

## Bắt đầu

- [Chạy webkit lần đầu](getting-started.md): chạy lần đầu, từ checkout tới lúc đăng nhập
- [Vòng lặp dev hằng ngày](guides/dev-loop.md): chạy, sinh lại code, test, các cổng kiểm tra
- [Xử lý sự cố khi phát triển](guides/troubleshooting.md): lỗi thường gặp và nguyên nhân
- [webkit - kiến trúc nền](ARCHITECTURE.md): thành phần, hợp đồng, luồng request

## Viết module

- [Module hay plugin](guides/module-vs-plugin.md): nên chọn cách nào
- [Viết module nghiệp vụ](guides/module-authoring.md): hợp đồng module, từng bước
- [Thao tác hàng loạt (bulk actions)](guides/bulk-actions.md): endpoint theo lô và chọn dòng trong bảng
- [Dữ liệu báo cáo: dataset, view xuất ra, bảng dựng từ sự kiện](guides/reporting.md): dataset cho dashboard và báo cáo
- [Quy ước viết code (Go và web)](CONVENTIONS.md): quy tắc viết code Go và web
- [Bảng thuật ngữ giao diện (vi/en)](guides/ui-glossary.md): thuật ngữ giao diện của hai ngôn ngữ

## Viết plugin

- [Plugin](guides/plugins.md): manifest, CLI, vòng đời
- [Cách ly plugin: database, egress, secret](guides/plugin-isolation.md): mô hình tin cậy, role database, egress, secret
- [Profile năng lực của plugin](guides/plugin-profiles.md): các gói năng lực có phiên bản
- [Quy tắc bảo mật cho plugin: danh mục, mức độ, ngoại lệ](guides/plugin-security-rules.md): các cổng kiểm tra báo gì và cách xin ngoại lệ
- [Sidecar cho plugin: ffmpeg, PDF bằng headless Chrome, ClamAV](guides/plugin-sidecars.md): tiến trình phụ chạy cạnh ứng dụng
- [Các hàm directory của core_api: tìm kiếm và phân trang](guides/core-api/directory.md): tra người dùng và nhóm từ plugin
- [Kiểm chứng trải nghiệm viết plugin](guides/plugin-dx-verification.md): các điểm vướng đã biết và cách xử lý

## Tham chiếu

- [Public Go API của webkit](guides/public-api.md): các gói được cam kết và mức ổn định
- [Tham chiếu SDK Go](reference/go/README.md): mọi gói Go public
- [Tham chiếu SDK web](reference/web/README.md): mọi gói web
- [Tham chiếu cấu hình](reference/config.md): mọi khoá cấu hình (sinh tự động)
- [Ma trận tương thích (webkit 1.0.0)](COMPATIBILITY.md): phiên bản hỗ trợ, nâng cấp và rollback

## Vận hành

- [Runbook vận hành webkit](runbook.md): cấu hình, sự cố, sao lưu, cảnh báo
- [Nâng cấp webkit](guides/upgrading.md): các bước cho từng thay đổi phá vỡ
- [Redis](guides/redis.md): Redis dùng làm gì và khi hỏng thì sao
- [Tinh chỉnh Postgres cho webkit (dành cho người vận hành)](guides/postgres-tuning.md): thiết lập cho máy chủ database
- [Chạy webkit phía sau PgBouncer](guides/pgbouncer.md): pool kết nối và LISTEN
- [Ranh giới khi mở rộng hàng đợi job](guides/job-queue-scaling.md): khi nào hàng đợi job cần mở rộng
- [Chuỗi hash audit (`audit.tamper_evidence`)](guides/audit-hash-chain.md): bật bảo vệ chống sửa bản ghi audit
- [Đẩy audit ra kho log ngoài (`audit.forward`)](guides/audit-forward.md): gửi sự kiện audit ra ngoài
- [Luật mẫu cho SIEM (spec 9.4)](guides/siem.md): luật cảnh báo trên sự kiện audit
- [Endpoint MCP của webkit](guides/mcp.md): endpoint cho AI client
- [Biên bản diễn tập vận hành](drills.md): biên bản diễn tập sao lưu và failover

## Bảo trì repo

- [Quy trình phát hành webkit](RELEASING.md): phiên bản, tag, các gói
- [Branch protection cho `master`](guides/branch-protection.md): các check bắt buộc của `master`

## Hồ sơ nội bộ

Quyết định, số đo và lịch sử của dự án. Mỗi file chỉ có một ngôn ngữ, ghi ở cột cuối. Kế hoạch, ghi chú cải tiến, nhật ký và lưu trữ có thể đã lỗi thời, không dùng làm mô tả hành vi hiện tại.

| Tài liệu | Ngôn ngữ |
|---|---|
| [Hướng dẫn cho coding agent](../ai/INDEX.md) | tiếng Việt |
| [Quyết định thiết kế, theo thời gian](../DECISIONS.md) | tiếng Việt |
| [Đặc tả gốc](../spec.md) | tiếng Việt |
| [Số đo hiệu năng](../PERF.md) | tiếng Việt |
| [Kết quả review bảo mật](../SECURITY-REVIEW.md) | tiếng Việt |
| [Báo cáo đối chiếu đặc tả (bản mới nhất; các bản trước: `COMPLIANCE-v1` tới `-v4`)](../COMPLIANCE.md) | tiếng Việt |
| [Ghi chú về mockup giao diện](../ui-mockup-notes.md) | tiếng Việt |
| [So sánh mockup với giao diện đã làm](../ui-mockup-gap.md) | tiếng Việt |
| [ADR: mức ổn định của API](../adr/ADR-api-stability-tiers.md) | tiếng Anh |
| [ADR: thay đổi interface public](../adr/ADR-interface-evolution.md) | tiếng Anh |
| [ADR: Redis](../adr/ADR-redis.md) | tiếng Anh |
| [ADR: trạng thái phát hành](../adr/ADR-release-state.md) | tiếng Anh |
| [ADR: pprof trên cổng ops](../adr/ADR-pprof-ops.md) | tiếng Việt |
| [ADR: nén response](../adr/ADR-response-compression.md) | tiếng Việt |
| [Kiểm quyền người dùng trong transaction của plugin](../architecture/human-transaction-authorization.md) | tiếng Anh |
| [Hiện trạng `core_api`](../architecture/core-api-current-state.md) | tiếng Việt |
| [Chủ sở hữu bảng `core.*`](../architecture/core-table-ownership.md) | tiếng Việt |
| [Ma trận truy cập của plugin](../architecture/plugin-access-matrix.md) | tiếng Việt |
| [Khoảng trống của plugin và `core_api`](../architecture/plugin-gap-analysis.md) | tiếng Việt |
| [Quyết định còn mở của plan v2](../architecture/v2-open-decisions.md) | tiếng Việt |
| [Kế hoạch thiết kế](../plans/README.md) | có file tiếng Việt, có file tiếng Anh |
| [Kế hoạch cải tiến](../improvement/README.md) | tiếng Việt |
| [Nhật ký công việc](../internal/progress/README.md) | tiếng Việt |
| [Ghi chú review ngoài](../internal/review-ext/README.md) | tiếng Việt |
| [Lưu trữ](../archive/README.md) | tiếng Việt |
