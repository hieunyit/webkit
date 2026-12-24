---
"@hieunyit/webkit-core": major
---

Settings patch schemas (`Settings*Patch`) accept `null`: sending `null` for a key removes the stored value and the key returns to its default.
Breaking for TypeScript callers that read `.shape`: use `.unwrap().shape`.
