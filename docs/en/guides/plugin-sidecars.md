# Plugin sidecars: ffmpeg, PDF with headless Chrome, ClamAV

A plugin runs in the core's process (level `trusted` or `isolated`). It may not exec a binary, open a raw socket or create its own
HTTP client (pluginlint blocks this). Heavy work, or work that needs an external binary, goes into a **separate container** (a sidecar in the same Pod,
or a Service of its own). The plugin calls that container through `Deps.HTTP`, a client that only allows the targets declared in `egress`.

| Task | Suggested image | Port | Called by |
|---|---|---|---|
| Video/image transcoding (ffmpeg) | your own small HTTP service around ffmpeg (e.g. `ghcr.io/<org>/ffmpeg-api`) | 8080 | the plugin, through `Deps.HTTP` |
| HTML → PDF (headless Chrome) | `gotenberg/gotenberg:8` (Chromium + LibreOffice, HTTP API) | 3000 | the plugin, through `Deps.HTTP` |
| Virus scanning (ClamAV) | `clamav/clamav:1.4` (clamd, INSTREAM protocol) | 3310 | **the core** (`storage.scan.clamav_addr`) |

ClamAV is a special case. The plugin does not call ClamAV; it only sets `PutOptions.Scan` (or `upload.Options.Scan`),
and the core streams the bytes to clamd while writing. When `storage.scan.clamav_addr` is configured and clamd does not answer, the upload
is refused (fail-closed: 503 `unavailable`). An infected file is refused with 422 `file_infected`.

## 1. Declare the egress (plugin.yaml)

Internal targets (`*.svc`, `*.svc.cluster.local`, `localhost`) may resolve to private IPs; every other target is still blocked at the
dial step (contract §8):

```yaml
capabilities:
  egress:
    - host: pdf.webkit.svc.cluster.local   # the gotenberg Service (or "localhost" for a sidecar in the same Pod)
      ports: [3000]
  secrets: [WEBKIT_PLUGIN_REPORTS_PDF_TOKEN]
  storage: {quota_mb: 2048, max_object_mb: 50}
```

Changing egress, secrets or storage changes the approval hash, so the plugin must be approved again as its `approval_mode` says.

## 2. Authentication between the plugin and the sidecar

- NetworkPolicy (section 4) is the first layer: only webkit Pods can reach the sidecar.
- The second layer is a static token. Put the same value in a Secret for the sidecar (an env variable of the image, or a reverse proxy
  in front of it) and for the plugin (`WEBKIT_PLUGIN_<ID>_PDF_TOKEN`, read through `Deps.Secrets`). The plugin sends
  `Authorization: Bearer <token>`. If the sidecar has no authentication of its own (Gotenberg, ffmpeg-api), put it behind a small proxy that checks
  the header, or turn on `--api-basic-auth` in Gotenberg 8.
- Use a sidecar in the same Pod (`localhost`) when the data must not leave the Pod. In that case bind the sidecar to `127.0.0.1`, not
  to `0.0.0.0`.
- The result (PDF, video) is untrusted input. Store it with `Deps.Storage.Put` (size-limited; virus-scanned
  if needed), and do not serve it straight to the browser.

```go
req, _ := http.NewRequestWithContext(ctx, http.MethodPost, "http://pdf.webkit.svc.cluster.local:3000/forms/chromium/convert/html", body)
tok, _ := m.deps.Secrets.Get("WEBKIT_PLUGIN_REPORTS_PDF_TOKEN")
req.Header.Set("Authorization", "Bearer "+tok)
resp, err := m.deps.HTTP.Do(req) // egress allowlist + SSRF protection
// ...
_, err = m.deps.Storage.Put(ctx, "reports/"+id+".pdf", io.LimitReader(resp.Body, 50<<20+1), module.PutOptions{ContentType: "application/pdf"})
```

Combine this with `platform/twophase` when the sidecar call sits between two database writes: the row is pending, call the
sidecar and Put, then committed. See module-authoring.md › "Consistency across several steps".

## 3. Helm values

The chart `deploy/helm/webkit` already has the core's part:

```yaml
config:
  limits:
    upload_max_mb: 50                 # multipart body ceiling of every route (>= the largest max_object_mb of any plugin)
  storage:
    backend: s3                       # db (default) | s3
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
  appKeys:                            # add 2 keys to the Secret secrets.existingSecret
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
  extraEgress:                        # a sidecar run as a Service (Gotenberg)
    - to:
        - podSelector: {matchLabels: {app.kubernetes.io/name: gotenberg}}
      ports: [{protocol: TCP, port: 3000}]
```

ClamAV and Gotenberg are Deployments/Services of their own. A minimal example for ClamAV (signatures are updated by the freshclam
in the image; it needs egress to `database.clamav.net` or an internal mirror):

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
            # Must be larger than storage.max_object_mb (50 here). See "Required clamd configuration" below.
            - {name: CLAMD_CONF_StreamMaxLength, value: "110M"}
            - {name: CLAMD_CONF_MaxFileSize, value: "110M"}
            - {name: CLAMD_CONF_MaxScanSize, value: "400M"}       # total unpacked data scanned per file
            - {name: CLAMD_CONF_AlertExceedsMax, value: "yes"}    # over a limit = FOUND, not OK
            - {name: CLAMD_CONF_AlertEncrypted, value: "yes"}     # password-protected archive/PDF = FOUND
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

### Required clamd configuration

The core only sees clamd's answer: `OK` or `FOUND`. With its default configuration clamd answers **`OK` even for files it
did not scan completely**: anything beyond `MaxFileSize`, `MaxScanSize`, `MaxFiles` or `MaxRecursion` is skipped, and password-protected
archives cannot be opened. An attacker only has to pad the file past a limit, nest zip layers or set a password to get past
the scan. The core cannot detect this, so its fail-closed behavior does not cover it.

| `clamd.conf` parameter | Value | Why |
|---|---|---|
| `AlertExceedsMax` | `yes` | Going over a scan limit reports `Heuristics.Limits.Exceeded.*` (FOUND), and the upload is refused with 422 `file_infected` |
| `AlertEncrypted` | `yes` | An encrypted archive/document reports `Heuristics.Encrypted.*` (FOUND) |
| `StreamMaxLength` | larger than `storage.max_object_mb` | If smaller, clamd cuts the stream and a valid upload is refused with 503 |
| `MaxFileSize` | at least `StreamMaxLength` | If smaller, large files are not scanned |
| `MaxScanSize` | larger than `MaxFileSize` (e.g. 4 times) | An archive unpacks to more than its own size |

The `clamav/clamav` image takes parameters as `CLAMD_CONF_<Name>` variables. If you build your own image, write them in `clamd.conf`.

After deploying, check with a password-protected zip file: the upload must return 422 `file_infected`. If the business must
accept encrypted files, set `AlertEncrypted no` and record the risk: those files are stored **without ever being scanned**.

## 4. NetworkPolicy on the sidecar side

Only webkit Pods may call in. The sidecar may not call out, except for ClamAV's freshclam:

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
    - to: [{ipBlock: {cidr: 0.0.0.0/0}}]      # freshclam; use the CIDR of an internal mirror if you have one
      ports: [{protocol: TCP, port: 443}]
```

Gotenberg and ffmpeg use a similar policy but with **no** outbound egress (DNS only). Chrome must also be kept from
reaching out: HTML produced by a plugin can embed `<img src="http://169.254.169.254/...">`. Run Gotenberg with
`--chromium-deny-list=^(?!file://).*` or an equivalent.

## 5. Operations

- Measure the sidecar's latency and errors on the plugin side (the plugin's metrics, logs with `plugin`). For ClamAV:
  a growing `webkit_storage_scans_total{result="error"}` means uploads are being refused (fail-closed).
- A sidecar in the same Pod raises the requests/limits of every webkit replica. Use a separate Service for heavy
  work (video).
- A sidecar is shared by all plugins. Each plugin still declares its own `egress`, and its own `secrets` if it uses its own token.
