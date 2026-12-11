package migrations

import (
	"fmt"
	"io/fs"
	"regexp"
	"strings"
)

var (
	sqlLineComment  = regexp.MustCompile(`--[^\n]*`)
	sqlBlockComment = regexp.MustCompile(`(?s)/\*.*?\*/`)
	sqlString       = regexp.MustCompile(`'(?:[^']|'')*'`)
	sqlDollarQuoted = regexp.MustCompile(`(?s)\$[A-Za-z_]*\$.*?\$[A-Za-z_]*\$`)

	ident = `(?:"[^"]+"|[A-Za-z_][A-Za-z0-9_]*)`
	qname = ident + `(?:\s*\.\s*` + ident + `)?`

	// Statements whose target object lives in a schema: CREATE/ALTER/DROP (TABLE|VIEW|SEQUENCE|TYPE|FUNCTION|...) <name>.
	reDDL = regexp.MustCompile(`(?i)\b(create|alter|drop)\s+(?:or\s+replace\s+)?(?:(?:temp|temporary|unlogged|materialized|recursive)\s+)*` +
		`(table|view|sequence|type|domain|function|procedure|aggregate|trigger|index|schema|extension|policy|rule)\s+` +
		`(?:concurrently\s+)?(?:if\s+(?:not\s+)?exists\s+)?(` + qname + `)`)
	// CREATE [UNIQUE] INDEX [name] ON [ONLY] <table>, CREATE TRIGGER ... ON <table>
	reOn        = regexp.MustCompile(`(?i)\bcreate\s+(?:unique\s+)?(?:index|trigger)\b[^;]*?\bon\s+(?:only\s+)?(` + qname + `)`)
	reSearch    = regexp.MustCompile(`(?i)\bset\s+(?:local\s+|session\s+)?search_path\b`)
	reTruncate  = regexp.MustCompile(`(?i)\btruncate\s+(?:table\s+)?(?:only\s+)?(` + qname + `)`)
	reSplitName = regexp.MustCompile(`\s*\.\s*`)
)

func stripSQL(s string) string {
	s = sqlBlockComment.ReplaceAllString(s, " ")
	s = sqlLineComment.ReplaceAllString(s, " ")
	s = sqlDollarQuoted.ReplaceAllString(s, "''")
	return sqlString.ReplaceAllString(s, "''")
}

// schemaOf returns the schema part of a possibly qualified name ("" when unqualified).
func schemaOf(name string) string {
	parts := reSplitName.Split(strings.TrimSpace(name), -1)
	if len(parts) < 2 {
		return ""
	}
	return strings.ToLower(strings.Trim(parts[0], `"`))
}

// CheckModuleSchema rejects migrations of a module (any schema other than core) that create, alter or drop
// objects outside the module's own schema (PLT-01). Objects must be schema-qualified with `schema`;
// unqualified tables would land in `public`. Indexes, triggers (named, not qualified) are checked through their
// ON <table> target. Core migrations are exempt (they own `core`).
func CheckModuleSchema(schema string, fsys fs.FS) error {
	if schema == "core" || fsys == nil {
		return nil
	}
	schema = strings.ToLower(schema)
	return fs.WalkDir(fsys, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(p, ".sql") {
			return err
		}
		b, err := fs.ReadFile(fsys, p)
		if err != nil {
			return err
		}
		sql := stripSQL(string(b))
		bad := func(what string) error {
			return fmt.Errorf("migration %s of schema %q: %s; module migrations may only touch their own schema", p, schema, what)
		}
		if reSearch.MatchString(sql) {
			return bad("SET search_path is not allowed")
		}
		for _, m := range reDDL.FindAllStringSubmatch(sql, -1) {
			kind, name := strings.ToLower(m[2]), m[3]
			switch kind {
			case "schema":
				if strings.Trim(strings.ToLower(name), `"`) != schema {
					return bad(fmt.Sprintf("%s SCHEMA %s", strings.ToUpper(m[1]), name))
				}
			case "extension":
				// extensions are installed by the DBA / core migration
				return bad(fmt.Sprintf("%s EXTENSION %s", strings.ToUpper(m[1]), name))
			case "index", "trigger", "policy", "rule":
				if s := schemaOf(name); s != "" && s != schema {
					return bad(fmt.Sprintf("%s %s %s", strings.ToUpper(m[1]), strings.ToUpper(kind), name))
				}
			default:
				if schemaOf(name) != schema {
					return bad(fmt.Sprintf("%s %s %s (must be qualified with %q)", strings.ToUpper(m[1]), strings.ToUpper(kind), name, schema))
				}
			}
		}
		for _, m := range reOn.FindAllStringSubmatch(sql, -1) {
			if schemaOf(m[1]) != schema {
				return bad("CREATE INDEX/TRIGGER ON " + m[1])
			}
		}
		for _, m := range reTruncate.FindAllStringSubmatch(sql, -1) {
			if schemaOf(m[1]) != schema {
				return bad("TRUNCATE " + m[1])
			}
		}
		return nil
	})
}
