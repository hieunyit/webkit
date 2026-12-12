"""schemathesis hooks for the contract fuzz (N5), loaded with SCHEMATHESIS_HOOKS=contract_hooks (tools/contract/schemathesis.sh).

map_headers: negative generation adds header names and values that HTTP itself forbids (control characters such as
\\x06 or \\x1c in a value, separators in a name). Go's net/http rejects such a request with a bare
"400 Bad Request" and closes the connection before any webkit code runs; under concurrency the client then often sees
"connection reset" instead of the 400 and the run fails with a Network Error that says nothing about the API.
The hook drops header names that are not RFC 9110 tokens and strips control characters from values, so every
request reaches the application; malformed-but-legal values (wrong formats, unknown headers) are still generated.
"""
import string

import schemathesis

_TCHAR = set("!#$%&'*+-.^_`|~" + string.ascii_letters + string.digits)


def _clean_value(v):
    if not isinstance(v, str):
        return v
    return "".join(c for c in v if c == "\t" or (ord(c) >= 0x20 and ord(c) != 0x7F))


def _clean(headers):
    if not isinstance(headers, dict):
        return headers
    return {k: _clean_value(v) for k, v in headers.items() if isinstance(k, str) and k and set(k) <= _TCHAR}


@schemathesis.hook
def map_headers(context, headers):
    # negative generation wraps the dict in a GeneratedValue(value, meta); positive generation passes it as is
    if hasattr(headers, "value") and hasattr(headers, "meta"):
        headers.value = _clean(headers.value)
        return headers
    return _clean(headers)
