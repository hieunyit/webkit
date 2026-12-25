# Kế hoạch triển khai Plugin `plugins/ansible` (AWX-lite cho Webkit)

> **Tài liệu giao việc cho Agent (Wave S).** Mọi quyết định kiến trúc, bảo mật, schema DB, hợp đồng API, giao diện UI, phân công agent và tiêu chí nghiệm thu đều nằm trong file này.

---

## 1. Mục tiêu & Yêu cầu đã chốt

Xây dựng plugin **`plugins/ansible`** (tham khảo AWX / Ansible Automation Platform, tối ưu riêng cho Webkit) đáp ứng đầy đủ các yêu cầu sau:

1. **Tách Control Plane và Execution Plane**:
   - `plugins/ansible` chạy trong Webkit ở mức **`isolation: isolated`** (`approval_mode: git`).
   - Thực thi `ansible-playbook`, `ansible-vault`, `ansible-inventory`, `git` trên **1 Remote Ansible Server** thông qua **SSH bằng 1 tài khoản chung** (thông qua sidecar nhẹ `tools/ansible-ssh-executor` giao tiếp với Webkit qua `Deps.HTTP` nội bộ — giữ sạch `pluginlint` & Distroless `readOnlyRootFilesystem`).
2. **Playbook & Biến môi trường trên Git (`ansible-vault`)**:
   - Playbook, roles, `group_vars`, `host_vars` và các file bí mật `ansible-vault` nằm trên Git repo.
   - **Mật khẩu `ansible-vault` lưu mã hóa trong Webkit** (AES-256-GCM với master key từ `Deps.Secrets`), dùng cho **2 mục đích**:
     - Truyền tạm vào `/dev/shm/wk-vault-<job_id>` (RAM `tmpfs`, quyền `0600`, xóa ngay khi xong) lúc chạy playbook.
     - Giải mã, cho phép sửa file vault trên UI Webkit (đòi quyền `ansible.vault:read|edit` + phiên **`elevated` MFA**), mã hóa lại bằng `ansible-vault encrypt`, và **tự động `git commit` + `git push` lên Git**.
3. **Liên kết mềm `plugins/inventory` ↔ `plugins/ansible` (KHÔNG ép map 1-1)**:
   - `plugins/inventory` là **Kho tài sản (CMDB)**; `plugins/ansible` sở hữu **Ansible Inventory độc lập** (nhiều inventory theo mục đích, cây nhóm `children`, `group_vars`, `host_vars`, alias, host thủ công).
   - Mỗi `ansible.hosts` có cột `inventory_resource_id uuid NULL` tham chiếu lỏng về `plugins/inventory` (1 resource có thể gắn vào 0, 1 hoặc nhiều Ansible Inventory).
   - **Chế độ đồng bộ Inventory → Git theo cấu hình từng Inventory (`sync_mode`)**:
     - **`manual` (Mặc định)**: Khi `plugins/inventory` thay đổi hoặc Ops sửa tay trên Ansible, chỉ ghi nhận **Drift / Pending changes**, hiển thị Diff xem trước để Ops chọn áp dụng/giữ nguyên bản sửa tay rồi mới bấm **"Commit & Push lên Git"**.
     - **`auto` (Tùy chọn theo từng Inventory)**: Tự đồng bộ các trường không bị khóa (`locked_fields`), debounce 5 giây, tự `commit/push` vào file quản lý riêng `inventories/<env>/hosts.webkit.yml` (chạy song song với `hosts.manual.yml` & `vault.yml` trên Git, không bao giờ ghi đè file viết tay).
   - Hỗ trợ **liên kết UI 2 chiều**: chọn nhiều server trong `plugins/inventory` → bấm "Đưa vào Ansible Inventory..." hoặc "Chạy Playbook" (`list.bulkActions` slot).
4. **Chọn phạm vi chạy linh hoạt**:
   - Hỗ trợ chạy trên **`all`** (chỉ khi user có quyền phủ toàn bộ host của inventory), theo **nhiều Groups**, hoặc **tick chọn từng Host** cụ thể (`--limit`), kèm tùy chọn **`--check --diff`** (chạy thử) và `--tags`.
5. **Lịch sử chạy & Log lưu trong PostgreSQL**:
   - Lưu đầy đủ lịch sử chạy (`ansible.jobs`), stream log realtime qua SSE (`module.Streaming()`), ghi chi tiết theo lô vào `ansible.job_events`, và nén toàn bộ log thành gzip trong `ansible.job_logs` (tách TOAST khỏi bảng `jobs`), có job retention dọn `job_events` theo lô.
6. **Audit & RBAC đầy đủ**:
   - Ghi Audit lõi (`Deps.Audit`) rõ **user nào chạy**, commit Git nào, target nào, ai xem/sửa key nào của Vault (tuyệt đối không ghi giá trị bí mật), ai đồng bộ Git.
   - Đủ **11 quyền RBAC chi tiết** (hỗ trợ `ScopeRef` kế thừa `inventory.customer` + ánh xạ vai trò `Owner`/`Editor`/`Viewer`).

---

## 2. Quy chuẩn & Ràng buộc bắt buộc của Webkit

Mọi agent thực thi PHẢI tuân thủ:
- Đọc trước: `docs/DECISIONS.md` (mục `Ba mức cách ly plugin`), `docs/plans/plugin-contract.md`, `docs/guides/plugins.md`, `docs/guides/module-authoring.md`, `docs/guides/public-api.md`.
- **Điều kiện tiên quyết**: Đợt Wave R (3 mức cách ly, `DatasetProvider`, `Deps.Storage`) đã ổn định và sạch CI.
- **Go**: Chạy qua Docker (`make test`, `make lint`); chỉ import **public Go packages** (`go/internal/apisurface/apisurface_test.go`); không sửa tay code `sqlc` sinh ra; migration SQL **chỉ chạm schema `ansible`** (cho phép `REFERENCES core.users(id) ON DELETE SET NULL` theo luật `isolated`).
- **API**: Thông điệp lỗi **tiếng Anh 100%** (Frontend dịch theo `code` trong `errorText.ts`); OpenAPI 3.1 trong `plugins/ansible/api/ansible.openapi.yaml` có `info.x-changelog` khớp `info.version`, đạt **0 lỗi Spectral**; `PATCH` dùng `module.MergePatch()` + `If-Match`/`ETag` (412/428); thao tác nhạy cảm dùng `elevated` MFA.
- **Frontend**: Dùng chuẩn template `@hieunyit/webkit-ui` (`HubPage`, `ListPage`, `DetailPage`, `FormDialog`, `SchemaForm`, `ConfirmDialog`, `DataTable`, `BulkActionBar`, `DataRegion`); **lazy-load toàn bộ pages/modals/console viewer** để giữ initial bundle **`≤ 152 KB gzip`**; đạt `check:i18n`, `check:contrast` (WCAG AA), `check:css-vars`, `knip`, `eslint` (`noInlineConfig: true` cho plugin).
- **Log keys**: Mọi key `slog` mới trong code lõi (nếu có) phải nằm trong SEC-11 allowlist (`source_keys_allowlisted_test.go`).

---

## 3. Kiến trúc hệ thống & 6 Luồng nghiệp vụ chuẩn

### 3.1. Sơ đồ kết nối
```text
Webkit Frontend (@webkit-plugin/ansible)
  │  API /api/v1/ansible/*  +  SSE /api/v1/ansible/jobs/{id}/events:stream
  ▼
Webkit Backend (plugins/ansible/backend — isolation: isolated)
  ├── Đọc view công khai inventory_api.resources_summary (plugin_read: [inventory])
  ├── Nghe event inventory.resource.* (Deps.Events)
  ├── Ghi Audit (Deps.Audit), Jobs/Cron (Deps.Jobs), Thông báo (Deps.Notify)
  ├── Hàng đợi ghi Git tuần tự (ansible.git_write — tránh đụng độ Vault & Inventory)
  ├── Lưu lịch sử & log trong schema Postgres `ansible.*`
  └── Gọi HTTP nội bộ qua Deps.HTTP (egress allowlist)
        ▼
Sidecar: tools/ansible-ssh-executor (Container Go nhỏ, ~10 MB RAM)
  ├── Giữ SSH private key tài khoản chung + known_hosts đã pin (từ Secret)
  ├── API nội bộ được bảo vệ bằng shared bearer token (WEBKIT_PLUGIN_ANSIBLE_EXECUTOR_TOKEN)
  ├── Mở kết nối SSH tới Remote Ansible Server, stream events/stdout theo lô 300–500ms
  └── Lọc/che secret (redaction) trước khi trả về Control Plane
        ▼  SSH (1 tài khoản chung, vd: ansible@ansible-ctrl.internal)
Remote Ansible Server (có sẵn git, python3, ansible-playbook, ansible-vault, ansible-inventory)
  ├── Bare mirror cache: /var/tmp/wk-ansible/repos/<project_id>.git (khóa bằng flock)
  ├── Workspace cô lập từng job: /var/tmp/wk-ansible/runs/<job_id>/
  ├── File mật khẩu Vault tạm trên RAM: /dev/shm/wk-vault-<id> (chmod 0600, trap rm EXIT)
  └── Kết nối SSH tới các máy chủ đích + git pull/push tới Git Repo
```

### 3.2. Chi tiết 6 luồng xử lý
1. **Sync Git → Webkit (`POST /ansible/projects/{id}:sync`)**:
   - Sidecar SSH vào Remote Ansible Server: `flock` bare repo → `git fetch --prune` → checkout tạm nhánh cấu hình → quét danh sách `playbooks/**/*.yml` (loại trừ `roles/`, `group_vars/`, `host_vars/`, `inventories/`), danh sách thư mục `inventories/*/` và danh sách file vault (file bắt đầu bằng `$ANSIBLE_VAULT;`).
   - Cập nhật `ansible.projects.last_commit_sha`, `playbooks`, `vault_files`, `last_synced_at`.
2. **Quản lý Ansible Inventory & Drift từ `plugins/inventory`**:
   - Ops có thể tạo nhiều `ansible.inventories` (mỗi cái ánh xạ 1 file quản lý trên Git, vd `inventories/production/hosts.webkit.yml`).
   - Ops tự do quản lý cây `groups` (có `children`), `group_vars`, `hosts` (thêm thủ công hoặc **Import từ `plugins/inventory`** theo filter `kind=server`, `scope`, `labels`), `host_vars`, `locked_fields`, `is_enabled`.
   - **Phát hiện Drift**: Khi `plugins/inventory` phát sự kiện `inventory.resource.*` (hoặc khi mở tab Drift), backend đối chiếu `inventory_api.resources_summary` với `ansible.hosts` (theo `inventory_resource_id`):
     - *New*: Server `active` khớp `import_filter` nhưng chưa có trong `ansible.hosts`.
     - *Changed*: Trường được ánh xạ (vd `ansible_host` / `name`) khác giá trị hiện tại và không nằm trong `locked_fields`.
     - *Archived/Deleted*: Resource gốc đã `archived`/xóa nhưng `ansible.hosts.is_enabled` vẫn `true`.
   - **Chế độ `manual` (mặc định)**: Chỉ cập nhật `has_pending_changes = true` + `pending_changes_count`. Ops duyệt từng mục Drift → xem Diff YAML (`GET .../inventories/{id}:diff`) → bấm **"Commit & Push lên Git"** (`POST .../inventories/{id}:pushGit`, yêu cầu `If-Match`).
   - **Chế độ `auto` (tùy chọn từng Inventory)**: Tự áp các thay đổi không bị khóa trong `locked_fields` (tự disable host khi resource `archived`, không xóa `groups`/`children`/`host_vars` sửa tay), debounce 5 giây → đẩy job `ansible.git_write` → render `hosts.webkit.yml` → `git pull --rebase` → nếu `git diff --quiet` bỏ qua, có đổi thì `commit` + `push`.
3. **Sửa file `ansible-vault` trên UI & Auto Commit/Push**:
   - Giải mã xem (`POST /ansible/projects/{id}/vault-files:decrypt`): cần `ansible.vault:read` + `elevated` MFA. Trả về `git_blob_sha` (dùng làm `ETag`), danh sách keys (mặc định UI che `••••`; chế độ xem giá trị có nút Hiện từng key hoặc raw YAML), ghi Audit `ansible.vault.viewed` (**chỉ ghi `file_path` & tên key, KHÔNG ghi giá trị**).
   - Lưu sửa (`PUT /ansible/projects/{id}/vault-files`): cần `ansible.vault:edit` + `elevated` MFA + `If-Match: "<git_blob_sha>"`. Validate YAML hợp lệ → đẩy qua **hàng đợi ghi Git tuần tự `ansible.git_write`**: `git pull --rebase` → xác nhận `blob_sha` khớp (lệch trả `412 etag_mismatch`) → `ansible-vault encrypt` bằng vault key giải mã từ `ansible.vault_keys` → `git commit -m "chore(vault): update <file> by <actor_email>"` → `git push` → ghi Audit `ansible.vault.updated` (`git_commit_sha`, `keys_added`, `keys_changed`, `keys_removed` — **0 plaintext value**).
4. **Chạy Playbook (`POST /ansible/jobs`)**:
   - Input: `project_id`, `inventory_id`, `playbook` (phải nằm trong allowlist `project.playbooks`), `template_id` (tuỳ chọn), `target_mode` (`all` | `groups` | `hosts`), `target_groups[]`, `target_hosts[]`, `check_mode` (bool), `tags[]`, `skip_tags[]`, `extra_vars` (object đã lọc chặt), `verbosity` (`0..3`).
   - Kiểm tra RBAC & Scope:
     - Kiểm `ansible.job:execute` trên scope của inventory/template.
     - Nếu `target_mode == "all"`: kiểm actor có quyền `ansible.job:execute` bao phủ **toàn bộ host đang bật** trong inventory (nếu actor chỉ có quyền scoped hẹp → từ chối `403 permission_denied`; UI chỉ hiện nút chọn các host trong phạm vi của actor).
     - Nếu `target_mode == "hosts"|"groups"`: mọi host khớp phải tồn tại trong `ansible.hosts`, `is_enabled = true`, và nằm trong phạm vi quyền của actor.
     - Nếu `template.require_elevated` hoặc `inventory.is_production && target_mode == "all"` → bắt buộc `elevated` MFA.
   - Tạo bản ghi `ansible.jobs` (`status = queued`), ghi Audit `ansible.job.launch` trong cùng tx, đưa job vào `Deps.Jobs` (`ansible.run_job`).
   - Worker gọi Sidecar chạy `ansible-playbook`:
     - Workspace riêng `/var/tmp/wk-ansible/runs/<job_id>/` (clone/worktree từ bare repo tại commit cố định `git_commit_sha`).
     - Truyền `extra_vars` qua file JSON `-e @vars.json` (chặn cứng mọi key `ansible_*` nguy hiểm).
     - Truyền vault password vào `/dev/shm/wk-vault-<job_id>` (`0600`, `trap rm EXIT`), gắn `--vault-password-file` (hoặc `--vault-id`).
     - Lưu PID vào `runs/<job_id>/pid` để `POST /ansible/jobs/{id}:cancel` gửi `SIGINT → SIGTERM → SIGKILL` qua kết nối SSH phụ.
5. **Streaming Live Log & Lưu trữ DB**:
   - Sidecar đọc stdout/callback JSONL từ `ansible-playbook`, chạy bộ **secret redaction**, gom lô mỗi 500 ms (hoặc 50 dòng) đẩy về `plugins/ansible` → batch insert (`CopyFrom`/`unnest`) vào `ansible.job_events` + phát thông báo nội bộ (`channel` / `LISTEN` không giữ DB conn).
   - Client kết nối `GET /api/v1/ansible/jobs/{id}/events:stream` (`module.Streaming()`, hỗ trợ `Last-Event-ID`).
   - Khi job kết thúc: tổng hợp `host_summary` (`{host: {ok, changed, failed, unreachable, skipped}}`), nén toàn bộ log thành gzip ghi vào `ansible.job_logs`, cập nhật `ansible.jobs.status`, bắn `Deps.Events` (`ansible.job.succeeded`/`failed`) và `Deps.Notify`.
6. **Retention & Dọn rác**:
   - Job định kỳ `ansible.retention` (chạy hằng ngày): xóa `ansible.job_events` quá `events_retention_days` (mặc định 60 ngày) và `ansible.job_logs` quá `logs_retention_days` (mặc định 365 ngày) theo lô 1.000 dòng `FOR UPDATE SKIP LOCKED`; giữ lại metadata `ansible.jobs`.

---

## 4. Manifest chuẩn (`plugins/ansible/plugin.yaml`)

```yaml
id: ansible
name:
  vi: Tự động hoá Ansible
  en: Ansible Automation
description:
  vi: Chạy Playbook Ansible từ Git trên server từ xa qua SSH, đồng bộ Inventory (thủ công/tự động), quản lý Ansible Vault, lịch sử chạy & RBAC.
  en: Run Git-backed Ansible playbooks on a remote control host over SSH with flexible inventory sync, Ansible Vault editing, job logs, and RBAC.
version: 1.0.0
webkit_compat: ">=1.0.0 <2.0.0"
isolation: isolated
approval_mode: git
tier: heavy
default_enabled: true
can_disable: true
requires: [inventory]
requires_services: [inventory.resources]
backend:
  package: github.com/hieunyit/webkit/plugins/ansible/backend
  constructor: New
frontend:
  entry: frontend/index.ts
openapi: api/ansible.openapi.yaml
limits:
  concurrency: 32
  timeout: 30s
  db_pool: 4
  job_workers: 4
  rate_limit: 300
capabilities:
  routes: [/ansible]
  resources: [ansible_project, ansible_inventory, ansible_template, ansible_job, ansible_vault]
  permissions:
    - "ansible.project:*"
    - "ansible.inventory:*"
    - "ansible.template:*"
    - "ansible.job:*"
    - "ansible.vault:*"
  audit_actions: ["ansible.*"]
  events_publish: ["ansible.job.*", "ansible.inventory.*", "ansible.vault.*"]
  events_subscribe: ["inventory.resource.*"]
  jobs:
    - ansible.run_job
    - ansible.git_write
    - ansible.project_sync
    - ansible.schedule_tick
    - ansible.retention
  core_read: [users_public]
  core_references: [users]
  plugin_read: [inventory]
  egress:
    - host: "${ANSIBLE_EXECUTOR_HOST}" # cấu hình cụ thể trong deploy/values (vd ansible-executor.internal hoặc 127.0.0.1 trong pod sidecar)
  secrets:
    - MASTER_KEY
    - MASTER_KEY_PREVIOUS
    - EXECUTOR_TOKEN
  datasets: [ansible.job_runs]
  notify: true
  search: true
  saved_filters: [ansible_jobs]
  settings: ["ansible.*"]
  slots: [home.widgets, list.bulkActions, search.result]
```

*(Lưu ý: Nếu chạy sidecar trên `127.0.0.1` trong cùng Pod K8s, đảm bảo cấu hình `egress` / `allow_loopback_sidecar` tuân theo hướng dẫn `docs/guides/plugin-sidecars.md` của Wave R3, hoặc dùng Service ClusterIP riêng `webkit-ansible-executor` với NetworkPolicy chặt.)*

---

## 5. Schema Cơ sở dữ liệu (`plugins/ansible/backend/migrations/`)

Dải migration plugin độc lập trong schema `ansible`: `202612240000_init.sql`.

```sql
-- +goose Up
CREATE TABLE ansible.projects (
    id                      uuid PRIMARY KEY,
    name                    text NOT NULL UNIQUE,
    scm_url                 text NOT NULL,
    scm_branch              text NOT NULL DEFAULT 'main',
    playbooks_dir           text NOT NULL DEFAULT 'playbooks',
    inventories_dir         text NOT NULL DEFAULT 'inventories',
    vault_files_glob        text NOT NULL DEFAULT '**/vault.yml',
    ssh_host                text NOT NULL,
    ssh_port                int NOT NULL DEFAULT 22,
    ssh_user                text NOT NULL,
    last_commit_sha         text NOT NULL DEFAULT '',
    playbooks               jsonb NOT NULL DEFAULT '[]'::jsonb,
    vault_files             jsonb NOT NULL DEFAULT '[]'::jsonb,
    sync_status             text NOT NULL DEFAULT 'never', -- never | syncing | ok | failed
    last_sync_error         text NOT NULL DEFAULT '',
    last_synced_at          timestamptz,
    version                 bigint NOT NULL DEFAULT 1,
    created_at              timestamptz NOT NULL DEFAULT now(),
    updated_at              timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE ansible.vault_keys (
    id                      uuid PRIMARY KEY,
    project_id              uuid NOT NULL REFERENCES ansible.projects(id) ON DELETE CASCADE,
    vault_id                text NOT NULL DEFAULT 'default', -- vd: default, prod, staging
    description             text NOT NULL DEFAULT '',
    ciphertext              bytea NOT NULL,                  -- AES-256-GCM (AAD = id || vault_id)
    key_version             int NOT NULL DEFAULT 1,
    updated_by_user_id      uuid REFERENCES core.users(id) ON DELETE SET NULL,
    version                 bigint NOT NULL DEFAULT 1,
    created_at              timestamptz NOT NULL DEFAULT now(),
    updated_at              timestamptz NOT NULL DEFAULT now(),
    UNIQUE (project_id, vault_id)
);

CREATE TABLE ansible.inventories (
    id                      uuid PRIMARY KEY,
    project_id              uuid NOT NULL REFERENCES ansible.projects(id) ON DELETE CASCADE,
    name                    text NOT NULL,
    env_name                text NOT NULL,                   -- vd: production, staging
    git_file_path           text NOT NULL,                   -- vd: inventories/production/hosts.webkit.yml
    sync_mode               text NOT NULL DEFAULT 'manual',  -- manual | auto
    auto_import_filter      jsonb NOT NULL DEFAULT '{}'::jsonb, -- vd: {"kind":"server","labels":{"env":"prod"}}
    auto_default_group      text NOT NULL DEFAULT 'ungrouped',
    is_production           boolean NOT NULL DEFAULT false,
    has_pending_changes     boolean NOT NULL DEFAULT false,
    pending_changes_count   int NOT NULL DEFAULT 0,
    last_git_commit_sha     text NOT NULL DEFAULT '',
    last_push_status        text NOT NULL DEFAULT 'never',   -- never | ok | failed
    last_push_error         text NOT NULL DEFAULT '',
    last_pushed_at          timestamptz,
    scope_id                text,                            -- optional ScopeRef id (inventory.customer)
    version                 bigint NOT NULL DEFAULT 1,
    created_at              timestamptz NOT NULL DEFAULT now(),
    updated_at              timestamptz NOT NULL DEFAULT now(),
    UNIQUE (project_id, name),
    UNIQUE (project_id, git_file_path)
);

CREATE TABLE ansible.groups (
    id                      uuid PRIMARY KEY,
    inventory_id            uuid NOT NULL REFERENCES ansible.inventories(id) ON DELETE CASCADE,
    name                    text NOT NULL,                   -- ^[a-zA-Z0-9_]+$
    description             text NOT NULL DEFAULT '',
    children                text[] NOT NULL DEFAULT '{}',    -- tên các group con
    group_vars              jsonb NOT NULL DEFAULT '{}'::jsonb,
    version                 bigint NOT NULL DEFAULT 1,
    created_at              timestamptz NOT NULL DEFAULT now(),
    updated_at              timestamptz NOT NULL DEFAULT now(),
    UNIQUE (inventory_id, name)
);

CREATE TABLE ansible.hosts (
    id                      uuid PRIMARY KEY,
    inventory_id            uuid NOT NULL REFERENCES ansible.inventories(id) ON DELETE CASCADE,
    inventory_resource_id   uuid,                            -- liên kết mềm tới inventory.resources(id), NULL = host thủ công
    inventory_hostname      text NOT NULL,                   -- alias dùng trong Ansible (--limit)
    ansible_host            text NOT NULL,                   -- IP/FQDN đích
    ansible_port            int NOT NULL DEFAULT 22,
    groups                  text[] NOT NULL DEFAULT '{}',
    host_vars               jsonb NOT NULL DEFAULT '{}'::jsonb,
    locked_fields           text[] NOT NULL DEFAULT '{}',    -- vd: {"ansible_host","groups"}
    is_enabled              boolean NOT NULL DEFAULT true,
    scope_id                text,
    version                 bigint NOT NULL DEFAULT 1,
    created_at              timestamptz NOT NULL DEFAULT now(),
    updated_at              timestamptz NOT NULL DEFAULT now(),
    UNIQUE (inventory_id, inventory_hostname)
);
CREATE INDEX ansible_hosts_resource_idx ON ansible.hosts (inventory_resource_id) WHERE inventory_resource_id IS NOT NULL;
CREATE INDEX ansible_hosts_inv_enabled_idx ON ansible.hosts (inventory_id, is_enabled);

CREATE TABLE ansible.templates (
    id                      uuid PRIMARY KEY,
    project_id              uuid NOT NULL REFERENCES ansible.projects(id) ON DELETE CASCADE,
    inventory_id            uuid NOT NULL REFERENCES ansible.inventories(id) ON DELETE RESTRICT,
    name                    text NOT NULL UNIQUE,
    description             text NOT NULL DEFAULT '',
    playbook                text NOT NULL,
    vault_ids               text[] NOT NULL DEFAULT '{default}',
    default_target_mode     text NOT NULL DEFAULT 'hosts',   -- all | groups | hosts
    default_targets         text[] NOT NULL DEFAULT '{}',
    default_tags            text[] NOT NULL DEFAULT '{}',
    default_check_mode      boolean NOT NULL DEFAULT false,
    survey_schema           jsonb NOT NULL DEFAULT '{}'::jsonb,
    extra_vars_defaults     jsonb NOT NULL DEFAULT '{}'::jsonb,
    require_elevated        boolean NOT NULL DEFAULT false,
    timeout_seconds         int NOT NULL DEFAULT 900,
    forks                   int NOT NULL DEFAULT 5,
    scope_id                text,
    version                 bigint NOT NULL DEFAULT 1,
    created_at              timestamptz NOT NULL DEFAULT now(),
    updated_at              timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE ansible.jobs (
    id                      uuid PRIMARY KEY,
    project_id              uuid NOT NULL REFERENCES ansible.projects(id) ON DELETE RESTRICT,
    inventory_id            uuid NOT NULL REFERENCES ansible.inventories(id) ON DELETE RESTRICT,
    template_id             uuid REFERENCES ansible.templates(id) ON DELETE SET NULL,
    playbook                text NOT NULL,
    env_name                text NOT NULL,
    git_branch              text NOT NULL,
    git_commit_sha          text NOT NULL DEFAULT '',
    vault_ids               text[] NOT NULL DEFAULT '{default}',
    target_mode             text NOT NULL,                   -- all | groups | hosts
    target_limit            text NOT NULL,                   -- chuỗi --limit thực tế (hoặc "all")
    resolved_host_count     int NOT NULL DEFAULT 0,
    check_mode              boolean NOT NULL DEFAULT false,
    tags                    text[] NOT NULL DEFAULT '{}',
    skip_tags               text[] NOT NULL DEFAULT '{}',
    extra_vars              jsonb NOT NULL DEFAULT '{}'::jsonb, -- chỉ non-secret
    verbosity               int NOT NULL DEFAULT 0,
    timeout_seconds         int NOT NULL DEFAULT 900,
    status                  text NOT NULL DEFAULT 'queued',  -- queued | running | succeeded | failed | canceled | timed_out
    exit_code               int,
    error_message           text NOT NULL DEFAULT '',
    host_summary            jsonb NOT NULL DEFAULT '{}'::jsonb, -- {host: {ok,changed,failed,unreachable,skipped}}
    launched_by_user_id     uuid REFERENCES core.users(id) ON DELETE SET NULL,
    canceled_by_user_id     uuid REFERENCES core.users(id) ON DELETE SET NULL,
    cancel_requested_at     timestamptz,
    started_at              timestamptz,
    finished_at             timestamptz,
    duration_ms             bigint,
    scope_id                text,
    version                 bigint NOT NULL DEFAULT 1,
    created_at              timestamptz NOT NULL DEFAULT now(),
    updated_at              timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX ansible_jobs_created_idx ON ansible.jobs (created_at DESC, id DESC);
CREATE INDEX ansible_jobs_status_idx ON ansible.jobs (status, created_at DESC);
CREATE INDEX ansible_jobs_launcher_idx ON ansible.jobs (launched_by_user_id, created_at DESC);
CREATE INDEX ansible_jobs_inv_idx ON ansible.jobs (inventory_id, created_at DESC);

CREATE TABLE ansible.job_events (
    job_id                  uuid NOT NULL REFERENCES ansible.jobs(id) ON DELETE CASCADE,
    seq                     bigint NOT NULL,
    event_type              text NOT NULL,                   -- play_start | task_start | ok | changed | failed | unreachable | skipped | stats | stdout
    play                    text NOT NULL DEFAULT '',
    task                    text NOT NULL DEFAULT '',
    host                    text NOT NULL DEFAULT '',
    stdout                  text NOT NULL DEFAULT '',
    is_changed              boolean NOT NULL DEFAULT false,
    is_failed               boolean NOT NULL DEFAULT false,
    created_at              timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (job_id, seq)
);
CREATE INDEX ansible_job_events_host_idx ON ansible.job_events (job_id, host, seq) WHERE host <> '';
CREATE INDEX ansible_job_events_created_idx ON ansible.job_events (created_at);

CREATE TABLE ansible.job_logs (
    job_id                  uuid PRIMARY KEY REFERENCES ansible.jobs(id) ON DELETE CASCADE,
    raw_bytes               bigint NOT NULL,
    gzip_bytes              bigint NOT NULL,
    log_gzip                bytea NOT NULL,
    created_at              timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX ansible_job_logs_created_idx ON ansible.job_logs (created_at);

CREATE TABLE ansible.schedules (
    id                      uuid PRIMARY KEY,
    template_id             uuid NOT NULL REFERENCES ansible.templates(id) ON DELETE CASCADE,
    name                    text NOT NULL,
    cron_expr               text NOT NULL,
    timezone                text NOT NULL DEFAULT 'Asia/Ho_Chi_Minh',
    target_mode             text,                            -- null = dùng mặc định của template
    targets                 text[],
    extra_vars              jsonb NOT NULL DEFAULT '{}'::jsonb,
    is_enabled              boolean NOT NULL DEFAULT true,
    next_run_at             timestamptz,
    last_run_at             timestamptz,
    last_job_id             uuid REFERENCES ansible.jobs(id) ON DELETE SET NULL,
    version                 bigint NOT NULL DEFAULT 1,
    created_at              timestamptz NOT NULL DEFAULT now(),
    updated_at              timestamptz NOT NULL DEFAULT now()
);

-- +goose Down
DROP TABLE IF EXISTS ansible.schedules, ansible.job_logs, ansible.job_events, ansible.jobs,
    ansible.templates, ansible.hosts, ansible.groups, ansible.inventories, ansible.vault_keys, ansible.projects;
```

---

## 6. Đặc tả API REST (OpenAPI 3.1 — `plugins/ansible/api/ansible.openapi.yaml`)

Mọi path dưới `/api/v1/ansible/...`, keyset pagination (`pagination.ServeList`), `ETag`/`If-Match` cho mọi `PATCH`/`PUT`/`DELETE` và action đột biến, `Idempotency-Key` cho mọi `POST`.

### 6.1. Projects & Vault Keys
| Method & Path | Permission | Elevated? | Mô tả |
|---|---|:-:|---|
| `GET /ansible/projects` | `ansible.project:read` | | Danh sách Git repo & cấu hình Remote Ansible Server |
| `POST /ansible/projects` | `ansible.project:manage` | ✓ | Tạo cấu hình project mới |
| `GET /ansible/projects/{project_id}` | `ansible.project:read` | | Chi tiết project (playbooks, vault_files, commit) |
| `PATCH /ansible/projects/{project_id}` | `ansible.project:manage` | ✓ | Sửa cấu hình (`MergePatch`, `If-Match`) |
| `POST /ansible/projects/{project_id}:sync` | `ansible.project:manage` | | Pull Git, quét lại playbooks & danh sách file vault |
| `POST /ansible/projects/{project_id}:testSsh` | `ansible.project:manage` | | Test SSH tới Remote Ansible Server (trả phiên bản `ansible-playbook` & `git`) |
| `GET /ansible/projects/{project_id}/vault-keys` | `ansible.project:read` | | Danh sách `vault_id` (chỉ metadata, **không trả mật khẩu**) |
| `PUT /ansible/projects/{project_id}/vault-keys/{vault_id}` | `ansible.project:manage` | ✓ | Đặt / xoay mật khẩu Vault (write-only, AES-256-GCM) |
| `DELETE /ansible/projects/{project_id}/vault-keys/{vault_id}` | `ansible.project:manage` | ✓ | Xóa vault key (`If-Match`) |

### 6.2. Ansible Vault File Editor (Sửa & Auto Commit/Push lên Git)
| Method & Path | Permission | Elevated? | Mô tả |
|---|---|:-:|---|
| `POST /ansible/projects/{project_id}/vault-files:decrypt` | `ansible.vault:read` | ✓ | Giải mã file vault từ Git; trả `{file_path, vault_id, git_blob_sha, format, entries: [{key, value_masked}], raw_yaml?}` + header `ETag: "<git_blob_sha>"`; ghi Audit `ansible.vault.viewed` |
| `POST /ansible/projects/{project_id}/vault-files:revealKey` | `ansible.vault:read` | ✓ | Giải mã hiện 1 key cụ thể `{file_path, key}` + ghi Audit `ansible.vault.viewed` |
| `PUT /ansible/projects/{project_id}/vault-files` | `ansible.vault:edit` | ✓ | Sửa file vault (`If-Match: "<git_blob_sha>"`), validate YAML → `ansible-vault encrypt` → `git commit & push` qua hàng đợi tuần tự; ghi Audit `ansible.vault.updated` (chỉ tên key) |

### 6.3. Inventories, Groups, Hosts & Drift Reconcile
| Method & Path | Permission | Elevated? | Mô tả |
|---|---|:-:|---|
| `GET /ansible/inventories` | `ansible.inventory:read` | | Danh sách Ansible Inventories (lọc theo scope) |
| `POST /ansible/inventories` | `ansible.inventory:manage` | | Tạo Ansible Inventory mới (`sync_mode` mặc định `manual`) |
| `GET /ansible/inventories/{inventory_id}` | `ansible.inventory:read` | | Chi tiết inventory, trạng thái `has_pending_changes` & Git push |
| `PATCH /ansible/inventories/{inventory_id}` | `ansible.inventory:manage` | | Sửa `sync_mode` (`manual`/`auto`), `auto_import_filter`, `is_production` (`MergePatch`, `If-Match`) |
| `GET /ansible/inventories/{inventory_id}/groups` | `ansible.inventory:read` | | Danh sách Groups + `children` + `group_vars` |
| `POST /ansible/inventories/{inventory_id}/groups` | `ansible.inventory:manage` | | Tạo group (kiểm chống vòng lặp `children` bằng DFS!) |
| `PATCH/DELETE /ansible/inventories/{inventory_id}/groups/{group_id}` | `ansible.inventory:manage` | | Sửa/xóa group (`If-Match`) |
| `GET /ansible/inventories/{inventory_id}/hosts` | `ansible.inventory:read` | | Danh sách Hosts (`q`, `group`, `is_enabled`, `source`, keyset) |
| `POST /ansible/inventories/{inventory_id}/hosts` | `ansible.inventory:manage` | | Thêm host thủ công hoặc liên kết `inventory_resource_id` |
| `POST /ansible/inventories/{inventory_id}/hosts:importFromInventory` | `ansible.inventory:manage` | | Nhập hàng loạt server từ `plugins/inventory` theo `resource_ids[]` + `target_groups[]` |
| `PATCH/DELETE /ansible/inventories/{inventory_id}/hosts/{host_id}` | `ansible.inventory:manage` | | Sửa alias/IP/port/groups/`host_vars`/`locked_fields`/`is_enabled` (`If-Match`) |
| `GET /ansible/inventories/{inventory_id}/drift` | `ansible.inventory:read` | | So sánh với `plugins/inventory`: trả `{added[], changed[], archived[]}` |
| `POST /ansible/inventories/{inventory_id}/drift:apply` | `ansible.inventory:manage` | | Áp dụng các mục drift đã chọn (hoặc đánh dấu khóa `locked_fields`) |
| `GET /ansible/inventories/{inventory_id}:diff` | `ansible.inventory:read` | | Xem trước Unified Diff giữa YAML sắp sinh và `hosts.webkit.yml` trên Git |
| `POST /ansible/inventories/{inventory_id}:pushGit` | `ansible.inventory:sync` | | Render `hosts.webkit.yml` → `git commit & push` qua hàng đợi tuần tự (`If-Match`, optional `commit_message`) |

### 6.4. Templates, Schedules & Job Execution / Logs
| Method & Path | Permission | Elevated? | Mô tả |
|---|---|:-:|---|
| `GET/POST /ansible/templates` | `ansible.template:read\|manage` | | Danh sách / tạo Job Template + Survey JSON Schema |
| `GET/PATCH/DELETE /ansible/templates/{template_id}` | `ansible.template:read\|manage` | | Chi tiết / sửa (`MergePatch`, `If-Match`) / xóa |
| `GET/POST/PATCH/DELETE /ansible/schedules` | `ansible.template:read\|manage` | | Lịch chạy định kỳ (cron) cho Job Template |
| `GET /ansible/jobs` | `ansible.job:read` | | Lịch sử chạy (`status`, `playbook`, `env_name`, `launched_by`, `inventory_id`, `from`/`to`, keyset) |
| `POST /ansible/jobs` | `ansible.job:execute` | Có điều kiện | Chạy playbook (`all` / `groups` / `hosts`, `--check`, `tags`, `extra_vars`). Đòi `elevated` nếu `template.require_elevated` hoặc `prod + all`. |
| `GET /ansible/jobs/{job_id}` | `ansible.job:read` | | Chi tiết job + `host_summary` + commit SHA + người chạy |
| `POST /ansible/jobs/{job_id}:cancel` | `ansible.job:cancel` | | Gửi tín hiệu hủy job đang chạy (`If-Match`) |
| `POST /ansible/jobs/{job_id}:relaunch` | `ansible.job:execute` | Có điều kiện | Chạy lại (`mode: "all" | "failed_hosts"`) |
| `GET /ansible/jobs/{job_id}/events` | `ansible.job:read` | | Phân trang log events (`after_seq`, `host`, `only_failed`, `only_changed`) |
| `GET /ansible/jobs/{job_id}/events:stream` | `ansible.job:read` | | **SSE realtime** (`module.Streaming()`, hỗ trợ `Last-Event-ID`) |
| `GET /ansible/jobs/{job_id}/log` | `ansible.job:read` | | Tải toàn bộ raw log (đọc giải nén từ `ansible.job_logs` hoặc stream từ `job_events`, `Content-Disposition: attachment`) |

### 6.5. Hợp đồng nội bộ với Sidecar (`tools/ansible-ssh-executor`)
- Bảo vệ bằng `Authorization: Bearer <WEBKIT_PLUGIN_ANSIBLE_EXECUTOR_TOKEN>` (constant-time compare).
- Các endpoint nội bộ:
  - `POST /exec/test-ssh` → kiểm kết nối SSH + version `ansible-playbook`, `ansible-vault`, `git`.
  - `POST /exec/project-sync` → `git fetch` + trả `{commit_sha, playbooks[], vault_files[]}`.
  - `POST /exec/git-diff` & `POST /exec/git-commit-push` → ghi file `hosts.webkit.yml` hoặc file vault đã mã hóa → `git pull --rebase && git commit && git push`.
  - `POST /exec/vault-decrypt` & `POST /exec/vault-encrypt` → chạy `ansible-vault` trên `/dev/shm` tạm, xóa ngay.
  - `POST /exec/run-playbook` → chạy `ansible-playbook` trong `/var/tmp/wk-ansible/runs/<job_id>/`, stream NDJSON events về response body (streaming HTTP) hoặc callback batch.
  - `POST /exec/cancel/{job_id}` → gửi `SIGINT → SIGTERM → SIGKILL` tới PID trong `/runs/<job_id>/pid`.

---

## 7. Ma trận RBAC (11 quyền) & Audit Actions (AUD-04 Allowlist)

### 7.1. Quyền & Vai trò mặc định
- **`RoleViewer`**: `ansible.project:read`, `ansible.inventory:read`, `ansible.template:read`, `ansible.job:read`.
- **`RoleEditor`**: Toàn bộ `Viewer` + `ansible.inventory:sync`, `ansible.job:execute`, `ansible.job:cancel`.
- **`RoleOwner`**: Toàn bộ 11 quyền (bao gồm `ansible.project:manage`, `ansible.inventory:manage`, `ansible.template:manage`, `ansible.vault:read`, `ansible.vault:edit`).
- **Tách riêng Vault**: `ansible.vault:read` và `ansible.vault:edit` **không cấp mặc định cho `Editor`** và **luôn yêu cầu phiên `elevated` (MFA)**.

### 7.2. Audit Actions (bắt buộc khai `WithFields(...)` theo AUD-04)
- `ansible.project.create|update|sync`: `name`, `scm_url`, `scm_branch`, `ssh_host`, `last_commit_sha`.
- `ansible.vault_key.upsert|delete`: `project_id`, `vault_id`, `key_version` (**không ghi mật khẩu**).
- `ansible.vault.viewed`: `project_id`, `file_path`, `git_blob_sha`, `revealed_keys`.
- `ansible.vault.updated`: `project_id`, `file_path`, `git_commit_sha`, `keys_added`, `keys_changed`, `keys_removed`.
- `ansible.inventory.create|update`: `name`, `env_name`, `sync_mode`, `git_file_path`, `is_production`.
- `ansible.inventory.host_updated`: `inventory_id`, `inventory_hostname`, `inventory_resource_id`, `groups`, `is_enabled`, `locked_fields`.
- `ansible.inventory.synced_git`: `inventory_id`, `env_name`, `trigger` (`manual`|`auto`), `git_commit_sha`, `hosts_count`, `commit_message`.
- `ansible.template.create|update|delete`: `name`, `playbook`, `inventory_id`, `require_elevated`.
- `ansible.job.launch`: `job_id`, `playbook`, `env_name`, `git_commit_sha`, `target_mode`, `target_limit`, `resolved_host_count`, `check_mode`, `extra_var_keys`.
- `ansible.job.cancel`: `job_id`, `reason`.

---

## 8. Security Checklist Bắt buộc (10 chốt chặn không được bỏ qua)

1. **Chống Command Injection qua SSH**: Không nối chuỗi shell thô; validate `playbook` thuộc allowlist `project.playbooks` (chặn `..`, `/`, symlink escape); validate `inventory_hostname`/`group` theo `^[a-zA-Z0-9._:-]+$`; mọi đối số SSH escape POSIX chuẩn; truyền `extra_vars` qua file JSON `-e @vars.json`.
2. **Chống Extra-Vars Injection (RCE)**: Từ chối (`422 validation_failed`) mọi key trong `extra_vars` có tiền tố `ansible_` (đặc biệt `ansible_ssh_common_args`, `ansible_python_interpreter`, `ansible_connection`, `ansible_become_exe`, `ansible_shell_executable`) và từ chối template Jinja2 không hợp lệ nếu có bật strict survey.
3. **Bảo vệ mật khẩu Vault**: Mã hóa AES-256-GCM với AAD gắn `id + vault_id`; không bao giờ trả qua `GET`; trên Remote Server chỉ ghi vào `/dev/shm/wk-vault-<id>` (RAM `0600`) với `trap 'rm -f ...' EXIT INT TERM`.
4. **Không lộ bí mật ra Log & Audit**: Sidecar redact mọi giá trị vault password, SSH private key block, Bearer token trước khi đẩy về Webkit; `ansible.vault.viewed|updated` tuyệt đối chỉ ghi tên key.
5. **Cô lập workspace song song**: Mỗi job chạy trong `/var/tmp/wk-ansible/runs/<job_id>/` riêng + bare repo dùng `flock` → 2 job chạy cùng lúc không bao giờ đụng git/file tạm của nhau.
6. **Chống đụng độ Git Write**: Cả luồng `pushGit` Inventory và luồng sửa `vault.yml` đều xếp vào **1 khóa hàng đợi tuần tự `ansible.git_write`** theo `project_id` + kiểm `git_blob_sha` (`If-Match` → 412).
7. **Pin `known_hosts` SSH**: Sidecar từ chối `InsecureIgnoreHostKey` ở `deploy_env=production`; yêu cầu cấu hình `known_hosts` cho Remote Ansible Server.
8. **Chống leo thang `all` theo Scope**: User có quyền scoped chỉ được chạy trên các host thuộc scope của mình; từ chối `target_mode: "all"` nếu inventory chứa host ngoài scope.
9. **Chống vòng lặp `groups.children`**: Chạy DFS kiểm tra không tạo chu trình nhóm khi tạo/sửa group.
10. **Không giữ DB connection khi stream SSE**: Endpoint `:stream` lấy batch sự kiện xong trả connection về pool ngay, đặt trần `max_concurrent_jobs` & `timeout_seconds` (tối đa 7200s).

---

## 9. Đặc tả Giao diện Frontend (`plugins/ansible/frontend/`)

Toàn bộ trang và component nặng (`ConsoleViewer`, `VaultEditor`, `DiffViewer`) **BẮT BUỘC `React.lazy` / dynamic `import()`** để giữ initial bundle của `apps/demo` **`≤ 152 KB gzip`**.

- **Route chính `/ansible` (`HubPage` 5 tab theo quyền)**:
  1. **Chạy Playbook & Mẫu** (`TemplatesTab`): Nút **Chạy nhanh (Quick Launch)** & bảng Templates (`ListPage`). Form Launch (`FormDialog`): chọn Project/Playbook/Inventory → bộ chọn Target 3 chế độ (**Toàn bộ `all`** [ẩn/khóa nếu scoped] / **Chọn Groups** / **Tick từng Host** có tìm kiếm & hiện nhãn nguồn) → bật `--check --diff` → nhập biến `SchemaForm` → xác nhận (gõ tên môi trường nếu `is_production`).
  2. **Lịch sử chạy** (`JobsTab`): `ListPage` lọc trạng thái/playbook/môi trường/người chạy/ngày trên URL + phân trang keyset. Click 1 dòng mở **`JobDetail` (`DetailPage`)**:
     - Header: Trạng thái, Commit Git, Target `--limit`, Người chạy, Thời lượng, nút **Hủy**, **Chạy lại tất cả**, **Chạy lại host lỗi**, **Tải log (.txt)**.
     - **Host Recap**: bảng `ok / changed / failed / unreachable / skipped` từng host (click 1 host để lọc log đúng host đó).
     - **Live Console Log Viewer**: SSE realtime, màu chuẩn Ansible (xanh/vàng/đỏ/tím), ô tìm kiếm, nút *Chỉ hiện lỗi*, *Chỉ hiện changed*, *Auto-scroll*, **virtualized scrolling** (mượt với 20.000+ dòng).
  3. **Inventory & Đồng bộ Git** (`InventoryTab`):
     - Chọn Inventory → hiển thị badge `Chế độ: Thủ công / Tự động` + banner cảnh báo khi có Drift từ `plugins/inventory` (*"Có N thay đổi từ Kho tài nguyên"* → mở **Drift Reconcile Dialog**).
     - Nút **"+ Nhập từ Kho tài nguyên"**, **"+ Thêm Host/Group thủ công"**, **"Xem Diff & Push lên Git"** (`FormDialog` hiện Unified Diff xanh/đỏ + ô commit message).
     - Bảng Host hiện rõ nhãn nguồn (`Liên kết Inventory` [link mở `/resources`] / `Thủ công`), trạng thái `locked_fields`, nút Sửa / Tắt-Bật.
  4. **Biến & Ansible Vault** (`VaultTab` — chỉ hiện khi có `ansible.vault:read`):
     - Danh sách file vault từ Git → bấm mở đòi xác thực **MFA (`elevated`)** → giao diện **Key-Value** (giá trị che `••••`, nút Hiện từng key, Thêm/Sửa/Xóa key) + chuyển sang **YAML Editor** → nút **Mã hóa & Push lên Git** (có `DiscardGuard` + xử lý `412 Conflict`).
  5. **Cấu hình Repo & SSH** (`SettingsTab` — chỉ hiện khi có `ansible.project:manage`):
     - Cấu hình Git repo, Remote Ansible Server SSH + nút **Test SSH**, quản lý Vault Password (write-only), công tắc `sync_mode` (`manual`/`auto`) cho từng Inventory.
- **Tích hợp Slot vào hệ thống lõi & `plugins/inventory`**:
  - `list.bulkActions` (trên bảng `inventory.resources`): nút **"Đưa vào Ansible Inventory..."** và **"Chạy Playbook Ansible"** (tự map sang `ansible.hosts` đang liên kết).
  - `home.widgets`: Widget **"Tự động hóa Ansible"** (job đang chạy, tỷ lệ thành công 7 ngày, cảnh báo Drift chưa push Git).
  - `search.result`: tìm nhanh Template & Job theo tên/playbook/commit qua `Ctrl+K`.

---

## 10. Phân công thực thi cho Agent (Wave S) & Tiêu chí hoàn thành

### 10.1. Phân chia 4 luồng việc (Song song có hợp đồng rõ)

| Agent | Phạm vi & File sở hữu | DB Test | Test prefix |
|---|---|---|---|
| **S1 — Sidecar SSH Executor & Docker Dev Stack** | • `tools/ansible-ssh-executor/` (Go module riêng: HTTP server có Bearer auth, SSH client `golang.org/x/crypto/ssh`, pin `known_hosts`, bare git cache `flock`, `/runs/<job_id>` isolation, `/dev/shm` vault pass + `trap`, `ansible-playbook` JSONL streaming, PID cancel, `ansible-vault` encrypt/decrypt, `git commit/push`, secret redaction).<br>• `tools/ansible-ssh-executor/Dockerfile` + dịch vụ `ansible-executor` & `ansible-ctrl` (SSH test container + 2 target container + local git bare repo) trong `docker-compose.ansible.yml`.<br>• `deploy/helm/webkit/` sidecar template tùy chọn (tắt mặc định). | — | `TestS_1_*` |
| **S2 — Plugin Backend: Spec, DB, Inventory Drift & Vault Git** | • `plugins/ansible/plugin.yaml`, `plugins/ansible/api/ansible.openapi.yaml` (đạt Spectral 0 lỗi, `x-changelog`), `plugins/ansible/backend/migrations/`, `queries/`, `store/` (`sqlc`).<br>• CRUD Projects, Vault Keys (AES-256-GCM), Inventories, Groups (chống cycle DFS), Hosts (`inventory_resource_id`, `locked_fields`).<br>• Drift detection (`plugin_read: [inventory]`) + `manual`/`auto` sync mode (debounce 5s + hàng đợi tuần tự `ansible.git_write`) + YAML renderer `hosts.webkit.yml` + Diff + Push Git.<br>• Vault File decrypt/revealKey/edit (`elevated` + `If-Match` blob SHA + Audit chỉ tên key). | `webkit_s2` | `TestS_2_*` |
| **S3 — Plugin Backend: Job Execution, SSE Stream, Log DB, RBAC, Audit & Dataset** | • `plugins/ansible/backend/` phần Templates, Schedules (`Deps.Jobs`), Job Launch (`all`/`groups`/`hosts` + scope enforcement + chặn `ansible_*` extra-vars + `elevated` cho `prod + all`).<br>• Worker `ansible.run_job` gọi Sidecar, batch insert `job_events`, nén gzip vào `job_logs`, Cancel (PID), Relaunch (`all`/`failed_hosts`), SSE `:stream` (`module.Streaming()`, `Last-Event-ID`, không giữ DB conn).<br>• Retention job `ansible.retention`, `Deps.Notify`, `Deps.Events`, `SearchProvider`, `DatasetProvider` (`ansible.job_runs`), toàn bộ 11 quyền RBAC & Audit Allowlist. | `webkit_s3` | `TestS_3_*` |
| **S4 — Plugin Frontend, Inventory Slot & Real E2E** | • `plugins/ansible/frontend/` (`index.ts`, `api/`, `i18n/{vi,en}.json`, 5 tab `HubPage`, `JobDetail` + Host Recap + Virtualized SSE Console Viewer, `VaultEditor`, `DriftDialog`, `DiffPushDialog`, `LaunchDialog` chọn `all`/groups/hosts).<br>• Slot `list.bulkActions` trên bảng `plugins/inventory` ("Đưa vào Ansible Inventory" & "Chạy Playbook"), `home.widgets`, `search.result`.<br>• Chạy `make plugin-sync`, `npm run gen:api`, Vitest + axe a11y + Playwright E2E thật (dùng `docker-compose.ansible.yml`). | `webkit_s4` | `TestS_4_*` |

### 10.2. Thứ tự phối hợp
1. **Bước 1 (Hợp đồng trước)**: **S2** chốt `plugin.yaml` + `ansible.openapi.yaml` + migration SQL; **S1** chốt hợp đồng HTTP nội bộ của `ansible-ssh-executor`.
2. **Bước 2 (Song song)**: **S1** dựng Sidecar + `docker-compose.ansible.yml`; **S2** & **S3** triển khai Backend Go + test tích hợp Postgres; **S4** sinh TS/Zod types (`npm run gen:api`) và dựng Frontend UI theo mock/OpenAPI.
3. **Bước 3 (Tích hợp & E2E thật)**: Chạy `make plugin-sync` → test end-to-end luồng thật:
   - Thêm/sửa server ở `plugins/inventory` → thấy Drift ở `plugins/ansible` → bấm **Xem Diff & Push lên Git** (và test bật `auto` tự push).
   - Mở file `vault.yml` (đòi MFA) → sửa 1 biến → tự mã hóa & push lên Git → kiểm Audit chỉ ghi tên key.
   - Chạy Playbook (chọn từng host / group / `all` + `--check`) → xem Live Log SSE → test Cancel & Relaunch failed → kiểm log lưu nén trong `ansible.job_logs` & Audit hiện đúng user chạy.

### 10.3. Tiêu chí nghiệm thu bắt buộc (Definition of Done)
Toàn bộ các cổng sau phải **PASS 100%**:
- `make test` (toàn bộ Go packages gồm `plugins/ansible/backend` và `tools/ansible-ssh-executor`)
- `make lint` (`gofmt`, `go vet`, `golangci-lint`)
- `node api/spectral/rules.test.mjs` và Spectral lint trên `plugins/ansible/api/ansible.openapi.yaml` (0 lỗi)
- `make plugin-check` & `cd tools/webkit-plugin && npm test` (sạch `pluginlint`, SQL check, ESLint `noInlineConfig`, `capabilities.slots`)
- `cd web && npm run verify` (`check:api`, `lint`, `typecheck`, Vitest, `build`, `check:i18n`, `check:contrast`, `check:css-vars`, `check:budget` **≤ 152 KB gzip**, `storybook:build`, `knip`)
- E2E thật (`docker-compose.ansible.yml` + Playwright) kiểm chứng cả: đồng bộ Inventory `manual`/`auto`, sửa Vault + MFA, chạy Playbook với `hosts`/`groups`/`all`, hủy job, log DB, Audit & RBAC (Viewer/Editor/Owner/Scoped).
- Cập nhật `docs/internal/progress/S1.md`..`S4.md` và `CHANGELOG.md`.
