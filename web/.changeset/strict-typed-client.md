---
'@hieunyit/webkit-core': minor
---

Add `createStrictTypedClient(api)` for the core API and `createStrictTypedClient<paths>(api)` for plugin APIs. The opt-in factory checks that calls supply any path parameters, query parameters, and request bodies required by OpenAPI.
