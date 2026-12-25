package webkit

import (
	"bytes"
	"context"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/hieunyit/webkit/go/internal/core/storage"
	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/config"
	"github.com/hieunyit/webkit/go/platform/idempotency"
	"github.com/hieunyit/webkit/go/platform/pagination"
	inventory "github.com/hieunyit/webkit/plugins/inventory/backend"
)

var r3PNG = append([]byte("\x89PNG\r\n\x1a\n"), bytes.Repeat([]byte("px"), 300)...)

// r3Upload posts a multipart file to path.
func (e *p5Env) r3Upload(path, name string, data []byte, hdr ...string) *httptest.ResponseRecorder {
	return e.r3UploadVia(e.app.Handler(), path, name, data, hdr...)
}

func (e *p5Env) r3UploadVia(h http.Handler, path, name string, data []byte, hdr ...string) *httptest.ResponseRecorder {
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	fw, _ := mw.CreateFormFile("file", name)
	_, _ = fw.Write(data)
	_ = mw.Close()
	r := httptest.NewRequest("POST", path, &buf)
	r.Header.Set("Content-Type", mw.FormDataContentType())
	for i := 0; i+1 < len(hdr); i += 2 {
		r.Header.Set(hdr[i], hdr[i+1])
	}
	r = r.WithContext(module.WithActor(r.Context(), module.Actor{SubjectType: "user", ID: e.actor, Super: true}))
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

// TestR_3_InventoryAttachmentsPlugin: the inventory plugin (isolated role and pool) stores attachments through
// Deps.Storage: upload (sniffed type allowlist, audit inventory.file_uploaded), presigned
// download through the core without a session, the delete saga over events (object and row removed, audit
// storage.object.delete), the orphan collector, and the twophase reconciler after a crash between the put and the
// commit.
func TestR_3_InventoryAttachmentsPlugin(t *testing.T) {
	inv := inventory.New()
	e := p5DBApp(t, []string{"inventory"}, inv)
	ctx := context.Background()
	if r, d := e.app.pm().Get("inventory").Failed(); r != "" {
		t.Fatalf("inventory failed: %s %s", r, d)
	}
	_, _ = e.app.Pool().Exec(ctx, `DELETE FROM core.storage_chunks WHERE object_id IN (SELECT id FROM core.storage_objects WHERE namespace='inventory')`)
	_, _ = e.app.Pool().Exec(ctx, `DELETE FROM core.storage_objects WHERE namespace='inventory'`)
	_, _ = e.app.Pool().Exec(ctx, `DELETE FROM core.storage_namespaces WHERE namespace='inventory'`)
	w := e.do("POST", "/api/v1/resources", `{"name":"r3-att-`+uuid.NewString()[:8]+`","kind":"server"}`)
	if w.Code != 201 {
		t.Fatalf("create: %d %s", w.Code, w.Body)
	}
	rid, _ := p5JSON(t, w)["id"].(string)
	base := "/api/v1/resources/" + rid + "/attachments"

	w = e.r3Upload(base, "diagram.png", r3PNG)
	if w.Code != 201 {
		t.Fatalf("upload: %d %s", w.Code, w.Body)
	}
	att := p5JSON(t, w)
	aid, _ := att["id"].(string)
	if att["content_type"] != "image/png" || att["filename"] != "diagram.png" || att["size"].(float64) != float64(len(r3PNG)) {
		t.Fatalf("attachment %v", att)
	}
	// Idempotency-Key: the multipart body is spooled and fingerprinted by the Serve middleware (wrapped here, the p5
	// harness has no Serve chain); a retry with the same key and bytes replays the 201 without a second attachment.
	idem := idempotency.Middleware(idempotency.NewPGStore(e.app.Pool()), idempotency.Options{MaxUploadBody: 11 << 20})(e.app.Handler())
	key := uuid.NewString()
	first := e.r3UploadVia(idem, base, "notes.txt", []byte("plain notes"), "Idempotency-Key", key)
	again := e.r3UploadVia(idem, base, "notes.txt", []byte("plain notes"), "Idempotency-Key", key)
	if first.Code != 201 || again.Code != 201 || again.Header().Get("Idempotent-Replayed") != "true" || first.Body.String() != again.Body.String() {
		t.Fatalf("idempotent upload: %d %d %v", first.Code, again.Code, again.Header())
	}
	if n := e.count(`SELECT count(*) FROM inventory.attachments WHERE resource_id=$1`, uuid.MustParse(rid)); n != 2 {
		t.Fatalf("%d attachments after an idempotent retry, want 2", n)
	}
	notesID, _ := p5JSON(t, first)["id"].(string)
	// page_size/page_token page the list; a token of another resource is refused (review of the 12:56 edits, R2).
	p1 := p5JSON(t, e.do("GET", base+"?page_size=1", ""))
	tok, _ := p1["next_page_token"].(string)
	if its := p1["items"].([]any); len(its) != 1 || its[0].(map[string]any)["id"] != aid || tok == "" {
		t.Fatalf("first page: %v", p1)
	}
	p2 := p5JSON(t, e.do("GET", base+"?page_size=1&page_token="+tok, ""))
	if its := p2["items"].([]any); len(its) != 1 || its[0].(map[string]any)["id"] != notesID || p2["next_page_token"] != nil {
		t.Fatalf("second page: %v", p2)
	}
	if w := e.do("POST", "/api/v1/resources", `{"name":"r3-att2-`+uuid.NewString()[:8]+`","kind":"server"}`); w.Code != 201 {
		t.Fatalf("create: %d %s", w.Code, w.Body)
	} else if w := e.do("GET", "/api/v1/resources/"+p5JSON(t, w)["id"].(string)+"/attachments?page_token="+tok, ""); w.Code != 400 {
		t.Fatalf("token of another resource: %d %s", w.Code, w.Body)
	}
	if w := e.do("DELETE", base+"/"+notesID, ""); w.Code != 204 {
		t.Fatalf("delete notes: %d", w.Code)
	}
	e.drain()
	if n := e.audits("inventory.file_uploaded", ""); n != 2 {
		t.Fatalf("audit inventory.file_uploaded: %d", n)
	}
	if n := e.count(`SELECT count(*) FROM core.storage_objects WHERE namespace='inventory' AND state='committed'`); n != 1 {
		t.Fatalf("storage objects: %d", n)
	}

	// List + presigned download, served by the core to an anonymous request.
	w = e.do("GET", base, "")
	if w.Code != 200 || !strings.Contains(w.Body.String(), aid) {
		t.Fatalf("list: %d %s", w.Code, w.Body)
	}
	items := p5JSON(t, w)["items"].([]any)
	url, _ := items[0].(map[string]any)["download_url"].(string)
	r := httptest.NewRequest("GET", url, nil)
	dl := httptest.NewRecorder()
	e.app.Handler().ServeHTTP(dl, r)
	if dl.Code != 200 || !bytes.Equal(dl.Body.Bytes(), r3PNG) || dl.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("download: %d %d bytes %v", dl.Code, dl.Body.Len(), dl.Header())
	}

	// The link stops working while the plugin is disabled (review PSR3 #5) and comes back with it.
	for _, c := range []struct {
		action string
		want   int
	}{{"disable", 404}, {"enable", 200}} {
		if w := e.action("inventory", c.action); w.Code != 200 {
			t.Fatalf("%s: %d %s", c.action, w.Code, w.Body)
		}
		dl := httptest.NewRecorder()
		e.app.Handler().ServeHTTP(dl, httptest.NewRequest("GET", url, nil))
		if dl.Code != c.want {
			t.Fatalf("download after %s: %d, want %d", c.action, dl.Code, c.want)
		}
	}

	// Rejected type: nothing pending is left behind.
	if w := e.r3Upload(base, "x.png", []byte("MZ\x90\x00 this is a windows exe"), "Idempotency-Key", uuid.NewString()); w.Code != 415 || p5Code(w) != "file_type_not_allowed" {
		t.Fatalf("exe: %d %s", w.Code, w.Body)
	}
	if n := e.count(`SELECT count(*) FROM inventory.attachments WHERE resource_id=$1 AND status <> 'committed'`, uuid.MustParse(rid)); n != 0 {
		t.Fatalf("%d pending attachment rows after a rejected upload", n)
	}
	if n := e.count(`SELECT count(*) FROM inventory.pending_ops WHERE state='pending'`); n != 0 {
		t.Fatalf("%d pending ops after a rejected upload", n)
	}
	// Too large (10 MB limit of the route).
	if w := e.r3Upload(base, "big.png", append(r3PNG, make([]byte, 10<<20)...), "Idempotency-Key", uuid.NewString()); w.Code != 413 {
		t.Fatalf("too large: %d %.200s", w.Code, w.Body)
	}

	// Delete saga: 204, then the subscription removes the object and the row.
	if w := e.do("DELETE", base+"/"+aid, ""); w.Code != 204 {
		t.Fatalf("delete: %d %s", w.Code, w.Body)
	}
	if w := e.do("GET", base, ""); strings.Contains(w.Body.String(), aid) {
		t.Fatal("a deleting attachment is still listed")
	}
	e.drain()
	if n := e.count(`SELECT count(*) FROM inventory.attachments WHERE id=$1`, uuid.MustParse(aid)); n != 0 {
		t.Fatal("attachment row not removed by the saga")
	}
	if n := e.count(`SELECT count(*) FROM core.storage_objects WHERE namespace='inventory'`); n != 0 {
		t.Fatalf("storage objects left: %d", n)
	}
	if n := e.audits(storage.AuditDelete, ""); n < 1 {
		t.Fatal("storage.object.delete not audited")
	}
	dl = httptest.NewRecorder()
	e.app.Handler().ServeHTTP(dl, httptest.NewRequest("GET", url, nil))
	if dl.Code != 404 {
		t.Fatalf("download after delete: %d", dl.Code)
	}

	// Orphan: an object nothing references, older than the grace period.
	st := e.app.core.storage.Service().For("inventory", func() (storage.Limits, bool) { return e.app.core.storage.ModuleLimits() })
	orphan := "attachments/" + rid + "/" + uuid.NewString()
	if _, err := st.Put(ctx, orphan, strings.NewReader("lost"), module.PutOptions{}); err != nil {
		t.Fatal(err)
	}
	_, _ = e.app.Pool().Exec(ctx, `UPDATE core.storage_objects SET created_at = now() - interval '2 hours' WHERE namespace='inventory' AND key=$1`, orphan)
	if res := e.app.core.storage.RunOrphanCollectors(ctx); res["inventory.attachments"] != 1 {
		t.Fatalf("orphan collectors: %v", res)
	}

	// Crash between the put and the commit: the object exists, the row and the op are pending. The reconciler job
	// commits it (and writes the audit entry); a pending op without object is rolled back.
	crashed, lost := uuid.New(), uuid.New()
	for _, c := range []struct {
		id  uuid.UUID
		put bool
	}{{crashed, true}, {lost, false}} {
		k := "attachments/" + rid + "/" + c.id.String()
		if _, err := e.app.Pool().Exec(ctx, `INSERT INTO inventory.attachments (id, resource_id, storage_key) VALUES ($1,$2,$3)`, c.id, uuid.MustParse(rid), k); err != nil {
			t.Fatal(err)
		}
		if _, err := e.app.Pool().Exec(ctx, `INSERT INTO inventory.pending_ops (id, kind, idem_key, payload, updated_at)
			VALUES ($1,'attachment.put',$4::text, jsonb_build_object('attachment_id',$4::text,'resource_id',$2::text,'key',$3::text), now() - interval '1 hour')`,
			c.id, rid, k, c.id.String()); err != nil {
			t.Fatal(err)
		}
		if c.put {
			if _, err := st.Put(ctx, k, bytes.NewReader(r3PNG), module.PutOptions{ContentType: "image/png", Filename: "crash.png"}); err != nil {
				t.Fatal(err)
			}
		}
	}
	var job module.JobHandler
	for _, j := range inv.Jobs() {
		if j.Name == "inventory.attachments_reconcile" {
			job = j
		}
	}
	if err := job.Handle(ctx, module.Job{Name: job.Name}); err != nil {
		t.Fatal(err)
	}
	if n := e.count(`SELECT count(*) FROM inventory.attachments WHERE id=$1 AND status='committed' AND filename='crash.png'`, crashed); n != 1 {
		t.Fatal("crashed upload not committed by the reconciler")
	}
	if n := e.count(`SELECT count(*) FROM inventory.attachments WHERE id=$1`, lost); n != 0 {
		t.Fatal("upload without object not rolled back")
	}
	if n := e.count(`SELECT count(*) FROM inventory.pending_ops WHERE idem_key IN ($1,$2) AND state='pending'`, crashed.String(), lost.String()); n != 0 {
		t.Fatalf("%d ops still pending", n)
	}
}

// TestR_3_DownloadKeyNotConstant: without WEBKIT_KEYS_PAGE_TOKEN the download key is random per process, never the
// constant of pagination.KeyFor (review PSR3 #4); with it the key is derived, stable and distinct from page keys.
func TestR_3_DownloadKeyNotConstant(t *testing.T) {
	t.Setenv("WEBKIT_KEYS_PAGE_TOKEN", "")
	cfg := storageConfig(&config.Config{})
	if len(cfg.DownloadKey) != 32 || bytes.Equal(cfg.DownloadKey, make([]byte, 32)) || bytes.Contains(cfg.DownloadKey, []byte("page-key")) {
		t.Fatalf("fallback key %q", cfg.DownloadKey)
	}
	if bytes.Equal(cfg.DownloadKey, pagination.KeyFor("core.storage.download")) {
		t.Fatal("the fallback key is a constant of the source")
	}
	if !bytes.Equal(cfg.DownloadKey, storageConfig(&config.Config{}).DownloadKey) {
		t.Fatal("the fallback key must be stable within the process")
	}
	t.Setenv("WEBKIT_KEYS_PAGE_TOKEN", "secret-a")
	a := storageConfig(&config.Config{}).DownloadKey
	if len(a) != 32 || bytes.Equal(a, cfg.DownloadKey) || bytes.Equal(a, pagination.KeyFor("core.storage.download")) ||
		!bytes.Equal(a, storageConfig(&config.Config{}).DownloadKey) {
		t.Fatalf("derived key %x", a)
	}
	t.Setenv("WEBKIT_KEYS_PAGE_TOKEN", "secret-b")
	if bytes.Equal(a, storageConfig(&config.Config{}).DownloadKey) {
		t.Fatal("the key does not depend on the secret")
	}
}
