"""Prepare the OpenAPI document for schemathesis 4.4.1 (N5); work-arounds for tool limits, the served spec is unchanged.

1. (Authentication) The core spec offers `[{SessionCookie, CsrfToken}, {BearerToken}]`; schemathesis 4.4.1 flattens the
alternatives into required parameters, so every request carried a random `__Host-session` cookie next to the real
`Authorization` header and the server rightly answered 400 "cookie and API token together" before the handler. That is
handled by `--generation-with-security-parameters false` in schemathesis.sh (the token comes from -H), not here.
2. JSON only. schemathesis validates a response against the FIRST media type of the response
(extract_raw_response_schema_v3), whatever the Content-Type; GET /users and /audit-events list text/csv before
application/json, so every JSON page "violated" the CSV string schema. Moving JSON first is not enough: it then asks
for text/csv too and fails the phase for lack of a CSV deserializer. A response that has a JSON media type keeps only
its JSON media types (the CSV variants are covered by the Go tests).
3. Only /api/v1. Paths served outside /api/v1 (x-root-path: /healthz, /readyz, /metrics, /api/docs; x-protocol: SCIM at
/scim/v2) are dropped: schemathesis knows a single base URL, so it only ever got 404 for them. Probes are covered by Go
tests and the CI curl smoke, SCIM by the sso package tests.

Usage: python prepare-spec.py IN OUT
"""
import sys

import yaml


def json_only(content):
    if not isinstance(content, dict):
        return content
    js = {k: v for k, v in content.items() if "json" in k}
    return js or content


with open(sys.argv[1], encoding="utf-8") as f:
    doc = yaml.safe_load(f)
doc["paths"] = {p: it for p, it in (doc.get("paths") or {}).items() if not (it.get("x-root-path") or it.get("x-protocol"))}
for item in doc["paths"].values():
    for method, op in item.items():
        if not isinstance(op, dict):
            continue
        for resp in (op.get("responses") or {}).values():
            if isinstance(resp, dict) and "content" in resp:
                resp["content"] = json_only(resp["content"])
with open(sys.argv[2], "w", encoding="utf-8") as f:
    yaml.safe_dump(doc, f, allow_unicode=True, sort_keys=False)
