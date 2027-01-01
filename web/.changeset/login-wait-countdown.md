---
"@hieunyit/webkit-app": patch
"@hieunyit/webkit-core": patch
---

Sign-in: when too many failed attempts block the next one (429), the page shows the time left from `Retry-After` as a countdown and disables the button until it ends, instead of the generic "try again in a few minutes". New key `auth.loginWait`.
