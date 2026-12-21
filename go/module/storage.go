package module

import (
	"context"
	"errors"
	"io"
	"time"
)

// Storage is the object store of a module or plugin (Deps.Storage, R3). Every key lives in the caller's own
// namespace (the module or plugin id): two plugins can use the same key without seeing each other's objects, and a
// key never names another namespace. The bytes go to the store the operator configured (core tables, or an
// S3-compatible bucket through the core's own client and credentials): a plugin never sees a credential, a bucket
// or an internal URL, so the egress rules do not apply to it.
//
// A plugin gets a working Storage only with capabilities.storage (quota_mb, max_object_mb, max_objects), clamped by
// the core ceilings (storage.max_quota_mb, storage.max_object_mb, storage.max_objects). Without it every call
// returns an error wrapping ErrStorageNotDeclared. Core components and plain modules get the core ceilings.
//
// Keys are 1-512 characters of [A-Za-z0-9._/-] separated by "/", without empty, "." or ".." segments and without a
// leading "/" (ErrInvalidObjectKey otherwise).
type Storage interface {
	// Put streams r into key, replacing an existing object atomically (readers see the old or the new bytes, never a
	// mix). The upload stops with ErrObjectTooLarge past min(opts.MaxSize, max_object_mb), and with ErrStorageQuota
	// when the namespace would exceed its quota (bytes or objects). opts.Scan runs the configured antivirus over the
	// bytes before they become visible; an infected file is ErrInfected, an unreachable scanner fails closed
	// (ErrScanUnavailable). Put is idempotent for the same key: retry it freely.
	Put(ctx context.Context, key string, r io.Reader, opts PutOptions) (ObjectInfo, error)
	// Get streams an object (ErrNotFound when missing). The caller closes the reader.
	Get(ctx context.Context, key string) (io.ReadCloser, ObjectInfo, error)
	// Stat returns the metadata of an object (ErrNotFound when missing).
	Stat(ctx context.Context, key string) (ObjectInfo, error)
	// Delete removes an object and writes the audit entry storage.object.delete (namespace, key, size). Deleting a
	// missing key is not an error.
	Delete(ctx context.Context, key string) error
	// List returns the objects whose key starts with prefix, ordered by key, at most limit (1-1000, default 100)
	// per page; pass the returned NextPageToken to continue.
	List(ctx context.Context, prefix, pageToken string, limit int) (ObjectPage, error)
	// PresignGet returns a same-origin URL (/api/v1/files/<token>) that downloads the object without a session until
	// ttl elapses (default 5 minutes, at most 1 hour). The core streams the bytes itself: the browser never talks to
	// the bucket. The token pins this exact version of the object: after a Put or Delete of the key it is 404.
	PresignGet(ctx context.Context, key string, opts PresignOptions) (string, error)
	// Usage returns the namespace's current bytes and objects and its effective quota.
	Usage(ctx context.Context) (StorageUsage, error)
}

// SealableStorage extends Storage for consumers with immutable, single-use keys.
// SealAndDelete permanently retires a namespace/key, even if it does not yet exist.
// After success no Put, including one already streaming on another replica, can
// publish the key. The fence survives host restart. Repeating the seal is safe.
// As with Delete, physical blob cleanup may finish asynchronously.
type SealableStorage interface {
	Storage
	SealAndDelete(ctx context.Context, key string) error
}

// SealAndDelete requires a store that supports durable sealing.
func SealAndDelete(ctx context.Context, store Storage, key string) error {
	s, ok := store.(SealableStorage)
	if !ok {
		return ErrStorageSealUnsupported
	}
	return s.SealAndDelete(ctx, key)
}

// PutOptions tunes Storage.Put.
type PutOptions struct {
	ContentType string // stored and served as Content-Type; default application/octet-stream
	Filename    string // original file name (sanitized), served in Content-Disposition
	// MaxSize caps this object below the namespace's max_object_mb (0 = that ceiling).
	MaxSize int64
	// Scan runs the configured antivirus (storage.scan.clamav_addr) before the object becomes visible. When no
	// scanner is configured Scan is a no-op; when one is configured and cannot answer, Put fails (fail-closed).
	Scan bool
}

// PresignOptions tunes Storage.PresignGet.
type PresignOptions struct {
	TTL time.Duration // default 5m, at most 1h
	// Inline serves Content-Disposition: inline (the default is attachment). Only for images and PDF; other types
	// are always served as attachments.
	Inline bool
}

// ObjectInfo describes a stored object.
type ObjectInfo struct {
	Key         string
	Size        int64
	ContentType string
	Filename    string
	SHA256      string // hex of the stored bytes
	CreatedAt   time.Time
}

// ObjectPage is one page of Storage.List.
type ObjectPage struct {
	Items         []ObjectInfo
	NextPageToken string // "" on the last page
}

// StorageUsage is the namespace's consumption and its effective quota (after the core ceilings).
type StorageUsage struct {
	Bytes, Objects                       int64
	QuotaBytes, MaxObjectBytes, MaxCount int64
}

// StorageCapability is capabilities.storage of plugin.yaml: the plugin's quota. Values above the core ceilings are
// clamped; max_objects 0 means the core ceiling (storage.max_objects, default 100000).
type StorageCapability struct {
	QuotaMB     int64 `yaml:"quota_mb" json:"quota_mb"`
	MaxObjectMB int64 `yaml:"max_object_mb" json:"max_object_mb"`
	MaxObjects  int64 `yaml:"max_objects" json:"max_objects"`
}

// Storage errors (errors.Is). ErrNotFound is returned for a missing object.
var (
	ErrStorageNotDeclared     = errors.New("storage: capabilities.storage is not declared or not approved")
	ErrStorageQuota           = errors.New("storage: namespace quota exceeded")
	ErrObjectTooLarge         = errors.New("storage: object too large")
	ErrInvalidObjectKey       = errors.New("storage: invalid object key")
	ErrInfected               = errors.New("storage: the antivirus rejected the file")
	ErrScanUnavailable        = errors.New("storage: the antivirus is configured but unavailable")
	ErrStorageKeySealed       = errors.New("storage: key permanently sealed")
	ErrStorageSealUnsupported = errors.New("storage: durable key sealing unavailable")
	ErrStorageUnavailable     = errors.New("storage: not configured")
)

// OrphanCollector removes the leftovers of interrupted multi-step writes (R3): objects in Storage no row points to,
// rows whose external step never finished. Register it in Extensions.OrphanCollectors; the core runs every collector
// on the storage.orphan_gc schedule (default every 15 minutes) with a deadline and a per-run limit, and exports
// webkit_orphan_gc_{collected_total,errors_total,duration_seconds}{collector}. A plugin's collector runs only while
// the plugin is enabled.
type OrphanCollector struct {
	// Name is "<module>.<what>" (unique), the metric label.
	Name string
	// MinAge is the grace period: never remove anything younger (an upload in flight). Default 1h.
	MinAge time.Duration
	// Collect removes at most limit orphans created before olderThan and returns how many it removed. It must be
	// idempotent: a crash halfway is retried on the next run.
	Collect func(ctx context.Context, olderThan time.Time, limit int) (int, error)
}
