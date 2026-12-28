# Audit hash chain (`audit.tamper_evidence`)

With the hash chain on, every new audit event carries an HMAC that links it to the event before it. The HMAC covers the event's columns in `core.audit_events` except `id` (and `event_hash` itself); the IP, the user agent and the name and e-mail of the actor are covered through `pii_digest`. Someone who can edit the table but does not have the key cannot recompute the chain.

Two limits to know before you turn it on:

- The chain only contains events written while it is on. Events that already exist (or are written while it is off) are outside the chain and are not checked.
- Turning the chain on does not detect anything by itself. You have to run [`audit-verify`](#checking-the-chain) (or [schedule](#scheduling) it); there is no API.

The default is `none` (off): the chain needs a key, and every audited write has to queue for the head of the chain ([throughput](postgres-tuning.md#audit-hash-chain-throughput)).

## Turning it on

1. Create a key: `openssl rand -base64 32`, and put it in the env variable `WEBKIT_KEYS_AUDIT_HMAC`. The key must not be in `webkit.yaml`.
2. Set `audit.tamper_evidence: hash_chain` (or env `WEBKIT_AUDIT_TAMPER_EVIDENCE=hash_chain`). With Helm: `config.audit.tamper_evidence: hash_chain`; the chart reads the key from the Secret (`secrets.auditHmacKey`).
3. Deploy again.

Do not replace the key on its own; see [rotating the key](#rotating-the-key). With the chain on and no key, the app refuses to start. An `audit.tamper_evidence` that is set but empty (`""` or null in `webkit.yaml`, or an empty env `WEBKIT_AUDIT_TAMPER_EVIDENCE`) is refused as well: write `none` or `hash_chain`, or remove both the key and the env variable.

## Checking the chain

```sh
webkit audit-verify [--json] [--anchor <seq>:<hash>]...
```

Run it with the same configuration and env as the app pods (`WEBKIT_DB_URL`, `WEBKIT_KEYS_AUDIT_HMAC`, `WEBKIT_KEYS_AUDIT_HMAC_PREVIOUS`...), for example `kubectl exec deploy/<release> -- /webkit audit-verify`. The command only reads: it does not migrate, does not run workers and writes nothing. Logs go to stderr, the result to stdout.

The command reads the whole chain in one snapshot (`REPEATABLE READ`), so the app can keep writing during the check without causing false reports. The session of the command turns off `statement_timeout` and `idle_in_transaction_session_timeout`; a `transaction_timeout` set on the server (PostgreSQL 17) can still cut it off, and the command then exits with 1. While the check runs, DDL on `core.audit_events` (the `partitions` command) has to wait and can fail, and audit writes can be held for a few seconds behind the waiting DDL: do not run it at the same time as `partitions`. The run time grows with the number of events; it has not been measured on large data.

| Exit status | Meaning |
|---|---|
| 0 | The chain is valid. This also covers `audit.tamper_evidence: hash_chain` with no event in the chain yet (`empty`). |
| 3 | **The chain is invalid.** Used for this case only. |
| other (1) | Not checked: a wrong argument, a wrong configuration, no connection to the database, not migrated, a missing HMAC key; the chain is off and there is no event to check; or an anchor was removed by retention (`anchor_retired`). |

The output for people has the number of events checked, the result, the chain head `seq:hash` and the first 20 mismatches (all of them are counted). `--json` prints exactly one object: `result` (`valid`, `invalid`, `empty`, `anchor_retired`, `error`), `tamper_evidence`, `checked`, `accepted_anonymized`, `retention_gaps`, `head_seq`, `head_hash`, `next_anchor`, `anchors[]` (`seq`, `status`), `mismatch_count`, `mismatches[]` (`seq`, `event_id`, `reason`), `error`.

Events that were written before the chain was turned off are still checked with `tamper_evidence: none`.

### Anchors outside the database

Someone with the HMAC key and write access to the database can rewrite both the end of the chain and the chain head table, and the chain stays valid. The way to detect this is to keep an **anchor** where they cannot change it:

1. After every successful check, take `next_anchor` (in the form `<seq>:<hash>`). The command prints no anchor for an invalid chain.
2. Store it in the SIEM or an object-lock store, outside the reach of the database administrator. The log of the [CronJob](#scheduling) is an anchor only if it is shipped to such a place soon enough.
3. In the next check, pass `--anchor <seq>:<hash>` (can be repeated). The command checks that row `seq` still has that hash and that the chain head has not gone back below it.

An anchor only protects the chain up to its position: events written after the newest anchor can still be rewritten. The more often you check and store an anchor, the smaller this window is.

| Anchor status | Meaning |
|---|---|
| `ok` | It matches. |
| `mismatch` | The row now has another hash: history was rewritten. |
| `head_behind` | The chain head is lower than the anchor: the end was cut off, or the database was restored to a point before the anchor. |
| `row_missing` | The row is gone and retention does not explain it. |
| `retired` | The row is gone, it is on the old side that retention removes, and the remaining data is already older than the retention period. This anchor cannot prove anything any more: replace it with a newer one. |

### Retention

`partitions` removes the whole oldest month, so it is normal for the start of the chain to disappear. Because `seq` follows the order in which events join the chain while `occurred_at` is stamped earlier, around midnight (UTC) on the first day of a month an event of the old month can sit between two events of the new month; removing the old month leaves a hole. The command accepts that hole (`retention_gaps`) when it is at the very start of the oldest remaining month and the events on both sides of it are stamped within the first hour of the month. If no event after the hole is within that first hour, the command reports `prev_hash_mismatch` even though retention may be the cause: compare `occurred_at` of the reported row and of the row before it.

## Scheduling

With Helm:

```yaml
config:
  audit:
    tamper_evidence: hash_chain
auditVerify:
  enabled: true
  schedule: "47 3 * * *"   # away from partitions.schedule
  args: ["audit-verify", "--json"]   # add "--anchor", "<seq>:<hash>"
metrics:
  prometheusRule:
    enabled: true
```

The CronJob runs with the app's Secret and ConfigMap (no DDL rights) and does not retry on failure. The alert `WebkitAuditVerifyFailed` reads the metric `kube_job_failed` of **kube-state-metrics**: a cluster without it gets no alert, and you have to watch the Job yourself. The alert also does not fire when the CronJob is suspended (`suspend`) or no longer runs. Without Helm, run the command from your own cron or scheduler and raise an alarm when the exit status is not 0.

## When a check fails

Exit status 1: read the error message, fix the cause and run it again. The chain has not been checked, so there is no conclusion yet.

Exit status 3:

1. Preserve the evidence: save the output, back up or snapshot the database, keep the database logs. Do not edit the audit tables and do not change the key. If the mismatch is near the oldest part, suspend the CronJob `partitions` so that retention does not remove it.
2. Rule out operational causes: a wrong key, or a key missing from `WEBKIT_KEYS_AUDIT_HMAC_PREVIOUS` (usually many `event_hash_mismatch` and `pii_digest_mismatch`); the database was just restored (`head_behind`); the database is a copy on which `anonymize-copy` was run (`pii_digest_mismatch`, the chain of the copy cannot be checked).
3. If you cannot explain it, treat it as a [security incident](../runbook.md#5-security-incidents): who has write access to the database (superuser, table owner), and could they read the key.

| `reason` | Meaning |
|---|---|
| `event_hash_mismatch` | The content of the event differs from what was signed (or the key is wrong). |
| `pii_digest_mismatch` | The IP, user agent, name or email was changed, and not by anonymization. |
| `prev_hash_mismatch` | An event was deleted or inserted right before this row. |
| `chain_head_mismatch` | The chain head does not match the last row: the end was deleted or extended. This also happens when every event in the chain has passed the retention period (the chain has been off for longer than that period). |
| `anchor_mismatch`, `anchor_head_behind`, `anchor_row_missing` | See the table of anchor statuses. |

## What checking the chain does not prove

- Events written while the chain was off. Anyone with `INSERT` rights (including the app's login) can also add rows without `event_hash`: they show up in audit queries but are not checked.
- The `id` of an event: the HMAC does not cover this column.
- Deletion of the **oldest** events: the remaining chain is still valid. An anchor in the deleted part reports `row_missing`, unless the remaining data is already older than the retention period: then it is `retired` (exit status 1), which cannot be told apart from retention.
- Events between two events that are stamped within the first hour of the oldest remaining month ([retention](#retention)).
- Someone who has the key, when there is no external anchor: they can rewrite history, or delete every event and reset the chain head (result `empty`, exit status 0).

## Rotating the key

Put the new key in `WEBKIT_KEYS_AUDIT_HMAC` and the old key in `WEBKIT_KEYS_AUDIT_HMAC_PREVIOUS` (several keys are separated by commas; env only). Keep every old key as long as you keep events signed with it, and protect it like the current key: the app still accepts hashes computed with an old key. Without the old key, those events fail the chain check.

With Helm, the chart does not map this variable. Add the key to the Secret, then declare it through `extraEnv`:

```yaml
extraEnv:
  - name: WEBKIT_KEYS_AUDIT_HMAC_PREVIOUS
    valueFrom:
      secretKeyRef:
        name: webkit-secrets  # secrets.existingSecret
        key: WEBKIT_KEYS_AUDIT_HMAC_PREVIOUS
```

The other way is to add the variable's name to `secrets.appKeys` (Helm replaces the whole list, so keep the default names).

When plugins write audit events, a pod that does not know the new key yet quarantines plugin entries queued by a pod that already changed keys. To avoid this, rotate in two rollouts: first add the new key to `WEBKIT_KEYS_AUDIT_HMAC_PREVIOUS` and keep the current key; then swap the two keys.

## The startup warning

When `app.deploy_env=production` and `audit.tamper_evidence` is set neither in `webkit.yaml` nor in the environment, the app logs a `WARN` line that starts with `config audit.tamper_evidence:`. This warning never stops the start, also with `config.strict=true`.

This line, and the refusal of an empty value, happen when the app initializes fully: `serve` (the app pods) and the commands `create-admin`, `reset-mfa`, `maintenance`, `rotate-keys`, `routes` and `audit-verify`. The commands `migrate` and `partitions` (the Helm Job and CronJob) do not check this key.

| Value | Chain | Warning in production |
|---|---|---|
| not set | off | yes |
| `none` | off | no: you chose to keep it off |
| `hash_chain` | on | no |
| set but empty | the app refuses to start | |

With Helm, `config.audit.tamper_evidence: ""` (the chart's default) means "not set": the key is left out of `webkit.yaml`, and the notes after `helm install` or `helm upgrade` say that the chain is not on. Older values that contain `none` (copied from the previous default, or kept by `helm upgrade --reuse-values`) count as a choice, so there is no warning: check `helm get values <release> --all` if you never chose it yourself.
