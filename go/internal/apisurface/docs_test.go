package apisurface

import (
	"io/fs"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// ARC-01 / DOCP-05: public (apisurface_test.go) is the single source of the public package list and its tiers.
// The table of public packages in guides/public-api.md must list the same paths and tiers in both languages, and prose
// must not state a package count that disagrees with len(public).

const (
	repoRoot        = "../../.."
	tableFixHint    = "edit the table in docs/en and docs/vi guides/public-api.md (or the public list in go/internal/apisurface/apisurface_test.go) so both agree"
	countFixHint    = "do not hard-code the number: link to the source instead (docs/en/guides/public-api.md for Go packages)"
	tableRowPattern = "^\\| `go/([^`]+)`[^|]*\\| *([a-z-]+) *\\|"
)

// publicAPIDocs maps guides/public-api.md of each language to the heading above its package table.
var publicAPIDocs = map[string]string{
	"docs/en/guides/public-api.md": "## Public packages",
	"docs/vi/guides/public-api.md": "## Danh sách gói public",
}

var tableRow = regexp.MustCompile(tableRowPattern)

func readFile(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestARC01_TiersAreValid(t *testing.T) {
	seen := map[string]bool{}
	for _, p := range public {
		switch p.Tier {
		case TierStable, TierExperimental, TierTestSupport:
		default:
			t.Errorf("go/%s has tier %q: use stable, experimental or test-support (docs/adr/ADR-api-stability-tiers.md)", p.Path, p.Tier)
		}
		if seen[p.Path] {
			t.Errorf("go/%s is listed twice in public", p.Path)
		}
		seen[p.Path] = true
	}
}

func TestARC01_PublicTableMatchesAllowList(t *testing.T) {
	for file, anchor := range publicAPIDocs {
		checkPublicTable(t, file, anchor)
	}
}

func checkPublicTable(t *testing.T, file, anchor string) {
	t.Helper()
	in := false
	table := map[string]string{}
	for _, line := range strings.Split(readFile(t, repoRoot+"/"+file), "\n") {
		if strings.HasPrefix(line, "## ") {
			in = strings.TrimSpace(line) == anchor
			continue
		}
		if !in {
			continue
		}
		if m := tableRow.FindStringSubmatch(line); m != nil {
			table[m[1]] = m[2]
		}
	}
	if len(table) == 0 {
		t.Errorf("%s: no package rows found under %q (rows look like | `go/<path>` | <tier> | ... |)", file, anchor)
		return
	}
	for _, p := range public {
		tier, ok := table[p.Path]
		switch {
		case !ok:
			t.Errorf("%s: go/%s is public (tier %s) but has no row in the table: %s", file, p.Path, p.Tier, tableFixHint)
		case tier != p.Tier:
			t.Errorf("%s: go/%s has tier %q in the table but %q in the allow-list: %s", file, p.Path, tier, p.Tier, tableFixHint)
		}
	}
	for path := range table {
		if !slices.Contains(publicPaths(), path) {
			t.Errorf("%s: the table lists go/%s but it is not in the allow-list: %s", file, path, tableFixHint)
		}
	}
}

// Count phrases in prose, Vietnamese and English. The number must be the first capture group.
var (
	goCountPhrases = []*regexp.Regexp{
		regexp.MustCompile(`(?i)(\d+)\**\s+gói\s+(?:Go\s+)?public`),
		regexp.MustCompile(`(?i)(\d+)\**\s+(?:stable\s+)?public\s+(?:Go\s+)?packages?`),
	}
	npmCountPhrases = []*regexp.Regexp{
		regexp.MustCompile(`(?i)(\d+)\**\s+(?:gói\s+npm|npm\s+packages?)`),
	}
	componentCountPhrase = regexp.MustCompile(`(?i)(\d+)\**\s+(?:core\s+components?|components?\s+lõi)`)
)

// Dated records keep the numbers that were true when they were written.
var historicalDocs = []string{
	"CHANGELOG.md", "docs/DECISIONS.md", "docs/COMPLIANCE", "docs/improvement/", "docs/plans/",
	"docs/audit/", "docs/internal/", "docs/archive/",
}

// livingDocs lists every Markdown file of the repository that describes the current state.
func livingDocs(t *testing.T) []string {
	t.Helper()
	var out []string
	err := fs.WalkDir(os.DirFS(repoRoot), ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			switch d.Name() {
			case ".git", ".claude", ".orch", "node_modules", "dist":
				return fs.SkipDir
			}
			return nil
		}
		if strings.HasSuffix(p, ".md") && !slices.ContainsFunc(historicalDocs, func(h string) bool { return strings.HasPrefix(p, h) }) {
			out = append(out, p)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// TestARC01_NoStaleHardCodedCount: a package count stated in any living Markdown file must match its source, and the
// number of core components is not written anywhere (docs/en/ARCHITECTURE.md lists them).
func TestARC01_NoStaleHardCodedCount(t *testing.T) {
	entries, err := os.ReadDir(repoRoot + "/web/packages")
	if err != nil {
		t.Fatal(err)
	}
	npm := 0
	for _, e := range entries {
		if e.IsDir() {
			npm++
		}
	}
	docs := livingDocs(t)
	for _, want := range []string{"README.md", "README.vi.md", "docs/en/COMPATIBILITY.md", "docs/vi/COMPATIBILITY.md", "docs/en/ARCHITECTURE.md", "docs/vi/guides/public-api.md"} {
		if !slices.Contains(docs, want) {
			t.Fatalf("%s was not scanned: the Markdown walk is broken", want)
		}
	}
	for _, f := range docs {
		for i, line := range strings.Split(readFile(t, repoRoot+"/"+f), "\n") {
			check := func(phrases []*regexp.Regexp, want int, source string) {
				for _, re := range phrases {
					for _, m := range re.FindAllStringSubmatch(line, -1) {
						if n, _ := strconv.Atoi(m[1]); n != want {
							t.Errorf("%s:%d says %q but %s has %d: %s", f, i+1, m[0], source, want, countFixHint)
						}
					}
				}
			}
			check(goCountPhrases, len(public), "the public allow-list")
			check(npmCountPhrases, npm, "web/packages")
			if m := componentCountPhrase.FindString(line); m != "" {
				t.Errorf("%s:%d says %q: do not hard-code the number of core components, link to docs/en/ARCHITECTURE.md", f, i+1, m)
			}
		}
	}
}
