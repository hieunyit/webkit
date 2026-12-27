# Audit hash chain (`audit.tamper_evidence`)

With the hash chain on, every new audit event carries an HMAC that covers all its columns and links it to the event before it. Someone who can edit the table but does not have the key cannot recompute the chain.

The default is `none` (off): the chain needs a key, and every audited write has to queue for the head of the chain ([throughput](postgres-tuning.md#audit-hash-chain-throughput)).

## Turning it on

1. Create a key: `openssl rand -base64 32`, and put it in the env variable `WEBKIT_KEYS_AUDIT_HMAC`. The key must not be in `webkit.yaml`.
2. Set `audit.tamper_evidence: hash_chain` (or env `WEBKIT_AUDIT_TAMPER_EVIDENCE=hash_chain`). With Helm: `config.audit.tamper_evidence: hash_chain`; the chart reads the key from the Secret (`secrets.auditHmacKey`).
3. Deploy again.

Do not change the key once it has been used: older events could no longer be verified. With the chain on and no key, the app refuses to start.

## The startup warning

When `app.deploy_env=production` and `audit.tamper_evidence` is set neither in `webkit.yaml` nor in the environment, the app logs a `WARN` line that starts with `config audit.tamper_evidence:`. This warning never stops the start, also with `config.strict=true`.

| Value | Chain | Warning in production |
|---|---|---|
| not set | off | yes |
| `none` | off | no: you chose to keep it off |
| `hash_chain` | on | no |

With Helm, `config.audit.tamper_evidence: ""` (the chart's default) means "not set": the key is left out of `webkit.yaml`, and the notes after `helm install` or `helm upgrade` say that the chain is not on. Older values that contain `none` (copied from the previous default, or kept by `helm upgrade --reuse-values`) count as a choice, so there is no warning: check `helm get values <release> --all` if you never chose it yourself.
