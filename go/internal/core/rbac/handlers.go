package rbac

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/hieunyit/webkit/go/internal/core/rbac/store"
	apierr "github.com/hieunyit/webkit/go/internal/platform/errors"
	"github.com/hieunyit/webkit/go/internal/platform/httpx"
	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/pagination"
)

func requireAuth(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if _, ok := module.ActorFrom(r.Context()); !ok {
			httpx.Fail(w, r, apierr.Unauthenticated())
			return
		}
		h(w, r)
	}
}

// adminPermissions make a role an admin role (AUTH-13): gaining or losing one ends the user's sessions.
var adminPermissions = []string{"user:manage", "group:manage", "role:manage", "system:manage", "member:manage"}

func isAdminPermission(code string) bool { return slices.Contains(adminPermissions, code) }

// RevokeSessionsOnGroupChange applies AUTH-13 to a membership change: when one of the groups carries an active binding
// to an admin role, the users who joined or left it lose their sessions, like the subject of a role binding does. Every
// path that writes core.group_members (admin API, SSO group mapping, SCIM) calls it in the same transaction.
func RevokeSessionsOnGroupChange(ctx context.Context, tx pgx.Tx, now time.Time, userIDs []uuid.UUID, groupIDs ...uuid.UUID) error {
	if len(userIDs) == 0 || len(groupIDs) == 0 {
		return nil
	}
	_, err := store.New(tx).DeleteSessionsOnAdminGroupChange(ctx, store.DeleteSessionsOnAdminGroupChangeParams{
		UserIds: userIDs, GroupIds: groupIDs, Now: now, AdminPermissions: adminPermissions})
	return err
}

// ---- Permissions ----

type PermissionView struct {
	Code         string      `json:"code"`
	Description  module.I18n `json:"description"`
	Module       string      `json:"module"`
	IsGlobalOnly bool        `json:"is_global_only"`
	// Plugin / PluginDisabled (is_plugin_disabled) are set for permissions of a plugin (role editor marks those of a plugin that is not
	// enabled; the permission stays assignable and bound, PLATFORM-EXT-PLAN §1.3).
	Plugin         string `json:"plugin,omitempty"`
	PluginDisabled *bool  `json:"is_plugin_disabled,omitempty"`
}

func (s *Service) handleListPermissions(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	modFilter := strings.TrimSpace(q.Get("module"))
	search := strings.TrimSpace(q.Get("q"))
	fhash := filterHash("perms", modFilter, search)
	limit, after, includeTotal, err := pagination.KeysetParams(r, s.PageKey, fhash, len(permissionSort))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	if search != "" && len([]rune(search)) < 2 {
		httpx.Fail(w, r, apierr.Validation(apierr.FieldError{Parameter: "q", Code: "too_short", Message: "At least 2 characters"}))
		return
	}
	pg, err := s.queryPermissions(r.Context(), modFilter, search, limit, after, includeTotal)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, keysetResponse(s.PageKey, fhash, pg, limit, includeTotal))
}

func diffStrings(before, after []string) (added, removed []string) {
	bset, aset := map[string]bool{}, map[string]bool{}
	for _, x := range before {
		bset[x] = true
	}
	for _, x := range after {
		aset[x] = true
		if !bset[x] {
			added = append(added, x)
		}
	}
	for _, x := range before {
		if !aset[x] {
			removed = append(removed, x)
		}
	}
	if added == nil {
		added = []string{}
	}
	if removed == nil {
		removed = []string{}
	}
	return added, removed
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b [20]byte
	i := len(b)
	neg := n < 0
	if neg {
		n = -n
	}
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		b[i] = '-'
	}
	return string(b[i:])
}
