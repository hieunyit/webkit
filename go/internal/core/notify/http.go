package notify

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/hieunyit/webkit/go/api/coreapi"
	"github.com/hieunyit/webkit/go/internal/core/auth"
	"github.com/hieunyit/webkit/go/internal/core/notify/store"
	"github.com/hieunyit/webkit/go/internal/platform/besteffort"
	apierr "github.com/hieunyit/webkit/go/internal/platform/errors"
	"github.com/hieunyit/webkit/go/internal/platform/httpx"
	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/db"
	"github.com/hieunyit/webkit/go/platform/etag"
	"github.com/hieunyit/webkit/go/platform/pagination"
)

type ListResult struct {
	Items         []coreapi.Notification `json:"items"`
	NextPageToken string                 `json:"next_page_token,omitempty"`
	TotalSize     *int64                 `json:"total_size,omitempty"`
}

func (s *Service) cursorKey() []byte {
	return pagination.KeyFor("notify")
}

func (m *Module) handleList(w http.ResponseWriter, r *http.Request) {
	a, err := httpx.RequireActor(r)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	q := r.URL.Query()
	isReadStr := q.Get("is_read")
	ntype := q.Get("type")
	fh := sha256.Sum256([]byte(isReadStr + "|" + ntype))
	fhash := hex.EncodeToString(fh[:8])
	pageSize, after, includeTotal, err := pagination.KeysetParams(r, m.svc.cursorKey(), fhash, 2)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}

	dbq := store.New(db.CustomPlans(m.svc.DB)) // catch-all filters + keyset cursor: custom plans (G6)
	var isRead *bool
	if isReadStr != "" {
		b, err := strconv.ParseBool(isReadStr)
		if err != nil {
			httpx.Fail(w, r, apierr.InvalidRequest("is_read must be true or false"))
			return
		}
		isRead = &b
	}
	types := []string{}
	if ntype != "" {
		types = strings.Split(ntype, ",")
	}

	var totalPtr *int64
	if includeTotal {
		tot, err := dbq.CountNotifications(r.Context(), store.CountNotificationsParams{UserID: a.ID, IsRead: isRead, Types: types})
		if err != nil {
			httpx.Fail(w, r, err)
			return
		}
		totalPtr = &tot
	}

	arg := store.ListNotificationsParams{UserID: a.ID, IsRead: isRead, Types: types, MaxRows: int32(pageSize + 1)}
	if after != nil { // cursor values: created_at (RFC 3339) and id, both text
		if after[0] == nil || after[1] == nil {
			httpx.Fail(w, r, apierr.InvalidRequest("Invalid page_token"))
			return
		}
		ts, err1 := time.Parse(time.RFC3339Nano, *after[0])
		cid, err2 := uuid.Parse(*after[1])
		if err1 != nil || err2 != nil {
			httpx.Fail(w, r, apierr.InvalidRequest("Invalid page_token"))
			return
		}
		arg.AfterCreatedAt, arg.AfterID = &ts, &cid
	}
	rows, err := dbq.ListNotifications(r.Context(), arg)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	locale := apierr.LocaleFromRequest(r)
	items := make([]coreapi.Notification, 0, len(rows))
	for _, row := range rows {
		title := besteffort.Decode[module.I18n](r.Context(), "notification.title", row.Title, "id", row.ID.String())
		body := besteffort.Decode[module.I18n](r.Context(), "notification.body", row.Body, "id", row.ID.String())
		rec := coreapi.Notification{
			Id: row.ID, Type: row.Type, Title: pickLocale(title, locale), IsRead: row.IsRead, CreatedAt: row.CreatedAt.UTC(),
		}
		if text := pickLocale(body, locale); text != "" {
			rec.Body = &text
		}
		if row.Link != "" {
			rec.LinkPath = &row.Link
		}
		items = append(items, rec)
	}
	var nextTok string
	if len(items) > pageSize {
		items = items[:pageSize]
		last := items[len(items)-1]
		ts, id := last.CreatedAt.Format(time.RFC3339Nano), last.Id.String()
		nextTok = pagination.EncodeKeyset(m.svc.cursorKey(), fhash, []*string{&ts, &id})
	}
	w.Header().Set("Cache-Control", "no-store")
	httpx.JSON(w, http.StatusOK, ListResult{Items: items, NextPageToken: nextTok, TotalSize: totalPtr})
}

func (m *Module) handleCount(w http.ResponseWriter, r *http.Request) {
	a, err := httpx.RequireActor(r)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	cnt, err := store.New(m.svc.DB).CountUnread(r.Context(), a.ID)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	httpx.JSON(w, http.StatusOK, map[string]any{"unread_count": cnt})
}

func (m *Module) handleMarkRead(w http.ResponseWriter, r *http.Request) {
	a, err := httpx.RequireActor(r)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	var body struct {
		IDs []uuid.UUID `json:"ids"`
		All bool        `json:"all"`
	}
	if err := httpx.Decode(r, &body); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	if !body.All && len(body.IDs) == 0 {
		httpx.Fail(w, r, apierr.Validation(apierr.Field("/ids", "required", "Send ids or all: true")))
		return
	}
	now := m.svc.now()
	dbq := store.New(m.svc.DB)
	var updated int64
	if body.All {
		updated, err = dbq.MarkAllRead(r.Context(), store.MarkAllReadParams{UserID: a.ID, Now: now})
	} else {
		updated, err = dbq.MarkRead(r.Context(), store.MarkReadParams{UserID: a.ID, Ids: body.IDs, Now: now})
	}
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	httpx.JSON(w, http.StatusOK, map[string]any{"updated_count": updated})
}

func (m *Module) handleGetPrefs(w http.ResponseWriter, r *http.Request) {
	a, err := httpx.RequireActor(r)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	m.svc.mu.RLock()
	items := make([]Preference, 0, len(m.svc.order))
	codes := make([]string, 0, len(m.svc.order))
	indices := make(map[string]int, len(m.svc.order))
	for _, code := range m.svc.order {
		def := m.svc.types[code]
		item := Preference{Type: code, Label: def.Label, IsMandatory: IsSecurityType(code)}
		if item.IsMandatory {
			item.InApp, item.Email = true, true
		} else {
			item.InApp, item.Email, item.Digest = preferenceChannels(def.DefaultChannels)
			indices[code] = len(items)
			codes = append(codes, code)
		}
		items = append(items, item)
	}
	m.svc.mu.RUnlock()

	if len(codes) > 0 {
		rows, err := store.New(m.svc.DB).ListNotificationPrefsByTypes(r.Context(), store.ListNotificationPrefsByTypesParams{
			UserID: a.ID,
			Types:  codes,
		})
		if err != nil {
			httpx.Fail(w, r, err)
			return
		}
		for _, row := range rows {
			if index, ok := indices[row.NotificationType]; ok {
				item := &items[index]
				item.InApp, item.Email, item.Digest = row.InApp, row.Email, row.Digest
			}
		}
	}
	w.Header().Set("Cache-Control", "no-store")
	pagination.WriteSlice(w, r, "notify", items, "prefs")
}

// prefPatch is one item of PATCH /me/notification-preferences; nil fields keep the current value.
type prefPatch struct {
	Type   string `json:"type"`
	InApp  *bool  `json:"is_in_app_enabled"`
	Email  *bool  `json:"is_email_enabled"`
	Digest *bool  `json:"is_digest_enabled"`
}

// savePrefs applies the whole PATCH in one transaction: one read of the current rows of the touched types, the
// merge in memory (a type listed twice merges in order, like sequential upserts), one write. A failure anywhere
// saves nothing (A3).
func (m *Module) savePrefs(ctx context.Context, userID uuid.UUID, items []prefPatch) error {
	if len(items) == 0 {
		return nil
	}
	run := func(tx pgx.Tx) error {
		q := store.New(tx)
		types := make([]string, 0, len(items))
		seen := map[string]bool{}
		for _, p := range items {
			if !seen[p.Type] {
				seen[p.Type] = true
				types = append(types, p.Type)
			}
		}
		rows, err := q.ListNotificationPrefsByTypes(ctx, store.ListNotificationPrefsByTypesParams{UserID: userID, Types: types})
		if err != nil {
			return err
		}
		type chans struct{ inApp, email, digest bool }
		cur := make(map[string]chans, len(types))
		for _, t := range types {
			if IsSecurityType(t) {
				cur[t] = chans{true, true, false}
				continue
			}
			a, e, d := m.svc.defaultPrefs(t)
			cur[t] = chans{a, e, d}
		}
		for _, r := range rows {
			if !IsSecurityType(r.NotificationType) {
				cur[r.NotificationType] = chans{r.InApp, r.Email, r.Digest}
			}
		}
		for _, p := range items {
			c := cur[p.Type]
			if p.InApp != nil {
				c.inApp = *p.InApp
			}
			if p.Email != nil {
				c.email = *p.Email
			}
			if p.Digest != nil {
				c.digest = *p.Digest
			}
			cur[p.Type] = c
		}
		in := store.UpsertNotificationPrefsBatchParams{UserID: userID, Types: types, UpdatedAt: m.svc.now()}
		for _, t := range types {
			c := cur[t]
			in.InApp, in.Email, in.Digest = append(in.InApp, c.inApp), append(in.Email, c.email), append(in.Digest, c.digest)
		}
		return q.UpsertNotificationPrefsBatch(ctx, in)
	}
	if m.svc.Tx != nil {
		return m.svc.Tx.WithTx(ctx, run)
	}
	return db.WithTx(ctx, m.svc.DB, run)
}

func (m *Module) handlePatchPrefs(w http.ResponseWriter, r *http.Request) {
	a, err := httpx.RequireActor(r)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	ct := r.Header.Get("Content-Type")
	if !strings.HasPrefix(ct, "application/json") && !strings.HasPrefix(ct, "application/merge-patch+json") {
		httpx.Fail(w, r, apierr.New("unsupported_media_type"))
		return
	}
	var body struct {
		Preferences []prefPatch `json:"preferences"`
	}
	if err := httpx.DecodeMergePatch(r, &body); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	var ferrs []apierr.FieldError
	for i, p := range body.Preferences {
		if IsSecurityType(p.Type) {
			if (p.InApp != nil && !*p.InApp) || (p.Email != nil && !*p.Email) {
				ferrs = append(ferrs, apierr.Field(fmt.Sprintf("/preferences/%d", i), "read_only_field", "Security alerts cannot be turned off"))
			}
			if p.Digest != nil && *p.Digest {
				ferrs = append(ferrs, apierr.Field(fmt.Sprintf("/preferences/%d/is_digest_enabled", i), "read_only_field", "Security alerts are sent immediately"))
			}
		}
	}
	if len(ferrs) > 0 {
		httpx.Fail(w, r, apierr.Validation(ferrs...))
		return
	}
	if err := m.savePrefs(r.Context(), a.ID, body.Preferences); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	m.handleGetPrefs(w, r)
}

func (m *Module) handleListTemplates(w http.ResponseWriter, r *http.Request) {
	rows, err := store.New(m.svc.DB).ListEmailTemplates(r.Context())
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	items := make([]EmailTemplate, 0, len(rows))
	for _, t := range rows {
		items = append(items, toEmailTemplate(t))
	}
	w.Header().Set("Cache-Control", "no-store")
	pagination.WriteSlice(w, r, "notify", items, "templates")
}

func (m *Module) handlePutTemplate(w http.ResponseWriter, r *http.Request) {
	code := chi.URLParam(r, "code")
	locale := chi.URLParam(r, "locale")
	if locale != "vi" && locale != "en" {
		httpx.Fail(w, r, apierr.Validation(apierr.Field("/locale", "not_in_enum", "Only vi and en are supported")))
		return
	}
	var body struct {
		Subject  string `json:"subject"`
		BodyText string `json:"body_text"`
		BodyHTML string `json:"body_html"`
	}
	if err := httpx.Decode(r, &body); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	if strings.TrimSpace(body.Subject) == "" || strings.TrimSpace(body.BodyText) == "" {
		httpx.Fail(w, r, apierr.Validation(apierr.Field("/subject", "required", "subject and body_text are required")))
		return
	}
	// EXT H2 / SET-02: email templates are a system setting: changing them needs a step-up session.
	if !m.svc.isElevated(r.Context()) {
		httpx.Fail(w, r, apierr.New("reauthentication_required"))
		return
	}
	// EXT3 H2: link/token fields only as standalone {{.field}} values (no www.evil/?u={{.reset_url}}, no | urlquery).
	for _, f := range []struct{ ptr, text string }{{"/subject", body.Subject}, {"/body_text", body.BodyText}, {"/body_html", body.BodyHTML}} {
		if err := CheckTemplateLinkUsage(f.text); err != nil {
			httpx.Fail(w, r, apierr.Validation(apierr.Field(f.ptr, "invalid_format", "Invalid email template")).WithCause(err))
			return
		}
	}
	// SEC-26: a template may not hard-code links outside app.base_url (e.g. https://evil/{{.token}}).
	if err := CheckEmailLinks(m.svc.BaseURL, EmailMessage{Subject: body.Subject, BodyText: body.BodyText + "\n" + body.BodyHTML}); err != nil {
		httpx.Fail(w, r, apierr.Validation(apierr.Field("/body_text", "invalid_format", "Links in the email template must point to app.base_url (SEC-26)")))
		return
	}
	now := m.svc.now()
	// PUT creates the template when absent; replacing an existing one needs If-Match (428/412).
	dbq := store.New(m.svc.DB)
	var curVer int64 = -1
	if v, e := dbq.GetEmailTemplateVersion(r.Context(), store.GetEmailTemplateVersionParams{Code: code, Locale: locale}); e == nil {
		curVer = v
	} else if !db.IsNoRows(e) {
		httpx.Fail(w, r, e)
		return
	}
	if curVer >= 0 {
		if e := etag.CheckIfMatch(r, curVer); e != nil {
			httpx.Fail(w, r, e)
			return
		}
	}
	var row store.CoreEmailTemplate
	var err error
	upsert := func(q store.DBTX) error {
		var e error
		row, e = store.New(q).UpsertEmailTemplate(r.Context(), store.UpsertEmailTemplateParams{
			Code: code, Locale: locale, Subject: body.Subject, BodyText: body.BodyText, BodyHtml: body.BodyHTML, Now: now, ExpectedVersion: curVer,
		})
		return e
	}
	if m.svc.Tx != nil {
		err = m.svc.Tx.WithTx(r.Context(), func(tx pgx.Tx) error {
			if e := upsert(tx); e != nil {
				return e
			}
			if m.svc.Audit == nil {
				return nil
			}
			// EXT H2: template changes are audited in the same transaction (AUD-01).
			return m.svc.Audit.InTx(r.Context(), tx, module.AuditEntry{
				Action: "email_template.updated", TargetType: "email_template", TargetID: uuid.NewSHA1(uuid.NameSpaceURL, []byte("email_template:"+code+"/"+locale)),
				Changes: map[string]any{"code": code, "locale": locale, "subject": body.Subject, "body_text": body.BodyText, "version_before": curVer},
			})
		})
	} else {
		err = upsert(m.svc.DB)
	}
	if db.IsNoRows(err) {
		httpx.Fail(w, r, apierr.ETagMismatch())
		return
	}
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	t := toEmailTemplate(row)
	etag.Set(w, t.Version)
	w.Header().Set("Cache-Control", "no-store")
	httpx.JSON(w, http.StatusOK, t)
}

func toEmailTemplate(t store.CoreEmailTemplate) EmailTemplate {
	return EmailTemplate{Code: t.Code, Locale: t.Locale, Subject: t.Subject, BodyText: t.BodyText, BodyHTML: t.BodyHtml, Version: t.Version, UpdatedAt: t.UpdatedAt}
}

// isElevated reports whether the caller's session re-authenticated recently (SET-02). Wired by the framework through
// ElevatedCheck; the fallback reads the cookie session the auth middleware resolved.
func (s *Service) isElevated(ctx context.Context) bool {
	if s.ElevatedCheck != nil {
		return s.ElevatedCheck(ctx)
	}
	sess, ok := auth.SessionFrom(ctx)
	return ok && sess.State == auth.StateActive && sess.Elevated(s.now())
}
