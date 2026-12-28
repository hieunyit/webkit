# Các hàm directory của core_api: tìm kiếm và phân trang

Schema `core_api` có bảy hàm đọc phục vụ ô chọn người dùng, danh bạ và thành viên nhóm, được thêm bởi `go/internal/migrations/core/202612271000_core_api_directory.sql` (hàm) và `202612271001_directory_indexes.sql` (index). Chúng có trong `contracts/core-api/catalog.yaml` (vòng đời `experimental`: chữ ký còn có thể đổi một lần, kèm mục trong catalog, trước khi thành `stable`). SDK Go trên các hàm này là `Deps.Directory` (xem mục "SDK Go" bên dưới).

Mọi khối SQL trên trang này đều được `TestCoreAPIDirectoryGuideSQL` (`go/internal/platform/pluginiso`) chạy trên schema đã migrate.

## Plugin cần gì

Không có field manifest mới. Mỗi hàm trả về các dòng của một view `core_read` và được cấp quyền cùng view đó:

| Hàm | Trả về (các cột của view) | Cần `capabilities.core_read` | Giới hạn |
|---|---|---|---:|
| `users_search(p_query text, p_after_name text, p_after_id uuid, p_limit integer)` | `id, name, status, created_at` | `users_directory` | 1..100 |
| `users_page(p_after_name text, p_after_id uuid, p_limit integer)` | `id, name, status, created_at` | `users_directory` | 1..100 |
| `groups_search(p_query text, p_after_name text, p_after_id uuid, p_limit integer)` | `id, name, source` | `groups_public` | 1..100 |
| `groups_page(p_after_name text, p_after_id uuid, p_limit integer)` | `id, name, source` | `groups_public` | 1..100 |
| `group_members_page(p_group uuid, p_after uuid, p_limit integer)` | `group_id, user_id` | `group_members_public` | 1..200 |
| `user_groups_page(p_user uuid, p_after uuid, p_limit integer)` | `group_id, user_id` | `group_members_public` | 1..200 |
| `group_has_member(p_group uuid, p_user uuid)` | `boolean` | `group_members_public` | 1 |

- **Cấp quyền**: chỉ cấp `EXECUTE` cho role plugin có `core_read` đã được cấp phát chứa view đó **và** có phê duyệt bao phủ nó (`core.core_api_function_grants` ánh xạ từng hàm sang `core_read:<view>`; `pluginiso.Provision` và `core.plugin_core_api_apply` thực hiện việc cấp). Plugin chỉ có `users_public` không nhận được hàm users nào: liệt kê hay tìm trong danh bạ thuộc về `users_directory`.
- **Cổng chặn**: hàm kiểm tra nơi gọi bằng `core.plugin_may_read('<view>')`, giống hệt view, và báo `42501` thay vì trả lời. Bốn view này là nghĩa vụ dữ liệu, nên plugin bị tắt hoặc bị ngắt vẫn giữ các hàm trong phạm vi đã duyệt (test ma trận vòng đời bao phủ mọi hàm).
- **Dữ liệu**: không bao giờ có e-mail (`users_contact` vẫn là nguồn duy nhất; tìm kiếm không bao giờ xét e-mail), không bao giờ có tư cách thành viên đã hết hạn (`expires_at <= now()`), không có gì ngoài các cột của view. Nơi gọi chỉ truyền giá trị: không truyền biểu thức SQL, thứ tự sắp xếp hay id người dùng để đóng vai.
- **Lỗi**: `22023` khi giới hạn nằm ngoài khoảng (NULL = 50), `p_query` rỗng hoặc dài hơn 100 ký tự, hoặc con trỏ chỉ có một trong hai phần.

## Cách so khớp (`users_search`, `groups_search`)

Tên và query được chuẩn hoá bằng `core.name_fold`: Unicode NFD (dữ liệu NFC và dạng tách dấu là như nhau), bỏ dấu kết hợp U+0300-U+036F (dấu thanh và dấu nguyên âm tiếng Việt, dấu Latin), `Đ/đ` -> `d`, chữ thường, cắt khoảng trắng hai đầu, và mỗi chuỗi khoảng trắng, tab, xuống dòng liên tiếp (`[ \t\n\r\f\v]+`) thành một dấu cách, trong tên đã lưu lẫn trong query (các khoảng trắng Unicode khác như U+00A0 được giữ nguyên). `Nguyễn`, `nguyen`, `NGUYỄN` và `Nguyễn` dạng NFD cho cùng một khoá. Chữ cái không tách được (`ø`, `æ`, `ß`) được giữ nguyên.

- `users_search`: tên đã chuẩn hoá **bắt đầu bằng** query, hoặc **một từ bất kỳ** trong tên bắt đầu như vậy (`nguyen van` tìm mọi `Nguyễn Văn …`; `van` và `van an` tìm `Nguyễn Văn An`, `an` tìm `Nguyễn Văn An` và `Anna Müller`; query nhiều từ khớp các từ liền nhau). Đoạn giữa từ (`uyen`) không khớp. Query là uuid thì trả về đúng người dùng đó. Các từ cách nhau một dấu cách trong tên đã chuẩn hoá.
- `groups_search`: cùng quy tắc cho nhóm (`ha noi` và `noi` tìm `Phòng Hà Nội 012`).
- `%` và `_` được hiểu theo nghĩa đen.

## Phân trang

Luôn dùng keyset, không bao giờ dùng `OFFSET`, không bao giờ có tổng số. Người dùng và nhóm được sắp theo `(core.name_fold(name) COLLATE "C", id)`: id phân định các tên trùng nhau, nên trang không bao giờ lặp hay sót dòng. Trang kế tiếp nhận `name` và `id` của dòng cuối trang trước (hàm tự chuẩn hoá lại tên). Tư cách thành viên được sắp theo id còn lại: `p_after` là `user_id` cuối (`group_members_page`) hoặc `group_id` cuối (`user_groups_page`).

```sql
-- ô chọn: 20 người dùng đầu tiên có tên (hoặc một từ trong tên) bắt đầu bằng nội dung đã gõ
SELECT id, name, status FROM core_api.users_search('nguyen van', NULL, NULL, 20);
```

```sql
-- trang kế tiếp: name và id của dòng cuối trang trước
SELECT id, name, status
  FROM core_api.users_search('nguyen van', 'Nguyễn Văn An', 'f4f0f9a2-6a50-4ad2-9a51-6fcb59a6b8f1', 20);
```

```sql
-- danh bạ, mỗi lần 100 dòng, sau đó đi tiếp từ con trỏ
SELECT id, name, status, created_at FROM core_api.users_page(NULL, NULL, 100);
SELECT id, name, status, created_at FROM core_api.users_page('Trần Thị Bình', 'f4f0f9a2-6a50-4ad2-9a51-6fcb59a6b8f1', 100);
```

```sql
-- nhóm
SELECT id, name, source FROM core_api.groups_search('hà nội', NULL, NULL, 20);
SELECT id, name, source FROM core_api.groups_page(NULL, NULL, 100);
```

```sql
-- thành viên: một trang thành viên, các nhóm của một người, một phép kiểm tra
SELECT group_id, user_id FROM core_api.group_members_page('9b2f6c3e-0d5a-4f7e-8c1b-2a3d4e5f6a7b', NULL, 200);
SELECT group_id, user_id FROM core_api.user_groups_page('f4f0f9a2-6a50-4ad2-9a51-6fcb59a6b8f1', NULL, 200);
SELECT core_api.group_has_member('9b2f6c3e-0d5a-4f7e-8c1b-2a3d4e5f6a7b', 'f4f0f9a2-6a50-4ad2-9a51-6fcb59a6b8f1');
```

Tên thành viên: lấy một trang id, rồi **một** lượt đọc theo lô từ `users_directory` (hoặc `users_public`) theo khoá chính. Không bao giờ JOIN với view, không bao giờ truy vấn riêng cho từng thành viên (N+1):

```sql
WITH page AS (
  SELECT user_id FROM core_api.group_members_page('9b2f6c3e-0d5a-4f7e-8c1b-2a3d4e5f6a7b', NULL, 200)
)
SELECT u.id, u.name, u.status
  FROM core_api.users_directory u
 WHERE u.id = ANY (ARRAY(SELECT user_id FROM page));
```

(Trong Go: chạy truy vấn trang, gom id, rồi `WHERE id = ANY($1)`; truy vấn hai bước của benchmark làm đúng như vậy.) `group_has_member` trả lời cho một cặp; để lọc nhiều dòng của bạn theo tư cách thành viên, hãy đọc thành viên của nhóm theo từng trang (hoặc `group_members_public` với `= ANY` các id của bạn), đừng gọi một lần cho mỗi dòng.

Không có danh sách thành viên sắp theo **tên**: việc đó buộc phải JOIN mọi thành viên với `core.users` trước khi áp giới hạn. Hãy phân trang theo id rồi sắp xếp trong trang ở giao diện, hoặc dùng `users_search` cho ô chọn.

## Khi nào dùng gì

| Nhu cầu | Dùng |
|---|---|
| một người dùng / nhóm theo id | `users_public` / `groups_public` `WHERE id = $1` |
| tên cho một trang dữ liệu của bạn (≤ 500 id) | `users_public` `WHERE id = ANY($1)` (theo lô; không có hàm `users_by_ids`: view với `= ANY` dùng khoá chính, 3,9 ms p50 / 5,3 ms p95 cho 100 id) |
| ô chọn, ô "tìm người dùng" | `users_search` / `groups_search` |
| danh bạ hoặc danh sách nhóm | `users_page` / `groups_page` |
| thành viên của nhóm, nhóm của người dùng | `group_members_page` / `user_groups_page` |
| X có trong nhóm G không | `group_has_member` |

Đừng tìm hay sắp xếp theo tên qua view (`ILIKE`, `ORDER BY name` trên `users_public` / `users_directory`): `security_barrier` khiến PostgreSQL không dùng được index ở đó (quét tuần tự `core.users`, xem [plugin-isolation.md](../plugin-isolation.md)).

## SDK Go: `Deps.Directory`

`go/module/directory.go` (công khai; không import package nội bộ) bọc các hàm trên cho plugin cô lập. SQL thô trên `core_api` vẫn chạy: SDK chạy đúng các câu lệnh đó trên cùng pool.

```go
type Directory struct {
	Users       DirectoryUsers       // Get, GetMany, Search, Page
	Groups      DirectoryGroups      // Get, GetMany, Search, Page
	Memberships DirectoryMemberships // MembersPage, UserGroupsPage, HasMember
}

Users.Get(ctx, id) (DirectoryUser, error)                                   // ErrNotFound
Users.GetMany(ctx, ids) (map[uuid.UUID]DirectoryUser, error)                 // ≤ 500 id khác nhau
Users.Search(ctx, query, PageRequest{After, Limit}) (Page[DirectoryUser], error)
Users.Page(ctx, PageRequest) (Page[DirectoryUser], error)
Memberships.MembersPage(ctx, groupID, PageRequest) (Page[GroupMembership], error)
Memberships.UserGroupsPage(ctx, userID, PageRequest) (Page[GroupMembership], error)
Memberships.HasMember(ctx, groupID, userID) (bool, error)

module.BatchLoad(ctx, keys, chunk, fetch)   // bỏ trùng, bỏ khoá rỗng, mỗi lô một lượt fetch
module.LoadUsers / LoadGroups / UserNames   // GetMany theo lô 500
```

| Lời gọi | SQL | Cần `core_read` (đã duyệt) | Giới hạn (`PageRequest.Limit`) |
|---|---|---|---|
| `Users.Get`, `Users.GetMany` | `users_directory` (nếu không có thì `users_public`, `CreatedAt` rỗng) `WHERE id = ANY($1)` | `users_directory` hoặc `users_public` | ≤ 500 id |
| `Users.Search`, `Users.Page` | `users_search`, `users_page` | `users_directory` | mặc định 50, tối đa 100 |
| `Groups.Get`, `Groups.GetMany` | `groups_public WHERE id = ANY($1)` | `groups_public` | ≤ 500 id |
| `Groups.Search`, `Groups.Page` | `groups_search`, `groups_page` | `groups_public` | mặc định 50, tối đa 100 |
| `Memberships.MembersPage`, `UserGroupsPage` | `group_members_page`, `user_groups_page` | `group_members_public` | mặc định 50, tối đa 200 |
| `Memberships.HasMember` | `group_has_member` | `group_members_public` | 1 |

Tên dùng trong bản kế hoạch: `Users.List` = `Users.Page`, `Memberships.ListByGroup` / `ListByUser` / `Contains` = `MembersPage` / `UserGroupsPage` / `HasMember`.

- **Trang**: `Page[T]{Items, Next}`. `Next` là một `Cursor` mờ (keyset của dòng cuối: tên và id, hoặc id thành viên); truyền lại vào `PageRequest.After`; rỗng ở trang cuối. SDK đọc trước một dòng (limit+1, không `COUNT`), nên `Next` chỉ có khi còn dòng phía sau và trang cuối không bao giờ rỗng (ở trần SQL 100 hoặc 200 dòng, một trang đầy tốn thêm một truy vấn dò một dòng). Con trỏ của lời gọi khác (người dùng, nhóm, thành viên) hoặc con trỏ hỏng là `ErrInvalidArgument`. Con trỏ không được ký: nó chỉ định vị lượt duyệt của chính plugin, thứ mà SQL thô bắt đầu ở đâu cũng được. Giới hạn ≤ 0 thành 50, giới hạn vượt mức tối đa thành mức tối đa (không báo lỗi).
- **Lỗi**: `*module.PermissionError` (`errors.Is(err, module.ErrPermissionDenied)`, `Permission` = `core_read:<view>`) khi capability chưa duyệt hoặc SQLSTATE 42501; `module.ErrNotFound` (`Get`); `module.ErrInvalidArgument` (nội dung tìm rỗng, 22023 / 22021 / 22P02 / 54000, quá 500 id, con trỏ hoặc khoảng sai); `module.ErrUnavailable` (kết nối, pool, `statement_timeout`, hết giờ lời gọi; hết giờ cũng khớp `context.DeadlineExceeded`); `ctx` bị huỷ trả `context.Canceled`. Mỗi lời gọi có tối đa `module.DirectoryTimeout` (5 giây) khi `ctx` không có deadline sớm hơn.
- **Dữ liệu**: không bao giờ có e-mail (`Deps.Users` với `users_contact` vẫn là cách duy nhất), không bao giờ có tư cách thành viên đã hết hạn, không cache.

**Chạy ở đâu.** Plugin cô lập: `pluginiso.Builder` nối SDK vào pool riêng của plugin, dưới role `webkit_plugin_<id>`; `plugins.Manager.Seal` bọc nó trong closure. Trước mỗi truy vấn, SDK kiểm `core_read` có hiệu lực của plugin (manifest thu hẹp theo phê duyệt, đọc lại ở mỗi lời gọi nên phê duyệt có tác dụng mà không cần khởi động lại) và trả `PermissionError` mà không truy vấn. Sau đó database quyết định lại lần nữa (grant EXECUTE, `core.plugin_may_read`), nên danh sách sai ở tầng Go cũng không bao giờ đọc được nhiều hơn (một test trong `go/internal/platform/pluginiso` chạy mọi lời gọi với danh sách khai khống mọi view: hàm trả 42501, đọc view không ra dòng nào). Plugin chưa được duyệt cho một view không bao giờ nhận kết quả rỗng cho view đó: trang rỗng luôn có nghĩa là danh bạ không có dòng như vậy.

**Plugin trusted:** `Builder.BuildTrusted` nối cùng interface với `DirectorySDK{Direct: true}` trên pool của plugin, tức role core. Nó đọc `core.users`, `core.groups` và `core.group_members` bằng chính câu lệnh của các hàm (cùng cách chuẩn hoá, thứ tự, keyset, giới hạn 100 / 200, bỏ tư cách thành viên hết hạn, uuid tìm đúng dòng đó) và **không** cần `EXECUTE` trên `core_api` (các hàm thuộc role migrate và giữ nguyên như vậy: không migration, không grant mới). Cổng chặn dòng là `core_read` đã duyệt được kiểm trong Go, tương ứng với `core.plugin_may_read`; thiếu nó thì lời gọi trả đúng `*PermissionError` như plugin cô lập. Một contract test chạy trên cả hai adapter (cùng item, con trỏ và loại lỗi). `Deps.CoreStats` vẫn là nil với plugin trusted (các hàm thống kê từ chối role core; hãy dùng `Deps.Datasets` kèm actor). Thành phần core và module thường để `Directory` rỗng và đọc `core.*` bằng SQL.

**Hỏi trước khi đồng bộ:** `deps.Capabilities.Has(module.CapUsersDirectory)` và `deps.Capabilities.Require(module.CapUsersDirectory)` (trả `*PermissionError`) trả lời theo cùng tập capability có hiệu lực. Job sao chép danh bạ phải gọi `Require` trước, hoặc coi `ErrPermissionDenied` là "dừng", và không bao giờ hiểu danh sách rỗng là "mọi người đã bị xoá".

**Bổ sung dữ liệu theo hai bước**: một trang dữ liệu của plugin, rồi một lần `UserNames` / `LoadUsers` cho các id chủ sở hữu (đã bỏ trùng, bỏ qua `uuid.Nil`, 500 id mỗi truy vấn). Không bao giờ truy vấn từng dòng, không bao giờ JOIN với view.

```go
names, err := module.UserNames(ctx, deps.Directory.Users, ownerIDs)
```

**Thống kê** (`Deps.CoreStats`, [reporting.md](../reporting.md) §3): `AuditRange(ctx, StatsRange{From, To})` / `LoginsRange(...)` trên `stats_audit_range` / `stats_logins_range`. Ngày theo UTC, khoảng `[From, To)`; khoảng rỗng = 30 ngày gần nhất kể cả hôm nay; chỉ có `From` hoặc chỉ có `To` = 30 ngày từ / trước mốc đó; `To` có kèm giờ thì tính cả ngày đó; quá 366 ngày, rỗng hoặc ngược là `ErrInvalidArgument` trước khi truy vấn. Cần `core_read` `stats_audit_daily` / `stats_logins_daily` đã duyệt và plugin đang hoạt động. Với số liệu hiển thị cho người xem, dùng `Deps.Datasets`.

**Test**: `go/module/moduletest` (nhẹ, không core, không database) có bản giả trong bộ nhớ, `moduletest.NewDirectory()` (`AddUser`, `AddGroup`, `AddMember`, `Deny(view...)`, `FailWith(err)`, `Calls()` để kiểm việc nạp theo lô; `.Directory()` đưa vào `module.Deps`), với cùng cách chuẩn hoá, thứ tự, giới hạn và lỗi, cùng `moduletest.CoreStats` (`testkit.NewDirectory` / `testkit.CoreStats` là lớp bọc). `Example_enrichment` và `Example_picker` (`go/module/moduletest/directory_test.go`) được biên dịch và chạy bởi `go test ./go/module/moduletest`.

## Index và kế hoạch truy vấn

- `users_name_fold_idx` trên `core.users ((core.name_fold(name) COLLATE "C"), id) INCLUDE (name, status, created_at)`: thứ tự danh bạ, keyset, khoảng tiền tố. `COLLATE "C"` cho phép `LIKE 'x%'` thành một khoảng và giữ thứ tự ổn định qua các lần nâng cấp glibc/ICU; phần INCLUDE khiến mọi lượt quét chỉ đọc index, nên khoá đã chuẩn hoá được đọc từ index thay vì tính lại (khoảng 7 µs mỗi dòng).
- `core.user_name_words` / `core.group_name_words` (migration `202612281300`): mỗi từ sau từ đầu tiên của tên đã chuẩn hoá có một dòng (phần đuôi tính từ từ đó, index `(suffix, key, id)`, được trigger trên `core.users.name` / `core.groups.name` cập nhật). Mỗi từ khoá tìm kiếm là một khoảng tiền tố trên index đó: chính xác, chỉ đọc index, không phải kiểm lại. Từ hiếm được trả lời bằng index này; từ phổ biến được trả lời bằng cách đi theo thứ tự `users_name_fold_idx` và dừng ở `limit` kết quả đầu (hàm đếm trước số mục index của từ khoá, tối đa 1.500 với người dùng / 600 với nhóm, để chọn). `users_name_last_idx` của migration trước đã bị xoá (khoảng của nó là một trường hợp riêng).
- `groups_name_fold_idx` trên `core.groups ((core.name_fold(name) COLLATE "C"), id) INCLUDE (name, source)`.
- Phần thành viên dùng `group_members_pkey (group_id, user_id)` và `group_members_user_idx (user_id)` có sẵn.

Không dùng: `users_name_sort_idx (lower(name), id)` có sẵn (collation của database: không có khoảng tiền tố, không bỏ dấu) và các index GIN trigram / full-text (nhỏ hơn, nhưng phải kiểm lại từng ứng viên bằng cách tính lại tên chuẩn hoá từ heap, 7-27 µs mỗi dòng: vài nghìn ứng viên của một từ ở giữa tên tốn 120-160 ms với 500.000 người dùng; benchmark bảng từ nằm ở `docs/architecture/v2-open-decisions.md`). Các hàm tìm kiếm chạy với `enable_seqscan` và `enable_bitmapscan` tắt (`SET` ở mức hàm): cả hai cách quét đó đều tính lại khoá cho từng dòng, chi phí mà planner không tính tới. Kế hoạch bên trong được ghi bằng `auto_explain.log_nested_statements` (chỉ thấy Function Scan thì không cho biết gì).

## Benchmark (Standard: 50.000 người dùng, 5.000 nhóm, 200.000 tư cách thành viên)

`tools/core-api-bench` (file truy vấn `16*`-`19*`, mỗi file có một bản `ref.*` trên bảng gốc trả về cùng dữ liệu; kết quả trong `tools/core-api-bench/baselines/standard-directory/`), PostgreSQL 16.15, role plugin `webkit_plugin_corebench`, thời gian đo phía client tính bằng ms, cache đã nóng. "Trước" là cùng nhu cầu đó đi qua view trên nhánh gốc (cùng máy, cùng ngày).

| Nhu cầu | Trước (view) p50 / p95 | Sau (hàm) p50 / p95 / p99 | Ngân sách p95 |
|---|---:|---:|---:|
| tìm người dùng, chọn lọc cao (`Trương Gia`) | 70.4 / 121.8 | 3.13 / 4.19 / 5.73 | 15 |
| tìm người dùng, chọn lọc thấp (`Nguyễn`) | 96.9 / 163.8 | 3.84 / 5.50 / 6.04 | 15 |
| tìm người dùng, không có kết quả | 62.4 / 110.2 | 3.53 / 5.03 / 5.37 | 15 |
| tìm người dùng, không dấu (`Nguyen Van`) | 66.9 / 122.6 | 2.95 / 4.23 / 5.55 | 15 |
| tìm người dùng, một từ khớp tên gọi (`Hương`) | 76.2 / 131.4 (contains) | 6.78 / 8.97 / 13.26 | 15 |
| trang đầu danh bạ (50) | 69.0 / 123.4 | 2.59 / 3.57 / 4.46 | 15 |
| trang danh bạ sau con trỏ ở giữa (50) | 99.8 / 179.0 | 2.72 / 3.80 / 4.36 | 15 |
| tìm nhóm (`Phòng Hà`) | 14.7 / 19.3 | 4.63 / 5.63 / 6.78 | 15 |
| trang đầu danh sách nhóm (100) | - | 2.41 / 3.06 / 3.49 | 15 |
| thành viên nhóm lớn nhất, trang 200 sau con trỏ | 11.7 / 14.5 | 2.67 / 3.49 / 4.12 | 20 |
| trang thành viên + tên (hai bước `= ANY`) | 60.7 / 95.7 (JOIN theo tên) | 8.50 / 11.04 / 14.54 | 20 |
| nhóm của một người dùng | 5.1 / 7.7 (JOIN) | 2.24 / 2.77 / 3.25 | 20 |
| kiểm tra tư cách thành viên | - | 2.27 / 3.12 / 3.55 | 5 |

Chưa đo: cỡ Large (500.000 người dùng; các kế hoạch là quét khoảng trên index và bị giới hạn bởi limit, trừ `groups_search` đi qua index nhóm: khoảng 0,4 µs mỗi nhóm), độ trễ API từ đầu đến cuối.

Chạy đồng thời (một pool plugin 4 kết nối, 10 giây): `users_search` chọn lọc cao 1.249 truy vấn/giây (4 worker, p95 4,52 ms; truy vấn qua view: 49 truy vấn/giây), `users_page` 1.466 truy vấn/giây, `group_members_page` 1.182 truy vấn/giây, không có lỗi.
