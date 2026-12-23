package apisurface

import (
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// ARC-01 / DOCP-05: public (apisurface_test.go) is the single source of the public package list and its tiers.
// The table under "## Danh sách gói public" in docs/guides/public-api.md must list the same paths and tiers, and
// prose must not state a package count that disagrees with len(public).

const (
	publicAPIDoc    = "../../../docs/guides/public-api.md"
	tableAnchor     = "## Danh sách gói public"
	tableFixHint    = "edit the table in docs/guides/public-api.md (or the public list in go/internal/apisurface/apisurface_test.go) so both agree"
	countFixHint    = "do not hard-code the number: link to docs/guides/public-api.md, or use len(public)"
	tableRowPattern = "^\\| `go/([^`]+)`[^|]*\\| *([a-z-]+) *\\|"
)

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
	doc := readFile(t, publicAPIDoc)
	in := false
	table := map[string]string{}
	for _, line := range strings.Split(doc, "\n") {
		if strings.HasPrefix(line, "## ") {
			in = strings.TrimSpace(line) == tableAnchor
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
		t.Fatalf("docs/guides/public-api.md: no package rows found under %q (rows look like | `go/<path>` | <tier> | ... |)", tableAnchor)
	}
	for _, p := range public {
		tier, ok := table[p.Path]
		switch {
		case !ok:
			t.Errorf("docs/guides/public-api.md: go/%s is public (tier %s) but has no row in the table: %s", p.Path, p.Tier, tableFixHint)
		case tier != p.Tier:
			t.Errorf("docs/guides/public-api.md: go/%s has tier %q in the table but %q in the allow-list: %s", p.Path, tier, p.Tier, tableFixHint)
		}
	}
	for path := range table {
		if !slices.Contains(publicPaths(), path) {
			t.Errorf("docs/guides/public-api.md: the table lists go/%s but it is not in the allow-list: %s", path, tableFixHint)
		}
	}
}

var countPhrase = regexp.MustCompile(`(\d+) gói (?:Go )?public`)

// TestARC01_NoStaleHardCodedCount: a "N gói (Go )?public" phrase in the docs that quote the count must equal len(public).
func TestARC01_NoStaleHardCodedCount(t *testing.T) {
	for _, f := range []string{"../../../README.md", "../../../docs/COMPATIBILITY.md", publicAPIDoc} {
		for i, line := range strings.Split(readFile(t, f), "\n") {
			for _, m := range countPhrase.FindAllStringSubmatch(line, -1) {
				n, _ := strconv.Atoi(m[1])
				if n != len(public) {
					t.Errorf("%s:%d says %q but the allow-list has %d public packages: %s", strings.TrimPrefix(f, "../../../"), i+1, m[0], len(public), countFixHint)
				}
			}
		}
	}
}
