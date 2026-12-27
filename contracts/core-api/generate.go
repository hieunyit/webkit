package corecatalog

import (
	"bytes"
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

// Generated files (paths relative to the repository root). `go test ./contracts/core-api` fails when one of them
// differs from what the catalog generates; `make core-api-gen` rewrites them.
const (
	CompatibilityFile = "contracts/core-api/compatibility.yaml"
	PluginSchemaFile  = "tools/webkit-plugin/plugin.schema.json"
	DocsFileEN        = "docs/en/guides/plugin-isolation.md"
	DocsFileVI        = "docs/vi/guides/plugin-isolation.md"
)

// Markers of the generated table in DocsFileEN and DocsFileVI.
const (
	DocsBegin = "<!-- core-api-catalog:begin (generated from contracts/core-api/catalog.yaml by `make core-api-gen`; do not edit) -->"
	DocsEnd   = "<!-- core-api-catalog:end -->"
)

// Snapshot is compatibility.yaml: the shape of every object a released build exposed, so a change that would break a
// plugin (a removal without deprecation, a changed or widened view, a changed signature) shows up as a failure of
// Compatible instead of a silent edit of catalog.yaml.
type Snapshot struct {
	Schema  string           `yaml:"schema"`
	Objects []SnapshotObject `yaml:"objects"`
}

// SnapshotObject is one object of a Snapshot. Shape is "<column> <type>" per column of a view, or "<arg> <type>" per
// argument of a function followed by "returns <type>" ("returns TABLE(<column> <type>, ...)" for RETURNS TABLE).
type SnapshotObject struct {
	ID      string   `yaml:"id"`
	Kind    string   `yaml:"kind"`
	Version int      `yaml:"version"`
	Status  string   `yaml:"status"`
	Grant   string   `yaml:"grant"`
	Risk    string   `yaml:"risk"`
	Shape   []string `yaml:"shape"`
}

// Snapshot is the compatibility snapshot of c.
func (c *Catalog) Snapshot() Snapshot {
	s := Snapshot{Schema: c.Schema}
	for _, o := range c.Objects {
		so := SnapshotObject{ID: o.ID, Kind: o.Kind, Version: o.Version, Status: o.Lifecycle.Status, Grant: o.Grant, Risk: o.Risk}
		if o.Kind == KindView {
			for _, col := range o.Columns {
				so.Shape = append(so.Shape, col.Name+" "+col.Type)
			}
		} else {
			for _, a := range o.Signature.Arguments {
				so.Shape = append(so.Shape, a.Name+" "+a.Type)
			}
			so.Shape = append(so.Shape, "returns "+o.ReturnsSQL())
		}
		s.Objects = append(s.Objects, so)
	}
	return s
}

// ParseSnapshot decodes compatibility.yaml.
func ParseSnapshot(raw []byte) (Snapshot, error) {
	var s Snapshot
	dec := yaml.NewDecoder(bytes.NewReader(raw))
	dec.KnownFields(true)
	if err := dec.Decode(&s); err != nil {
		return Snapshot{}, fmt.Errorf("compatibility.yaml: %w", err)
	}
	return s, nil
}

// Render is the content of compatibility.yaml for s (deterministic: catalog order, fixed layout).
func (s Snapshot) Render() []byte {
	var b strings.Builder
	b.WriteString("# Code generated from contracts/core-api/catalog.yaml by `make core-api-gen`; DO NOT EDIT.\n")
	b.WriteString("# Compatibility snapshot of the core_api contract (plan v2 §10). `make core-api-gen` refuses to record a\n")
	b.WriteString("# breaking change (removal without deprecation, changed or widened view, changed signature, new version of an\n")
	b.WriteString("# existing id) unless WEBKIT_CORE_API_ALLOW_BREAKING=1; `make core-api-compat BASE=<ref>` checks the catalog\n")
	b.WriteString("# against the snapshot of another revision.\n")
	b.WriteString("schema: " + s.Schema + "\nobjects:\n")
	for _, o := range s.Objects {
		fmt.Fprintf(&b, "  - id: %s\n    kind: %s\n    version: %d\n    status: %s\n    grant: %s\n    risk: %s\n    shape:\n",
			o.ID, o.Kind, o.Version, o.Status, o.Grant, o.Risk)
		for _, sh := range o.Shape {
			b.WriteString("      - " + strconv.Quote(sh) + "\n")
		}
	}
	return []byte(b.String())
}

// Compatible lists the breaking changes from snapshot old to snapshot cur (nil when compatible). Additions are
// compatible; risk changes and a tightened grant (all_plugins -> capability, PR-04) are recorded in the snapshot
// (reviewed in the diff) but not breaking. Widening a grant back to every plugin role (-> all_plugins) is refused.
func Compatible(old, cur Snapshot) []string {
	var out []string
	byID := map[string]SnapshotObject{}
	for _, o := range cur.Objects {
		byID[o.ID] = o
	}
	for _, o := range old.Objects {
		n, ok := byID[o.ID]
		switch {
		case !ok && o.Status != StatusDeprecated:
			out = append(out, fmt.Sprintf("%s.%s removed without being deprecated first", old.Schema, o.ID))
		case !ok:
		case n.Kind != o.Kind:
			out = append(out, fmt.Sprintf("%s.%s changes kind %s -> %s", old.Schema, o.ID, o.Kind, n.Kind))
		case n.Version != o.Version:
			out = append(out, fmt.Sprintf("%s.%s changes version %d -> %d: a new version is a new object (%s_v%d)",
				old.Schema, o.ID, o.Version, n.Version, o.ID, n.Version))
		case strings.Join(n.Shape, "\n") != strings.Join(o.Shape, "\n"):
			out = append(out, fmt.Sprintf("%s.%s changes shape %v -> %v: never change or widen an existing object, add %s_v%d",
				old.Schema, o.ID, o.Shape, n.Shape, o.ID, o.Version+1))
		case n.Grant == GrantAllPlugins && o.Grant != GrantAllPlugins:
			out = append(out, fmt.Sprintf("%s.%s widens its grant %s -> %s: nothing in core_api is granted to every plugin role",
				old.Schema, o.ID, o.Grant, n.Grant))
		case o.Status == StatusStable && n.Status == StatusExperimental:
			out = append(out, fmt.Sprintf("%s.%s goes back from stable to experimental", old.Schema, o.ID))
		}
	}
	return out
}

var schemaBlockRe = regexp.MustCompile(`(?s)\n    "coreApiView": \{\n.*?\n    \}`)

// PluginSchema returns schema (the content of tools/webkit-plugin/plugin.schema.json) with $defs.coreApiView, the
// type of a capabilities.core_read entry, regenerated from c.
func (c *Catalog) PluginSchema(schema []byte) ([]byte, error) {
	var names []string
	for _, o := range c.Views() {
		names = append(names, o.ID)
	}
	def := struct {
		Description string   `json:"description"`
		Type        string   `json:"type"`
		Enum        []string `json:"enum"`
	}{"A core_api view (capabilities.core_read). Generated from contracts/core-api/catalog.yaml by `make core-api-gen`; do not edit.", "string", names}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("    ", "  ")
	if err := enc.Encode(def); err != nil {
		return nil, err
	}
	block := "\n    \"coreApiView\": " + strings.TrimRight(buf.String(), "\n")
	loc := schemaBlockRe.FindIndex(schema)
	if loc == nil {
		return nil, fmt.Errorf("%s: no $defs.coreApiView block to regenerate", PluginSchemaFile)
	}
	out := append(append(append([]byte{}, schema[:loc[0]]...), block...), schema[loc[1]:]...)
	if !json.Valid(out) {
		return nil, fmt.Errorf("%s: regenerated file is not valid JSON", PluginSchemaFile)
	}
	return out, nil
}

// docsText holds the words of the generated table in one language. The object names, types and signatures are the same
// in every language.
type docsText struct {
	counts                     string // format: number of views, number of functions
	viewsIntro, viewsHead      string
	funcsIntro, funcsHead      string
	viewRows, viewNoRows       string
	funcAllowed, funcRefused   string
	funcObligation, readsCheck string // readsCheck: format with the view name
	personalData               map[string]string
	noPersonalData             string
}

var docsTexts = map[string]docsText{
	DocsFileEN: {
		counts: "%d views and %d functions (source: `contracts/core-api/catalog.yaml`; risk levels L1 (lowest) to L3).",
		viewsIntro: "**Views** (all `security_barrier`, revoked from PUBLIC, `SELECT` granted only when listed in `core_read`, rows\n" +
			"gated by `core.plugin_may_read('<view>')`):",
		viewsHead: "| View | Columns | Risk | Personal data | Disabled, tripped or pending plugin | Status |",
		funcsIntro: "**Functions** (`SECURITY DEFINER`, `search_path = pg_catalog, pg_temp`, revoked from PUBLIC; `EXECUTE` granted\n" +
			"only when the approved manifest gives the capability in *Checks* a non-empty value, and the function checks it again):",
		funcsHead:      "| Function | Returns | Checks | Risk | Disabled, tripped or pending plugin | Status |",
		viewRows:       "rows (data obligations)",
		viewNoRows:     "no rows (needs enabled + active)",
		funcAllowed:    "allowed (within the approval)",
		funcRefused:    "refused (needs enabled + active)",
		funcObligation: "allowed (data obligation of the view)",
		readsCheck:     "`capabilities.core_read` has `%s` (`core.plugin_may_read`)",
		noPersonalData: "none",
	},
	DocsFileVI: {
		counts: "%d view và %d hàm (nguồn: `contracts/core-api/catalog.yaml`; mức rủi ro từ L1 (thấp nhất) tới L3).",
		viewsIntro: "**View** (tất cả là `security_barrier`, đã thu hồi khỏi PUBLIC, `SELECT` chỉ được cấp khi có trong `core_read`, dòng\n" +
			"được chặn bởi `core.plugin_may_read('<view>')`):",
		viewsHead: "| View | Cột | Rủi ro | Dữ liệu cá nhân | Khi plugin bị tắt, bị ngắt hoặc chờ duyệt | Trạng thái |",
		funcsIntro: "**Hàm** (`SECURITY DEFINER`, `search_path = pg_catalog, pg_temp`, đã thu hồi khỏi PUBLIC; `EXECUTE` chỉ được cấp\n" +
			"khi manifest đã duyệt cho capability ở cột *Kiểm tra* một giá trị không rỗng, và hàm tự kiểm lại lần nữa):",
		funcsHead:      "| Hàm | Trả về | Kiểm tra | Rủi ro | Khi plugin bị tắt, bị ngắt hoặc chờ duyệt | Trạng thái |",
		viewRows:       "có dòng (nghĩa vụ dữ liệu)",
		viewNoRows:     "không có dòng (cần đang bật + active)",
		funcAllowed:    "được phép (trong phạm vi đã duyệt)",
		funcRefused:    "bị từ chối (cần đang bật + active)",
		funcObligation: "được phép (nghĩa vụ dữ liệu của view)",
		readsCheck:     "`capabilities.core_read` có `%s` (`core.plugin_may_read`)",
		personalData:   map[string]string{"name": "tên", "email": "e-mail", "membership": "tư cách thành viên"},
		noPersonalData: "không",
	},
}

// Docs returns doc, the content of file (DocsFileEN or DocsFileVI), with the table between DocsBegin and DocsEnd
// regenerated from c in the language of that file.
func (c *Catalog) Docs(file string, doc []byte) ([]byte, error) {
	txt, ok := docsTexts[file]
	if !ok {
		return nil, fmt.Errorf("%s: no generated core_api table for this file", file)
	}
	s := string(doc)
	i, j := strings.Index(s, DocsBegin), strings.Index(s, DocsEnd)
	if i < 0 || j < i {
		return nil, fmt.Errorf("%s: markers of the generated core_api table not found", file)
	}
	return []byte(s[:i+len(DocsBegin)] + "\n" + c.docsTable(txt) + s[j:]), nil
}

func (c *Catalog) docsTable(txt docsText) string {
	const rule = "|---|---|---|---|---|---|\n"
	var b strings.Builder
	views, funcs := c.Views(), c.Functions()
	b.WriteString("\n" + fmt.Sprintf(txt.counts, len(views), len(funcs)) + "\n\n")
	b.WriteString(txt.viewsIntro + "\n\n" + txt.viewsHead + "\n" + rule)
	for _, o := range views {
		var cols []string
		for _, col := range o.Columns {
			cols = append(cols, col.Name+" "+col.Type)
		}
		state := txt.viewRows
		if o.RequiresActive {
			state = txt.viewNoRows
		}
		fmt.Fprintf(&b, "| `%s` | %s | %s | %s | %s | %s |\n", o.ID, strings.Join(cols, ", "), o.Risk, txt.personal(o), state, o.Lifecycle.Status)
	}
	b.WriteString("\n" + txt.funcsIntro + "\n\n" + txt.funcsHead + "\n" + rule)
	for _, o := range funcs {
		state := txt.funcAllowed
		if o.RequiresActive {
			state = txt.funcRefused
		}
		checks := "`capabilities." + o.Capability + "`"
		if view, ok := o.ReadView(); ok {
			checks = fmt.Sprintf(txt.readsCheck, view)
			if !o.RequiresActive {
				state = txt.funcObligation
			}
		}
		fmt.Fprintf(&b, "| `%s` | %s | %s | %s | %s | %s |\n", o.SQLSignature(), o.ReturnsSQL(), checks, o.Risk, state, o.Lifecycle.Status)
	}
	b.WriteString("\n")
	return b.String()
}

func (txt docsText) personal(o Object) string {
	if len(o.PersonalData) == 0 {
		return txt.noPersonalData
	}
	words := make([]string, len(o.PersonalData))
	for i, p := range o.PersonalData {
		words[i] = p
		if w, ok := txt.personalData[p]; ok {
			words[i] = w
		}
	}
	return strings.Join(words, ", ")
}
