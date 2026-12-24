package iam

import (
	"context"
	"net/http"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/hieunyit/webkit/go/internal/core/audit"
	"github.com/hieunyit/webkit/go/internal/core/iam/store"
	"github.com/hieunyit/webkit/go/internal/core/rbac"
	"github.com/hieunyit/webkit/go/internal/platform/besteffort"
	apierr "github.com/hieunyit/webkit/go/internal/platform/errors"
	"github.com/hieunyit/webkit/go/internal/platform/httpx"
	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/db"
)

// POST /users:batchInvite (IAM-02, spec 5.3: max 200, all-or-nothing)
func (s *Service) handleBatchInviteUsers(w http.ResponseWriter, r *http.Request) {
	actor, _ := module.ActorFrom(r.Context())
	var in struct {
		Items []inviteUserInput `json:"items"`
	}
	if err := decodeJSON(r, &in); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	if len(in.Items) == 0 || len(in.Items) > maxBatchInvite {
		httpx.Fail(w, r, apierr.Validation(apierr.Field("/items", "out_of_range", "Invite between 1 and 200 users")))
		return
	}
	// Per-item validation (incl. the H3 escalation check checkInviteGroups) is unchanged; the existence check is one
	// query for the whole batch (P3b, was one UserEmailExists per item). Errors keep their per-item order.
	lk, err := s.newInviteLookup(r.Context(), in.Items)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	perItem := make([][]apierr.FieldError, len(in.Items))
	seenEmails := map[string]bool{}
	emails := make([]string, 0, len(in.Items))
	for i := range in.Items {
		fe, err := s.validateInviteInput(r.Context(), lk, "/items/"+itoa(i), &in.Items[i])
		if err != nil {
			httpx.Fail(w, r, err)
			return
		}
		if e := in.Items[i].Email; e != "" {
			if seenEmails[e] {
				fe = append(fe, apierr.Field("/items/"+itoa(i)+"/email", "duplicate", "Duplicate email in the batch"))
			}
			seenEmails[e] = true
			emails = append(emails, e)
		}
		perItem[i] = fe
	}
	existing, err := s.existingEmails(r.Context(), emails)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	var allFE []apierr.FieldError
	for i, fe := range perItem {
		if e := in.Items[i].Email; e != "" && existing[e] != uuid.Nil {
			fe = append(fe, apierr.Field("/items/"+itoa(i)+"/email", "duplicate", "Email already exists"))
		}
		allFE = append(allFE, fe...)
	}
	if len(allFE) > 0 {
		httpx.Fail(w, r, apierr.Validation(allFE...))
		return
	}

	var ids []uuid.UUID
	var toks []string
	err = s.withTx(r.Context(), func(tx pgx.Tx) error { // all-or-nothing (spec 5.3)
		var e error
		ids, toks, e = s.insertInvitedUsersTx(r.Context(), tx, actor, in.Items)
		return e
	})
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	failed := 0
	for i := range ids {
		if s.mailLink(r.Context(), besteffort.OpInviteMail, ids[i], in.Items[i].Email, "auth.invitation", "/invite", toks[i]) {
			failed++
		}
	}
	if failed > 0 && s.Log != nil {
		s.Log.Warn("invitation mail not queued for part of the batch", "count", failed, "total", len(ids))
	}
	users := make([]UserView, 0, len(ids))
	if rows, err := store.New(s.DB).ListUserViewsByIDs(r.Context(), ids); err == nil {
		byID := make(map[uuid.UUID]UserView, len(rows))
		for _, r := range rows {
			byID[r.ID] = UserView{ID: r.ID, Email: r.Email, Name: r.Name, Locale: r.Locale, Status: r.Status, IsMFAEnrolled: r.IsMfaEnrolled,
				DisableAt: r.DisableAt, LastLoginAt: r.LastLoginAt, Version: r.Version, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt}
		}
		for _, id := range ids { // request order
			if u, ok := byID[id]; ok {
				users = append(users, u)
			}
		}
	}
	httpx.Created(w, "/api/v1/users", map[string]any{"items": users})
}

// existingEmails maps each of emails that already belongs to a user to that user's id (one query, P3b).
func (s *Service) existingEmails(ctx context.Context, emails []string) (map[string]uuid.UUID, error) {
	out := map[string]uuid.UUID{}
	if len(emails) == 0 {
		return out, nil
	}
	rows, err := store.New(s.DB).UsersByEmails(ctx, emails)
	if err != nil {
		return nil, err
	}
	for _, r := range rows {
		out[strings.ToLower(r.Email)] = r.ID
	}
	return out, nil
}

// insertInvitedUsersTx is insertInvitedUserTx for a validated batch (P3b): one multi-row INSERT for the users, one for
// the group memberships, one pgx batch for the role bindings and one INSERT for the invitations; the audit event stays
// one per user (each is a link of the audit hash chain). Returns ids and invitation tokens in item order.
func (s *Service) insertInvitedUsersTx(ctx context.Context, tx pgx.Tx, actor module.Actor, items []inviteUserInput) ([]uuid.UUID, []string, error) {
	q := store.New(tx)
	n := len(items)
	users := store.InsertInvitedUsersParams{Ids: make([]uuid.UUID, n), Emails: make([]string, n), Names: make([]string, n),
		Locales: make([]string, n), Supers: make([]bool, n)}
	roleCodes := map[uuid.UUID]string{}
	for i, in := range items {
		users.Ids[i], users.Emails[i], users.Names[i], users.Locales[i] = newID(), in.Email, in.Name, in.Locale
		for _, rb := range in.RoleBindings {
			code, ok := roleCodes[rb.RoleID]
			if !ok {
				var err error
				code, err = q.GetRoleCode(ctx, rb.RoleID)
				if err != nil && !db.IsNoRows(err) {
					return nil, nil, err
				}
				roleCodes[rb.RoleID] = code
			}
			if code == rbac.RoleSuperAdmin {
				users.Supers[i] = true
			}
		}
	}
	if err := q.InsertInvitedUsers(ctx, users); err != nil {
		if db.IsUniqueViolation(err) {
			// EXT W6: tx is aborted after 23505 (a concurrent invite won the race); look the conflict up on the pool.
			if ex, e := s.existingEmails(ctx, users.Emails); e == nil {
				for _, em := range users.Emails {
					if cid := ex[em]; cid != uuid.Nil {
						return nil, nil, apierr.AlreadyExists(cid.String())
					}
				}
			}
			return nil, nil, apierr.AlreadyExists("")
		}
		return nil, nil, err
	}
	var addedBy *uuid.UUID
	if actor.SubjectType == "user" && actor.ID != uuid.Nil {
		id := actor.ID
		addedBy = &id
	}
	var gm store.AddManualGroupMembersParams
	var binds []store.InsertInvitedBindingsParams
	for i, in := range items {
		for _, gid := range in.GroupIDs {
			gm.GroupIds, gm.UserIds = append(gm.GroupIds, gid), append(gm.UserIds, users.Ids[i])
		}
		for _, rb := range in.RoleBindings {
			sc := rb.Scope.toRef()
			var sm, sk *string
			var sid *uuid.UUID
			if sc != nil {
				sm, sk, sid = &sc.Module, &sc.Kind, &sc.ID
			}
			binds = append(binds, store.InsertInvitedBindingsParams{ID: newID(), SubjectID: users.Ids[i], RoleID: rb.RoleID,
				ScopeModule: sm, ScopeKind: sk, ScopeID: sid, ExpiresAt: rb.ExpiresAt, CreatedBy: addedBy})
		}
	}
	if len(gm.GroupIds) > 0 {
		gm.AddedBy = addedBy
		if err := q.AddManualGroupMembers(ctx, gm); err != nil {
			return nil, nil, err
		}
	}
	if len(binds) > 0 {
		var berr error
		q.InsertInvitedBindings(ctx, binds).Exec(func(_ int, err error) {
			if err != nil && berr == nil {
				berr = err
			}
		})
		if berr != nil {
			return nil, nil, berr
		}
	}
	toks, err := issueInvitations(ctx, s.auth(), tx, users.Ids)
	if err != nil {
		return nil, nil, err
	}
	// SEC-27: which groups grant super admin, one query for the batch (EXT4 #7a; was one per item).
	var allGroups []uuid.UUID
	for _, in := range items {
		allGroups = append(allGroups, in.GroupIDs...)
	}
	superGroups := map[uuid.UUID]bool{}
	if len(allGroups) > 0 {
		ids, err := q.SuperAdminGroupIDs(ctx, store.SuperAdminGroupIDsParams{GroupIds: allGroups, Now: s.now()})
		if err != nil {
			return nil, nil, err
		}
		for _, id := range ids {
			superGroups[id] = true
		}
	}
	// Q1: one audit event per user (a chain link each), buffered and appended together: with hash_chain the head is
	// locked once for one batched append (2 round trips) instead of 2 round trips per invited user.
	audits := &audit.Deferred{}
	actx := audit.WithDeferred(ctx, audits)
	for i, in := range items {
		changes := map[string]any{"locale": in.Locale, "group_ids": in.GroupIDs, "role_bindings_count": len(in.RoleBindings)}
		if users.Supers[i] || slices.ContainsFunc(in.GroupIDs, func(g uuid.UUID) bool { return superGroups[g] }) {
			changes["grants_super_admin"] = true // SEC-27: the invitation binds super_admin directly or via a group
		}
		if err := s.auditInTx(actx, tx, module.AuditEntry{
			Action:     "user.invited",
			TargetType: "user",
			TargetID:   users.Ids[i],
			Changes:    changes,
		}); err != nil {
			return nil, nil, err
		}
	}
	if err := audits.Flush(tx); err != nil {
		return nil, nil, err
	}
	return users.Ids, toks, nil
}
