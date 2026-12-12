package backend

// Attachments of a resource (R3): the reference use of Deps.Storage, go/platform/upload and go/platform/twophase.
//
//   - Upload (POST /resources/{id}/attachments): twophase "attachment.put": a pending attachment row and the pending
//     operation in one transaction, the multipart body streamed into Storage (size limit, sniffed type allowlist,
//     antivirus), then the row is committed with the audit entry inventory.file_uploaded. A crash after the put is
//     committed by the reconciler (the object exists), a crash before it is rolled back (no object).
//   - Delete (DELETE /resources/{id}/attachments/{attachment_id}): a saga over events. The handler marks the row
//     deleting and publishes inventory.attachment.deleted with the audit entry in one transaction; the subscription
//     deletes the object (Storage audits storage.object.delete) then the row. At-least-once delivery + idempotent
//     steps: a crash anywhere is finished by the redelivery.
//   - Orphans: the inventory.attachments collector deletes objects under attachments/ that no row references (a
//     resource deleted with its rows by ON DELETE CASCADE, a lost event) after a grace period.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/db"
	apierr "github.com/hieunyit/webkit/go/platform/errors"
	"github.com/hieunyit/webkit/go/platform/httpx"
	"github.com/hieunyit/webkit/go/platform/twophase"
	"github.com/hieunyit/webkit/go/platform/upload"
)

const (
	opAttachmentPut      = "attachment.put"
	eventAttachmentGone  = "inventory.attachment.deleted"
	jobAttachmentsRecon  = "inventory.attachments_reconcile"
	subAttachmentCleanup = "inventory.attachment_cleanup"
	auditFileUploaded    = "inventory.file_uploaded"
	auditFileDeleted     = "inventory.file_deleted"
	attachmentPrefix     = "attachments/"
	// MaxAttachmentBytes is the per-file limit of the upload route (capabilities.storage.max_object_mb is 10).
	MaxAttachmentBytes = 10 << 20
	// MaxAttachments per resource.
	MaxAttachments = 50
	downloadTTL    = 10 * time.Minute
)

// attachmentTypes is the sniffed-type allowlist of uploads.
var attachmentTypes = append(append([]string{}, upload.Images...), "application/pdf", "text/plain", "text/csv",
	upload.DocxType, upload.XlsxType)

// Attachment is the API shape (inventory.openapi.yaml#/components/schemas/Attachment).
type Attachment struct {
	ID                uuid.UUID `json:"id"`
	ResourceID        uuid.UUID `json:"resource_id"`
	Filename          string    `json:"filename"`
	ContentType       string    `json:"content_type"`
	Size              int64     `json:"size"`
	SHA256            string    `json:"sha256"`
	CreatedAt         time.Time `json:"created_at"`
	DownloadURL       string    `json:"download_url"`
	DownloadExpiresAt time.Time `json:"download_expires_at"`
}

// attachmentOp is the payload of an attachment.put operation.
type attachmentOp struct {
	AttachmentID uuid.UUID `json:"attachment_id"`
	ResourceID   uuid.UUID `json:"resource_id"`
	Key          string    `json:"key"`
}

func attachmentKey(resourceID, id uuid.UUID) string {
	return attachmentPrefix + resourceID.String() + "/" + id.String()
}

// attachmentRunner is the twophase runner of the module (inventory.pending_ops).
func (m *InventoryModule) attachmentRunner() *twophase.Runner {
	return &twophase.Runner{Tx: m.deps.Tx, Table: "inventory.pending_ops", Log: m.log, Now: m.now,
		Handlers: map[string]twophase.Handler{opAttachmentPut: {
			// Reconciler after a crash: the upload body is gone, so "retry" means "did the put happen?".
			External: func(ctx context.Context, op twophase.Op) error {
				var p attachmentOp
				if err := op.Decode(&p); err != nil {
					return twophase.Permanent(err)
				}
				if _, err := m.deps.Storage.Stat(ctx, p.Key); err != nil {
					if errors.Is(err, module.ErrNotFound) {
						return twophase.Permanent(err)
					}
					return err
				}
				return nil
			},
			Commit: m.commitAttachment,
			Undo: func(ctx context.Context, op twophase.Op) error {
				var p attachmentOp
				if err := op.Decode(&p); err != nil {
					return nil
				}
				return m.deps.Storage.Delete(ctx, p.Key)
			},
			Rollback: func(ctx context.Context, tx pgx.Tx, op twophase.Op) error {
				var p attachmentOp
				if err := op.Decode(&p); err != nil {
					return nil
				}
				_, err := tx.Exec(ctx, `DELETE FROM inventory.attachments WHERE id = $1 AND status = 'pending'`, p.AttachmentID)
				return err
			},
			MaxAttempts: 3,
		}}}
}

// commitAttachment fills the row from the stored object, commits it and records inventory.file_uploaded.
func (m *InventoryModule) commitAttachment(ctx context.Context, tx pgx.Tx, op twophase.Op) error {
	var p attachmentOp
	if err := op.Decode(&p); err != nil {
		return err
	}
	info, err := m.deps.Storage.Stat(ctx, p.Key)
	if err != nil {
		return err
	}
	tag, err := tx.Exec(ctx, `UPDATE inventory.attachments SET status = 'committed', filename = $2, content_type = $3, size = $4,
		sha256 = $5 WHERE id = $1 AND status = 'pending'`, p.AttachmentID, info.Filename, info.ContentType, info.Size, info.SHA256)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return twophase.Permanent(fmt.Errorf("attachment %s is no longer pending", p.AttachmentID))
	}
	return m.deps.Record(ctx, tx, &module.Change{Audit: module.AuditEntry{Action: auditFileUploaded, TargetType: "resource",
		TargetID: p.ResourceID, Changes: map[string]any{"attachment_id": p.AttachmentID.String(), "filename": info.Filename,
			"content_type": info.ContentType, "size": info.Size}}})
}

func attachmentID(r *http.Request) (uuid.UUID, error) {
	id, err := uuid.Parse(chi.URLParam(r, "attachment_id"))
	if err != nil {
		return uuid.Nil, apierr.NotFound()
	}
	return id, nil
}

// resourceExists answers 404 for an unknown resource (the router already checked the scope of a known one).
func (m *InventoryModule) resourceExists(ctx context.Context, id uuid.UUID) error {
	var ok bool
	if err := m.pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM inventory.resources WHERE id = $1)`, id).Scan(&ok); err != nil {
		return err
	}
	if !ok {
		return apierr.NotFound()
	}
	return nil
}

// ---- POST /resources/{resource_id}/attachments (multipart/form-data, field "file") ----

func (m *InventoryModule) handleUploadAttachment(w http.ResponseWriter, r *http.Request) {
	if !m.storageReady(w, r) {
		return
	}
	ctx := r.Context()
	rid := resourceID(r)
	if err := m.resourceExists(ctx, rid); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	var n int
	if err := m.pool.QueryRow(ctx, `SELECT count(*) FROM inventory.attachments WHERE resource_id = $1`, rid).Scan(&n); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	if n >= MaxAttachments {
		httpx.Fail(w, r, apierr.New(apierr.CodeStorageQuotaExceeded).WithDetail(fmt.Sprintf("at most %d attachments per resource", MaxAttachments)))
		return
	}
	aid := uuid.New()
	p := attachmentOp{AttachmentID: aid, ResourceID: rid, Key: attachmentKey(rid, aid)}
	var createdBy *uuid.UUID
	if a, ok := module.ActorFrom(ctx); ok {
		createdBy = &a.ID
	}
	runner := m.attachmentRunner()
	var uploadErr error
	op, err := runner.RunWith(ctx, opAttachmentPut, "", p,
		func(ctx context.Context, tx pgx.Tx, _ twophase.Op) error {
			_, err := tx.Exec(ctx, `INSERT INTO inventory.attachments (id, resource_id, storage_key, created_by) VALUES ($1, $2, $3, $4)`,
				aid, rid, p.Key, createdBy)
			return err
		},
		func(ctx context.Context, _ twophase.Op) error {
			_, uploadErr = upload.Store(r, m.deps.Storage, p.Key, upload.Options{MaxBytes: MaxAttachmentBytes,
				Allowed: attachmentTypes, Scan: true})
			return uploadErr
		})
	if uploadErr != nil { // rejected upload (type, size, virus, quota): nothing to keep, roll back now
		if aerr := runner.Abort(context.WithoutCancel(ctx), op); aerr != nil {
			m.log.Warn("attachment abort failed; the reconciler will roll it back", "err", aerr)
		}
		httpx.Fail(w, r, uploadErr)
		return
	}
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	att, err := m.getAttachment(ctx, rid, aid)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	w.Header().Set("Location", "/api/v1/resources/"+rid.String()+"/attachments/"+aid.String())
	httpx.JSON(w, http.StatusCreated, att)
}

const attachmentCols = `id, resource_id, storage_key, filename, content_type, size, sha256, created_at`

func (m *InventoryModule) scanAttachment(ctx context.Context, row pgx.Row) (Attachment, error) {
	var a Attachment
	var key string
	if err := row.Scan(&a.ID, &a.ResourceID, &key, &a.Filename, &a.ContentType, &a.Size, &a.SHA256, &a.CreatedAt); err != nil {
		return a, err
	}
	u, err := m.deps.Storage.PresignGet(ctx, key, module.PresignOptions{TTL: downloadTTL})
	if err != nil && !errors.Is(err, module.ErrNotFound) {
		return a, err
	}
	a.DownloadURL, a.DownloadExpiresAt = u, m.now().Add(downloadTTL)
	return a, nil
}

func (m *InventoryModule) getAttachment(ctx context.Context, rid, aid uuid.UUID) (Attachment, error) {
	a, err := m.scanAttachment(ctx, m.pool.QueryRow(ctx, `SELECT `+attachmentCols+` FROM inventory.attachments
		WHERE id = $1 AND resource_id = $2 AND status = 'committed'`, aid, rid))
	if db.IsNoRows(err) {
		return a, apierr.NotFound()
	}
	return a, err
}

// ---- GET /resources/{resource_id}/attachments (one page: at most MaxAttachments per resource) ----

type attachmentPage struct {
	Items         []Attachment `json:"items"`
	NextPageToken string       `json:"next_page_token,omitempty"`
}

func (m *InventoryModule) handleListAttachments(w http.ResponseWriter, r *http.Request) {
	if !m.storageReady(w, r) {
		return
	}
	ctx := r.Context()
	rid := resourceID(r)
	if err := m.resourceExists(ctx, rid); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	rows, err := m.pool.Query(ctx, `SELECT `+attachmentCols+` FROM inventory.attachments
		WHERE resource_id = $1 AND status = 'committed' ORDER BY created_at, id LIMIT $2`, rid, MaxAttachments)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	defer rows.Close()
	page := attachmentPage{Items: []Attachment{}}
	for rows.Next() {
		a, err := m.scanAttachment(ctx, rows)
		if err != nil {
			httpx.Fail(w, r, err)
			return
		}
		page.Items = append(page.Items, a)
	}
	if err := rows.Err(); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, page)
}

// ---- DELETE /resources/{resource_id}/attachments/{attachment_id}: step 1 of the delete saga ----

func (m *InventoryModule) handleDeleteAttachment(w http.ResponseWriter, r *http.Request) {
	if !m.storageReady(w, r) {
		return
	}
	ctx := r.Context()
	rid := resourceID(r)
	aid, err := attachmentID(r)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	_, err = module.Write(ctx, m.deps, func(tx pgx.Tx) (struct{}, *module.Change, error) {
		var key, name string
		err := tx.QueryRow(ctx, `UPDATE inventory.attachments SET status = 'deleting'
			WHERE id = $1 AND resource_id = $2 AND status = 'committed' RETURNING storage_key, filename`, aid, rid).Scan(&key, &name)
		if db.IsNoRows(err) {
			return struct{}{}, nil, apierr.NotFound()
		}
		if err != nil {
			return struct{}{}, nil, err
		}
		return struct{}{}, &module.Change{
			Audit: module.AuditEntry{Action: auditFileDeleted, TargetType: "resource", TargetID: rid,
				Changes: map[string]any{"attachment_id": aid.String(), "filename": name}},
			Event: eventAttachmentGone,
			Data:  attachmentOp{AttachmentID: aid, ResourceID: rid, Key: key},
		}, nil
	})
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// cleanupAttachment is step 2 of the delete saga (subscription on inventory.attachment.deleted): delete the object,
// then the row. Both steps are idempotent, so a redelivery after a crash finishes the job.
func (m *InventoryModule) cleanupAttachment(ctx context.Context, e module.Event) error {
	var p attachmentOp
	if err := decodeEvent(e, &p); err != nil {
		return nil // malformed: nothing to retry
	}
	if !strings.HasPrefix(p.Key, attachmentPrefix) {
		return nil
	}
	if err := m.deps.Storage.Delete(ctx, p.Key); err != nil {
		return err
	}
	_, err := m.pool.Exec(ctx, `DELETE FROM inventory.attachments WHERE id = $1 AND status = 'deleting'`, p.AttachmentID)
	return err
}

// collectOrphanAttachments is the inventory.attachments OrphanCollector: objects under attachments/ older than
// olderThan whose key no attachment row references.
func (m *InventoryModule) collectOrphanAttachments(ctx context.Context, olderThan time.Time, limit int) (int, error) {
	removed, token := 0, ""
	for removed < limit {
		page, err := m.deps.Storage.List(ctx, attachmentPrefix, token, 200)
		if err != nil {
			return removed, err
		}
		var keys []string
		for _, it := range page.Items {
			if it.CreatedAt.Before(olderThan) {
				keys = append(keys, it.Key)
			}
		}
		if len(keys) > 0 {
			rows, err := m.pool.Query(ctx, `SELECT k FROM unnest($1::text[]) AS k
				WHERE NOT EXISTS (SELECT 1 FROM inventory.attachments a WHERE a.storage_key = k)`, keys)
			if err != nil {
				return removed, err
			}
			orphans, err := pgx.CollectRows(rows, pgx.RowTo[string])
			if err != nil {
				return removed, err
			}
			for _, k := range orphans {
				if removed >= limit {
					break
				}
				if err := m.deps.Storage.Delete(ctx, k); err != nil {
					return removed, err
				}
				removed++
			}
		}
		if page.NextPageToken == "" {
			break
		}
		token = page.NextPageToken
	}
	return removed, nil
}

func decodeEvent(e module.Event, v any) error { return json.Unmarshal(e.Data, v) }

// storageReady answers 503 when the app has no storage component (a unit test building Deps by hand).
func (m *InventoryModule) storageReady(w http.ResponseWriter, r *http.Request) bool {
	if m.deps.Storage == nil || m.deps.Tx == nil {
		httpx.Fail(w, r, apierr.Unavailable(0).WithDetail("file storage is not configured"))
		return false
	}
	return true
}
