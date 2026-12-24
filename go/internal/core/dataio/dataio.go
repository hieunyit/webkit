// Package dataio implements CSV-01..04: two-step CSV import (validate -> commit in single tx with batch_id audit),
// async CSV/JSON export with 24h retention, sync CSV export helper, and OWASP formula injection protection.
package dataio

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"slices"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/hieunyit/webkit/go/internal/core/audit"
	"github.com/hieunyit/webkit/go/internal/core/dataio/store"
	"github.com/hieunyit/webkit/go/internal/platform/besteffort"
	apierr "github.com/hieunyit/webkit/go/internal/platform/errors"
	"github.com/hieunyit/webkit/go/internal/platform/httpx"
	logx "github.com/hieunyit/webkit/go/internal/platform/log"
	"github.com/hieunyit/webkit/go/internal/platform/metrics"
	"github.com/hieunyit/webkit/go/internal/platform/plugingate"
	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/config"
	"github.com/hieunyit/webkit/go/platform/db"
)

const (
	MaxImportBytes = 10 << 20 // 10 MB (CSV-01)
	MaxImportRows  = 5000     // 5,000 rows per import / sync export (CSV-01/02)
	RetentionTTL   = 24 * time.Hour
	// RetentionSchedule runs the retention job every 5 minutes so expired import rows and export files are gone
	// within minutes of expires_at (CSV-01, 7.4), not up to an hour later.
	RetentionSchedule = "*/5 * * * *"

	JobImportValidate = "dataio.import_validate"
	JobImportCommit   = "dataio.import_commit"
	JobExportRun      = "dataio.export_run"
	JobRetention      = "dataio.retention"
)

func init() {
}

// Snapshotter is an optional interface an ImportKind may implement so dataio can detect
// underlying data changes between validate and :commit (412 etag_mismatch, CSV-01).
type Snapshotter interface {
	SnapshotHash(ctx context.Context, scope *module.ScopeRef, params map[string]any) (string, error)
}

type ImportSummary struct {
	ToCreate  int `json:"to_create"`
	ToUpdate  int `json:"to_update"`
	Unchanged int `json:"unchanged"`
	Errors    int `json:"errors"`
}

type ImportRecord struct {
	ID          uuid.UUID       `json:"id"`
	Kind        string          `json:"kind"`
	Mode        string          `json:"mode"`
	ScopeModule string          `json:"scope_module,omitempty"`
	ScopeKind   string          `json:"scope_kind,omitempty"`
	ScopeID     *uuid.UUID      `json:"scope_id,omitempty"`
	Filename    string          `json:"filename,omitempty"`
	FileSize    int64           `json:"file_size"`
	Status      string          `json:"status"`
	Summary     ImportSummary   `json:"summary"`
	BatchID     *uuid.UUID      `json:"batch_id,omitempty"`
	Error       json.RawMessage `json:"error,omitempty"`
	Version     int64           `json:"version"`
	CreatedBy   uuid.UUID       `json:"created_by"`
	ExpiresAt   time.Time       `json:"expires_at"`
	CreatedAt   time.Time       `json:"created_at"`
	UpdatedAt   time.Time       `json:"updated_at"`
}

type ImportRowRecord struct {
	Line     int               `json:"line"`
	Status   string            `json:"status"`
	TargetID *uuid.UUID        `json:"target_id,omitempty"`
	Changes  []map[string]any  `json:"changes"` // required by the contract (ImportRow): [] when none (B7-I)
	Errors   []map[string]any  `json:"errors"`
	RawData  map[string]string `json:"-"`
}

type ExportRecord struct {
	ID             uuid.UUID       `json:"id"`
	Kind           string          `json:"kind"`
	Format         string          `json:"format"`
	EscapeFormulas bool            `json:"escape_formulas"`
	Status         string          `json:"status"`
	RowCount       int             `json:"row_count"`
	Filename       string          `json:"filename,omitempty"`
	FileSize       int64           `json:"file_size"`
	Error          json.RawMessage `json:"error,omitempty"`
	CreatedBy      uuid.UUID       `json:"created_by"`
	ExpiresAt      time.Time       `json:"expires_at"`
	CreatedAt      time.Time       `json:"created_at"`
	UpdatedAt      time.Time       `json:"updated_at"`
}

type Service struct {
	DB      *pgxpool.Pool
	Tx      module.TxRunner
	Authz   module.Authz
	Audit   module.Audit
	Jobs    module.Jobs
	Clock   module.Clock
	Enabled bool
	Files   FileStore    // finished export files; default PGFileStore on core.exports_chunks (S3)
	Log     *slog.Logger // nil = slog.Default()

	mu          sync.RWMutex
	importKinds map[string]module.ImportKind
	exportKinds map[string]module.ExportKind
	kindModule  map[string]string // "import:<code>" / "export:<code>" -> module (plugin gate)
	// Plugins hides the kinds of plugins that are not enabled from new imports/exports (P1). nil = no plugins.
	Plugins plugingate.Gate
	// PluginTx returns the TxRunner of a plugin's own pool (nil while it has none) and whether module is a plugin (P5).
	PluginTx func(module string) (module.TxRunner, bool)
}

func (s *Service) logger() *slog.Logger {
	if s.Log != nil {
		return s.Log
	}
	return slog.Default()
}

func (s *Service) now() time.Time {
	if s.Clock != nil {
		return s.Clock.Now().UTC()
	}
	return time.Now().UTC()
}

func (s *Service) ImportKind(code string) (module.ImportKind, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	k, ok := s.importKinds[code]
	return k, ok
}

func (s *Service) exportKindsCopy() map[string]module.ExportKind {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return maps.Clone(s.exportKinds)
}

func (s *Service) ExportKind(code string) (module.ExportKind, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	k, ok := s.exportKinds[code]
	return k, ok
}

// ValidateImport executes the validation step of an import without mutating business tables (CSV-01).
func (s *Service) ValidateImport(ctx context.Context, importID uuid.UUID) error {
	dbq := store.New(s.DB)
	imp, err := dbq.GetImportForValidation(ctx, importID)
	if db.IsNoRows(err) {
		return nil
	}
	if err != nil {
		return err
	}
	kindCode, createdBy := imp.Kind, imp.CreatedBy
	scopeMod, scopeKind, scopeID, paramsRaw := imp.ScopeModule, imp.ScopeKind, imp.ScopeID, imp.Params
	kind, ok := s.ImportKind(kindCode)
	if !ok {
		return s.failImport(ctx, importID, publicMsg("unknown import kind "+kindCode))
	}
	if s.KindGate("import", kindCode) != nil { // P5: the plugin of this kind was disabled/tripped meanwhile
		return s.failImport(ctx, importID, publicMsg("plugin_disabled: the plugin of import kind "+kindCode+" is not enabled"))
	}
	actCtx := jobActor(ctx, createdBy, imp.TokenRestriction)

	rawRows, err := dbq.ListImportRawRows(ctx, importID)
	if err != nil {
		return err
	}
	type rawRow struct {
		line int
		data map[string]string
	}
	list := make([]rawRow, 0, len(rawRows))
	for _, rr := range rawRows {
		m, err := decodeStored[map[string]string](rr.RawData, fmt.Sprintf("stored data of row %d is unreadable", rr.Line))
		if err != nil {
			return s.failImport(ctx, importID, err)
		}
		list = append(list, rawRow{line: int(rr.Line), data: m})
	}

	var toCreate, toUpdate, unchanged, errCnt int
	now := s.now()
	var scopeRef *module.ScopeRef
	if scopeMod != nil && scopeKind != nil && scopeID != nil {
		scopeRef = &module.ScopeRef{Module: *scopeMod, Kind: *scopeKind, ID: *scopeID}
	}
	params, err := decodeStored[map[string]any](paramsRaw, unreadableParams)
	if err != nil {
		return s.failImport(ctx, importID, err)
	}
	req := module.ImportRequest{Mode: imp.Mode, Scope: scopeRef, Params: params}

	// Validation reads business data on the creator's behalf (EXTERNAL-7 #5), so it needs the same authority as the commit.
	if err := s.recheckAuthority(actCtx, createdBy, imp.TokenRestriction, kind.Permission(), scopeRef); err != nil {
		return s.failImport(ctx, importID, err)
	}

	snapHash := ""
	if sn, ok := kind.(Snapshotter); ok {
		h, err := sn.SnapshotHash(actCtx, scopeRef, params)
		if err != nil {
			return s.failImport(ctx, importID, err)
		}
		snapHash = h
	}

	err = s.Tx.WithTx(ctx, func(tx pgx.Tx) error {
		q := store.New(tx)
		// P3a: results are collected and written with one UPDATE ... FROM unnest(...) (was one UPDATE per row).
		upd := store.MarkImportRowsValidatedParams{ImportID: importID, Lines: make([]int32, 0, len(list)),
			Statuses: make([]string, 0, len(list)), Errors: make([]string, 0, len(list))}
		for _, r := range list {
			ferrs, action, verr := validateRow(actCtx, kind, req, r.data)
			if verr != nil {
				return verr
			}
			if len(ferrs) > 0 {
				errCnt++
				var errArr []map[string]any
				for col, msg := range ferrs {
					errArr = append(errArr, map[string]any{"column": col, "message": msg})
				}
				eb, err := json.Marshal(errArr)
				if err != nil {
					return err
				}
				upd.Lines, upd.Statuses, upd.Errors = append(upd.Lines, int32(r.line)), append(upd.Statuses, "error"), append(upd.Errors, string(eb))
				continue
			}
			// Legacy kinds count every valid row as a create; module.ImportKindV2 reports create/update/unchanged.
			switch action {
			case "update":
				toUpdate++
			case "unchanged":
				unchanged++
			default:
				action = "create"
				toCreate++
			}
			upd.Lines, upd.Statuses, upd.Errors = append(upd.Lines, int32(r.line)), append(upd.Statuses, action), append(upd.Errors, "[]")
		}
		if len(upd.Lines) > 0 {
			if err := q.MarkImportRowsValidated(ctx, upd); err != nil {
				return err
			}
		}
		return q.MarkImportReady(ctx, store.MarkImportReadyParams{
			ID: importID, ToCreate: int32(toCreate), ToUpdate: int32(toUpdate), Unchanged: int32(unchanged),
			ErrorsCount: int32(errCnt), SnapshotHash: snapHash, Now: now,
		})
	})
	if err != nil {
		return s.failImport(ctx, importID, err)
	}
	return nil
}

// validateRow calls ImportKindV2.ValidateRowV2 (mode/scope/params, row action) or the legacy ValidateRow.
func validateRow(ctx context.Context, kind module.ImportKind, req module.ImportRequest, row map[string]string) (map[string]string, string, error) {
	if k2, ok := kind.(module.ImportKindV2); ok {
		plan, err := k2.ValidateRowV2(ctx, req, row)
		return plan.Errors, plan.Action, err
	}
	ferrs, err := kind.ValidateRow(ctx, row)
	return ferrs, "", err
}

// commitRow calls ImportKindV2.CommitRowV2 or the legacy CommitRow.
func commitRow(ctx context.Context, tx pgx.Tx, kind module.ImportKind, req module.ImportRequest, row map[string]string) error {
	if k2, ok := kind.(module.ImportKindV2); ok {
		return k2.CommitRowV2(ctx, tx, req, row)
	}
	return kind.CommitRow(ctx, tx, row)
}

// SupportsMode reports whether kind accepts an import mode: legacy kinds accept every mode, ImportKindV2 only Modes().
func SupportsMode(kind module.ImportKind, mode string) bool {
	k2, ok := kind.(module.ImportKindV2)
	return !ok || slices.Contains(k2.Modes(), mode)
}

// CommitImport commits all valid rows inside ONE single transaction with a shared batch_id audit record (CSV-01, CSV-04).
func (s *Service) CommitImport(ctx context.Context, importID uuid.UUID, skipErrors bool) error {
	imp, err := store.New(s.DB).GetImportForCommit(ctx, importID)
	if db.IsNoRows(err) {
		return nil
	}
	if err != nil {
		return err
	}
	kindCode, snapHash, createdBy := imp.Kind, imp.SnapshotHash, imp.CreatedBy
	scopeMod, scopeKind, scopeID, paramsRaw := imp.ScopeModule, imp.ScopeKind, imp.ScopeID, imp.Params
	kind, ok := s.ImportKind(kindCode)
	if !ok {
		return s.failImport(ctx, importID, publicMsg("unknown import kind "+kindCode))
	}
	if s.KindGate("import", kindCode) != nil { // P5: the plugin of this kind was disabled/tripped meanwhile
		return s.failImport(ctx, importID, publicMsg("plugin_disabled: the plugin of import kind "+kindCode+" is not enabled"))
	}
	actCtx := jobActor(ctx, createdBy, imp.TokenRestriction)
	var scopeRef *module.ScopeRef
	if scopeMod != nil && scopeKind != nil && scopeID != nil {
		scopeRef = &module.ScopeRef{Module: *scopeMod, Kind: *scopeKind, ID: *scopeID}
	}
	params, err := decodeStored[map[string]any](paramsRaw, unreadableParams)
	if err != nil {
		return s.failImport(ctx, importID, err)
	}
	req := module.ImportRequest{Mode: imp.Mode, Scope: scopeRef, Params: params}

	// EXT M6: authority is re-checked when the commit runs (it may be minutes after validation): the creator must
	// still be active, the API token that created the import must still be live, and the kind's permission must
	// still hold at the import's scope (with the token restriction re-applied).
	if err := s.recheckAuthority(actCtx, createdBy, imp.TokenRestriction, kind.Permission(), scopeRef); err != nil {
		return s.failImport(ctx, importID, err)
	}

	if sn, ok := kind.(Snapshotter); ok && snapHash != "" {
		curHash, err := sn.SnapshotHash(actCtx, scopeRef, params)
		if err != nil {
			return s.failImport(ctx, importID, err)
		}
		if curHash != snapHash {
			return s.failImport(ctx, importID, publicMsg("etag_mismatch: data changed since validation"))
		}
	}

	rawRows, err := store.New(s.DB).ListImportRawRows(ctx, importID)
	if err != nil {
		return err
	}
	type commitItem struct {
		line   int
		status string
		data   map[string]string
	}
	items := make([]commitItem, 0, len(rawRows))
	for _, rr := range rawRows {
		data, err := decodeStored[map[string]string](rr.RawData, fmt.Sprintf("stored data of row %d is unreadable", rr.Line))
		if err != nil {
			return s.failImport(ctx, importID, err)
		}
		items = append(items, commitItem{line: int(rr.Line), status: rr.Status, data: data})
	}

	batchID, err := uuid.NewV7()
	if err != nil {
		batchID = uuid.New()
	}
	commitCtx := WithBatchID(actCtx, batchID)
	now := s.now()
	committed := 0
	skipped := 0

	// Q1: the row audit entries are buffered and appended at the end of the rows (audit.Deferred), so under
	// tamper_evidence=hash_chain the chain head is locked once for one batched append instead of from the first row
	// to the commit (an import of 5000 rows held it for the whole loop, blocking every audited write in the system).
	rowAudits := &audit.Deferred{}
	rowCtx := audit.WithDeferred(commitCtx, rowAudits)
	commitRows := func(tx pgx.Tx) error {
		committed, skipped = 0, 0
		rowAudits.Truncate(0)
		for _, it := range items {
			if it.status == "error" {
				if !skipErrors {
					return publicMsg(fmt.Sprintf("row %d has validation error", it.line))
				}
				skipped++
				continue
			}
			if it.status == "unchanged" {
				continue
			}
			if err := commitRow(rowCtx, tx, kind, req, it.data); err != nil {
				return rowError{line: it.line, err: err}
			}
			committed++
		}
		return rowAudits.Flush(tx)
	}
	// P5: a plugin's rows belong to its own login role, so its rows (and their audit entries, through core_api) are
	// committed in one transaction on the plugin pool first; the core bookkeeping (summary audit, status) follows in
	// a core transaction. The two never overlap: both take the audit chain head lock.
	pluginRows := false
	if tr, isPlugin := s.pluginRunner("import", kindCode); isPlugin {
		if tr == nil {
			return fmt.Errorf("dataio: plugin of import kind %s has no database pool yet (retried)", kindCode)
		}
		if err := tr.WithTx(ctx, commitRows); err != nil {
			return s.failImport(ctx, importID, err)
		}
		pluginRows = true
	}
	err = s.Tx.WithTx(ctx, func(tx pgx.Tx) error {
		if !pluginRows {
			if err := commitRows(tx); err != nil {
				return err
			}
		}
		if s.Audit != nil {
			if err := s.Audit.InTx(commitCtx, tx, module.AuditEntry{
				Action:     "dataio.import.commit",
				TargetType: "import",
				TargetID:   importID,
				Changes: map[string]any{
					"kind":      kindCode,
					"batch_id":  batchID.String(),
					"committed": committed,
					"skipped":   skipped,
				},
			}); err != nil {
				return err
			}
		}
		return store.New(tx).MarkImportSucceeded(ctx, store.MarkImportSucceededParams{ID: importID, BatchID: &batchID, Now: now})
	})
	if err != nil {
		return s.failImport(ctx, importID, err)
	}
	return nil
}

// publicMsg is a fixed, safe-to-show failure text (never built from a driver error).
type publicMsg string

func (m publicMsg) Error() string { return string(m) }

// failure builds the stored/returned error object. Only publicMsg and 4xx *apierr.Error text is kept; the full cause
// goes to the log with the record id (SEC-10, SECREV L3).
func failure(ctx context.Context, what string, id uuid.UUID, cause error) []byte {
	code, detail := apierr.Public(cause)
	var pm publicMsg
	if errors.As(cause, &pm) {
		code, detail = apierr.CodeInternal, string(pm)
	}
	var re rowError
	if errors.As(cause, &re) {
		detail = fmt.Sprintf("row %d", re.line)
	}
	logx.FromContext(ctx).Error("dataio job failed", what+"_id", id.String(), "error", cause)
	eb, _ := json.Marshal(map[string]any{"code": code, "detail": detail}) //nolint:errcheck // a map of strings cannot fail to marshal
	return eb
}

func (s *Service) failImport(ctx context.Context, id uuid.UUID, cause error) error {
	return store.New(s.DB).MarkImportFailed(ctx, store.MarkImportFailedParams{ID: id, LastError: failure(ctx, "import", id, cause), Now: s.now()})
}

// RunExport executes a queued export job, writing CSV (with formula escaping) or JSON (CSV-02, CSV-03).
func (s *Service) RunExport(ctx context.Context, exportID uuid.UUID) error {
	exp, err := store.New(s.DB).StartExport(ctx, store.StartExportParams{ID: exportID, Now: s.now()})
	if db.IsNoRows(err) {
		return nil
	}
	if err != nil {
		return err
	}
	kindCode, format, filterRaw, escapeFormulas, createdBy := exp.Kind, exp.Format, exp.Filter, exp.EscapeFormulas, exp.CreatedBy
	kind, ok := s.ExportKind(kindCode)
	if !ok {
		return s.failExport(ctx, exportID, publicMsg("unknown export kind "+kindCode))
	}
	if s.KindGate("export", kindCode) != nil { // P5: the plugin of this kind was disabled/tripped meanwhile
		return s.failExport(ctx, exportID, publicMsg("plugin_disabled: the plugin of export kind "+kindCode+" is not enabled"))
	}
	params, err := decodeStored[map[string]any](filterRaw, "stored export filter is unreadable")
	if err != nil { // never export with an empty filter: that returns every row
		return s.failExport(ctx, exportID, err)
	}
	actCtx := jobActor(ctx, createdBy, exp.TokenRestriction)
	// EXTERNAL-7 #5: as for imports, the job may run long after the request: creator, token and permission are re-checked.
	if err := s.recheckAuthority(actCtx, createdBy, exp.TokenRestriction, kind.Permission(), nil); err != nil {
		return s.failExport(ctx, exportID, err)
	}
	cols := kind.Columns()

	// Stream: rows go from the ExportKind straight into a chunk writer that appends to core.exports.file_data, so memory
	// stays bounded by exportChunk no matter how many rows are exported (no full-file buffer, no []record).
	fw, err := s.fileStore().Create(ctx, exportID)
	if err != nil {
		return s.failExport(ctx, exportID, err)
	}
	defer func() { _ = fw.Close() }()
	cw := &chunkWriter{w: fw}
	rowCount := 0
	var contentType, ext string

	if format == "json" {
		contentType, ext = "application/json", "json"
		cw.buf.WriteByte('[')
		werr := kind.Write(actCtx, params, func(rec []string) error {
			obj := make(map[string]string, len(cols))
			for i, c := range cols {
				if i < len(rec) {
					obj[c.Key] = rec[i]
				}
			}
			var one bytes.Buffer
			enc := json.NewEncoder(&one)
			enc.SetEscapeHTML(false)
			if err := enc.Encode(obj); err != nil {
				return err
			}
			if rowCount > 0 {
				cw.buf.WriteByte(',')
			}
			cw.buf.Write(bytes.TrimRight(one.Bytes(), "\n"))
			rowCount++
			return cw.flushIfFull()
		})
		if werr != nil {
			return s.failExport(ctx, exportID, werr)
		}
		cw.buf.WriteString("]\n")
	} else {
		contentType, ext = "text/csv; charset=utf-8", "csv"
		w := csv.NewWriter(&cw.buf)
		header := make([]string, len(cols))
		for i, c := range cols {
			header[i] = c.Key
		}
		if err := w.Write(header); err != nil {
			return s.failExport(ctx, exportID, err)
		}
		werr := kind.Write(actCtx, params, func(rec []string) error {
			out := make([]string, len(rec))
			for i, cell := range rec {
				if escapeFormulas {
					out[i] = EscapeCell(cell)
				} else {
					out[i] = cell
				}
			}
			rowCount++
			if err := w.Write(out); err != nil {
				return err
			}
			w.Flush()
			return cw.flushIfFull()
		})
		if werr != nil {
			return s.failExport(ctx, exportID, werr)
		}
		w.Flush()
		if err := w.Error(); err != nil {
			return s.failExport(ctx, exportID, err)
		}
	}
	if err := cw.flush(); err != nil {
		return s.failExport(ctx, exportID, err)
	}

	fname := fmt.Sprintf("%s-%s.%s", sanitizeFilename(kindCode), exportID.String()[:8], ext)
	return store.New(s.DB).MarkExportSucceeded(ctx, store.MarkExportSucceededParams{
		ID: exportID, RowCount: int32(rowCount), ContentType: contentType, Filename: fname,
		FileSize: cw.size, Now: s.now(),
	})
}

// exportChunk bounds the bytes held in memory while writing an export and per read while downloading it.
const exportChunk = 256 << 10

// chunkWriter accumulates output in buf and appends it to the export row each time it reaches exportChunk.
type chunkWriter struct {
	w    io.Writer
	buf  bytes.Buffer
	size int64
}

func (c *chunkWriter) flushIfFull() error {
	if c.buf.Len() < exportChunk {
		return nil
	}
	return c.flush()
}

func (c *chunkWriter) flush() error {
	if c.buf.Len() == 0 {
		return nil
	}
	if _, err := c.w.Write(c.buf.Bytes()); err != nil {
		return err
	}
	c.size += int64(c.buf.Len())
	c.buf.Reset()
	return nil
}

func (s *Service) fileStore() FileStore {
	if s.Files != nil {
		return s.Files
	}
	return PGFileStore{DB: s.DB}
}

func (s *Service) failExport(ctx context.Context, id uuid.UUID, cause error) error {
	besteffort.Do(ctx, besteffort.OpHousekeeping, s.fileStore().Delete(ctx, id), "kind", "export_file_delete")
	return store.New(s.DB).MarkExportFailed(ctx, store.MarkExportFailedParams{ID: id, LastError: failure(ctx, "export", id, cause), Now: s.now()})
}

// WriteSyncCSV streams up to 5,000 rows directly as text/csv for endpoints supporting Accept: text/csv (CSV-02).
func (s *Service) WriteSyncCSV(ctx context.Context, w http.ResponseWriter, kind module.ExportKind, params map[string]any, escapeFormulas bool) error {
	if s.Authz != nil {
		if err := s.Authz.Check(ctx, kind.Permission(), nil); err != nil {
			return err
		}
	}
	cols := kind.Columns()
	var buf bytes.Buffer
	cw := csv.NewWriter(&buf)
	header := make([]string, len(cols))
	for i, c := range cols {
		header[i] = c.Key
	}
	if err := cw.Write(header); err != nil {
		return err
	}
	rows := 0
	if err := kind.Write(ctx, params, func(rec []string) error {
		rows++
		if rows > MaxImportRows {
			return apierr.PayloadTooLarge().WithDetail("Direct export is limited to 5,000 rows; use POST /exports").With("max_rows", MaxImportRows)
		}
		out := make([]string, len(rec))
		for i, cell := range rec {
			if escapeFormulas {
				out[i] = EscapeCell(cell)
			} else {
				out[i] = cell
			}
		}
		return cw.Write(out)
	}); err != nil {
		return err
	}
	cw.Flush()
	if err := cw.Error(); err != nil {
		return err
	}
	if s.Audit != nil && s.Tx != nil {
		// Best effort by owner decision (CQ-Q1): the export is served, the missing entry is logged and counted.
		besteffort.Do(logx.WithLogger(ctx, s.logger()), besteffort.OpCSVExportAudit, s.Tx.WithTx(ctx, func(tx pgx.Tx) error {
			return s.Audit.InTx(ctx, tx, module.AuditEntry{
				Action:     "dataio.export.sync",
				TargetType: "export_kind",
				Changes:    map[string]any{"kind": kind.Code(), "rows": rows, "format": "csv"},
			})
		}), "kind", kind.Code())
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s.csv"`, sanitizeFilename(kind.Code())))
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, err := w.Write(buf.Bytes())
	return err
}

// RunRetention expires imports/exports past expires_at and drops their data right away (CSV-01/02, spec 7.4): import
// rows and export files go at expiry; only the export metadata row stays RetentionTTL longer (status "expired").
func (s *Service) RunRetention(ctx context.Context) (int64, error) {
	now := s.now()
	purgeBefore := now.Add(-RetentionTTL)
	var total int64

	q := store.New(s.DB)
	// R2-S7: stored files go through FileStore.Delete (an object-storage store has no cascade). An export whose file
	// could not be deleted is logged, counted (webkit_export_file_delete_failures_total) and left unexpired, so the
	// next run retries it; its row is never marked expired or purged while the file may still exist (P6).
	rows, err := s.DB.Query(ctx, `SELECT id FROM core.exports WHERE expires_at < $1 AND status <> 'expired'`, now)
	if err != nil {
		return total, err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	if err != nil {
		return total, err
	}
	skip := []uuid.UUID{} // never nil: `id <> ALL(NULL)` would match nothing
	for _, id := range ids {
		if err := s.fileStore().Delete(ctx, id); err != nil {
			metrics.ExportFileDeleteFailures.Inc()
			s.logger().Error("export file delete failed; retried on the next retention run", "target_type", "export", "target_id", id, "err", err)
			skip = append(skip, id)
		}
	}
	for _, run := range []func() (int64, error){
		func() (int64, error) { return q.ExpireImports(ctx, now) },
		func() (int64, error) { return q.PurgeImportRows(ctx, now) },
		func() (int64, error) { return q.ExpireExports(ctx, store.ExpireExportsParams{Now: now, Skip: skip}) },
		func() (int64, error) {
			return q.PurgeExports(ctx, store.PurgeExportsParams{PurgeBefore: purgeBefore, Skip: skip})
		},
	} {
		n, err := run()
		if err != nil {
			return total, err
		}
		total += n
	}
	return total, nil
}

type batchCtxKey struct{}

func WithBatchID(ctx context.Context, id uuid.UUID) context.Context {
	// CSV-04: also set the audit package's key so every audit entry of the batch records batch_id.
	return audit.WithBatchID(context.WithValue(ctx, batchCtxKey{}, id), id)
}
func BatchIDFrom(ctx context.Context) (uuid.UUID, bool) {
	id, ok := ctx.Value(batchCtxKey{}).(uuid.UUID)
	return id, ok
}

func sha256Hex(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// Module is the core dataio (import/export) component.
type Module struct {
	module.Base
	svc *Service
}

func New() *Module {
	return &Module{svc: &Service{
		Enabled:     true,
		importKinds: map[string]module.ImportKind{},
		exportKinds: map[string]module.ExportKind{},
	}}
}

func Component() module.Module { return New() }

func (m *Module) Name() string      { return "dataio" }
func (m *Module) IsCore()           {}
func (m *Module) Service() *Service { return m.svc }

func (m *Module) AuditActions() []module.AuditAction {
	return []module.AuditAction{
		{Code: "dataio.import.commit", Label: module.I18n{"vi": "Nhập dữ liệu CSV", "en": "Commit CSV import"}},
		{Code: "dataio.export.create", Label: module.I18n{"vi": "Tạo yêu cầu xuất dữ liệu", "en": "Create data export"}},
		{Code: "dataio.export.sync", Label: module.I18n{"vi": "Xuất dữ liệu CSV trực tiếp", "en": "Direct CSV export"}},
		{Code: "dataio.export.download", Label: module.I18n{"vi": "Tải tệp xuất dữ liệu", "en": "Download data export"}},
	}
}

func (m *Module) Jobs() []module.JobHandler {
	return []module.JobHandler{
		{
			Name: JobImportValidate,
			Handle: func(ctx context.Context, j module.Job) error {
				var p struct {
					ImportID uuid.UUID `json:"import_id"`
				}
				if err := json.Unmarshal(j.Payload, &p); err != nil {
					return err
				}
				return m.svc.ValidateImport(ctx, p.ImportID)
			},
		},
		{
			Name: JobImportCommit,
			Handle: func(ctx context.Context, j module.Job) error {
				var p struct {
					ImportID   uuid.UUID `json:"import_id"`
					SkipErrors bool      `json:"skip_errors"`
				}
				if err := json.Unmarshal(j.Payload, &p); err != nil {
					return err
				}
				return m.svc.CommitImport(ctx, p.ImportID, p.SkipErrors)
			},
		},
		{
			Name: JobExportRun,
			Handle: func(ctx context.Context, j module.Job) error {
				var p struct {
					ExportID uuid.UUID `json:"export_id"`
				}
				if err := json.Unmarshal(j.Payload, &p); err != nil {
					return err
				}
				return m.svc.RunExport(ctx, p.ExportID)
			},
		},
		{
			Name:     JobRetention,
			Schedule: RetentionSchedule,
			Handle: func(ctx context.Context, _ module.Job) error {
				_, err := m.svc.RunRetention(ctx)
				return err
			},
		},
	}
}

func (m *Module) SetRegistry(r module.Registry) error {
	m.svc.mu.Lock()
	defer m.svc.mu.Unlock()
	m.svc.importKinds = map[string]module.ImportKind{}
	m.svc.exportKinds = map[string]module.ExportKind{}
	m.svc.kindModule = map[string]string{}
	for _, ext := range r.Extensions {
		for _, ik := range ext.ImportKinds {
			m.svc.importKinds[ik.Code()] = ik
			m.svc.kindModule["import:"+ik.Code()] = ext.Module
		}
		for _, ek := range ext.ExportKinds {
			m.svc.exportKinds[ek.Code()] = ek
			m.svc.kindModule["export:"+ek.Code()] = ext.Module
		}
	}
	return nil
}

// SetPluginTx installs the plugin pool lookup (P5, the same lookup as privacy.Module.SetPluginTx): the import
// kinds of plugins then commit their rows on the plugin's own pool instead of inside the core transaction.
func (m *Module) SetPluginTx(f func(module string) (module.TxRunner, bool)) { m.svc.PluginTx = f }

// pluginRunner returns the plugin pool of the module owning kind code (dir "import"/"export") and whether it is a
// plugin.
func (s *Service) pluginRunner(dir, code string) (module.TxRunner, bool) {
	if s.PluginTx == nil {
		return nil, false
	}
	s.mu.RLock()
	mod := s.kindModule[dir+":"+code]
	s.mu.RUnlock()
	if mod == "" {
		return nil, false
	}
	return s.PluginTx(mod)
}

// SetPluginGate implements plugingate.Aware.
func (m *Module) SetPluginGate(g plugingate.Gate) { m.svc.Plugins = g }

// KindGate returns the 404 plugin_disabled problem when the import ("import") or export ("export") kind code
// belongs to a plugin that is not enabled; nil otherwise. New imports/exports and :commit are refused, and the
// validate/commit/export jobs fail the record when the plugin was gated after it was queued (P5).
func (s *Service) KindGate(dir, code string) error {
	if s.Plugins == nil {
		return nil
	}
	s.mu.RLock()
	mod := s.kindModule[dir+":"+code]
	s.mu.RUnlock()
	if mod == "" || s.Plugins.Active(mod) {
		return nil
	}
	return apierr.New(apierr.CodePluginDisabled).With("plugin", mod).With("state", s.Plugins.State(mod))
}

// KindActive reports whether the kind's module is active (GET /meta lists only those).
func (s *Service) KindActive(dir, code string) bool { return s.KindGate(dir, code) == nil }

func (m *Module) Init(_ context.Context, d module.Deps) error {
	m.svc.DB = d.DB
	m.svc.Tx = d.Tx
	m.svc.Authz = d.Authz
	m.svc.Audit = d.Audit
	m.svc.Jobs = d.Jobs
	m.svc.Clock = d.Clock
	m.svc.Log = d.Log
	if root := config.RootOf(d.Config); root != nil {
		m.svc.Enabled = root.Feature("csv_import") // features.csv_import (CSV-01)
	} else if d.Config != nil {
		m.svc.Enabled = d.Config.Bool("csv_import", true)
	}
	return nil
}

func (m *Module) Routes(r module.Router) {
	p := module.Authenticated()                // per-kind permissions & ownership enforced inside handlers
	on := func() bool { return m.svc.Enabled } // features.csv_import=false turns the import routes off (CSV-01)
	r.POST("/imports", httpx.Gate(on, m.handleCreateImport), p)
	r.GET("/imports", httpx.Gate(on, m.handleListImports), p)
	r.GET("/imports/{import_id}", httpx.Gate(on, m.handleGetImport), p)
	r.GET("/imports/{import_id}/rows", httpx.Gate(on, m.handleListImportRows), p)
	r.POST("/imports/{import_id}:commit", httpx.Gate(on, m.handleCommitImport), p)
	r.POST("/imports/{import_id}:cancel", httpx.Gate(on, m.handleCancelImport), p)
	r.GET("/import-kinds/{kind}/template", httpx.Gate(on, m.handleImportTemplate), p)

	r.POST("/exports", m.handleCreateExport, p)
	r.GET("/exports", m.handleListExports, p)
	r.GET("/exports/{export_id}", m.handleGetExport, p)
	r.GET("/exports/{export_id}/file", m.handleDownloadExport, p)
}

// rowError tags a commit failure with its CSV line; only the line number is shown to the user.
type rowError struct {
	line int
	err  error
}

func (e rowError) Error() string { return fmt.Sprintf("row %d: %v", e.line, e.err) }
func (e rowError) Unwrap() error { return e.err }

// recheckAuthority is the run-time authority check of EXT M6 (validate, commit, export and POST /imports/{id}:commit): the
// creator is still active, its API token still live, and it still holds the kind's permission.
func (s *Service) recheckAuthority(ctx context.Context, userID uuid.UUID, restriction []byte, perm string, scope *module.ScopeRef) error {
	var tokenID *uuid.UUID
	if len(restriction) > 0 {
		var tr tokenRestriction
		if err := json.Unmarshal(restriction, &tr); err != nil {
			return apierr.PermissionDenied(perm)
		}
		tokenID = &tr.TokenID
	}
	ok, err := store.New(s.DB).ImportActorStillValid(ctx, store.ImportActorStillValidParams{UserID: userID, TokenID: tokenID, Now: s.now()})
	if err != nil {
		return err
	}
	if !ok {
		return apierr.PermissionDenied(perm)
	}
	if s.Authz != nil && perm != "" {
		if err := s.Authz.Check(ctx, perm, scope); err != nil {
			return apierr.PermissionDenied(perm)
		}
	}
	return nil
}
