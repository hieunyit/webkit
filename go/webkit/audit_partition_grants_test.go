package webkit_test

import (
	"context"
	"testing"

	"github.com/hieunyit/webkit/go/testkit"
)

func TestSECREV_M5_AuditPartitionsAppendOnlyForApp(t *testing.T) {
	pool := testkit.ConnectDB(t)
	ctx := context.Background()
	rows, err := pool.Query(ctx, `SELECT c.oid::regclass::text,
		has_table_privilege('webkit_app', c.oid, 'UPDATE'), has_table_privilege('webkit_app', c.oid, 'DELETE'),
		has_table_privilege('webkit_app', c.oid, 'TRUNCATE'), has_table_privilege('webkit_app', c.oid, 'INSERT')
	  FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace
	 WHERE n.nspname='core' AND (c.relname='audit_events' OR c.relname LIKE 'audit\_events\_%')
	   AND c.relkind IN ('r','p')`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	n := 0
	for rows.Next() {
		var name string
		var u, d, tr, ins bool
		if err := rows.Scan(&name, &u, &d, &tr, &ins); err != nil {
			t.Fatal(err)
		}
		n++
		if u || d || tr {
			t.Errorf("%s: webkit_app has UPDATE=%v DELETE=%v TRUNCATE=%v", name, u, d, tr)
		}
		if !ins {
			t.Errorf("%s: webkit_app lost INSERT", name)
		}
	}
	if n < 2 {
		t.Fatalf("expected audit partitions, found %d", n)
	}
}
