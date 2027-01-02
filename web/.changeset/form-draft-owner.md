---
'@hieunyit/webkit-core': patch
'@hieunyit/webkit-ui': patch
---

Form drafts (`useWebkitForm` `draftKey`) are restored only for the user who saved them (`setDraftOwner`/`getDraftOwner`, kept by `AuthProvider`), and restoring merges object by object, so a subtree left out of the draft (such as `password_policy`) keeps its current value.
