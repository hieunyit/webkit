package plugins

import (
	"context"
	"errors"
	"io"
	"testing"

	"github.com/hieunyit/webkit/go/module"
)

type sealTestStorage struct{ sealed string }

func (s *sealTestStorage) Put(context.Context, string, io.Reader, module.PutOptions) (module.ObjectInfo, error) {
	return module.ObjectInfo{}, nil
}
func (*sealTestStorage) Get(context.Context, string) (io.ReadCloser, module.ObjectInfo, error) {
	return nil, module.ObjectInfo{}, nil
}
func (*sealTestStorage) Stat(context.Context, string) (module.ObjectInfo, error) {
	return module.ObjectInfo{}, nil
}
func (*sealTestStorage) Delete(context.Context, string) error { return nil }
func (*sealTestStorage) List(context.Context, string, string, int) (module.ObjectPage, error) {
	return module.ObjectPage{}, nil
}
func (*sealTestStorage) PresignGet(context.Context, string, module.PresignOptions) (string, error) {
	return "", nil
}
func (*sealTestStorage) Usage(context.Context) (module.StorageUsage, error) {
	return module.StorageUsage{}, nil
}
func (s *sealTestStorage) SealAndDelete(_ context.Context, key string) error {
	s.sealed = key
	return nil
}

func TestSealStoragePreservesFenceAndFailsClosed(t *testing.T) {
	ctx := context.Background()
	underlying := &sealTestStorage{}
	wrapped := SealStorage(underlying)
	if err := module.SealAndDelete(ctx, wrapped, "logs/attempt-1"); err != nil || underlying.sealed != "logs/attempt-1" {
		t.Fatalf("fenced store call = key %q, error %v", underlying.sealed, err)
	}
	ordinary := SealStorage(&storageFuncs{})
	if err := module.SealAndDelete(ctx, ordinary, "logs/attempt-2"); !errors.Is(err, module.ErrStorageSealUnsupported) {
		t.Fatalf("ordinary store must fail closed, got %v", err)
	}
}
