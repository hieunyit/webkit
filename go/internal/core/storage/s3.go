package storage

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"hash"
	"io"
	"net/http"
	"net/url"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
)

// S3Config is storage.s3.* of webkit.yaml (credentials from env only: WEBKIT_STORAGE_S3_ACCESS_KEY_ID,
// WEBKIT_STORAGE_S3_SECRET_ACCESS_KEY).
type S3Config struct {
	Endpoint        string // https://s3.eu-west-1.amazonaws.com, http://minio:9000 ...
	Region          string // default us-east-1
	Bucket          string
	Prefix          string // object key prefix inside the bucket, e.g. "webkit/"
	AccessKeyID     string
	SecretAccessKey string
	// VirtualHost uses https://<bucket>.<endpoint host>/ instead of path-style https://<endpoint>/<bucket>/.
	VirtualHost bool
	// HTTP is the core's own client (default: newS3Client, no overall timeout, because Client.Timeout would also cut
	// the body of a long download). Plugins never get it: the core owns the egress to the
	// bucket, so the plugin egress allowlist and SSRF rules do not apply.
	HTTP *http.Client
	Now  func() time.Time
}

// S3Store implements BlobStore on an S3-compatible bucket (AWS S3, MinIO, Ceph RGW, R2...) with AWS Signature V4 and
// only the standard library (no SDK dependency). Objects are named <prefix><id>; the namespace and key never reach
// the bucket, so a bucket listing reveals nothing about the plugin data.
type S3Store struct{ cfg S3Config }

// NewS3Store validates cfg and returns the store.
func NewS3Store(cfg S3Config) (*S3Store, error) {
	if cfg.Endpoint == "" || cfg.Bucket == "" {
		return nil, errors.New("storage.s3: endpoint and bucket are required")
	}
	if cfg.AccessKeyID == "" || cfg.SecretAccessKey == "" {
		return nil, errors.New("storage.s3: env WEBKIT_STORAGE_S3_ACCESS_KEY_ID and WEBKIT_STORAGE_S3_SECRET_ACCESS_KEY are required")
	}
	if _, err := url.Parse(cfg.Endpoint); err != nil {
		return nil, fmt.Errorf("storage.s3.endpoint: %w", err)
	}
	if cfg.Region == "" {
		cfg.Region = "us-east-1"
	}
	if cfg.HTTP == nil {
		cfg.HTTP = newS3Client()
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	return &S3Store{cfg: cfg}, nil
}

// s3Idle is how long the bucket may stay silent: until the response headers of a request, and between two reads of a
// download. s3MinRate bounds a PUT (s3Idle plus its size at this rate).
const (
	s3Idle    = 60 * time.Second
	s3MinRate = 64 << 10 // bytes per second
)

func newS3Client() *http.Client {
	tr := http.DefaultTransport.(*http.Transport).Clone() // dial 30s, TLS handshake 10s
	tr.ResponseHeaderTimeout = s3Idle
	return &http.Client{Transport: tr}
}

// idleBody cancels a download when one Read gets nothing for idle. Time spent by a slow client between two reads does
// not count.
type idleBody struct {
	io.ReadCloser
	cancel context.CancelFunc
	idle   time.Duration
}

func (b *idleBody) Read(p []byte) (int, error) {
	t := time.AfterFunc(b.idle, b.cancel)
	defer t.Stop()
	return b.ReadCloser.Read(p)
}

func (b *idleBody) Close() error {
	defer b.cancel()
	return b.ReadCloser.Close()
}

func (s *S3Store) objectURL(id uuid.UUID) *url.URL {
	u, _ := url.Parse(strings.TrimRight(s.cfg.Endpoint, "/"))
	name := s.cfg.Prefix + id.String()
	if s.cfg.VirtualHost {
		u.Host = s.cfg.Bucket + "." + u.Host
		u.Path = "/" + name
	} else {
		u.Path = "/" + s.cfg.Bucket + "/" + name
	}
	return u
}

// Create implements BlobStore. S3 needs the length up front: the bytes are spooled to a temp file (bounded by the
// object size limit the service enforces) and sent on Close.
func (s *S3Store) Create(ctx context.Context, id uuid.UUID) (io.WriteCloser, error) {
	f, err := os.CreateTemp("", "wk-s3-*")
	if err != nil {
		return nil, err
	}
	return &s3Writer{s: s, ctx: ctx, id: id, f: f, h: sha256.New()}, nil
}

type s3Writer struct {
	s   *S3Store
	ctx context.Context
	id  uuid.UUID
	f   *os.File
	h   hash.Hash
	n   int64
}

func (w *s3Writer) Write(b []byte) (int, error) {
	n, err := w.f.Write(b)
	w.h.Write(b[:n])
	w.n += int64(n)
	return n, err
}

func (w *s3Writer) Close() error {
	defer func() { _ = w.f.Close(); _ = os.Remove(w.f.Name()) }()
	if _, err := w.f.Seek(0, io.SeekStart); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(w.ctx, s3Idle+time.Duration(w.n/s3MinRate)*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, w.s.objectURL(w.id).String(), io.NopCloser(w.f))
	if err != nil {
		return err
	}
	req.ContentLength = w.n
	req.Header.Set("Content-Type", "application/octet-stream")
	w.s.sign(req, hex.EncodeToString(w.h.Sum(nil)))
	resp, err := w.s.cfg.HTTP.Do(req)
	if err != nil {
		return fmt.Errorf("storage.s3: put: %w", err)
	}
	defer drain(resp)
	if resp.StatusCode/100 != 2 {
		return fmt.Errorf("storage.s3: put: %s", resp.Status)
	}
	return nil
}

// Abort gives up a write without PUT: the temporary file is removed, so a refused upload (too large, infected,
// quota) never reaches the bucket.
func (w *s3Writer) Abort() error {
	err := w.f.Close()
	if rerr := os.Remove(w.f.Name()); err == nil {
		err = rerr
	}
	return err
}

// Open implements BlobStore (streams the object; 404 = ok false).
func (s *S3Store) Open(ctx context.Context, id uuid.UUID) (_ io.ReadCloser, ok bool, err error) {
	ctx, cancel := context.WithCancel(ctx)
	defer func() {
		if !ok {
			cancel()
		}
	}()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.objectURL(id).String(), nil) // #nosec G704 -- host from the config, id is a UUID
	if err != nil {
		return nil, false, err
	}
	s.sign(req, emptySHA256)
	resp, err := s.cfg.HTTP.Do(req) // #nosec G704 -- see above
	if err != nil {
		return nil, false, fmt.Errorf("storage.s3: get: %w", err)
	}
	switch {
	case resp.StatusCode == http.StatusNotFound:
		drain(resp)
		return nil, false, nil
	case resp.StatusCode/100 != 2:
		drain(resp)
		return nil, false, fmt.Errorf("storage.s3: get: %s", resp.Status)
	}
	return &idleBody{ReadCloser: resp.Body, cancel: cancel, idle: s3Idle}, true, nil
}

// Delete implements BlobStore (a missing object is not an error).
func (s *S3Store) Delete(ctx context.Context, id uuid.UUID) error {
	ctx, cancel := context.WithTimeout(ctx, s3Idle)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodDelete, s.objectURL(id).String(), nil)
	if err != nil {
		return err
	}
	s.sign(req, emptySHA256)
	resp, err := s.cfg.HTTP.Do(req)
	if err != nil {
		return fmt.Errorf("storage.s3: delete: %w", err)
	}
	defer drain(resp)
	if resp.StatusCode/100 != 2 && resp.StatusCode != http.StatusNotFound {
		return fmt.Errorf("storage.s3: delete: %s", resp.Status)
	}
	return nil
}

func drain(resp *http.Response) {
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
	_ = resp.Body.Close()
}

const emptySHA256 = "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"

// sign adds AWS Signature Version 4 headers (service s3) to req; payloadHash is the hex SHA-256 of the body.
func (s *S3Store) sign(req *http.Request, payloadHash string) {
	now := s.cfg.Now().UTC()
	amzDate := now.Format("20060102T150405Z")
	day := now.Format("20060102")
	req.Header.Set("X-Amz-Date", amzDate)
	req.Header.Set("X-Amz-Content-Sha256", payloadHash)
	req.Header.Set("Host", req.URL.Host)

	names := make([]string, 0, len(req.Header))
	for k := range req.Header {
		lk := strings.ToLower(k)
		if lk == "host" || lk == "content-type" || strings.HasPrefix(lk, "x-amz-") {
			names = append(names, lk)
		}
	}
	sort.Strings(names)
	var canonHeaders strings.Builder
	for _, n := range names {
		v := req.Header.Get(n)
		if n == "host" {
			v = req.URL.Host
		}
		canonHeaders.WriteString(n + ":" + strings.TrimSpace(v) + "\n")
	}
	signed := strings.Join(names, ";")
	canonReq := strings.Join([]string{req.Method, uriEncodePath(req.URL.Path), canonicalQuery(req.URL.Query()),
		canonHeaders.String(), signed, payloadHash}, "\n")
	scope := day + "/" + s.cfg.Region + "/s3/aws4_request"
	sum := sha256.Sum256([]byte(canonReq))
	toSign := "AWS4-HMAC-SHA256\n" + amzDate + "\n" + scope + "\n" + hex.EncodeToString(sum[:])
	k := hmacSHA256([]byte("AWS4"+s.cfg.SecretAccessKey), day)
	k = hmacSHA256(k, s.cfg.Region)
	k = hmacSHA256(k, "s3")
	k = hmacSHA256(k, "aws4_request")
	sig := hex.EncodeToString(hmacSHA256(k, toSign))
	req.Header.Set("Authorization", "AWS4-HMAC-SHA256 Credential="+s.cfg.AccessKeyID+"/"+scope+
		", SignedHeaders="+signed+", Signature="+sig)
}

func hmacSHA256(key []byte, data string) []byte {
	m := hmac.New(sha256.New, key)
	m.Write([]byte(data))
	return m.Sum(nil)
}

// uriEncodePath encodes each path segment per SigV4 (RFC 3986 unreserved characters kept, "/" kept).
func uriEncodePath(p string) string {
	if p == "" {
		return "/"
	}
	segs := strings.Split(p, "/")
	for i, s := range segs {
		segs[i] = uriEncode(s)
	}
	return strings.Join(segs, "/")
}

func uriEncode(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		if (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '-' || c == '_' || c == '.' || c == '~' {
			b.WriteByte(c)
		} else {
			fmt.Fprintf(&b, "%%%02X", c)
		}
	}
	return b.String()
}

func canonicalQuery(q url.Values) string {
	keys := make([]string, 0, len(q))
	for k := range q {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var parts []string
	for _, k := range keys {
		vs := append([]string(nil), q[k]...)
		sort.Strings(vs)
		for _, v := range vs {
			parts = append(parts, uriEncode(k)+"="+uriEncode(v))
		}
	}
	return strings.Join(parts, "&")
}
