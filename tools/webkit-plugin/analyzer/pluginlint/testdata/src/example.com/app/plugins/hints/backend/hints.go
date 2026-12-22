// Package backend: PR-13 performance hints (warnings) and webkit:allow comments.
package backend

import (
	"context"
	"github.com/jackc/pgx/v5/pgxpool"
	"os"

	"github.com/hieunyit/webkit/go/module"
)

type M struct{ d module.Deps }

// Before PR-13 none of these lookups was reported; they are now warnings (never errors).
func (m *M) Names(ctx context.Context, ids []module.ID) []string { // want Names:"queryHelper"
	var out []string
	for _, id := range ids {
		u, _ := m.d.Directory.Users.Get(ctx, id) // want `\[warning\] module.DirectoryUsers.Get inside a loop: one query per iteration \(N\+1\); collect the ids and call module.LoadUsers .* \[perf/n-plus-one\]`
		out = append(out, u.Name)
		g, _ := m.d.Directory.Groups.Get(ctx, id) // want `\[warning\] module.DirectoryGroups.Get inside a loop.*LoadGroups.*\[perf/n-plus-one\]`
		out = append(out, g.Name)
	}
	for i := 0; i < len(ids); i++ {
		func() {
			ok, _ := m.d.Directory.Memberships.HasMember(ctx, ids[0], ids[i]) // want `\[warning\] module.DirectoryMemberships.HasMember inside a loop.*MembersPage.*\[perf/n-plus-one\]`
			_ = ok
		}()
		u, _ := m.d.Users.Get(ctx, ids[i]) // want `\[warning\] module.UserReader.Get inside a loop.*Deps.Users.GetMany.*\[perf/n-plus-one\]`
		_ = u
	}
	return out
}

// The batch forms and a single lookup outside a loop are clean.
func (m *M) Batch(ctx context.Context, ids []module.ID) { // want Batch:"queryHelper"
	users, _ := module.LoadUsers(ctx, m.d.Directory.Users, ids)
	for _, id := range ids {
		_ = users[id]
	}
	_, _ = m.d.Directory.Users.Get(ctx, ids[0])
	for range ids {
		_, _ = m.d.Directory.Users.GetMany(ctx, ids)
	}
}

// A hint silenced with a rule id and a reason is still reported, as "suppressed".
func (m *M) Allowed(ctx context.Context, ids []module.ID) { // want Allowed:"queryHelper"
	for _, id := range ids[:3] {
		//webkit:allow perf/n-plus-one at most three ids, bounded by the slice above
		_, _ = m.d.Directory.Users.Get(ctx, id) // want `\[suppressed\] module.DirectoryUsers.Get inside a loop.*\[perf/n-plus-one\]: at most three ids, bounded by the slice above`
		_, _ = m.d.Users.Get(ctx, id)           //webkit:allow perf/n-plus-one same line form // want `\[suppressed\] module.UserReader.Get inside a loop.*: same line form`
	}
}

// A security rule cannot be suppressed: the allow comment is itself an error and the finding stays.
func (m *M) NotSuppressible() string {
	//webkit:allow webkitplugin the reviewer said so // want `webkit:allow webkitplugin cannot be used: only the warning hints \(perf/n-plus-one, policy/unused-suppression, workspace/prefer-deps-workspace\) can be suppressed`
	return os.Getenv("HOME") // want `os.Getenv is forbidden in plugins: read secrets with Deps.Secrets.Get`
}

func (m *M) Malformed(ctx context.Context, ids []module.ID) { // want Malformed:"queryHelper"
	for _, id := range ids {
		//webkit:allow perf/n-plus-one // want `webkit:allow needs a rule id and a reason`
		_, _ = m.d.Directory.Users.Get(ctx, id) // want `\[warning\] module.DirectoryUsers.Get inside a loop`
	}
	//webkit:allow perf/n-plus-one nothing to silence here // want `\[warning\] webkit:allow perf/n-plus-one suppresses nothing on this line or the next: remove it \[policy/unused-suppression\]`
	_ = ids
}

func DirectQueries(ctx context.Context, pool *pgxpool.Pool, ids []module.ID) { // want DirectQueries:"queryHelper"
	_, _ = pool.Query(ctx, "SELECT id FROM widgets WHERE id = ANY($1)", ids)
	for _, id := range ids {
		_ = widgetName(ctx, pool, id)                                        // want `\[warning\] widgetName inside a loop calls a helper containing a database lookup`
		_ = pool.QueryRow(ctx, "SELECT name FROM widgets WHERE id = $1", id) // want `\[warning\].*QueryRow inside a loop may issue one database query per iteration.*\[perf/n-plus-one\]`
		//webkit:allow perf/n-plus-one fixed bound of one iteration per unique fixture id
		_, _ = pool.Query(ctx, "SELECT badge FROM fixtures WHERE id = $1", id) // want `\[suppressed\].*Query inside a loop.*fixed bound`
	}
}
