# Cách ly plugin: database, egress, secret

Hợp đồng: docs/plans/plugin-contract.md §4 và §8. Code: `go/internal/platform/pluginiso`. Migration: `202612201100_core_api.sql`, `202612221000_p7_plugin_hardening.sql`, `202612261000_core_api_grants.sql` (đặc quyền theo capability). Vận hành: [runbook](../runbook.md) §2.1b. Các đối tượng `core_api` (view, hàm, cột, điều kiện truy cập, rủi ro): `contracts/core-api/catalog.yaml`, bảng nằm ở mục "`core_api`" bên dưới.

## Mô hình tin cậy (đọc phần này trước)

Plugin là **code Go được biên dịch vào tiến trình server**. Mọi thứ dưới đây bảo vệ **đường dữ liệu**: những gì role database của plugin, các lời gọi `core_api`, client egress và secret của nó tới được. Nó **không** cách ly tiến trình. Plugin trong tiến trình mà lọt qua phân tích tĩnh (`unsafe`, `//go:linkname`, cgo, dependency bên thứ ba độc hại hoặc bị chiếm quyền, lỗi của analyzer) có thể đọc và ghi bộ nhớ của cả server: pool core, khoá HMAC của audit, khoá session, mọi plugin khác. Các kiểm soát ở database khi đó không giúp được, vì code như vậy dùng được chính kết nối của core.

Vì vậy:
- **Plugin trong tiến trình là code tin cậy.** Hãy review như code core (CODEOWNERS trên `plugins.lock`, `plugins.capabilities.json`, `go.mod`/`go.sum`, `go/platform/**`, `go/module/**`; `webkit-plugin check` với pluginlint, govulncheck và diff dependency). Phần cách ly ở đây giới hạn thiệt hại của plugin **có lỗi** và làm plugin độc hại tốn công hơn; nó không phải sandbox.
- **Code không tin cậy cần ranh giới ngoài tiến trình** (một tiến trình hoặc container riêng nói chuyện với core qua API có xác thực, với role DB riêng). Chế độ đó đã được duyệt và nằm trong kế hoạch (DECISIONS 2026-12-12); khi chưa có, chỉ chạy plugin nội bộ đã review.

Lớp nào chặn được gì, xếp từ mạnh nhất:

| Lớp | Ai thực thi | Chặn được |
|---|---|---|
| Review, CODEOWNERS, `webkit-plugin check` | con người và CI, trước khi build | kiểm soát duy nhất chống code độc hại |
| Role database của plugin và các grant của nó | Postgres | plugin có lỗi, hoặc plugin nằm trong quy tắc pluginlint, dùng pool riêng và `core_api` |
| Duyệt capability (`plugins.capabilities.json`, `pending_approval`) | core, ở Go và ở database | bản nâng cấp xin thêm egress, secret hoặc `core_read` ngoài phần đã duyệt |
| `Deps` niêm phong, pluginlint, chốt chặn SQL của migration | core và analyzer | vô tình chạm vào core; chúng làm việc tấn công tốn công hơn, nhưng code lọt qua pluginlint thì cũng lọt qua chúng |

Các biện pháp gia cố đảm bảo plugin nằm trong quy tắc của pluginlint không tìm thấy gì để leo thang:
- `Deps` mà plugin nhận chỉ chứa closure (`plugins.Manager.Seal`): không field nào trỏ tới service của core, pool core, khoá hay cấu hình (`config.RootOf` trả nil), nên reflection (đằng nào cũng bị cấm) không tìm được gì;
- pluginlint chỉ cho phép một danh sách package webkit cụ thể (`go/module`, `go/platform/{errors,httpx,validate,crud,pagination,query,batch,etag,idempotency}` và các hàm thuần của `go/platform/db`), và cấm `reflect`, `unsafe`, `go/platform/config`, `go/webkit`, `net/http/httputil`, `net/http/httptest`, `net.File*`, `os.NewFile`, `runtime/debug`, `debug/*`, `encoding/gob`, câu lệnh `go` trần;
- migration của plugin chạy khi đăng nhập bằng role plugin;
- khoá HMAC của audit chỉ được dùng bên trong dịch vụ audit của core; mục audit của plugin do core nối vào chuỗi.

## Các mức cách ly

Có ba mức (hợp đồng §R, DECISIONS 2026-12-12 "Ba mức cách ly plugin"). Trang này mô tả `isolated`, mức mặc định. Plugin `trusted` nhận `Deps` của **core** (role core, trên pool riêng có trần `db_pool`; migration chạy bằng role migrate như module core; không có role `webkit_plugin_<id>`) và giữ mọi thứ còn lại: cổng chặn, breaker, giới hạn, recover, hạn chót của Init, các nghĩa vụ, Deps đã niêm phong, allowlist egress và secret. Mức trusted bị từ chối trừ khi có `approval_mode: git` và một quy tắc CODEOWNERS bao phủ `plugins/<id>/` (`webkit-plugin check`), và nó không bao giờ là `remote` được. Plugin đã biên dịch mà ghi `isolation: remote` sẽ `failed` (`incompatible`, vi phạm `isolation`): bản build này chưa có runtime ngoài tiến trình.

**Ai quyết định một plugin là trusted.** `isolation: trusted` trong `plugin.yaml` đã biên dịch chỉ là một yêu cầu. Ứng dụng chỉ chạy plugin ở mức trusted (migration bằng role migrate, pool bằng role core) khi đúng manifest đó đã được duyệt: hash duyệt của nó, có bao gồm `isolation`, bằng mục của nó trong `plugins.capabilities.json` đã commit và nhúng vào `cmd/server/plugins_gen.go`, hoặc bằng hash đã duyệt mà một lần triển khai trước như vậy ghi vào `core.plugins`. Nếu không, kể cả khi không đọc được bản ghi, plugin chạy **cô lập**: role riêng, chốt chặn migration của plugin, `pending_approval`, và một cảnh báo trong log. Migration cần tới core khi đó làm hỏng job migrate mà không đụng tới `core`.

Phê duyệt chính là lượt review một pull request, nên nó chỉ có giá trị bằng những gì cài đặt repository bắt buộc. `webkit-plugin check` và CODEOWNERS tự chúng không chặn gì. **Branch protection của nhánh mặc định phải:**
1. yêu cầu job CI `plugins` ("Plugins (webkit-plugin check)"), job này từ chối `plugins_gen.go` cũ và plugin trusted có file nằm ngoài CODEOWNERS;
2. yêu cầu pull request với "Require review from Code Owners" (và huỷ phê duyệt cũ khi có commit mới), không có ngoại lệ được bỏ qua.

CODEOWNERS phải bao phủ `cmd/server/plugins_gen.go` (repository này bao phủ cả `cmd/server/`), `plugins.capabilities.json`, `plugins/*/plugin.yaml` và toàn bộ cây `plugins/<id>/` của mọi plugin trusted. File workflow định nghĩa job (`.github/workflows/`) cũng nên có chủ; repository này đã đặt chủ cho nó.

**Plugin trusted có kết nối riêng.** `Deps.DB`/`Deps.Tx` của nó là một pool riêng trên role core với `max_conns` = `db_pool` của tier (sau khi áp `plugins.max_db_pool`), nên nó chỉ tự chờ mình và không lấy mất kết nối của pool core. Pool này được tính vào ngân sách kết nối và vào `CONNECTION LIMIT` của role ứng dụng. JOIN, khoá ngoại và giao dịch chung với `core.*` vẫn chạy như cũ. Nó vẫn dùng chung CPU, I/O và khoá dòng của server.

**Các giới hạn đã chấp nhận của mô hình trong tiến trình:**
- **Egress qua thư viện bên thứ ba chỉ là cảnh báo.** Allowlist, chặn SSRF và chặn metadata nằm trong `Deps.HTTP`. Thư viện tự mở kết nối (OTLP exporter, Prometheus pusher, SDK có client riêng) đi vòng qua chúng, kể cả tới `169.254.169.254`. pluginlint cảnh báo module chưa có trong `dependencies:` và không nói gì khi đã khai báo. Điều này được chấp nhận vì plugin ở các mức này là code tin cậy đã review: kiểm soát ở đây là lượt review CODEOWNERS cho `go.mod`/`go.sum` và diff dependency của `check`. Hãy chặn thêm metadata và các dải nội bộ cho cả pod (NetworkPolicy hoặc egress proxy, IMDSv2 với hop limit 1). Code mà bạn không yên tâm về việc này thì phải chạy ngoài tiến trình.
- **pluginlint và ESLint không phải ranh giới.** Chúng từ chối các đường lách tìm thấy khi review (fixture `t4poc`, `t4.test.mjs`), nhưng phân tích tĩnh không theo được mọi giá trị: code bên trong module bên thứ ba, hay dữ liệu đi qua interface và generic mà analyzer không mô hình hoá, đều không thấy được. Các kiểm soát đứng vững lúc chạy là role database, các hàm `core_api`, `Deps.HTTP` với lưu lượng đi qua nó, cổng chặn và CSP.
- **Frontend của plugin dùng chung trang.** Route, slot và kết quả tìm kiếm của plugin có `QueryClient` riêng, và `useAuth().api` không có `setHooks`, `setCsrfToken`, `getCsrfToken` và `clearEtagCache`. Điều đó chặn sơ suất và đường đi thẳng tới cache của core. Nhưng đây vẫn là cùng một môi trường JavaScript, nên code thù địch vẫn tới được DOM, phần bên trong của React và API với tư cách người dùng; không thể giữ bí mật CSRF token với nó. `useAuth()` vẫn trả về người dùng hiện tại, phiên và các hành động như `logout`. Chỉ một origin riêng (iframe, mức `remote`) mới cách ly được.
- **Khoá ngoại cho biết một UUID có tồn tại hay không.** Với `core_references`, chèn một id lạ sẽ hỏng với `23503` còn id có thật thì được, nên plugin biết được có người dùng hay nhóm nào mang id đó không. Chấp nhận ở cả hai mức: id là UUID ngẫu nhiên (không liệt kê được), không lộ thêm gì về dòng đó, và plugin có `core_read` vốn đọc được nhiều hơn. Đừng trả sự khác biệt này cho bên gọi: hãy trả lời id lạ như mọi dữ liệu nhập không hợp lệ khác.
- **Khoá ngoại của plugin trusted không được kiểm.** Các quy tắc bên dưới (plugin không bao giờ chặn việc xoá của core) chỉ áp cho `isolated`; với plugin trusted, chúng thuộc phần review, như với module core.

Những gì mức `isolated` có thêm về sau, mà không mở lại điểm nào đã sửa trong đợt rà soát bảo mật (không có đặc quyền bảng trên `core.*` ngoài các grant cột bên dưới, migration vẫn đăng nhập bằng role plugin, cùng chốt chặn SQL, Deps đã niêm phong, thu hẹp theo phê duyệt ở cả Go và database):

- **`plugin_read`.** Schema `<id>_api` (do role migrate tạo và sở hữu; role plugin chỉ có `CREATE` ở đó trong lúc migration của nó chạy) chứa các view plugin xuất ra (`capabilities.exports`). View thuộc role của bên xuất nên đọc bảng bằng quyền của bên đó; không gì trong chính `<id>` được cấp ra ngoài. Bên đọc có `plugin_read: [<target>.<object>]` (và `<target>` trong `requires`) được job migrate ghi vào `core.plugin_read_grants`; `core.plugin_read_apply()` (SECURITY DEFINER, thuộc role migrate, EXECUTE cho `webkit_app`) cấp `USAGE` trên `<target>_api` và `SELECT` trên đối tượng chỉ khi cả hai plugin đang bật và `active` (không bị ngắt, failed, chờ duyệt hay missing) và cặp đó đã được duyệt (`approved_capabilities.plugin_read` của bên đọc, `approved_capabilities.exports` của bên đích), và thu hồi trong mọi trường hợp khác. Core chạy hàm này sau `:enable`, `:disable`, `:approveCapabilities` (cùng giao dịch), khi breaker ngắt một plugin và lúc khởi động; job migrate chạy sau khi cấp phát. Test: các test `r1` trong `go/internal/platform/pluginiso`.
- **Khoá ngoại tới core.** `core_references: [users, groups]` cấp `REFERENCES (id)` trên `core.users` / `core.groups` (đặc quyền cột, không gì khác). Chốt chặn migration chỉ cho đúng `REFERENCES core.users(id)` / `core.groups(id)` theo sau là `ON DELETE CASCADE` hoặc `ON DELETE SET NULL`. `USAGE` trên schema `core` chỉ được cấp trong lúc migration của plugin chạy (DDL phải phân giải được tên); lúc chạy, phép kiểm FK dùng quyền của chủ bảng được tham chiếu. `verifyIsolation` chấp nhận đúng các grant cột này. Phần còn lại: chèn dòng có FK lấy `FOR KEY SHARE` trên dòng user/group, nên giao dịch của plugin có thể làm chậm việc core xoá dòng đó; trần chặn của watchdog (`plugins.max_lock_timeout`) lo việc này. Nếu một migration của core xoá rồi tạo lại `core.users` / `core.groups` (`DROP ... CASCADE`), các FK của plugin sẽ mất theo: migration của core không bao giờ làm vậy (chỉ thêm), và plugin cần FK sẽ tạo lại nó trong một migration mới nếu có ngày bị mất.
- **Plugin không bao giờ chặn việc xoá của core.** Admin hoặc SCIM xoá một nhóm không được phép hỏng vì bảng của plugin. Trước khi chạy bất cứ thứ gì, chốt chặn migration từ chối `SET NULL` trên cột có `NOT NULL`, `PRIMARY KEY` hoặc `CHECK`, và mọi khoá ngoại của plugin trỏ vào bảng bị một cascade như vậy xoá dòng mà bản thân nó không phải `CASCADE` (hoặc `SET NULL` trên cột cho phép null). Sau đó job migrate kiểm catalog thật (`pg_constraint`, `pluginiso.verifyCoreDeletes`) theo từng cascade, kể cả domain, cột sinh, khoá partition, index mà NULL có thể vi phạm, trigger và rule; phát hiện nào cũng làm hỏng job kèm câu `ALTER TABLE … DROP CONSTRAINT` để sửa. Phép kiểm thứ hai này chạy sau khi migration của plugin đã commit: nếu chỉ nó bắt được lỗi thì constraint vẫn tồn tại cho tới khi chạy câu lệnh đó. Cả hai chạy lúc migrate; role plugin sở hữu bảng của mình, nên code sửa bảng lúc chạy nằm ngoài phép kiểm này cho tới lần migrate sau.
- **Dữ liệu plugin không lọt vào log của core.** PostgreSQL đặt dòng lỗi vào `DETAIL` của lỗi constraint. Core chỉ ghi log và trả về message cùng SQLSTATE. Log của server PostgreSQL thì mặc định có `DETAIL`: đặt `log_error_verbosity = terse` nếu dữ liệu plugin không được phép xuất hiện ở đó.
- **Thêm view `core_api`** (mỗi view là một mục `core_read` riêng, chỉ cấp khi đã khai báo, lọc theo tập đã duyệt): `users_directory(id, name, status, created_at)` (không e-mail, điện thoại hay tên đăng nhập; dùng cho ô chọn và "người tạo") và `group_member_counts(group_id, n)` (tư cách thành viên chưa hết hạn, không có danh tính thành viên). Các view thống kê không chứa PII là `stats_users_by_status`, `stats_logins_daily`, `stats_audit_daily`, `stats_jobs`, `stats_plugins`. `users_contact` vẫn là view duy nhất có e-mail. Plugin chưa khai báo một view sẽ nhận `42501`.
- **`core_api` đi theo phê duyệt, và phần lớn theo cả trạng thái plugin.** Mục không có trong `core.plugins.approved_capabilities` nghĩa là không duyệt gì (`{}` giữ lại tất cả), và thiếu dòng `core.plugins` cũng vậy (migration `202612281000`; xem "Thứ tự khởi động" bên dưới). Các view thống kê, `group_member_counts`, `notify_send` và mọi view thêm sau này cần plugin đang bật và `active`. Các view về người và nhóm (`users_public`, `users_contact`, `users_directory`, `groups_public`, `group_members_public`), `audit_append`, `publish_event` và `enqueue_job` vẫn mở cho plugin đã tắt, bị ngắt, failed hoặc chờ duyệt, trong phạm vi đã duyệt, vì các job xuất dữ liệu cá nhân, ẩn danh và lưu giữ của nó vẫn chạy.
- **Đặc quyền `core_api` theo từng capability (migration `202612261000_core_api_grants.sql`).** Trong `core_api`, role plugin có đúng những gì phần cấp phát (`core.plugin_grants`, lấy từ manifest) và phê duyệt cho nó; không gì được cấp cho mọi role plugin hay cho PUBLIC:

  | Đối tượng | Có đặc quyền khi | Cổng chặn bên trong (không đổi) |
  |---|---|---|
  | view `<v>` | `SELECT` khi `<v>` có trong `core_read` của manifest | `core.plugin_may_read('<v>')`: chỉ ra dòng khi đã duyệt, theo trạng thái (ở trên) |
  | `publish_event` | `EXECUTE` khi `events_publish` đã duyệt không rỗng | tên và allowlist |
  | `enqueue_job` | `EXECUTE` khi `jobs` đã duyệt không rỗng | tên và allowlist |
  | `audit_append` | `EXECUTE` khi `audit_actions` đã duyệt không rỗng | tên, allowlist, MAC |
  | `notify_send` | `EXECUTE` khi `notify: true` đã khai báo và duyệt | đang bật + `active`, tiền tố loại, liên kết, tần suất |
  | thứ khác trong `core_api` (hàm thêm sau này, một bảng) | không bao giờ, cho tới khi catalog và `core.core_api_function_grants` ánh xạ nó | |

  Trạng thái plugin (đã tắt, bị ngắt...) không làm đổi đặc quyền; nó vẫn được áp theo từng dòng, nên nghĩa vụ dữ liệu của plugin đã tắt vẫn chạy. Phê duyệt một *view* cố ý là cổng theo dòng chứ không phải đặc quyền: plugin đang chờ duyệt view mới (`pending_approval`, hoặc plugin trusted chưa được duyệt) đọc ra không dòng nào thay vì hỏng `Init` hay hỏng một nghĩa vụ dữ liệu vì `42501`; view bị bỏ khỏi manifest mất `SELECT` ở job migrate kế tiếp. Với hàm, cả hai trường hợp đều trả `42501`, nên phê duyệt của nó là đặc quyền. `core.plugin_core_api_apply()` (SECURITY DEFINER, thuộc role migrate, EXECUTE cho `webkit_app`) đối chiếu các đặc quyền: nó thu hồi những gì quy tắc không cho (kể cả từ PUBLIC và từ role `webkit_plugin_*` không còn dòng `core.plugin_grants`) và cấp lại những gì phê duyệt cho, không bao giờ vượt `core.plugin_grants`. Hàm này idempotent (chỉ chạy câu lệnh khi có khác biệt). Job migrate chạy nó sau khi cấp phát từng plugin (ở cả hai chế độ cấp phát) và cho mọi role ở cuối; core chạy nó cùng `core.plugin_read_apply()` lúc khởi động (`plugins.Manager.Prepare` trước `Init` plugin đầu tiên, và `plugins.Sync` sau cái cuối), sau `:enable`, `:disable`, `:approveCapabilities` và khi breaker ngắt. Vì vậy phê duyệt bị thu hẹp sẽ bỏ `EXECUTE` ngay và không đọc ra dòng nào của view ở câu lệnh kế tiếp; manifest bị thu hẹp sẽ bỏ `SELECT` ở job migrate; duyệt trên giao diện admin cấp `EXECUTE` cho các capability đã duyệt mà không cần job migrate mới. Tác động lên kết nối plugin đang mở: câu lệnh kế tiếp ngoài giao dịch bị từ chối (`42501`) ngay khi đặc quyền mất, kể cả prepared statement; bên trong một giao dịch `READ COMMITTED` đang mở, PostgreSQL có thể vẫn cho qua phép kiểm đặc quyền cho tới khi giao dịch lấy khoá mới (quan sát trên PostgreSQL 16: câu lệnh chạy và không đọc ra dòng nào), và `42501` đến ở giao dịch sau.
- **Role plugin không có `core.plugin_grants` thì không đọc được gì.** Trước đây `core.plugin_may_read` coi "không có dòng `core.plugin_grants`" là role core và trả `true`. Nay role `webkit_plugin_*` không có dòng của mình (plugin gỡ dở, xem [runbook](../runbook.md)) không đọc ra dòng nào, và `core.plugin_core_api_apply()` thu hồi đặc quyền của nó; các role core (`webkit_app`, role migrate, plugin trusted trên role core) không đổi. Test: `lifecycle_matrix_test.go`.
- **Thứ tự khởi động.** Không code plugin nào chạy dựa trên phê duyệt mà database không ghi nhận. Trước `Init` của plugin đầu tiên (sau `Init` của các thành phần core để audit cho phê duyệt theo triển khai đã sẵn sàng, và trước khi có pool plugin nào), `plugins.Manager.Prepare` chạy trong một giao dịch dưới dòng `plugins.sync` của `core.locks` (các replica khởi động cùng lúc sẽ lần lượt thực hiện): nó thêm dòng `core.plugins` cho plugin mới kèm phê duyệt của lần triển khai (chỉ mục khớp đã commit mới duyệt lần cài đầu, hoặc `plugins.approval.dev_auto_approve` với plugin cô lập ngoài production; nếu không là `pending_approval`, chưa duyệt gì), áp snapshot khớp đã commit (`approval_mode: git`) cho plugin nâng cấp kèm audit `plugin.capabilities_approved`, đưa plugin có hash duyệt khác vào `pending_approval` (capability có hiệu lực: phần giao của manifest và lần duyệt cuối), đối chiếu đặc quyền `plugin_read` và `core_api` rồi nạp lại cache. Hỏng ở bước nào thì dừng khởi động. `plugins.Sync` (hoàn tất) chạy sau mọi `Init` và ghi nhận lỗi `Init`, phiên bản và `missing`. Thiếu dòng `core.plugins` nay nghĩa là không duyệt gì, ở SQL (`core.plugin_caller`, `core.plugin_may_read`, `core.plugin_core_api_allowed`) lẫn ở Go (`Manager.Capabilities` khi có database). Test: các test khởi động trong `go/webkit/plugin_bootstrap_test.go` (cài đầu, khởi động lại, nâng cấp có và không có snapshot, quay lui, khởi động đồng thời, trusted chưa duyệt, cài được duyệt qua git).
- **Dependency.** `dependencies:` không còn bắt buộc: module bên thứ ba chưa khai báo là cảnh báo của analyzer; `go.mod`/`go.sum` vẫn do CODEOWNERS review và `check` vẫn liệt kê module mới (diff dependency, govulncheck).

## Postgres được quản lý sẵn (`plugins.provisioning`)

`managed` (mặc định): role migrate tạo và cập nhật role plugin (cần `CREATEROLE`, xem "Role database"). `external`: job migrate không bao giờ chạy `CREATE/ALTER ROLE` hay cấp quyền trên `core`; nó chạy migration của plugin (bằng role plugin), tạo schema, bàn giao đối tượng, ghi `core.plugin_grants`, và kiểm role (`CONNECTION LIMIT ≥ pool × plugins.max_pods + 2`, `search_path`, ba giới hạn timeout, `CONNECT`, quyền dùng `core_api`, `REFERENCES`); thiếu gì thì job hỏng kèm câu lệnh để sửa. Đặc quyền trên các đối tượng `core_api` theo cùng quy tắc ở cả hai chế độ: job migrate chạy `core.plugin_core_api_apply('<id>')` (nó sở hữu `core_api` nên không cần `CREATEROLE`; core chạy cùng hàm này lúc khởi động và sau khi duyệt ở mọi chế độ), rồi kiểm rằng role có đúng các view đã khai báo và các hàm của capability đã duyệt, và PUBLIC không có gì trong `core_api`. Đặc quyền mà hàm không thu hồi được (do role khác cấp) làm job hỏng kèm câu `REVOKE` cần chạy. Script cho DBA cấp các view và hàm của manifest (`GRANT EXECUTE` chỉ cho capability mà manifest khai báo) và thu hồi mọi thứ khác trong `core_api` khỏi role đó và khỏi PUBLIC.
Script cho DBA: `server migrate --plugin-sql plugins.sql` (hoặc `webkit-plugin sync --dba-sql plugins.sql`), rồi `psql -v webkit_plugin_<id>_password='…' -f plugins.sql` (mật khẩu là biến của psql, không bao giờ nằm trong file). Script idempotent; chạy lại sau khi đổi manifest (`core_read`, tier, giới hạn mới).

| | Amazon RDS / Aurora PostgreSQL | Google Cloud SQL | Azure Database for PostgreSQL Flexible Server |
|---|---|---|---|
| Superuser | không có; `rds_superuser` là nhóm quản trị | không có; `cloudsqlsuperuser` | không có; `azure_pg_admin` |
| Role chạy script DBA | master user (thuộc `rds_superuser`, có `CREATEROLE`) | user `postgres` mặc định (`cloudsqlsuperuser`, `CREATEROLE`) | admin của server (thuộc `azure_pg_admin`, `CREATEROLE`) |
| Dùng được chế độ `managed`? | được: cấp cho role migrate `CREATEROLE` (`ALTER ROLE webkit_migrate CREATEROLE`) và quyền sở hữu DB; quy tắc ADMIN OPTION của PG16 áp dụng | được, tương tự | được, tương tự |
| Thu hồi hàm advisory lock / `lo_*` khỏi PUBLIC | `rds_superuser` làm được trên PG16 (hàm trong `pg_catalog` thuộc `rdsadmin`: nếu bị từ chối thì bỏ qua, watchdog lo phần advisory lock) | thường bị từ chối (thuộc `cloudsqladmin`): bỏ các dòng đó, dùng watchdog | thường bị từ chối: bỏ các dòng đó, dùng watchdog |
| `REVOKE TEMPORARY ON DATABASE … FROM PUBLIC` | chủ database | chủ database | chủ database |
| Tư cách thành viên `GRANT webkit_plugin_<id> TO <migrate> WITH INHERIT TRUE, SET TRUE` | cần (bàn giao đối tượng, grant `plugin_read`) | cần | cần |
| Ghi chú | `rds_superuser` không cấp được `SUPERUSER`/`REPLICATION`/`BYPASSRLS`, những thứ role plugin không bao giờ cần; `rds.force_ssl` không ảnh hưởng DSN của plugin (`sslmode` lấy từ `db.url`) | không hỗ trợ IAM database user cho role plugin (đăng nhập bằng mật khẩu, SCRAM) | không hỗ trợ role Entra ID cho role plugin (đăng nhập bằng mật khẩu); `azure.extensions` không liên quan (plugin không tạo extension) |

Ở chế độ `external`, role migrate cần: quyền sở hữu database (hoặc `CREATE` trên nó, để tạo schema), quyền sở hữu `core` / `core_api` (chính nó đã chạy migration của core) và tư cách thành viên trong từng role plugin. Nó không bao giờ cần `CREATEROLE`.

## Plugin nhận gì trong `module.Deps`

| Field | Bản cài đặt cho plugin |
|---|---|
| `DB`, `Tx` | Pool pgx riêng, đăng nhập bằng `webkit_plugin_<id>`. `search_path = <id>, core_api`. Kích thước là `min(limits.db_pool, plugins.max_db_pool)`. Sau khi một `Tx` commit, core nối vào chuỗi các mục audit mà giao dịch đã xếp hàng. |
| `Audit` | Closure trên dịch vụ audit của core: che dữ liệu và tính MAC của mục trong Go, rồi `core_api.audit_append` xếp mục vào hàng đợi trong giao dịch của plugin; core nối nó vào chuỗi (xem "Audit"). |
| `Events` | `core_api.publish_event` |
| `Jobs` | `core_api.enqueue_job` |
| `Notify` | `core_api.notify_send`. Cần `capabilities.notify`. |
| `Users` | Đọc `core_api.users_public` (id, tên, trạng thái; không có e-mail). Cần `core_read: [users_public]`; nếu không trả `PermissionError`. Với `core_read: [users_contact]`, nó đọc `core_api.users_contact`, view này thêm e-mail cho `UserRef`. |
| `HTTP` | Client có allowlist egress (`capabilities.egress`) |
| `Secrets` | Các biến `WEBKIT_PLUGIN_<ID>_*` liệt kê trong `capabilities.secrets` |

Mỗi field là một adapter dựng bằng closure (`plugins.Manager.Seal`). `Settings` chỉ đọc key của chính plugin (các `SettingDef` của nó và `capabilities.settings`), `Services` chỉ phân giải `requires_services`, `Config` là phần cấu hình của plugin và không có `Root()`, `Go` chỉ khởi chạy khi plugin đang hoạt động và context của nó bị huỷ khi plugin bị chặn. Mọi phép kiểm capability dùng tập **đã duyệt** (manifest thu hẹp theo `core.plugins.approved_capabilities`): capability do bản cập nhật thêm vào không dùng được cho tới khi super admin duyệt, ở Go lẫn ở database (`core.plugin_caller`, `core.plugin_may_read`).

Code plugin không phải đổi. `module.Write`, `Deps.Record`, `Deps.Audit.InTx` và các lời gọi khác giữ nguyên chữ ký, và dữ liệu của plugin, mục audit, event và job commit hoặc rollback trong **một** giao dịch trên pool plugin.

## Role database

Role migrate cần `CREATEROLE` và quyền sở hữu database; không cần superuser (đã thử trên PostgreSQL 16). Chi tiết khi role migrate không phải superuser:
- nó không bao giờ nhắc lại `SUPERUSER`/`REPLICATION`/`BYPASSRLS`/`CREATEDB` trên role đã tồn tại (PostgreSQL từ chối cả khi chỉ để bỏ chúng); phép kiểm cách ly sau đó vẫn làm hỏng job nếu role có bất kỳ thuộc tính nào trong số này;
- `ALTER … OWNER TO` đòi chủ mới có `CREATE` trên schema: bước cấp phát cấp quyền này trong giao dịch của nó và thu hồi trước khi commit, nên role plugin không bao giờ giữ nó;
- trên PostgreSQL 16+, role plugin do role khác tạo (một DBA, một role migrate trước đây) cần `GRANT webkit_plugin_<id> TO <migrate> WITH ADMIN OPTION` một lần; nếu thiếu, job hỏng kèm chính câu lệnh đó.

**Migration của plugin chạy bằng role plugin.** `App.Migrate` gọi `pluginiso.MigrateAsPlugin` cho từng plugin: role migrate tạo role đăng nhập và schema `<id>`, tạo bảng phiên bản goose và cấp cho role plugin `CREATE` trên schema của nó cùng DML trên bảng phiên bản; sau đó migration chạy trên kết nối **đăng nhập bằng `webkit_plugin_<id>`** (session_user là role plugin, nên `RESET ROLE`, `SET ROLE` và `SET SESSION AUTHORIZATION` không tới được gì khác), được ghi trong `core.plugin_migrating` để watchdog bỏ qua một lệnh `CREATE INDEX` chạy lâu; cuối cùng các grant bị thu hồi. Về mặt tĩnh, `migrations.CheckPluginSchema` và `webkit-plugin check` từ chối `DO`, `EXECUTE`, đoạn dollar-quoted, `SECURITY DEFINER`, `GRANT`/`REVOKE`, `ALTER DEFAULT PRIVILEGES`, `SET`/`RESET ROLE`, `SESSION AUTHORIZATION`, `RESET ALL`, `LISTEN`/`NOTIFY`, advisory lock và large object. Quyết định về hàm: `CREATE FUNCTION` thường bằng `LANGUAGE sql`/`plpgsql` với thân `'...'` được phép; nó là `SECURITY INVOKER` và thuộc role plugin, nên không làm được gì ngoài khả năng của role plugin (DECISIONS 2026-12-22).

Job migrate sau đó cấp phát role (`pluginiso.Provision`, do `App.Migrate` gọi sau migration của plugin):
- `LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOINHERIT NOREPLICATION NOBYPASSRLS CONNECTION LIMIT …`;
- mật khẩu được gửi dưới dạng SCRAM verifier, nên bản rõ không bao giờ tới log của server;
- role **không** là thành viên của role nào. `SET ROLE` không có gì để chuyển sang, còn `RESET ROLE` và `RESET SESSION AUTHORIZATION` quay về chính role đó. Bước cấp phát gỡ mọi tư cách thành viên do ai đó thêm vào.

Đặc quyền:
- `CONNECT` trên database, `USAGE` trên schema `<id>` (không có `CREATE`), và `USAGE` trên `core_api`;
- `SELECT` chỉ trên các view `core_api` đã khai báo (chỉ ra dòng khi đã duyệt);
- `EXECUTE` trên một hàm `core_api` chỉ khi capability mà nó kiểm đã khai báo, đã duyệt và không rỗng (`events_publish`, `jobs`, `audit_actions`, `notify`; xem "Đặc quyền `core_api` theo từng capability" ở trên). Bản thân hàm vẫn kiểm capability của nơi gọi.

Mọi đối tượng trong schema `<id>` trừ `goose_db_version` được bàn giao cho role plugin: bảng, view, sequence, hàm và kiểu.

**Vì sao bàn giao đối tượng mà không bàn giao schema (điểm khác với hợp đồng, xem DECISIONS).** Các bản build trước chạy migration của plugin bằng role migrate; những bản cài migrate từ hồi đó vẫn còn đối tượng cần được bàn giao. View hoặc hàm `SECURITY DEFINER` mà migration plugin tạo trên `core.users` nếu không sẽ chạy bằng đặc quyền của role migrate (test: `p2iso.leak`). Khi đã thuộc role plugin, nó chạy bằng đặc quyền của plugin và bị từ chối. Role plugin **không** sở hữu chính schema, nên một pod vẫn không tạo được đối tượng hay xoá bảng phiên bản goose.

Các hệ quả khác:
- `REVOKE ALL … FROM PUBLIC` trên schema của plugin và các đối tượng trong đó, nên plugin khác không đọc được.
- Sau mỗi lần cấp phát, role được kiểm lại: không có thuộc tính đặc quyền, không là thành viên role nào, không có USAGE trên `core`, không có đặc quyền trên quan hệ nào của `core`, có đúng các đặc quyền `core_api` của manifest đã duyệt và PUBLIC không có gì ở đó. Sai điểm nào thì job migrate hỏng.
- Pool kiểm lại những điều tương tự khi mở. DSN trỏ sang role khác làm plugin hỏng (`deps_failed`); core vẫn chạy.

## `core_api`

Danh sách dưới đây được sinh từ `contracts/core-api/catalog.yaml`, nguồn duy nhất của hợp đồng `core_api` (view, hàm, cột, chữ ký, điều kiện truy cập, mức rủi ro, vòng đời). `go test ./contracts/core-api` hỏng khi bảng này, `tools/webkit-plugin/plugin.schema.json` hoặc `contracts/core-api/compatibility.yaml` bị cũ, và contract test với DB hỏng khi schema đã migrate khác catalog. Mục `core_read` không phải view trong catalog bị `webkit-plugin check` và `module.PluginManifest.Validate` từ chối.

<!-- core-api-catalog:begin (generated from contracts/core-api/catalog.yaml by `make core-api-gen`; do not edit) -->

11 view và 15 hàm (nguồn: `contracts/core-api/catalog.yaml`; mức rủi ro từ L1 (thấp nhất) tới L3).

**View** (tất cả là `security_barrier`, đã thu hồi khỏi PUBLIC, `SELECT` chỉ được cấp khi có trong `core_read`, dòng
được chặn bởi `core.plugin_may_read('<view>')`):

| View | Cột | Rủi ro | Dữ liệu cá nhân | Khi plugin bị tắt, bị ngắt hoặc chờ duyệt | Trạng thái |
|---|---|---|---|---|---|
| `users_public` | id uuid, name text, status text | L1 | tên | có dòng (nghĩa vụ dữ liệu) | stable |
| `users_contact` | id uuid, name text, email citext, status text | L3 | tên, e-mail | có dòng (nghĩa vụ dữ liệu) | stable |
| `groups_public` | id uuid, name text, source text | L1 | không | có dòng (nghĩa vụ dữ liệu) | stable |
| `group_members_public` | group_id uuid, user_id uuid | L2 | tư cách thành viên | có dòng (nghĩa vụ dữ liệu) | stable |
| `users_directory` | id uuid, name text, status text, created_at timestamptz | L1 | tên | có dòng (nghĩa vụ dữ liệu) | stable |
| `group_member_counts` | group_id uuid, n bigint | L2 | không | không có dòng (cần đang bật + active) | stable |
| `stats_users_by_status` | status text, n bigint | L2 | không | không có dòng (cần đang bật + active) | stable |
| `stats_logins_daily` | day date, result text, n bigint | L2 | không | không có dòng (cần đang bật + active) | stable |
| `stats_audit_daily` | day date, module text, action text, result text, n bigint | L2 | không | không có dòng (cần đang bật + active) | stable |
| `stats_jobs` | state text, kind text, n bigint | L2 | không | không có dòng (cần đang bật + active) | stable |
| `stats_plugins` | state text, n bigint | L2 | không | không có dòng (cần đang bật + active) | stable |

**Hàm** (`SECURITY DEFINER`, `search_path = pg_catalog, pg_temp`, đã thu hồi khỏi PUBLIC; `EXECUTE` chỉ được cấp
khi manifest đã duyệt cho capability ở cột *Kiểm tra* một giá trị không rỗng, và hàm tự kiểm lại lần nữa):

| Hàm | Trả về | Kiểm tra | Rủi ro | Khi plugin bị tắt, bị ngắt hoặc chờ duyệt | Trạng thái |
|---|---|---|---|---|---|
| `core_api.publish_event(uuid, text, jsonb)` | uuid | `capabilities.events_publish` | L1 | được phép (trong phạm vi đã duyệt) | stable |
| `core_api.enqueue_job(uuid, text, jsonb, timestamptz, text, uuid)` | uuid | `capabilities.jobs` | L1 | được phép (trong phạm vi đã duyệt) | stable |
| `core_api.audit_append(uuid, timestamptz, text, uuid, bytea, text, text, uuid, text, text, uuid, text, jsonb, text, uuid, text, bytea, text, text, text, text, boolean, bytea)` | void | `capabilities.audit_actions` | L1 | được phép (trong phạm vi đã duyệt) | stable |
| `core_api.notify_send(uuid, text, jsonb, jsonb, text, jsonb)` | uuid | `capabilities.notify` | L2 | bị từ chối (cần đang bật + active) | stable |
| `core_api.users_search(text, text, uuid, integer)` | TABLE(id uuid, name text, status text, created_at timestamptz) | `capabilities.core_read` có `users_directory` (`core.plugin_may_read`) | L1 | được phép (nghĩa vụ dữ liệu của view) | experimental |
| `core_api.users_page(text, uuid, integer)` | TABLE(id uuid, name text, status text, created_at timestamptz) | `capabilities.core_read` có `users_directory` (`core.plugin_may_read`) | L1 | được phép (nghĩa vụ dữ liệu của view) | experimental |
| `core_api.groups_search(text, text, uuid, integer)` | TABLE(id uuid, name text, source text) | `capabilities.core_read` có `groups_public` (`core.plugin_may_read`) | L1 | được phép (nghĩa vụ dữ liệu của view) | experimental |
| `core_api.groups_page(text, uuid, integer)` | TABLE(id uuid, name text, source text) | `capabilities.core_read` có `groups_public` (`core.plugin_may_read`) | L1 | được phép (nghĩa vụ dữ liệu của view) | experimental |
| `core_api.group_members_page(uuid, uuid, integer)` | TABLE(group_id uuid, user_id uuid) | `capabilities.core_read` có `group_members_public` (`core.plugin_may_read`) | L2 | được phép (nghĩa vụ dữ liệu của view) | experimental |
| `core_api.user_groups_page(uuid, uuid, integer)` | TABLE(group_id uuid, user_id uuid) | `capabilities.core_read` có `group_members_public` (`core.plugin_may_read`) | L2 | được phép (nghĩa vụ dữ liệu của view) | experimental |
| `core_api.group_has_member(uuid, uuid)` | boolean | `capabilities.core_read` có `group_members_public` (`core.plugin_may_read`) | L2 | được phép (nghĩa vụ dữ liệu của view) | experimental |
| `core_api.stats_audit_range(date, date)` | TABLE(day date, module text, action text, result text, n bigint) | `capabilities.core_read` có `stats_audit_daily` (`core.plugin_may_read`) | L2 | bị từ chối (cần đang bật + active) | experimental |
| `core_api.stats_logins_range(date, date)` | TABLE(day date, result text, n bigint) | `capabilities.core_read` có `stats_logins_daily` (`core.plugin_may_read`) | L2 | bị từ chối (cần đang bật + active) | experimental |
| `core_api.human_require(uuid)` | uuid | `capabilities.human_tx` | L3 | bị từ chối (cần đang bật + active) | experimental |
| `core_api.machine_require(uuid)` | uuid | `capabilities.machine_tx` | L3 | bị từ chối (cần đang bật + active) | experimental |

<!-- core-api-catalog:end -->

Hợp đồng thử nghiệm về phân quyền người dùng trong giao dịch và các giới hạn phạm vi của nó được mô tả ở [Human authorization inside plugin write transactions](../../architecture/human-transaction-authorization.md) (tiếng Anh).

Hãy thêm view mới; không bao giờ lặng lẽ mở rộng view đã có (cột mới, kiểu bị đổi hoặc xoá mà không qua deprecate sẽ hỏng phép kiểm tương thích với `contracts/core-api/compatibility.yaml`; hãy thêm `<view>_v2`).

### Đọc `core_api` từ truy vấn của plugin: quy tắc hiệu năng

Đo bằng `tools/core-api-bench` (bộ dữ liệu Standard: 50.000 người dùng, 500.000 bản ghi inventory, PostgreSQL 16, dưới role plugin thật). Các view là `security_barrier`, nên PostgreSQL không đẩy điều kiện JOIN hay lọc của plugin xuyên qua chúng, và kế hoạch rơi về quét tuần tự `core.users`:

- **Bổ sung dữ liệu cho một trang bằng hai bước, không bao giờ JOIN view `core_api`.** Lấy trang của bảng riêng trước (các id và id người dùng nó tham chiếu), rồi đọc người dùng bằng một truy vấn theo lô trên khoá chính: `SELECT id, name, status FROM core_api.users_public WHERE id = ANY($1)` (hoặc `Deps.Users.GetMany`). Cùng một trang 50 bản ghi inventory mất **3,6 ms** (p50) theo hai bước và **227 ms** khi `JOIN core_api.users_public` (quét tuần tự `core.users`, chậm hơn khoảng 60 lần, tệ hơn khi chạy đồng thời). Dùng cùng cách cho các view khác (chúng có cùng rào chắn; trường hợp này chỉ đo `users_public`).
- **Đừng lọc hay sắp xếp theo tên qua view** (`WHERE name ILIKE …`, `ORDER BY name`, phân trang keyset trên `users_directory`, lọc bản ghi của bạn theo tên chủ sở hữu): mỗi cách là một lượt quét tuần tự `core.users` (30-105 ms p50 với 50.000 người dùng so với 0,7-4 ms trên bảng gốc; lọc bản ghi inventory theo tên chủ sở hữu: 184 ms) vì index trigram và index sắp xếp không dùng được bên dưới rào chắn. Hãy tìm và phân trang người dùng, nhóm bằng các hàm directory của `core_api` (`users_search`, `users_page`, `groups_search`, `groups_page`, `group_members_page`, `user_groups_page`, `group_has_member`; chỉ đọc index, 2-7 ms p50 với 50.000 người dùng: [core-api/directory.md](core-api/directory.md)); đừng chép tên vào bảng của bạn để né việc này.
- Tra theo id và theo lô `id = ANY($1)` dùng `users_pkey` và rẻ (1,7 ms và 3,6 ms p50).
- `stats_audit_daily` và `stats_logins_daily` tổng hợp cả audit log ở mỗi lời gọi, bất kể bạn thêm bộ lọc `day` nào (0,46-0,65 giây p50 cho 30 ngày với 1 triệu sự kiện audit, quét mọi partition): đừng gọi chúng theo từng request.

### `users_contact`: e-mail là dữ liệu cá nhân

`users_public` cố ý không có e-mail. `users_contact` là view core_api duy nhất có, nên nó là một capability riêng và không bao giờ được ngầm kèm theo:

- **Khai báo rõ ràng.** Chỉ `core_read: [users_contact]` mới cấp `SELECT` trên view (bước cấp phát cấp đúng các view đã khai báo và thu hồi phần còn lại); `Deps.Users` chỉ trả e-mail khi đó. Plugin chỉ có `users_public` nhận `42501` trên view này.
- **Được review và duyệt.** Capability hiện trong `plugins.capabilities.json` (CODEOWNERS review), và ở Admin › System › Plugins dưới dạng giá trị `core_read` riêng có nhãn *dữ liệu cá nhân: e-mail người dùng*, trong danh sách capability và trong diff phê duyệt. Thêm nó vào plugin đã cài làm đổi hash capability, nên plugin ở `pending_approval` cho tới khi một **super admin** duyệt trong phiên đã nâng quyền; việc duyệt được audit (`plugin.capabilities_approved`, kèm hash trước và sau).
- **Audit.** Lượt đọc qua view không được audit theo từng dòng, giống như core đọc danh sách người dùng. Những gì được audit: lần duyệt ở trên, và mọi lần ghi của plugin về một người dùng qua `Deps.Audit` (với inventory là `resource.*` kèm `owner_user_id`). Field audit theo allowlist đã khai báo của action; allowlist của inventory không có e-mail, nên e-mail không bao giờ vào audit log qua plugin.
- **DSAR và ẩn danh.** View được đọc trực tiếp, nên e-mail nằm ở `core.users`: bản xuất DSAR của core đã có nó, và ẩn danh người dùng làm đổi ngay những gì view trả về. Plugin **chép** e-mail vào bảng riêng phải khai báo `personal_data: true`, trả bản chép đó từ provider `PersonalData` và xoá nó trong `Anonymize` (xem "Nghĩa vụ dữ liệu" bên dưới). Inventory chỉ lưu `owner_user_id` và tra e-mail theo từng request, nên không có gì thêm để xuất hay ẩn danh.
- **Lưu giữ.** Không có bản chép thì không có gì phải lưu giữ. Plugin cache e-mail phải ghi rõ và áp dụng thời hạn lưu giữ của mình.

**Hàm.** Tất cả là `SECURITY DEFINER`, dùng `SET search_path = pg_catalog, pg_temp`, và EXECUTE bị thu hồi khỏi PUBLIC. Chúng nhận diện nơi gọi bằng `session_user`, thứ `SET ROLE` không đổi được, và tra trong `core.plugin_grants`. Chỉ job migrate ghi bảng đó, từ các manifest đã biên dịch; role ứng dụng chỉ đọc được.

| Hàm | Kiểm tra |
|---|---|
| `audit_append(...)` | Xếp một mục vào `core.audit_plugin_pending` (không khoá đầu chuỗi). Xem phần audit bên dưới. `audit_chain_head()` đã bị xoá. |
| `publish_event(id, type, data)` | Kiểm tên (bên dưới). `source` được đặt là plugin. Event được giao tới các subscription mà bản build này đăng ký (`core.event_subscriptions`, đồng bộ từ registry job lúc khởi động), không bao giờ tới subscription do plugin nêu tên. |
| `enqueue_job(...)` | Kiểm tên (bên dưới). `module` bị ép là plugin. Bỏ trùng hoạt động như trong core. |
| `notify_send(user, type, title, body, link, data)` | `capabilities.notify`. Loại bắt đầu bằng `<id>.`. Người nhận là một **người dùng** có thật, đang hoạt động, chưa ẩn danh (không phải nhóm, không phải địa chỉ). Liên kết rỗng hoặc là đường dẫn tương đối cùng origin (`/…`, không phải `//`, không có dấu chéo ngược hay khoảng trắng). Kích thước có giới hạn. Giới hạn tần suất theo plugin mỗi phút (mặc định 120): SQLSTATE 54000. Hàm xếp job core `notify.plugin_send`, nên đường thông báo của core áp dụng tuỳ chọn người nhận, hộp thư, e-mail và liên kết theo base_url. Đếm trong `webkit_plugin_notifications_total{plugin,outcome}`. |

Kiểm tên: đoạn đầu của audit action, loại event hoặc tên job phải là id plugin hoặc một trong các `resources` đã khai báo. Tên dành riêng của core bị `module.IsReservedPluginName` từ chối. Tên đầy đủ còn phải khớp một mục trong manifest, chính xác hoặc dạng `<prefix>.*`. Lớp bọc Go (`plugins.SharedDeps`) kiểm điều tương tự trước và báo `Spec.Violate`, được tính vào circuit breaker.

### Audit: plugin xếp hàng, core nối chuỗi

Chuỗi dùng HMAC với `WEBKIT_KEYS_AUDIT_HMAC`. Khoá đó không bao giờ được nằm trong database, và chỉ được dùng bên trong dịch vụ audit của core. Trước đây, giao dịch của plugin khoá đầu chuỗi (`core_api.audit_chain_head`) cho tới khi kết thúc, nên plugin giữ giao dịch mở (sau `SET idle_in_transaction_session_timeout = 0`) chặn mọi lần ghi audit của core.

Hiện nay:
1. `audit.Service.InTxPlugin` (bên trong closure `Deps.Audit` của plugin) thực hiện đường đi của core trong Go: actor (người core đã xác thực, `actorctx`; không bao giờ là actor plugin đặt vào `ctx` bằng `module.WithActor`), che dữ liệu theo allowlist rồi theo denylist (`AuditEntry.Fields` chỉ thu hẹp được các field của action), digest PII, và một **MAC của mục** (HMAC-SHA256 trên mọi field với khoá dẫn xuất từ khoá audit).
2. `core_api.audit_append` kiểm lại những gì SQL thô có thể giả mạo (tên và allowlist, `module` bị ép, `scope_module` của chính nó, `occurred_at` trong ±5 phút, `changes` tối đa 1 MiB (1048576 byte tính theo văn bản `jsonb`, cố định; lớn hơn bị từ chối bằng `22023` trước mọi phép kiểm field khác), denylist trong SQL) và chèn mục vào `core.audit_plugin_pending` trong giao dịch của plugin. Không khoá đầu chuỗi và không NOTIFY: NOTIFY sẽ khiến mọi commit như vậy phải chờ một khoá toàn cụm.
3. Core nối các mục đang chờ trên **pool của chính mình** (`audit.Service.DrainPlugin`): sau mỗi giao dịch `Deps.Tx` của plugin đã commit và có xếp mục qua `Deps.Audit` (đọc được ngay thứ vừa ghi), khi có thông báo `webkit_audit_pending`, và mỗi giây. Nó kiểm MAC của mục, khoá đầu chuỗi, tính hash chuỗi, ghi nối, publish `core.audit.recorded` khi được yêu cầu, và xoá dòng trong hàng đợi.
4. Hàng đợi không bao giờ kẹt vì một dòng: mục có MAC không khớp khoá hiện tại hay khoá trước (`WEBKIT_KEYS_AUDIT_HMAC_PREVIOUS`, phân cách bằng dấu phẩy, dùng trong lúc xoay khoá), có id đã được ghi (phát lại, gửi hai lần), hoặc ghi nối bị hỏng thì được **chuyển sang `core.audit_plugin_quarantine`** kèm lý do (`mac`, `duplicate`, `append`), không bị xoá; đếm trong `webkit_audit_plugin_quarantined_total{plugin,reason}` (`webkit_audit_plugin_forged_total` và breaker của plugin với `mac`, `webkit_audit_plugin_duplicates_total` với mục trùng; alert `WebkitAuditPluginForged`, `WebkitAuditPluginQuarantined`). Lỗi tạm thời (khoá, kết nối) để dòng ở lại hàng đợi cho lượt sau.
5. Phát lại bị từ chối ngay lúc xếp hàng: mỗi id chỉ dùng một lần (`23505` khi nó đang chờ, đã nối hoặc đang bị cách ly).
6. Chống ngập: khi plugin có khoảng `plugins.audit_max_pending` mục đang chờ (mặc định 10000), các lần ghi có audit của nó bị từ chối (`54000`). Đây là trần mềm: phép đếm không lấy khoá, nên các giao dịch đồng thời của plugin đều có thể lọt qua và vượt trần bằng số mục đang xử lý. Core nối tối đa 500 mục mỗi giao dịch và 200 mục mỗi plugin mỗi lô, nên khoá đầu chuỗi chỉ được giữ trong một lô có giới hạn và một plugin không làm chậm được plugin khác; lượt xả tiếp tục với lô sau khi lô trước đầy hoặc khi có plugin dùng hết phần của mình.

Đảm bảo: một chuỗi tuyến tính duy nhất mà chỉ core khoá đầu; `VerifyChain` bao phủ cả dòng của plugin; plugin không ghi được actor khác, tiền tố khác, hay dòng mà core không ký. Mục commit hoặc rollback cùng dữ liệu của plugin; nó tới `core.audit_events` ngay sau commit (crash ở giữa để nó lại trong hàng đợi, được nối ở lượt xả sau).
Phần còn lại: `p_forward` của **chính** các dòng của plugin được đặt trong Go (bên trong MAC), nên SQL thô không đổi được mà không bị loại. `webkit_audit_plugin_pending` cho biết độ dài hàng đợi; bình thường nó gần 0.

## Watchdog DB và khoá của core

Postgres cho phép mọi phiên `SET statement_timeout = 0` (và các giới hạn khác đặt bằng `ALTER ROLE`). Core áp các trần từ bên ngoài: `plugins.Manager` chạy một watchdog (`plugins.watchdog.interval`, mặc định 5 giây) trên `core.plugin_backends()` và kết thúc (`core.plugin_terminate`, chỉ với backend của plugin) backend plugin nào
- nằm chờ trong giao dịch lâu hơn `plugins.max_idle_in_transaction_timeout` (60 giây);
- chạy một câu lệnh lâu hơn `max(2 × db.statement_timeout, 30s)`;
- chặn một phiên không phải plugin (của core) lâu hơn `plugins.max_lock_timeout` (10 giây);
- giữ advisory lock lâu hơn `plugins.watchdog.advisory_hold` (30 giây), tính **theo role plugin** (khoá chuyền giữa hai kết nối của cùng plugin là một lần giữ liên tục; việc chặn phiên core cũng tính như vậy);
- có giao dịch mở lâu hơn `plugins.watchdog.max_transaction_age` (5 phút), dù đang làm gì (vòng lặp `pg_sleep` không bao giờ nhàn rỗi và không bao giờ là một câu lệnh dài, nhưng giữ `xmin`).

Mỗi lần kết thúc được ghi log, đếm trong `webkit_plugin_watchdog_terminations_total{plugin,reason}` (alert `WebkitPluginWatchdogTerminations`) và tính vào breaker của plugin. `plugins.watchdog.enabled: false` tắt watchdog. Backend đang chạy migration của plugin (`core.plugin_migrating`, khoá theo pid **và** backend_start, dòng của backend đã mất bị xoá) được miễn.

Migration của core và của module giữ một dòng của `core.locks` (`migrate.<schema>`) thay cho advisory lock theo phiên của goose, nên role plugin không chặn được chúng kể cả khi role migrate không phải superuser và không thu hồi được `pg_advisory_lock` khỏi PUBLIC.

Các đoạn găng của core không còn dùng advisory lock mà role plugin lấy được (`pg_advisory_lock` cho PUBLIC EXECUTE): `:enable`/`:disable`/`:approveCapabilities`, đồng bộ lúc khởi động, đồng bộ permission RBAC, việc phát hành thông báo quyền riêng tư và lượt chạy migration plugin đều khoá một dòng của `core.locks`, bảng mà role plugin không đọc được. Khi role migrate là superuser, bước cấp phát còn thu hồi các hàm advisory lock và large object cùng `TEMPORARY` trên database khỏi PUBLIC rồi cấp lại cho `webkit_app`, `webkit_privacy` và role migrate; khi role migrate không phải superuser thì chỉ `TEMPORARY` bị thu hồi (do là chủ database), watchdog lo phần advisory lock, và runbook §2.1c có các câu lệnh cho DBA.

Những điều Postgres không chặn được, đã ghi nhận: role plugin đọc được `pg_settings` (các thiết lập không bí mật), `pg_roles` (kể cả `rolconfig`, tức giá trị các giới hạn) và các dòng của `pg_stat_activity` (nội dung truy vấn của role khác bị ẩn), và `LISTEN`/`NOTIFY` được trên mọi kênh. Các kênh của core không mang dữ liệu nào mà core tin: `webkit_plugins` và `webkit_audit_pending` chỉ kích hoạt việc làm mới hoặc xả hàng đợi.

## Nghĩa vụ dữ liệu khi plugin bị tắt hoặc bị ngắt

Pool của plugin vẫn mở khi plugin bị chặn, và chỉ đóng lúc tắt server.

| Nghĩa vụ | Hành vi |
|---|---|
| `PersonalData` (xuất DSAR) | Gọi provider của plugin, provider dùng `Deps.DB` của chính nó. |
| `Anonymize` | Provider của plugin **không** chạy trong giao dịch của core, vì bảng thuộc role của plugin. `POST /users/{id}:anonymize` xếp job `privacy.anonymize_plugin` (job nghĩa vụ của core, không bao giờ bị chặn) trong cùng giao dịch. Job chạy provider trong một giao dịch trên pool plugin và thử lại cho tới khi thành công, kể cả khi plugin failed hoặc không có pool. Provider phải idempotent. |
| Job lưu giữ (`JobHandler.Obligation`) | Vẫn được nhận khi plugin bị chặn. Chúng chạy với Deps của plugin. |
| Chuyển tiếp audit | Nằm ở phía core. Nó đọc `core.audit_events` qua pool core, gồm cả dòng của plugin. |
| Chuyển quyền sở hữu (`OwnershipProvider`) | `POST /users/{id}:disable` kèm `transfer_to_user_id` đếm số dòng của plugin (`CountOwned`, pool plugin) và xếp `iam.transfer_plugin_ownership` (job nghĩa vụ của core, không bao giờ bị chặn) trong giao dịch của core. Job chạy `Transfer` trong một giao dịch trên pool plugin và thử lại cho tới khi thành công. Provider phải idempotent. |

Các đường khác đi qua hai pool:
- **Commit import CSV** của loại thuộc plugin: các dòng (và mục audit của chúng, xếp qua `core_api`) được commit trong một giao dịch trên pool plugin và nối chuỗi ngay sau commit, rồi core ghi audit tổng kết và trạng thái import.
- **Subscription event theo lô**: `Deps.Events` của plugin chỉ nhận `SetBatchHandler` cho subscription của chính plugin (thứ khác là vi phạm capability và bị bỏ qua). Dispatcher bọc handler như một subscription đơn (recover, `job_workers`, breaker); nó chạy code của plugin, tức trên pool của plugin.

## Egress (`Deps.HTTP`)

- Chỉ các cặp host và port trong `capabilities.egress` được phép (port mặc định 443; `*.example.com` bao phủ các subdomain). URL được kiểm trước khi kết nối, và mỗi bước redirect được kiểm lại.
- Client tự phân giải DNS và chỉ kết nối tới IP nó đã kiểm (không có khe hở rebinding). Hook `Control` của socket kiểm lại địa chỉ cuối cùng.
- `Deps.HTTP` là `module.HTTPClient`, không phải `*http.Client`: plugin không có field nào để đổi transport dùng chung. `Deps.HTTP.StdClient()` trả một `*http.Client` mới trên cùng transport có kiểm soát cho thư viện cần tới (oauth2, SDK). Thay transport của bản sao đó chỉ ảnh hưởng bản sao, và pluginlint từ chối việc này.
- Header `Host` phải nêu đúng host của URL hoặc một host khác trong allowlist.
- Bị chặn: loopback, RFC1918, CGNAT, địa chỉ không xác định và multicast. Chúng chỉ được phép với quy tắc có host là `localhost`, `*.svc`, `*.svc.cluster.local` hoặc `*.cluster.local`, được tính là khai báo tường minh.
- **Không bao giờ được phép, dù quy tắc là gì**: toàn bộ `169.254.0.0/16` (metadata của cloud, ECS/EKS Pod Identity 169.254.170.23), `fe80::/10`, `fd00:ec2::/64`, Azure `168.63.129.16`, Alibaba `100.100.100.200`, Oracle `192.0.0.192`, `100.100.100.100`.
- Cũng không bao giờ được phép: các địa chỉ chuyển tiếp có thể chứa địa chỉ IPv4 bên trong (NAT64, 6to4, Teredo, SIIT). Zone IPv6 (`%eth0`) bị bỏ trước khi kiểm. Tiền tố NAT64 do mạng của bạn tự chọn thì không nhận ra được: hãy chặn metadata ở cả tầng mạng.
- Host còn phải nằm trong tập egress **đã duyệt**.
- Không lấy proxy từ môi trường. Timeout 30 giây, body response giới hạn 10 MiB (`ErrResponseTooLarge`).
- Metric: `webkit_plugin_egress_denied_total{plugin,reason}`, `webkit_plugin_egress_requests_total{plugin,outcome}`.

## Secret (`Deps.Secrets`)

`Get("API_KEY")` hoặc `Get("WEBKIT_PLUGIN_<ID>_API_KEY")` chỉ trả biến khi nó có trong `capabilities.secrets`. `_DB_PASSWORD` và `_DB_URL` không bao giờ được trả về.

Id plugin có thể chứa `_`, nên tiền tố `WEBKIT_PLUGIN_INV_` của plugin `inv` cũng trùm lên `WEBKIT_PLUGIN_INV_X_*` của plugin `inv_x`. Manifest không được khai báo tên nào kết thúc bằng `_DB_PASSWORD` hoặc `_DB_URL`. Khi cả hai plugin cùng được cài, một secret của `inv` nằm trong `WEBKIT_PLUGIN_INV_X_` sẽ dừng việc khởi động và nêu cả hai id; `Get` từ chối đọc biến thuộc về id plugin dài hơn. `plugins.strict_env_namespace: false` (env `WEBKIT_PLUGINS_STRICT_ENV_NAMESPACE`) chỉ ghi log xung đột rồi khởi động, còn việc đọc vẫn bị từ chối.

Tên chỉ gồm chữ hoa (`^WEBKIT_PLUGIN_[A-Z0-9_]+$`): `os.Getenv` không phân biệt hoa thường trên Windows, nên nếu không, cách viết chữ thường có thể đọc biến của plugin khác.

Rủi ro còn lại của phép kiểm này:

- Nó chỉ biết các plugin trong bản build hiện tại. Khi plugin `inv_x` bị gỡ mà biến của nó còn trong triển khai (Secret, giá trị Helm), plugin `inv` có thể khai báo và đọc `WEBKIT_PLUGIN_INV_X_<NAME>` với mọi tên khác `*_DB_PASSWORD`/`*_DB_URL`. Hãy xoá biến của plugin cùng lúc với plugin.
- `SecretReader` chỉ giới hạn những gì một plugin đúng mực có thể xin. Plugin chạy cùng tiến trình với core và có thể đọc thẳng cả môi trường; ranh giới chặn việc đó là `webkit-plugin check`, nó từ chối `os.Getenv`, `os.LookupEnv`, `os.Environ`, `os.ExpandEnv` và truy cập file như `/proc/self/environ` trong code plugin (`tools/webkit-plugin/analyzer/pluginlint`). Plugin bỏ qua check thì được tin với mọi biến của tiến trình.

## Test (Postgres thật, `go/internal/platform/pluginiso`)

| File test | Bao phủ điều gì |
|---|---|
| `role_isolation_test.go` | SELECT/INSERT/UPDATE/DELETE trên `core.*` đều hỏng. View rò rỉ, view chưa khai báo, DDL, và `SET ROLE` / `RESET ROLE` / `SET SESSION AUTHORIZATION` cũng vậy. |
| `role_isolation_test.go` | Tiền tố khác, tiền tố của core, action chưa khai báo, key bị cấm, field ngoài allowlist, object tự do; `audit_chain_head` không còn; mục ghi bằng SQL thô với MAC giả bị loại và báo cáo. Cả ngữ nghĩa che dữ liệu, outbox chuyển tiếp, và `VerifyChain` vẫn hợp lệ. |
| `role_isolation_test.go` | Phép kiểm tiền tố và allowlist trên event và job. |
| `role_isolation_test.go` | Commit, handler rollback, và audit bị từ chối làm rollback dòng dữ liệu. |
| `role_isolation_test.go` | Cấp phát lại là idempotent và thu hẹp grant, gỡ tư cách thành viên bị thêm vào, và từ chối resource dành riêng cùng mật khẩu ngắn. |
| `obligations_pool_test.go` | Capability, tiền tố, người nhận không phải người dùng, liên kết tuyệt đối, giới hạn tần suất, và việc giao của core. |
| `obligations_pool_test.go` | Xuất DSAR và ẩn danh chạy trên pool plugin, và job thử lại khi không có pool. |
| `egress_blocked_test.go` | Metadata qua IPv4 và IPv6, rebinding, host và port chưa khai báo, redirect, dải mạng riêng, trần response, và biến env về proxy. |
| `role_isolation_test.go` | Phân giải mật khẩu và DSN, và việc đọc secret. |
| `go/webkit/inventory_plugin_isolation_test.go` | Plugin inventory trên role và pool riêng: CRUD, chủ sở hữu qua core_api, audit/event, danh sách/import CSV, DSAR, chuyển quyền sở hữu, tắt/bật. |
| `go/webkit/plugin_provision_migrate_test.go` | Role như production: role migrate chỉ có CREATEROLE, role ứng dụng trong `webkit_app`, gợi ý khi role plugin đã tồn tại. |
| `go/webkit/plugin_batch_dependency_test.go` | Subscription theo lô trên pool plugin, từ chối subscription của nơi khác, panic → breaker. |
| `plugin_escape_test.go` | PoC của đợt rà soát bảo mật: Deps đã niêm phong không có `Core`/`DB`/`HMACKey`; duyệt reflection toàn bộ không tìm thấy pool core, service, khoá hay cấu hình. |
| `plugin_escape_test.go` | PoC thoát qua migration (grant bằng `DO`/`EXECUTE`, chèn vào core, trigger trên core, `CREATE ROLE`, `SET ROLE`) hỏng khi chạy bằng role plugin và bị từ chối ở phép kiểm tĩnh; `RESET ROLE` vẫn là role plugin; không còn `CREATE` nào trên schema. |
| `plugin_escape_test.go` | Không khoá đầu chuỗi trong giao dịch plugin; watchdog kết thúc plugin nằm chờ trong giao dịch sau khi tự bỏ giới hạn; advisory lock bị thu hồi hoặc bị kết thúc. |
| `plugin_escape_test.go` | Capability gắn ở database, quyền sở hữu tiền tố, actor lấy từ context của core. |
| `users_contact_capability_test.go` | `users_contact` bị từ chối khi không có mục `core_read` riêng, được cấp khi có, bị thu hồi khi mục bị bỏ. |
| `go/webkit/evil_plugin_test.go` | Bộ test chống khai thác ([plugins.md](plugins.md), mục Test). |
| `lifecycle_matrix_test.go` | Sinh từ catalog: mọi view và hàm `core_api` × trạng thái plugin active, đã tắt, bị ngắt, pending_approval (phê duyệt cũ, hẹp hơn), failed, missing, không có dòng `core.plugins`, không có dòng `core.plugin_grants`, manifest thu hẹp, phê duyệt thu hẹp và bị thu hồi: `42501` do thiếu đặc quyền, `42501` từ hàm, có dòng hoặc không dòng nào, đúng như các cờ trong catalog; `core.plugin_core_api_allowed` cho cùng kết quả; áp lần hai không đổi gì; plugin B không dùng được thứ chỉ A có, cũng không dùng được tên của A. |
| `lifecycle_matrix_test.go` | Role plugin mồ côi (không có dòng, `42501` từ `plugin_caller`); kết nối đang mở nhận ra việc thu hồi (xem trên). |
| `lifecycle_matrix_test.go`, `catalog_contract_test.go`, `external_provisioning_test.go` | Inventory vẫn được cấp bốn hàm và hai view; capability trong catalog = ánh xạ SQL, hàm core_api chưa ánh xạ không bao giờ được cấp; chế độ external đối chiếu và kiểm cùng quy tắc, và báo khi có grant từ role khác. |
