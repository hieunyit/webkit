package pluginiso

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
)

// coreFK is one foreign key onto core.* from a plugin schema, or onto a table of the plugin.
type coreFK struct {
	Name, Table, Target string // regclass text
	TableOID, TargetOID uint32
	Core                bool   // the target is in schema core
	Action              string // pg_constraint.confdeltype: a, r, c, n, d
	Cols                []int16
}

// verifyCoreDeletes (R-H2, docs/internal/review-ext/PLUGIN-SECURITY-REVIEW.md, wave R) reads the real catalog after the
// plugin's migrations and refuses a plugin whose constraints could make a DELETE on core.users or core.groups fail (an
// admin or SCIM removing a group). Starting from the plugin's foreign keys onto core it follows every ON DELETE CASCADE:
//
//   - a foreign key onto core, or onto a table the cascade empties, must be CASCADE or SET NULL;
//   - a column SET NULL writes to must accept NULL: no NOT NULL, domain type, CHECK, generated column, partition key,
//     foreign key onto it, or unique / expression / partial index that a NULL could violate;
//   - no user trigger or rule on the tables the cascade deletes from or updates.
//
// The static guard (migrations.checkPluginForeignKeys) refuses the usual cases before anything runs; this is the check
// that decides. A constraint found here already exists (the plugin's migrations are committed): the error carries the
// statement that removes it.
func verifyCoreDeletes(ctx context.Context, tx pgx.Tx, id string) error {
	rows, err := tx.Query(ctx, `
	SELECT c.conname::text, c.conrelid::regclass::text, c.confrelid::regclass::text, c.conrelid, c.confrelid,
	       tn.nspname = 'core', c.confdeltype::text,
	       -- SET NULL (cols): PostgreSQL 15+ (through to_jsonb, so that older servers parse the query)
	       coalesce((SELECT array_agg(x::int2) FROM jsonb_array_elements_text(
	           CASE WHEN jsonb_typeof(to_jsonb(c) -> 'confdelsetcols') = 'array' THEN to_jsonb(c) -> 'confdelsetcols' ELSE '[]' END) x),
	         c.conkey)
	  FROM pg_constraint c
	  JOIN pg_class s ON s.oid = c.conrelid JOIN pg_namespace sn ON sn.oid = s.relnamespace
	  JOIN pg_class t ON t.oid = c.confrelid JOIN pg_namespace tn ON tn.oid = t.relnamespace
	 WHERE c.contype = 'f' AND ((tn.nspname = 'core' AND sn.nspname = ANY($1::text[])) OR tn.nspname = ANY($1::text[]))
	 ORDER BY 2, 1`, []string{id, id + "_api"})
	if err != nil {
		return err
	}
	fks, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (coreFK, error) {
		var f coreFK
		return f, r.Scan(&f.Name, &f.Table, &f.Target, &f.TableOID, &f.TargetOID, &f.Core, &f.Action, &f.Cols)
	})
	if err != nil {
		return err
	}
	var problems []string
	add := func(f coreFK, why string) {
		problems = append(problems, fmt.Sprintf("foreign key %s of %s onto %s %s (fix: ALTER TABLE %s DROP CONSTRAINT %s)",
			f.Name, f.Table, f.Target, why, f.Table, ident(f.Name)))
	}
	deleted, seen := map[uint32]string{}, map[int]bool{}
	for changed := true; changed; {
		changed = false
		for i, f := range fks {
			if _, hit := deleted[f.TargetOID]; seen[i] || (!f.Core && !hit) {
				continue
			}
			seen[i], changed = true, true
			switch f.Action {
			case "c":
				deleted[f.TableOID] = f.Table
			case "n":
				why, err := setNullBlockers(ctx, tx, f)
				if err != nil {
					return err
				}
				for _, w := range why {
					add(f, "is ON DELETE SET NULL but "+w)
				}
			default:
				add(f, "is not ON DELETE CASCADE or SET NULL")
			}
		}
	}
	oids := make([]uint32, 0, len(deleted))
	for o := range deleted {
		oids = append(oids, o)
	}
	slices.Sort(oids)
	hooks, err := blockingHooks(ctx, tx, oids, 8) // TRIGGER_TYPE_DELETE
	if err != nil {
		return err
	}
	problems = append(problems, hooks...)
	if len(problems) > 0 {
		return fmt.Errorf("pluginiso: plugin %s: its constraints could block a delete of a core user or group: %s",
			id, strings.Join(problems, "; "))
	}
	return nil
}

// setNullBlockers lists what could make the SET NULL of f fail.
func setNullBlockers(ctx context.Context, tx pgx.Tx, f coreFK) ([]string, error) {
	rows, err := tx.Query(ctx, `
	WITH col AS (SELECT a.attnum, a.attname::text AS name, a.attnotnull, a.atttypid FROM pg_attribute a
	              WHERE a.attrelid = $1::oid AND a.attnum = ANY($2::int2[]))
	SELECT 'column ' || name || ' is NOT NULL' FROM col WHERE attnotnull
	UNION ALL SELECT 'column ' || name || ' has the domain type ' || t.typname FROM col JOIN pg_type t ON t.oid = atttypid WHERE t.typtype = 'd'
	UNION ALL SELECT 'CHECK constraint ' || c.conname || ' involves the column' FROM pg_constraint c
	   WHERE c.conrelid = $1::oid AND c.contype = 'c' AND c.conkey && ($2::int2[] || 0::int2)
	UNION ALL SELECT 'CHECK constraint ' || c.conname || ' is NOT VALID' FROM pg_constraint c
	   WHERE c.conrelid = $1::oid AND c.contype = 'c' AND NOT c.convalidated
	UNION ALL SELECT 'the generated column ' || g.attname || ' depends on ' || col.name FROM col
	   JOIN pg_depend d ON d.refclassid = 'pg_class'::regclass AND d.refobjid = $1::oid AND d.refobjsubid = col.attnum
	   JOIN pg_attribute g ON g.attrelid = $1::oid AND g.attgenerated <> '' AND g.attnum <> col.attnum
	    AND ((d.classid = 'pg_attrdef'::regclass AND d.objid = (SELECT ad.oid FROM pg_attrdef ad WHERE ad.adrelid = g.attrelid AND ad.adnum = g.attnum))
	      OR (d.classid = 'pg_class'::regclass AND d.objid = g.attrelid AND d.objsubid = g.attnum))
	UNION ALL SELECT 'column ' || col.name || ' is a partition key' FROM col JOIN pg_partitioned_table p ON p.partrelid = $1::oid
	   AND col.attnum = ANY(p.partattrs::int2[])
	UNION ALL SELECT 'foreign key ' || c.conname || ' references the column' FROM pg_constraint c
	   WHERE c.confrelid = $1::oid AND c.contype = 'f' AND c.confkey && $2::int2[]
	UNION ALL SELECT DISTINCT 'index ' || i.indexrelid::regclass || ' could refuse a NULL in ' || col.name FROM col
	   JOIN pg_index i ON i.indrelid = $1::oid AND (col.attnum = ANY(i.indkey::int2[]) OR EXISTS (
	        -- in an expression or predicate; the index of a UNIQUE / EXCLUDE constraint depends on it through the constraint
	        SELECT 1 FROM pg_depend d WHERE d.refclassid = 'pg_class'::regclass AND d.refobjid = $1::oid AND d.refobjsubid = col.attnum
	           AND ((d.classid = 'pg_class'::regclass AND d.objid = i.indexrelid) OR (d.classid = 'pg_constraint'::regclass
	             AND d.objid IN (SELECT c.oid FROM pg_constraint c WHERE c.conindid = i.indexrelid AND c.contype IN ('u', 'x'))))))
	   -- a NULL key never conflicts (unless NULLS NOT DISTINCT), in a unique index or in an exclusion constraint
	   WHERE i.indexprs IS NOT NULL
	      OR (i.indisunique AND coalesce((to_jsonb(i) ->> 'indnullsnotdistinct')::boolean, false))
	      OR (i.indpred IS NOT NULL AND position(col.name IN pg_get_expr(i.indpred, i.indrelid)) > 0
	          AND pg_get_expr(i.indpred, i.indrelid) <> '(' || quote_ident(col.name) || ' IS NOT NULL)'
	          AND (i.indisunique OR i.indisexclusion OR pg_get_expr(i.indpred, i.indrelid) <> '(' || quote_ident(col.name) || ' IS NULL)'))`,
		f.TableOID, f.Cols)
	if err != nil {
		return nil, err
	}
	out, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, err
	}
	hooks, err := blockingHooks(ctx, tx, []uint32{f.TableOID}, 16) // TRIGGER_TYPE_UPDATE
	return append(out, hooks...), err
}

// blockingHooks lists the user triggers (of the pg_trigger.tgtype event bit) and the rules on tables oids.
func blockingHooks(ctx context.Context, tx pgx.Tx, oids []uint32, event int) ([]string, error) {
	rows, err := tx.Query(ctx, `
	SELECT 'trigger ' || t.tgname || ' on ' || t.tgrelid::regclass || ' runs in the core delete' FROM pg_trigger t
	 WHERE t.tgrelid = ANY($1::oid[]) AND NOT t.tgisinternal AND (t.tgtype::int & $2::int) <> 0
	UNION ALL SELECT 'rule ' || r.rulename || ' on ' || r.ev_class::regclass || ' rewrites the core delete' FROM pg_rewrite r
	 WHERE r.ev_class = ANY($1::oid[]) AND r.rulename <> '_RETURN'`, oids, event)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}
