# ADR: pprof trên cổng ops, mặc định tắt

- **Trạng thái:** Chấp nhận 2026-12-23 (owner giữ mặc định PRF-Q3/Q4). Cần Security rà soát trước khi merge.
- **Ngày:** 2026-12-23

## Bối cảnh

Soak test thấy goroutine tăng mà không xác nhận được nguyên nhân vì binary không có pprof ([PERF.md](../PERF.md)). Profile heap/goroutine chứa dữ liệu trong bộ nhớ (secret, PII); profile CPU và trace tốn tài nguyên.

## Quyết định

- Cấu hình `observability.pprof`, mặc định `false`.
- Chỉ gắn `/debug/pprof/` vào listener ops riêng (`server.ops_addr`), không bao giờ vào cổng ứng dụng. Ops dùng chung cổng chính: production lỗi khi kiểm cấu hình, môi trường khác bỏ qua và cảnh báo.
- Không thêm xác thực riêng. Kiểm soát truy cập là mạng: NetworkPolicy của chart chỉ cho Prometheus (và kubelet) tới cổng ops; `kubectl port-forward` do RBAC `pods/portforward` kiểm soát. NetworkPolicy không nới.
- Handler viết trên `runtime/pprof` và `runtime/trace`, không import `net/http/pprof`: chỉ import gói đó đã đăng ký route vào `http.DefaultServeMux`, nên ứng dụng dùng lại framework mà phục vụ mux mặc định sẽ công khai profile.

## Hệ quả

- Khi bật, mọi thứ tới được cổng ops đều đọc được bộ nhớ tiến trình. Với NetworkPolicy của chart, đó gồm các pod khớp `networkPolicy.prometheus`. Cài không có NetworkPolicy (`networkPolicy.enabled=false`, docker-compose, máy trần) phải tự giới hạn cổng ops, ví dụ `server.ops_addr: 127.0.0.1:9090`.
- Vì vậy chỉ bật theo cửa sổ ngắn khi chẩn đoán ([runbook](../runbook.md)).
- Không có `/debug/pprof/symbol` và profile delta (`?seconds` trên heap): binary Go đã có symbol trong profile.
