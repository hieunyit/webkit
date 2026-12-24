package migrations

import (
	"fmt"
	"io/fs"
	"regexp"
	"strings"
	"testing/fstest"
)

// CheckPluginSchema is CheckModuleSchema plus the plugin rules (P7, docs/internal/review-ext/PLUGIN-SECURITY-REVIEW.md C1).
// Plugin migrations run logged in as the plugin's own role (pluginiso.MigrateAsPlugin), so the database already
// refuses anything outside its schema; this static pass rejects, before anything runs, the constructs that hide SQL
// from a reviewer or that only make sense to escalate:
//
//   - DO blocks, EXECUTE (dynamic SQL, also EXECUTE FUNCTION of a trigger) and any dollar-quoted text ($$, $tag$);
//   - SECURITY DEFINER functions/procedures (plain CREATE FUNCTION in LANGUAGE sql/plpgsql with a '...' body is
//     allowed: it is SECURITY INVOKER and owned by the plugin role);
//   - GRANT / REVOKE of any kind, ALTER DEFAULT PRIVILEGES, SET/RESET ROLE, SET/RESET SESSION AUTHORIZATION, RESET ALL;
//   - goose annotations other than Up, Down, StatementBegin, StatementEnd and NO TRANSACTION (see badGooseAnnotation);
//   - LISTEN / NOTIFY / UNLISTEN, pg_notify(), advisory locks (pg_advisory_*), large objects (lo_*);
//   - any reference to core.* or core_api.* (no read of the core: Deps.Users and friends), except exactly
//     REFERENCES core.users(id) / core.groups(id) followed by ON DELETE CASCADE or ON DELETE SET NULL (R1: a foreign
//     key that can never block a core delete, see checkPluginForeignKeys; the database grants REFERENCES only for
//     capabilities.core_references).
//
// Objects may live in schema <schema> or <schema>_api (R1: the views other plugins read with plugin_read).
func CheckPluginSchema(schema string, fsys fs.FS) error {
	if fsys == nil {
		return nil
	}
	schema = strings.ToLower(schema)
	if err := CheckModuleSchema(schema, apiAsOwnSchema(schema, fsys)); err != nil {
		return err
	}
	err := fs.WalkDir(fsys, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(p, ".sql") {
			return err
		}
		b, err := fs.ReadFile(fsys, p)
		if err != nil {
			return err
		}
		bad := func(what string) error {
			return fmt.Errorf("migration %s of plugin %q: %s is not allowed in a plugin migration", p, schema, what)
		}
		src := string(b)
		if line := badGooseAnnotation(src); line != "" {
			return bad(fmt.Sprintf("goose annotation %q (only Up, Down, StatementBegin, StatementEnd and NO TRANSACTION;"+
				" ENVSUB expands ${NAME} from the environment of the migrate job)", line))
		}
		if hasDollarQuote(src) {
			return bad("dollar-quoted text ($$ / $tag$; quote function bodies with '...')")
		}
		var toks []sqlTok
		if err := lexSQL(src, 0, &toks); err != nil {
			return bad(err.Error())
		}
		if what := checkPluginTokens(toks); what != "" {
			return bad(what)
		}
		return nil
	})
	if err != nil {
		return err
	}
	return checkPluginForeignKeys(schema, fsys) // R-H2: no foreign key of the plugin may block a core delete
}

// apiAsOwnSchema returns fsys with every "<schema>_api." qualifier read as "<schema>." for CheckModuleSchema: a
// plugin migration may create objects in both schemas (the database grants CREATE on exactly these two while the
// plugin's migrations run). Only .sql files are copied.
func apiAsOwnSchema(schema string, fsys fs.FS) fs.FS {
	re := regexp.MustCompile(`(?i)("?)\b` + regexp.QuoteMeta(schema) + `_api("?)\s*\.`)
	out := fstest.MapFS{}
	_ = fs.WalkDir(fsys, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(p, ".sql") {
			return err
		}
		b, err := fs.ReadFile(fsys, p)
		if err != nil {
			return err
		}
		out[p] = &fstest.MapFile{Data: re.ReplaceAll(b, []byte("${1}"+schema+"${2}."))}
		return nil
	})
	return out
}

// coreReferenceOK: toks[i] is "core" of "REFERENCES core.users(id)" or "core.groups(id)" and the column definition or
// constraint goes on with ON DELETE CASCADE / ON DELETE SET NULL before its end (",", ";" or ")" at depth 0).
func coreReferenceOK(toks []sqlTok, i int) bool {
	at := func(i int) sqlTok {
		if i < 0 || i >= len(toks) {
			return sqlTok{}
		}
		return toks[i]
	}
	kw := func(i int, w string) bool { return at(i).k == 'i' && at(i).v == w }
	op := func(i int, v string) bool { return at(i).k == 'o' && at(i).v == v }
	name := func(i int) string {
		if !at(i).isName() {
			return ""
		}
		return strings.ToLower(at(i).v)
	}
	if !kw(i-1, "references") || !op(i+1, ".") || (name(i+2) != "users" && name(i+2) != "groups") ||
		!op(i+3, "(") || name(i+4) != "id" || !op(i+5, ")") {
		return false
	}
	depth := 0
	for j := i + 6; j < len(toks); j++ {
		switch {
		case op(j, "("):
			depth++
		case op(j, ")"):
			if depth == 0 {
				return false
			}
			depth--
		case depth == 0 && (op(j, ",") || op(j, ";")):
			return false
		case depth == 0 && kw(j, "on") && kw(j+1, "delete"):
			return kw(j+2, "cascade") || (kw(j+2, "set") && kw(j+3, "null"))
		}
	}
	return false
}

// badGooseAnnotation returns the first goose annotation of src a plugin may not use, or "". The one that matters is
// ENVSUB ON: goose then replaces ${NAME} with environment variables of the migrate job, which holds the database URLs
// and the HMAC keys, so a migration could copy them into a table the plugin reads. Lines are read the way goose reads
// them (sqlparser: every "--" is dropped, names compare with EqualFold), so "ENV--SUB ON" does not get through; an
// allow-list also covers annotations a later goose version may add.
func badGooseAnnotation(src string) string {
	for line := range strings.Lines(src) {
		if !strings.HasPrefix(strings.TrimSpace(line), "--") || !strings.Contains(line, "+goose") {
			continue
		}
		cmd := strings.TrimSpace(strings.Replace(strings.ReplaceAll(line, "--", ""), "+goose", "", 1))
		ok := false
		for _, a := range []string{"Up", "Down", "StatementBegin", "StatementEnd", "NO TRANSACTION"} {
			ok = ok || strings.EqualFold(cmd, a)
		}
		if !ok {
			return strings.TrimSpace(line)
		}
	}
	return ""
}

// hasDollarQuote reports whether s contains a dollar-quoted string outside comments, '...' strings and "identifiers".
func hasDollarQuote(s string) bool {
	for i := 0; i < len(s); {
		c := s[i]
		switch {
		case strings.HasPrefix(s[i:], "--"):
			for i < len(s) && s[i] != '\n' && s[i] != '\r' {
				i++
			}
		case strings.HasPrefix(s[i:], "/*"):
			j, ok := skipBlockComment(s, i)
			if !ok {
				return false // unterminated: lexSQL reports it
			}
			i = j
		case c == '\'':
			escape := i > 0 && (s[i-1] == 'e' || s[i-1] == 'E') && (i < 2 || !isIdentCont(s[i-2]))
			_, j, err := readString(s, i, escape)
			if err != nil {
				return false
			}
			i = j
		case c == '"':
			j := strings.IndexByte(s[i+1:], '"')
			if j < 0 {
				return false
			}
			i += j + 2
		case c == '$':
			if (i == 0 || !isIdentCont(s[i-1])) && dollarTag(s, i) != "" {
				return true
			}
			i++
		default:
			i++
		}
	}
	return false
}

// checkPluginTokens applies the plugin-only token rules ("" when clean). Bodies were inlined by lexSQL, so a rule
// also fires inside a '...' function body.
func checkPluginTokens(toks []sqlTok) string {
	at := func(i int) sqlTok {
		if i < 0 || i >= len(toks) {
			return sqlTok{}
		}
		return toks[i]
	}
	kw := func(i int, words ...string) bool {
		t := at(i)
		if t.k != 'i' {
			return false
		}
		for _, w := range words {
			if t.v == w {
				return true
			}
		}
		return false
	}
	op := func(i int, v string) bool { return at(i).k == 'o' && at(i).v == v }
	// A statement also starts after a PL/pgSQL label (<<name>>), which the lexer splits into "<" "<" name ">" ">".
	stmtStart := func(i int) bool {
		return i == 0 || op(i-1, ";") || kw(i-1, "begin", "then", "else", "loop", "as") || (op(i-1, ">") && op(i-2, ">"))
	}
	for i, t := range toks {
		if t.isName() && strings.ToLower(t.v) == "core" && op(i+1, ".") && coreReferenceOK(toks, i) {
			continue
		}
		if t.isName() && (strings.ToLower(t.v) == "core" || strings.ToLower(t.v) == "core_api") && op(i+1, ".") {
			return "a reference to " + strings.ToLower(t.v) + "." + at(i+2).v + " (a plugin reads the core through Deps only)"
		}
		if fn := strings.ToLower(t.v); t.isName() && op(i+1, "(") && (fn == "pg_notify" || strings.HasPrefix(fn, "pg_advisory") ||
			strings.HasPrefix(fn, "pg_try_advisory") || strings.HasPrefix(fn, "lo_")) { // quoted names too: "pg_notify"(...)
			return "function " + fn + "()"
		}
		if t.k != 'i' {
			continue
		}
		switch t.v {
		case "do":
			if stmtStart(i) {
				return "DO"
			}
		case "execute":
			return "EXECUTE"
		case "security":
			if kw(i+1, "definer") {
				return "SECURITY DEFINER"
			}
		case "grant", "revoke":
			if !kw(i-1, "with") && !kw(i+1, "option") {
				return strings.ToUpper(t.v)
			}
		case "default":
			if kw(i-1, "alter") && kw(i+1, "privileges") {
				return "ALTER DEFAULT PRIVILEGES"
			}
		case "reset":
			if stmtStart(i) && kw(i+1, "role", "session", "all") {
				return "RESET " + strings.ToUpper(at(i+1).v)
			}
		case "set":
			j := i + 1
			if kw(j, "local", "session") && !kw(j+1, "to") && !op(j+1, "=") {
				j++
			}
			if isUpdateAssignment(toks, i) {
				continue
			}
			if kw(j, "role", "authorization", "session_authorization") || (kw(j, "session") && kw(j+1, "authorization")) {
				return "SET " + strings.ToUpper(at(j).v)
			}
		case "listen", "notify", "unlisten":
			if stmtStart(i) {
				return strings.ToUpper(t.v)
			}
		}
	}
	return ""
}
