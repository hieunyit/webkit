package migrations

// Expand-only lint (TST-04, docs/en/runbook.md 2.0b). A MINOR release may only widen the `core` schema, so that the
// previous image keeps working on the new schema after `helm rollback`. checkExpandOnly looks at the Up section of
// one core migration and reports the statements that would break that binary. It is a static check on the tokens of
// lexSQL (comments and ordinary strings are ignored; DO blocks and function bodies are read as SQL), run by the
// package tests on every core migration that is not in expand_baseline.txt.
//
// Refused: DROP TABLE / SCHEMA / COLUMN / CONSTRAINT, RENAME and SET SCHEMA (indexes and constraints may be
// renamed), ALTER COLUMN ... TYPE, SET NOT NULL without an earlier UPDATE of that column in the same file,
// ADD COLUMN ... NOT NULL without a DEFAULT, TRUNCATE, DELETE without WHERE, and DROP of a core_api function or view
// (the plugin-facing contract). DROP INDEX is only a warning.
//
// Not covered: new constraints or unique indexes that an old binary could violate, and changes of what a function or
// view does. Review those by hand.
//
// A deliberate exception is the first line of the file: `-- expand-exception: <reason>`. This directory is in
// CODEOWNERS.

import (
	"errors"
	"fmt"
	"slices"
	"strings"
)

const exceptionMarker = "-- expand-exception:"

// expandReport is the result for one migration. Violations is empty when the file has a valid exception.
type expandReport struct {
	Violations []string
	Warnings   []string
	Exception  string // the reason of the marker on the first line, "" without one
}

// upSection returns the lines goose runs on the way up. It follows the annotation rules of goose's sqlparser (which
// is internal to goose): anything it cannot read is an error, never a silently skipped part of the file.
func upSection(src string) (string, error) {
	var up strings.Builder
	state := "" // "", "up" or "down"
	for _, line := range strings.Split(src, "\n") {
		line = strings.TrimSuffix(line, "\r")
		if strings.HasPrefix(strings.TrimSpace(line), "--") && strings.Contains(line, "+goose") {
			if line != strings.TrimLeft(line, " \t") {
				return "", fmt.Errorf("goose annotation with leading whitespace: %q", line)
			}
			cmd := strings.TrimSpace(strings.Replace(strings.ReplaceAll(line, "--", ""), "+goose", "", 1))
			switch strings.ToLower(cmd) {
			case "up":
				if state != "" {
					return "", errors.New("duplicate -- +goose Up")
				}
				state = "up"
			case "down":
				if state != "up" {
					return "", errors.New("-- +goose Down without a preceding Up")
				}
				state = "down"
			case "statementbegin", "statementend", "no transaction":
			default:
				// ENVSUB would let the environment decide what SQL runs, which a static check cannot see.
				return "", fmt.Errorf("goose annotation %q is not allowed in a core migration", cmd)
			}
			continue
		}
		if state == "up" {
			up.WriteString(line)
			up.WriteByte('\n')
		}
	}
	if state == "" {
		return "", errors.New("no -- +goose Up annotation")
	}
	return up.String(), nil
}

func checkExpandOnly(src string) (expandReport, error) {
	var r expandReport
	first, _, _ := strings.Cut(src, "\n")
	if reason, ok := strings.CutPrefix(strings.TrimSpace(first), exceptionMarker); ok {
		if r.Exception = strings.TrimSpace(reason); r.Exception == "" {
			return r, fmt.Errorf("%q needs a reason", exceptionMarker)
		}
	} else if strings.Contains(src, exceptionMarker) {
		return r, fmt.Errorf("%q only counts on the first line of the file", exceptionMarker)
	}
	up, err := upSection(src)
	if err != nil {
		return r, err
	}
	var toks []sqlTok
	if err := lexSQL(up, 0, &toks); err != nil {
		return r, err
	}
	s := expandScan{toks: toks}
	s.run()
	r.Warnings = s.warnings
	if r.Exception == "" {
		r.Violations = s.violations
	}
	return r, nil
}

type expandScan struct {
	toks       []sqlTok
	violations []string
	warnings   []string
	backfilled []string // "<table>.<column>" assigned by an UPDATE seen so far
}

// word is the keyword or punctuation at i; quoted identifiers, strings and positions outside the file give "".
func (s *expandScan) word(i int) string {
	if i < 0 || i >= len(s.toks) || (s.toks[i].k != 'i' && s.toks[i].k != 'o') {
		return ""
	}
	return s.toks[i].v
}

func (s *expandScan) isName(i int) bool { return i >= 0 && i < len(s.toks) && s.toks[i].isName() }

func (s *expandScan) is(i int, words ...string) bool {
	for n, w := range words {
		if s.word(i+n) != w {
			return false
		}
	}
	return true
}

// skip passes over any of the optional words.
func (s *expandScan) skip(i int, optional ...string) int {
	for slices.Contains(optional, s.word(i)) {
		i++
	}
	return i
}

// name reads a possibly qualified name at i and returns it lower-cased with the index after it.
func (s *expandScan) name(i int) (string, int) {
	if !s.isName(i) {
		return "", i
	}
	n := strings.ToLower(s.toks[i].v)
	for i++; s.word(i) == "." && s.isName(i+1); i += 2 {
		n += "." + strings.ToLower(s.toks[i+1].v)
	}
	return n, i
}

// end returns the index where the clause starting at i stops: a ";" , an unmatched ")" or, with stopComma, a ",",
// all outside parentheses.
func (s *expandScan) end(i int, stopComma bool) int {
	depth := 0
	for ; i < len(s.toks); i++ {
		switch s.word(i) {
		case "(":
			depth++
		case ")":
			if depth == 0 {
				return i
			}
			depth--
		case ";":
			return i
		case ",":
			if stopComma && depth == 0 {
				return i
			}
		}
	}
	return i
}

// has reports whether word occurs in [from, to) outside parentheses.
func (s *expandScan) has(from, to int, word string) bool {
	depth := 0
	for i := from; i < to; i++ {
		switch s.word(i) {
		case "(":
			depth++
		case ")":
			depth--
		case word:
			if depth == 0 {
				return true
			}
		}
	}
	return false
}

func (s *expandScan) bad(format string, a ...any) {
	s.violations = append(s.violations, fmt.Sprintf(format, a...))
}

func (s *expandScan) run() {
	for i := range s.toks {
		switch s.word(i) {
		case "drop":
			s.drop(i)
		case "alter":
			s.alter(i)
		case "update":
			s.update(i)
		case "truncate":
			// not GRANT/REVOKE TRUNCATE ON, nor a trigger's BEFORE TRUNCATE ON
			if s.isName(i+1) && s.word(i+1) != "on" {
				name, _ := s.name(s.skip(i+1, "table", "only"))
				s.bad("TRUNCATE %s", name)
			}
		case "delete":
			if s.is(i, "delete", "from") {
				name, after := s.name(s.skip(i+2, "only"))
				if !s.has(after, s.end(after, false), "where") {
					s.bad("DELETE FROM %s without WHERE", name)
				}
			}
		}
	}
}

// drop checks the DROP <object> statements (DROP inside ALTER TABLE is handled by alterTable).
func (s *expandScan) drop(i int) {
	switch kind := s.word(i + 1); kind {
	case "table", "schema":
		name, _ := s.name(s.skip(i+2, "if", "exists"))
		s.bad("DROP %s %s", strings.ToUpper(kind), name)
	case "index":
		name, _ := s.name(s.skip(i+2, "concurrently", "if", "exists"))
		s.warnings = append(s.warnings, "DROP INDEX "+name+" (the previous release may get slower)")
	case "function", "procedure", "routine", "aggregate", "view", "materialized":
		j, stop := s.skip(i+2, "view", "if", "exists"), s.end(i+2, false)
		for j < stop {
			name, _ := s.name(j)
			if strings.HasPrefix(name, "core_api.") {
				s.bad("DROP %s %s (core_api is the contract with plugins)", strings.ToUpper(kind), name)
			}
			j = s.end(j, true) + 1 // next name of "DROP FUNCTION a(int), b(int)"
		}
	}
}

func (s *expandScan) alter(i int) {
	switch s.word(i + 1) {
	case "table":
		table, j := s.name(s.skip(i+2, "if", "exists", "only"))
		if s.word(j) == "*" {
			j++
		}
		for stop := s.end(j, false); j < stop; {
			e := s.end(j, true)
			s.alterTable(table, j, e)
			j = e + 1
		}
	case "view", "materialized", "sequence", "type", "function", "procedure", "routine", "aggregate", "schema", "domain":
		for j, stop := i+2, s.end(i+2, false); j < stop; j++ {
			switch {
			case s.word(j) == "rename" && s.word(j+1) != "constraint":
				s.bad("ALTER %s ... RENAME", strings.ToUpper(s.word(i+1)))
			case s.is(j, "set", "schema"):
				s.bad("ALTER %s ... SET SCHEMA", strings.ToUpper(s.word(i+1)))
			}
		}
	}
}

// alterTable checks one action (between the commas) of ALTER TABLE table.
func (s *expandScan) alterTable(table string, i, end int) {
	switch s.word(i) {
	case "drop":
		if s.word(i+1) == "constraint" {
			name, _ := s.name(s.skip(i+2, "if", "exists"))
			s.bad("ALTER TABLE %s DROP CONSTRAINT %s", table, name)
			return
		}
		name, _ := s.name(s.skip(i+1, "column", "if", "exists"))
		s.bad("ALTER TABLE %s DROP COLUMN %s", table, name)
	case "rename":
		if s.word(i+1) != "constraint" {
			s.bad("ALTER TABLE %s RENAME", table)
		}
	case "set":
		if s.word(i+1) == "schema" {
			s.bad("ALTER TABLE %s SET SCHEMA", table)
		}
	case "alter":
		col, j := s.name(s.skip(i+1, "column"))
		switch {
		case s.word(j) == "type" || s.is(j, "set", "data", "type"):
			s.bad("ALTER TABLE %s ALTER COLUMN %s TYPE", table, col)
		case s.is(j, "set", "not", "null") && !slices.Contains(s.backfilled, table+"."+col):
			s.bad("ALTER TABLE %s ALTER COLUMN %s SET NOT NULL without an earlier UPDATE of the column", table, col)
		}
	case "add":
		if slices.Contains([]string{"constraint", "primary", "unique", "foreign", "check", "exclude"}, s.word(i+1)) {
			return
		}
		col, j := s.name(s.skip(i+1, "column", "if", "not", "exists"))
		required := false
		for ; j < end; j++ {
			switch {
			case s.is(j, "not", "null"), s.is(j, "primary", "key"):
				required = true
			case s.word(j) == "default" && s.word(j+1) != "null", s.word(j) == "generated",
				s.word(j) == "serial", s.word(j) == "bigserial", s.word(j) == "smallserial":
				return // old INSERTs that do not name the column still work
			}
		}
		if required {
			s.bad("ALTER TABLE %s ADD COLUMN %s NOT NULL without DEFAULT", table, col)
		}
	}
}

// update records the columns assigned by "UPDATE t [AS a] SET c = ..., d = ...".
func (s *expandScan) update(i int) {
	table, j := s.name(s.skip(i+1, "only"))
	if table == "" {
		return
	}
	j = s.skip(j, "as")
	if s.word(j) != "set" && s.isName(j) {
		j++ // alias
	}
	if s.word(j) != "set" {
		return
	}
	for stop := s.end(j, false); j < stop; {
		if col, after := s.name(j + 1); s.word(after) == "=" {
			s.backfilled = append(s.backfilled, table+"."+col)
		}
		j = s.end(j+1, true)
	}
}
