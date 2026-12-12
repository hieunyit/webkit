package webkit

import (
	"os"
	"time"

	"github.com/hieunyit/webkit/go/internal/core/storage"
	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/config"
	"github.com/hieunyit/webkit/go/platform/pagination"
)

// storageConfig reads storage.* of webkit.yaml (R3). Credentials come from env only:
// WEBKIT_STORAGE_S3_ACCESS_KEY_ID and WEBKIT_STORAGE_S3_SECRET_ACCESS_KEY.
func storageConfig(cfg *config.Config) storage.Config {
	mb := func(key string, def int) int64 { return int64(cfg.Int(key, def)) << 20 }
	return storage.Config{
		Backend: cfg.String("storage.backend", "db"),
		S3: storage.S3Config{
			Endpoint: cfg.String("storage.s3.endpoint", ""), Region: cfg.String("storage.s3.region", "us-east-1"),
			Bucket: cfg.String("storage.s3.bucket", ""), Prefix: cfg.String("storage.s3.prefix", ""),
			VirtualHost:     cfg.Bool("storage.s3.virtual_host", false),
			AccessKeyID:     os.Getenv("WEBKIT_STORAGE_S3_ACCESS_KEY_ID"),
			SecretAccessKey: os.Getenv("WEBKIT_STORAGE_S3_SECRET_ACCESS_KEY"),
		},
		Ceilings: storage.Limits{QuotaBytes: mb("storage.max_quota_mb", 10240), MaxObjectBytes: mb("storage.max_object_mb", 100),
			MaxObjects: int64(cfg.Int("storage.max_objects", 100000))},
		ClamAVAddr:     cfg.String("storage.scan.clamav_addr", ""),
		ScanTimeout:    cfg.Duration("storage.scan.timeout", time.Minute),
		DownloadKey:    pagination.KeyFor("core.storage.download"),
		PendingTTL:     cfg.Duration("storage.pending_ttl", time.Hour),
		OrphanLimit:    cfg.Int("storage.orphan_gc.limit", 500),
		OrphanTimeout:  cfg.Duration("storage.orphan_gc.timeout", 2*time.Minute),
		OrphanSchedule: cfg.String("storage.orphan_gc.schedule", "*/15 * * * *"),
	}
}

// storageFor returns the Deps.Storage of component c: namespace = module name; a plugin's quota is its approved
// capabilities.storage (re-read on every call, so an approval applies without a restart), clamped by the core
// ceilings; a core component or plain module gets the ceilings. nil when the app has no storage component.
func (a *App) storageFor(c component) module.Storage {
	st := a.storageComponent()
	if st == nil {
		return nil
	}
	name := c.mod.Name()
	if !c.plugin {
		return st.Service().For(name, st.ModuleLimits)
	}
	return st.Service().For(name, func() (storage.Limits, bool) {
		caps := a.pm().Capabilities(name)
		if caps.Storage == nil {
			return storage.Limits{}, false
		}
		return st.Service().Clamp(*caps.Storage), true
	})
}

// uploadMaxBytes is the multipart/form-data body ceiling of every route (limits.upload_max_mb, default the larger of
// 10 and limits.import_max_mb). An upload route lowers it with upload.Options.MaxBytes; it cannot raise it.
func uploadMaxBytes(cfg *config.Config) int64 {
	return int64(cfg.Int("limits.upload_max_mb", max(10, cfg.Limits.ImportMaxMB))) << 20
}

// storageComponent is the core storage component: the default core's, or one registered with UseCore (tests).
func (a *App) storageComponent() *storage.Module {
	if a.core != nil && a.core.storage != nil {
		return a.core.storage
	}
	for _, c := range a.comps {
		if st, ok := c.mod.(*storage.Module); ok && c.core {
			return st
		}
	}
	return nil
}

// StorageComponent returns a core storage component for apps that register core components themselves
// (testkit.NewWithDB): the db backend, the default ceilings, download tokens signed with WEBKIT_KEYS_PAGE_TOKEN.
func StorageComponent() module.Module {
	return storage.New(storageConfig(&config.Config{}))
}
