# @hieunyit/webkit-app

## 1.1.1

### Patch Changes

- Updated dependencies
  - @hieunyit/webkit-core@1.1.1
  - @hieunyit/webkit-ui@1.1.1

## 1.1.0

### Patch Changes

- d4e9965: Clarify SSO prerequisites, distinguish empty import and export histories, and use a readable label for email tasks in the job queue and inbox.
- d4e9965: Group dashboard filters, make dashboard selection accessible on narrow screens, and surface unavailable data and unsaved changes. Refine branded sign-in screens and focus errors after failed sign-in.
- d4e9965: Give Dashboard navigation, controls and content clearer visual hierarchy. Refine shared page headings, buttons, cards and administrative history surfaces.
- f8ed6a2: Forms can keep unsaved edits across an expired session. `useWebkitForm` takes `draftKey` (and `draftAfterReset` for a form that loads server data with `reset()`): when the app loses the session it dispatches `SESSION_LOST_EVENT` (exported by webkit-core), a dirty form saves its values to `sessionStorage` without credential, code, token, key or secret fields, and the same form restores them once after the new sign-in. The system settings, profile, group edit and service account edit forms use it.
- 7c92977: Ids step back: `CopyableValue` shows the first 8 characters of a UUID (copying still gives the whole value; `full` shows all
  of it, `iconOnly` with `label` only a copy button), `DetailPage` turns `copyableId` into a "Copy ID" button, and audit events
  name the person instead of an id. New `Avatar` (initials on a colour that stays the same per person, tokens `--wk-accent-1..6`).
  Session lists read "Chrome 131 · Windows". Sidebar items are links, so they open in a new tab.
- adad88a: The roles list shows "All permissions" for `super_admin` (and any role holding `*`) instead of a permission count. Home without `reports:read` now lists shortcuts to the admin pages the user can open and to personal settings.
- d4e9965: Distinguish server searches with no matches from empty lists, reset pending searches with filters, and keep the selected tab visible on narrow screens. Keep IAM creation actions in the hub header.
  
  Keep tablet navigation in a drawer and let page actions wrap without squeezing the heading.
- 4ebbaa1: Sign-in: when too many failed attempts block the next one (429), the page shows the time left from `Retry-After` as a countdown and disables the button until it ends, instead of the generic "try again in a few minutes". New key `auth.loginWait`.
- 619e0dc: The sign-in wait message no longer says the attempts failed: the limit also counts every attempt from one address.
- c49821b: "Requires permission" hints show the permission's catalog name with its code, for example "Requires permission Manage users (user:manage)", instead of the bare code. The bare code stays while the catalog loads or when the permission is not in it.
- d4e9965: Improve Dashboard card hierarchy, tablet placement and refresh feedback. Refine shared page headings, form spacing and the application top bar.
- d4e9965: Keep navigation and form actions visible on narrow screens, group profile and personal-data actions, and clarify invitation and export labels. Add an optional sticky form footer and short, reduced-motion-aware dialog and drawer entrances.
- 8e23c16: Name the section selector of `Tabs` "Select section" (new `app.selectSection` key) instead of "Open menu", and expose the narrow-screen value labels of the Personal Settings session and API token tables to screen readers.
- d4e9965: Standardize responsive list actions, form feedback, settings, report controls and administration layouts.
  
  Load the email preview parser on demand and preserve formatting under strict CSP in WebKit.
- d4e9965: Refine workspace navigation, responsive page layouts, authentication, administration and shared controls across themes.
- Updated dependencies [d4e9965]
- Updated dependencies [b9f1668]
- Updated dependencies [c2ddf62]
- Updated dependencies [a682e79]
- Updated dependencies [f8ed6a2]
- Updated dependencies [7c92977]
- Updated dependencies [adad88a]
- Updated dependencies [d4e9965]
- Updated dependencies [4ebbaa1]
- Updated dependencies [619e0dc]
- Updated dependencies [d4e9965]
- Updated dependencies [8e23c16]
- Updated dependencies [d4e9965]
- Updated dependencies [d4e9965]
- Updated dependencies [d4e9965]
  - @hieunyit/webkit-core@1.1.0
  - @hieunyit/webkit-ui@1.1.0
