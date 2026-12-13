# Sidecar cho plugin: ffmpeg, PDF bằng headless Chrome, ClamAV (R3)

Plugin chạy trong process của lõi (mức `trusted` hoặc `isolated`). Nó không được exec binary, mở socket thô hay tự tạo
HTTP client (pluginlint chặn). Việc nặng hoặc cần binary ngoài thì đưa vào **container riêng** (sidecar trong cùng Pod,
hoặc một Service riêng). Plugin gọi container đó qua `Deps.HTTP`, client này chỉ cho phép đích đã khai trong `egress`.

| Việc | Image gợi ý | Cổng | Ai gọi |
|---|---|---|---|
| Chuyển mã video/ảnh (ffmpeg) | dịch vụ HTTP nhỏ của bạn bọc ffmpeg (vd. `ghcr.io/<org>/ffmpeg-api`) | 8080 | plugin, qua `Deps.HTTP` |
| HTML → PDF (headless Chrome) | `gotenberg/gotenberg:8` (Chromium + LibreOffice, API HTTP) | 3000 | plugin, qua `Deps.HTTP` |
| Quét virus (ClamAV) | `clamav/clamav:1.4` (clamd, giao thức INSTREAM) | 3310 | **lõi** (`storage.scan.clamav_addr`) |

ClamAV là trường hợp đặc biệt. Plugin không gọi ClamAV; plugin chỉ đặt `PutOptions.Scan` (hoặc `upload.Options.Scan`),
còn lõi stream byte sang clamd trong lúc ghi. Khi `storage.scan.clamav_addr` đã cấu hình mà clamd không trả lời, upload
bị từ chối (fail-closed: 503 `unavailable`). File nhiễm virus bị từ chối với 422 `file_infected`.

## 1. Khai egress (plugin.yaml)

Đích nội bộ (`*.svc`, `*.svc.cluster.local`, `localhost`) được phép trỏ tới IP private; mọi đích khác vẫn bị chặn ở bước
dial (contract §8):

```yaml
capabilities:
  egress:
    - host: pdf.webkit.svc.cluster.local   # Service gotenberg (hoặc "localhost" nếu chạy sidecar cùng Pod)
      ports: [3000]
  secrets: [WEBKIT_PLUGIN_REPORTS_PDF_TOKEN]
  storage: {quota_mb: 2048, max_object_mb: 50}
```

Thay đổi egress, secrets hay storage làm đổi hash duyệt, nên cần duyệt lại theo `approval_mode`.

## 2. Xác thực giữa plugin và sidecar

- NetworkPolicy (mục 4) là lớp thứ nhất: chỉ Pod webkit mới tới được sidecar.
- Lớp thứ hai là token tĩnh. Đặt cùng một giá trị trong Secret cho sidecar (biến env của image, hoặc một reverse proxy
  đứng trước) và cho plugin (`WEBKIT_PLUGIN_<ID>_PDF_TOKEN`, đọc qua `Deps.Secrets`). Plugin gửi
  `Authorization: Bearer <token>`. Sidecar không có xác thực sẵn (Gotenberg, ffmpeg-api) thì đặt sau một proxy nhỏ kiểm
  header, hoặc bật `--api-basic-auth` của Gotenberg 8.
- Dùng sidecar trong cùng Pod (`localhost`) khi muốn dữ liệu không rời Pod. Khi đó bind sidecar vào `127.0.0.1`, đừng
  bind `0.0.0.0`.
- Kết quả trả về (PDF, video) là input không tin cậy. Lưu bằng `Deps.Storage.Put` (có giới hạn dung lượng; quét virus
  nếu cần), không phục vụ thẳng ra trình duyệt.

```go
req, _ := http.NewRequestWithContext(ctx, http.MethodPost, "http://pdf.webkit.svc.cluster.local:3000/forms/chromium/convert/html", body)
tok, _ := m.deps.Secrets.Get("WEBKIT_PLUGIN_REPORTS_PDF_TOKEN")
req.Header.Set("Authorization", "Bearer "+tok)
resp, err := m.deps.HTTP.Do(req) // egress allowlist + chặn SSRF
// ...
_, err = m.deps.Storage.Put(ctx, "reports/"+id+".pdf", io.LimitReader(resp.Body, 50<<20+1), module.PutOptions{ContentType: "application/pdf"})
```

Kết hợp với `platform/twophase` khi bước gọi sidecar nằm giữa hai lần ghi DB: dòng lịch ở trạng thái pending, gọi
sidecar rồi Put, sau đó committed. Xem module-authoring.md › "Nhất quán qua nhiều bước".

## 3. Helm values

Chart `deploy/helm/webkit` có sẵn phần dành cho lõi:

```yaml
config:
  limits:
    upload_max_mb: 50                 # trần body multipart của mọi route (>= max_object_mb lớn nhất của plugin)
  storage:
    backend: s3                       # db (mặc định) | s3
    s3:
      endpoint: https://s3.eu-west-1.amazonaws.com
      region: eu-west-1
      bucket: webkit-prod-files
      prefix: webkit/
    max_object_mb: 50
    scan:
      clamav_addr: clamav.webkit.svc.cluster.local:3310
      timeout: 60s
secrets:
  appKeys:                            # thêm 2 khoá vào Secret secrets.existingSecret
    - WEBKIT_STORAGE_S3_ACCESS_KEY_ID
    - WEBKIT_STORAGE_S3_SECRET_ACCESS_KEY
    - WEBKIT_PLUGIN_REPORTS_PDF_TOKEN
networkPolicy:
  egress:
    objectStorage: {enabled: true, cidrs: [52.218.0.0/17], port: 443}
    clamav:
      enabled: true
      podSelector: {matchLabels: {app.kubernetes.io/name: clamav}}
      port: 3310
  extraEgress:                        # sidecar dạng Service (Gotenberg)
    - to:
        - podSelector: {matchLabels: {app.kubernetes.io/name: gotenberg}}
      ports: [{protocol: TCP, port: 3000}]
```

ClamAV và Gotenberg là Deployment/Service riêng. Ví dụ tối thiểu cho ClamAV (cập nhật chữ ký bằng freshclam có sẵn
trong image; cần egress tới `database.clamav.net` hoặc một mirror nội bộ):

```yaml
apiVersion: apps/v1
kind: Deployment
metadata: {name: clamav, labels: {app.kubernetes.io/name: clamav}}
spec:
  replicas: 2
  selector: {matchLabels: {app.kubernetes.io/name: clamav}}
  template:
    metadata: {labels: {app.kubernetes.io/name: clamav}}
    spec:
      securityContext: {runAsNonRoot: true, runAsUser: 100, fsGroup: 101}
      containers:
        - name: clamd
          image: clamav/clamav:1.4
          ports: [{containerPort: 3310}]
          env:
            # Phải lớn hơn storage.max_object_mb (ở đây 50). Xem "Cấu hình clamd bắt buộc" bên dưới.
            - {name: CLAMD_CONF_StreamMaxLength, value: "110M"}
            - {name: CLAMD_CONF_MaxFileSize, value: "110M"}
            - {name: CLAMD_CONF_MaxScanSize, value: "400M"}       # tổng dữ liệu giải nén được quét cho mỗi file
            - {name: CLAMD_CONF_AlertExceedsMax, value: "yes"}    # vượt giới hạn = FOUND, không phải OK
            - {name: CLAMD_CONF_AlertEncrypted, value: "yes"}     # file nén/PDF có mật khẩu = FOUND
          readinessProbe: {tcpSocket: {port: 3310}, periodSeconds: 10}
          resources: {requests: {cpu: 250m, memory: 1.5Gi}, limits: {memory: 3Gi}}
---
apiVersion: v1
kind: Service
metadata: {name: clamav}
spec:
  selector: {app.kubernetes.io/name: clamav}
  ports: [{port: 3310, targetPort: 3310}]
```

### Cấu hình clamd bắt buộc

Lõi chỉ biết câu trả lời của clamd: `OK` hoặc `FOUND`. Với cấu hình mặc định, clamd trả **`OK` cho cả những file nó
không quét hết**: phần vượt `MaxFileSize`, `MaxScanSize`, `MaxFiles` hay `MaxRecursion` bị bỏ qua, và file nén có mật
khẩu không mở được. Kẻ tấn công chỉ cần độn file cho quá giới hạn, lồng nhiều lớp zip hoặc đặt mật khẩu là qua được bước
quét. Lõi không phát hiện được trường hợp này, nên fail-closed của lõi không che được nó.

| Tham số `clamd.conf` | Giá trị | Vì sao |
|---|---|---|
| `AlertExceedsMax` | `yes` | Vượt giới hạn quét thì báo `Heuristics.Limits.Exceeded.*` (FOUND), upload bị từ chối 422 `file_infected` |
| `AlertEncrypted` | `yes` | File nén/tài liệu mã hoá báo `Heuristics.Encrypted.*` (FOUND) |
| `StreamMaxLength` | lớn hơn `storage.max_object_mb` | Nhỏ hơn thì clamd ngắt luồng và upload hợp lệ bị từ chối 503 |
| `MaxFileSize` | bằng `StreamMaxLength` trở lên | Nhỏ hơn thì file lớn không được quét |
| `MaxScanSize` | lớn hơn `MaxFileSize` (vd. gấp 4) | File nén bung ra lớn hơn chính nó |

Image `clamav/clamav` nhận tham số qua biến `CLAMD_CONF_<Tên>`. Nếu tự dựng image thì ghi thẳng vào `clamd.conf`.

Sau khi triển khai, kiểm lại bằng một file zip có mật khẩu: upload phải trả 422 `file_infected`. Nếu nghiệp vụ buộc phải
nhận file mã hoá thì đặt `AlertEncrypted no` và ghi nhận rủi ro: những file đó được lưu mà **chưa hề được quét**.

## 4. NetworkPolicy phía sidecar

Chỉ Pod webkit được gọi vào. Sidecar không được gọi ra ngoài, trừ freshclam của ClamAV:

```yaml
apiVersion: networking.k8s.io/v1
kind: NetworkPolicy
metadata: {name: clamav}
spec:
  podSelector: {matchLabels: {app.kubernetes.io/name: clamav}}
  policyTypes: [Ingress, Egress]
  ingress:
    - from:
        - podSelector: {matchLabels: {app.kubernetes.io/name: webkit}}
      ports: [{protocol: TCP, port: 3310}]
  egress:
    - to: [{namespaceSelector: {matchLabels: {kubernetes.io/metadata.name: kube-system}}}]
      ports: [{protocol: UDP, port: 53}, {protocol: TCP, port: 53}]
    - to: [{ipBlock: {cidr: 0.0.0.0/0}}]      # freshclam; thay bằng CIDR của mirror nội bộ nếu có
      ports: [{protocol: TCP, port: 443}]
```

Gotenberg hoặc ffmpeg dùng policy tương tự nhưng **không có** egress ra ngoài (chỉ DNS). Với Chrome còn phải chặn mọi
truy cập ra ngoài: HTML do plugin tạo có thể nhúng `<img src="http://169.254.169.254/...">`. Gotenberg nên chạy kèm
`--chromium-deny-list=^(?!file://).*` hoặc tương đương.

## 5. Vận hành

- Đo thời gian và lỗi của sidecar ở phía plugin (metric của plugin, log có `plugin`). Với ClamAV:
  `webkit_storage_scans_total{result="error"}` tăng nghĩa là upload đang bị từ chối (fail-closed).
- Sidecar trong cùng Pod làm tăng request/limit của mỗi replica webkit. Nên tách thành Service riêng khi việc xử lý
  nặng (video).
- Sidecar dùng chung cho mọi plugin. Mỗi plugin vẫn phải tự khai `egress`, và `secrets` riêng nếu dùng token riêng.
