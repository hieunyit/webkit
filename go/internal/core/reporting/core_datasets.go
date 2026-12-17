package reporting

import (
	"context"
	"fmt"

	"github.com/google/uuid"

	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/dataset"
)

// The core datasets (R2). Each has the counts of its core_api.stats_* view (granted to plugin roles through
// capabilities.core_read; no view exposes a scope) but queries the base table directly: the time range applies to the raw timestamp, so
// audit partitions are pruned and the (action, occurred_at) / (scope_*, occurred_at) indexes are used. None exposes
// a user id, e-mail, name, IP, user agent, actor or target.

func i18n(vi, en string) module.I18n { return module.I18n{"vi": vi, "en": en} }

var (
	countMetric = module.DatasetMetric{Name: "count", Label: i18n("Số lượng", "Count"), Type: module.DatasetInteger, Aggregation: module.AggCount}
	dayDim      = module.DatasetDimension{Name: "day", Label: i18n("Ngày", "Day"), Type: module.DatasetDate}
	resultVals  = []string{"success", "failure", "denied"}
	userStatus  = []string{"invited", "active", "locked", "disabled", "anonymized"}
	jobStates   = []string{"queued", "running", "succeeded", "failed", "cancelled"}
	plugStates  = []string{"enabled", "disabled", "failed", "tripped", "pending_approval", "missing"}

	// Display labels of the closed value sets (DatasetDimension.ValueLabels).
	resultLabels = map[string]module.I18n{
		"success": i18n("Thành công", "Success"), "failure": i18n("Thất bại", "Failure"), "denied": i18n("Từ chối", "Denied"),
	}
	userStatusLabels = map[string]module.I18n{
		"invited": i18n("Đã mời", "Invited"), "active": i18n("Hoạt động", "Active"), "locked": i18n("Bị khoá", "Locked"),
		"disabled": i18n("Vô hiệu hoá", "Disabled"), "anonymized": i18n("Đã ẩn danh", "Anonymized"),
	}
	jobStateLabels = map[string]module.I18n{
		"queued": i18n("Đang chờ", "Queued"), "running": i18n("Đang chạy", "Running"), "succeeded": i18n("Thành công", "Succeeded"),
		"failed": i18n("Thất bại", "Failed"), "cancelled": i18n("Đã huỷ", "Cancelled"),
	}
	plugStateLabels = map[string]module.I18n{
		"enabled": i18n("Đang bật", "Enabled"), "disabled": i18n("Đang tắt", "Disabled"), "tripped": i18n("Bị ngắt", "Tripped"),
		"pending_approval": i18n("Chờ duyệt", "Pending approval"), "missing": i18n("Không có trong bản build", "Missing"),
		"failed": i18n("Lỗi khởi động", "Failed to start"),
	}
)

// sqlDataset is a core dataset over the core pool.
type sqlDataset struct {
	svc  *Service
	spec module.DatasetSpec
	src  func(ctx context.Context) (dataset.Source, error)
}

func (d sqlDataset) Dataset() module.DatasetSpec { return d.spec }

func (d sqlDataset) Query(ctx context.Context, q module.DatasetQuery) (*module.DatasetResult, error) {
	if d.svc.DB == nil {
		return nil, fmt.Errorf("dataset %s: no database", d.spec.ID)
	}
	src, err := d.src(ctx)
	if err != nil {
		return nil, err
	}
	return dataset.Run(ctx, d.svc.DB, d.spec, q, src)
}

func static(src dataset.Source) func(context.Context) (dataset.Source, error) {
	return func(context.Context) (dataset.Source, error) { return src, nil }
}

func coreDatasets(svc *Service) []module.DatasetProvider {
	usersBy := sqlDataset{svc: svc, spec: module.DatasetSpec{
		ID: "core.users_by_status", Title: i18n("Người dùng theo trạng thái", "Users by status"),
		Description: i18n("Số tài khoản theo trạng thái (không có dữ liệu cá nhân).", "Number of accounts per status (no personal data)."),
		Metrics:     []module.DatasetMetric{countMetric},
		Dimensions:  []module.DatasetDimension{{Name: "status", Label: i18n("Trạng thái", "Status"), Type: module.DatasetString, Values: userStatus, ValueLabels: userStatusLabels}},
		Filters:     []module.DatasetFilter{{Name: "status", Label: i18n("Trạng thái", "Status"), Type: module.DatasetString, Values: userStatus}},
		Permissions: []string{"user:manage"}, MaxRows: 10,
		DrillDown: &module.DatasetDrillDown{Path: "/admin/iam", Query: map[string]string{"tab": "users"},
			Params: []module.DatasetDrillParam{{Param: "status", Dimension: "status"}}},
	}, src: static(dataset.Source{
		From: "core.users u", Columns: map[string]string{"status": "u.status"}, Metrics: map[string]string{"count": "count(*)"},
	})}

	logins := sqlDataset{svc: svc, spec: module.DatasetSpec{
		ID: "core.logins_daily", Title: i18n("Đăng nhập theo ngày", "Logins per day"),
		Description: i18n("Số lần đăng nhập thành công và thất bại mỗi ngày (UTC).", "Successful and failed sign-ins per UTC day."),
		Metrics:     []module.DatasetMetric{countMetric},
		Dimensions: []module.DatasetDimension{dayDim,
			{Name: "result", Label: i18n("Kết quả", "Result"), Type: module.DatasetString, Values: []string{"success", "failure"}, ValueLabels: resultLabels}},
		Filters:       []module.DatasetFilter{{Name: "result", Label: i18n("Kết quả", "Result"), Type: module.DatasetString, Values: []string{"success", "failure"}}},
		Permissions:   []string{"audit:read"},
		TimeDimension: "day", DefaultDays: 30, MaxDays: 366, MaxRows: 1000,
	}, src: static(dataset.Source{
		From:  "core.audit_events a",
		Where: []string{"a.action IN ('auth.login', 'sso.login', 'auth.login_failed')"},
		Columns: map[string]string{
			"day":    "(a.occurred_at AT TIME ZONE 'UTC')::date",
			"result": "CASE WHEN a.result = 'success' AND a.action <> 'auth.login_failed' THEN 'success' ELSE 'failure' END",
		},
		Metrics: map[string]string{"count": "count(*)"}, Time: "a.occurred_at",
	})}

	auditSpec := module.DatasetSpec{
		ID: "core.audit_daily", Title: i18n("Sự kiện audit theo ngày", "Audit events per day"),
		Description: i18n("Số sự kiện audit theo ngày, module, hành động và kết quả; người chỉ có audit:read theo phạm vi chỉ thấy phạm vi của mình.",
			"Audit events per day, module, action and result; scoped audit:read holders only see their scopes."),
		Metrics: []module.DatasetMetric{countMetric},
		Dimensions: []module.DatasetDimension{dayDim,
			{Name: "module", Label: i18n("Module", "Module"), Type: module.DatasetString},
			{Name: "action", Label: i18n("Hành động", "Action"), Type: module.DatasetString},
			{Name: "result", Label: i18n("Kết quả", "Result"), Type: module.DatasetString, Values: resultVals, ValueLabels: resultLabels}},
		Filters: []module.DatasetFilter{
			{Name: "module", Label: i18n("Module", "Module"), Type: module.DatasetString},
			{Name: "action", Label: i18n("Hành động", "Action"), Type: module.DatasetString},
			{Name: "result", Label: i18n("Kết quả", "Result"), Type: module.DatasetString, Values: resultVals}},
		Permissions: []string{"audit:read"}, Scoped: true,
		TimeDimension: "day", DefaultDays: 30, MaxDays: 366, MaxRows: 2000,
		DrillDown: &module.DatasetDrillDown{Path: "/admin/security", Query: map[string]string{"tab": "audit"},
			Params: []module.DatasetDrillParam{{Param: "module", Dimension: "module"}, {Param: "action", Dimension: "action"},
				{Param: "result", Dimension: "result"}, {Param: "from", Dimension: "day"}, {Param: "to", Dimension: "day"}},
			FromParam: "from", ToParam: "to"},
	}
	audit := sqlDataset{svc: svc, spec: auditSpec, src: svc.auditSource}

	jobs := sqlDataset{svc: svc, spec: module.DatasetSpec{
		ID: "core.jobs", Title: i18n("Job theo trạng thái và loại", "Jobs by state and kind"),
		Metrics: []module.DatasetMetric{countMetric},
		Dimensions: []module.DatasetDimension{
			{Name: "state", Label: i18n("Trạng thái", "State"), Type: module.DatasetString, Values: jobStates, ValueLabels: jobStateLabels},
			{Name: "kind", Label: i18n("Loại", "Kind"), Type: module.DatasetString}},
		Filters: []module.DatasetFilter{
			{Name: "state", Label: i18n("Trạng thái", "State"), Type: module.DatasetString, Values: jobStates},
			{Name: "kind", Label: i18n("Loại", "Kind"), Type: module.DatasetString}},
		Permissions: []string{"system:manage"}, MaxRows: 500,
		DrillDown: &module.DatasetDrillDown{Path: "/admin/system", Query: map[string]string{"tab": "jobs"},
			Params: []module.DatasetDrillParam{{Param: "jstatus", Dimension: "state"}, {Param: "jkind", Dimension: "kind"}}},
	}, src: static(dataset.Source{
		From: "core.jobs j", Columns: map[string]string{"state": "j.status", "kind": "j.name"}, Metrics: map[string]string{"count": "count(*)"},
	})}

	plugins := sqlDataset{svc: svc, spec: module.DatasetSpec{
		ID: "core.plugins", Title: i18n("Plugin theo trạng thái", "Plugins by state"),
		Metrics:     []module.DatasetMetric{countMetric},
		Dimensions:  []module.DatasetDimension{{Name: "state", Label: i18n("Trạng thái", "State"), Type: module.DatasetString, Values: plugStates, ValueLabels: plugStateLabels}},
		Filters:     []module.DatasetFilter{{Name: "state", Label: i18n("Trạng thái", "State"), Type: module.DatasetString, Values: plugStates}},
		Permissions: []string{"system:manage"}, MaxRows: 10,
		DrillDown: &module.DatasetDrillDown{Path: "/admin/system", Query: map[string]string{"tab": "plugins"},
			Params: []module.DatasetDrillParam{{Param: "pstate", Dimension: "state"}}},
	}, src: static(dataset.Source{
		From: "core.plugins p",
		Columns: map[string]string{"state": "CASE WHEN p.state IN ('failed', 'tripped', 'pending_approval', 'missing') THEN p.state " +
			"WHEN p.enabled THEN 'enabled' ELSE 'disabled' END"},
		Metrics: map[string]string{"count": "count(*)"},
	})}

	return []module.DatasetProvider{usersBy, logins, audit, jobs, plugins}
}

// AuditMinCount is the smallest bucket core.audit_daily shows to a scope-limited audit:read holder.
const AuditMinCount = 5

// auditSource narrows core.audit_events to the actor's audit:read scopes (AUD-06): no predicate for a system-wide
// holder, else (scope_kind, scope_id) in the scopes held per registered scope kind. Events without a scope are
// system-wide and only visible to a system-wide holder.
func (s *Service) auditSource(ctx context.Context) (dataset.Source, error) {
	src := dataset.Source{
		From: "core.audit_events a",
		Columns: map[string]string{
			"day": "(a.occurred_at AT TIME ZONE 'UTC')::date", "module": "a.module", "action": "a.action", "result": "a.result",
		},
		Metrics: map[string]string{"count": "count(*)"}, Time: "a.occurred_at",
	}
	if s.Authz.Check(ctx, "audit:read", nil) == nil {
		return src, nil
	}
	s.mu.RLock()
	kinds := append([]scopeKind(nil), s.scopes...)
	s.mu.RUnlock()
	// Not a system-wide holder (review R2-Low): buckets of fewer than AuditMinCount events are dropped, so a count of
	// 1 or 2 cannot single out one event of one customer.
	src.MinCount = AuditMinCount
	var ors []string
	for _, k := range kinds {
		set, err := s.Authz.ScopeFilter(ctx, "audit:read", k.kind)
		if err != nil {
			return src, err
		}
		if set.All {
			src.MinCount, src.Where, src.Args = 0, nil, nil
			return src, nil
		}
		if len(set.IDs) == 0 {
			continue
		}
		// scope_module leads the audit_events_scope index (scope_module, scope_kind, scope_id, occurred_at).
		src.Args = append(src.Args, k.module, k.kind, append([]uuid.UUID(nil), set.IDs...))
		n := len(src.Args)
		ors = append(ors, fmt.Sprintf("(a.scope_module = $%d AND a.scope_kind = $%d AND a.scope_id = ANY($%d))", n-2, n-1, n))
	}
	if len(ors) == 0 {
		src.Where = []string{"false"}
		return src, nil
	}
	where := ors[0]
	for _, o := range ors[1:] {
		where += " OR " + o
	}
	src.Where = []string{where}
	return src, nil
}
