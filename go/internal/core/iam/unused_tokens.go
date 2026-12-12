package iam

import (
	"context"
	"net/http"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/hieunyit/webkit/go/internal/core/iam/store"
	"github.com/hieunyit/webkit/go/internal/platform/httpx"
	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/pagination"
)

// DefaultUnusedTokenDays is policies.unused_token_days when unset: spec IAM-11 lists tokens idle for N days, N
// defaulting like the account inactivity policy (90).
const DefaultUnusedTokenDays = 90

// NotifUnusedTokens is the notification type of the daily unused-token report (owners and super admins).
const NotifUnusedTokens = "security.unused_api_tokens"

// UnusedAPIToken is one row of GET /unused-api-tokens: a live personal or service-account token idle for more
// than policies.unused_token_days (metadata only, never the secret).
type UnusedAPIToken struct {
	ID         uuid.UUID  `json:"id"`
	OwnerType  string     `json:"owner_type"`
	OwnerID    uuid.UUID  `json:"owner_id"`
	OwnerName  string     `json:"owner_name"`
	Name       string     `json:"name"`
	Prefix     string     `json:"prefix"`
	ExpiresAt  time.Time  `json:"expires_at"`
	LastUsedAt *time.Time `json:"last_used_at,omitempty"`
	CreatedAt  time.Time  `json:"created_at"`
	IdleDays   int        `json:"idle_days"`
}

func (s *Service) unusedTokenDays() int { return max(s.UnusedTokenDays, 0) }

// ListUnusedTokens returns the live tokens idle for more than policies.unused_token_days (IAM-11); nil when the
// policy is 0 (off).
func (s *Service) ListUnusedTokens(ctx context.Context) ([]store.ListUnusedAPITokensRow, int, error) {
	days := s.unusedTokenDays()
	if days == 0 {
		return nil, 0, nil
	}
	now := s.now()
	rows, err := store.New(s.DB).ListUnusedAPITokens(ctx, store.ListUnusedAPITokensParams{Now: now, Cutoff: now.AddDate(0, 0, -days)})
	return rows, days, err
}

// GET /unused-api-tokens (user:manage): IAM-11 "tokens unused for N days go to a to-do list".
func (s *Service) handleListUnusedTokens(w http.ResponseWriter, r *http.Request) {
	rows, days, err := s.ListUnusedTokens(r.Context())
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	now := s.now()
	items := make([]UnusedAPIToken, 0, len(rows))
	for _, t := range rows {
		since := t.CreatedAt
		if t.LastUsedAt != nil {
			since = *t.LastUsedAt
		}
		items = append(items, UnusedAPIToken{ID: t.ID, OwnerType: t.OwnerType, OwnerID: t.OwnerID, OwnerName: t.OwnerName, Name: t.Name,
			Prefix: t.Prefix, ExpiresAt: t.ExpiresAt, LastUsedAt: t.LastUsedAt, CreatedAt: t.CreatedAt, IdleDays: int(now.Sub(since).Hours() / 24)})
	}
	pg, err := pagination.Slice(r, "iam", items, "unused-api-tokens")
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	httpx.JSON(w, http.StatusOK, struct {
		pagination.Page[UnusedAPIToken]
		ThresholdDays int `json:"threshold_days"`
	}{pg, days})
}

// RunUnusedTokenReport is the daily IAM-11 job (iam.unused_tokens): each owner (user, or the service account's owner) is told about
// their newly idle tokens once per idle period, and super admins get one summary when there is anything new.
func (s *Service) RunUnusedTokenReport(ctx context.Context) error {
	rows, days, err := s.ListUnusedTokens(ctx)
	if err != nil || len(rows) == 0 {
		return err
	}
	byOwner := map[uuid.UUID][]store.ListUnusedAPITokensRow{}
	var fresh []uuid.UUID
	for _, t := range rows {
		since := t.CreatedAt
		if t.LastUsedAt != nil {
			since = *t.LastUsedAt
		}
		if t.UnusedNotifiedAt != nil && t.UnusedNotifiedAt.After(since) {
			continue // already reported for this idle period
		}
		byOwner[t.NotifyUserID] = append(byOwner[t.NotifyUserID], t)
		fresh = append(fresh, t.ID)
	}
	if len(fresh) == 0 {
		return nil
	}
	n := strconv.Itoa(days)
	return s.withTx(ctx, func(tx pgx.Tx) error {
		q := store.New(tx)
		if s.Notify != nil {
			for uid, toks := range byOwner {
				names := make([]string, 0, len(toks))
				for _, t := range toks {
					names = append(names, t.Name)
				}
				c := strconv.Itoa(len(toks))
				if err := s.Notify.Send(ctx, tx, module.Notification{
					UserID: uid, Type: NotifUnusedTokens, Link: "/settings",
					Title: module.I18n{"vi": c + " API token không dùng quá " + n + " ngày", "en": c + " API token(s) unused for over " + n + " days"},
					Body:  module.I18n{"vi": "Thu hồi các token không còn cần: " + joinNames(names), "en": "Revoke the tokens you no longer need: " + joinNames(names)},
					Data:  map[string]any{"token_ids": tokenIDs(toks), "threshold_days": days},
				}); err != nil {
					return err
				}
			}
			admins, err := q.ListActiveSuperAdminIDs(ctx)
			if err != nil {
				return err
			}
			c := strconv.Itoa(len(fresh))
			for _, a := range admins {
				if err := s.Notify.Send(ctx, tx, module.Notification{
					UserID: a, Type: NotifUnusedTokens, Link: "/admin/system",
					Title: module.I18n{"vi": c + " API token mới không dùng quá " + n + " ngày", "en": c + " more API token(s) unused for over " + n + " days"},
					Body:  module.I18n{"vi": "Xem danh sách token cần xử lý trên trang Hệ thống.", "en": "See the tokens to review on the System page."},
					Data:  map[string]any{"count": len(fresh), "threshold_days": days},
				}); err != nil {
					return err
				}
			}
		}
		return q.MarkAPITokensUnusedNotified(ctx, store.MarkAPITokensUnusedNotifiedParams{Now: s.now(), Ids: fresh})
	})
}

func tokenIDs(toks []store.ListUnusedAPITokensRow) []string {
	out := make([]string, len(toks))
	for i, t := range toks {
		out[i] = t.ID.String()
	}
	return out
}

func joinNames(names []string) string {
	const maxNames = 5
	out := ""
	for i, n := range names {
		if i == maxNames {
			return out + ", …"
		}
		if i > 0 {
			out += ", "
		}
		out += n
	}
	return out
}
