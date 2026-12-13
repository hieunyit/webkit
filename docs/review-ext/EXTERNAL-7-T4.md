# Review ngoài #7, phần T4

| Điểm | Kết luận | Bằng chứng | Cách sửa | Test |
|---|---|---|---|---|
| 3.1 Deps.HTTP sửa được | ĐÚNG | go/module/deps.go (trước là `HTTP *http.Client`) | interface `module.HTTPClient`, go/module/http.go | `TestT_4_DepsHTTPTransportIsFixed` |
| 3.1 zone IPv6 | ĐÚNG MỘT PHẦN: chỉ lọt khi rule có AllowPrivate; NAT64 có zone thì lọt cả khi không | pluginiso/egress.go:101 `blockedAddr` | bỏ zone trước khi kiểm và khi dial (egress.go:106, 220) | `TestT_4_ZonesAndTransitionAddresses` |
| 3.1 NAT64 + allowPrivate | ĐÚNG | egress.go:101 | `alwaysBlocked` (egress.go:81); Host header phải được phép | `TestT_4_ClientRefusesEmbeddedMetadata`, `TestT_4_HostHeader` |
| 3.2 đọc file, giá trị hàm, http.Dir, biến temp | ĐÚNG | pluginlint.go:406 `fsCalls`, :816, :1158 | theo dõi giá trị hàm và đường dẫn temp, kiểu cấm theo giá trị, đích decode | `TestT_4_AnalyzerBypasses`, `TestT_4_AnalyzerLegitimate` |
| 3.4 PoC 1, 2 (check.mjs) | ĐÚNG | check.mjs `lexSql`, `SQL_RULES` | chuẩn hoá khoảng trắng và comment, nhãn `<<x>>`; quét mọi file .sql | `TestT_4_sql_bypasses`, `TestT_4_sql_files`, `TestT_4_sql_legitimate` |
| 3.4 PoC 3 (tên có nháy) | SAI với check.mjs: `\bpg_notify\b` khớp cả tên có nháy. Đúng với guard_plugin.go (R1 đã sửa) | check.mjs `SQL_RULES` | không cần; giữ test | `TestT_4_sql_bypasses` |
| Phát hiện thêm: goose ENVSUB | ĐÚNG (không có trong review) | goose v3.30.2 sqlparser/parser.go `extractAnnotation` | danh sách annotation được phép, ở check.mjs và guard_plugin.go (điều phối sửa, người dùng duyệt) | `TestT_4_sql_bypasses`, `TestT_PluginGuardGooseEnvsub` |
| 3.5 ESLint | ĐÚNG (phần lớn). `Object.assign({}, window)` đã có trong rule cũ, chưa kiểm riêng trên bản cũ | eslint/{rules,index,eslint.config}.mjs | thêm rule, bỏ danh sách ignore, `scanFrontend` trong check.mjs | `TestT_4_eslint_bypasses`, `_legitimate`, `_coverage`, `TestT_4_frontend_files` |
| 3.5 cache lõi và hook API | ĐÚNG | `useQueryClient()`, `useAuth().api.setHooks` trong plugin | QueryClient riêng từng plugin, `pluginApi` | web/packages/webkit-app/src/t4.pluginScope.test.tsx |
| Plugin cùng JS realm và cùng tiến trình Go | CHẤP NHẬN | docs/guides/plugin-isolation.md | ghi giới hạn; cách ly thật cần mức `remote` | |
