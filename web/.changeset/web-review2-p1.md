---
---

Frontend review fixes: the Reports page shows the draft preview's loading and error state instead of the saved figures; System > Plugin integration policies show loading and error states, and an approval that hits a 409 closes the dialog so the reviewer re-approves the refreshed hash (the dialog no longer shows an old error when reopened); plugin bulk actions receive the narrowed plugin api; wildcard `datasets_read` (`*`, `<module>.*`) shows the risk badge of the datasets it covers; DataTable inline edit no longer submits twice (Enter then blur) and keeps the editor open when the save fails.
