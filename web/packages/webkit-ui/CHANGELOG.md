# @hieunyit/webkit-ui

## 1.1.1

### Patch Changes

- Updated dependencies
  - @hieunyit/webkit-core@1.1.1

## 1.1.0

### Minor Changes

- f8ed6a2: Forms can keep unsaved edits across an expired session. `useWebkitForm` takes `draftKey` (and `draftAfterReset` for a form that loads server data with `reset()`): when the app loses the session it dispatches `SESSION_LOST_EVENT` (exported by webkit-core), a dirty form saves its values to `sessionStorage` without credential, code, token, key or secret fields, and the same form restores them once after the new sign-in. The system settings, profile, group edit and service account edit forms use it.
- 7c92977: Ids step back: `CopyableValue` shows the first 8 characters of a UUID (copying still gives the whole value; `full` shows all
  of it, `iconOnly` with `label` only a copy button), `DetailPage` turns `copyableId` into a "Copy ID" button, and audit events
  name the person instead of an id. New `Avatar` (initials on a colour that stays the same per person, tokens `--wk-accent-1..6`).
  Session lists read "Chrome 131 · Windows". Sidebar items are links, so they open in a new tab.

### Patch Changes

- c2ddf62: Dependency updates: `@radix-ui/react-dialog` 1.3.6, `@radix-ui/react-dropdown-menu` 2.3.1, `@radix-ui/react-tabs` 1.2.6, `@radix-ui/react-toast` 1.3.6 and `@radix-ui/react-tooltip` 1.5.1. Dev tooling: Playwright 1.66.1, postcss 8.5.35, typescript-eslint 8.76.0.
- a682e79: Form drafts (`useWebkitForm` `draftKey`) are restored only for the user who saved them (`setDraftOwner`/`getDraftOwner`, kept by `AuthProvider`), and restoring merges object by object, so a subtree left out of the draft (such as `password_policy`) keeps its current value.
- d4e9965: Distinguish server searches with no matches from empty lists, reset pending searches with filters, and keep the selected tab visible on narrow screens. Keep IAM creation actions in the hub header.
  
  Keep tablet navigation in a drawer and let page actions wrap without squeezing the heading.
- d4e9965: Keep navigation and form actions visible on narrow screens, group profile and personal-data actions, and clarify invitation and export labels. Add an optional sticky form footer and short, reduced-motion-aware dialog and drawer entrances.
- 8e23c16: Name the section selector of `Tabs` "Select section" (new `app.selectSection` key) instead of "Open menu", and expose the narrow-screen value labels of the Personal Settings session and API token tables to screen readers.
- d4e9965: Standardize responsive list actions, form feedback, settings, report controls and administration layouts.
  
  Load the email preview parser on demand and preserve formatting under strict CSP in WebKit.
- d4e9965: Refine workspace navigation, responsive page layouts, authentication, administration and shared controls across themes.
- Updated dependencies [d4e9965]
- Updated dependencies [b9f1668]
- Updated dependencies [a682e79]
- Updated dependencies [f8ed6a2]
- Updated dependencies [7c92977]
- Updated dependencies [adad88a]
- Updated dependencies [4ebbaa1]
- Updated dependencies [619e0dc]
- Updated dependencies [d4e9965]
- Updated dependencies [8e23c16]
- Updated dependencies [d4e9965]
  - @hieunyit/webkit-core@1.1.0
