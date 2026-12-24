# Kế hoạch Triển khai Chi tiết: `plugins/webhooks` (Outbound & Inbound Webhooks)

> **Trạng thái:** Ready for Agent Execution (Wave T)  
> **Đối tượng sử dụng:** Bản đặc tả kỹ thuật đầy đủ để giao trực tiếp cho các agent triển khai (Backend, Sidecar Relay, Frontend, E2E) mà không cần hỏi lại yêu cầu nghiệp vụ.  
> **Tiền đề:** Hoàn tất/ổn định đợt R (`docs/DECISIONS.md` — 3 mức cách ly, `DatasetProvider`, `Storage`) trước khi khởi chạy Wave T.

---

## 1. Mục tiêu & Yêu cầu đã chốt

Xây dựng plugin **`webhooks`** (`plugins/webhooks/`) cung cấp hạ tầng tích hợp sự kiện hai chiều chuẩn production cho Webkit (tham khảo **Svix / Standard Webhooks / GitHub Webhooks**), cho phép kết nối Webkit với Slack, Microsoft Teams, PagerDuty, Jira, n8n, Jenkins/GitLab CI và các hệ thống nội bộ/khách hàng:

1. **Outbound Webhooks (Gửi sự kiện từ Webkit ra ngoài)**:
   - Lắng nghe sự kiện từ Event Bus lõi Webkit (`Deps.Events` / `events_subscribe`) — bao gồm cả core (`iam.*`, `auth.*`, `rbac.*`) và các plugin (`inventory.*`, `ansible.*`, `ipam.*`, `reports.*`, `ai_mcp.*`).
   - Hỗ trợ lọc theo **event type pattern** (VD: `ansible.job.failed`, `ipam.subnet.*`, `inventory.resource.*`), theo **scope (`scope_id`)** và **payload filter** đơn giản (VD: `env == "prod"`).
   - Ký số chuẩn **Standard Webhooks (HMAC-SHA256)** với 3 header chuẩn: `webhook-id`, `webhook-timestamp`, `webhook-signature` (`v1,<base64>`), hỗ trợ **Zero-downtime Secret Rotation** (ký song song bằng cả `primary_secret` và `previous_secret` trong cửa sổ chuyển tiếp 24h).
   - **Delivery Engine bền bỉ**: Transactional outbox + Worker hàng đợi (`Deps.Jobs`), Exponential Backoff + Jitter (tối đa 8 lần thử trong ~24h), **Dead Letter Queue (DLQ)**, nút **Replay 1 delivery / Replay hàng loạt DLQ**, nút **Send Test Event**, và **Auto-Disable Circuit Breaker** khi endpoint lỗi liên tiếp quá ngưỡng (VD 50 lần lỗi liên tiếp trong 24h → tự chuyển `paused_failing` + gửi `Deps.Notify` cho admin).
   - **Template biến đổi Payload (Presets)**: Hỗ trợ `raw` (JSON chuẩn Webkit), `slack` (Block Kit), `teams` (Adaptive Card), `pagerduty` (Events API v2), `telegram` — render an toàn bằng Go `text/template` whitelist hàm (không gọi hàm nguy hiểm).
2. **Inbound Webhooks (Nhận sự kiện từ bên ngoài vào Webkit)**:
   - Tạo Endpoint nhận sự kiện có URL bí mật (`/api/v1/webhooks/in/{source_key}` — `public_routes` được bảo vệ bằng chữ ký HMAC / Bearer / GitHub `X-Hub-Signature-256` / GitLab `X-Gitlab-Token` / Prometheus Alertmanager).
   - **Chống Replay Attack**: Kiểm tra timestamp lệch tối đa ±5 phút + chống trùng `delivery_id` (`UNIQUE` trong 24h).
   - Verify xong chỉ ghi nhanh vào `webhooks.inbound_events` (trả `202 Accepted` < 50ms) rồi phát sự kiện chuẩn hóa `webhooks.inbound.received` vào Event Bus để các plugin khác (như `ansible` tự chạy playbook, `ipam` cập nhật trạng thái, hoặc gửi `Deps.Notify`) xử lý bất đồng bộ.
3. **SSRF & Egress Isolation theo đúng triết lý Webkit**:
   - Webkit lõi (`go/internal/platform/pluginiso/builder.go`) chỉ cho phép `Deps.HTTP` gọi tới DNS host cố định trong `capabilities.egress` (không cho phép wildcard `*`).
   - Do đó hỗ trợ **2 chế độ gửi Outbound** (cấu hình trong `webkit.yaml` → `modules.webhooks.delivery_mode`):
     - **`direct` (Mặc định đơn giản — không cần thêm container)**: Dùng thẳng `Deps.HTTP` của Webkit cho các domain cố định đã khai trong `plugin.yaml` (`capabilities.egress`, VD `hooks.slack.com`, `*.pagerduty.com`, `*.company.com`).
     - **`relay` (Khuyến nghị Production cho URL động do Admin cấu hình trên UI)**: Đẩy qua sidecar siêu nhẹ `tools/webhook-relay` (chạy trên subnet egress riêng, `plugins/webhooks` chỉ khai `egress: [{host: webhook-relay.internal, ports: [8082]}]`). Sidecar thực hiện **SSRF-Safe Dialer** (chặn RFC1918, loopback, link-local, `169.254.169.254`, IPv6 ULA/fe80::, DNS rebinding check ngay tại `DialContext`, cấm HTTP redirect, giới hạn response 64 KB, timeout 10s).
4. **Nhật ký, Lưu vết & Bảo mật**:
   - Lưu đầy đủ lịch sử `deliveries` & `delivery_attempts` (HTTP status, latency ms, request headers đã ẩn secret, response body cắt gọn tối đa 4 KB), retention tự động 30 ngày.
   - Secret của mọi endpoint (outbound & inbound) lưu mã hóa **AES-256-GCM** bằng master key `WEBKIT_PLUGIN_WEBHOOKS_MASTER_KEY`.
   - RBAC chi tiết + Audit đầy đủ (`Deps.Audit`) + `DatasetProvider` để dashboard lõi truy vấn.

---

## 2. Quy chuẩn & Ràng buộc bắt buộc của Webkit

| Quy chuẩn | Yêu cầu áp dụng cho `plugins/webhooks` |
|---|---|
| **Isolation** | `isolation: isolated`, `tier: standard`, `approval_mode: git`. DB role riêng `webkit_plugin_webhooks`, schema riêng `webhooks` và `webhooks_api`. |
| **Plugin ID** | `id: webhooks` (khớp `^[a-z][a-z0-9_]{1,30}$`), đặt tại `plugins/webhooks/`. |
| **Cấm trong Go backend** | Không dùng `http.DefaultClient` hay `&http.Client{}` tự tạo (phải dùng `Deps.HTTP`); không `go` trần (dùng `Deps.Go`); không đọc `os.Getenv` trực tiếp (dùng `Deps.Secrets`); không import `go/internal/...`. |
| **Public Route cho Inbound** | Chỉ duy nhất `POST /webhooks/in/{source_key}` được khai trong `capabilities.public_routes` với `reason` rõ ràng; bắt buộc rate limit riêng theo `source_key` + IP và verify signature trước khi parse body sâu. |
| **Bảo vệ Body & Memory** | Inbound payload tối đa **256 KB** (`http.MaxBytesReader`). Outbound response từ đích đọc tối đa **4 KB** để lưu log (xả bỏ phần dư). |
| **OpenAPI & FE** | `plugins/webhooks/api/webhooks.openapi.yaml` đạt Spectral 0 lỗi, có `x-changelog`. Bundle gzip core `web` vẫn ≤ **152 KB** (plugin lazy-load). |

---

## 3. Kiến trúc hệ thống & Luồng nghiệp vụ chuẩn

### 3.1. Sơ đồ kiến trúc tổng thể

```
┌──────────────────────────────────────────────────────────────────────────┐
│                         WEBKIT CORE & PLUGINS                            │
│   iam.* / auth.* / inventory.* / ansible.* / ipam.* / ai_mcp.*           │
│                              │ Deps.Events.Publish (transactional)       │
│                              ▼                                           │
│                    Core Event Bus (At-least-once)                        │
└──────────────────────────────┬───────────────────────────────────────────┘
                               │ EventSubscription (BatchHandler)
                               ▼
┌──────────────────────────────────────────────────────────────────────────┐
│                 plugins/webhooks (isolation: isolated)                   │
│                                                                          │
│  [1. Event Matcher]                                                      │
│   • Lọc endpoint enabled theo event_type + scope_id + payload_filter     │
│   • Tạo row webhooks.deliveries (dedup key = endpoint_id + event_id)     │
│   • Enqueue job webhooks.deliver trong cùng transaction                  │
│                                                                          │
│  [2. Delivery Worker (Deps.Jobs)]                                        │
│   • Render payload (raw/slack/teams/pagerduty/telegram)                  │
│   • Giải mã signing_secret (AES-256-GCM) → ký Standard Webhooks HMAC     │
│   • Gửi qua Deps.HTTP (direct mode HOẶC relay mode)                      │
│   • Ghi delivery_attempts → backoff retry HOẶC đẩy DLQ / auto-pause      │
│                                                                          │
│  [3. Inbound Receiver (POST /api/v1/webhooks/in/{source_key})]           │
│   • MaxBytes 256KB → verify HMAC/Token + timestamp ±5m + dedup           │
│   • Lưu webhooks.inbound_events → Publish webhooks.inbound.received      │
│   • Trả 202 Accepted ngay                                                │
└──────────────────────────────┬───────────────────────────────────────────┘
                               │ (Nếu delivery_mode: relay)
                               │ Deps.HTTP → Internal Bearer + TLS
                               ▼
┌──────────────────────────────────────────────────────────────────────────┐
│           tools/webhook-relay (Sidecar Go nhẹ — Subnet Egress riêng)     │
│  • SSRF-Safe Dialer: resolve DNS → kiểm mọi IP không thuộc private/meta  │
│  • Pin IP đã kiểm tra khi dial (chống DNS Rebinding)                     │
│  • CheckRedirect: CẤM redirect (trả thẳng 3xx về để log)                 │
│  • Timeout 10s, đọc tối đa 4 KB response body                            │
└──────────────────────────────┬───────────────────────────────────────────┘
                               │ HTTPS (TLS 1.2+, không follow redirect)
                               ▼
                 Slack / Teams / PagerDuty / Jira / Custom HTTPS
```

### 3.2. Chuẩn chữ ký Outbound (Standard Webhooks v1)
- Headers gửi đi:
  - `Content-Type: application/json; charset=utf-8`
  - `User-Agent: Webkit-Webhooks/1.0`
  - `webhook-id: msg_<uuid>` (giữ nguyên qua các lần retry để receiver idempotency)
  - `webhook-timestamp: <unix_seconds>` (cập nhật mỗi lần attempt)
  - `webhook-signature: v1,<base64(HMAC-SHA256(secret, "<id>.<timestamp>.<raw_body>"))>`
  - Khi đang trong cửa sổ **Secret Rotation** (`previous_secret_expires_at > now()`), header gửi cả hai chữ ký cách nhau bởi dấu cách: `v1,<sig_new> v1,<sig_old>`.
- Hỗ trợ thêm `custom_headers` (encrypted JSONB) nhưng **cấm ghi đè** các header nhạy cảm (`Host`, `Content-Length`, `Transfer-Encoding`, `webhook-*`).

### 3.3. Lịch Retry, DLQ & Circuit Breaker
- **Phân loại kết quả**:
  - `2xx` → `succeeded` (xong).
  - `408`, `429` (tôn trọng `Retry-After` giới hạn tối đa 15 phút), `5xx`, lỗi mạng/timeout → `retrying`.
  - `3xx`, `400`, `401`, `403`, `404`, `410`, `422` → lỗi vĩnh viễn (không retry) → `failed_permanent` (đẩy thẳng DLQ để admin xem và Replay sau khi sửa).
- **Lịch Exponential Backoff (+10% jitter)**: `15s` → `1m` → `5m` → `15m` → `1h` → `3h` → `6h` → `12h` (tổng 8 lần thử). Hết lần thứ 8 → `dlq`.
- **Circuit Breaker tự động**: Mỗi endpoint có bộ đếm `consecutive_failures`. Khi đạt ngưỡng cấu hình (mặc định `50`) → tự động đổi `status = 'paused_failing'`, gửi `Deps.Notify` (`webhooks.endpoint_paused`) cho người tạo/Admin và ghi Audit `webhooks.endpoint_auto_paused`.

### 3.4. Chế độ `relay` vs `direct` & Chính sách Domain Allowlist/Denylist
- Admin có thể cấu hình thêm Settings (`webhooks.allowed_domains`, `webhooks.blocked_domains`, `webhooks.allow_http_dev=false`) để siết chỉ cho gửi ra domain công ty/đối tác được duyệt ngay cả khi chạy `relay` mode.
- **Tuyệt đối không cho phép `http://`** ở production (chỉ chấp nhận `https://` với TLS certificate hợp lệ).

---

## 4. Manifest chuẩn (`plugins/webhooks/plugin.yaml`)

> Đã kiểm tra khớp 100% với `tools/webkit-plugin/plugin.schema.json`.

```yaml
id: webhooks
name:
  vi: Webhooks & Tích hợp sự kiện
  en: Webhooks & Event Integrations
description:
  vi: Gửi sự kiện hệ thống ra ngoài có ký HMAC, retry, DLQ và nhận webhook đầu vào an toàn
  en: Reliable outbound webhooks with HMAC signing, retries, DLQ, and verified inbound webhook ingestion
version: 1.0.0
webkit_compat: ">=1.0.0 <2.0.0"
default_enabled: true
can_disable: true
requires: []

backend:
  package: github.com/hieunyit/webkit/plugins/webhooks/backend
  constructor: New
frontend:
  entry: frontend/index.ts
openapi: api/webhooks.openapi.yaml

provides_services:
  - webhooks.dispatcher

dependencies:
  - github.com/go-chi/chi/v5
  - github.com/google/uuid
  - github.com/jackc/pgx/v5

isolation: isolated
approval_mode: git
tier: standard
limits:
  timeout: 15s
  db_pool: 6
  job_workers: 4

capabilities:
  routes:
    - /webhooks
  public_routes:
    - method: POST
      path: /webhooks/in/{source_key}
      reason: "External systems (GitHub, GitLab, Alertmanager, SaaS) push signed inbound webhooks; verified by HMAC/token per source"
  resources:
    - webhook_endpoint
    - webhook_inbound
  permissions:
    - "webhooks:*"
  audit_actions:
    - "webhooks.*"
  events_publish:
    - "webhooks.delivery.*"
    - "webhooks.inbound.received"
    - "webhooks.endpoint.*"
  events_subscribe:
    - "*"
  jobs:
    - webhooks.deliver
    - webhooks.retention
  core_read:
    - users_public
  core_references:
    - users
  egress:
    - host: webhook-relay.internal
      ports: [8082]
    - host: hooks.slack.com
      ports: [443]
  secrets:
    - WEBKIT_PLUGIN_WEBHOOKS_MASTER_KEY
    - WEBKIT_PLUGIN_WEBHOOKS_RELAY_TOKEN
  notify: true
  search: true
  saved_filters:
    - webhook_deliveries
  settings:
    - "webhooks.*"
  slots:
    - home.widgets
  datasets:
    - webhooks.deliveries
  exports:
    - delivery_stats
```

---

## 5. Schema Cơ sở dữ liệu (`plugins/webhooks/backend/migrations/`)

File migration chính `202612240001_init.sql` (schema `webhooks`, owned by `webkit_plugin_webhooks`):

```sql
-- +goose Up

-- 1. Outbound Webhook Endpoints
CREATE TABLE webhooks.endpoints (
    id                           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    name                         text NOT NULL CHECK (char_length(name) BETWEEN 1 AND 120),
    description                  text NOT NULL DEFAULT '',
    url                          text NOT NULL CHECK (url ~ '^https?://'),
    scope_id                     uuid NULL,                      -- NULL = toàn hệ thống; có UUID = chỉ nhận event của customer/scope này
    event_patterns               text[] NOT NULL CHECK (cardinality(event_patterns) >= 1), -- VD: {'ansible.job.failed','ipam.subnet.*'}
    payload_filter               jsonb NOT NULL DEFAULT '{}'::jsonb, -- Khớp các field phẳng trong event.data (VD: {"env":"prod"})
    payload_template             text NOT NULL DEFAULT 'raw' CHECK (payload_template IN ('raw','slack','teams','pagerduty','telegram','custom')),
    custom_template              text NOT NULL DEFAULT '',       -- Chỉ dùng khi payload_template = 'custom' (tối đa 8KB)
    signing_secret_enc           bytea NOT NULL,                 -- AES-256-GCM (whsec_...)
    previous_secret_enc          bytea NULL,                     -- Hỗ trợ zero-downtime secret rotation
    previous_secret_expires_at   timestamptz NULL,
    custom_headers_enc           bytea NULL,                     -- AES-256-GCM JSON map[string]string
    status                       text NOT NULL DEFAULT 'enabled' CHECK (status IN ('enabled','disabled','paused_failing')),
    timeout_ms                   int NOT NULL DEFAULT 10000 CHECK (timeout_ms BETWEEN 1000 AND 30000),
    max_attempts                 int NOT NULL DEFAULT 8 CHECK (max_attempts BETWEEN 1 AND 12),
    consecutive_failures         int NOT NULL DEFAULT 0,
    pause_after_failures         int NOT NULL DEFAULT 50 CHECK (pause_after_failures BETWEEN 5 AND 500),
    last_delivery_at             timestamptz NULL,
    last_status_code             int NULL,
    created_by                   uuid NULL REFERENCES core.users(id) ON DELETE SET NULL,
    created_at                   timestamptz NOT NULL DEFAULT now(),
    updated_at                   timestamptz NOT NULL DEFAULT now(),
    etag                         text NOT NULL DEFAULT gen_random_uuid()::text
);
CREATE INDEX idx_webhooks_endpoints_status ON webhooks.endpoints (status) WHERE status = 'enabled';
CREATE INDEX idx_webhooks_endpoints_scope ON webhooks.endpoints (scope_id) WHERE scope_id IS NOT NULL;

-- 2. Outbound Deliveries (1 bản ghi cho mỗi cặp endpoint x event)
CREATE TABLE webhooks.deliveries (
    id                uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    message_id        text NOT NULL UNIQUE,                      -- 'msg_<uuid>' dùng làm webhook-id
    endpoint_id       uuid NOT NULL REFERENCES webhooks.endpoints(id) ON DELETE CASCADE,
    event_id          uuid NOT NULL,                             -- ID event nguồn (hoặc UUID tự sinh nếu test)
    event_type        text NOT NULL,
    scope_id          uuid NULL,
    is_test           boolean NOT NULL DEFAULT false,
    payload_json      jsonb NOT NULL,                            -- Payload đã lọc nhạy cảm
    status            text NOT NULL DEFAULT 'pending'
                      CHECK (status IN ('pending','retrying','succeeded','failed_permanent','dlq','cancelled')),
    attempt_count     int NOT NULL DEFAULT 0,
    max_attempts      int NOT NULL DEFAULT 8,
    next_attempt_at   timestamptz NULL,
    last_http_status  int NULL,
    last_error        text NOT NULL DEFAULT '',
    last_duration_ms  int NULL,
    completed_at      timestamptz NULL,
    created_at        timestamptz NOT NULL DEFAULT now(),
    UNIQUE (endpoint_id, event_id)
);
CREATE INDEX idx_webhooks_deliveries_ep_created ON webhooks.deliveries (endpoint_id, created_at DESC, id DESC);
CREATE INDEX idx_webhooks_deliveries_status_next ON webhooks.deliveries (status, next_attempt_at)
    WHERE status IN ('pending','retrying');
CREATE INDEX idx_webhooks_deliveries_dlq ON webhooks.deliveries (created_at DESC)
    WHERE status IN ('dlq','failed_permanent');

-- 3. Chi tiết từng lần gửi (Delivery Attempts)
CREATE TABLE webhooks.delivery_attempts (
    id                uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    delivery_id       uuid NOT NULL REFERENCES webhooks.deliveries(id) ON DELETE CASCADE,
    attempt_no        int NOT NULL,
    request_url       text NOT NULL,
    request_headers   jsonb NOT NULL DEFAULT '{}'::jsonb,        -- Đã ẩn custom secret header
    http_status       int NULL,
    response_headers  jsonb NOT NULL DEFAULT '{}'::jsonb,
    response_body     text NOT NULL DEFAULT '',                  -- Cắt tối đa 4096 bytes
    error_code        text NOT NULL DEFAULT '',                  -- timeout | dns_blocked | ssrf_blocked | tls_error | conn_refused | http_error
    error_message     text NOT NULL DEFAULT '',
    duration_ms       int NOT NULL DEFAULT 0,
    attempted_at      timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX idx_webhooks_attempts_delivery ON webhooks.delivery_attempts (delivery_id, attempt_no ASC);

-- 4. Inbound Webhook Sources
CREATE TABLE webhooks.inbound_sources (
    id                 uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    name               text NOT NULL CHECK (char_length(name) BETWEEN 1 AND 120),
    source_key         text NOT NULL UNIQUE CHECK (source_key ~ '^[a-z0-9_-]{12,64}$'),
    provider           text NOT NULL DEFAULT 'generic_hmac'
                       CHECK (provider IN ('generic_hmac','standard_webhooks','github','gitlab','alertmanager','bearer')),
    signing_secret_enc bytea NOT NULL,                           -- AES-256-GCM
    signature_header   text NOT NULL DEFAULT 'X-Webhook-Signature-256',
    timestamp_header   text NOT NULL DEFAULT '',                 -- Nếu đặt → kiểm tra ±300s
    idempotency_header text NOT NULL DEFAULT '',                 -- VD: X-GitHub-Delivery
    allowed_cidrs      cidr[] NOT NULL DEFAULT '{}',             -- Tùy chọn khóa IP nguồn
    target_event_type  text NOT NULL DEFAULT 'webhooks.inbound.received',
    scope_id           uuid NULL,
    status             text NOT NULL DEFAULT 'enabled' CHECK (status IN ('enabled','disabled')),
    last_received_at   timestamptz NULL,
    received_count     bigint NOT NULL DEFAULT 0,
    created_by         uuid NULL REFERENCES core.users(id) ON DELETE SET NULL,
    created_at         timestamptz NOT NULL DEFAULT now(),
    updated_at         timestamptz NOT NULL DEFAULT now(),
    etag               text NOT NULL DEFAULT gen_random_uuid()::text
);

-- 5. Inbound Events Log (kèm chống replay)
CREATE TABLE webhooks.inbound_events (
    id                uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    source_id         uuid NOT NULL REFERENCES webhooks.inbound_sources(id) ON DELETE CASCADE,
    external_id       text NULL,                                 -- Từ idempotency_header (chống replay)
    source_ip         inet NOT NULL,
    headers_redacted  jsonb NOT NULL DEFAULT '{}'::jsonb,
    payload_json      jsonb NOT NULL,
    verified          boolean NOT NULL DEFAULT true,
    reject_reason     text NOT NULL DEFAULT '',
    received_at       timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX idx_webhooks_inbound_dedup ON webhooks.inbound_events (source_id, external_id)
    WHERE external_id IS NOT NULL AND external_id <> '';
CREATE INDEX idx_webhooks_inbound_src_time ON webhooks.inbound_events (source_id, received_at DESC, id DESC);

-- 6. Exported view cho plugins khác / báo cáo (webhooks_api)
CREATE VIEW webhooks_api.delivery_stats WITH (security_barrier) AS
    SELECT
        e.id AS endpoint_id,
        e.scope_id,
        date_trunc('hour', d.created_at) AS hour_bucket,
        d.status,
        count(*)::bigint AS total,
        avg(d.last_duration_ms)::int AS avg_duration_ms
    FROM webhooks.deliveries d
    JOIN webhooks.endpoints e ON e.id = d.endpoint_id
    GROUP BY e.id, e.scope_id, date_trunc('hour', d.created_at), d.status;
```

---

## 6. Đặc tả API REST (OpenAPI 3.1) & Hợp đồng Sidecar Relay

### 6.1. REST API (`plugins/webhooks/api/webhooks.openapi.yaml`)

| Nhóm | Method & Path | Quyền | Ghi chú |
|---|---|---|---|
| **Catalog** | `GET /webhooks/event-types` | `webhooks:read` | Danh sách event type đã đăng ký trong hệ thống + sample payload |
| **Outbound Endpoints** | `GET /webhooks/endpoints` | `webhooks:read` | Cursor pagination, filter `status`, `scope_id`, `q` |
| | `POST /webhooks/endpoints` | `webhooks:write` | Tạo endpoint; trả về `signing_secret` (`whsec_...`) **duy nhất 1 lần** |
| | `GET /webhooks/endpoints/{id}` | `webhooks:read` | Không bao giờ trả plaintext secret |
| | `PATCH /webhooks/endpoints/{id}` | `webhooks:write` | `If-Match` ETag; đổi URL/event/template/status |
| | `DELETE /webhooks/endpoints/{id}` | `webhooks:delete` | Xóa endpoint + deliveries |
| | `POST /webhooks/endpoints/{id}:rotate-secret` | `webhooks:secret_rotate` | Yêu cầu **MFA (`elevated`)**; giữ `previous_secret` 24h |
| | `POST /webhooks/endpoints/{id}:test` | `webhooks:write` | Gửi 1 event thử (`webhooks.test.ping`), trả ngay kết quả attempt |
| | `POST /webhooks/endpoints/{id}:resume` | `webhooks:write` | Reset `consecutive_failures = 0`, đổi từ `paused_failing` → `enabled` |
| **Deliveries & DLQ** | `GET /webhooks/deliveries` | `webhooks:read` | Filter `endpoint_id`, `status`, `event_type`, `from`, `to` |
| | `GET /webhooks/deliveries/{id}` | `webhooks:read` | Chi tiết payload + toàn bộ `attempts[]` |
| | `POST /webhooks/deliveries/{id}:replay` | `webhooks:replay` | `Idempotency-Key`; tạo delivery mới từ payload cũ |
| | `POST /webhooks/deliveries:replay-dlq` | `webhooks:replay` | Replay hàng loạt tối đa 100 delivery đang ở `dlq`/`failed_permanent` |
| **Inbound Sources** | `GET /webhooks/inbound` | `webhooks:read` | Danh sách nguồn nhận webhook |
| | `POST /webhooks/inbound` | `webhooks:write` | Tạo nguồn, sinh `source_key` + `signing_secret` (trả 1 lần) |
| | `PATCH /webhooks/inbound/{id}` | `webhooks:write` | `If-Match` ETag |
| | `DELETE /webhooks/inbound/{id}` | `webhooks:delete` | Xóa nguồn |
| | `POST /webhooks/inbound/{id}:rotate-secret` | `webhooks:secret_rotate` | Yêu cầu **MFA (`elevated`)** |
| | `GET /webhooks/inbound/{id}/events` | `webhooks:read` | Lịch sử các request inbound đã nhận (hoặc bị từ chối) |
| **Public Ingest** | `POST /webhooks/in/{source_key}` | **Public (Signed)** | Verify chữ ký + timestamp + CIDR → trả `202 Accepted` |

### 6.2. Hợp đồng nội bộ Sidecar `tools/webhook-relay`
- Endpoint duy nhất: `POST http://webhook-relay.internal:8082/v1/dispatch`
- Header xác thực: `Authorization: Bearer <WEBKIT_PLUGIN_WEBHOOKS_RELAY_TOKEN>`
- Request JSON:
  ```json
  {
    "url": "https://partner.example.com/hook",
    "headers": { "Content-Type": "application/json", "webhook-id": "msg_...", "webhook-timestamp": "1765550000", "webhook-signature": "v1,..." },
    "body_base64": "...",
    "timeout_ms": 10000,
    "allow_http": false
  }
  ```
- Response JSON:
  ```json
  {
    "http_status": 200,
    "response_headers": { "content-type": "application/json" },
    "response_body": "{\"ok\":true}",
    "duration_ms": 142,
    "error_code": "",
    "error_message": ""
  }
  ```
- **Chặn SSRF cứng ở `webhook-relay`**:
  1. Chỉ chấp nhận scheme `https` (trừ khi biến môi trường dev `RELAY_ALLOW_HTTP=true`).
  2. Resolve DNS → kiểm tra **mọi IP trả về** qua `netip.Addr`: cấm `IsLoopback()`, `IsPrivate()`, `IsLinkLocalUnicast()`, `IsLinkLocalMulticast()`, `IsMulticast()`, `IsUnspecified()`, CGNAT `100.64.0.0/10`, AWS/GCP/Azure metadata `169.254.169.254/32`, `fd00:ec2::254/128`, IPv4-mapped IPv6 `::ffff:127.0.0.1`.
  3. Dial thẳng vào **IP đã kiểm tra** (không resolve DNS lần 2 → miễn nhiễm DNS Rebinding) và đặt `TLSConfig.ServerName = originalHost`.
  4. `CheckRedirect`: trả `http.ErrUseLastResponse` (không follow redirect sang địa chỉ khác).

---

## 7. Ma trận RBAC & Audit Actions (AUD-04 Allowlist)

### 7.1. Quyền RBAC (5 quyền gọn, rõ)

| Mã quyền | Mô tả | Viewer | Editor | Owner |
|---|---|:---:|:---:|:---:|
| `webhooks:read` | Xem endpoints, deliveries, attempts, inbound logs | ✓ | ✓ | ✓ |
| `webhooks:write` | Tạo/sửa endpoint, inbound source, gửi test, resume | — | ✓ | ✓ |
| `webhooks:replay` | Replay delivery / DLQ | — | ✓ | ✓ |
| `webhooks:secret_rotate` | Xoay vòng signing secret (bắt buộc MFA `elevated`) | — | — | ✓ |
| `webhooks:delete` | Xóa endpoint / inbound source | — | — | ✓ |

### 7.2. Audit Actions (`webhooks.*`)
- `webhooks.endpoint_created`, `webhooks.endpoint_updated`, `webhooks.endpoint_deleted`, `webhooks.endpoint_secret_rotated`, `webhooks.endpoint_auto_paused`, `webhooks.endpoint_resumed`
- `webhooks.delivery_replayed`, `webhooks.dlq_replayed`
- `webhooks.inbound_created`, `webhooks.inbound_updated`, `webhooks.inbound_deleted`, `webhooks.inbound_secret_rotated`, `webhooks.inbound_rejected` (ghi có rate-limit chống spam audit)

---

## 8. Security Checklist Bắt buộc

1. **Chống SSRF hai lớp**: Validate URL lúc tạo/sửa endpoint + kiểm tra lại IP lúc Dial (chống DNS Rebinding) + cấm HTTP redirect.
2. **Chống lộ Secret**: `signing_secret` và `custom_headers` chỉ hiển thị 1 lần lúc tạo/rotate; lưu DB bằng AES-256-GCM với nonce ngẫu nhiên 12 bytes; log `request_headers` luôn thay giá trị của `Authorization`, `X-Api-Key`, `Cookie`, custom headers thành `***REDACTED***`.
3. **Chống lộ PII/Secret trong Payload Outbound**: Tự động lọc bỏ các trường nhạy cảm (`password`, `secret`, `token`, `private_key`, `vault_pass`) trước khi lưu vào `webhooks.deliveries.payload_json` và trước khi gửi ra ngoài.
4. **Chống Loop Vô Hạn**: Event matcher **tuyệt đối bỏ qua** các event có prefix `webhooks.delivery.*` và `webhooks.endpoint.*` để tránh webhook kích hoạt chính nó thành bão sự kiện.
5. **Chống Replay & Timing Attack ở Inbound**: So sánh HMAC bằng `hmac.Equal` (constant-time), kiểm tra `|now - timestamp| <= 300s`, dedup theo `(source_id, external_id)`, giới hạn body `256 KB`, rate limit theo `source_key` (mặc định 120 req/phút).
6. **Chống Template Injection**: `custom_template` chạy bằng `text/template` với `FuncMap` chỉ gồm hàm chuỗi cơ bản (`upper`, `lower`, `truncate`, `json`), timeout thực thi ngắn và giới hạn output tối đa `64 KB`.
7. **Scope Isolation**: Endpoint có `scope_id != NULL` chỉ bao giờ nhận được event có đúng `scope_id` đó; user có scope khách hàng A không thể tạo endpoint `scope_id = NULL` (toàn hệ thống).

---

## 9. Đặc tả Giao diện Frontend (`plugins/webhooks/frontend/`)

Tuân thủ chuẩn **Webkit UI Templates** (`HubPage` / `ListPage` / `DetailPage`, `PageHeader`, `DataTable`, `FilterBar`, `ConfirmDialog`, `i18n` `vi` + `en`, không hardcode màu):

1. **Route chính `/webhooks` (`HubPage` 3 tab)**:
   - **Tab 1 — Outbound Endpoints**: Bảng endpoint (tên, URL rút gọn, mẫu event badges, preset Slack/Teams/Raw, trạng thái `enabled`/`disabled`/`paused_failing`, tỉ lệ thành công 24h, lần gửi gần nhất). Nút **Tạo Endpoint**, **Test Ping**, **Rotate Secret** (popup hiện secret 1 lần có nút Copy), **Resume** nếu đang bị auto-pause.
   - **Tab 2 — Delivery Logs & DLQ**: Bảng lịch sử gửi có bộ lọc nhanh (`All` / `Succeeded` / `Retrying` / `DLQ & Failed`), tìm theo `event_type` / `endpoint_id`, nút **Replay Selected** & **Replay All DLQ**. Bấm 1 dòng mở **Delivery Inspector Drawer**: xem JSON payload đẹp, timeline từng `attempt` (status code, latency, request headers đã che secret, response body) và nút **Replay**.
   - **Tab 3 — Inbound Sources**: Danh sách nguồn nhận webhook kèm nút Copy Webhook URL (`/api/v1/webhooks/in/<key>`), cấu hình provider (`GitHub`, `GitLab`, `Alertmanager`, `Standard Webhooks`, `Generic HMAC`), CIDR whitelist, xem tab lịch sử sự kiện đã nhận & lý do reject (nếu chữ ký sai).
2. **Widget `home.widgets`**: Thẻ "Webhook Health (24h)" hiển thị số delivery thành công / DLQ / endpoint đang bị tạm dừng.
3. **Snippet hướng dẫn xác thực**: Ngay trong modal chi tiết endpoint, hiển thị code mẫu xác thực Standard Webhooks (Node.js / Go / Python) để team nhận webhook tích hợp trong 2 phút.

---

## 10. Phân công thực thi cho Agent (Wave T) & Tiêu chí hoàn thành

### 10.1. Phân chia 3 luồng việc song song

| Agent | Phạm vi & File sở hữu | DB Test | Test prefix |
|---|---|---|---|
| **T1 — Sidecar Webhook Relay & Docker Dev Stack** | • `tools/webhook-relay/` (Go module độc lập: Bearer auth, SSRF-safe dialer chống private/metadata/DNS rebinding, cấm redirect, cap response 4KB, Prometheus metrics, Dockerfile Distroless).<br>• `docker-compose.webhooks.yml` (gồm `webhook-relay` + mock HTTPS receiver test 200/500/429/302/slow). | — | `TestT_1_*` |
| **T2 — Plugin Backend: Spec, DB, Outbound Engine, Inbound & Security** | • `plugins/webhooks/plugin.yaml`, `plugins/webhooks/api/webhooks.openapi.yaml` (Spectral 0 lỗi), migrations, `sqlc`, AES-256-GCM secret helper.<br>• Event Matcher (`BatchHandler`, chống loop `webhooks.delivery.*`), Payload Templates (`raw`/`slack`/`teams`/`pagerduty`/`telegram`/`custom`), Standard Webhooks HMAC signer + dual-secret rotation.<br>• Delivery Worker (`Deps.Jobs`), Backoff/DLQ/Replay/Auto-Pause, Inbound Public Route verifier (`github`/`gitlab`/`alertmanager`/`generic_hmac` + chống replay), Retention job, RBAC, Audit, `DatasetProvider` (`webhooks.deliveries`). | `webkit_t2` | `TestT_2_*` |
| **T3 — Plugin Frontend & Real E2E** | • `plugins/webhooks/frontend/` (`index.ts`, `api/`, `i18n/{vi,en}.json`, `HubPage` 3 tab, `EndpointForm`, `SecretRevealDialog`, `DeliveryInspectorDrawer`, `InboundTab`, `home.widgets`).<br>• Chạy `make plugin-sync`, `npm run gen:api`, Vitest + axe a11y + Playwright E2E thật (dùng `docker-compose.webhooks.yml`: test phát event → ký HMAC hợp lệ → fail → retry → DLQ → replay → test inbound signed + reject invalid sig). | `webkit_t3` | `TestT_3_*` |

### 10.2. Tiêu chí nghiệm thu bắt buộc (Definition of Done)
- `make test`, `make lint`, `make plugin-check`, `cd tools/webkit-plugin && npm test` PASS 100%.
- `node api/spectral/rules.test.mjs` & Spectral lint trên `plugins/webhooks/api/webhooks.openapi.yaml` 0 lỗi.
- `cd web && npm run verify` PASS (bundle ≤ **152 KB gzip**).
- Test bảo mật bắt buộc PASS: chặn `127.0.0.1`, `169.254.169.254`, `10.0.0.1`, redirect sang `127.0.0.1`, DNS rebinding; test dual-secret rotation; test inbound reject chữ ký sai / timestamp quá 5 phút / replay cùng `external_id`.
- Cập nhật `docs/internal/progress/T1.md`..`T3.md` và `CHANGELOG.md`.
