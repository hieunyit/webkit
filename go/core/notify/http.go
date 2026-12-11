package notify

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/hieunyit/webkit/go/core/notify/store"
	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/db"
	apierr "github.com/hieunyit/webkit/go/platform/errors"
	"github.com/hieunyit/webkit/go/platform/etag"
	"github.com/hieunyit/webkit/go/platform/httpx"
	"github.com/hieunyit/webkit/go/platform/pagination"
)

type ListResult struct {
	Items         []NotificationRecord `json:"items"`
	NextPageToken string               `json:"next_page_token,omitempty"`
	TotalSize     *int64               `json:"total_size,omitempty"`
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

	dbq := store.New(m.svc.DB)
	var isRead *bool
	if isReadStr != "" {
		b, err := strconv.ParseBool(isReadStr)
		if err != nil {
			httpx.Fail(w, r, apierr.InvalidRequest("is_read phải là true/false"))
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
			httpx.Fail(w, r, apierr.InvalidRequest("page_token không hợp lệ"))
			return
		}
		ts, err1 := time.Parse(time.RFC3339Nano, *after[0])
		cid, err2 := uuid.Parse(*after[1])
		if err1 != nil || err2 != nil {
			httpx.Fail(w, r, apierr.InvalidRequest("page_token không hợp lệ"))
			return
		}
		arg.AfterCreatedAt, arg.AfterID = &ts, &cid
	}
	rows, err := dbq.ListNotifications(r.Context(), arg)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	items := make([]NotificationRecord, 0, len(rows))
	for _, row := range rows {
		rec := NotificationRecord{ID: row.ID, UserID: row.UserID, Type: row.Type, Link: row.Link, IsRead: row.IsRead, ReadAt: row.ReadAt, CreatedAt: row.CreatedAt}
		_ = json.Unmarshal(row.Title, &rec.Title)
		_ = json.Unmarshal(row.Body, &rec.Body)
		_ = json.Unmarshal(row.Data, &rec.Data)
		items = append(items, rec)
	}
	var nextTok string
	if len(items) > pageSize {
		items = items[:pageSize]
		last := items[len(items)-1]
		ts, id := last.CreatedAt.UTC().Format(time.RFC3339Nano), last.ID.String()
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
		httpx.Fail(w, r, apierr.Validation(apierr.Field("/ids", "required", "cần truyền ids hoặc all: true")))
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
	codes := append([]string(nil), m.svc.order...)
	typesCopy := make(map[string]module.NotificationType, len(m.svc.types))
	for k, v := range m.svc.types {
		typesCopy[k] = v
	}
	m.svc.mu.RUnlock()

	items := make([]Preference, 0, len(codes))
	for _, code := range codes {
		inApp, email, digest := m.svc.effectivePrefs(r.Context(), m.svc.DB, a.ID, code)
		items = append(items, Preference{
			Type:        code,
			Label:       typesCopy[code].Label,
			InApp:       inApp,
			Email:       email,
			Digest:      digest,
			IsMandatory: IsSecurityType(code),
		})
	}
	w.Header().Set("Cache-Control", "no-store")
	pagination.WriteSlice(w, r, "notify", items)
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
		Preferences []struct {
			Type   string `json:"type"`
			InApp  *bool  `json:"is_in_app_enabled"`
			Email  *bool  `json:"is_email_enabled"`
			Digest *bool  `json:"is_digest_enabled"`
		} `json:"preferences"`
	}
	if err := httpx.DecodeMergePatch(r, &body); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	var ferrs []apierr.FieldError
	for i, p := range body.Preferences {
		if IsSecurityType(p.Type) {
			if (p.InApp != nil && !*p.InApp) || (p.Email != nil && !*p.Email) {
				ferrs = append(ferrs, apierr.Field(fmt.Sprintf("/preferences/%d", i), "read_only_field", "cảnh báo bảo mật không thể tắt"))
			}
		}
	}
	if len(ferrs) > 0 {
		httpx.Fail(w, r, apierr.Validation(ferrs...))
		return
	}
	now := m.svc.now()
	for _, p := range body.Preferences {
		curInApp, curEmail, curDigest := m.svc.effectivePrefs(r.Context(), m.svc.DB, a.ID, p.Type)
		if p.InApp != nil {
			curInApp = *p.InApp
		}
		if p.Email != nil {
			curEmail = *p.Email
		}
		if p.Digest != nil {
			curDigest = *p.Digest
		}
		if err := store.New(m.svc.DB).UpsertNotificationPrefs(r.Context(), store.UpsertNotificationPrefsParams{
			UserID: a.ID, NotificationType: p.Type, InApp: curInApp, Email: curEmail, Digest: curDigest, UpdatedAt: now,
		}); err != nil {
			httpx.Fail(w, r, err)
			return
		}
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
	pagination.WriteSlice(w, r, "notify", items)
}

func (m *Module) handlePutTemplate(w http.ResponseWriter, r *http.Request) {
	code := chi.URLParam(r, "code")
	locale := chi.URLParam(r, "locale")
	if locale != "vi" && locale != "en" {
		httpx.Fail(w, r, apierr.Validation(apierr.Field("/locale", "not_in_enum", "chỉ hỗ trợ vi hoặc en")))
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
		httpx.Fail(w, r, apierr.Validation(apierr.Field("/subject", "required", "subject và body_text bắt buộc")))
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
	row, err := dbq.UpsertEmailTemplate(r.Context(), store.UpsertEmailTemplateParams{
		Code: code, Locale: locale, Subject: body.Subject, BodyText: body.BodyText, BodyHtml: body.BodyHTML, Now: now, ExpectedVersion: curVer,
	})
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
