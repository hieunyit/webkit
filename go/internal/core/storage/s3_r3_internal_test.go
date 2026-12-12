package storage

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
)

// TestR_3_S3RequestShape: path-style URLs under the prefix, SigV4 headers, the payload hash and length of a PUT, 404
// = missing on GET, DELETE of a missing object is not an error.
func TestR_3_S3RequestShape(t *testing.T) {
	var mu sync.Mutex
	objects := map[string][]byte{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		auth := r.Header.Get("Authorization")
		if !strings.HasPrefix(auth, "AWS4-HMAC-SHA256 Credential=AK/") || !strings.Contains(auth, "/eu-test/s3/aws4_request") ||
			!strings.Contains(auth, "SignedHeaders=") || r.Header.Get("X-Amz-Date") == "" {
			http.Error(w, "bad auth "+auth, http.StatusForbidden)
			return
		}
		switch r.Method {
		case http.MethodPut:
			b, _ := io.ReadAll(r.Body)
			sum := sha256.Sum256(b)
			if r.Header.Get("X-Amz-Content-Sha256") != hex.EncodeToString(sum[:]) || r.ContentLength != int64(len(b)) {
				http.Error(w, "bad payload hash", 400)
				return
			}
			objects[r.URL.Path] = b
		case http.MethodGet:
			b, ok := objects[r.URL.Path]
			if !ok {
				http.NotFound(w, r)
				return
			}
			_, _ = w.Write(b)
		case http.MethodDelete:
			delete(objects, r.URL.Path)
			w.WriteHeader(204)
		}
	}))
	defer srv.Close()
	s, err := NewS3Store(S3Config{Endpoint: srv.URL, Region: "eu-test", Bucket: "bk", Prefix: "wk/", AccessKeyID: "AK", SecretAccessKey: "SK"})
	if err != nil {
		t.Fatal(err)
	}
	roundTrip(t, s)
	if len(objects) != 0 {
		t.Fatalf("objects left: %v", objects)
	}
	if _, err := NewS3Store(S3Config{Endpoint: srv.URL, Bucket: "bk"}); err == nil {
		t.Fatal("missing credentials must be refused")
	}
}

func roundTrip(t *testing.T, s *S3Store) {
	t.Helper()
	ctx := context.Background()
	id := uuid.New()
	w, err := s.Create(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	data := bytes.Repeat([]byte("s3-data "), 50000)
	if _, err := w.Write(data); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	rc, ok, err := s.Open(ctx, id)
	if err != nil || !ok {
		t.Fatalf("open: %v %v", ok, err)
	}
	got, _ := io.ReadAll(rc)
	_ = rc.Close()
	if !bytes.Equal(got, data) {
		t.Fatalf("got %d bytes, want %d", len(got), len(data))
	}
	if err := s.Delete(ctx, id); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := s.Open(ctx, id); ok || err != nil {
		t.Fatalf("after delete: ok=%v err=%v", ok, err)
	}
	if err := s.Delete(ctx, id); err != nil {
		t.Fatalf("delete of a missing object: %v", err)
	}
}

// TestR_3_S3RealBucket runs the round trip against a real S3-compatible server (MinIO) when WEBKIT_TEST_S3 is set:
// "http://127.0.0.1:19000,<access key>,<secret>,<bucket>". The bucket is created when missing. It is the check that
// the SigV4 signature is accepted by a real implementation.
func TestR_3_S3RealBucket(t *testing.T) {
	spec := os.Getenv("WEBKIT_TEST_S3")
	if spec == "" {
		t.Skip("WEBKIT_TEST_S3 not set")
	}
	p := strings.Split(spec, ",")
	if len(p) != 4 {
		t.Fatalf("WEBKIT_TEST_S3 = endpoint,access,secret,bucket")
	}
	s, err := NewS3Store(S3Config{Endpoint: p[0], AccessKeyID: p[1], SecretAccessKey: p[2], Bucket: p[3], Prefix: "r3-test/"})
	if err != nil {
		t.Fatal(err)
	}
	// Create the bucket (PUT /<bucket>); 409 = already there.
	req, _ := http.NewRequest(http.MethodPut, strings.TrimRight(p[0], "/")+"/"+p[3], nil)
	s.sign(req, emptySHA256)
	resp, err := s.cfg.HTTP.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	drain(resp)
	if resp.StatusCode/100 != 2 && resp.StatusCode != http.StatusConflict {
		t.Fatalf("create bucket: %s", resp.Status)
	}
	roundTrip(t, s)
}
