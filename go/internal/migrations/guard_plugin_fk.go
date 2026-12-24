package migrations

import (
	"fmt"
	"io/fs"
	"regexp"
	"slices"
	"strings"
)

// R-H2 (docs/internal/review-ext/PLUGIN-SECURITY-REVIEW.md, wave R): a foreign key of a plugin must never block a delete in the
// core (a group removed by an admin or by SCIM). coreReferenceOK already requires ON DELETE CASCADE | SET NULL on the
// key itself; this pass refuses what makes these actions fail:
//
//   - SET NULL on a column that cannot be null: NOT NULL, PRIMARY KEY or a CHECK on it (inline, table-level or added
//     by a later ALTER TABLE);
//   - a foreign key of the plugin onto one of its own tables whose rows such a cascade deletes, unless it is itself
//     ON DELETE CASCADE, or SET NULL on a nullable column (the default NO ACTION and RESTRICT block the delete).
//
// It reads the Up sections in file order, follows DROP TABLE / COLUMN / CONSTRAINT (an unnamed constraint by the name
// PostgreSQL gives it) and judges the final state. It does not follow renames: pluginiso.verifyCoreDeletes decides on
// the real catalog when the migrate job provisions the plugin. This pass exists because it runs before anything is
// created.

var reGooseDown = regexp.MustCompile(`(?mi)^[ \t]*--[ \t]*\+goose[ \t]+down\b`)

type pluginFK struct {
	file, table, target, name string   // target: "core.<t>" or a table name of the plugin
	key                       []string // the referencing columns
	cols                      []string // the columns ON DELETE SET NULL writes: key, or the list of SET NULL (cols)
	action                    string   // "cascade", "set null", "set default", "restrict", "no action"
}

type pluginCheck struct {
	name string
	cols []string // every name in the expression
}

type pluginDDL struct {
	fks     []pluginFK
	notNull map[string]map[string]bool // table -> columns
	checks  map[string][]pluginCheck   // table -> CHECK constraints
}

func checkPluginForeignKeys(schema string, fsys fs.FS) error {
	d := pluginDDL{notNull: map[string]map[string]bool{}, checks: map[string][]pluginCheck{}}
	err := fs.WalkDir(fsys, ".", func(p string, e fs.DirEntry, err error) error { // lexical order = version order
		if err != nil || e.IsDir() || !strings.HasSuffix(p, ".sql") {
			return err
		}
		b, err := fs.ReadFile(fsys, p)
		if err != nil {
			return err
		}
		src := string(b)
		if loc := reGooseDown.FindStringIndex(src); loc != nil {
			src = src[:loc[0]]
		}
		var toks []sqlTok
		if err := lexSQL(src, 0, &toks); err != nil {
			return err
		}
		for _, st := range splitToks(toks, ";") {
			d.statement(p, st)
		}
		return nil
	})
	if err != nil {
		return err
	}
	bad := func(fk pluginFK, why string) error {
		return fmt.Errorf("migration %s of plugin %q: the foreign key %s(%s) -> %s %s: it would block a delete in the core",
			fk.file, schema, fk.table, strings.Join(fk.cols, ", "), fk.target, why)
	}
	deleted := map[string]bool{}
	for changed := true; changed; {
		changed = false
		for _, fk := range d.fks {
			fromCore := strings.HasPrefix(fk.target, "core.")
			if !fromCore && !deleted[fk.target] {
				continue
			}
			switch fk.action {
			case "cascade":
				if !deleted[fk.table] {
					deleted[fk.table], changed = true, true
				}
			case "set null":
				for _, c := range fk.cols {
					if d.notNull[fk.table][c] {
						return bad(fk, "is ON DELETE SET NULL on a NOT NULL column")
					}
					if d.hasCheck(fk.table, c) {
						return bad(fk, "is ON DELETE SET NULL on a column with a CHECK constraint")
					}
				}
			default:
				return bad(fk, "is ON DELETE "+strings.ToUpper(fk.action)+
					" onto a table that a core delete cascades into (use CASCADE, or SET NULL on a nullable column)")
			}
		}
	}
	return nil
}

// splitToks splits toks at every token sep of parenthesis depth 0.
func splitToks(toks []sqlTok, sep string) [][]sqlTok {
	var out [][]sqlTok
	depth, start := 0, 0
	for i, t := range toks {
		if t.k != 'o' {
			continue
		}
		switch {
		case t.v == "(":
			depth++
		case t.v == ")":
			depth--
		case t.v == sep && depth <= 0:
			out = append(out, toks[start:i])
			start, depth = i+1, 0
		}
	}
	return append(out, toks[start:])
}

// tokSeq is a token list with lookahead helpers.
type tokSeq []sqlTok

func (s tokSeq) kw(i int, words ...string) bool {
	return i >= 0 && i < len(s) && s[i].k == 'i' && slices.Contains(words, s[i].v)
}
func (s tokSeq) op(i int, v string) bool { return i >= 0 && i < len(s) && s[i].k == 'o' && s[i].v == v }

// name reads a possibly qualified name at i: its last part and, for schema core, "core.<name>"; next is the index after.
func (s tokSeq) name(i int) (n string, next int) {
	if i >= len(s) || !s[i].isName() {
		return "", i
	}
	first := strings.ToLower(s[i].v)
	if s.op(i+1, ".") && i+2 < len(s) && s[i+2].isName() {
		n = strings.ToLower(s[i+2].v)
		if first == "core" {
			n = "core." + n
		}
		return n, i + 3
	}
	return first, i + 1
}

// parens returns the names in the parenthesis opening at i and the index after it.
func (s tokSeq) parens(i int) (names []string, next int) {
	if !s.op(i, "(") {
		return nil, i
	}
	depth := 0
	for ; i < len(s); i++ {
		switch {
		case s.op(i, "("):
			depth++
		case s.op(i, ")"):
			if depth--; depth == 0 {
				return names, i + 1
			}
		case s[i].isName():
			names = append(names, strings.ToLower(s[i].v))
		}
	}
	return names, i
}

func mark(m map[string]map[string]bool, table string, cols ...string) {
	if m[table] == nil {
		m[table] = map[string]bool{}
	}
	for _, c := range cols {
		m[table][c] = true
	}
}

// statement records one CREATE TABLE / ALTER TABLE / DROP TABLE.
func (d *pluginDDL) statement(file string, st []sqlTok) {
	s := tokSeq(st)
	i := 1
	for s.kw(i, "unlogged", "temp", "temporary", "local", "global") {
		i++
	}
	if !s.kw(i, "table") || !s.kw(0, "create", "alter", "drop") {
		return
	}
	verb := s[0].v
	for i++; s.kw(i, "if", "not", "exists", "only"); i++ {
		continue
	}
	table, i := s.name(i)
	if table == "" {
		return
	}
	switch verb {
	case "drop":
		for ; table != ""; table, i = s.name(i + 1) { // DROP TABLE a, b
			d.dropTable(table)
			if !s.op(i, ",") {
				return
			}
		}
		return
	case "create":
		if !s.op(i, "(") {
			return
		}
		_, end := s.parens(i)
		s = s[i+1 : max(end-1, i+1)]
	default:
		s = s[i:]
	}
	for _, el := range splitToks(s, ",") {
		d.element(file, table, el, verb == "alter")
	}
}

func (d *pluginDDL) hasCheck(table, col string) bool {
	for _, ch := range d.checks[table] {
		if slices.Contains(ch.cols, col) {
			return true
		}
	}
	return false
}

// dropTable forgets table, also as the target of a foreign key: a table created again under the same name starts clean.
func (d *pluginDDL) dropTable(table string) {
	delete(d.notNull, table)
	delete(d.checks, table)
	d.fks = slices.DeleteFunc(d.fks, func(fk pluginFK) bool { return fk.table == table || fk.target == table })
}

func (d *pluginDDL) dropColumn(table, col string) {
	delete(d.notNull[table], col)
	d.fks = slices.DeleteFunc(d.fks, func(fk pluginFK) bool { return fk.table == table && slices.Contains(fk.key, col) })
	d.checks[table] = slices.DeleteFunc(d.checks[table], func(ch pluginCheck) bool { return slices.Contains(ch.cols, col) })
}

// dropConstraint forgets the constraint cname of table. Dropping a primary key leaves its columns NOT NULL.
func (d *pluginDDL) dropConstraint(table, cname string) {
	d.fks = slices.DeleteFunc(d.fks, func(fk pluginFK) bool {
		return fk.table == table && (fk.name == cname ||
			fk.name == "" && isDefaultName(cname, table+"_"+strings.Join(fk.key, "_"), "fkey"))
	})
	d.checks[table] = slices.DeleteFunc(d.checks[table], func(ch pluginCheck) bool {
		if ch.name != "" {
			return ch.name == cname
		}
		// <table>_<column>_check when the expression names one column, <table>_check otherwise
		return isDefaultName(cname, table, "check") ||
			slices.ContainsFunc(ch.cols, func(c string) bool { return isDefaultName(cname, table+"_"+c, "check") })
	})
}

// isDefaultName reports whether cname can be the name PostgreSQL gives an unnamed constraint: <base>_<suffix>, with a
// number after it when that name is taken. A name cut to 63 bytes counts as a match: the catalog check decides.
func isDefaultName(cname, base, suffix string) bool {
	if len(cname) >= 62 && strings.Contains(cname, "_"+suffix) {
		return true
	}
	n, ok := strings.CutPrefix(cname, base+"_"+suffix)
	return ok && strings.Trim(n, "0123456789") == ""
}

// element records one table element: a column, a table constraint or an ALTER TABLE action.
func (d *pluginDDL) element(file, table string, el []sqlTok, alter bool) {
	s := tokSeq(el)
	i := 0
	if alter {
		switch {
		case s.kw(0, "drop"):
			j := 1
			if s.kw(j, "constraint") {
				j++
				for s.kw(j, "if", "exists") {
					j++
				}
				if cname, _ := s.name(j); cname != "" {
					d.dropConstraint(table, cname)
				}
				return
			}
			if s.kw(j, "column") {
				j++
			}
			for s.kw(j, "if", "exists") {
				j++
			}
			if col, _ := s.name(j); col != "" {
				d.dropColumn(table, col)
			}
			return
		case s.kw(0, "alter"):
			i = 1
			if s.kw(i, "column") {
				i++
			}
			c, n := s.name(i)
			if s.kw(n, "set") && s.kw(n+1, "not") && s.kw(n+2, "null") {
				mark(d.notNull, table, c)
			} else if s.kw(n, "drop") && s.kw(n+1, "not") {
				delete(d.notNull[table], c)
			}
			return
		case !s.kw(0, "add"):
			return
		}
		for i = 1; s.kw(i, "column", "if", "not", "exists"); i++ {
			continue
		}
	}
	cname := ""
	if s.kw(i, "constraint") {
		cname, _ = s.name(i + 1)
		i += 2
	}
	switch {
	case s.kw(i, "foreign"):
		cols, n := s.parens(i + 2)
		d.reference(file, table, cname, cols, s, n)
		return
	case s.kw(i, "check"):
		cols, _ := s.parens(i + 1)
		d.checks[table] = append(d.checks[table], pluginCheck{name: cname, cols: cols})
		return
	case s.kw(i, "primary"):
		cols, _ := s.parens(i + 2)
		mark(d.notNull, table, cols...)
		return
	case s.kw(i, "unique", "exclude", "like"):
		return
	}
	col, n := s.name(i)
	if col == "" {
		return
	}
	colConstraint := ""
	for j := n; j < len(s); {
		switch {
		case s.op(j, "("):
			_, j = s.parens(j)
			continue
		case s.kw(j, "constraint"):
			colConstraint, _ = s.name(j + 1)
			j += 2
			continue
		case s.kw(j, "not") && s.kw(j+1, "null"), s.kw(j, "primary"):
			mark(d.notNull, table, col)
			colConstraint = ""
		case s.kw(j, "check"):
			cols, _ := s.parens(j + 1)
			d.checks[table] = append(d.checks[table], pluginCheck{name: colConstraint, cols: cols})
			colConstraint = ""
		case s.kw(j, "references"):
			d.reference(file, table, colConstraint, []string{col}, s, j)
			colConstraint = ""
		}
		j++
	}
}

// reference records the REFERENCES clause at s[i].
func (d *pluginDDL) reference(file, table, cname string, cols []string, s tokSeq, i int) {
	if !s.kw(i, "references") {
		return
	}
	target, n := s.name(i + 1)
	fk := pluginFK{file: file, table: table, target: target, name: cname, key: cols, cols: cols, action: "no action"}
	for ; n < len(s) && !s.kw(n, "references"); n++ {
		if s.kw(n, "on") && s.kw(n+1, "delete") {
			switch {
			case s.kw(n+2, "cascade", "restrict"):
				fk.action = s[n+2].v
			case s.kw(n+2, "set") && s.kw(n+3, "null", "default"):
				fk.action = "set " + s[n+3].v
				if set, _ := s.parens(n + 4); len(set) > 0 { // SET NULL (cols), PostgreSQL 15+
					fk.cols = set
				}
			}
			break
		}
	}
	d.fks = append(d.fks, fk)
}
