---
'@hieunyit/webkit-app': patch
---

`createApp` now loads the signed-in shell (`AppShell`: top bar, menu) as a separate chunk, so the sign-in pages download about 5 KB less JavaScript. A loading state shows while the chunk arrives. The `AppShell` export is unchanged.
