---
"@hieunyit/webkit-ui": patch
"@hieunyit/webkit-app": patch
"@hieunyit/webkit-core": patch
---

Accessibility fixes: form controls have a new `--wk-control-border` token (3:1 or better in both themes, `wk-control-border` in the Tailwind preset and `WEBKIT_TOKENS.color.controlBorder`); the shell has a skip-to-content link and locks page scroll behind the mobile drawer; `DataTable` columns can be resized from the keyboard and column-menu buttons are named by header text; `Alert` is `role="alert"` only for `danger` and `warning`, `role="status"` otherwise (pass `role` to override); `DropdownMenuCheckboxItem` shows its check; `ConfirmDialog` no longer uses a fixed input id; `Switch` forwards its ref; report chart focus rings use `--wk-focus` instead of the undefined `--wk-ring`.
