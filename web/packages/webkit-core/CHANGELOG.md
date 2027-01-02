# @hieunyit/webkit-core

## 1.1.1

### Patch Changes

- No package change: released together with Webkit 1.1.1 (publishing of the container image, pending-approval alert and runbook).

## 1.1.0

### Minor Changes

- f8ed6a2: Forms can keep unsaved edits across an expired session. `useWebkitForm` takes `draftKey` (and `draftAfterReset` for a form that loads server data with `reset()`): when the app loses the session it dispatches `SESSION_LOST_EVENT` (exported by webkit-core), a dirty form saves its values to `sessionStorage` without credential, code, token, key or secret fields, and the same form restores them once after the new sign-in. The system settings, profile, group edit and service account edit forms use it.
- d4e9965: Add `createStrictTypedClient(api)` for the core API and `createStrictTypedClient<paths>(api)` for plugin APIs. The opt-in factory checks that calls supply any path parameters, query parameters, and request bodies required by OpenAPI.

### Patch Changes

- d4e9965: Clarify SSO prerequisites, distinguish empty import and export histories, and use a readable label for email tasks in the job queue and inbox.
- b9f1668: `@hieunyit/webkit-core`: `generateIdempotencyKey()` no longer uses `Math.random()`. When `crypto.randomUUID` is missing (plain http on a non-localhost host), it builds a v4 UUID from `crypto.getRandomValues`; if no secure random source exists it throws an error instead of returning a weak key.
- a682e79: Form drafts (`useWebkitForm` `draftKey`) are restored only for the user who saved them (`setDraftOwner`/`getDraftOwner`, kept by `AuthProvider`), and restoring merges object by object, so a subtree left out of the draft (such as `password_policy`) keeps its current value.
- 7c92977: Ids step back: `CopyableValue` shows the first 8 characters of a UUID (copying still gives the whole value; `full` shows all
  of it, `iconOnly` with `label` only a copy button), `DetailPage` turns `copyableId` into a "Copy ID" button, and audit events
  name the person instead of an id. New `Avatar` (initials on a colour that stays the same per person, tokens `--wk-accent-1..6`).
  Session lists read "Chrome 131 · Windows". Sidebar items are links, so they open in a new tab.
- adad88a: The roles list shows "All permissions" for `super_admin` (and any role holding `*`) instead of a permission count. Home without `reports:read` now lists shortcuts to the admin pages the user can open and to personal settings.
- 4ebbaa1: Sign-in: when too many failed attempts block the next one (429), the page shows the time left from `Retry-After` as a countdown and disables the button until it ends, instead of the generic "try again in a few minutes". New key `auth.loginWait`.
- 619e0dc: The sign-in wait message no longer says the attempts failed: the limit also counts every attempt from one address.
- d4e9965: Keep navigation and form actions visible on narrow screens, group profile and personal-data actions, and clarify invitation and export labels. Add an optional sticky form footer and short, reduced-motion-aware dialog and drawer entrances.
- 8e23c16: Name the section selector of `Tabs` "Select section" (new `app.selectSection` key) instead of "Open menu", and expose the narrow-screen value labels of the Personal Settings session and API token tables to screen readers.
