# ADR: pprof trên cổng ops, mặc định tắt

- **Trạng thái:** Chấp nhận 2026-12-23 (owner giữ mặc định PRF-Q3/Q4). Cần Security rà soát trước khi merge.
- **Ngày:** 2026-12-23

## Bối cảnh

Soak test thấy goroutine tăng mà không xác nhận được nguyên nhân vì binary không có pprof ([PERF.md](../PERF.md)). Profile không chứa nội dung bộ nhớ: chúng có stack, kích thước cấp phát và đối số hàm dạng hex. Đường rò rỉ là argv, pprof label và `trace.Log`, cùng đường mã và tên plugin hiện trong stack. Profile CPU và trace tốn tài nguyên.

## Quyết định

- Cấu hình `observability.pprof`, mặc định `false`.
- Chỉ gắn `/debug/pprof/` vào listener ops riêng (`server.ops_addr`), không bao giờ vào cổng ứng dụng. Ops dùng chung cổng chính: production lỗi khi kiểm cấu hình, môi trường khác bỏ qua và cảnh báo.
- Không thêm xác thực riêng. Kiểm soát truy cập là mạng: NetworkPolicy của chart chỉ cho Prometheus (và kubelet) tới cổng ops; `kubectl port-forward` do RBAC `pods/portforward` kiểm soát. NetworkPolicy không nới.
- Không có `/debug/pprof/cmdline` (argv), không có `?gc=1` trên heap (người gọi không được ép GC). Mỗi lúc một request (còn lại 429); CPU tối đa 300 giây, trace tối đa 30 giây.
- Không đưa PII hay secret vào pprof label và `trace.Log`.
- Chart từ chối `pprof=true` khi `service.type` khác `ClusterIP` hoặc `networkPolicy.enabled=false`.
- Handler viết trên `runtime/pprof` và `runtime/trace`, không import `net/http/pprof`: chỉ import gói đó đã đăng ký route vào `http.DefaultServeMux`, nên ứng dụng dùng lại framework mà phục vụ mux mặc định sẽ công khai profile.

## Hệ quả

- Khi bật, mọi thứ tới được cổng ops đều lấy được profile. Mặc định `networkPolicy.prometheus.podSelector: {}` cho **mọi pod** trong namespace `monitoring` tới cổng ops; khuyến nghị đặt podSelector chỉ chọn Prometheus, ví dụ `matchLabels: {app.kubernetes.io/name: prometheus}` (kiểm nhãn thật của cụm). Cài không qua Helm (docker-compose, máy trần) phải tự giới hạn cổng ops, ví dụ `server.ops_addr: 127.0.0.1:9090`.
- Vì vậy chỉ bật theo cửa sổ ngắn khi chẩn đoán ([runbook](../vi/runbook.md)).
- Không có `/debug/pprof/symbol` và profile delta (`?seconds` trên heap): binary Go đã có symbol trong profile.
