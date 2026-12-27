# Audit hash chain (`audit.tamper_evidence`)

With the hash chain on, every new audit event carries an HMAC that links it to the event before it. The HMAC covers the event's columns in `core.audit_events` except `id` (and `event_hash` itself); the IP, the user agent and the name and e-mail of the actor are covered through `pii_digest`. Someone who can edit the table but does not have the key cannot recompute the chain.

Two limits to know before you turn it on:

- The chain only contains events written while it is on. Events that already exist (or are written while it is off) are outside the chain and are not checked.
- Turning the chain on does not detect anything by itself. The function that checks the chain (`VerifyChain`) is only called in tests for now: there is no command or API an operator can run.

The default is `none` (off): the chain needs a key, and every audited write has to queue for the head of the chain ([throughput](postgres-tuning.md#audit-hash-chain-throughput)).

## Turning it on

1. Create a key: `openssl rand -base64 32`, and put it in the env variable `WEBKIT_KEYS_AUDIT_HMAC`. The key must not be in `webkit.yaml`.
2. Set `audit.tamper_evidence: hash_chain` (or env `WEBKIT_AUDIT_TAMPER_EVIDENCE=hash_chain`). With Helm: `config.audit.tamper_evidence: hash_chain`; the chart reads the key from the Secret (`secrets.auditHmacKey`).
3. Deploy again.

Do not replace the key on its own; see [rotating the key](#rotating-the-key). With the chain on and no key, the app refuses to start. An `audit.tamper_evidence` that is set but empty (`""` or null in `webkit.yaml`, or an empty env `WEBKIT_AUDIT_TAMPER_EVIDENCE`) is refused as well: write `none` or `hash_chain`, or remove both the key and the env variable.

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

This line, and the refusal of an empty value, happen when the app initializes fully: `serve` (the app pods) and the commands `create-admin`, `reset-mfa`, `maintenance`, `rotate-keys` and `routes`. The commands `migrate` and `partitions` (the Helm Job and CronJob) do not check this key.

| Value | Chain | Warning in production |
|---|---|---|
| not set | off | yes |
| `none` | off | no: you chose to keep it off |
| `hash_chain` | on | no |
| set but empty | the app refuses to start | |

With Helm, `config.audit.tamper_evidence: ""` (the chart's default) means "not set": the key is left out of `webkit.yaml`, and the notes after `helm install` or `helm upgrade` say that the chain is not on. Older values that contain `none` (copied from the previous default, or kept by `helm upgrade --reuse-values`) count as a choice, so there is no warning: check `helm get values <release> --all` if you never chose it yourself.
