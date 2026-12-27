# UI glossary (vi/en)

This glossary applies to every string in the i18n bundles:
- `web/packages/webkit-core/src/i18n/{vi,en}.json`
- `web/packages/webkit-app/src/i18n/*.{vi,en}.json`
- the bundle of the sample module.

Use exactly these terms in new strings. A web test blocks the old terms that were dropped.

## Access control (RBAC)
| Concept | Vietnamese | English | Do not use |
|---|---|---|---|
| The RBAC area/hub | **Phân quyền** (only as the name of the area, capitalized) | Access Control | "phân quyền" for a single record |
| Role binding (the record that gives a subject a role within a scope) | **gán quyền** (tab/title: "Gán quyền") | Role binding | "Role binding" in the Vietnamese UI; "phân quyền" |
| The button that creates a role binding | **Gán vai trò** (verb: choose a role to assign) | Assign role | |
| Revoking a role binding | **Thu hồi gán quyền** | Revoke binding | "Thu hồi phân quyền" |
| Subject (the user, group or service account that receives the permission) | **Chủ thể** (loại chủ thể, mã chủ thể) | Subject | "Đối tượng" for a subject |
| Scope | **Phạm vi** | Scope | "scope" in a Vietnamese sentence (keep it in format examples such as `module.type:id`) |
| Role | **Vai trò** | Role | |
| Permission | **Quyền** | Permission | |

## Objects and accounts
| Concept | Vietnamese | English | Notes |
|---|---|---|---|
| Any object/resource (the item acted on, the target of an audit event) | **Đối tượng** | Item / Target | Not for an RBAC subject |
| Service account | **Service account** (lower-case "a", not translated) | Service account | Not "Service Account" |
| API token | **Token API** | API token | Not "API token" in the Vietnamese UI |
| Passkey | **Passkey** | Passkey | |
| MFA | **Xác thực hai bước** (titles), "MFA" where space is tight | Two-step verification / MFA | |

## Error messages
- The API returns English only. The UI translates by `code`:
  - `errors.<code>` for a problem-level error;
  - `validation.<code>` for `errors[].code`;
  - `enums.role.<role>` for `required_role`.
- Module codes have a prefix, for example `inventory.already_archived`. The UI looks up the key `errors.already_archived` in the module's namespace.
- When a key is missing the UI uses a general message: `errors.http_<status>`, then `errors.generic`, or `validation.invalid`.
  - The English `detail` appears only on a secondary line (`lang="en"`) or in a tooltip, never as the main message.
- Raw enum values (job state, import state, subject type...) are shown through `enumLabel(t, kind, value)` (`enums.<kind>.<value>`). Unknown values are shown as they are.
