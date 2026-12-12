# Bảng thuật ngữ giao diện (vi/en)

Bảng này áp dụng cho mọi chuỗi trong bundle i18n:
- `web/packages/webkit-core/src/i18n/{vi,en}.json`
- `web/packages/webkit-app/src/i18n/*.{vi,en}.json`
- bundle của module mẫu.

Thêm chuỗi mới thì dùng đúng từ trong bảng. Test `TestO_C4_glossaryAppliedInViBundles` chặn các từ cũ đã bỏ.

## Phân quyền (RBAC)
| Khái niệm | Tiếng Việt | English | Không dùng |
|---|---|---|---|
| Khu vực/hub RBAC | **Phân quyền** (chỉ làm tên khu vực, viết hoa) | Access Control | "phân quyền" để gọi một bản ghi |
| Role binding (bản ghi gán vai trò cho chủ thể trong một phạm vi) | **gán quyền** (tab/tiêu đề: "Gán quyền") | Role binding | "Role binding" trong bản vi; "phân quyền" |
| Nút tạo role binding | **Gán vai trò** (động từ: chọn vai trò để gán) | Assign role | |
| Thu hồi role binding | **Thu hồi gán quyền** | Revoke binding | "Thu hồi phân quyền" |
| Subject (user, group, service account nhận quyền) | **Chủ thể** (loại chủ thể, mã chủ thể) | Subject | "Đối tượng" khi nói về subject |
| Scope | **Phạm vi** | Scope | "scope" trong câu tiếng Việt (giữ nguyên trong ví dụ định dạng `module.loại:id`) |
| Role | **Vai trò** | Role | |
| Permission | **Quyền** | Permission | |

## Đối tượng và tài khoản
| Khái niệm | Tiếng Việt | English | Ghi chú |
|---|---|---|---|
| Object/resource bất kỳ (mục bị thao tác, đích của sự kiện audit) | **Đối tượng** | Item / Target | Không dùng cho subject của RBAC |
| Service account | **Service account** (viết thường chữ a, không dịch) | Service account | Không viết "Service Account" |
| API token | **Token API** | API token | Không viết "API token" trong bản vi |
| Passkey | **Passkey** | Passkey | |
| MFA | **Xác thực hai bước** (tiêu đề), "MFA" khi chật chỗ | Two-step verification / MFA | |

## Thông điệp lỗi (O2)
- API chỉ trả tiếng Anh. UI dịch theo `code`:
  - `errors.<code>` cho lỗi cấp problem;
  - `validation.<code>` cho `errors[].code`;
  - `enums.role.<role>` cho `required_role`.
- Mã của module có tiền tố, ví dụ `inventory.already_archived`. UI tra key `errors.already_archived` trong namespace của module.
- Thiếu key thì dùng thông điệp chung: `errors.http_<status>`, rồi `errors.generic`, hoặc `validation.invalid`.
  - `detail` tiếng Anh chỉ hiện ở dòng phụ (`lang="en"`) hoặc tooltip, không làm thông điệp chính.
- Giá trị enum thô (trạng thái job, import, loại chủ thể...) hiện qua `enumLabel(t, kind, value)` (`enums.<kind>.<value>`). Giá trị lạ thì hiện nguyên văn.
