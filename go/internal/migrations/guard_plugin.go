package migrations

import (
	"fmt"
	"io/fs"
	"strings"
)

// CheckPluginSchema is CheckModuleSchema plus the plugin rules (P7, docs/review-ext/PLUGIN-SECURITY-REVIEW.md C1).
// Plugin migrations run logged in as the plugin's own role (pluginiso.MigrateAsPlugin), so the database already
// refuses anything outside its schema; this static pass rejects, before anything runs, the constructs that hide SQL
// from a reviewer or that only make sense to escalate:
//
//   - DO blocks, EXECUTE (dynamic SQL, also EXECUTE FUNCTION of a trigger) and any dollar-quoted text ($$, $tag$);
//   - SECURITY DEFINER functions/procedures (plain CREATE FUNCTION in LANGUAGE sql/plpgsql with a '...' body is
//     allowed: it is SECURITY INVOKER and owned by the plugin role);
//   - GRANT / REVOKE of any kind, ALTER DEFAULT PRIVILEGES, SET/RESET ROLE, SET/RESET SESSION AUTHORIZATION, RESET ALL;
//   - LISTEN / NOTIFY / UNLISTEN, pg_notify(), advisory locks (pg_advisory_*), large objects (lo_*);
//   - any reference to core.* or core_api.* (no foreign key to the core, no read of it: Deps.Users and friends).
func CheckPluginSchema(schema string, fsys fs.FS) error {
	if err := CheckModuleSchema(schema, fsys); err != nil {
		return err
	}
	if fsys == nil {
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
		bad := func(what string) error {
			return fmt.Errorf("migration %s of plugin %q: %s is not allowed in a plugin migration", p, schema, what)
		}
		src := string(b)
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
	stmtStart := func(i int) bool { return i == 0 || op(i-1, ";") || kw(i-1, "begin", "then", "else", "loop", "as") }
	for i, t := range toks {
		if t.isName() && (strings.ToLower(t.v) == "core" || strings.ToLower(t.v) == "core_api") && op(i+1, ".") {
			return "a reference to " + strings.ToLower(t.v) + "." + at(i+2).v + " (a plugin reads the core through Deps only)"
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
		if op(i+1, "(") && (t.v == "pg_notify" || strings.HasPrefix(t.v, "pg_advisory") || strings.HasPrefix(t.v, "pg_try_advisory") ||
			strings.HasPrefix(t.v, "lo_")) {
			return "function " + t.v + "()"
		}
	}
	return ""
}
