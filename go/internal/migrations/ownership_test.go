package migrations

import (
	"io/fs"
	"maps"
	"os"
	"path"
	"regexp"
	"slices"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

// ARC-12 (N-18, ARCH-01), level 1: every table of schema core has a declared owner in core/ownership.yaml.

type tableOwner struct {
	Owner   string   `yaml:"owner"`
	Writers []string `yaml:"writers"`
}

var (
	createTable = regexp.MustCompile(`(?i)\bCREATE\s+(?:UNLOGGED\s+)?TABLE\s+(?:IF\s+NOT\s+EXISTS\s+)?core\.([a-z_0-9]+)(\s+PARTITION\s+OF)?`)
	dropTable   = regexp.MustCompile(`(?i)\bDROP\s+TABLE\s+(?:IF\s+EXISTS\s+)?([a-z_0-9.,\s]+?)(?:\s+CASCADE)?\s*;`)
	renameTable = regexp.MustCompile(`(?i)\bALTER\s+TABLE\s+(?:IF\s+EXISTS\s+)?core\.([a-z_0-9]+)\s+RENAME\s+TO\s+([a-z_0-9]+)`)
	sqlComment  = regexp.MustCompile(`--[^\n]*`)
)

// coreTables is the set of tables of schema core after every Up migration; partitions belong to their parent.
func coreTables(t *testing.T, fsys fs.FS) map[string]bool {
	t.Helper()
	files, err := fs.Glob(fsys, "*.sql") // sorted: the order goose applies them
	if err != nil || len(files) == 0 {
		t.Fatalf("no migration found: %v", err)
	}
	tables := map[string]bool{}
	for _, f := range files {
		b, err := fs.ReadFile(fsys, f)
		if err != nil {
			t.Fatal(err)
		}
		up, _, _ := strings.Cut(string(b), "+goose Down")
		up = sqlComment.ReplaceAllString(up, "")
		for _, m := range createTable.FindAllStringSubmatch(up, -1) {
			if m[2] == "" {
				tables[strings.ToLower(m[1])] = true
			}
		}
		for _, m := range dropTable.FindAllStringSubmatch(up, -1) {
			for name := range strings.SplitSeq(m[1], ",") {
				if n, ok := strings.CutPrefix(strings.ToLower(strings.TrimSpace(name)), "core."); ok {
					delete(tables, n)
				}
			}
		}
		for _, m := range renameTable.FindAllStringSubmatch(up, -1) {
			delete(tables, strings.ToLower(m[1]))
			tables[strings.ToLower(m[2])] = true
		}
	}
	return tables
}

func TestARC12_EveryCoreTableHasAnOwner(t *testing.T) {
	b, err := os.ReadFile("core/ownership.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Tables map[string]tableOwner `yaml:"tables"`
	}
	dec := yaml.NewDecoder(strings.NewReader(string(b)))
	dec.KnownFields(true)
	if err := dec.Decode(&doc); err != nil { // a duplicate table is a decode error
		t.Fatalf("core/ownership.yaml: %v", err)
	}

	tables := coreTables(t, Core())
	for _, name := range slices.Sorted(maps.Keys(tables)) {
		if _, ok := doc.Tables[name]; !ok {
			t.Errorf("core.%s has no owner: add it to go/internal/migrations/core/ownership.yaml", name)
		}
	}
	// go/<component> must be a directory, so an owner or writer that moved is noticed.
	isComponent := func(c string) bool {
		st, err := os.Stat(path.Join("../..", c))
		return err == nil && st.IsDir()
	}
	for _, name := range slices.Sorted(maps.Keys(doc.Tables)) {
		o := doc.Tables[name]
		if !tables[name] {
			t.Errorf("ownership.yaml lists core.%s, which no migration creates: remove it", name)
		}
		if o.Owner == "" || !isComponent(o.Owner) {
			t.Errorf("core.%s: owner %q is not a directory under go/", name, o.Owner)
		}
		for _, w := range o.Writers {
			if !strings.HasPrefix(w, "sql:") && !isComponent(w) {
				t.Errorf("core.%s: writer %q is not a directory under go/ (database functions are sql:<name>)", name, w)
			}
		}
	}
}
