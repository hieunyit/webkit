package config

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

// docs/{en,vi}/reference/config.md are generated from Registry() (DOCP-04). go test fails when a committed file differs;
// `make gen-config-docs` (WEBKIT_CONFIG_DOC_UPDATE=1) rewrites both.

func configDocPath(lang string) string {
	return filepath.Join("..", "..", "..", "docs", lang, "reference", "config.md")
}

// configDocLang holds the prose of one language. The English key descriptions come from Registry() itself.
type configDocLang struct {
	header, tls, dead, named string // sections, in the order of the page
	general                  string // title of the keys without a dot
	columns                  string // header cells of a key table
	yamlOnly, experimental   string
	required, computed       map[string]string
	desc                     map[string]string // key -> description; nil = the registry's own
}

// What the registry does not record. Keep in step with Validate and the component that reads the key.
var (
	configDocYAMLOnly     = []string{"sso.providers"} // decoded from the YAML, an env variable has no effect
	configDocExperimental = []string{"tls.cert_file", "tls.key_file", "machine_ca.file", "machine_ca.key_file"}
	configDocLangs        = map[string]configDocLang{"en": configDocEN, "vi": configDocVI}
)

func renderConfigDoc(l configDocLang) string {
	cell := strings.NewReplacer("|", `\|`, "<", `\<`, "*", `\*`).Replace
	desc := func(k KeySpec) string {
		if l.desc != nil {
			return cell(l.desc[k.Key])
		}
		return cell(k.Desc)
	}
	var b strings.Builder
	b.WriteString(l.header)

	// Group by the first segment; keys without a dot share the first table.
	groups := map[string][]KeySpec{}
	var names []string
	var dead []KeySpec
	for _, k := range Registry() {
		if k.Status == KeyDead {
			dead = append(dead, k)
			continue
		}
		g, _, nested := strings.Cut(k.Key, ".")
		if !nested {
			g = ""
		}
		if _, ok := groups[g]; !ok {
			names = append(names, g)
		}
		groups[g] = append(groups[g], k)
	}
	slices.Sort(names)
	for _, g := range names {
		title := g
		if g == "" {
			title = l.general
		}
		fmt.Fprintf(&b, "\n### %s\n\n%s\n|---|---|---|---|---|---|\n", title, l.columns)
		for _, k := range groups[g] {
			def := l.computed[k.Key]
			if k.Default != "" {
				def = "`" + strings.ReplaceAll(k.Default, "|", `\|`) + "`"
			}
			env := "`" + k.Env() + "`"
			if slices.Contains(configDocYAMLOnly, k.Key) {
				env = l.yamlOnly
			}
			d := desc(k)
			if slices.Contains(configDocExperimental, k.Key) {
				d += l.experimental
			}
			fmt.Fprintf(&b, "| `%s` | %s | %s | %s | %s | %s |\n", k.Key, env, k.Kind, def, l.required[k.Key], d)
		}
	}

	b.WriteString(l.tls)
	b.WriteString(l.dead)
	for _, k := range dead {
		fmt.Fprintf(&b, "| `%s` | `%s` | %s |\n", k.Key, k.Env(), desc(k))
	}
	var provider []string
	for f := range reflect.TypeFor[SSOProviderConfig]().Fields() {
		provider = append(provider, "`"+f.Tag.Get("yaml")+"`")
	}
	b.WriteString(strings.Replace(l.named, "%PROVIDER%", strings.Join(provider, ", "), 1))
	return b.String()
}

func TestConfigReferenceUpToDate(t *testing.T) {
	known := map[string]KeySpec{}
	for _, k := range Registry() {
		known[k.Key] = k
		if k.Status == KeyActive && isSecretKey(k.Key) != strings.Contains(k.Desc, "(env only)") {
			t.Errorf("%s: the description says \"(env only)\" exactly when the key is a secret", k.Key)
		}
		if vi := configDocVI.desc[k.Key]; vi == "" {
			t.Errorf("%s has no Vietnamese description: add it to configDocVIDesc", k.Key)
		} else if strings.Contains(vi, "(chỉ env)") != strings.Contains(k.Desc, "(env only)") {
			t.Errorf("%s: the Vietnamese description says \"(chỉ env)\" exactly when the English one says \"(env only)\"", k.Key)
		}
	}
	annotated := slices.Concat(configDocExperimental, configDocYAMLOnly)
	for _, l := range configDocLangs {
		annotated = slices.AppendSeq(annotated, maps.Keys(l.required))
		annotated = slices.AppendSeq(annotated, maps.Keys(l.computed))
		annotated = slices.AppendSeq(annotated, maps.Keys(l.desc))
		for k := range l.computed {
			if known[k].Default != "" {
				t.Errorf("%s has a registered default, drop it from computed", k)
			}
		}
	}
	for _, k := range annotated {
		if _, ok := known[k]; !ok {
			t.Errorf("annotated key %s is not in the registry", k)
		}
	}
	for name, got := range map[string][2]map[string]string{
		"required": {configDocEN.required, configDocVI.required}, "computed": {configDocEN.computed, configDocVI.computed},
	} {
		if !maps.EqualFunc(got[0], got[1], func(string, string) bool { return true }) {
			t.Errorf("%s annotates different keys in English and Vietnamese", name)
		}
	}

	for lang, l := range configDocLangs {
		path, want := configDocPath(lang), renderConfigDoc(l)
		if os.Getenv("WEBKIT_CONFIG_DOC_UPDATE") == "1" {
			if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte(want), 0o644); err != nil { // #nosec G306 -- a committed document
				t.Fatal(err)
			}
			continue
		}
		got, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("%v: run make gen-config-docs", err)
		}
		if string(got) != want {
			t.Errorf("docs/%s/reference/config.md is stale: run make gen-config-docs and commit the result", lang)
		}
	}
}
