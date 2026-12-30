---
---

New look for the admin UI: neutral greys instead of blue-greys, a dimmed navigation frame (`--wk-frame`,
`--wk-frame-active`) around a white page, sentence-case table headers, softer badges and danger buttons, one select
arrow on every platform, and short entrance animations (`--wk-motion-*`, off with `prefers-reduced-motion`).

Ids step back: `CopyableValue` shows the first 8 characters of a UUID (`full` shows all of it, `iconOnly` with `label`
only a copy button), `DetailPage` turns `copyableId` into a "Copy ID" button, and audit events name the person instead of
an id. New `Avatar` (initials on a colour that stays the same per person). Browsers read "Chrome 131 · Windows".

Sidebar items are links, so they open in a new tab. An empty search says that nothing matches.
