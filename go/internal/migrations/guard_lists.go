package migrations

import (
	"fmt"
	"strings"
)

// EXT4 #3: object lists and ON targets. The regex checks only see the first name after a keyword, so
// `DROP TABLE shop.a, other.b`, `TRUNCATE shop.a, other.b` or `DROP TRIGGER t ON other.tbl` slipped through. This
// token-level pass checks every element of a comma-separated object list (DROP <kind>, TRUNCATE, LOCK, GRANT/REVOKE
// ... ON, COMMENT ON) and the ON <table> target of CREATE/ALTER/DROP TRIGGER|RULE|POLICY and COMMENT ON
// TRIGGER|RULE|POLICY|CONSTRAINT. Every name must be qualified with the module schema.

// dropListKinds are the DROP kinds that take a list of schema-qualified names (two-word kinds by their first word).
var dropListKinds = map[string]bool{
	"table": true, "view": true, "materialized": true, "sequence": true, "index": true, "type": true, "domain": true,
	"function": true, "procedure": true, "aggregate": true, "routine": true, "collation": true, "statistics": true,
	"text": true,
}

// grantObjectKinds are the object-kind keywords allowed between GRANT/REVOKE ... ON and the object list.
var grantObjectKinds = map[string]bool{
	"table": true, "sequence": true, "function": true, "procedure": true, "routine": true, "type": true, "domain": true,
}

func checkObjectLists(schema string, toks []sqlTok) string {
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
	skipIfExists := func(j int) int {
		if kw(j, "if") && kw(j+1, "exists") {
			return j + 2
		}
		return j
	}
	// qname reads a possibly qualified name at j: its schema ("" when unqualified), display text and the next index.
	qname := func(j int) (sch, name string, next int, ok bool) {
		if !at(j).isName() {
			return "", at(j).v, j, false
		}
		if op(j+1, ".") && at(j+2).isName() {
			return strings.ToLower(at(j).v), at(j).v + "." + at(j+2).v, j + 3, true
		}
		return "", at(j).v, j + 1, true
	}
	skipParens := func(j int) int {
		if !op(j, "(") {
			return j
		}
		depth := 0
		for ; j < len(toks); j++ {
			if op(j, "(") {
				depth++
			} else if op(j, ")") {
				depth--
				if depth == 0 {
					return j + 1
				}
			}
		}
		return j
	}
	// list checks a comma-separated list of names starting at j; per-element ONLY, trailing * and (args) allowed.
	list := func(what string, j int) string {
		for {
			if kw(j, "only") {
				j++
			}
			sch, name, next, ok := qname(j)
			if !ok || sch != schema {
				return fmt.Sprintf("%s %s (every object must be qualified with %q)", what, name, schema)
			}
			j = next
			if op(j, "*") {
				j++
			}
			j = skipParens(j)
			if !op(j, ",") {
				return ""
			}
			j++
		}
	}
	// onTarget checks `<name> ON [ONLY] <table>` starting at the object name j (TRIGGER/RULE/POLICY/CONSTRAINT).
	onTarget := func(what string, j int) string {
		if !at(j).isName() || !kw(j+1, "on") {
			return ""
		}
		j += 2
		if kw(j, "only") {
			j++
		}
		if kw(j, "domain") { // COMMENT ON CONSTRAINT c ON DOMAIN d
			j++
		}
		if sch, name, _, ok := qname(j); !ok || sch != schema {
			return fmt.Sprintf("%s ON %s (must be qualified with %q)", what, name, schema)
		}
		return ""
	}

	for i, t := range toks {
		if t.k != 'i' || !stmtStart(i) {
			continue
		}
		switch t.v {
		case "drop":
			j := i + 1
			switch {
			case kw(j, "trigger", "rule", "policy"):
				if what := onTarget("DROP "+strings.ToUpper(at(j).v), skipIfExists(j+1)); what != "" {
					return what
				}
			case at(j).k == 'i' && dropListKinds[at(j).v]:
				kind := at(j).v
				j++
				if kind == "materialized" && kw(j, "view") {
					j++
				}
				if kind == "text" && kw(j, "search") {
					j += 2 // configuration|dictionary|parser|template
				}
				if kw(j, "concurrently") {
					j++
				}
				if what := list("DROP "+strings.ToUpper(kind), skipIfExists(j)); what != "" {
					return what
				}
			}
		case "alter":
			if j := i + 1; kw(j, "trigger", "rule", "policy") {
				if what := onTarget("ALTER "+strings.ToUpper(at(j).v), skipIfExists(j+1)); what != "" {
					return what
				}
			}
		case "truncate", "lock":
			j := i + 1
			if kw(j, "table") {
				j++
			}
			if what := list(strings.ToUpper(t.v), j); what != "" {
				return what
			}
		case "grant", "revoke":
			j := i + 1
			for j < len(toks) && !op(j, ";") && !kw(j, "on") {
				j++
			}
			if !kw(j, "on") {
				continue // role membership: rejected by checkTokens
			}
			j++
			if kw(j, "all", "schema", "database", "tablespace", "language", "foreign", "large", "parameter") {
				continue // [ALL ...] IN SCHEMA / SCHEMA x are checked elsewhere; the others are not qualified names (reGrant)
			}
			if at(j).k == 'i' && grantObjectKinds[at(j).v] {
				j++
			}
			if what := list(strings.ToUpper(t.v)+" ON", j); what != "" {
				return what
			}
		case "comment":
			if !kw(i+1, "on") {
				continue
			}
			j := i + 2
			switch {
			case kw(j, "trigger", "rule", "policy", "constraint"):
				if what := onTarget("COMMENT ON "+strings.ToUpper(at(j).v), j+1); what != "" {
					return what
				}
			case kw(j, "column"): // schema.table.column: the table must be qualified
				if !at(j+1).isName() || strings.ToLower(at(j+1).v) != schema || !op(j+2, ".") || !at(j+3).isName() || !op(j+4, ".") {
					return fmt.Sprintf("COMMENT ON COLUMN %s (must be qualified with %q)", at(j+1).v, schema)
				}
			case kw(j, "schema"): // checked by checkTokens (SCHEMA <name>)
			default:
				j++ // the object kind; then the rest of a multi-word kind (MATERIALIZED VIEW, TEXT SEARCH CONFIGURATION...)
				for kw(j, commentKindWords...) && !op(j+1, ".") {
					j++
				}
				if what := list("COMMENT ON", j); what != "" {
					return what
				}
			}
		}
	}
	return ""
}

// commentKindWords are the trailing words of multi-word COMMENT ON object kinds.
var commentKindWords = []string{"view", "table", "search", "configuration", "dictionary", "parser", "template", "data",
	"wrapper", "method", "trigger", "object", "class", "family"}
