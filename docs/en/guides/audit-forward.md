# Forwarding audit to an external log store (`audit.forward`)

Every audit record produces, in the same transaction, one outbox event `core.audit.recorded`. The `audit.forward` subscription (of the audit component) reads the record back and pushes it to the configured target.

Protection against edits of the audit records inside the database is a separate setting: [the audit hash chain](audit-hash-chain.md).

## Configuration (`webkit.yaml` or Helm `config.audit`)
| Key | Default | Meaning |
|---|---|---|
| `audit.forward` | `""` (off) | `stdout`: JSON lines on stdout, collected by the node's log agent (Fluent Bit). `http://…`, `https://…`: POST NDJSON batches. |
| `audit.forward_include_pii` | `false` | Adds the `audit_pii` data (actor name and email, IP, user agent). Not sent by default. |
| `audit.forward_batch_size` | `100` | Events per batch (1..1000). |
| `audit.forward_timeout` | `10s` | Timeout of each HTTP call. |
| `audit.forward_max_attempts` | `10` | Attempts through the outbox before the dead letter. |
| `audit.forward_tls_verify` | `true` | Verifies the TLS certificate. Turn it off only in test environments. |
| `audit.forward_ca_file` | `""` | PEM file with an additional CA. |
| `audit.forward_auth_header` | `Authorization` | Name of the authentication header. |
| `audit.forward_auth_env` | `WEBKIT_AUDIT_FORWARD_AUTH` | Environment variable (secret) with the header value, for example `Bearer …`. No variable, no header. |

An invalid `audit.forward` value makes the app refuse to start. For an HTTP target, open the egress `networkPolicy.egress.siem`.

## Format
Each event is one JSON line:

```json
{"schema":"webkit.audit.v1","source":"webkit","host":"<pod>","idempotency_key":"<audit event id>","event":{ AuditEvent as in GET /audit-events/{id} }}
```

With `forward_include_pii=false`, the fields `event.actor.name`, `event.actor.email`, `event.ip` and `event.user_agent` are empty.

For an HTTP target:
- The body has `Content-Type: application/x-ndjson`.
- The `Idempotency-Key` header is the sha256 of the ids in the batch.
- The receiver deduplicates by `idempotency_key`.

## Delivery guarantees
- **At least once.** A batch succeeds when the target returns 2xx.
- **Retries within one call.** Network errors, 408, 429 and 5xx are retried up to 3 times, with a backoff of 250 ms and then 500 ms, plus jitter.
- **Retries through the outbox.** After that the outbox retries the whole batch with exponential backoff, based on the `jobs` base backoff.
- **Dead letter.** After `forward_max_attempts` attempts the delivery becomes `status='failed'` in `core.event_deliveries` and is kept for 30 days.
- **Replaying the dead letter:** `UPDATE core.event_deliveries SET status='pending', attempt=0, next_attempt_at=now() WHERE subscription='audit.forward' AND status='failed';`
- **Turning forwarding off with deliveries left.** The remaining deliveries fail with `disabled` and go to the dead letter. They are not dropped silently.

## Metrics
- `webkit_audit_outbox_pending`: `audit.forward` deliveries waiting or running.
- `webkit_audit_outbox_oldest_pending_seconds`: the lag, i.e. the age of the oldest waiting event.
- `webkit_audit_outbox_dead_letter`: deliveries that were given up.
- `webkit_audit_forward_failures_total{reason}`: the reasons are `network`, `timeout`, `http_4xx`, `http_5xx`, `disabled`, `load`.
- `webkit_audit_forwarded_total`.

The alert rules are in `deploy/helm/webkit/templates/prometheusrule.yaml`.

## Security events
`webkit_security_events_total{action}` increases when one of these audit actions is written:

| Label | Audit action |
|---|---|
| `sso.break_glass` | `sso.break_glass` |
| `rbac.super_admin_granted` | `role_binding.created` with `changes.role_code=super_admin` |
| `mfa.reset` | `auth.mfa_reset`, `user.mfa_reset` |
| `mfa.disabled` | `auth.mfa_factor_removed` |
| `security.bulk_read` | `security.bulk_read` |
| `export.created` | `dataio.export.create`, `dataio.export.sync` |
| `export.downloaded` | `dataio.export.download` |
| `sso.id_token_invalid` | `sso.id_token_invalid` |

For `sso.id_token_invalid`, the metric counts every bad ID token or logout token. Audit records are limited to 10 per minute per provider per pod.
