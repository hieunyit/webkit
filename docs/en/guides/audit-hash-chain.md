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
webkit audit-verify [--json] [--anchor <seq>:<hash>]... [--legacy-before <seq>]
                    [--first-seq <seq>] [--accept-gap <prev>:<next>]... [--accept-unchained <n>]
```

Run it with the same configuration and env as the app pods (`WEBKIT_DB_URL`, `WEBKIT_KEYS_AUDIT_HMAC`, `WEBKIT_KEYS_AUDIT_HMAC_PREVIOUS`...), for example `kubectl exec deploy/<release> -- /webkit audit-verify`. The command only reads: it does not migrate, does not run workers and writes nothing. Logs go to stderr, the result to stdout.

| Flag | Meaning |
|---|---|
| `--json` | Print exactly one JSON object. |
| `--anchor <seq>:<hash>` | A head kept [outside the database](#anchors-outside-the-database). Can be repeated. |
| `--legacy-before <seq>` | You confirm, from outside the database, that events with a lower sequence number may carry the [old unkeyed hash](#events-hashed-without-a-key). |
| `--first-seq <seq>` | You confirm, from outside the database, that the events before this sequence number are gone for a legitimate reason: see [a missing start](#a-missing-start). |
| `--accept-gap <prev>:<next>` | You investigated the hole between the events `prev` and `next`: see [accepting a hole](#accepting-a-hole). Can be repeated. |
| `--accept-unchained <n>` | You confirmed, from outside the database, that the events without `event_hash` were written while the chain was off: accept at most `n` of them. See [events outside the chain](#events-outside-the-chain). |

### Results

The command succeeds only for `valid`. Treat every other result as a failed check.

| `result` | Exit status | Meaning | What to do |
|---|---|---|---|
| `valid` | 0 | Every chained event checked out. What your flags accepted is still listed (`prefix_accepted`, `accepted_gaps`, `legacy_unkeyed`). | Store `next_anchor`. |
| `invalid` | 3 | **Evidence of tampering** (or the wrong key). Used for this case only. | [When a check fails](#when-a-check-fails). |
| `empty` | 1 | There is no chained event, so nothing was verified. | Expected only right after the chain was turned on. If it has been on with traffic, treat it as a security incident: the events and the head may have been wiped. It reads `empty` only [until the app writes the next event](#anchors-outside-the-database). |
| `prefix_missing` | 1 | The oldest events are gone (`first_seq` is above 1) and the oldest remaining one (`oldest_occurred_at`) is too young for retention to explain it. | See [a missing start](#a-missing-start) for the legitimate causes. If none applies, treat it as tampering. |
| `unexplained_gap` | 1 | A hole in the oldest month that retention may or may not have left (`unexplained_gaps`). | Compare `occurred_at` of the events on both sides, look in the database logs for deletes, then [accept it](#accepting-a-hole). |
| `legacy_unconfirmed` | 1 | Events were accepted by the unkeyed hash and you gave no `--legacy-before`. | [Confirm the epoch](#events-hashed-without-a-key). |
| `unchained_unconfirmed` | 1 | There are more events without `event_hash` (`unchained_total`) than `--accept-unchained` allows. | See [events outside the chain](#events-outside-the-chain). If the chain was never off, treat it as tampering. |
| `anchor_retired` | 1 | An anchored event was removed by retention, so that anchor was not checked. The rest of the chain is valid. | Replace the anchor with a newer one (`next_anchor`). |
| `error` | 1 | Not checked: a wrong configuration, no connection to the database, not migrated, a missing HMAC key. | Read `error`, fix the cause, run again. |

A wrong argument also exits with 1. When more than one reason applies, `not_proven` lists them all and `result` is the first of them (`invalid` wins over all).

The output for people has the same information. `--json` prints: `result`, `not_proven`, `hint` (set when the wrong key could be the cause), `tamper_evidence`, `checked`, `accepted_anonymized`, `accepted_anonymized_unchained`, `pii_removed_by_retention`, `retention_gaps`, `gaps[]` and `unexplained_gaps[]` (`prev_seq`, `next_seq`, `missing`), `accepted_gaps[]` (the same fields), `prefix_accepted`, `first_seq_confirmed`, `retention_months`, `retention_source`, `first_seq`, `oldest_occurred_at`, `hmac_from_seq`, `legacy_unkeyed`, `legacy_before`, `unchained_total`, `unchained_accepted`, `unchained_after_start`, `unchained_newest`, `head_seq`, `head_hash`, `next_anchor` (only for `valid` and `anchor_retired`), `anchors[]` (`seq`, `status`), `mismatch_count`, `mismatches[]` (`seq`, `event_id`, `reason`, and `prev_seq` for a broken link or a jump in the numbers; the first 20, all are counted), `error`.

Two counts are information only and never fail the check on their own:

- `unchained_after_start`: the part of `unchained_total` that is dated after the start of the chain, with the newest time in `unchained_newest`. The date is written by whoever inserts the row, so it proves nothing.
- `accepted_anonymized_unchained`: rows accepted as anonymized whose only `privacy.anonymize` event is not in the chain (the chain was off during the anonymization, or someone inserted the event). Such an event is counted in `unchained_total` too.

Events that were written before the chain was turned off are still checked with `tamper_evidence: none`.

### Time and resources

The command reads the whole chain with one query in one snapshot (`REPEATABLE READ`), so the app can keep writing during the check without causing false reports. The run time grows linearly with the number of events, and the memory of the command does not grow. Measured on a 4 vCPU machine with PostgreSQL 16 on the same host, default settings, 12 monthly partitions and small events:

| Events | Time | Peak memory of the command |
|---|---|---|
| 200,000 | 2.1 s | 38 MB |
| 1,000,000 | 10.5 s | 40 MB |

PostgreSQL sorts the result in temporary files, about 0.85 GB for 1,000,000 events in that test. Leave that much disk space, and a `temp_file_limit`, if you set one, must allow it.

The session of the command turns off `statement_timeout` and `idle_in_transaction_session_timeout`; a `transaction_timeout` set on the server (PostgreSQL 17) can still cut it off, and the command then exits with 1. While the check runs, DDL on `core.audit_events` (the `partitions` command) has to wait and can fail, and audit writes can be held for a few seconds behind the waiting DDL: do not run it at the same time as `partitions`.

### Anchors outside the database

Anyone who can write the tables (table owner, superuser) can delete the newest events and set the chain head back to an earlier one. **This needs no key**, and the remaining chain stays valid. Someone who has the key too can write a different history. The way to detect both is to keep an **anchor** where they cannot change it:

1. After every successful check, take `next_anchor` (in the form `<seq>:<hash>`). The command prints none for a chain that is not proven, and labels its head `head (not an anchor)`.
2. Store it in the SIEM or an object-lock store, outside the reach of the database administrator. The log of the [CronJob](#scheduling) is an anchor only if it is shipped to such a place soon enough.
3. In the next check, pass `--anchor <seq>:<hash>` (can be repeated). The command checks that row `seq` still has that hash and that the chain head has not gone back below it.

An anchor only protects the chain up to its position: events written after the newest anchor can still be cut or rewritten. The more often you check and store an anchor, the smaller this window is. A fixed `--anchor` in a schedule stops working once retention removes its event: the check then reports `anchor_retired`, and you have to put in a newer one.

| Anchor status | Meaning |
|---|---|
| `ok` | It matches. |
| `mismatch` | The row now has another hash: history was rewritten. |
| `head_behind` | The chain head is lower than the anchor: the end was cut off, or the database was restored to a point before the anchor. |
| `row_missing` | The row is gone and retention does not explain it. |
| `retired` | The row is gone on the side that retention removes, and the remaining data is older than the retention period. This anchor cannot prove anything any more. |
| `unexplained_gap` | The row is inside an unexplained gap. |

**Without an anchor, a wipe or a cut goes unnoticed.** Deleting every event and resetting the head reads `empty` only until the app writes the next event; from then on the result is `valid` with `first_seq` 1. Deleting the newest events and setting the head back reads `valid` as well. Only `--anchor` detects either. A sign of a wipe is a recent `oldest_occurred_at` together with `first_seq` 1 on an installation that is older than that. The CronJob passes no anchor unless you add one to `auditVerify.args`.

### Events hashed without a key

Events that joined the chain before the upgrade to the keyed hash (migration `202612111300`) carry a plain SHA-256. `core.audit_hash_epoch.hmac_from_seq`, set by that migration to the head of the chain plus one, says from which `seq` on the keyed hash is required. An installation that started on the keyed hash has `1` and no such events.

The app login can only read that row, but the table owner can raise it and rebuild the history with the unkeyed hash, which needs no key. So the command reports the epoch (`hmac_from_seq`) and the number of rows it accepted that way (`legacy_unkeyed`), and when that number is above 0 the result is `legacy_unconfirmed` until you pass `--legacy-before <seq>`:

- Take the number from a source the database administrator cannot change: a log or backup from the time of the upgrade, or the `hmac_from_seq` of an earlier check that you stored outside. Reading it from the live database and passing it back confirms nothing.
- It must be equal to or above the epoch. An epoch above it is the mismatch `epoch_above_confirmed` (exit status 3).

Even when confirmed, those events are weaker: the unkeyed hash does not cover `module`, the scope, `reason`, the session, `batch_id` or `request_id`, and if no keyed event follows them, all of them can be rewritten.

### Events outside the chain

An event without `event_hash` is not verified at all: the app writes one only while the chain is off, but anyone with `INSERT` rights (the app's login too) can add one, with any date. It still shows up in audit queries. So the command counts every such event (`unchained_total`), whatever its date, and the result is `unchained_unconfirmed` while that number is above `--accept-unchained` (0 by default).

- **Turning the chain on** in an installation with older events: those events have no hash. Check that `unchained_total` matches the events written before the switch (for example the count you get on a copy of the database from the day before), then pass `--accept-unchained <unchained_total>`.
- **A period with the chain off**: the same, with the events of that period. Take the dates from the change of `tamper_evidence` (values, a deployment log), not from the events.
- Retention removes old events, so the number only goes down: you do not have to lower the flag. A higher number means a new event outside the chain: if the chain was not off, treat it as tampering.

The flag only bounds the number: someone who deletes an event outside the chain and inserts another one in its place is not detected.

### Retention

`partitions` removes the whole oldest month, so it is normal for the start of the chain to disappear. The check uses the **larger** of `audit.retention_months` of its configuration and the `core.audit.retention_months` setting, and prints the value and where it came from (`retention_source`): the app's login can write the setting, and a short one would pass off a deletion as retention. **Keep the configured value equal to the setting.** If you lower retention in the settings only, `partitions` follows the setting, and the check then reports `prefix_missing`, or `invalid` for an anchor or a hole, because the configuration does not explain what was removed.

#### A missing start

The check reports `prefix_missing` when events are gone from the start and the oldest remaining month started after the retention cutoff. Legitimate causes:

- The retention period was **raised** after an earlier drop.
- No chained event dates from the month of the retention cutoff (the chain was off, or the installation was idle).

Find out from outside the database that one of them applies (the change of the setting or of the values, the log of the `partitions` run, an earlier check you stored), then pass `--first-seq <seq>` with the `first_seq` of the report. The check accepts the missing start while the first remaining event has a number **not above** `<seq>`, reports `valid`, and prints what it accepted (`prefix_accepted`, `first_seq_confirmed`).

- **It covers only what was already gone.** With `<seq>` equal to the `first_seq` you saw, deleting one more event from the start raises `first_seq` above it, and the result is `prefix_missing` again. Never pass a larger number than the report shows: it would permit deleting up to it. A number above the head of the chain has no effect.
- **You can leave it in place.** When retention later removes more months it explains them itself, and the flag is not used. If a later month cannot be explained either (idle again), `prefix_missing` returns with a higher `first_seq`: investigate again and replace the number.
- An anchor on an event that is gone this way still reads `row_missing` (`invalid`): replace it with a newer one.

Without the flag, the result goes away by itself once the cutoff reaches the oldest remaining month.

**Missing PII.** `partitions` deletes the `audit_pii` rows of a month before it detaches the partition. While it runs, or after it was interrupted, rows of a month that is wholly past the cutoff may have no PII: they are counted in `pii_removed_by_retention`, and their hash and links are still checked. A missing `audit_pii` row anywhere else is the mismatch `pii_missing`.

**Gaps.** `seq` follows the order in which events join the chain while `occurred_at` is stamped earlier, so an event of the old month can sit between two events of the new month, usually around midnight (UTC) on the first day; removing the old month leaves a hole. A hole in the oldest remaining month, after the month before it has passed the retention period, is judged by the time stamps of the events on both sides:

- Both within the first hour of the month: accepted and listed in `gaps[]`.
- Anything else (both still in that month): `unexplained_gap`, never `valid` by itself. This covers an event stamped before midnight but chained hours later.

Any other hole is `prev_hash_mismatch`. That includes a hole at a month whose previous month has not passed the retention period, so after raising retention a hole that retention left earlier reads as invalid: compare `occurred_at` of the reported row and of the row before it.

#### Accepting a hole

After you have investigated a hole, pass `--accept-gap <prev>:<next>` with the sequence numbers on both sides: `prev_seq` and `next_seq` of `unexplained_gaps[]`, or `prev_seq` and `seq` of the mismatch. The flag accepts the hole between exactly these two events and nothing else; every other check of both events still runs, and the hole stays listed in `accepted_gaps[]`. When one more event next to it is deleted the numbers change and the flag no longer matches. Once retention has removed the month the flag is unused and can be dropped. An anchor on an event inside the hole is not accepted with it: it reads `row_missing`, `retired` or `unexplained_gap` as it would without the flag.

#### The default partition

Events whose month had no partition when they were written are in `core.audit_events_default`. `partitions` never removes them, or their PII. An old event there stays the oldest one for good, and once later months are dropped the hole after it is not at the start of the chain: the check then reports `prev_hash_mismatch`. Keep partitions created ahead (alert `WebkitAuditPartitionMissing`).

Two ways out:

- Change no data: `--accept-gap`. The numbers of the hole change every time retention drops another month, so you have to update the flag each time.
- Delete the rows of the default partition that are past the retention period, as retention would. This deletes audit data: back it up first, and get the approval your rules require. Run the statements as the owner of the tables (the migrate role), with the retention of your installation in place of 12. They delete nothing when the rows are not the start of the chain (an old time stamp chained after newer events); use `--accept-gap` then. To try them without effect, end with `ROLLBACK` instead of `COMMIT`. Writes to the default partition wait while they run. Afterwards run `audit-verify`; an anchor on a deleted event reads `retired`.

<!-- default-partition-cleanup -->
```sql
BEGIN;
SET LOCAL timezone = 'UTC';
LOCK TABLE core.audit_events_default IN SHARE ROW EXCLUSIVE MODE;
-- 12 = the retention in months (the larger of the configuration and the setting).
CREATE TEMP TABLE old_default ON COMMIT DROP AS
  SELECT id, occurred_at, seq, event_hash FROM core.audit_events_default
  WHERE occurred_at < date_trunc('month', now() - interval '12 months');
-- Stops unless every chained row to delete comes before every chained row that stays.
DO $$ BEGIN
  IF ((SELECT max(seq) FROM old_default WHERE event_hash IS NOT NULL) >=
      (SELECT min(e.seq) FROM core.audit_events e WHERE e.event_hash IS NOT NULL
         AND NOT EXISTS (SELECT 1 FROM old_default o WHERE o.id = e.id AND o.occurred_at = e.occurred_at))) IS NOT FALSE
  THEN RAISE EXCEPTION 'these rows are not the start of the chain: nothing was deleted';
  END IF;
END $$;
DELETE FROM core.audit_pii p USING old_default o WHERE p.audit_event_id = o.id AND p.occurred_at = o.occurred_at;
ALTER TABLE core.audit_events_default DISABLE TRIGGER audit_events_append_only;
DELETE FROM core.audit_events_default d USING old_default o WHERE d.id = o.id AND d.occurred_at = o.occurred_at;
ALTER TABLE core.audit_events_default ENABLE TRIGGER audit_events_append_only;
COMMIT;
```

## Scheduling

With Helm:

```yaml
config:
  audit:
    tamper_evidence: hash_chain
auditVerify:
  enabled: true
  schedule: "47 3 * * *"   # away from partitions.schedule
  args: ["audit-verify", "--json"]   # add "--anchor", "<seq>:<hash>", "--legacy-before", "<seq>", "--first-seq", "<seq>", "--accept-gap", "<prev>:<next>" or "--accept-unchained", "<n>"
  staleAfterSeconds: 176400   # above two periods of schedule
metrics:
  prometheusRule:
    enabled: true
```

Without `--anchor` in `args` the CronJob cannot detect [a wiped chain or a cut end](#anchors-outside-the-database).

**When you turn the chain off**, set `auditVerify.enabled=false` too. With no chained event every run fails; with old ones the check keeps passing without covering anything new, and once all of them have passed the retention period it reads `invalid` (critical alert).

The CronJob runs with the app's Secret and ConfigMap (no DDL rights). Exit status 3 fails the Job at once (`podFailurePolicy`); any other failure is retried twice, so that one transient failure does not fail it. `activeDeadlineSeconds` covers all attempts together.

The alerts read metrics of **kube-state-metrics**: a cluster without it gets no alert, and you have to watch the Job yourself.

| Alert | Severity | When |
|---|---|---|
| `WebkitAuditChainInvalid` | critical | A Job failed with exit status 3. It tells this apart by the `reason` label of `kube_job_status_failed`: kube-state-metrics gives no reason (or `PodFailurePolicy`) for it. |
| `WebkitAuditVerifyFailed` | warning | A Job failed for another reason (`BackoffLimitExceeded`, `DeadlineExceeded`): not verified or not proven. |
| `WebkitAuditVerifyStale` | warning | No run has succeeded for `staleAfterSeconds` (`kube_cronjob_status_last_successful_time`): the check keeps failing, is suspended or does not run. |

If your Prometheus drops `kube_job_status_failed`, an invalid chain raises only `WebkitAuditVerifyFailed`: read the log of the Job. `WebkitAuditChainInvalid` stays until the failed Job is deleted (`kubectl delete job <name>`) or the CronJob removes it when more Jobs fail (it keeps 3); a later successful run does not clear it. `WebkitAuditVerifyFailed` also clears when the CronJob's last success is newer than the start of the failed Job (metric `kube_job_status_start_time`). `WebkitAuditVerifyStale` clears with the next successful run. Without Helm, run the command from your own cron or scheduler and raise an alarm when the exit status is not 0.

## When a check fails

Exit status 1: the chain was not checked or not proven. Follow the table of [results](#results).

Exit status 3:

1. Preserve the evidence: save the output, back up or snapshot the database, keep the database logs. Do not edit the audit tables and do not change the key. If the mismatch is near the oldest part, suspend the CronJob `partitions` so that retention does not remove it.
2. Rule out operational causes: a wrong key, or a key missing from `WEBKIT_KEYS_AUDIT_HMAC_PREVIOUS` (usually many `event_hash_mismatch` and `pii_digest_mismatch`); the database was just restored (`head_behind`); the database is a copy on which `anonymize-copy` was run (`pii_digest_mismatch`, the chain of the copy cannot be checked); a wrong `--legacy-before`; retention lowered in the settings but not in the configuration.
3. If you cannot explain it, treat it as a [security incident](../runbook.md#5-security-incidents): who has write access to the database (superuser, table owner), and could they read the key.

| `reason` | Meaning |
|---|---|
| `event_hash_mismatch` | The content of the event differs from what was signed (or the key is wrong). |
| `pii_digest_mismatch` | The IP, user agent, name or email was changed, and not by anonymization. Anonymization leaves the user agent, name and email empty and the IP cut to /24 (IPv4) or /48 (IPv6), and records `privacy.anonymize`; any other rewrite is reported. |
| `pii_missing` | The `audit_pii` row of the event is gone. |
| `prev_hash_mismatch` | An event was deleted or inserted right before this row. |
| `seq_gap` | The row links to the one before it but its number does not follow: events were deleted and the chain head was rewritten to hide it. The app never writes this. |
| `seq_invalid` | A chained event with a sequence number below 1: it was not written by the app. |
| `chain_head_mismatch` | The chain head does not match the last row: the end was deleted or extended. This also happens when every event in the chain has passed the retention period (the chain has been off for longer than that period). |
| `epoch_above_confirmed` | `hmac_from_seq` is above your `--legacy-before`. |
| `anchor_mismatch`, `anchor_head_behind`, `anchor_row_missing` | See the table of anchor statuses. |

## What checking the chain does not prove

- Events without `event_hash`: written while the chain was off, or inserted by anyone with `INSERT` rights (including the app's login). They show up in audit queries but are only counted: an event replaced by another one stays within `--accept-unchained`.
- The `id` of an event: the HMAC does not cover this column.
- Deletion of the **newest** events together with a reset of the chain head, without an [anchor](#anchors-outside-the-database) newer than them. No key is needed for this. With every event deleted the result is `empty` (exit status 1) only until the app writes again, then `valid`.
- Deletion inside the oldest remaining month after the month before it has expired is reported as `unexplained_gap` (exit status 1, warning alert), not `invalid`: it looks like what retention can leave. Do not ignore it.
- What you accept with `--first-seq` or `--accept-gap`: the check takes your word for it.
- Deletion of the **oldest** events once the rest is older than the retention period: it cannot be told apart from retention.
- Events between two events that are stamped within the first hour of the oldest remaining month, and the PII of events in a month past retention.
- PII cut to the anonymized form for a user who has a `privacy.anonymize` event. With the roles of `deploy/db-roles.sql`, **the app login alone can do this**: it may `SET ROLE webkit_privacy` to blank the PII, and it can insert the `privacy.anonymize` event without a hash. That event raises `unchained_total` (`unchained_unconfirmed`) unless `--accept-unchained` already covers it; `accepted_anonymized_unchained` above 0 is expected only for anonymizations that ran while the chain was off.
- [Events hashed without a key](#events-hashed-without-a-key).
- Someone who has the key, when there is no external anchor: they can rewrite history.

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
