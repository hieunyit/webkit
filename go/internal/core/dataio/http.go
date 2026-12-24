package dataio

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/hieunyit/webkit/go/internal/core/dataio/store"
	"github.com/hieunyit/webkit/go/internal/platform/besteffort"
	apierr "github.com/hieunyit/webkit/go/internal/platform/errors"
	"github.com/hieunyit/webkit/go/internal/platform/httpx"
	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/db"
	"github.com/hieunyit/webkit/go/platform/etag"
	"github.com/hieunyit/webkit/go/platform/pagination"
)

func mapAuthzErr(err error, perm string) error {
	var pe *module.PermissionError
	if errors.As(err, &pe) {
		return apierr.PermissionDenied(pe.Permission)
	}
	if errors.Is(err, module.ErrPermissionDenied) {
		return apierr.PermissionDenied(perm)
	}
	return err
}

func parseScope(raw string) (*module.ScopeRef, error) {
	if raw == "" {
		return nil, nil
	}
	modKind, idStr, ok := strings.Cut(raw, ":")
	if !ok {
		return nil, apierr.InvalidRequest("scope must be <module>.<type>:<id>")
	}
	mod, kind, ok := strings.Cut(modKind, ".")
	if !ok || mod == "" || kind == "" {
		return nil, apierr.InvalidRequest("scope must be <module>.<type>:<id>")
	}
	id, err := uuid.Parse(idStr)
	if err != nil {
		return nil, apierr.InvalidRequest("Invalid scope id")
	}
	return &module.ScopeRef{Module: mod, Kind: kind, ID: id}, nil
}

func (m *Module) handleCreateImport(w http.ResponseWriter, r *http.Request) {
	a, err := httpx.RequireActor(r)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	if !strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/form-data") {
		httpx.Fail(w, r, apierr.New("unsupported_media_type"))
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, MaxImportBytes+1<<20)
	if err := r.ParseMultipartForm(MaxImportBytes); err != nil { // #nosec G120 -- the body is capped just above
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			httpx.Fail(w, r, apierr.New("payload_too_large"))
			return
		}
		httpx.Fail(w, r, apierr.InvalidRequest("Invalid multipart body"))
		return
	}
	kindCode := strings.TrimSpace(r.FormValue("kind"))
	mode := strings.TrimSpace(r.FormValue("mode"))
	if mode == "" {
		mode = "create_only"
	}
	if mode != "create_only" && mode != "upsert" {
		httpx.Fail(w, r, apierr.Validation(apierr.Field("/mode", "not_in_enum", "mode must be create_only or upsert")))
		return
	}
	kind, ok := m.svc.ImportKind(kindCode)
	if !ok {
		httpx.Fail(w, r, apierr.Validation(apierr.Field("/kind", "not_found_reference", "Unknown import kind")))
		return
	}
	if err := m.svc.KindGate("import", kindCode); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	if !SupportsMode(kind, mode) {
		httpx.Fail(w, r, apierr.Validation(apierr.Field("/mode", "not_in_enum", "This import kind does not support mode "+mode)))
		return
	}
	scopeRef, err := parseScope(strings.TrimSpace(r.FormValue("scope")))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	if m.svc.Authz != nil && kind.Permission() != "" {
		if err := m.svc.Authz.Check(r.Context(), kind.Permission(), scopeRef); err != nil {
			httpx.Fail(w, r, mapAuthzErr(err, kind.Permission()))
			return
		}
	}
	paramsRaw := []byte("{}")
	if ps := strings.TrimSpace(r.FormValue("params")); ps != "" {
		var tmp map[string]any
		if err := json.Unmarshal([]byte(ps), &tmp); err != nil {
			httpx.Fail(w, r, apierr.Validation(apierr.Field("/params", "invalid_format", "params must be a JSON object")))
			return
		}
		paramsRaw = []byte(ps)
	}

	file, hdr, err := r.FormFile("file")
	if err != nil {
		httpx.Fail(w, r, apierr.Validation(apierr.Field("/file", "required", "CSV file is required")))
		return
	}
	defer func() { _ = file.Close() }() // read-only upload
	raw, err := io.ReadAll(io.LimitReader(file, MaxImportBytes+1))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	if len(raw) > MaxImportBytes {
		httpx.Fail(w, r, apierr.New("payload_too_large"))
		return
	}
	if !utf8.Valid(raw) {
		httpx.Fail(w, r, apierr.Validation(apierr.Field("/file", "invalid_format", "File must be UTF-8 encoded")))
		return
	}
	raw = stripUTF8BOM(raw)
	cr := csv.NewReader(bytes.NewReader(raw))
	cr.FieldsPerRecord = -1
	records, err := cr.ReadAll()
	if err != nil || len(records) == 0 {
		httpx.Fail(w, r, apierr.Validation(apierr.Field("/file", "invalid_format", "CSV is invalid or empty")))
		return
	}
	header := records[0]
	headerIdx := map[string]int{}
	for i, h := range header {
		headerIdx[strings.TrimSpace(h)] = i
	}
	var missing []apierr.FieldError
	for _, col := range kind.Columns() {
		if col.Required {
			if _, ok := headerIdx[col.Key]; !ok {
				missing = append(missing, apierr.Field("/file", "required", "Missing required column: "+col.Key))
			}
		}
	}
	if len(missing) > 0 {
		httpx.Fail(w, r, apierr.Validation(missing...))
		return
	}
	dataRows := records[1:]
	if len(dataRows) > MaxImportRows {
		httpx.Fail(w, r, apierr.Validation(apierr.Field("/file", "out_of_range", "At most 5,000 rows per import")))
		return
	}

	id, err := uuid.NewV7()
	if err != nil {
		id = uuid.New()
	}
	now := m.svc.now()
	exp := now.Add(RetentionTTL)
	var scopeMod, scopeKind *string
	var scopeID *uuid.UUID
	if scopeRef != nil {
		sm, sk, sid := scopeRef.Module, scopeRef.Kind, scopeRef.ID
		scopeMod, scopeKind, scopeID = &sm, &sk, &sid
	}

	err = m.svc.Tx.WithTx(r.Context(), func(tx pgx.Tx) error {
		q := store.New(tx)
		if err := q.InsertImport(r.Context(), store.InsertImportParams{
			ID: id, Kind: kindCode, Mode: mode, ScopeModule: scopeMod, ScopeKind: scopeKind, ScopeID: scopeID, Params: paramsRaw,
			Filename: hdr.Filename, FileSize: int64(len(raw)), ContentSha256: sha256Hex(raw), CreatedBy: a.ID, TokenRestriction: snapshotToken(r.Context()), ExpiresAt: exp, Now: now,
		}); err != nil {
			return err
		}
		// P3a: stage every row with one COPY in this tx (was one INSERT per row); line = CSV line (header is line 1).
		rows := make([]store.InsertImportRowsParams, 0, len(dataRows))
		for i, rec := range dataRows {
			rowMap := make(map[string]string, len(header))
			for idx, colName := range header {
				colName = strings.TrimSpace(colName)
				val := ""
				if idx < len(rec) {
					val = UnescapeCell(rec[idx])
				}
				rowMap[colName] = val
			}
			rb, err := json.Marshal(rowMap)
			if err != nil {
				return err
			}
			rows = append(rows, store.InsertImportRowsParams{ImportID: id, Line: int32(i + 2), Status: "unchanged", RawData: rb})
		}
		if len(rows) > 0 {
			if _, err := q.InsertImportRows(r.Context(), rows); err != nil {
				return err
			}
		}
		if m.svc.Jobs != nil {
			return m.svc.Jobs.Enqueue(r.Context(), tx, module.EnqueueRequest{
				Name:    JobImportValidate,
				Payload: map[string]any{"import_id": id},
			})
		}
		return nil
	})
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	rec, err := m.loadImport(r.Context(), id)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	w.Header().Set("Location", "/api/v1/imports/"+id.String())
	w.Header().Set("ETag", etag.Format(rec.Version))
	w.Header().Set("Cache-Control", "no-store")
	httpx.JSON(w, http.StatusAccepted, rec)
}

func (m *Module) loadImport(ctx context.Context, id uuid.UUID) (*ImportRecord, error) {
	row, err := store.New(m.svc.DB).GetImport(ctx, id)
	if err != nil {
		return nil, db.NotFound(err)
	}
	rec := toImportRecord(row)
	return &rec, nil
}

// toImportRecord converts a generated row (GetImportRow and ListImportsRow share one shape) to the API type.
func toImportRecord(r store.GetImportRow) ImportRecord {
	rec := ImportRecord{
		ID: r.ID, Kind: r.Kind, Mode: r.Mode, ScopeID: r.ScopeID, Filename: r.Filename, FileSize: r.FileSize, Status: r.Status,
		Summary: ImportSummary{ToCreate: int(r.ToCreate), ToUpdate: int(r.ToUpdate), Unchanged: int(r.Unchanged), Errors: int(r.ErrorsCount)},
		BatchID: r.BatchID, Error: r.LastError, Version: r.Version, CreatedBy: r.CreatedBy, ExpiresAt: r.ExpiresAt,
		CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
	}
	if r.ScopeModule != nil {
		rec.ScopeModule = *r.ScopeModule
	}
	if r.ScopeKind != nil {
		rec.ScopeKind = *r.ScopeKind
	}
	return rec
}

// allowed reports whether the caller holds perm now (EXTERNAL-7 #5). Having created the record is not enough: an API token
// of the same user without that permission, or a user who lost it, must not reach the data. Empty perm = the kind asks none.
func (m *Module) allowed(ctx context.Context, perm string, sc *module.ScopeRef) bool {
	return perm == "" || m.svc.Authz == nil || m.svc.Authz.Check(ctx, perm, sc) == nil
}

func (m *Module) canReadImport(ctx context.Context, a module.Actor, rec *ImportRecord) bool {
	k, ok := m.svc.ImportKind(rec.Kind)
	if !ok {
		return false // unknown kind: its permission cannot be checked
	}
	if rec.CreatedBy != a.ID && (k.Permission() == "" || m.svc.Authz == nil) {
		return false
	}
	var sc *module.ScopeRef
	if rec.ScopeID != nil {
		sc = &module.ScopeRef{Module: rec.ScopeModule, Kind: rec.ScopeKind, ID: *rec.ScopeID}
	}
	return m.allowed(ctx, k.Permission(), sc)
}

// canReadExport: exports belong to their creator, who must still hold the permission of the kind (system-wide, as on create).
func (m *Module) canReadExport(ctx context.Context, a module.Actor, createdBy uuid.UUID, kind string) bool {
	k, ok := m.svc.ExportKind(kind)
	return ok && createdBy == a.ID && m.allowed(ctx, k.Permission(), nil)
}

func (m *Module) handleListImports(w http.ResponseWriter, r *http.Request) {
	a, err := httpx.RequireActor(r)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	q := r.URL.Query()
	arg := store.ListImportsParams{Statuses: []string{}, Kind: q.Get("kind")}
	if cb := q.Get("created_by"); cb != "" {
		id, err := uuid.Parse(cb)
		if err != nil {
			httpx.Fail(w, r, apierr.InvalidRequest("Invalid created_by"))
			return
		}
		arg.CreatedBy = &id
	}
	if st := q.Get("status"); st != "" {
		arg.Statuses = strings.Split(st, ",")
	}
	pgKey := pagination.KeyFor("dataio")
	fhash := pagination.FilterHash("imports", q.Get("created_by"), q.Get("status"), q.Get("kind"))
	pageSize, after, _, perr := pagination.KeysetParams(r, pgKey, fhash, 2)
	if perr != nil {
		httpx.Fail(w, r, perr)
		return
	}
	if arg.AfterCreatedAt, arg.AfterID, perr = timeIDCursor(after); perr != nil {
		httpx.Fail(w, r, perr)
		return
	}
	arg.MaxRows = int32(pageSize + 1)

	rows, err := store.New(db.CustomPlans(m.svc.DB)).ListImports(r.Context(), arg)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	// The page is cut on the fetched rows; rows the caller may not read are dropped afterwards.
	nextTok := ""
	if len(rows) > pageSize {
		last := rows[pageSize-1]
		ts, id := last.CreatedAt.UTC().Format(time.RFC3339Nano), last.ID.String()
		nextTok = pagination.EncodeKeyset(pgKey, fhash, []*string{&ts, &id})
		rows = rows[:pageSize]
	}
	items := []ImportRecord{}
	for _, row := range rows {
		rec := toImportRecord(store.GetImportRow(row))
		if m.canReadImport(r.Context(), a, &rec) {
			items = append(items, rec)
		}
	}
	w.Header().Set("Cache-Control", "no-store")
	httpx.JSON(w, http.StatusOK, pagination.NewPage(items, nextTok, nil))
}

func (m *Module) handleGetImport(w http.ResponseWriter, r *http.Request) {
	a, err := httpx.RequireActor(r)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	id, err := uuid.Parse(chi.URLParam(r, "import_id"))
	if err != nil {
		httpx.Fail(w, r, apierr.NotFound()) // malformed id: 404 like an unknown one (DECISIONS O1)
		return
	}
	rec, err := m.loadImport(r.Context(), id)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	if !m.canReadImport(r.Context(), a, rec) {
		httpx.Fail(w, r, apierr.NotFound())
		return
	}
	w.Header().Set("ETag", etag.Format(rec.Version))
	w.Header().Set("Cache-Control", "no-store")
	httpx.JSON(w, http.StatusOK, rec)
}

func (m *Module) handleListImportRows(w http.ResponseWriter, r *http.Request) {
	a, err := httpx.RequireActor(r)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	id, err := uuid.Parse(chi.URLParam(r, "import_id"))
	if err != nil {
		httpx.Fail(w, r, apierr.NotFound()) // malformed id: 404 like an unknown one (DECISIONS O1)
		return
	}
	rec, err := m.loadImport(r.Context(), id)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	if !m.canReadImport(r.Context(), a, rec) {
		httpx.Fail(w, r, apierr.NotFound())
		return
	}
	q := r.URL.Query()
	pgKey := pagination.KeyFor("dataio")
	fhash := pagination.FilterHash("import_rows", id.String(), q.Get("status"))
	pageSize, after, _, perr := pagination.KeysetParams(r, pgKey, fhash, 1)
	if perr != nil {
		httpx.Fail(w, r, perr)
		return
	}
	arg := store.ListImportRowsParams{ImportID: id, Statuses: []string{}, MaxRows: int32(pageSize + 1)}
	if st := q.Get("status"); st != "" {
		arg.Statuses = strings.Split(st, ",")
	}
	if after != nil { // cursor value: the last line returned
		if after[0] == nil {
			httpx.Fail(w, r, apierr.InvalidRequest("Invalid page_token"))
			return
		}
		line, err := strconv.ParseInt(*after[0], 10, 32)
		if err != nil {
			httpx.Fail(w, r, apierr.InvalidRequest("Invalid page_token"))
			return
		}
		arg.AfterLine = int32(line)
	}
	rows, err := store.New(db.CustomPlans(m.svc.DB)).ListImportRows(r.Context(), arg)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	nextTok := ""
	if len(rows) > pageSize {
		rows = rows[:pageSize]
		last := strconv.Itoa(int(rows[pageSize-1].Line))
		nextTok = pagination.EncodeKeyset(pgKey, fhash, []*string{&last})
	}
	items := make([]ImportRowRecord, 0, len(rows))
	for _, row := range rows {
		rr := ImportRowRecord{Line: int(row.Line), Status: row.Status, TargetID: row.TargetID}
		// Display only: a damaged field is left out, logged and counted; the list still answers.
		rr.Changes, err = decodeStored[[]map[string]any](row.Changes, "stored row changes are unreadable")
		besteffort.Do(r.Context(), besteffort.OpImportRowDecode, err, "id", id, "kind", "changes")
		rr.Errors, err = decodeStored[[]map[string]any](row.Errors, "stored row errors are unreadable")
		besteffort.Do(r.Context(), besteffort.OpImportRowDecode, err, "id", id, "kind", "errors")
		if rr.Changes == nil { // a stored null or a damaged value: the contract requires the arrays
			rr.Changes = []map[string]any{}
		}
		if rr.Errors == nil {
			rr.Errors = []map[string]any{}
		}
		items = append(items, rr)
	}
	w.Header().Set("Cache-Control", "no-store")
	httpx.JSON(w, http.StatusOK, pagination.NewPage(items, nextTok, nil))
}

func (m *Module) handleCommitImport(w http.ResponseWriter, r *http.Request) {
	a, err := httpx.RequireActor(r)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	id, err := uuid.Parse(chi.URLParam(r, "import_id"))
	if err != nil {
		httpx.Fail(w, r, apierr.NotFound()) // malformed id: 404 like an unknown one (DECISIONS O1)
		return
	}
	var body struct {
		SkipErrors bool `json:"skip_errors"`
	}
	if r.ContentLength > 0 {
		if err := httpx.Decode(r, &body); err != nil {
			httpx.Fail(w, r, err)
			return
		}
	}
	rec, err := m.loadImport(r.Context(), id)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	if rec.CreatedBy != a.ID {
		httpx.Fail(w, r, apierr.PermissionDenied(""))
		return
	}
	if err := etag.CheckIfMatch(r, rec.Version); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	if rec.Status != "ready" {
		httpx.Fail(w, r, apierr.New("invalid_state_transition"))
		return
	}
	if err := m.svc.KindGate("import", rec.Kind); err != nil { // P5: no commit into a disabled/tripped plugin
		httpx.Fail(w, r, err)
		return
	}
	// EXT M6: the caller must still hold the kind's permission at the import scope (and the creating token, if any,
	// must still be live) when committing, not only when the file was uploaded.
	if kind, ok := m.svc.ImportKind(rec.Kind); ok {
		var sc *module.ScopeRef
		if rec.ScopeID != nil {
			sc = &module.ScopeRef{Module: rec.ScopeModule, Kind: rec.ScopeKind, ID: *rec.ScopeID}
		}
		restr, err := store.New(m.svc.DB).GetImportTokenRestriction(r.Context(), id)
		if err != nil { // without the restriction the re-check would be wider than the creating token
			httpx.Fail(w, r, err)
			return
		}
		if err := m.svc.recheckAuthority(r.Context(), a.ID, restr, kind.Permission(), sc); err != nil {
			httpx.Fail(w, r, err)
			return
		}
	}
	if rec.Summary.Errors > 0 && !body.SkipErrors {
		httpx.Fail(w, r, apierr.Validation(apierr.Field("/skip_errors", "invalid_format", "Some rows have errors; send skip_errors: true to skip them")))
		return
	}
	if rec.Summary.ToCreate+rec.Summary.ToUpdate > MaxImportRows {
		httpx.Fail(w, r, apierr.Validation(apierr.Field("/file", "out_of_range", "At most 5,000 changed rows")))
		return
	}
	// Pre-check snapshot hash if kind supports Snapshotter -> 412 etag_mismatch immediately!
	if kind, ok := m.svc.ImportKind(rec.Kind); ok {
		if sn, ok := kind.(Snapshotter); ok {
			snap, err := store.New(m.svc.DB).GetImportSnapshot(r.Context(), id)
			if err != nil {
				httpx.Fail(w, r, err)
				return
			}
			snapHash, paramsRaw := snap.SnapshotHash, snap.Params
			if snapHash != "" {
				var sc *module.ScopeRef
				if rec.ScopeID != nil {
					sc = &module.ScopeRef{Module: rec.ScopeModule, Kind: rec.ScopeKind, ID: *rec.ScopeID}
				}
				params, err := decodeStored[map[string]any](paramsRaw, unreadableParams)
				if err != nil {
					httpx.Fail(w, r, err) // 500 internal: the stored record is damaged, nothing is queued
					return
				}
				if cur, err := sn.SnapshotHash(r.Context(), sc, params); err == nil && cur != snapHash {
					httpx.Fail(w, r, apierr.New("etag_mismatch").WithDetail("Data changed between validation and commit"))
					return
				}
			}
		}
	}

	now := m.svc.now()
	err = m.svc.Tx.WithTx(r.Context(), func(tx pgx.Tx) error {
		n, err := store.New(tx).CommitImportStart(r.Context(), store.CommitImportStartParams{ID: id, Now: now, Version: rec.Version})
		if err != nil {
			return err
		}
		if n == 0 {
			return apierr.New("etag_mismatch")
		}
		if m.svc.Jobs != nil {
			return m.svc.Jobs.Enqueue(r.Context(), tx, module.EnqueueRequest{
				Name:    JobImportCommit,
				Payload: map[string]any{"import_id": id, "skip_errors": body.SkipErrors},
			})
		}
		return nil
	})
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	updated, err := m.loadImport(r.Context(), id)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	w.Header().Set("Location", "/api/v1/imports/"+id.String())
	w.Header().Set("ETag", etag.Format(updated.Version))
	w.Header().Set("Cache-Control", "no-store")
	httpx.JSON(w, http.StatusAccepted, updated)
}

func (m *Module) handleCancelImport(w http.ResponseWriter, r *http.Request) {
	a, err := httpx.RequireActor(r)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	id, err := uuid.Parse(chi.URLParam(r, "import_id"))
	if err != nil {
		httpx.Fail(w, r, apierr.NotFound()) // malformed id: 404 like an unknown one (DECISIONS O1)
		return
	}
	rec, err := m.loadImport(r.Context(), id)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	if rec.CreatedBy != a.ID || !m.canReadImport(r.Context(), a, rec) {
		httpx.Fail(w, r, apierr.PermissionDenied(""))
		return
	}
	if err := etag.CheckIfMatch(r, rec.Version); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	if rec.Status != "validating" && rec.Status != "ready" {
		httpx.Fail(w, r, apierr.New("invalid_state_transition"))
		return
	}
	n, err := store.New(m.svc.DB).CancelImport(r.Context(), store.CancelImportParams{ID: id, Now: m.svc.now(), Version: rec.Version})
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	if n == 0 {
		httpx.Fail(w, r, apierr.New("invalid_state_transition"))
		return
	}
	updated, err := m.loadImport(r.Context(), id)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	w.Header().Set("ETag", etag.Format(updated.Version))
	w.Header().Set("Cache-Control", "no-store")
	httpx.JSON(w, http.StatusOK, updated)
}

func (m *Module) handleImportTemplate(w http.ResponseWriter, r *http.Request) {
	if _, err := httpx.RequireActor(r); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	kindCode := chi.URLParam(r, "kind")
	kind, ok := m.svc.ImportKind(kindCode)
	if !ok {
		httpx.Fail(w, r, apierr.NotFound())
		return
	}
	if err := m.svc.KindGate("import", kindCode); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	cols := kind.Columns()
	hdr := make([]string, len(cols))
	for i, c := range cols {
		hdr[i] = c.Key
	}
	var buf bytes.Buffer
	cw := csv.NewWriter(&buf)
	if err := cw.Write(hdr); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	cw.Flush()
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s-template.csv"`, sanitizeFilename(kindCode)))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(buf.Bytes())
}

func (m *Module) handleCreateExport(w http.ResponseWriter, r *http.Request) {
	a, err := httpx.RequireActor(r)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	var body struct {
		Kind           string         `json:"kind"`
		Format         string         `json:"format"`
		Filter         map[string]any `json:"filter"`
		EscapeFormulas *bool          `json:"escape_formulas"`
	}
	if err := httpx.Decode(r, &body); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	kind, ok := m.svc.ExportKind(body.Kind)
	if !ok {
		httpx.Fail(w, r, apierr.Validation(apierr.Field("/kind", "not_found_reference", "Unknown export kind")))
		return
	}
	if err := m.svc.KindGate("export", body.Kind); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	if body.Format == "" {
		body.Format = "csv"
	}
	if body.Format != "csv" && body.Format != "json" {
		httpx.Fail(w, r, apierr.Validation(apierr.Field("/format", "not_in_enum", "format must be csv or json")))
		return
	}
	if m.svc.Authz != nil && kind.Permission() != "" {
		if err := m.svc.Authz.Check(r.Context(), kind.Permission(), nil); err != nil {
			httpx.Fail(w, r, mapAuthzErr(err, kind.Permission()))
			return
		}
	}
	// An export kind may validate its filter up front (ValidateFilter(map[string]any) error): an unknown or
	// malformed key answers 422 here instead of being ignored (exporting more rows than the list showed).
	if fv, ok := kind.(interface{ ValidateFilter(map[string]any) error }); ok {
		if err := fv.ValidateFilter(body.Filter); err != nil {
			httpx.Fail(w, r, err)
			return
		}
	}
	escape := true
	if body.EscapeFormulas != nil {
		escape = *body.EscapeFormulas
	}
	filterB, err := json.Marshal(body.Filter)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	if len(filterB) == 0 || string(filterB) == "null" {
		filterB = []byte("{}")
	}
	id, err := uuid.NewV7()
	if err != nil {
		id = uuid.New()
	}
	now := m.svc.now()
	exp := now.Add(RetentionTTL)

	err = m.svc.Tx.WithTx(r.Context(), func(tx pgx.Tx) error {
		if err := store.New(tx).InsertExport(r.Context(), store.InsertExportParams{
			ID: id, Kind: body.Kind, Format: body.Format, Filter: filterB, EscapeFormulas: escape, CreatedBy: a.ID, TokenRestriction: snapshotToken(r.Context()), ExpiresAt: exp, Now: now,
		}); err != nil {
			return err
		}
		if m.svc.Audit != nil {
			if err := m.svc.Audit.InTx(r.Context(), tx, module.AuditEntry{
				Action:     "dataio.export.create",
				TargetType: "export",
				TargetID:   id,
				Changes:    map[string]any{"kind": body.Kind, "format": body.Format},
			}); err != nil {
				return err
			}
		}
		if m.svc.Jobs != nil {
			return m.svc.Jobs.Enqueue(r.Context(), tx, module.EnqueueRequest{
				Name:    JobExportRun,
				Payload: map[string]any{"export_id": id},
			})
		}
		return nil
	})
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	rec, err := m.loadExport(r.Context(), id)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	w.Header().Set("Location", "/api/v1/exports/"+id.String())
	w.Header().Set("Cache-Control", "no-store")
	httpx.JSON(w, http.StatusAccepted, rec)
}

func (m *Module) loadExport(ctx context.Context, id uuid.UUID) (*ExportRecord, error) {
	row, err := store.New(m.svc.DB).GetExport(ctx, id)
	if err != nil {
		return nil, db.NotFound(err)
	}
	rec := toExportRecord(row)
	return &rec, nil
}

func toExportRecord(r store.GetExportRow) ExportRecord {
	return ExportRecord{
		ID: r.ID, Kind: r.Kind, Format: r.Format, EscapeFormulas: r.EscapeFormulas, Status: r.Status, RowCount: int(r.RowCount),
		Filename: r.Filename, FileSize: r.FileSize, Error: r.LastError, CreatedBy: r.CreatedBy, ExpiresAt: r.ExpiresAt,
		CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
	}
}

// timeIDCursor reads a (created_at, id) keyset cursor; nil when absent (first page).
func timeIDCursor(after []*string) (*time.Time, *uuid.UUID, error) {
	if after == nil {
		return nil, nil, nil
	}
	if len(after) != 2 || after[0] == nil || after[1] == nil {
		return nil, nil, apierr.InvalidRequest("Invalid page_token")
	}
	ts, err1 := time.Parse(time.RFC3339Nano, *after[0])
	id, err2 := uuid.Parse(*after[1])
	if err1 != nil || err2 != nil {
		return nil, nil, apierr.InvalidRequest("Invalid page_token")
	}
	return &ts, &id, nil
}

func (m *Module) handleListExports(w http.ResponseWriter, r *http.Request) {
	a, err := httpx.RequireActor(r)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	pgKey := pagination.KeyFor("dataio")
	fhash := pagination.FilterHash("exports")
	pageSize, after, _, perr := pagination.KeysetParams(r, pgKey, fhash, 2)
	if perr != nil {
		httpx.Fail(w, r, perr)
		return
	}
	arg := store.ListExportsParams{CreatedBy: a.ID, Kinds: []string{}, MaxRows: int32(pageSize + 1)}
	for code, k := range m.svc.exportKindsCopy() {
		if m.allowed(r.Context(), k.Permission(), nil) {
			arg.Kinds = append(arg.Kinds, code)
		}
	}
	if arg.AfterCreatedAt, arg.AfterID, perr = timeIDCursor(after); perr != nil {
		httpx.Fail(w, r, perr)
		return
	}
	rows, err := store.New(db.CustomPlans(m.svc.DB)).ListExports(r.Context(), arg)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	nextTok := ""
	if len(rows) > pageSize {
		rows = rows[:pageSize]
		last := rows[pageSize-1]
		ts, id := last.CreatedAt.UTC().Format(time.RFC3339Nano), last.ID.String()
		nextTok = pagination.EncodeKeyset(pgKey, fhash, []*string{&ts, &id})
	}
	items := make([]ExportRecord, 0, len(rows))
	for _, row := range rows {
		items = append(items, toExportRecord(store.GetExportRow(row)))
	}
	w.Header().Set("Cache-Control", "no-store")
	httpx.JSON(w, http.StatusOK, pagination.NewPage(items, nextTok, nil))
}

func (m *Module) handleGetExport(w http.ResponseWriter, r *http.Request) {
	a, err := httpx.RequireActor(r)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	id, err := uuid.Parse(chi.URLParam(r, "export_id"))
	if err != nil {
		httpx.Fail(w, r, apierr.NotFound()) // malformed id: 404 like an unknown one (DECISIONS O1)
		return
	}
	rec, err := m.loadExport(r.Context(), id)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	if !m.canReadExport(r.Context(), a, rec.CreatedBy, rec.Kind) {
		httpx.Fail(w, r, apierr.NotFound())
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	httpx.JSON(w, http.StatusOK, rec)
}

func (m *Module) handleDownloadExport(w http.ResponseWriter, r *http.Request) {
	a, err := httpx.RequireActor(r)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	id, err := uuid.Parse(chi.URLParam(r, "export_id"))
	if err != nil {
		httpx.Fail(w, r, apierr.NotFound()) // malformed id: 404 like an unknown one (DECISIONS O1)
		return
	}
	f, err := store.New(m.svc.DB).GetExportFile(r.Context(), id)
	if db.IsNoRows(err) || (err == nil && !m.canReadExport(r.Context(), a, f.CreatedBy, f.Kind)) {
		httpx.Fail(w, r, apierr.NotFound())
		return
	}
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	status, contentType, filename, size, expiresAt := f.Status, f.ContentType, f.Filename, f.FileSize, f.ExpiresAt
	if status == "queued" || status == "running" {
		httpx.Fail(w, r, apierr.New("not_ready"))
		return
	}
	if status == "expired" || m.svc.now().After(expiresAt) || size == 0 {
		httpx.Fail(w, r, apierr.NotFound())
		return
	}
	// AUD-02: every export is audited, the download included (M1: also counted in webkit_security_events_total).
	if m.svc.Audit != nil && m.svc.Tx != nil {
		if err := m.svc.Tx.WithTx(r.Context(), func(tx pgx.Tx) error {
			return m.svc.Audit.InTx(r.Context(), tx, module.AuditEntry{Action: "dataio.export.download", TargetType: "export", TargetID: id,
				Changes: map[string]any{"size": size, "content_type": contentType}})
		}); err != nil {
			httpx.Fail(w, r, err)
			return
		}
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, sanitizeFilename(filename)))
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Length", strconv.FormatInt(size, 10))
	w.WriteHeader(http.StatusOK)
	// Stream the stored file chunk by chunk (ordered by seq) through the FileStore; memory stays bounded.
	if rc, ok, err := m.svc.fileStore().Open(r.Context(), id); err == nil && ok {
		defer func() { _ = rc.Close() }()
		_, _ = io.Copy(w, rc)
		return
	}
	// Files written before exports_chunks existed live in exports.file_data.
	q := store.New(m.svc.DB)
	for off := int64(0); off < size; off += exportChunk {
		chunk, err := q.ReadExportChunk(r.Context(), store.ReadExportChunkParams{ID: id, Off: int32(off + 1), Len: exportChunk})
		if err != nil || len(chunk) == 0 {
			return
		}
		if _, err := w.Write(chunk); err != nil {
			return
		}
	}
}
