package webkit

import (
	"context"
	"testing"

	"github.com/hieunyit/webkit/go/internal/testdb"
	"github.com/hieunyit/webkit/go/platform/config"
	"github.com/hieunyit/webkit/go/platform/db"
)

func TestMigrateCore(t *testing.T) {
	url := testdb.URL(t)
	ctx := context.Background()
	pool, err := db.Connect(ctx, url, 2)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	a := New(&config.Config{})
	a.pool = pool
	for i := 0; i < 2; i++ {
		if err := a.Migrate(ctx); err != nil {
			t.Fatal(err)
		}
	}
	var n int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM pg_extension WHERE extname IN ('ltree','pg_trgm','citext')`).Scan(&n); err != nil || n != 3 {
		t.Fatalf("ext %d %v", n, err)
	}
}
