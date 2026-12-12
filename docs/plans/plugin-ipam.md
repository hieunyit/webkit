# Kế hoạch Triển khai Chi tiết: `plugins/ipam` (Quản lý IP — IP Manager / IPAM)

> **Trạng thái:** Ready for Agent Execution (Wave V)  
> **Đối tượng sử dụng:** Bản đặc tả kỹ thuật đầy đủ để giao trực tiếp cho các agent triển khai (Backend IPAM, Optional Network Scanner Sidecar, Frontend IP Grid/Tree, E2E).  
> **Tiền đề:** Hoàn tất/ổn định đợt R (`plugin_read`, `DatasetProvider`, `Storage`). Hoạt động độc lập hoàn toàn, đồng thời liên kết mềm (soft-link) tự nhiên với `plugins/inventory`, `plugins/ansible`, `plugins/webhooks` và `plugins/ai_mcp`.

---

## 1. Mục tiêu & Yêu cầu đã chốt

Xây dựng plugin **`ipam`** (`plugins/ipam/`) — hệ thống **IP Address Management (IPAM)** thực chiến tham khảo những điểm mạnh nhất của **phpIPAM**, **NetBox IPAM** và **GestióIP**, tối ưu cho đội hạ tầng / NetOps / DevOps vận hành trên Webkit:

1. **Hỗ trợ đầy đủ IPv4 & IPv6 native bằng PostgreSQL `cidr` / `inet` + `GiST inet_ops`**:
   - Không lưu IP dạng `text` dễ sai sort/trùng lặp (`10.0.0.2` đứng sau `10.0.0.10`). Dùng native `cidr`, `inet`, `macaddr` của PostgreSQL 16: sort chuẩn nhị phân, truy vấn chứa/thuộc dải (`<<`, `<<=`, `&&`) tốc độ mili-giây kể cả với hàng trăm nghìn IP.
2. **Phân cấp mạng chuẩn thực tế (VRF → Site/VLAN → Master Subnet → Child Subnet → IP Range → IP Address)**:
   - **VRFs / Routing Domains (`vrfs`)**: Cho phép các khách hàng/VPC/môi trường riêng dùng **trùng không gian IP RFC1918** (VD: Khách hàng A và Khách hàng B cùng dùng `10.10.0.0/16` mà không đụng nhau), gắn `scope_id` theo khách hàng.
   - **Sites / Locations (`sites`) & VLANs (`vlans`)**: Quản lý Datacenter/Chi nhánh và VLAN ID (`1..4094`) gắn vào từng subnet.
   - **Subnet Tree (Cây phân cấp CIDR)**:
     - Phân biệt rõ **Container / Master Subnet** (`is_folder = true`, VD `10.10.0.0/16` để gom nhóm & chia nhỏ) và **Leaf / Routable Subnet** (`is_folder = false`, VD `10.10.1.0/24` nơi cấp phát IP).
     - Chống chồng chéo CIDR (`overlap`) giữa các leaf subnet trong cùng 1 VRF ở cấp DB (`EXCLUDE USING gist`).
     - Công cụ tính toán tích hợp: **Split Subnet** (chia `/24` thành 2×`/25` hoặc 4×`/26`), **Next Available Prefix** (tìm dải `/26` trống kế tiếp trong `/16`), **CIDR Calculator** (network, broadcast, netmask, usable hosts).
     - **Utilization & Threshold Alerting**: Tự tính `% đã dùng` (Active / Reserved / DHCP Pool / Free) + tự động gửi `Deps.Notify` và phát event `ipam.subnet.threshold_exceeded` (nối sang `plugins/webhooks`) khi vượt ngưỡng (mặc định 80% cảnh báo, 95% nghiêm trọng).
3. **Quản lý IP Address chuẩn phpIPAM & Cấp phát nguyên tử (Atomic Allocation)**:
   - **Visual IP Grid / Bitmap View** (cho subnet IPv4 `/22`..`/30`, tối ưu nhất cho `/24` = 256 ô màu): nhìn 1 phát thấy toàn bộ IP đang dùng / đặt chỗ / DHCP / cách ly / trống; bấm trực tiếp vào ô trống để cấp phát ngay!
   - **Trạng thái IP chuẩn vận hành**: `active`, `reserved`, `dhcp`, `deprecated`, `quarantine` (vừa thu hồi, giữ mát N ngày trước khi tái cấp phát để tránh đụng ARP/DNS cũ), `offline`.
   - **Cấp phát IP trống tự động (`POST /ipam/subnets/{id}:allocate`)**: Khóa nguyên tử `SELECT ... FOR UPDATE` trên row subnet + hỗ trợ `Idempotency-Key` → đảm bảo 10 job Terraform / Ansible gọi đồng thời **không bao giờ bị cấp trùng 1 IP**! Tôn trọng các dải `ip_ranges` (DHCP/VIP) và IP đang `quarantine`.
   - **IP Ranges / Pools (`ip_ranges`)**: Khai báo dải DHCP (`10.10.1.100-200`), VIP/MetalLB, Static block trên cùng subnet.
   - **Lịch sử IP (`ip_history`)**: Tự động ghi mỗi khi IP được cấp phát, đổi hostname/MAC/trạng thái, đổi thiết bị gắn hoặc thu hồi → truy vết "tuần trước IP `10.10.1.55` thuộc máy nào?" trong 2 giây.
4. **Liên kết chặt chẽ nhưng lỏng lẻo (Soft-Link) với `plugins/inventory` & `plugins/ansible`**:
   - **Không phụ thuộc cứng** (`requires: []` hoặc chỉ tùy chọn đọc `inventory`): 1 Server trong `plugins/inventory` có thể gắn **0, 1 hoặc nhiều IP** (VD: Management IP, Service IP, Public VIP, Backup VLAN IP) thông qua cột `inventory_resource_id uuid NULL` + `interface_name` + `is_primary`.
   - Export Go service `ipam.allocator` + DB view `ipam_api.ip_summary`, `ipam_api.subnet_utilization` để:
     - `plugins/inventory` hiển thị ngay danh sách IP của server qua slot UI.
     - `plugins/ansible` lấy `ansible_host` hoặc gọi cấp phát IP mới cho VM.
     - `plugins/reports` vẽ dashboard sử dụng IP theo Site/VLAN/Khách hàng.
     - `plugins/ai_mcp` trả lời câu hỏi *"Tìm IP trống trong VLAN Prod DB"* hoặc *"IP 10.10.1.45 đang gắn cho server nào?"*.
5. **Tùy chọn quét phát hiện mạng (Optional Discovery Sidecar `tools/ipam-scanner`)**:
   - Giống `tools/ansible-ssh-executor`, để giữ `plugins/ipam` chạy `isolation: isolated` trên Distroless (không cần quyền `CAP_NET_RAW` hay binary `fping`/`nmap` trong container `webkit`):
   - Sidecar tùy chọn `tools/ipam-scanner` (chạy trên mạng nội bộ có quyền Ping/TCP probe/PTR/SNMP ARP, mặc định tắt) thực hiện quét các subnet có bật `scan_enabled = true` → trả báo cáo về `plugins/ipam` để cập nhật `last_seen_at`, `ping_status`, phát hiện **Rogue IP** (online nhưng chưa khai báo trong IPAM) và **Stale IP** (khai báo `active` nhưng offline > N ngày).
6. **Import / Export thực dụng cho NetOps**:
   - Import/Export CSV cho Subnets và IP Addresses (qua chuẩn `csv_exports` của Webkit).
   - Export nhanh 1 subnet ra file cấu hình **`/etc/hosts`**, **DNS Forward/PTR Zone (BIND)**, hoặc **Ansible YAML host list**.

---

## 2. Quy chuẩn & Ràng buộc bắt buộc của Webkit

| Quy chuẩn | Yêu cầu áp dụng cho `plugins/ipam` |
|---|---|
| **Isolation** | `isolation: isolated`, `tier: standard`, `approval_mode: git`. DB role `webkit_plugin_ipam`, schema `ipam` + `ipam_api`. |
| **Extension DB** | Kiểm tra `btree_gist` (dùng cho `EXCLUDE USING gist (vrf_id WITH =, cidr WITH &&)`). Nếu môi trường Postgres chưa bật `btree_gist`, kiểm tra trong migration hoặc dùng `advisory lock` theo `vrf_id` trong transaction tạo/sửa subnet (plan quy định dùng **cả `pg_advisory_xact_lock` theo `vrf_id` + kiểm tra `cidr && $2` trong transaction**, không bắt buộc superuser cài `btree_gist`, chạy ngon trên mọi Managed Postgres!). |
| **Scope Multi-Tenant** | Mọi VRF, Site, VLAN, Subnet, IP đều hỗ trợ `scope_id uuid NULL` (kế thừa từ VRF/Subnet) và lọc nghiêm ngặt bằng `Deps.Authz.ScopeFilter(ctx, perm, "customer")`. |
| **Không raw socket trong core** | Mọi quét Ping/TCP/SNMP đều nằm trong sidecar tùy chọn `tools/ipam-scanner`, giao tiếp với `plugins/ipam` qua `Deps.HTTP` allowlist `ipam-scanner.internal:8083` + Bearer token. |
| **IPv6 Safe Math** | Tuyệt đối không ép số lượng IP IPv6 vào `int64` (sẽ overflow với `/64` = $2^{64}$)! Dùng `math/big` hoặc tính % theo số bản ghi đã khai báo trên `big.Int` / hiển thị dạng `allocated_count` khi prefix IPv6 lớn hơn `/112`. |
| **OpenAPI & FE** | `plugins/ipam/api/ipam.openapi.yaml` đạt Spectral 0 lỗi, có `x-changelog`. Bundle gzip core `web` ≤ **152 KB**. |

---

## 3. Kiến trúc hệ thống & Luồng nghiệp vụ chuẩn

### 3.1. Sơ đồ mô hình dữ liệu & liên kết hệ sinh thái

```
  VRF (default / Customer-A / DMZ)  [scope_id]
   │
   ├── Site (HN-DC1 / HCM-DC2) ──► VLAN (100: Prod-Web, 200: Prod-DB)
   │
   └── Subnet Tree (PostgreSQL `cidr` + GiST inet_ops)
        └── 10.10.0.0/16  [is_folder = true — Master Container]
             ├── 10.10.1.0/24  [Leaf Subnet — VLAN 100 — GW 10.10.1.1]
             │    ├── IP Range: 10.10.1.100 - 10.10.1.150 (DHCP Pool)
             │    ├── IP Range: 10.10.1.240 - 10.10.1.250 (VIP / LB Pool)
             │    └── IP Addresses (`inet`, UNIQUE per vrf_id):
             │         ├── 10.10.1.1   [gateway, active]
             │         ├── 10.10.1.10  [active, web-01, eth0] ──soft-link──► plugins/inventory
             │         ├── 10.10.1.11  [reserved, web-02]
             │         └── 10.10.1.12  [quarantine until +7d]
             └── 10.10.2.0/24  [Leaf Subnet — VLAN 200]

  Liên kết Plugin:
   • plugins/inventory ◄── Slot UI (Tab IP trên Resource Detail + nút Cấp phát IP nhanh)
   • plugins/ansible   ◄── Service ipam.allocator / ipam_api.ip_summary
   • plugins/webhooks  ◄── Events: ipam.ip.allocated, ipam.subnet.threshold_exceeded, ipam.rogue_ip.detected
   • plugins/reports   ◄── DatasetProvider: ipam.subnets, ipam.addresses
   • plugins/ai_mcp    ◄── Tools: ipam_find_ip, ipam_list_subnets, ipam_allocate_ip (2-step confirm)
```

### 3.2. Thuật toán Cấp phát IP Nguyên tử (`:allocate`)
1. Nhận request `{ count: 1..16, preferred_ip?, range_id?, hostname, mac_address?, status: "active"|"reserved", inventory_resource_id?, interface_name? }` kèm header `Idempotency-Key`.
2. Mở transaction (`Deps.Tx`):
   - Khóa hàng `SELECT * FROM ipam.subnets WHERE id = $1 FOR UPDATE` (chống race condition hoàn toàn khi nhiều tiến trình cùng xin IP).
   - Kiểm tra `is_folder == false` và quyền/scope của actor.
   - Xác định dải tìm kiếm: nếu có `range_id` → `[range.start_ip, range.end_ip]`; nếu không → toàn bộ usable IP của subnet (bỏ địa chỉ network & broadcast với IPv4 prefix ≤ `/30`, giữ nguyên cả 2 IP nếu là point-to-point `/31` theo RFC 3021, và bỏ qua các `ip_ranges` có `exclude_from_auto_alloc = true` như DHCP pool).
   - Lấy danh sách IP đã tồn tại trong subnet (`ipam.ip_addresses` — kể cả `quarantine` chưa hết hạn `quarantine_until > now()`).
   - Tìm `count` IP trống nhỏ nhất kế tiếp (hoặc tái sử dụng IP `quarantine` đã hết hạn nếu `reuse_expired_quarantine = true`).
   - `INSERT INTO ipam.ip_addresses ...` + ghi `ipam.ip_history` (`action = 'allocated'`) + tính lại nhanh utilization (`used_count`, nếu vượt `warn_threshold_pct` hoặc `crit_threshold_pct` → enqueue/publish `ipam.subnet.threshold_exceeded`).
   - Phát event `ipam.ip.allocated` + ghi `Deps.Audit` trong cùng transaction!

### 3.3. Thuật toán Split Subnet (`:split`)
- Input: `{ new_prefix_len: 25 }` trên subnet `10.10.1.0/24` (chỉ cho phép tách leaf subnet).
- Transaction khóa `vrf_id`:
  - Tính danh sách child CIDR (`10.10.1.0/25`, `10.10.1.128/25`).
  - Kiểm tra không có `ip_ranges` nào cắt ngang ranh giới split (nếu có → trả `409 Conflict` chỉ rõ range bị cắt).
  - Chuyển subnet cũ thành `is_folder = true` (giữ nguyên làm node cha trên cây) HOẶC thay thế tùy chọn `keep_parent_as_folder: true` (mặc định `true`).
  - Tạo các child subnet mới, tự động **di chuyển (`UPDATE subnet_id`)** các IP đang tồn tại vào đúng child subnet chứa nó (`ip <<= child.cidr`).

### 3.4. Luồng Quét phát hiện mạng (Optional `tools/ipam-scanner`)
1. Job định kỳ `ipam.scan_dispatch` (chạy theo lịch `scan_interval_minutes` của từng subnet có `scan_enabled = true`) gửi danh sách CIDR cần quét tới `http://ipam-scanner.internal:8083/v1/scan` (Bearer auth, giới hạn tối đa `/22` = 1024 IP/lần quét để không làm nghẽn mạng).
2. Sidecar `tools/ipam-scanner` thực hiện ICMP Ping (hoặc TCP connect 22/80/443 nếu không có `CAP_NET_RAW`) + Reverse DNS (PTR) với rate limit gói tin (mặc định 100 pps), trả về danh sách `{ ip, alive, rtt_ms, ptr_hostname, mac? }`.
3. `plugins/ipam` đối chiếu với `ipam.ip_addresses`:
   - IP đã khai báo & `alive = true` → cập nhật `ping_status = 'online'`, `last_seen_at = now()`, cảnh báo nhẹ nếu `mac_address` thay đổi (`ipam.ip.mac_changed`).
   - IP đã khai báo `active` & `alive = false` liên tục quá `stale_after_days` → đánh dấu `ping_status = 'offline'`, hiện vào tab **Stale IPs**.
   - IP `alive = true` nhưng **CHƯA có trong `ipam.ip_addresses`** (và không nằm trong DHCP pool được loại trừ) → ghi vào bảng `ipam.discovered_hosts` (`status = 'rogue'`) + phát event `ipam.rogue_ip.detected` + gửi `Deps.Notify`! Admin có thể bấm 1 nút **"Approve & Register"** để nhập thành IP chính thức.

---

## 4. Manifest chuẩn (`plugins/ipam/plugin.yaml`)

> Đã kiểm tra khớp 100% với `tools/webkit-plugin/plugin.schema.json`.

```yaml
id: ipam
name:
  vi: Quản lý địa chỉ IP (IPAM)
  en: IP Address Management (IPAM)
description:
  vi: Quản lý VRF, VLAN, cây Subnet IPv4/IPv6, lưới IP trực quan, cấp phát tự động chống trùng và phát hiện IP lạ
  en: VRF, VLAN, hierarchical IPv4/IPv6 subnet tree, visual IP grid, atomic allocation, and optional network discovery
version: 1.0.0
webkit_compat: ">=1.0.0 <2.0.0"
default_enabled: true
can_disable: true
requires: []

backend:
  package: github.com/hieunyit/webkit/plugins/ipam/backend
  constructor: New
  csv_lists:
    - /ipam/subnets
    - /ipam/addresses
frontend:
  entry: frontend/index.ts
openapi: api/ipam.openapi.yaml

provides_services:
  - ipam.allocator

dependencies:
  - github.com/go-chi/chi/v5
  - github.com/google/uuid
  - github.com/jackc/pgx/v5

isolation: isolated
approval_mode: git
tier: standard
limits:
  timeout: 30s
  db_pool: 6
  job_workers: 3

capabilities:
  routes:
    - /ipam
  resources:
    - ipam_vrf
    - ipam_site
    - ipam_vlan
    - ipam_subnet
    - ipam_address
  permissions:
    - "ipam:*"
  audit_actions:
    - "ipam.*"
  events_publish:
    - "ipam.ip.*"
    - "ipam.subnet.*"
    - "ipam.rogue_ip.*"
  jobs:
    - ipam.scan_dispatch
    - ipam.quarantine_sweep
    - ipam.utilization_check
  core_read:
    - users_public
    - users_contact
  core_references:
    - users
  egress:
    - host: ipam-scanner.internal
      ports: [8083]
  secrets:
    - WEBKIT_PLUGIN_IPAM_SCANNER_TOKEN
  notify: true
  csv_exports:
    - /ipam/subnets
    - /ipam/addresses
    - ipam_subnets
    - ipam_addresses
  search: true
  saved_filters:
    - ipam_subnets
    - ipam_addresses
  settings:
    - "ipam.*"
  slots:
    - home.widgets
    - search.result
    - detail.tabs
  datasets:
    - ipam.subnets
    - ipam.addresses
  exports:
    - ip_summary
    - subnet_utilization
```

---

## 5. Schema Cơ sở dữ liệu (`plugins/ipam/backend/migrations/`)

File migration chính `202612240001_init.sql` (schema `ipam` + `ipam_api`):

```sql
-- +goose Up

-- 1. VRFs / Routing Domains (hỗ trợ không gian IP trùng nhau giữa các khách hàng / VPC)
CREATE TABLE ipam.vrfs (
    id                 uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    name               text NOT NULL CHECK (char_length(name) BETWEEN 1 AND 80),
    rd                 text NOT NULL DEFAULT '',                  -- Route Distinguisher (VD: 65001:100)
    enforce_unique     boolean NOT NULL DEFAULT true,             -- Cấm trùng IP/overlap leaf subnet trong VRF
    scope_id           uuid NULL,                                 -- Khách hàng sở hữu VRF (NULL = shared/global)
    description        text NOT NULL DEFAULT '',
    is_default         boolean NOT NULL DEFAULT false,
    created_by         uuid NULL REFERENCES core.users(id) ON DELETE SET NULL,
    created_at         timestamptz NOT NULL DEFAULT now(),
    updated_at         timestamptz NOT NULL DEFAULT now(),
    etag               text NOT NULL DEFAULT gen_random_uuid()::text,
    UNIQUE (name)
);

-- Seed sẵn 1 VRF mặc định 'global'
INSERT INTO ipam.vrfs (name, description, is_default)
VALUES ('global', 'Default global routing domain', true);

-- 2. Sites / Locations (Datacenter / Chi nhánh / Cloud Region)
CREATE TABLE ipam.sites (
    id                 uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    code               text NOT NULL UNIQUE CHECK (code ~ '^[a-z0-9][a-z0-9_-]{1,31}$'),
    name               text NOT NULL CHECK (char_length(name) BETWEEN 1 AND 120),
    region             text NOT NULL DEFAULT '',
    address            text NOT NULL DEFAULT '',
    scope_id           uuid NULL,
    description        text NOT NULL DEFAULT '',
    created_at         timestamptz NOT NULL DEFAULT now(),
    updated_at         timestamptz NOT NULL DEFAULT now(),
    etag               text NOT NULL DEFAULT gen_random_uuid()::text
);

-- 3. VLANs
CREATE TABLE ipam.vlans (
    id                 uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    site_id            uuid NULL REFERENCES ipam.sites(id) ON DELETE SET NULL,
    vid                int NOT NULL CHECK (vid BETWEEN 1 AND 4094),
    name               text NOT NULL CHECK (char_length(name) BETWEEN 1 AND 120),
    role               text NOT NULL DEFAULT 'general'
                       CHECK (role IN ('general','mgmt','prod','staging','dmz','storage','voice','guest')),
    status             text NOT NULL DEFAULT 'active' CHECK (status IN ('active','reserved','deprecated')),
    scope_id           uuid NULL,
    description        text NOT NULL DEFAULT '',
    created_at         timestamptz NOT NULL DEFAULT now(),
    updated_at         timestamptz NOT NULL DEFAULT now(),
    etag               text NOT NULL DEFAULT gen_random_uuid()::text,
    UNIQUE NULLS NOT DISTINCT (site_id, vid)
);
CREATE INDEX idx_ipam_vlans_site ON ipam.vlans (site_id, vid);

-- 4. Subnets / Prefixes (Cây phân cấp IPv4 & IPv6 native)
CREATE TABLE ipam.subnets (
    id                    uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    vrf_id                uuid NOT NULL REFERENCES ipam.vrfs(id) ON DELETE RESTRICT,
    parent_id             uuid NULL REFERENCES ipam.subnets(id) ON DELETE RESTRICT,
    site_id               uuid NULL REFERENCES ipam.sites(id) ON DELETE SET NULL,
    vlan_id               uuid NULL REFERENCES ipam.vlans(id) ON DELETE SET NULL,
    scope_id              uuid NULL,
    cidr                  cidr NOT NULL,                          -- Native IPv4/IPv6 CIDR
    ip_version            smallint GENERATED ALWAYS AS (family(cidr)) STORED, -- 4 hoặc 6
    name                  text NOT NULL DEFAULT '',
    description           text NOT NULL DEFAULT '',
    is_folder             boolean NOT NULL DEFAULT false,         -- true = Container/Master subnet (chỉ chứa child subnets)
    status                text NOT NULL DEFAULT 'active' CHECK (status IN ('active','reserved','deprecated')),
    gateway_ip            inet NULL,
    dns_servers           inet[] NOT NULL DEFAULT '{}',
    warn_threshold_pct    smallint NOT NULL DEFAULT 80 CHECK (warn_threshold_pct BETWEEN 10 AND 99),
    crit_threshold_pct    smallint NOT NULL DEFAULT 95 CHECK (crit_threshold_pct BETWEEN 15 AND 100),
    quarantine_days       int NOT NULL DEFAULT 7 CHECK (quarantine_days BETWEEN 0 AND 365),
    scan_enabled          boolean NOT NULL DEFAULT false,
    scan_interval_minutes int NOT NULL DEFAULT 60 CHECK (scan_interval_minutes BETWEEN 5 AND 1440),
    last_scanned_at       timestamptz NULL,
    labels                jsonb NOT NULL DEFAULT '{}'::jsonb,
    created_by            uuid NULL REFERENCES core.users(id) ON DELETE SET NULL,
    created_at            timestamptz NOT NULL DEFAULT now(),
    updated_at            timestamptz NOT NULL DEFAULT now(),
    etag                  text NOT NULL DEFAULT gen_random_uuid()::text,
    UNIQUE (vrf_id, cidr),
    CHECK (gateway_ip IS NULL OR (gateway_ip << cidr AND masklen(gateway_ip) IN (32, 128)))
);
CREATE INDEX idx_ipam_subnets_cidr_gist ON ipam.subnets USING gist (cidr inet_ops);
CREATE INDEX idx_ipam_subnets_vrf_parent ON ipam.subnets (vrf_id, parent_id, cidr);
CREATE INDEX idx_ipam_subnets_scope ON ipam.subnets (scope_id) WHERE scope_id IS NOT NULL;
CREATE INDEX idx_ipam_subnets_scan ON ipam.subnets (last_scanned_at NULLS FIRST) WHERE scan_enabled = true AND is_folder = false;

-- 5. IP Ranges / Pools (DHCP, VIP, MetalLB, Static block)
CREATE TABLE ipam.ip_ranges (
    id                      uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    subnet_id               uuid NOT NULL REFERENCES ipam.subnets(id) ON DELETE CASCADE,
    name                    text NOT NULL CHECK (char_length(name) BETWEEN 1 AND 120),
    role                    text NOT NULL DEFAULT 'dhcp' CHECK (role IN ('dhcp','vip','pool','static_block')),
    start_ip                inet NOT NULL,
    end_ip                  inet NOT NULL,
    exclude_from_auto_alloc boolean NOT NULL DEFAULT true,        -- Không lấy IP từ dải DHCP khi cấp phát tĩnh
    description             text NOT NULL DEFAULT '',
    created_at              timestamptz NOT NULL DEFAULT now(),
    updated_at              timestamptz NOT NULL DEFAULT now(),
    CHECK (start_ip <= end_ip AND family(start_ip) = family(end_ip))
);
CREATE INDEX idx_ipam_ranges_subnet ON ipam.ip_ranges (subnet_id, start_ip);

-- 6. IP Addresses
CREATE TABLE ipam.ip_addresses (
    id                    uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    vrf_id                uuid NOT NULL REFERENCES ipam.vrfs(id) ON DELETE RESTRICT,
    subnet_id             uuid NOT NULL REFERENCES ipam.subnets(id) ON DELETE RESTRICT,
    scope_id              uuid NULL,
    ip                    inet NOT NULL CHECK (masklen(ip) IN (32, 128)), -- Host address duy nhất (/32 hoặc /128)
    status                text NOT NULL DEFAULT 'active'
                          CHECK (status IN ('active','reserved','dhcp','deprecated','quarantine','offline')),
    is_gateway            boolean NOT NULL DEFAULT false,
    hostname              text NOT NULL DEFAULT '',
    fqdn                  text NOT NULL DEFAULT '',
    dns_ptr               text NOT NULL DEFAULT '',
    mac_address           macaddr NULL,
    device_label          text NOT NULL DEFAULT '',               -- Tên thiết bị (Switch, Firewall, VM...)
    interface_name        text NOT NULL DEFAULT '',               -- VD: eth0, ens192, bond0, vlan100
    is_primary            boolean NOT NULL DEFAULT false,
    inventory_resource_id uuid NULL,                              -- Soft-link tới plugins/inventory (0..N IP cho 1 server)
    owner_user_id         uuid NULL REFERENCES core.users(id) ON DELETE SET NULL,
    description           text NOT NULL DEFAULT '',
    labels                jsonb NOT NULL DEFAULT '{}'::jsonb,
    ping_status           text NOT NULL DEFAULT 'unknown' CHECK (ping_status IN ('online','offline','unknown')),
    last_seen_at          timestamptz NULL,
    quarantine_until      timestamptz NULL,
    created_by            uuid NULL REFERENCES core.users(id) ON DELETE SET NULL,
    created_at            timestamptz NOT NULL DEFAULT now(),
    updated_at            timestamptz NOT NULL DEFAULT now(),
    etag                  text NOT NULL DEFAULT gen_random_uuid()::text,
    UNIQUE (vrf_id, ip)
);
CREATE INDEX idx_ipam_ip_subnet_ip ON ipam.ip_addresses (subnet_id, ip ASC);
CREATE INDEX idx_ipam_ip_inventory ON ipam.ip_addresses (inventory_resource_id) WHERE inventory_resource_id IS NOT NULL;
CREATE INDEX idx_ipam_ip_mac ON ipam.ip_addresses (mac_address) WHERE mac_address IS NOT NULL;
CREATE INDEX idx_ipam_ip_hostname ON ipam.ip_addresses (lower(hostname)) WHERE hostname <> '';
CREATE INDEX idx_ipam_ip_scope ON ipam.ip_addresses (scope_id) WHERE scope_id IS NOT NULL;
CREATE INDEX idx_ipam_ip_quarantine ON ipam.ip_addresses (quarantine_until) WHERE status = 'quarantine';

-- 7. Lịch sử thay đổi IP (Audit chi tiết vòng đời 1 địa chỉ IP)
CREATE TABLE ipam.ip_history (
    id                uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    vrf_id            uuid NOT NULL REFERENCES ipam.vrfs(id) ON DELETE CASCADE,
    subnet_id         uuid NULL REFERENCES ipam.subnets(id) ON DELETE SET NULL,
    ip                inet NOT NULL,
    action            text NOT NULL CHECK (action IN ('allocated','updated','released','quarantined','reclaimed','mac_changed')),
    old_values        jsonb NOT NULL DEFAULT '{}'::jsonb,
    new_values        jsonb NOT NULL DEFAULT '{}'::jsonb,
    actor_id          uuid NULL REFERENCES core.users(id) ON DELETE SET NULL,
    note              text NOT NULL DEFAULT '',
    created_at        timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX idx_ipam_history_vrf_ip ON ipam.ip_history (vrf_id, ip, created_at DESC);

-- 8. Rogue / Discovered Hosts (từ optional tools/ipam-scanner)
CREATE TABLE ipam.discovered_hosts (
    id                uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    vrf_id            uuid NOT NULL REFERENCES ipam.vrfs(id) ON DELETE CASCADE,
    subnet_id         uuid NOT NULL REFERENCES ipam.subnets(id) ON DELETE CASCADE,
    ip                inet NOT NULL,
    mac_address       macaddr NULL,
    ptr_hostname      text NOT NULL DEFAULT '',
    open_ports        int[] NOT NULL DEFAULT '{}',
    status            text NOT NULL DEFAULT 'rogue' CHECK (status IN ('rogue','approved','ignored')),
    first_seen_at     timestamptz NOT NULL DEFAULT now(),
    last_seen_at      timestamptz NOT NULL DEFAULT now(),
    resolved_by       uuid NULL REFERENCES core.users(id) ON DELETE SET NULL,
    resolved_at       timestamptz NULL,
    UNIQUE (vrf_id, ip)
);
CREATE INDEX idx_ipam_discovered_subnet ON ipam.discovered_hosts (subnet_id, status) WHERE status = 'rogue';

-- 9. Exported views cho plugins khác (ipam_api)
CREATE VIEW ipam_api.ip_summary WITH (security_barrier) AS
    SELECT
        a.id,
        a.vrf_id,
        v.name AS vrf_name,
        a.subnet_id,
        s.cidr AS subnet_cidr,
        a.scope_id,
        a.ip,
        a.status,
        a.hostname,
        a.fqdn,
        a.mac_address,
        a.interface_name,
        a.is_primary,
        a.inventory_resource_id,
        a.ping_status,
        a.last_seen_at
    FROM ipam.ip_addresses a
    JOIN ipam.vrfs v ON v.id = a.vrf_id
    JOIN ipam.subnets s ON s.id = a.subnet_id;

CREATE VIEW ipam_api.subnet_utilization WITH (security_barrier) AS
    SELECT
        s.id AS subnet_id,
        s.vrf_id,
        s.site_id,
        s.vlan_id,
        s.scope_id,
        s.cidr,
        s.ip_version,
        s.is_folder,
        s.status,
        count(a.id)::bigint AS allocated_total,
        count(a.id) FILTER (WHERE a.status = 'active')::bigint AS active_count,
        count(a.id) FILTER (WHERE a.status = 'reserved')::bigint AS reserved_count,
        count(a.id) FILTER (WHERE a.status = 'quarantine')::bigint AS quarantine_count
    FROM ipam.subnets s
    LEFT JOIN ipam.ip_addresses a ON a.subnet_id = s.id
    GROUP BY s.id;
```

---

## 6. Đặc tả API REST (`plugins/ipam/api/ipam.openapi.yaml`)

| Nhóm | Method & Path | Quyền | Ghi chú |
|---|---|---|---|
| **VRFs** | `GET/POST /ipam/vrfs`, `GET/PATCH/DELETE /ipam/vrfs/{id}` | `ipam:read` / `ipam:write` | Không cho xóa VRF còn subnet hoặc `is_default = true` |
| **Sites & VLANs** | `GET/POST /ipam/sites`, `PATCH/DELETE /ipam/sites/{id}` | `ipam:read` / `ipam:write` | Quản lý Datacenter/Location |
| | `GET/POST /ipam/vlans`, `PATCH/DELETE /ipam/vlans/{id}` | `ipam:read` / `ipam:write` | Filter `site_id`, `role`, `vid` |
| **Subnets** | `GET /ipam/subnets` | `ipam:read` | Hỗ trợ `view=flat\|tree`, `vrf_id`, `site_id`, `vlan_id`, `ip_version`, `contains_ip` (tìm subnet chứa 1 IP!), `Accept: text/csv` |
| | `POST /ipam/subnets` | `ipam:write` | Tự động gắn `parent_id` gần nhất chứa nó + khóa advisory theo `vrf_id` chống overlap |
| | `GET /ipam/subnets/{id}` | `ipam:read` | Kèm `utilization` (`usable_total`, `used`, `free`, `percent`, `ranges[]`) |
| | `PATCH/DELETE /ipam/subnets/{id}` | `ipam:write` / `ipam:delete` | `If-Match` ETag; chặn xóa nếu còn IP `active` (trừ khi `force` bởi `ipam:delete`) |
| | `GET /ipam/subnets/{id}/grid` | `ipam:read` | Trả về bitmap/grid gọn cho IPv4 `/22`..`/30` (danh sách offset 0..N với `status`, `ip`, `hostname`, `mac`, `range_role`, `rogue`) |
| | `GET /ipam/subnets/{id}/next-available-prefix` | `ipam:read` | Query `?prefix_len=26&count=5` → gợi ý các CIDR con còn trống trong Master Subnet |
| | `POST /ipam/subnets/{id}:split` | `ipam:write` | Tách subnet thành các child subnet nhỏ hơn, tự chuyển IP cũ vào đúng child |
| | `POST /ipam/subnets/{id}:allocate` | `ipam:allocate` | `Idempotency-Key`; cấp phát nguyên tử 1..16 IP trống tiếp theo |
| | `POST /ipam/subnets/{id}:scan` | `ipam:scan` | Kích hoạt quét ngay (nếu có `tools/ipam-scanner`) |
| | `GET /ipam/subnets/{id}/export` | `ipam:read` | `?format=hosts\|bind_fwd\|bind_ptr\|ansible_yaml` |
| **IP Ranges** | `GET/POST /ipam/subnets/{id}/ranges`, `PATCH/DELETE /ipam/ranges/{id}` | `ipam:read` / `ipam:write` | Validate `start_ip`/`end_ip` nằm trong subnet & không chồng chéo range khác |
| **IP Addresses** | `GET /ipam/addresses` | `ipam:read` | Tìm theo IP chính xác, CIDR (`in_cidr=10.10.0.0/16`), MAC, hostname, `inventory_resource_id`, `status`, `ping_status`, `Accept: text/csv` |
| | `POST /ipam/addresses` | `ipam:allocate` | Đăng ký 1 IP cụ thể (chống trùng theo `vrf_id + ip`, validate nằm trong leaf subnet) |
| | `GET/PATCH/DELETE /ipam/addresses/{id}` | `ipam:read` / `ipam:write` | `If-Match` ETag; `DELETE` hỗ trợ `?mode=quarantine\|hard` (mặc định chuyển sang `quarantine` theo `quarantine_days` của subnet!) |
| | `POST /ipam/addresses:batch-release` | `ipam:write` | Thu hồi hàng loạt IP (tối đa 100 IP/request) |
| | `GET /ipam/addresses/history` | `ipam:read` | Tra cứu lịch sử theo `vrf_id` + `ip` |
| **Discovery** | `GET /ipam/discovered` | `ipam:read` | Danh sách Rogue IP phát hiện được |
| | `POST /ipam/discovered/{id}:approve` | `ipam:allocate` | Nhập Rogue IP thành IP chính thức trong IPAM |
| | `POST /ipam/discovered/{id}:ignore` | `ipam:write` | Bỏ qua cảnh báo |
| **Tools** | `GET /ipam/calculator` | `ipam:read` | `?cidr=10.10.1.0/24` → trả network, broadcast, first/last usable, wildcard mask, IPv6/IPv4 info |

---

## 7. Ma trận RBAC & Audit Actions (AUD-04 Allowlist)

### 7.1. Quyền RBAC (6 quyền chuẩn NetOps)

| Mã quyền | Mô tả | Viewer | Editor | Owner |
|---|---|:---:|:---:|:---:|
| `ipam:read` | Xem VRF, Site, VLAN, Subnet tree, IP Grid, lịch sử IP, export | ✓ | ✓ | ✓ |
| `ipam:allocate` | Xin cấp phát IP mới (`:allocate`), tạo IP, duyệt Rogue IP | — | ✓ | ✓ |
| `ipam:write` | Tạo/sửa VRF/Site/VLAN/Subnet/Range, split subnet, sửa/thu hồi IP | — | ✓ | ✓ |
| `ipam:scan` | Bật/tắt & kích hoạt quét mạng qua scanner sidecar | — | ✓ | ✓ |
| `ipam:delete` | Xóa Subnet/VRF/hard-delete IP ngay (bỏ qua quarantine) | — | — | ✓ |
| `ipam:admin` | Cấu hình settings IPAM, xóa dữ liệu hàng loạt | — | — | ✓ |

### 7.2. Audit Actions (`ipam.*`)
- `ipam.vrf_created`, `ipam.vrf_updated`, `ipam.vrf_deleted`
- `ipam.subnet_created`, `ipam.subnet_updated`, `ipam.subnet_split`, `ipam.subnet_deleted`
- `ipam.ip_allocated`, `ipam.ip_updated`, `ipam.ip_released`, `ipam.ip_deleted`, `ipam.ip_batch_released`
- `ipam.scan_triggered`, `ipam.rogue_approved`, `ipam.rogue_ignored`

---

## 8. Security Checklist Bắt buộc

1. **Chống Race Condition cấp phát IP**: Mọi thao tác `:allocate`, `POST /addresses`, `POST /subnets`, `:split` đều dùng transaction + khóa hàng (`FOR UPDATE` trên subnet) hoặc `pg_advisory_xact_lock(hashtext(vrf_id::text))` kết hợp `UNIQUE (vrf_id, ip)`.
2. **Chống Leo thang Phạm vi (Scope Isolation)**: User bị giới hạn `scope_id = Customer A` chỉ thấy và chỉ cấp phát IP trong VRF/Subnet thuộc `Customer A`; không được tra cứu ngược IP thuộc `Customer B` qua `?contains_ip=` hay Global Search.
3. **Chống Lạm dụng Scanner (Network Flooding)**:
   - Sidecar `tools/ipam-scanner` chỉ chấp nhận quét các CIDR nằm trong **Allowlist CIDR nội bộ** khai trong env `SCANNER_ALLOWED_CIDRS` (VD `10.0.0.0/8,172.16.0.0/12,192.168.0.0/16`) → **tuyệt đối từ chối quét IP Public Internet** để tránh biến hệ thống thành công cụ port-scan ra ngoài!
   - Cứng giới hạn tốc độ gói tin (`max_pps = 100`), tối đa `/22` (1024 host) mỗi job, tối đa 1 job quét song song mỗi site.
4. **An toàn IPv6 & DoS tính toán**: Không bao giờ lặp từng IP trên subnet IPv6 rộng (`/64`) để render Grid! Endpoint `/grid` chỉ mở cho subnet có số host ≤ **1024** (`/22` IPv4 hoặc `/118` IPv6); subnet lớn hơn trả `400` kèm hướng dẫn xem dạng bảng phân trang cursor.
5. **Chống CSV Formula Injection**: Khi export CSV danh sách Subnet/IP, dùng chuẩn escape CSV của Webkit (`=`, `+`, `-`, `@` ở đầu cell hostname/description).

---

## 9. Đặc tả Giao diện Frontend (`plugins/ipam/frontend/`)

Tuân thủ thiết kế trực quan kiểu **phpIPAM + NetBox** trên nền Design System Webkit (dùng hoàn toàn CSS token `--wk-*`, dark/light mode chuẩn WCAG AA):

1. **Route chính `/ipam` (`HubPage` 5 tab)**:
   - **Tab 1 — Subnets (Cây CIDR & Chi tiết)**:
     - Bố cục 2 cột (Split View — responsive thu gọn trên mobile):
       - **Cột trái**: Bộ lọc VRF / Site + **Cây Subnet phân cấp** (thu gọn/mở rộng Master → Child), mỗi dòng hiện CIDR (`monospace`), tên, VLAN badge và **thanh % Utilization mini** (xanh <80%, vàng 80–94%, đỏ ≥95%).
       - **Cột phải (Subnet Detail)**: Header KPI (Used / Reserved / DHCP / Free / Gateway / VLAN) + thanh công cụ (**Cấp phát IP tiếp theo**, **Split Subnet**, **Tìm dải con trống**, **Export `/etc/hosts` / DNS / Ansible**, **Quét ngay**).
       - Chuyển đổi tức thì giữa 2 chế độ xem:
         - **Visual IP Grid (Bitmap 0..255)**: Lưới ô vuông mã màu rõ ràng (Free / Active / Reserved / DHCP / Quarantine / Gateway / Rogue) — hover hiện Tooltip (IP, Hostname, MAC, Thiết bị, Ping dot xanh/đỏ); click ô trống mở ngay form cấp phát điền sẵn IP; click ô đã dùng mở Drawer sửa/thu hồi/xem lịch sử!
         - **Table View**: Bảng phân trang cho mọi cỡ subnet (IPv4 & IPv6), lọc theo status/ping/search.
   - **Tab 2 — Global IP Search**: Ô tìm kiếm nhanh 1 dòng nhập IP (`10.10.1.45`), CIDR (`10.10.0.0/16`), MAC (`aa:bb:cc:...`), Hostname hoặc Thiết bị → trả kết quả tức thì kèm vị trí VRF/Subnet.
   - **Tab 3 — VLANs & Sites**: Quản lý Datacenter/Chi nhánh và bảng VLAN (`1..4094`) kèm số subnet đang gắn.
   - **Tab 4 — VRFs**: Quản lý Routing Domains & Scope khách hàng.
   - **Tab 5 — Discovery & Alerts**: Danh sách **Rogue IPs** (nút 1-click **Approve & Register** / **Ignore**), **Stale IPs** (offline lâu ngày), và **Subnets sắp đầy (>80%)**.
2. **CIDR Calculator Drawer**: Nút máy tính IP trên header mở công cụ tính nhanh IPv4/IPv6 CIDR ngay tại chỗ.
3. **Tích hợp Slot sang `plugins/inventory` & Dashboard**:
   - **`detail.tabs` trên trang chi tiết Resource của `plugins/inventory`**: Hiển thị danh sách IP đang gắn cho server (Interface, IP, Subnet/VLAN, Ping status) + nút **"Cấp phát thêm IP"** gọi thẳng `POST /ipam/subnets/{id}:allocate`.
   - **`home.widgets`**: Thẻ "IPAM Overview" (Top 5 Subnet sắp đầy + số Rogue IP chưa xử lý).
   - **`search.result`**: Gõ địa chỉ IP hoặc hostname ở Global Search bar trên cùng của Webkit → nhảy thẳng tới IP đó!

---

## 10. Phân công thực thi cho Agent (Wave V) & Tiêu chí hoàn thành

### 10.1. Phân chia 4 luồng việc song song

| Agent | Phạm vi & File sở hữu | DB Test | Test prefix |
|---|---|---|---|
| **V1 — Optional Network Scanner Sidecar & Dev Stack** | • `tools/ipam-scanner/` (Go module riêng: Bearer auth, cứng `SCANNER_ALLOWED_CIDRS` chặn public IP, TCP/ICMP probe rate-limited 100 pps, Reverse DNS PTR, tối đa `/22`/lần, Dockerfile).<br>• `docker-compose.ipam.yml` (chạy `ipam-scanner` + 3 container target giả lập trên mạng bridge riêng để test phát hiện online/rogue thật). | — | `TestV_1_*` |
| **V2 — Plugin Backend: Spec, DB, VRF/Site/VLAN/Subnet Tree & Split/Calc** | • `plugins/ipam/plugin.yaml`, `plugins/ipam/api/ipam.openapi.yaml` (Spectral 0 lỗi), migrations (`cidr`/`inet`/`macaddr`/GiST), `sqlc`.<br>• CRUD VRFs, Sites, VLANs, Subnets (auto parent resolution, advisory-lock chống overlap, IPv4/IPv6 `big.Int` utilization, `:split`, `next-available-prefix`, `/calculator`, `/ranges`, `/export` hosts/BIND/Ansible, CSV export). | `webkit_v2` | `TestV_2_*` |
| **V3 — Plugin Backend: Atomic IP Allocation, History, Discovery, RBAC & Integration** | • CRUD `ip_addresses`, `POST /subnets/{id}:allocate` (atomic `FOR UPDATE` + `Idempotency-Key` + concurrency race test 20 goroutine), `GET /subnets/{id}/grid`, release/quarantine sweep job, `ip_history`.<br>• Discovery jobs (`ipam.scan_dispatch`, Rogue IP approve/ignore, utilization threshold alert), exported service `ipam.allocator`, `SearchProvider`, `DatasetProvider` (`ipam.subnets`, `ipam.addresses`), RBAC (6 quyền), Audit Allowlist. | `webkit_v3` | `TestV_3_*` |
| **V4 — Plugin Frontend (Tree + IP Grid), Inventory Slot & Real E2E** | • `plugins/ipam/frontend/` (`index.ts`, `api/`, `i18n/{vi,en}.json`, `HubPage` 5 tab, Split-View Subnet Tree, **Visual IP Grid 0..255**, Allocate/Split/Calculator Drawers, Discovery Rogue tab, `detail.tabs` slot cho `plugins/inventory`, `home.widgets`, `search.result`).<br>• Chạy `make plugin-sync`, `npm run gen:api`, Vitest + axe a11y + Playwright E2E thật (tạo VRF → tạo `/24` → chia `/25` → cấp phát IP trên Grid + test chống trùng → gắn server Inventory → test scanner phát hiện Rogue IP & Approve). | `webkit_v4` | `TestV_4_*` |

### 10.2. Tiêu chí nghiệm thu bắt buộc (Definition of Done)
- `make test`, `make lint`, `make plugin-check`, `cd tools/webkit-plugin && npm test` PASS 100%.
- Spectral lint trên `plugins/ipam/api/ipam.openapi.yaml` 0 lỗi.
- `cd web && npm run verify` PASS (bundle ≤ **152 KB gzip**).
- Test kỹ thuật bắt buộc PASS:
  - Concurrency test: 20 goroutine gọi `:allocate` đồng thời trên cùng 1 `/24` → trả về **20 IP hoàn toàn khác nhau**, không deadlock, không trùng.
  - Overlap test: 2 VRF khác nhau được tạo cùng `10.10.0.0/24`; trong cùng 1 VRF tạo subnet chồng chéo bị `409 Conflict`.
  - IPv6 test: tạo `2001:db8:abcd::/64`, cấp phát IP không tràn `int64`, `/grid` từ chối lịch sự `400`.
  - Scanner security test: từ chối quét IP public (`8.8.8.8/32`, `1.1.1.0/24`).
- Cập nhật `docs/progress/V1.md`..`V4.md` và `CHANGELOG.md`.
