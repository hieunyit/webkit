# Sample SIEM rules (spec 9.4)

webkit sends security alerts over two independent paths. Turn on both.

1. **Prometheus/Alertmanager**: the `webkit.security` group in `deploy/helm/webkit/templates/prometheusrule.yaml`. It is based on the counter
   `webkit_security_events_total{action}`. See docs/en/runbook.md sections 10.2–10.9.
2. **SIEM**: audit is forwarded (`audit.forward`) as NDJSON. This page has sample rules for the events above:
   Sigma, OpenSearch queries, and Splunk SPL.

The SIEM path keeps working when Prometheus is down, retains data longer, and can correlate with other sources (VPN, IdP, EDR).
The Prometheus path does not depend on the forwarder: if the forwarder stops, the `WebkitAuditForward*` alerts fire.

## Format of a forwarded record

Each audit event is one JSON line, written to stdout (collected by Fluent Bit/Vector) or sent in batches over HTTP (`Content-Type:
application/x-ndjson`):

```json
{"schema":"webkit.audit.v1","source":"webkit","host":"webkit-7c9d-abcde","idempotency_key":"0193f0c2-...",
 "event":{"id":"0193f0c2-...","seq":81234,"occurred_at":"2026-12-12T08:15:02.123Z",
          "actor":{"type":"user","id":"...","name":"...","email":"..."},
          "action":"sso.break_glass","module":"core","target":{...},"scope":{...},"result":"success",
          "changes":[{"field":"method","before":null,"after":"password"}],
          "reason":"","batch_id":null,"request_id":"...","ip":"203.0.113.7","user_agent":"..."}}
```

- `event` has the same shape as `GET /api/v1/audit-events/{id}`.
- `event.actor.name`, `event.actor.email`, `event.ip` and `event.user_agent` are present only with `audit.forward_include_pii=true`. The rules
  below do not require these fields; if you have them, use them to enrich the alert.
- **Deduplicate by `idempotency_key`**, because the forwarder can send again after a network error. Over HTTP, the `Idempotency-Key` header is
  the sha256 of the ids in the batch.
- `event.changes` is an array of `{field, before, after}`. OpenSearch flattens arrays of objects by default, so
  `event.changes.field` and `event.changes.after` match value by value. That is enough for the rules below. To match exact
  (field, after) pairs, map the field as `nested`.

## Mapping table

| Metric label `action` | Audit `event.action` | Extra condition | Severity | Prometheus alert |
|---|---|---|---|---|
| `sso.break_glass` | `sso.break_glass` | | critical | WebkitBreakGlassUsed |
| `rbac.super_admin_granted` | `role_binding.created` | `changes`: `field=role_code`, `after=super_admin` | warning | WebkitSuperAdminGranted |
| `mfa.reset` | `user.mfa_reset`, `auth.mfa_reset` | | warning | WebkitMFADisabled |
| `mfa.disabled` | `auth.mfa_factor_removed` | | warning | WebkitMFADisabled |
| `security.bulk_read` | `security.bulk_read` | `changes`: `actor`, `records` | warning | WebkitBulkRead |
| `export.created` | `dataio.export.create`, `dataio.export.sync` | | warning above 20/hour | WebkitExportRateHigh |
| `export.downloaded` | `dataio.export.download` | | warning above 20/hour | WebkitExportRateHigh |
| `sso.id_token_invalid` | `sso.id_token_invalid` | `result=failure`; `changes`: `provider`, `stage` (`callback` or `backchannel_logout`), `reason` | critical above 5/10 minutes | WebkitIDTokenInvalidSignature |

Keep the thresholds equal to `metrics.prometheusRule.securityAlerts` in values.yaml, so that the two alert paths agree.

**For `sso.id_token_invalid`:** audit writes at most 10 records per minute per provider per pod, so that an attacker cannot
fill the audit table. The count in the SIEM can therefore be lower than reality during a heavy attack. Use a low threshold
(for example ≥ 3 in 10 minutes) and treat the Prometheus metric as the exact number.

## Sigma

All rules below share one logsource. For a Splunk or OpenSearch backend, map `product: webkit, service: audit` to the
index or sourcetype that holds the NDJSON above, and keep the field paths (`event.action`...).

```yaml
title: webkit break-glass account used
id: 6f0b7a52-3c1e-4d0a-9f6a-1d2c3b4a5e01
status: stable
description: Local password login while SSO is enforced. Every occurrence must be verified with the user.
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

`count()` in `condition` is the old Sigma form. With current pySigma, write the last two rules as correlation rules (`correlation:
type: event_count`).

## OpenSearch

This assumes that the index `webkit-audit-*` receives the NDJSON unchanged.

A query for single events, for a "per query" monitor that runs every minute over the last 5 minutes:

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

The export threshold, for a "bucket" monitor or the trigger `ctx.results[0].hits.total.value > 20`:

```json
{"size": 0, "track_total_hits": true,
 "query": {"bool": {"filter": [
   {"range": {"event.occurred_at": {"gte": "now-1h"}}},
   {"terms": {"event.action": ["dataio.export.create", "dataio.export.sync", "dataio.export.download"]}}]}},
 "aggs": {"by_actor": {"terms": {"field": "event.actor.id", "size": 10}}}}
```

Invalid ID tokens (trigger: `ctx.results[0].hits.total.value >= 3`; read `changes` of each record for the provider and stage):

```json
{"size": 20, "track_total_hits": true,
 "query": {"bool": {"filter": [
   {"range": {"event.occurred_at": {"gte": "now-10m"}}},
   {"term": {"event.action": "sso.id_token_invalid"}}]}},
 "_source": ["event.occurred_at", "event.changes", "host"]}
```

PPL, for a quick look in Discover:

```
source = webkit-audit-* | where `event.action` = 'sso.break_glass' | fields `event.occurred_at`, `event.actor.id`, `event.ip`, host
```

## Splunk

This assumes `index=webkit sourcetype=webkit:audit` with `KV_MODE=json`.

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
`comment("earliest=-10m; invalid ID token; audit is rate-limited, keep the threshold low")`
index=webkit sourcetype=webkit:audit event.action="sso.id_token_invalid"
| dedup idempotency_key
| spath path=event.changes{} output=chg | mvexpand chg | spath input=chg
| where field="provider" | stats count BY after
| where count >= 3
```

## Checking the SIEM path

After you turn on `audit.forward`:
1. In staging, sign in with the break-glass account. Check both: the `WebkitBreakGlassUsed` alert and the first SIEM rule
   must fire.
2. Watch `webkit_audit_outbox_oldest_pending_seconds`. If it stays at a few seconds, the forwarder keeps up.
3. Drill this every quarter together with the recovery drill (runbook section 8).
