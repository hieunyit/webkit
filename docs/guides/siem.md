# Luật mẫu cho SIEM (SEC-27, spec 9.4)

webkit gửi cảnh báo bảo mật theo hai đường độc lập. Nên bật cả hai.

1. **Prometheus/Alertmanager**: nhóm `webkit.security` trong `deploy/helm/webkit/templates/prometheusrule.yaml`. Dựa trên counter
   `webkit_security_events_total{action}`. Xem docs/runbook.md mục 10.2–10.9.
2. **SIEM**: audit được chuyển tiếp (`audit.forward`) dưới dạng NDJSON. Tài liệu này có luật mẫu cho các sự kiện trên:
   Sigma, truy vấn OpenSearch, và SPL của Splunk.

Đường SIEM vẫn hoạt động khi Prometheus hỏng, giữ dữ liệu lâu hơn, và cho phép tương quan với nguồn khác (VPN, IdP, EDR).
Đường Prometheus không phụ thuộc vào forwarder: nếu forwarder ngừng, các alert `WebkitAuditForward*` sẽ báo.

## Định dạng bản ghi chuyển tiếp

Mỗi sự kiện audit là một dòng JSON, ghi ra stdout (Fluent Bit/Vector thu thập) hoặc gửi theo lô qua HTTP (`Content-Type:
application/x-ndjson`):

```json
{"schema":"webkit.audit.v1","source":"webkit","host":"webkit-7c9d-abcde","idempotency_key":"0193f0c2-...",
 "event":{"id":"0193f0c2-...","seq":81234,"occurred_at":"2026-12-12T08:15:02.123Z",
          "actor":{"type":"user","id":"...","name":"...","email":"..."},
          "action":"sso.break_glass","module":"core","target":{...},"scope":{...},"result":"success",
          "changes":[{"field":"method","before":null,"after":"password"}],
          "reason":"","batch_id":null,"request_id":"...","ip":"203.0.113.7","user_agent":"..."}}
```

- `event` có cùng dạng với `GET /api/v1/audit-events/{id}`.
- `event.actor.name`, `event.actor.email`, `event.ip` và `event.user_agent` chỉ có khi `audit.forward_include_pii=true`. Luật
  dưới đây không bắt buộc các trường này; nếu có, dùng chúng để làm giàu cảnh báo.
- **Khử trùng lặp theo `idempotency_key`**, vì forwarder có thể gửi lại sau lỗi mạng. Với HTTP, header `Idempotency-Key` là
  sha256 của danh sách id trong lô.
- `event.changes` là mảng `{field, before, after}`. Khi index vào OpenSearch, mảng object mặc định bị làm phẳng, nên
  `event.changes.field` và `event.changes.after` khớp theo từng giá trị. Với luật dưới đây như vậy là đủ. Muốn khớp chính
  xác theo cặp (field, after) thì map trường là `nested`.

## Bảng ánh xạ

| Nhãn metric `action` | Audit `event.action` | Điều kiện thêm | Mức | Alert Prometheus |
|---|---|---|---|---|
| `sso.break_glass` | `sso.break_glass` | | critical | WebkitBreakGlassUsed |
| `rbac.super_admin_granted` | `role_binding.created` | `changes`: `field=role_code`, `after=super_admin` | warning | WebkitSuperAdminGranted |
| `mfa.reset` | `user.mfa_reset`, `auth.mfa_reset` | | warning | WebkitMFADisabled |
| `mfa.disabled` | `auth.mfa_factor_removed` | | warning | WebkitMFADisabled |
| `security.bulk_read` | `security.bulk_read` | `changes`: `actor`, `records` | warning | WebkitBulkRead |
| `export.created` | `dataio.export.create`, `dataio.export.sync` | | warning khi > 20/giờ | WebkitExportRateHigh |
| `export.downloaded` | `dataio.export.download` | | warning khi > 20/giờ | WebkitExportRateHigh |
| `sso.id_token_invalid` | `sso.id_token_invalid` | `result=failure`; `changes`: `provider`, `stage` (`callback` hoặc `backchannel_logout`), `reason` | critical khi > 5/10 phút | WebkitIDTokenInvalidSignature |

Ngưỡng nên giống `metrics.prometheusRule.securityAlerts` trong values.yaml, để hai đường cảnh báo khớp nhau.

**Riêng `sso.id_token_invalid`:** audit chỉ ghi tối đa 10 bản ghi/phút cho mỗi provider trên mỗi pod. Mục đích là để kẻ tấn
công không làm đầy bảng audit. Vì vậy số đếm trên SIEM có thể thấp hơn thực tế khi bị tấn công dồn dập. Hãy dùng ngưỡng thấp
(ví dụ ≥ 3 trong 10 phút), và coi metric Prometheus là số chính xác.

## Sigma

Logsource chung cho các luật bên dưới. Với backend Splunk hoặc OpenSearch, ánh xạ `product: webkit, service: audit` vào
index hoặc sourcetype chứa NDJSON ở trên, và giữ nguyên đường dẫn trường (`event.action`...).

```yaml
title: webkit break-glass account used
id: 6f0b7a52-3c1e-4d0a-9f6a-1d2c3b4a5e01
status: stable
description: Local password login while SSO is enforced (SEC-27). Every occurrence must be verified with the user.
logsource: {product: webkit, service: audit}
detection:
  sel:
    event.action: sso.break_glass
  condition: sel
fields: [event.occurred_at, event.actor.id, event.ip, event.request_id, host]
level: critical
tags: [attack.persistence, attack.t1078.001]
---
title: webkit super_admin role granted
id: 6f0b7a52-3c1e-4d0a-9f6a-1d2c3b4a5e02
status: stable
logsource: {product: webkit, service: audit}
detection:
  sel:
    event.action: role_binding.created
    event.changes.field: role_code
    event.changes.after: super_admin
  condition: sel
fields: [event.actor.id, event.changes, event.request_id]
level: high
tags: [attack.privilege_escalation, attack.t1098]
---
title: webkit MFA disabled or reset
id: 6f0b7a52-3c1e-4d0a-9f6a-1d2c3b4a5e03
status: stable
logsource: {product: webkit, service: audit}
detection:
  sel:
    event.action: [user.mfa_reset, auth.mfa_reset, auth.mfa_factor_removed]
  condition: sel
fields: [event.actor.id, event.target, event.ip]
level: high
tags: [attack.defense_evasion, attack.t1556.006]
---
title: webkit bulk read over 20,000 records per hour
id: 6f0b7a52-3c1e-4d0a-9f6a-1d2c3b4a5e04
status: stable
logsource: {product: webkit, service: audit}
detection:
  sel:
    event.action: security.bulk_read
  condition: sel
fields: [event.changes, event.actor.id]
level: medium
tags: [attack.collection, attack.t1213]
---
title: webkit export burst
id: 6f0b7a52-3c1e-4d0a-9f6a-1d2c3b4a5e05
status: experimental
description: More than 20 export creations/downloads in one hour (all actors). Tune to the project's normal volume.
logsource: {product: webkit, service: audit}
detection:
  sel:
    event.action: [dataio.export.create, dataio.export.sync, dataio.export.download]
  timeframe: 1h
  condition: sel | count() > 20
level: medium
tags: [attack.exfiltration, attack.t1567]
---
title: webkit invalid SSO ID token signatures
id: 6f0b7a52-3c1e-4d0a-9f6a-1d2c3b4a5e06
status: experimental
description: Audit rows are rate-limited (10/min/provider/pod), so the threshold is lower than the Prometheus one.
logsource: {product: webkit, service: audit}
detection:
  sel:
    event.action: sso.id_token_invalid
  timeframe: 10m
  condition: sel | count() >= 3
level: high
tags: [attack.credential_access, attack.t1606.002]
```

Cú pháp `count()` trong `condition` là dạng Sigma cũ. Với pySigma bản mới, hãy viết luật tương quan (`correlation:
type: event_count`) cho hai luật cuối.

## OpenSearch

Giả sử chỉ mục `webkit-audit-*` nhận NDJSON nguyên trạng.

Truy vấn tìm sự kiện đơn lẻ, dùng trong monitor kiểu "per query", chạy mỗi 1 phút trên 5 phút gần nhất:

```json
{
  "size": 50,
  "query": {"bool": {
    "filter": [{"range": {"event.occurred_at": {"gte": "now-5m"}}}],
    "should": [
      {"term": {"event.action": "sso.break_glass"}},
      {"terms": {"event.action": ["user.mfa_reset", "auth.mfa_reset", "auth.mfa_factor_removed"]}},
      {"term": {"event.action": "security.bulk_read"}},
      {"bool": {"filter": [
        {"term": {"event.action": "role_binding.created"}},
        {"term": {"event.changes.field": "role_code"}},
        {"term": {"event.changes.after": "super_admin"}}]}}
    ],
    "minimum_should_match": 1
  }},
  "collapse": {"field": "idempotency_key"}
}
```

Ngưỡng cho export, dùng monitor kiểu "bucket" hoặc trigger `ctx.results[0].hits.total.value > 20`:

```json
{"size": 0, "track_total_hits": true,
 "query": {"bool": {"filter": [
   {"range": {"event.occurred_at": {"gte": "now-1h"}}},
   {"terms": {"event.action": ["dataio.export.create", "dataio.export.sync", "dataio.export.download"]}}]}},
 "aggs": {"by_actor": {"terms": {"field": "event.actor.id", "size": 10}}}}
```

ID token không hợp lệ (trigger: `ctx.results[0].hits.total.value >= 3`; xem `changes` của từng bản ghi để biết provider và stage):

```json
{"size": 20, "track_total_hits": true,
 "query": {"bool": {"filter": [
   {"range": {"event.occurred_at": {"gte": "now-10m"}}},
   {"term": {"event.action": "sso.id_token_invalid"}}]}},
 "_source": ["event.occurred_at", "event.changes", "host"]}
```

PPL, dùng để tra cứu nhanh trong Discover:

```
source = webkit-audit-* | where `event.action` = 'sso.break_glass' | fields `event.occurred_at`, `event.actor.id`, `event.ip`, host
```

## Splunk

Giả sử `index=webkit sourcetype=webkit:audit`, với `KV_MODE=json`.

```spl
`comment("break-glass, super admin, MFA, bulk read: alert per result, schedule */1 * * * *, earliest=-5m")`
index=webkit sourcetype=webkit:audit
  ( event.action="sso.break_glass"
    OR event.action IN ("user.mfa_reset","auth.mfa_reset","auth.mfa_factor_removed")
    OR event.action="security.bulk_read"
    OR (event.action="role_binding.created" "event.changes{}.field"="role_code" "event.changes{}.after"="super_admin") )
| dedup idempotency_key
| eval severity=case('event.action'=="sso.break_glass","critical", true(),"warning")
| table _time severity event.action event.actor.id event.ip event.request_id host
```

```spl
`comment("export burst: earliest=-1h, trigger when results > 0")`
index=webkit sourcetype=webkit:audit event.action IN ("dataio.export.create","dataio.export.sync","dataio.export.download")
| dedup idempotency_key
| stats count AS exports dc(event.actor.id) AS actors values(event.actor.id) AS actor_ids
| where exports > 20
```

```spl
`comment("invalid ID token: earliest=-10m; audit is rate-limited, keep the threshold low")`
index=webkit sourcetype=webkit:audit event.action="sso.id_token_invalid"
| dedup idempotency_key
| spath path=event.changes{} output=chg | mvexpand chg | spath input=chg
| where field="provider" | stats count BY after
| where count >= 3
```

## Kiểm tra đường SIEM

Sau khi bật `audit.forward`:
1. Trong môi trường staging, đăng nhập bằng tài khoản break-glass. Kiểm tra cả hai: alert `WebkitBreakGlassUsed` và luật SIEM
   đầu tiên đều phải kêu.
2. Theo dõi `webkit_audit_outbox_oldest_pending_seconds`. Nếu giá trị này luôn vài giây là forwarder đang chạy kịp.
3. Diễn tập mỗi quý cùng với diễn tập khôi phục (runbook mục 8).
