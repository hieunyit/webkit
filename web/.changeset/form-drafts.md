---
"@hieunyit/webkit-core": minor
"@hieunyit/webkit-ui": minor
"@hieunyit/webkit-app": patch
---

Forms can keep unsaved edits across an expired session. `useWebkitForm` takes `draftKey` (and `draftAfterReset` for a form that loads server data with `reset()`): when the app loses the session it dispatches `SESSION_LOST_EVENT` (exported by webkit-core), a dirty form saves its values to `sessionStorage` without credential, code, token, key or secret fields, and the same form restores them once after the new sign-in. The system settings, profile, group edit and service account edit forms use it.
