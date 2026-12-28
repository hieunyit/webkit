# Dữ liệu báo cáo: dataset, view xuất ra, bảng dựng từ sự kiện

Module hoặc plugin có ba cách đưa số liệu lên báo cáo. Hãy chọn theo **ai đọc** và **bao nhiêu dữ liệu**:

| | `module.DatasetProvider` | View `plugin_read` (`<id>_api.*`) | Bảng dựng từ sự kiện |
|---|---|---|---|
| Người đọc | con người (giao diện, Deps.Datasets thay mặt một người dùng) | **code** của plugin khác (role DB của nó) | module sở hữu (sau đó thường phục vụ dưới dạng dataset) |
| Phân quyền | **theo người xem**: permission trong spec + thu hẹp scope trong provider | theo **role plugin**: capability đã duyệt, thấy mọi dòng của view | chủ sở hữu quyết định; với người xem thì phục vụ qua dataset |
| Chi phí mỗi lần đọc | một truy vấn tổng hợp trên pool của provider (có timeout, đồng thời 2 mỗi actor, 8 mỗi tiến trình, cache 15 giây cho người có quyền toàn hệ thống) | tuỳ SQL của bên đọc, trên pool của bên đọc | O(1): dòng đã tổng hợp sẵn |
| Dùng khi | một báo cáo hoặc ô trên dashboard | plugin ghép số đếm của plugin khác vào dữ liệu của mình (không có người dùng tham gia) | tổng hợp lúc đọc quá đắt (hàng triệu dòng, khoảng thời gian dài, JOIN nhiều module) |

Mặc định hãy dùng **DatasetProvider**. Chỉ dùng view cho luồng dữ liệu giữa plugin với plugin, không gắn với người xem. Chỉ dựng bảng từ sự kiện khi EXPLAIN của truy vấn dataset cho thấy nó không vừa timeout ở khối lượng production.

## 1. DatasetProvider (go/module/dataset.go)

Dataset gồm một `module.DatasetSpec` và phương thức `Query`, được liệt kê trong `Extensions.Datasets`:

```go
func (m *Module) Extensions() module.Extensions {
	return module.Extensions{Datasets: []module.DatasetProvider{resourcesDataset{m}}}
}

func (resourcesDataset) Dataset() module.DatasetSpec {
	return module.DatasetSpec{
		ID: "inventory.resources", Title: module.I18n{"vi": "...", "en": "Resources by kind"},
		Metrics:    []module.DatasetMetric{{Name: "count", Type: module.DatasetInteger, Aggregation: module.AggCount}},
		Dimensions: []module.DatasetDimension{{Name: "kind", Type: module.DatasetString, Values: []string{"server", "database"}}},
		Filters:    []module.DatasetFilter{{Name: "kind", Type: module.DatasetString, Values: []string{"server", "database"}}},
		Permissions: []string{"resource:read"}, Scoped: true, MaxRows: 500,
	}
}

func (d resourcesDataset) Query(ctx context.Context, q module.DatasetQuery) (*module.DatasetResult, error) {
	set, err := d.m.deps.Authz.ScopeFilter(ctx, "resource:read", "customer") // người xem HIỆN TẠI
	if err != nil {
		return nil, err
	}
	src := dataset.Source{From: "inventory.resources r",
		Columns: map[string]string{"kind": "r.kind"}, Metrics: map[string]string{"count": "count(*)"}}
	if !set.All {
		src.Where, src.Args = []string{"r.scope_id = ANY($1)"}, []any{set.IDs}
	}
	return dataset.Run(ctx, d.m.pool, d.Dataset(), q, src) // go/platform/dataset
}
```

- **ID** có dạng `<module>.<name>` (core: `core.*`). Plugin liệt kê mọi id trong `capabilities.datasets`; provider chưa khai báo khiến plugin bị đánh dấu failed (loại vi phạm `dataset`).
- **Metric** là integer/number kèm phép tổng hợp; **dimension** là cột group-by; **filter** là những field duy nhất mà truy vấn được lọc, có kiểu (`string|integer|number|boolean|date|uuid`), có thể kèm `Values` (enum) và `Ops` (`eq ne in gte lte`, mặc định `eq ne in`).
- **TimeDimension** nêu tên một dimension kiểu `date`; khi đó truy vấn nhận `start_at` / `end_at` (mặc định `DefaultDays` ngày gần nhất, tối đa `MaxDays`, trần 731). `Source.Time` là cột timestamp **gốc** mà khoảng thời gian áp vào, nhờ đó partition được loại bớt và index được dùng; bản thân dimension là `(<col> AT TIME ZONE 'UTC')::date`.
- **MaxRows** giới hạn số nhóm kết quả (mặc định 1000, trần 10000); **Timeout** mặc định 5 giây, trần 15 giây.
- **DrillDown** (tuỳ chọn) nêu trang của ứng dụng liệt kê các bản ghi đứng sau một dòng kết quả, để một cột, một lát, một mục danh sách hay một dòng bảng trên dashboard mở được trang đó: `Path` (đường dẫn trong ứng dụng như `/admin/iam` hoặc trang của chính plugin; không có scheme, host hay query), `Query` cố định (ví dụ `tab`), `Params` ánh xạ từng dimension sang tham số của trang (một dimension có thể ứng với hai tham số, ví dụ `day` thành `from` và `to`), và với dataset theo thời gian là `FromParam`/`ToParam`, nhận khoảng của truy vấn (`YYYY-MM-DD`, UTC, tính cả `to`). Giao diện chỉ tạo liên kết cho một dòng khi mọi dimension của dòng và mọi filter của truy vấn (của widget và của dashboard, một giá trị, `eq`) đều ứng với một tham số: liên kết không bao giờ mở danh sách rộng hơn con số đang hiển thị. Trang đích phải đọc các tham số đó từ URL. Dataset của core: người dùng theo trạng thái → `/admin/iam?tab=users&status=`, audit theo ngày → `/admin/security?tab=audit&module&action&result&from&to`, job → `/admin/system?tab=jobs&jstatus&jkind`, plugin → `/admin/system?tab=plugins&pstate` (lượt đăng nhập theo ngày không có: danh sách audit không lọc được ba action đăng nhập cùng lúc).
- `go/platform/dataset` dựng một câu `SELECT ... GROUP BY` từ các biểu thức tin cậy: tên chỉ lấy từ spec, mọi giá trị của người dùng là tham số bind. Nó nhóm trên biểu thức gốc trong subquery và định dạng ngày/uuid ở ngoài, để planner dùng được hash aggregate.

### Các đường truy cập

- Trong tiến trình: `Deps.Datasets` (`module.DatasetRegistry`: `Catalog`, `Query`). Plugin chỉ tới được các id trong `capabilities.datasets_read` đã duyệt (chính xác, `<module>.*` hoặc `*`); id khác trả `ErrNotFound`.
- HTTP (spec core, tag `reporting`): `GET /datasets` (catalog lọc theo quyền của người gọi và theo trạng thái plugin) và `POST /datasets/{dataset_id}:query`. Lỗi: 403 `permission_denied` (`required_permission` = permission của dataset), 404 dataset không tồn tại hoặc plugin đã tắt, 422 `validation_failed` kèm JSON pointer, 429 khi quá 60 request mỗi phút mỗi actor (hai route dùng chung ngân sách), 503 khi quá giờ hoặc bận.

## 2. Quy tắc phân quyền

1. **Mọi truy vấn chạy cho actor trong ctx.** Không có actor (job, hook lúc khởi động) thì bị từ chối. Plugin truy vấn thay mặt người dùng của request; không có người đọc "hệ thống" cho dataset.
2. Registry kiểm **tất cả** `Permissions` trước khi provider chạy: trên toàn hệ thống, hoặc với dataset `Scoped` thì phải có trên ít nhất một scope. `GET /datasets` chỉ liệt kê dataset đạt phép kiểm này.
3. Provider `Scoped` **phải** tự thu hẹp dòng theo scope của người xem (`Authz.ScopeFilter`); dòng không có scope chỉ dành cho người có quyền toàn hệ thống. Registry không thể biết dòng nào thuộc scope nào. `core.audit_daily` làm việc này cho `audit:read`: kiểm toán viên theo scope chỉ đếm sự kiện thuộc scope của mình, và nhóm ít hơn 5 sự kiện bị bỏ đi (`dataset.Source.MinCount`, SQL `HAVING count(*) >= n`); người có quyền toàn hệ thống thấy mọi nhóm. Ngưỡng áp cho từng nhóm: nó giấu các sự kiện đơn lẻ trong một kết quả, không ngăn được ai đó so tổng của hai truy vấn chồng nhau.
4. **Chỉ dữ liệu tổng hợp.** Registry từ chối kết quả có cột khác với cột đã yêu cầu, nên provider không thể thêm cột e-mail. Đừng bao giờ khai báo dimension nhận diện được một người (id người dùng, e-mail, tên, IP); dimension có rất ít dòng mỗi nhóm cũng lộ danh tính như dòng gốc.
5. **Kết quả theo từng dòng** (mỗi đối tượng một dòng) chỉ có khi spec đặt `RowLevelPermission`, một permission *mạnh hơn* (và không nằm trong) `Permissions`, có trên toàn hệ thống, và truy vấn đặt `is_row_level`. Không bao giờ cache; vẫn không được có secret. Cột cũng được kiểm ở đây: mỗi cột phải là dimension hoặc metric đã khai báo với đúng kiểu, nếu không truy vấn hỏng với 500.
6. **Cổng plugin:** dataset của plugin đã tắt, failed hoặc đang chờ duyệt biến mất khỏi catalog và trả 404.
7. **Cache:** kết quả được dùng lại trong 15 giây cho *cùng actor và cùng truy vấn đã chuẩn hoá*, và chỉ khi actor có mọi permission trên toàn hệ thống (kết quả không thể phụ thuộc scope). Phép kiểm quyền chạy ở mọi lời gọi trước khi tới cache, nên actor bị thu hồi quyền bị từ chối ngay; chỉ con số mới có thể cũ tối đa 15 giây. Dataset theo từng dòng và dataset `NoCache` không bao giờ được cache. Cache nằm trong bộ nhớ từng tiến trình, tối đa 512 mục.
8. Giới hạn: đồng thời 2 truy vấn dataset mỗi actor và 8 mỗi tiến trình (phần còn lại chờ tới hết timeout của mình rồi nhận 503), 60 request HTTP mỗi phút mỗi actor trên `/datasets` và `:query`, timeout trong spec cho mỗi truy vấn, và pool của chính provider (dataset của plugin chạy trên role và pool của plugin, dưới `statement_timeout` của nó).

### Trần trên toàn cụm

Các giới hạn ở quy tắc 8 tính **theo pod**, giống pool DB; không có gì phối hợp chúng giữa các pod:

| | Mỗi pod | Cả triển khai (`R` pod) | 10 pod |
|---|---|---|---|
| Truy vấn dataset đồng thời | 8 (`MaxConcurrent`) | 8 x R | 80 |
| Của một actor | 2 (`MaxPerActor`) | tới 2 x R, nếu request của họ tới mọi pod | 20 |
| Request HTTP của một actor trên `/datasets` | - | 60/phút với `limits.rate_limit_store: redis` (mặc định) hoặc `postgres`; 60 x R với `memory` | 60/phút |

Còn hai điều nữa giới hạn tải. Mỗi truy vấn kết thúc ở timeout của dataset (mặc định 5 giây, tối đa 15 giây). Dataset của core chạy trên pool core, nên mỗi pod có nhiều nhất `min(8, db.max_conns)` truy vấn tới Postgres, nằm trong ngân sách kết nối được kiểm lúc khởi động; với `db.max_conns: 10` mặc định, đó có thể là 8 trong 10 kết nối của pod. Dataset của plugin bị giới hạn bởi pool của plugin. Mức 60/phút cũng tính cả việc chạy và xem trước dashboard đã lưu (tới 12 nguồn), nên truy vấn dashboard dùng chung giới hạn theo actor và giới hạn đồng thời của dataset.

Khi 8 x R truy vấn tổng hợp là quá nhiều cho primary, các lựa chọn từ rẻ nhất là (chưa có cái nào được làm sẵn):

1. **Cho cấu hình trần theo pod** và suy ra từ tổng của cả triển khai: `max(2, total / db.expected_replicas)`. Không cần phối hợp hay dependency mới, nhưng năng lực bị bỏ phí khi tải dồn vào một pod, và với sàn 2 mỗi pod thì `R` lớn vẫn vượt tổng.
2. **Để Postgres áp tổng**: một role đăng nhập chỉ đọc và một pool nhỏ riêng cho dataset core, với `CONNECTION LIMIT` trên role. Đây là trần cứng, và dataset thôi tranh pool core. Tốn thêm một role, một secret và một pool; truy vấn vượt giới hạn phải được ánh xạ sang 503.
3. **Một read replica** cho pool đó (mục 6): bỏ hẳn tải khỏi primary thay vì chặn trần.
4. **Slot trong Postgres** (bảng lease với `FOR UPDATE SKIP LOCKED`, hoặc advisory lock): tổng và trần theo actor đều chính xác, đổi lại một lượt đi về nữa mỗi truy vấn, lease hết hạn sau khi crash, và nếu dùng advisory lock theo phiên thì không dùng được pooling theo giao dịch.

Trong lúc chưa có, hãy giảm tải bằng cách dùng ít pod hơn cho cùng năng lực, hoặc dùng bảng dựng từ sự kiện (mục 5).

## 3. Dataset của core và các view thống kê

| Dataset | Permission | Dimension | Nguồn |
|---|---|---|---|
| `core.users_by_status` | `user:manage` | status | `core.users` |
| `core.logins_daily` | `audit:read` (toàn hệ thống) | day, result (success/failure) | `core.audit_events` (`auth.login`, `sso.login`, `auth.login_failed`) |
| `core.audit_daily` | `audit:read` (theo scope) | day, module, action, result | `core.audit_events` |
| `core.jobs` | `system:manage` | state, kind | `core.jobs` |
| `core.plugins` | `system:manage` | state | `core.plugins` |

Cùng các số đếm đó có ở dạng view `core_api.stats_*` (migration 202612231100, 202612231101) cho **role plugin**: `stats_users_by_status`, `stats_logins_daily`, `stats_audit_daily`, `stats_jobs`, `stats_plugins`, mỗi view một mục `capabilities.core_read`. View cho thấy mọi scope: duyệt một view nghĩa là code của plugin thấy các số đó bất kể người xem là ai. `stats_audit_daily` là `(day, module, action, result, n)`: không có cột scope, nên plugin không thể theo dõi hoạt động của một khách hàng qua nó. Với mọi thứ hiển thị cho người xem, hãy ưu tiên `datasets_read` + `Deps.Datasets`.

### Toàn cục hay theo actor

Mọi view `core_api.stats_*` là thống kê **toàn cục**: không có actor, không có cột scope và đếm mọi module. Duyệt một view là quyết định ở mức hệ thống về code của plugin, giống như cấp một permission toàn hệ thống. Con số phụ thuộc vào người xem (**theo actor**: permission, scope, giấu nhóm nhỏ) chỉ có ở dạng dataset.

| View | Tương đương toàn cục cho code plugin | Tương đương theo actor (người xem) | Quyết định |
|---|---|---|---|
| `stats_users_by_status` | chính view | `core.users_by_status` (`user:manage`) | giữ: tổng hợp toàn bộ, view tốn bằng bảng gốc (cùng Index Only Scan, 58 so với 44 buffer; 19 so với 15 ms p50) |
| `stats_logins_daily` | `stats_logins_range(p_from, p_to)` | `core.logins_daily` (`audit:read`, toàn hệ thống) | đã có bản thay: qua view không loại được partition (17/17 partition, 789 ms p50; hàm 56 ms); dự kiến ngừng dùng |
| `stats_audit_daily` | `stats_audit_range(p_from, p_to)` | `core.audit_daily` (`audit:read`, theo scope, bỏ nhóm < 5 với người có quyền theo scope) | đã có bản thay: qua view không loại được partition (17/17 partition, 646 ms p50; hàm 96 ms); dự kiến ngừng dùng |
| `stats_jobs` | chính view | `core.jobs` (`system:manage`) | giữ: tổng hợp toàn bộ một bảng ghi nhiều, view = bảng gốc (cùng Seq Scan + HashAggregate, 1154 so với 1140 buffer; 51 so với 42 ms p50, 35 so với 38 ở lần đo trước); lọc theo khoảng sẽ cần một index trên `core.jobs` mà mọi lần đổi trạng thái phải trả giá |
| `stats_plugins` | chính view | `core.plugins` (`system:manage`) | giữ: khoảng chục dòng; chi phí duy nhất là cổng `core.plugin_may_read` (2.0 so với 0.6 ms p50) |

Benchmark: `tools/core-api-bench` Standard (50 nghìn người dùng, 1 triệu sự kiện audit trên 12 partition tháng, 50 nghìn job), `baselines/standard/summary.md` (trước) và `baselines/standard-pr09/summary.md` (sau).

### Hàm theo khoảng (migration 202612271100)

Benchmark, Standard, 30 ngày, cùng một lượt chạy (`baselines/standard-pr09`, p50 / p95 ms, số partition audit đã đọc):

| Truy vấn | Trước: view | Sau: hàm | Bảng gốc (`ref.*`) |
|---|---|---|---|
| audit, 30 ngày | `stats_audit_daily` 646 / 997, 17/17 | `stats_audit_range` 96 / 182, 2/17 | 118 / 145, 2/17 |
| đăng nhập, 30 ngày | `stats_logins_daily` 789 / 923, 17/17 | `stats_logins_range` 56 / 82, 2/17 | 49 / 62 |
| audit, 366 ngày (mức tối đa) | - | 1562 / 2115, 13/17 | 876 / 1066, 13/17 |

EXPLAIN của một lời gọi hàm chỉ là Function Scan; kế hoạch bên trong (`baselines/standard-pr09/inner/`, `auto_explain.log_nested_statements` dưới role plugin) chỉ đọc `audit_events_2026_11` và `audit_events_2026_12`: partition được loại lúc lập kế hoạch với custom plan, và lúc executor khởi động với generic plan (`plan_cache_mode = force_generic_plan`: Append "Subplans Removed": 15). Shared buffer 2979 (hàm) so với 2945 (bảng gốc) và 22936 (view). Truy vấn bên trong hàm chạy không có worker song song (bảng gốc dùng Gather), nên mức tối đa 366 ngày tốn gấp 1,8 lần bảng gốc; nó vẫn bị chặn bởi trần của khoảng.

```sql
SELECT day, module, action, result, n FROM core_api.stats_audit_range(DATE '2026-11-18', DATE '2026-12-18');
SELECT day, result, n                FROM core_api.stats_logins_range(DATE '2026-11-18', DATE '2026-12-18');
```

- **Capability**: chính là view mà mỗi hàm thay thế. `EXECUTE` chỉ được cấp khi `core_read` đã cấp phát chứa `stats_audit_daily` / `stats_logins_daily` và phê duyệt bao phủ nó (`grant: capability`, `capability: core_read:<view>` trong `contracts/core-api/catalog.yaml`); plugin đang có view không cần duyệt lại và hash duyệt không đổi. Bên trong có `core.plugin_caller()` và `core.plugin_may_read('<view>')` (đã duyệt, plugin đang bật và hoạt động), nếu không là 42501. Role core bị từ chối: core dùng dataset.
- **Khoảng**: ngày UTC, `[p_from, p_to)`, bắt buộc cả hai, `p_from < p_to`, tối đa 366 ngày (nếu không là 22023). `occurred_at` gốc được lọc trước khi nhóm, nên chỉ các partition trong khoảng được đọc; không có cách nào xin toàn bộ lịch sử. Khoảng mặc định (30 ngày) thuộc về SDK, không thuộc SQL.
- **Cột**: đúng bằng cột của view. Không có cột scope, actor hay target.
- **Riêng tư**: `stats_audit_range` bỏ nhóm ít hơn 5 sự kiện (`reporting.AuditMinCount`): role plugin không phải actor, và người xem kết quả của plugin có thể có ít quyền hơn `audit:read` toàn hệ thống, trường hợp duy nhất mà `core.audit_daily` hiện nhóm nhỏ. Như vậy chặt hơn `stats_audit_daily`, view vẫn giữ mọi nhóm và không đổi trong thời gian chuyển tiếp. Một nhóm là `(day, module, action, result)` bất kể khoảng nào, nên các khoảng chồng nhau trả cùng giá trị cho cùng nhóm và không thể trừ cho nhau để lộ nhóm đã giấu. Tên module và action của mọi module vẫn thấy được, như trong view (không mở rộng thêm). `stats_logins_range` giữ mọi nhóm, giống `core.logins_daily` (chỉ có ngày và success/failure).
- **Trần số nhóm**: `stats_audit_range` từ chối khi quá 50000 nhóm (54000, "query a shorter range") thay vì trả kết quả bị cắt; 50000 tương đương khoảng 136 tổ hợp (module, action, result) mỗi ngày trong 366 ngày (benchmark Standard có 27). `stats_logins_range` có tối đa 732 nhóm.
- **Vòng đời**: `experimental` cho tới khi lớp bọc SDK đã dùng chúng; sau đó là `stable` (quy tắc tương thích cho phép).

### Plugin cần thống kê hệ thống mà không có actor

Hiện không plugin nào trong repository đọc view `stats_*` (chỉ có test). Khi có plugin cần:

1. Số liệu hiển thị cho người xem: `capabilities.datasets_read` + `Deps.Datasets` với actor của request (`core.audit_daily`, `core.logins_daily`, ...). Permission, scope và quy tắc nhóm nhỏ áp theo từng người xem.
2. Code không có người xem (job, phép tính lưu vào bảng riêng của plugin): các hàm theo khoảng ở trên, với capability `core_read` của view, hoặc ba view được giữ lại (`stats_users_by_status`, `stats_jobs`, `stats_plugins`).
3. Số liệu của chính plugin: SQL trên schema của mình.

Go: `Deps.CoreStats` (`AuditRange` / `LoginsRange`, mặc định 30 ngày, dòng có kiểu; chỉ plugin cô lập): xem [core-api/directory.md](core-api/directory.md), mục "SDK Go".

### Kế hoạch ngừng dùng stats_audit_daily và stats_logins_daily

- **Nơi đang dùng**: trong repository không có (`grep stats_`: chỉ có test). Ở ngoài, nơi dùng là mọi manifest có `capabilities.core_read` liệt kê view: xem `core.plugin_grants.core_read` của bản cài.
- **Cách chuyển** (không cần duyệt lại): `SELECT ... FROM core_api.stats_audit_daily WHERE day >= $1` thành `SELECT ... FROM core_api.stats_audit_range($1, $2)` (nay bắt buộc có cận trên, tối đa 366 ngày; nhóm ít hơn 5 sự kiện không còn được trả về). `stats_logins_daily` -> `stats_logins_range`, cùng dữ liệu.
- **Lịch trình** (ít nhất hai phiên bản minor):
  1. bản này: hàm `experimental`, view `stable`, phần tóm tắt trong catalog ghi "superseded by";
  2. minor kế tiếp: hàm `stable`; view `lifecycle: {status: deprecated, replacement: stats_*_range}`; `webkit-plugin check` cảnh báo với hai mục `core_read` này;
  3. chỉ xoá sau bước 2 ít nhất hai phiên bản minor, và chỉ khi không còn manifest đã duyệt nào khai báo chúng.
- **Điểm còn mở**: các hàm được cấp quyền qua tên `core_read` của view. Xoá view cũng xoá tên đó khỏi catalog (và `module.PluginManifest.Validate` sẽ từ chối nó), nên khi xoá phải giữ tên làm capability không có view, hoặc chuyển hàm sang capability riêng kèm một migration cho phê duyệt. Giữ hai view ở trạng thái deprecated (không tốn gì nếu không ai truy vấn) là lựa chọn rẻ hơn.
- **Quay lui**: down migration xoá hai hàm và khôi phục ánh xạ quyền; các view chưa từng thay đổi, nên plugin còn đọc chúng không bị ảnh hưởng.

Hiệu năng (EXPLAIN trên 50 nghìn người dùng / 224 nghìn sự kiện audit trong một tháng / 50 nghìn job; `tools/perf/explain_reporting.sql`, chạy `PERF_SQL=tools/perf/explain_reporting.sql tools/perf/explain.sh <label>`):

| Truy vấn | Trước | Sau | Thay đổi |
|---|---|---|---|
| audit_daily, 30 ngày, toàn cục | 519 ms, external sort trên đĩa | 177 ms, hash aggregate | `CREATE STATISTICS core.audit_events_daily_stats` (day, module, action) + nhóm trên ngày gốc |
| audit_daily, theo scope (3 khách hàng) | 215 ms, quét cả index | 0.3 ms | điều kiện trên `scope_module` (cột đầu của `audit_events_scope`) |
| logins_daily, 30 ngày | 2.4 ms | 1.0 ms | index `audit_events_action` |
| job theo state/kind | 89 ms | 66 ms | không thêm index: `core.jobs` ghi nhiều; index trên (status, name) cho 19 ms nhưng mọi lần đổi trạng thái phải trả giá |

## 4. View xuất ra (`plugin_read`, hợp đồng §R.4)

Cơ chế cấp quyền nằm ở §R.4 của plugin-contract.md. Phần việc của bên xuất:

1. Khai báo `capabilities.exports: [resources_summary]`.
2. Tạo view trong một migration, ở schema `<id>_api`, trên các bảng của chính plugin, đã tổng hợp và không có cột nhận diện. View thuộc role plugin nên đọc bằng quyền của bên xuất:

   ```sql
   CREATE VIEW inventory_api.resources_summary WITH (security_barrier) AS
       SELECT r.kind, r.status, COALESCE(r.labels->>'env', '') AS env, r.scope_id, count(*)::bigint AS n
       FROM inventory.resources r GROUP BY 1, 2, 3, 4;
   ```

   Giữ một cột scope khi dữ liệu có scope, để bên đọc thu hẹp được theo scope của người xem.
3. Bên đọc khai báo `requires: [inventory]` và `plugin_read: [inventory.resources_summary]`, rồi select từ `inventory_api.resources_summary` (ghi đủ schema). Nó chỉ có `USAGE` trên `inventory_api` khi cả hai đang bật.
4. View là một hợp đồng: mở rộng bằng cột mới hoặc view mới; không bao giờ xoá hay đổi tên cột tại chỗ.

Bản cài dạng module thường (app.Use, test) chạy cùng migration: `migrations.Up` tạo `<id>_api` khi có migration nêu tên nó.

## 5. Bảng dựng từ sự kiện

Khi dataset quá chậm ở khối lượng production, hãy giữ một bảng tổng hợp trong schema của module, được cập nhật bởi một subscription sự kiện idempotent (`Module.Events`, giao at-least-once) hoặc một job định kỳ, khoá theo nhóm (`day, kind, scope_id`) với `INSERT ... ON CONFLICT DO UPDATE SET n = n + 1`, và bỏ trùng theo id sự kiện. Phục vụ bảng qua một DatasetProvider: quy tắc phân quyền giữ nguyên, chỉ nguồn thay đổi. Khi định nghĩa thay đổi, dựng lại bảng từ bảng gốc bằng một job.

## 6. Công cụ BI và read replica

- **Đừng bao giờ trỏ công cụ BI vào primary** bằng role ứng dụng. Hãy cấp cho BI một read replica và một role đăng nhập riêng chỉ có `SELECT` trên các view `core_api.stats_*` và `<plugin>_api` (không bao giờ là `core.*`, nơi chứa PII và chuỗi audit). Role đó bỏ qua phân quyền theo người xem, nên ai xem được dashboard BI là do công cụ BI quyết định: hãy coi việc cấp quyền này như cấp `audit:read` toàn hệ thống.
- Với số liệu theo người xem ở ngoài ứng dụng, gọi `POST /datasets/{id}:query` bằng API token của chính người xem (service account có quyền theo các role binding của nó, kể cả scope).
- Hiện dataset chạy trên pool primary. Pool replica cho provider là một thay đổi khi triển khai (một pool thứ hai) và giữ nguyên hợp đồng: provider chỉ đọc, nên có thể chuyển sang replica khi chấp nhận trễ vài giây, điều mà cache 15 giây vốn đã giả định.
- Báo cáo nặng hoặc khoảng thời gian dài thuộc về bảng dựng từ sự kiện (§5) hoặc replica, không bao giờ là tăng timeout của dataset.

## 7. Dashboard của core

Định nghĩa đã lưu (tối đa 12 nguồn gồm dataset + truy vấn, biểu đồ `table|bar|line|area|donut|kpi`, có thể kèm `range_days`) nằm trong `core.reports`, chỉ được chạy qua `Deps.Datasets` với tư cách người xem; kết quả không bao giờ được lưu. Dashboard dựng sẵn *Tổng quan: người dùng và tài nguyên* ghép `core.users_by_status` với `inventory.resources`: admin thấy cả hai; người dùng có `resource:read` trên một khách hàng thấy tài nguyên của khách hàng đó và nhận `permission_denied` (`user:manage`) cho nguồn người dùng. Trang này là một chunk nạp lười với biểu đồ SVG nhỏ (không thư viện biểu đồ, một tông màu, hiện giá trị khi hover/focus), có dạng bảng cho mọi biểu đồ và chuỗi vi/en. Bản cài cũ được chuyển định nghĩa đã lưu từ `reports.reports` sang `core.reports`; role plugin cũ bị khoá sau khi chép. Các đường dẫn API `/reports` giữ nguyên.

**Kỳ trước.** Nguồn của dataset theo thời gian có thể đặt `has_previous_period`: lượt chạy truy vấn thêm khoảng cùng độ dài ngay trước khoảng hiện tại và trả về trong `previous` (`start_at`, `end_at`, `columns`, `rows`), bên cạnh `start_at`/`end_at` hiện tại. Đây là truy vấn dataset thứ hai, dưới cùng giới hạn theo actor; nếu hỏng thì chỉ mất `previous`. Đặt `has_previous_period` trên dataset không có `time_dimension` là 422.

**Bộ lọc dashboard.** `GET /reports/{id}/results?filter=<field>:<value>` (lặp lại được; nhiều giá trị của một field thành `in`) và `filters` trong body của `POST /reports:preview` thu hẹp mọi nguồn có dataset khai báo filter cùng tên với toán tử được phép. Các nguồn khác chạy như cũ và ghi field đó trong `ignored_filters` để giao diện đánh dấu. Giá trị đi qua phép kiểm của chính dataset (giá trị bị từ chối là `validation_failed` của nguồn đó); field mà không nguồn nào nhìn thấy được nhận là 422. Bộ lọc chỉ thu hẹp: chúng được thêm vào truy vấn đã lưu, không bao giờ thay thế nó.

## 8. Đưa một module nghiệp vụ lên báo cáo

Khi module cần báo cáo, hãy cung cấp một dataset tổng hợp; đừng để plugin báo cáo đọc bảng của module. Như vậy module chịu trách nhiệm về dữ liệu của mình, còn provider chịu trách nhiệm về phân quyền và chi phí truy vấn.

1. **Chọn người xem và scope trước.** Nêu permission mà người xem cần, quyết định họ được truy vấn scope nào, và chỉ đưa vào các dimension và metric an toàn để tổng hợp. Đừng đưa ra định danh hay SQL tuỳ ý.
2. **Khai báo capability dataset.** Đăng ký provider trong `Extensions.Datasets`, khai báo mục `capabilities.datasets` tương ứng, và cung cấp một `DatasetSpec` có nhãn theo ngôn ngữ cùng dimension, metric, filter, số dòng và timeout có giới hạn. Coi id của capability và hash của nó là hợp đồng phát hành.
3. **Áp phân quyền của người xem trong provider.** Dùng `Authz.ScopeFilter` của người xem và các hàm truy vấn `dataset.Run`; đừng bao giờ dùng role database toàn hệ thống để trả lời request của một người xem. Chỉ trả về dòng đã nhóm và tôn trọng khoảng cùng giới hạn dòng được yêu cầu.
4. **Test ranh giới.** Bao phủ người xem có quyền, người xem thiếu permission, hai người xem khác scope, kết quả rỗng, số dòng tối đa và hết giờ. Thêm một test chứng minh không cột nhận diện nào rời khỏi provider. Chạy `make plugin-sync` và các phép kiểm API, capability, i18n, ngân sách trước khi merge.
5. **Dùng dashboard của core.** Trình dựng dashboard tự tìm mọi dataset có phân trang và hiện các field theo ngôn ngữ. Báo cáo đã lưu chỉ chứa định nghĩa truy vấn; mỗi nguồn chạy với tư cách người xem hiện tại. Biểu đồ chọn được nhiều metric, dạng bảng luôn có, và CSV chỉ xuất các dòng đã trả cho người xem đó. Thông báo kết quả bị cắt nghĩa là đã chạm giới hạn dòng của dataset; CSV không vượt qua giới hạn đó.

Một báo cáo đã lưu có tối đa 12 nguồn. Mỗi lúc có hai nguồn được truy vấn và mỗi dataset có thể mất tới 15 giây, nên báo cáo 12 nguồn có thể gần 90 giây trong trường hợp xấu nhất. Danh sách báo cáo đã lưu có trần 500. Hãy giữ dashboard ở vài phép tổng hợp có giới hạn; chuyển phân tích nặng hoặc khoảng dài sang bảng tổng hợp hoặc read replica (§5–6), thay vì nâng giới hạn của từng truy vấn.
