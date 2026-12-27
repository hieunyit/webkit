---
"@hieunyit/webkit-core": patch
---

`@hieunyit/webkit-core`: `generateIdempotencyKey()` no longer uses `Math.random()`. When `crypto.randomUUID` is missing (plain http on a non-localhost host), it builds a v4 UUID from `crypto.getRandomValues`; if no secure random source exists it throws an error instead of returning a weak key.
