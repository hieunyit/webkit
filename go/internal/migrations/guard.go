package migrations

import (
	"errors"
	"fmt"
	"io/fs"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"
)

// The guard (PLT-01, X11, EXT3 R2-S5) is a conservative static check of module migrations. It cannot use a real
// Postgres parser (pg_query_go needs cgo; the server builds with CGO_ENABLED=0), so it relies on:
//
//  1. a lexer that follows the Postgres scanner closely: nested /* */ comments, '' and E'' strings (backslash
//     escapes), string continuation across newlines, "quoted" identifiers, $tag$ dollar quotes (tag grammar of
//     scan.l), identifiers containing $. U&'' / U&"" (unicode escapes) are rejected outright.
//  2. bodies are code: dollar-quoted text is always scanned as SQL; inside DO and CREATE FUNCTION/PROCEDURE
//     statements (and inside any body) every '...' string is decoded and scanned as SQL too.
//  3. deny-by-default for the core schema: core.<x> may only appear as REFERENCES core.x (foreign keys) or as a
//     read FROM/JOIN core.x (not a function call, not DELETE FROM).
//  4. a denylist of statement kinds that act outside a schema (roles, rules, publications, DROP OWNED, SET ROLE,
//     session_replication_role, untrusted languages, COPY, role grants, functions that run SQL text...).
//  5. the original regex checks (own-schema DDL/DML) run on the normalized token text.

var (
	ident = `(?:"[^"]+"|[A-Za-z_][A-Za-z0-9_$]*)`
	qname = ident + `(?:\s*\.\s*` + ident + `)?`

	// Statements whose target object lives in a schema: CREATE/ALTER/DROP (TABLE|VIEW|SEQUENCE|TYPE|FUNCTION|...) <name>.
	reDDL = regexp.MustCompile(`(?i)\b(create|alter|drop)\s+(?:or\s+replace\s+)?(?:(?:temp|temporary|unlogged|materialized|recursive)\s+)*` +
		`(table|view|sequence|type|domain|function|procedure|aggregate|trigger|index|schema|extension|policy|rule)\s+` +
		`(?:concurrently\s+)?(?:if\s+(?:not\s+)?exists\s+)?(` + qname + `)`)
	// CREATE [OR REPLACE] [UNIQUE|CONSTRAINT] INDEX|TRIGGER ... ON [ONLY] <table>
	reOn = regexp.MustCompile(`(?i)\bcreate\s+(?:or\s+replace\s+)?(?:unique\s+|constraint\s+)?(?:index|trigger)\b[^;]*?\bon\s+(?:only\s+)?(` + qname + `)`)
	// CREATE/ALTER/DROP POLICY name ON <table>
	rePolicy    = regexp.MustCompile(`(?i)\b(?:create|alter|drop)\s+policy\s+(?:if\s+exists\s+)?` + ident + `\s+on\s+(` + qname + `)`)
	reSearch    = regexp.MustCompile(`(?i)\bset\s+(?:local\s+|session\s+)?search_path\b`)
	reTruncate  = regexp.MustCompile(`(?i)\btruncate\s+(?:table\s+)?(?:only\s+)?(` + qname + `)`)
	reSplitName = regexp.MustCompile(`\s*\.\s*`)

	// DML targets: INSERT INTO / UPDATE ... SET / DELETE FROM / MERGE INTO. (ON UPDATE, FOR UPDATE and
	// ON CONFLICT DO UPDATE SET are not followed by "<name> SET", so they do not match.)
	reDML = regexp.MustCompile(`(?i)\b(?:insert\s+into|delete\s+from|merge\s+into|copy)\s+(?:only\s+)?(` + qname + `)`)
	reUpd = regexp.MustCompile(`(?i)\bupdate\s+(?:only\s+)?(` + qname + `)\s+(?:\*\s+)?(?:(?:as\s+)?` + ident + `\s+)?set\b`)
	// GRANT/REVOKE ... ON [TABLE|SEQUENCE|FUNCTION] <name>, and ... IN SCHEMA <schema>
	reGrant = regexp.MustCompile(`(?i)\b(?:grant|revoke)\b[^;]*?\bon\s+(?:table\s+|sequence\s+|function\s+|procedure\s+)?(` + qname + `)`)
	reInSch = regexp.MustCompile(`(?i)\bin\s+schema\s+(` + ident + `)`)
	reExec  = regexp.MustCompile(`(?i)\bexecute\b`)
)

const maxQuoteDepth = 6

type sqlTok struct {
	k    byte // 'i' identifier/keyword (lower-cased), 'q' "quoted" identifier, 's' opaque string, 'o' punctuation, 'n' number/param
	v    string
	body bool // inside a DO / CREATE FUNCTION / CREATE PROCEDURE statement or inside a body
}

func (t sqlTok) isName() bool { return t.k == 'i' || t.k == 'q' }

func isIdentStart(c byte) bool {
	return c == '_' || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || c >= 0x80
}
func isIdentCont(c byte) bool { return isIdentStart(c) || (c >= '0' && c <= '9') || c == '$' }
func isSpace(c byte) bool {
	return c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\f' || c == '\v'
}

var errUnterminated = errors.New("unterminated quote or comment")

// skipBlockComment returns the index after a (nested, as in Postgres) /* */ comment starting at i.
func skipBlockComment(s string, i int) (int, bool) {
	depth := 0
	for i < len(s) {
		switch {
		case strings.HasPrefix(s[i:], "/*"):
			depth++
			i += 2
		case strings.HasPrefix(s[i:], "*/"):
			depth--
			i += 2
			if depth == 0 {
				return i, true
			}
		default:
			i++
		}
	}
	return i, false
}

// quoteContinues reports whether, after a closing quote at p-1, Postgres continues the same literal: horizontal
// whitespace or -- comments, a newline, then whitespace or -- comment lines, then a quote (scan.l quotecontinue).
func quoteContinues(s string, p int) (int, bool) {
	i := p
	for i < len(s) {
		if s[i] == ' ' || s[i] == '\t' || s[i] == '\f' {
			i++
		} else if strings.HasPrefix(s[i:], "--") {
			for i < len(s) && s[i] != '\n' && s[i] != '\r' {
				i++
			}
		} else {
			break
		}
	}
	if i >= len(s) || (s[i] != '\n' && s[i] != '\r') {
		return p, false
	}
	for i < len(s) {
		if isSpace(s[i]) {
			i++
		} else if strings.HasPrefix(s[i:], "--") {
			for i < len(s) && s[i] != '\n' && s[i] != '\r' {
				i++
			}
		} else {
			break
		}
	}
	if i < len(s) && s[i] == '\'' {
		return i, true
	}
	return p, false
}

// readString reads a '...' literal whose opening quote is at i (escape: backslash escapes of an E” string).
// It returns the decoded content and the index after the literal (including continuation segments).
func readString(s string, i int, escape bool) (string, int, error) {
	var b strings.Builder
	i++ // opening quote
	for {
		if i >= len(s) {
			return "", i, errUnterminated
		}
		c := s[i]
		switch {
		case c == '\'' && i+1 < len(s) && s[i+1] == '\'':
			b.WriteByte('\'')
			i += 2
		case c == '\'':
			i++
			if j, ok := quoteContinues(s, i); ok {
				i = j + 1
				continue
			}
			return b.String(), i, nil
		case c == '\\' && escape:
			if i+1 >= len(s) {
				return "", i, errUnterminated
			}
			i = decodeEscape(s, i+1, &b)
		default:
			b.WriteByte(c)
			i++
		}
	}
}

// decodeEscape decodes the E” escape whose letter is at i, writing it to b; returns the next index.
func decodeEscape(s string, i int, b *strings.Builder) int {
	hexRun := func(start, maxN int) (int, int) {
		j := start
		for j < len(s) && j-start < maxN && strings.IndexByte("0123456789abcdefABCDEF", s[j]) >= 0 {
			j++
		}
		v, _ := strconv.ParseUint(s[start:j], 16, 32)
		return int(v), j
	}
	switch c := s[i]; c {
	case 'b':
		b.WriteByte('\b')
	case 'f':
		b.WriteByte('\f')
	case 'n':
		b.WriteByte('\n')
	case 'r':
		b.WriteByte('\r')
	case 't':
		b.WriteByte('\t')
	case 'x':
		if v, j := hexRun(i+1, 2); j > i+1 {
			b.WriteByte(byte(v))
			return j
		}
		b.WriteByte('x')
	case 'u', 'U':
		n := 4
		if c == 'U' {
			n = 8
		}
		if v, j := hexRun(i+1, n); j == i+1+n {
			b.WriteRune(rune(v))
			return j
		}
		b.WriteByte(c)
	default:
		if c >= '0' && c <= '7' {
			j := i
			for j < len(s) && j-i < 3 && s[j] >= '0' && s[j] <= '7' {
				j++
			}
			v, _ := strconv.ParseUint(s[i:j], 8, 16)
			b.WriteByte(byte(v))
			return j
		}
		b.WriteByte(c)
	}
	return i + 1
}

// dollarTag returns the $tag$ delimiter starting at i ("" when s[i:] does not start one).
func dollarTag(s string, i int) string {
	j := i + 1
	if j < len(s) && s[j] == '$' {
		return "$$"
	}
	if j >= len(s) || !isIdentStart(s[j]) {
		return ""
	}
	j++
	for j < len(s) && (isIdentStart(s[j]) || (s[j] >= '0' && s[j] <= '9')) {
		j++
	}
	if j < len(s) && s[j] == '$' {
		return s[i : j+1]
	}
	return ""
}

// lexSQL tokenizes s, appending to out. Bodies (dollar-quoted text, and string literals of DO / CREATE
// FUNCTION / CREATE PROCEDURE statements or of nested bodies) are tokenized recursively and inlined. At depth 0 an
// unterminated literal is an error (Postgres would reject it too); inside a body the quote character is skipped and
// the rest is scanned as SQL, so hiding text behind a bad quote only makes the guard look at more.
func lexSQL(s string, depth int, out *[]sqlTok) error {
	if depth > maxQuoteDepth {
		return errors.New("quoting nested too deeply")
	}
	var head []string // first tokens of the current statement at this level
	isBody := func() bool {
		if depth > 0 {
			return true
		}
		h := head
		if len(h) > 0 && h[0] == "do" {
			return true
		}
		if len(h) > 0 && h[0] == "create" {
			h = h[1:]
			if len(h) >= 2 && h[0] == "or" && h[1] == "replace" {
				h = h[2:]
			}
			return len(h) > 0 && (h[0] == "function" || h[0] == "procedure")
		}
		return false
	}
	emit := func(t sqlTok) {
		t.body = isBody()
		*out = append(*out, t)
		switch {
		case t.k == 'o' && t.v == ";":
			head = head[:0]
		case len(head) < 4 && t.k == 'i':
			head = append(head, t.v)
		case len(head) < 4:
			head = append(head, "\x00")
		}
	}
	bad := func(i int, err error) (int, error) {
		if depth == 0 {
			return 0, err
		}
		return i + 1, nil // skip the quote, keep scanning
	}
	str := func(i int, escape bool) (int, error) {
		content, end, err := readString(s, i, escape)
		if err != nil {
			return bad(i, err)
		}
		if isBody() {
			if err := lexSQL(content, depth+1, out); err != nil {
				return 0, err
			}
			return end, nil
		}
		emit(sqlTok{k: 's'})
		return end, nil
	}
	for i := 0; i < len(s); {
		c := s[i]
		var err error
		switch {
		case isSpace(c):
			i++
		case strings.HasPrefix(s[i:], "--"):
			for i < len(s) && s[i] != '\n' && s[i] != '\r' {
				i++
			}
		case strings.HasPrefix(s[i:], "/*"):
			j, ok := skipBlockComment(s, i)
			if !ok {
				if i, err = bad(i, errUnterminated); err != nil {
					return err
				}
				continue
			}
			i = j
		case c == '\'':
			if i, err = str(i, false); err != nil {
				return err
			}
		case c == '"':
			j := i + 1
			var b strings.Builder
			for ; j < len(s); j++ {
				if s[j] == '"' {
					if j+1 < len(s) && s[j+1] == '"' {
						b.WriteByte('"')
						j++
						continue
					}
					break
				}
				b.WriteByte(s[j])
			}
			if j >= len(s) {
				if i, err = bad(i, errUnterminated); err != nil {
					return err
				}
				continue
			}
			emit(sqlTok{k: 'q', v: b.String()})
			i = j + 1
		case c == '$':
			if i+1 < len(s) && s[i+1] >= '0' && s[i+1] <= '9' {
				j := i + 1
				for j < len(s) && s[j] >= '0' && s[j] <= '9' {
					j++
				}
				emit(sqlTok{k: 'n', v: s[i:j]})
				i = j
				continue
			}
			tag := dollarTag(s, i)
			if tag == "" {
				emit(sqlTok{k: 'o', v: "$"})
				i++
				continue
			}
			body := s[i+len(tag):]
			end := strings.Index(body, tag)
			if end < 0 {
				if i, err = bad(i, errUnterminated); err != nil {
					return err
				}
				continue
			}
			if err := lexSQL(body[:end], depth+1, out); err != nil {
				return err
			}
			i += len(tag) + end + len(tag)
		case isIdentStart(c):
			j := i + 1
			for j < len(s) && isIdentCont(s[j]) {
				j++
			}
			w := strings.ToLower(s[i:j])
			if j < len(s) {
				switch {
				case w == "u" && s[j] == '&':
					if j+1 < len(s) && (s[j+1] == '\'' || s[j+1] == '"') {
						return errors.New(`unicode-escaped U&'' strings / U&"" identifiers are not allowed`)
					}
				case w == "e" && s[j] == '\'':
					if i, err = str(j, true); err != nil {
						return err
					}
					continue
				case (w == "b" || w == "x" || w == "n") && s[j] == '\'':
					if i, err = str(j, false); err != nil {
						return err
					}
					continue
				}
			}
			if !utf8.ValidString(w) {
				return errors.New("identifier is not valid UTF-8")
			}
			emit(sqlTok{k: 'i', v: w})
			i = j
		case c >= '0' && c <= '9':
			j := i + 1
			for j < len(s) && (isIdentCont(s[j]) || s[j] == '.') && s[j] != '$' {
				j++
			}
			emit(sqlTok{k: 'n', v: s[i:j]})
			i = j
		default:
			emit(sqlTok{k: 'o', v: string(c)})
			i++
		}
	}
	return nil
}

// normalized renders the tokens as plain text for the regex checks (strings become ”).
func normalized(toks []sqlTok) string {
	var b strings.Builder
	for _, t := range toks {
		switch t.k {
		case 'q':
			b.WriteString(`"` + t.v + `"`)
		case 's':
			b.WriteString(`''`)
		default:
			b.WriteString(t.v)
		}
		b.WriteByte(' ')
	}
	return b.String()
}

var (
	// CREATE/ALTER/DROP <kind> that act outside a schema (or rewrite other tables' behaviour).
	forbiddenObjects = map[string]bool{
		"role": true, "user": true, "group": true, "rule": true, "publication": true, "subscription": true,
		"server": true, "tablespace": true, "database": true, "language": true, "trusted": true, "procedural": true,
		"cast": true, "transform": true, "conversion": true, "event": true, "foreign": true, "access": true,
		"system": true,
	}
	// SET <param> that change identity, privileges, quoting or trigger firing.
	forbiddenSettings = map[string]bool{
		"role": true, "authorization": true, "session_authorization": true, "search_path": true,
		"standard_conforming_strings": true, "backslash_quote": true, "session_replication_role": true,
		"row_security": true, "default_transaction_read_only": true, "transaction_read_only": true,
		"check_function_bodies": true,
	}
	// Functions that run SQL text, change settings or touch the server outside the database.
	forbiddenFuncs        = map[string]bool{"set_config": true, "setval": true, "ts_stat": true, "ts_rewrite": true, "pg_terminate_backend": true, "pg_cancel_backend": true, "pg_reload_conf": true, "pg_rotate_logfile": true, "pg_promote": true, "pg_switch_wal": true, "pg_import_system_collations": true}
	forbiddenFuncPrefixes = []string{"query_to_xml", "cursor_to_xml", "dblink", "lo_", "pg_read_", "pg_ls_", "pg_file", "pg_stat_reset", "pg_replication_", "pg_create_", "pg_drop_", "pg_logical_", "pg_backup_"}
)

// checkTokens applies the token-level rules; it returns a description of the first violation ("" when clean).
func checkTokens(schema string, toks []sqlTok) string {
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
		// Deny-by-default: core.<x> only as REFERENCES core.x or a read FROM/JOIN core.x.
		if t.isName() && strings.ToLower(t.v) == "core" && op(i+1, ".") {
			ok := kw(i-1, "references") ||
				(kw(i-1, "from", "join") && !kw(i-2, "delete") && !op(i-2, ".") && at(i+2).isName() && !op(i+3, "("))
			if !ok {
				return fmt.Sprintf("reference to core.%s (only REFERENCES core.x and reads FROM/JOIN core.x are allowed)", at(i+2).v)
			}
		}
		if t.k != 'i' {
			if t.k == 'q' && op(i+1, "(") && isForbiddenFunc(strings.ToLower(t.v)) {
				return "function " + t.v + "() is not allowed"
			}
			continue
		}
		switch t.v {
		case "create", "alter", "drop":
			j := i + 1
			if kw(j, "or") && kw(j+1, "replace") {
				j += 2
			}
			if at(j).k == 'i' && forbiddenObjects[at(j).v] || (t.v == "alter" && kw(j, "default")) || (t.v == "create" && kw(j, "default")) {
				return strings.ToUpper(t.v + " " + at(j).v)
			}
		case "owned":
			if kw(i-1, "drop", "reassign") {
				return strings.ToUpper(at(i-1).v) + " OWNED"
			}
		case "import":
			if kw(i+1, "foreign") {
				return "IMPORT FOREIGN SCHEMA"
			}
		case "schema":
			if !kw(i-1, "create", "alter", "drop", "in", "on", "set", "foreign", "reindex") {
				continue
			}
			j := i + 1
			if kw(j, "if") {
				j++
				if kw(j, "not") {
					j++
				}
				j++ // exists
			}
			for {
				if !at(j).isName() || strings.ToLower(at(j).v) != schema {
					return fmt.Sprintf("SCHEMA %s", at(j).v)
				}
				if !op(j+1, ",") {
					break
				}
				j += 2
			}
		case "set":
			j := i + 1
			if kw(j, "local", "session") && !kw(j+1, "to") && !op(j+1, "=") {
				j++
			}
			if p := at(j); p.isName() && forbiddenSettings[strings.ToLower(p.v)] && !isUpdateAssignment(toks, i) {
				return "SET " + p.v
			}
		case "language":
			if !t.body {
				continue
			}
			if n := at(i + 1); !n.isName() || (strings.ToLower(n.v) != "sql" && strings.ToLower(n.v) != "plpgsql") {
				return "LANGUAGE " + n.v + " (only sql and plpgsql)"
			}
		case "grant", "revoke":
			if kw(i-1, "with") || kw(i+1, "option") {
				continue
			}
			hasOn := false
			for j := i + 1; j < len(toks) && !op(j, ";"); j++ {
				if kw(j, "on") {
					hasOn = true
					break
				}
			}
			if !hasOn {
				return strings.ToUpper(t.v) + " of role membership"
			}
		case "copy":
			if !op(i-1, "(") && !op(i-1, ",") && (at(i+1).isName() || op(i+1, "(")) {
				return "COPY"
			}
		case "load":
			if at(i+1).k == 's' || stmtStart(i) {
				return "LOAD"
			}
		}
		if op(i+1, "(") && isForbiddenFunc(t.v) {
			return "function " + t.v + "() is not allowed"
		}
	}
	return ""
}

func isForbiddenFunc(name string) bool {
	if forbiddenFuncs[name] {
		return true
	}
	for _, p := range forbiddenFuncPrefixes {
		if strings.HasPrefix(name, p) {
			return true
		}
	}
	return false
}

// isUpdateAssignment: the SET at i is the SET of an UPDATE (UPDATE [ONLY] t [*] [[AS] a] SET / DO UPDATE SET).
func isUpdateAssignment(toks []sqlTok, i int) bool {
	for j := i - 1; j >= 0 && j >= i-7; j-- {
		if toks[j].k == 'o' && toks[j].v == ";" {
			return false
		}
		if toks[j].k == 'i' && toks[j].v == "update" {
			return true
		}
	}
	return false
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
		bad := func(what string) error {
			return fmt.Errorf("migration %s of schema %q: %s; module migrations may only touch their own schema", p, schema, what)
		}
		var toks []sqlTok
		if err := lexSQL(string(b), 0, &toks); err != nil {
			return bad(err.Error())
		}
		if what := checkTokens(schema, toks); what != "" {
			return bad(what)
		}
		if what := checkObjectLists(schema, toks); what != "" {
			return bad(what)
		}
		return checkRegexes(schema, normalized(toks), bad)
	})
}

func checkRegexes(schema, sql string, bad func(string) error) error {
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
	for _, re := range []*regexp.Regexp{reOn, rePolicy} {
		for _, m := range re.FindAllStringSubmatch(sql, -1) {
			if schemaOf(m[1]) != schema {
				return bad("CREATE INDEX/TRIGGER/POLICY ON " + m[1])
			}
		}
	}
	for _, m := range reTruncate.FindAllStringSubmatch(sql, -1) {
		if schemaOf(m[1]) != schema {
			return bad("TRUNCATE " + m[1])
		}
	}
	// X11: DML and dynamic SQL (also inside DO blocks and function bodies) must stay in the module schema.
	if reExec.MatchString(sql) {
		return bad("EXECUTE (dynamic SQL) is not allowed")
	}
	for _, re := range []*regexp.Regexp{reDML, reUpd} {
		for _, m := range re.FindAllStringSubmatch(sql, -1) {
			if schemaOf(m[1]) != schema {
				return bad("DML on " + m[1] + " (must be qualified with " + fmt.Sprintf("%q", schema) + ")")
			}
		}
	}
	for _, m := range reGrant.FindAllStringSubmatch(sql, -1) {
		if schemaOf(m[1]) != schema {
			return bad("GRANT/REVOKE on " + m[1])
		}
	}
	for _, m := range reInSch.FindAllStringSubmatch(sql, -1) {
		if strings.Trim(strings.ToLower(m[1]), `"`) != schema {
			return bad("GRANT/REVOKE IN SCHEMA " + m[1])
		}
	}
	return nil
}
