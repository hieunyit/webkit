---
---

Đợt R1 (ba mức cách ly plugin). Frontmatter rỗng như các changeset chưa phát hành khác (gộp vào 1.0.0, không bump).

- `@hieunyit/webkit-core`: kiểu sinh từ spec có thêm `Plugin.isolation` (`trusted | isolated | remote`),
  `Plugin.approval_mode` (`git | ui`), `Plugin.tier` và `limits.tier` (`light | standard | heavy`);
  `PluginCapabilities` có thêm `plugin_read`, `exports` và `core_references` (chỉ có khi plugin khai).
- Không đổi API runtime của frontend. Riêng plugin `trusted`, ESLint chỉ cảnh báo, không chặn.
