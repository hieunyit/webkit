# Kế hoạch Triển khai Chi tiết: `plugins/ai_mcp` (AI-MCP Server & Governance)

> **Trạng thái:** Superseded; do not implement from this draft.
> **Đối tượng sử dụng:** Bản đặc tả kỹ thuật đầy đủ để giao trực tiếp cho các agent triển khai (Backend MCP Protocol, Tool Registry/Built-in Tools, Frontend Governance UI, E2E).  
> **Tiền đề:** Hoàn tất/ổn định đợt R (`DatasetProvider`, `plugin_read`, 3 mức cách ly).  
> **Lưu ý định danh:** Theo `tools/webkit-plugin/plugin.schema.json` (`^[a-z][a-z0-9_]{1,30}$`), plugin ID dùng gạch dưới là **`ai_mcp`** (thư mục `plugins/ai_mcp/`, route `/api/v1/mcp` và `/api/v1/ai-mcp`).

> **Security/protocol review 2026-12:** This draft is not compatible with the current MCP Streamable HTTP revision.
> It requires stateful `Mcp-Session-Id` plus GET/DELETE session endpoints and proposes direct Webkit API tokens. The
> current protocol is stateless for HTTP and requires audience-bound OAuth access tokens; API-token passthrough is
> not acceptable. Use [plugin-authoring-and-ai-mcp.md](plugin-authoring-and-ai-mcp.md) as the active design. Keep this
> file only as historical requirements material until it is replaced.

---

## 1. Mục tiêu & Yêu cầu đã chốt

Biến Webkit thành một **Enterprise MCP Server có kiểm soát (Governed Model Context Protocol Server — chuẩn MCP 2025-03-26 Streamable HTTP)**, cho phép các AI Client (Claude Desktop, Cursor, VS Code Copilot, Antigravity, hoặc Internal AI Agents) kết nối an toàn vào dữ liệu & công cụ của Webkit:

1. **Zero Privilege Escalation — Kế thừa 100% Auth & RBAC lõi Webkit**:
   - Không tạo hệ thống token song song dễ rò rỉ. Client kết nối bằng **Personal API Token (`/me/api-tokens`)** hoặc **Service Account Token (`IAM`)** sẵn có của Webkit qua `Authorization: Bearer wk_...`.
   - Middleware lõi Webkit tự động xác thực token và tính **giao quyền hiệu lực** (`effective_perms = token.Permissions ∩ owner.Permissions`) + thu hồi tức thì khi khóa user/service account.
   - Mọi MCP `tools/call` và `resources/read` đều chạy bằng chính `ctx` của token đó → `Deps.Authz.Check`, `ScopeFilter` và `Deps.Datasets` tự động lọc đúng khách hàng/phạm vi mà chủ token được phép thấy.
2. **Giao thức chuẩn MCP Streamable HTTP (2025-03-26)**:
   - `POST /api/v1/mcp`: Nhận JSON-RPC 2.0 (`initialize`, `notifications/initialized`, `ping`, `tools/list`, `tools/call`, `resources/list`, `resources/read`, `prompts/list`, `prompts/get`). Trả `application/json` (hoặc `text/event-stream` cho tool chạy lâu).
   - `GET /api/v1/mcp`: Mở luồng SSE server-to-client cho session (tùy chọn, dùng `module.Streaming()` để không giữ DB connection).
   - `DELETE /api/v1/mcp`: Đóng session (`Mcp-Session-Id`).
3. **Read-Only by Default & Phân loại rủi ro Tool (Governance Layer)**:
   - Mỗi Tool đăng ký bắt buộc có nhãn rủi ro: `read` (chỉ đọc), `write` (thay đổi dữ liệu), `destructive` (xóa/chạy lệnh diện rộng).
   - **Mặc định bật chế độ `read_only = true`** toàn hệ thống: các tool `write`/`destructive` bị ẩn khỏi `tools/list` và bị từ chối nếu gọi, cho đến khi Super Admin chủ động mở từng tool trong trang Quản trị MCP.
   - **Cơ chế Xác nhận 2 bước (Two-Step Dry-Run & Confirmation Token)** cho tool `write`/`destructive`:
     - Lần gọi 1 (`confirm_token` trống) → Tool chỉ chạy **Preview / Dry-Run**, lưu kế hoạch vào `ai_mcp.pending_confirmations` (TTL 5 phút) và trả về bản tóm tắt tác động + `confirm_token` cho AI hiển thị hỏi lại người dùng (hoặc đẩy sang Approval workflow nếu có).
     - Lần gọi 2 (kèm `confirm_token` đúng user + đúng hash tham số) → mới thực thi thật!
4. **Kiến trúc Tool Registry mở rộng (Plugin-Composable)**:
   - `plugins/ai_mcp` export Go service `ai_mcp.registry` (`ToolProvider`, `ResourceProvider`, `PromptProvider`) để chính `ai_mcp` và mọi plugin khác (`inventory`, `reports`, `ipam`, `ansible`, `webhooks`) tự đăng ký tool có JSON Schema chặt chẽ.
   - **Bộ Tool & Resource tích hợp sẵn (Built-in v1)**:
     - `webkit_search`: Tìm kiếm toàn cục qua Core Search (`SearchProvider`) theo quyền actor.
     - `webkit_datasets_list` & `webkit_datasets_query`: Liệt kê & truy vấn báo cáo phân tích qua `Deps.Datasets` (chạy dưới quyền + scope của actor — đọc được cả `core.*`, `inventory.*`, `ipam.*`, `ansible.*`, `webhooks.*`!).
     - `webkit_whoami`: Xem actor hiện tại, quyền hiệu lực và scope được phép.
     - `webkit_audit_query`: Tra cứu audit log gần đây (nếu token có quyền `audit:read`).
     - **Bridge tới các plugin đang bật** (qua `Deps.Services` — tự động ẩn nếu plugin đó chưa cài/đang tắt):
       - `inventory`: `inventory_list_resources`, `inventory_get_resource`, `inventory_create_resource` (`write`, cần confirm).
       - `ipam` (khi có): `ipam_find_ip`, `ipam_list_subnets`, `ipam_allocate_ip` (`write`, cần confirm).
       - `ansible` (khi có): `ansible_list_jobs`, `ansible_get_job_summary`, `ansible_launch_check_mode` (`write`, chỉ cho `--check` trừ khi mở riêng).
5. **Giám sát, Hạn mức & Chống Prompt Injection / Exfiltration**:
   - Mọi lời gọi tool đều ghi vào bảng `ai_mcp.tool_invocations` (actor, token_prefix, client_name, tool_name, args đã lọc secret, outcome `ok`/`denied`/`error`/`pending_confirm`, latency, bytes_returned) + ghi Core `Deps.Audit`.
   - **PII / Secret Redaction** trên output trả về LLM (tự động che các field `password`, `secret`, `token`, `private_key`, `authorization`, `whsec_`, `wk_`).
   - **Response Cap**: Cắt giới hạn payload trả về LLM tối đa **64 KB** (kèm `truncated: true` + gợi ý filter) để chống trích xuất hàng loạt DB (data exfiltration) và chống tràn context.
   - **Per-Actor Rate Limit**: Giới hạn số lần gọi tool/phút theo từng actor & token (mặc định 60 req/phút, riêng `write` tối đa 10 req/phút).

---

## 2. Quy chuẩn & Ràng buộc bắt buộc của Webkit

| Quy chuẩn | Yêu cầu áp dụng cho `plugins/ai_mcp` |
|---|---|
| **Isolation** | `isolation: isolated`, `tier: standard`, `approval_mode: git`. Schema riêng `ai_mcp` + `ai_mcp_api`. |
| **Streaming / SSE** | Route `GET /mcp` và `POST /mcp` (khi trả SSE) đăng ký qua `module.Streaming()` để không bị request timeout 30s cắt ngang và tuyệt đối không giữ DB connection khi idle. |
| **Không gọi LLM ngoài ở v1** | `plugins/ai_mcp` đóng vai trò **MCP Server** (không cần `capabilities.egress` ra OpenAI/Anthropic ở v1), giữ bề mặt tấn công cực nhỏ. |
| **MCP Security Spec 2025-03-26** | Bắt buộc validate header `Origin` chống DNS Rebinding khi client là trình duyệt; reject `Content-Type` khác `application/json` ở `POST /mcp`; gắn `Mcp-Session-Id` bằng CSPRNG 128-bit bound chặt vào `actor_id + token_id`. |
| **OpenAPI & FE** | Quản trị MCP nằm ở `/api/v1/ai-mcp/*` (đạt Spectral 0 lỗi); giao thức JSON-RPC nằm ở `/api/v1/mcp` được khai rõ trong OpenAPI với schema JSON-RPC 2.0. |

---

## 3. Kiến trúc hệ thống & Luồng nghiệp vụ chuẩn

### 3.1. Sơ đồ kiến trúc

```
┌──────────────────────────────────────────────────────────────────────────┐
│  AI Clients: Claude Desktop / Cursor / VS Code / Antigravity / Agents    │
│  Header: Authorization: Bearer wk_<api_token>                            │
│          Mcp-Session-Id: <session_id>  |  MCP-Protocol-Version: 2025-03-26│
└──────────────────────────────┬───────────────────────────────────────────┘
                               │ HTTPS (Streamable HTTP: POST/GET/DELETE /api/v1/mcp)
                               ▼
┌──────────────────────────────────────────────────────────────────────────┐
│  Webkit Core Auth Middleware                                             │
│  • Xác thực API Token / Service Account Token                            │
│  • Nạp Actor + EffectivePermissions (token ∩ owner) vào ctx              │
└──────────────────────────────┬───────────────────────────────────────────┘
                               ▼
┌──────────────────────────────────────────────────────────────────────────┐
│                  plugins/ai_mcp (isolation: isolated)                    │
│                                                                          │
│  [1. Protocol & Session Guard]                                           │
│   • Validate Origin, Protocol-Version, Session binding (actor + token)   │
│   • Rate limiter per actor/token (read vs write bucket)                  │
│                                                                          │
│  [2. Policy & Governance Engine]                                         │
│   • Kiểm tra global read_only mode & per-tool policy (ai_mcp.tool_policies)│
│   • Kiểm tra RBAC required_permission của tool (Deps.Authz.Check)        │
│   • Validate JSON Schema tham số đầu vào (strict additionalProperties=false)│
│   • Nếu risk = write/destructive → Two-Step Confirm Token gate           │
│                                                                          │
│  [3. Tool & Resource Registry (ai_mcp.registry)]                         │
│   ├── Core/Built-in: search, datasets (Deps.Datasets), whoami            │
│   └── Plugin Bridges (Deps.Services): inventory, ipam, ansible, webhooks │
│                                                                          │
│  [4. Output Sanitizer & Audit Ledger]                                    │
│   • Redact secrets/PII → Cap 64 KB → Ghi ai_mcp.tool_invocations + Audit │
└──────────────────────────────────────────────────────────────────────────┘
```

### 3.2. Giao diện mở rộng cho Plugin khác (`ToolProvider`)
`plugins/ai_mcp` export service `ai_mcp.registry` qua `provides_services: [ai_mcp.registry]` với interface tối giản (không làm phình core):
```go
type RiskLevel string // "read" | "write" | "destructive"

type ToolSpec struct {
    Name               string          // VD: "ipam_allocate_ip" (regex ^[a-z][a-z0-9_]{2,63}$)
    SourcePlugin       string          // VD: "ipam"
    Title              string
    Description        string          // Mô tả rõ ràng để LLM không gọi nhầm
    Risk               RiskLevel
    RequiredPermission string          // VD: "ipam:allocate"
    InputSchema        json.RawMessage // JSON Schema draft-2020-12
    SupportsDryRun     bool            // Bắt buộc true với write/destructive
    Handler            func(ctx context.Context, req ToolCallRequest) (ToolCallResult, error)
}
```

### 3.3. Luồng Xác nhận 2 bước (Two-Step Confirmation) cho Tool `write`/`destructive`
1. AI gọi `tools/call` tên `ipam_allocate_ip` với `{ "subnet_id": "...", "hostname": "web-01" }` (chưa có `confirm_token`).
2. `ai_mcp` kiểm tra: policy tool này được phép bật & `require_confirmation = true` → gọi handler ở chế độ `DryRun: true`.
3. Handler tính toán tác động dự kiến (`"Sẽ cấp phát IP 10.10.1.42 trong subnet prod-web (10.10.1.0/24) cho web-01"`) mà **không ghi DB**.
4. `ai_mcp` lưu bản ghi vào `ai_mcp.pending_confirmations` (chứa `actor_id`, `tool_name`, `args_sha256`, `expires_at = now() + 5m`) và trả kết quả MCP kèm `status: "confirmation_required"`, `preview`, `confirm_token` (`mcptok_...`) và chỉ dẫn rõ: *"Ask the human user to explicitly confirm this action before calling again with confirm_token."*
5. Sau khi người dùng xác nhận, AI gọi lại với đúng args + `confirm_token`. `ai_mcp` kiểm tra `actor_id`, `tool_name`, `args_sha256`, `used_at IS NULL`, `expires_at > now()` bằng `UPDATE ... WHERE used_at IS NULL RETURNING id` (single-use nguyên tử) → thực thi thật & ghi Audit `ai_mcp.tool_executed_write`.

---

## 4. Manifest chuẩn (`plugins/ai_mcp/plugin.yaml`)

> Đã kiểm tra khớp 100% với `tools/webkit-plugin/plugin.schema.json`.

```yaml
id: ai_mcp
name:
  vi: AI MCP Server
  en: AI MCP Server
description:
  vi: Cung cấp giao thức Model Context Protocol (MCP) có kiểm soát quyền, chế độ chỉ đọc mặc định và kiểm toán đầy đủ cho AI Agent
  en: Governed Model Context Protocol (MCP) server inheriting Webkit RBAC, read-only default mode, two-step confirmation, and full audit trail
version: 1.0.0
webkit_compat: ">=1.0.0 <2.0.0"
default_enabled: false
can_disable: true
requires: []

backend:
  package: github.com/hieunyit/webkit/plugins/ai_mcp/backend
  constructor: New
frontend:
  entry: frontend/index.ts
openapi: api/ai_mcp.openapi.yaml

provides_services:
  - ai_mcp.registry

dependencies:
  - github.com/go-chi/chi/v5
  - github.com/google/uuid
  - github.com/jackc/pgx/v5

isolation: isolated
approval_mode: git
tier: standard
limits:
  timeout: 30s
  db_pool: 4
  job_workers: 2

capabilities:
  routes:
    - /mcp
    - /ai-mcp
  resources:
    - mcp_policy
    - mcp_session
  permissions:
    - "ai_mcp:*"
  audit_actions:
    - "ai_mcp.*"
  events_publish:
    - "ai_mcp.tool.*"
    - "ai_mcp.policy.*"
  jobs:
    - ai_mcp.retention
  core_read:
    - users_public
  core_references:
    - users
  datasets_read:
    - "*"
  datasets:
    - ai_mcp.invocations
  settings:
    - "ai_mcp.*"
  slots:
    - home.widgets
  exports:
    - invocation_stats
```

---

## 5. Schema Cơ sở dữ liệu (`plugins/ai_mcp/backend/migrations/`)

File migration chính `202612240001_init.sql` (schema `ai_mcp`):

```sql
-- +goose Up

-- 1. Chính sách bật/tắt & kiểm soát từng Tool
CREATE TABLE ai_mcp.tool_policies (
    tool_name             text PRIMARY KEY CHECK (tool_name ~ '^[a-z][a-z0-9_]{2,63}$'),
    source_plugin         text NOT NULL,
    risk_level            text NOT NULL CHECK (risk_level IN ('read','write','destructive')),
    enabled               boolean NOT NULL DEFAULT true,         -- Với write/destructive, mặc định khởi tạo false khi sync registry
    require_confirmation  boolean NOT NULL DEFAULT true,         -- Bắt buộc 2-step confirm cho write/destructive
    max_calls_per_minute  int NOT NULL DEFAULT 30 CHECK (max_calls_per_minute BETWEEN 1 AND 600),
    max_response_bytes    int NOT NULL DEFAULT 65536 CHECK (max_response_bytes BETWEEN 4096 AND 262144),
    redact_fields         text[] NOT NULL DEFAULT '{}',          -- Thêm trường cần che riêng cho tool này
    notes                 text NOT NULL DEFAULT '',
    updated_by            uuid NULL REFERENCES core.users(id) ON DELETE SET NULL,
    updated_at            timestamptz NOT NULL DEFAULT now(),
    etag                  text NOT NULL DEFAULT gen_random_uuid()::text
);

-- 2. Phiên kết nối MCP Streamable HTTP
CREATE TABLE ai_mcp.sessions (
    id                 uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    session_token_hash bytea NOT NULL UNIQUE,                    -- SHA-256 của Mcp-Session-Id
    actor_id           uuid NOT NULL REFERENCES core.users(id) ON DELETE CASCADE,
    token_prefix       text NOT NULL DEFAULT '',                 -- 8 ký tự đầu API token để truy vết
    client_name        text NOT NULL DEFAULT '',                 -- Từ MCP initialize clientInfo.name
    client_version     text NOT NULL DEFAULT '',
    protocol_version   text NOT NULL DEFAULT '2025-03-26',
    source_ip          inet NOT NULL,
    status             text NOT NULL DEFAULT 'active' CHECK (status IN ('active','closed','revoked')),
    last_seen_at       timestamptz NOT NULL DEFAULT now(),
    expires_at         timestamptz NOT NULL,
    created_at         timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX idx_ai_mcp_sessions_actor ON ai_mcp.sessions (actor_id, status) WHERE status = 'active';
CREATE INDEX idx_ai_mcp_sessions_expires ON ai_mcp.sessions (expires_at) WHERE status = 'active';

-- 3. Mã xác nhận 2 bước (Two-Step Dry-Run Confirmation)
CREATE TABLE ai_mcp.pending_confirmations (
    id                uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    token_hash        bytea NOT NULL UNIQUE,                     -- SHA-256 của mcptok_...
    session_id        uuid NOT NULL REFERENCES ai_mcp.sessions(id) ON DELETE CASCADE,
    actor_id          uuid NOT NULL REFERENCES core.users(id) ON DELETE CASCADE,
    tool_name         text NOT NULL,
    args_sha256       bytea NOT NULL,                            -- Khóa chặt bộ tham số không cho AI sửa lén giữa 2 bước
    preview_summary   text NOT NULL,
    used_at           timestamptz NULL,
    expires_at        timestamptz NOT NULL,
    created_at        timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX idx_ai_mcp_confirm_actor ON ai_mcp.pending_confirmations (actor_id, expires_at) WHERE used_at IS NULL;

-- 4. Nhật ký gọi Tool & đọc Resource (Ledger phục vụ kiểm toán & thống kê)
CREATE TABLE ai_mcp.tool_invocations (
    id                uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    session_id        uuid NULL REFERENCES ai_mcp.sessions(id) ON DELETE SET NULL,
    actor_id          uuid NULL REFERENCES core.users(id) ON DELETE SET NULL,
    token_prefix      text NOT NULL DEFAULT '',
    client_name       text NOT NULL DEFAULT '',
    method            text NOT NULL CHECK (method IN ('tools/call','resources/read','prompts/get')),
    target_name       text NOT NULL,                             -- Tên tool hoặc URI resource
    risk_level        text NOT NULL DEFAULT 'read',
    args_redacted     jsonb NOT NULL DEFAULT '{}'::jsonb,        -- Đã lọc bỏ secret/token
    outcome           text NOT NULL CHECK (outcome IN ('ok','denied','rate_limited','pending_confirm','error')),
    error_code        text NOT NULL DEFAULT '',
    response_bytes    int NOT NULL DEFAULT 0,
    truncated         boolean NOT NULL DEFAULT false,
    duration_ms       int NOT NULL DEFAULT 0,
    created_at        timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX idx_ai_mcp_invoc_created ON ai_mcp.tool_invocations (created_at DESC, id DESC);
CREATE INDEX idx_ai_mcp_invoc_actor ON ai_mcp.tool_invocations (actor_id, created_at DESC);
CREATE INDEX idx_ai_mcp_invoc_tool_outcome ON ai_mcp.tool_invocations (target_name, outcome, created_at DESC);

-- 5. Exported view cho báo cáo (ai_mcp_api)
CREATE VIEW ai_mcp_api.invocation_stats WITH (security_barrier) AS
    SELECT
        date_trunc('hour', created_at) AS hour_bucket,
        target_name,
        risk_level,
        outcome,
        count(*)::bigint AS total,
        avg(duration_ms)::int AS avg_duration_ms
    FROM ai_mcp.tool_invocations
    GROUP BY date_trunc('hour', created_at), target_name, risk_level, outcome;
```

---

## 6. Đặc tả API REST & MCP Protocol (`plugins/ai_mcp/api/ai_mcp.openapi.yaml`)

### 6.1. Giao thức MCP Streamable HTTP
| Method & Path | Quyền | Mô tả |
|---|---|---|
| `POST /mcp` | `ai_mcp:connect` | JSON-RPC 2.0 endpoint (`initialize`, `tools/list`, `tools/call`, `resources/list`, `resources/read`, `prompts/list`, `prompts/get`, `ping`) |
| `GET /mcp` | `ai_mcp:connect` | Mở SSE stream cho `Mcp-Session-Id` đang hoạt động (`module.Streaming()`) |
| `DELETE /mcp` | `ai_mcp:connect` | Đóng phiên `Mcp-Session-Id` ngay lập tức |

### 6.2. Management & Governance REST API
| Method & Path | Quyền | Mô tả |
|---|---|---|
| `GET /ai-mcp/status` | `ai_mcp:read` | Trạng thái global (`read_only_mode`, số tool active, số session active, thống kê 24h) |
| `PATCH /ai-mcp/settings` | `ai_mcp:admin` | Bật/tắt `read_only_mode`, `allowed_origins`, `default_session_ttl_minutes`, `kill_switch` (**MFA `elevated`** khi tắt `read_only_mode`) |
| `GET /ai-mcp/tools` | `ai_mcp:read` | Danh sách toàn bộ tools đã đăng ký kèm schema, risk level, policy hiện tại |
| `PATCH /ai-mcp/tools/{tool_name}` | `ai_mcp:admin` | `If-Match` ETag; bật/tắt tool, đổi `require_confirmation`, `max_calls_per_minute`, `redact_fields` (**MFA `elevated`** khi bật tool `write`/`destructive`) |
| `GET /ai-mcp/sessions` | `ai_mcp:read` | Danh sách phiên MCP đang hoạt động (admin xem tất cả, user thường chỉ xem phiên của mình) |
| `POST /ai-mcp/sessions/{id}:revoke` | `ai_mcp:admin` (hoặc chủ phiên) | Thu hồi phiên ngay lập tức |
| `POST /ai-mcp/sessions:revoke-all` | `ai_mcp:admin` | **Emergency Kill Switch** — thu hồi toàn bộ phiên MCP đang mở (**MFA `elevated`**) |
| `GET /ai-mcp/invocations` | `ai_mcp:read` | Cursor pagination, filter `actor_id`, `target_name`, `outcome`, `risk_level`, `from`, `to` |
| `GET /ai-mcp/client-config` | `ai_mcp:connect` | Sinh sẵn đoạn JSON cấu hình kết nối cho Claude Desktop / Cursor / VS Code (không nhúng token thật — để placeholder `<YOUR_API_TOKEN>`) |

---

## 7. Ma trận RBAC & Audit Actions (AUD-04 Allowlist)

### 7.1. Quyền RBAC (4 quyền rõ ràng)

| Mã quyền | Mô tả | Viewer | Editor | Owner |
|---|---|:---:|:---:|:---:|
| `ai_mcp:connect` | Được phép kết nối vào `/api/v1/mcp` bằng API Token cá nhân / Service Account | ✓ (tùy admin cấp) | ✓ | ✓ |
| `ai_mcp:read` | Xem danh sách tool, lịch sử invocation (scope của mình / toàn hệ thống), session | ✓ | ✓ | ✓ |
| `ai_mcp:use_write_tools` | Cho phép gọi các tool có `risk = write/destructive` (vẫn cần tool được bật + quyền nghiệp vụ gốc) | — | ✓ | ✓ |
| `ai_mcp:admin` | Quản trị policy tool, tắt `read_only_mode`, Emergency Kill Switch | — | — | ✓ |

> **Lưu ý an toàn**: Khi tạo API Token ở `/me/api-tokens` để đưa cho AI client, khuyến nghị người dùng chỉ chọn quyền hẹp (VD `ai_mcp:connect`, `resource:read`, `ipam:read`) thay vì token toàn quyền.

### 7.2. Audit Actions (`ai_mcp.*`)
- `ai_mcp.session_opened`, `ai_mcp.session_revoked`, `ai_mcp.kill_switch_triggered`
- `ai_mcp.policy_updated`, `ai_mcp.settings_updated`
- `ai_mcp.tool_called_read` (tùy chọn lấy mẫu hoặc ghi full theo setting), `ai_mcp.tool_called_write`, `ai_mcp.tool_denied`, `ai_mcp.confirm_issued`

---

## 8. Security Checklist Bắt buộc (Chống rủi ro đặc thù của AI Agent)

1. **Double-Lock Privilege Check**: Gọi 1 tool luôn phải vượt qua 3 cổng liên tiếp: (a) `ai_mcp:connect` (+ `ai_mcp:use_write_tools` nếu là write), (b) `tool_policies.enabled == true` (và `!read_only_mode`), (c) Quyền gốc của nghiệp vụ (`tool.RequiredPermission` + `ScopeFilter`). Không có ngoại lệ.
2. **Chống Prompt Injection leo thang hành động**:
   - Mọi tool `write`/`destructive` bắt buộc qua **Two-Step Confirmation** với `args_sha256` khóa cứng tham số.
   - Output trả về từ dữ liệu người dùng (description, comment, hostname...) được bọc cấu trúc JSON rõ ràng kèm trường `_trust_boundary: "untrusted_data"` để client/model tách biệt dữ liệu với chỉ thị.
3. **Chống Data Exfiltration**:
   - Bắt buộc giới hạn `limit <= 50` cho các tool liệt kê, cấm `SELECT *` không phân trang, cắt cứng output ở `max_response_bytes` (64 KB), tự động redaction mọi key khớp `(?i)(password|secret|token|key|credential|cookie|authorization|vault)` và chuỗi khớp prefix `wk_`, `whsec_`, `-----BEGIN .* PRIVATE KEY-----`.
4. **Chống DNS Rebinding & CSRF trên `/mcp`**:
   - Nếu request có header `Origin`, kiểm tra khớp chặt `allowed_origins` (từ cấu hình Webkit); từ chối `403` nếu sai Origin.
   - `Mcp-Session-Id` gắn chặt `actor_id` + `token_prefix`; dùng session của người khác → trả `403` và ghi Audit.
5. **Kill Switch tức thì**: Một nút bấm thu hồi toàn bộ phiên MCP đang mở + bật lại `read_only_mode = true` trong < 1 giây nếu phát hiện AI agent chạy bất thường.
6. **Không chạy shell / SQL tự do**: Tuyệt đối **không bao giờ** cung cấp tool `run_sql` hay `exec_shell` trong `ai_mcp`. Mọi truy vấn phân tích chỉ đi qua `Deps.Datasets` đã có allowlist metric/dimension/filter.

---

## 9. Đặc tả Giao diện Frontend (`plugins/ai_mcp/frontend/`)

Route `/ai-mcp` xây theo mẫu `HubPage` (4 tab):

1. **Tab 1 — Tổng quan & Kết nối nhanh (Quick Connect)**:
   - Banner trạng thái nổi bật: **Read-Only Mode** (xanh) hoặc **Write Tools Enabled** (cảnh báo vàng) + nút **Emergency Kill Switch** (đỏ, đòi MFA).
   - Trình tạo cấu hình kết nối 1-click cho **Claude Desktop**, **Cursor**, **VS Code**, **Antigravity** (tự điền URL server hiện tại + hướng dẫn bấm link sang `/me/api-tokens` tạo token chỉ gồm quyền cần thiết).
2. **Tab 2 — Tool Catalog & Policy**:
   - Bảng danh sách tool nhóm theo plugin (`core`, `inventory`, `ipam`, `ansible`, `webhooks`) với badge rủi ro (`READ`, `WRITE`, `DESTRUCTIVE`), toggle Bật/Tắt (đòi MFA khi bật `WRITE`/`DESTRUCTIVE`), chỉnh rate limit & 2-step confirm, và nút xem JSON Schema.
3. **Tab 3 — Active Sessions**:
   - Bảng các AI Client đang kết nối (User, Token prefix, Client name/version, IP, Last seen) + nút **Revoke** từng phiên hoặc **Revoke All**.
4. **Tab 4 — Invocation Audit Log**:
   - Lịch sử mọi lệnh AI đã gọi (thời gian, user, AI client, tool, args đã lọc secret, outcome `OK`/`DENIED`/`PENDING_CONFIRM`/`RATE_LIMITED`, latency, response size) + Drawer xem chi tiết.
5. **Widget `home.widgets`**: Thẻ "AI MCP Activity (24h)" hiển thị số lời gọi thành công, số lần bị chặn chính sách, và số phiên đang mở.

---

## 10. Phân công thực thi cho Agent (Wave U) & Tiêu chí hoàn thành

### 10.1. Phân chia 3 luồng việc song song

| Agent | Phạm vi & File sở hữu | DB Test | Test prefix |
|---|---|---|---|
| **U1 — MCP Protocol Engine, Sessions & Governance Core** | • `plugins/ai_mcp/plugin.yaml`, `plugins/ai_mcp/api/ai_mcp.openapi.yaml` (Spectral 0 lỗi), migrations, `sqlc`.<br>• Streamable HTTP transport (`POST`/`GET`/`DELETE /mcp`, JSON-RPC 2.0, `Mcp-Session-Id` binding, Origin check, `module.Streaming()`).<br>• Policy engine (`read_only_mode`, per-tool policy, JSON Schema validator, per-actor rate limiter, Two-Step Confirmation với `args_sha256`, Output Secret/PII Redactor + 64KB cap, `tool_invocations` ledger, Kill Switch, Retention job). | `webkit_u1` | `TestU_1_*` |
| **U2 — Tool Registry Service & Built-in / Plugin Bridges** | • `plugins/ai_mcp/backend/registry/` (`ai_mcp.registry` service export, `ToolProvider`/`ResourceProvider`/`PromptProvider`).<br>• Built-in tools: `webkit_whoami`, `webkit_search`, `webkit_datasets_list`, `webkit_datasets_query`, `webkit_audit_query` + MCP Resources (`webkit://datasets`, `webkit://me`).<br>• Plugin Bridge adapter cho `inventory` (dùng `Deps.Services` `inventory.resources` — read + dry-run write) và hook sẵn điểm cắm sạch cho `ipam`/`ansible`.<br>• Management REST API (`/ai-mcp/*`), RBAC (4 quyền), Audit Allowlist, `DatasetProvider` (`ai_mcp.invocations`). | `webkit_u2` | `TestU_2_*` |
| **U3 — Plugin Frontend & Real MCP Client E2E** | • `plugins/ai_mcp/frontend/` (`index.ts`, `api/`, `i18n/{vi,en}.json`, `HubPage` 4 tab, Quick Connect snippet generator, Tool Policy editor + MFA prompt, Active Sessions + Kill Switch, Invocation Log Drawer, `home.widgets`).<br>• Chạy `make plugin-sync`, `npm run gen:api`, Vitest + axe a11y + E2E tích hợp MCP thật (kết nối bằng Personal API Token thật → `initialize` → `tools/list` xác nhận ẩn write tool khi `read_only` → gọi `webkit_datasets_query` xác nhận ScopeFilter lọc đúng customer → bật write tool → xác nhận 2-step confirm chặn khi sửa args → xác nhận Kill Switch cắt session ngay). | `webkit_u3` | `TestU_3_*` |

### 10.2. Tiêu chí nghiệm thu bắt buộc (Definition of Done)
- `make test`, `make lint`, `make plugin-check`, `cd tools/webkit-plugin && npm test` PASS 100%.
- Spectral lint trên `plugins/ai_mcp/api/ai_mcp.openapi.yaml` 0 lỗi.
- `cd web && npm run verify` PASS (bundle ≤ **152 KB gzip**).
- Bộ test an toàn bắt buộc PASS: token thiếu quyền bị từ chối ở mọi tầng; `ScopeFilter` không rò dữ liệu khách hàng khác; Two-Step Confirmation từ chối token tái sử dụng hoặc sai `args_sha256`; Redactor che sạch `wk_`/`whsec_`/`password`; Origin giả bị `403`.
- Cập nhật `docs/internal/progress/U1.md`..`U3.md` và `CHANGELOG.md`.
