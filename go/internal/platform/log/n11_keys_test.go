package log

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"
)

// logCallArgs maps the slog methods to the index of their first key/value argument (after ctx, level, msg).
var logCallArgs = map[string]int{
	"Debug": 1, "Info": 1, "Warn": 1, "Error": 1,
	"DebugContext": 2, "InfoContext": 2, "WarnContext": 2, "ErrorContext": 2,
	"Log": 3, "LogAttrs": 3, "With": 0,
}

// attrCtors are the slog functions building one attribute from a key.
var attrCtors = map[string]bool{"String": true, "Int": true, "Int64": true, "Uint64": true, "Float64": true, "Bool": true,
	"Time": true, "Duration": true, "Any": true, "Group": true}

func strLit(e ast.Expr) (string, bool) {
	if b, ok := e.(*ast.BasicLit); ok && b.Kind == token.STRING {
		s, err := strconv.Unquote(b.Value)
		return s, err == nil
	}
	return "", false
}

// sourceLogKeys collects the literal attribute keys of the log calls of the non-test Go files under roots: calls of
// Debug/Info/Warn/Error(/Context)/Log/LogAttrs/With on a receiver whose expression mentions "log" (a.log, deps.Log,
// slog, logger, wklog.FromContext(ctx)), and the keys of slog.String/Int/.../Group. file:line of each key is kept
// for the error message.
func sourceLogKeys(t *testing.T, roots ...string) map[string]string {
	t.Helper()
	keys := map[string]string{}
	fset := token.NewFileSet()
	for _, root := range roots {
		err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() {
				if n := d.Name(); path != root && (n == "node_modules" || n == "testdata" || strings.HasPrefix(n, ".")) {
					return filepath.SkipDir
				}
				return nil
			}
			if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") || strings.Contains(path, ".gen.") {
				return nil
			}
			f, err := parser.ParseFile(fset, path, nil, parser.SkipObjectResolution)
			if err != nil {
				return err
			}
			add := func(e ast.Expr) {
				if k, ok := strLit(e); ok {
					if _, seen := keys[k]; !seen {
						keys[k] = fset.Position(e.Pos()).String()
					}
				}
			}
			pairs := func(args []ast.Expr) {
				for i := 0; i < len(args); i++ {
					if _, ok := strLit(args[i]); ok { // "key", value
						add(args[i])
						i++
					}
				}
			}
			ast.Inspect(f, func(n ast.Node) bool {
				// attrs := []any{"request_id", id, ...} built for a later logger.Info("...", attrs...)
				if cl, ok := n.(*ast.CompositeLit); ok {
					if at, ok := cl.Type.(*ast.ArrayType); ok && exprString(at.Elt) == "any" && len(cl.Elts) > 1 {
						if _, ok := strLit(cl.Elts[0]); ok {
							pairs(cl.Elts)
						}
					}
					return true
				}
				call, ok := n.(*ast.CallExpr)
				if !ok {
					return true
				}
				if id, ok := call.Fun.(*ast.Ident); ok && id.Name == "append" && len(call.Args) > 1 &&
					strings.Contains(strings.ToLower(exprString(call.Args[0])), "attr") {
					pairs(call.Args[1:])
					return true
				}
				sel, ok := call.Fun.(*ast.SelectorExpr)
				if !ok {
					return true
				}
				recv := strings.ToLower(exprString(sel.X))
				if recv == "slog" && attrCtors[sel.Sel.Name] && len(call.Args) > 0 {
					add(call.Args[0])
					return true
				}
				first, isLog := logCallArgs[sel.Sel.Name]
				if !isLog || !strings.Contains(recv, "log") || strings.Contains(recv, "catalog") {
					return true
				}
				if first < len(call.Args) {
					pairs(call.Args[first:])
				}
				return true
			})
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	return keys
}

func exprString(e ast.Expr) string {
	switch x := e.(type) {
	case *ast.Ident:
		return x.Name
	case *ast.SelectorExpr:
		return exprString(x.X) + "." + x.Sel.Name
	case *ast.CallExpr:
		return exprString(x.Fun) + "()"
	case *ast.IndexExpr:
		return exprString(x.X) + "[]"
	case *ast.StarExpr:
		return exprString(x.X)
	case *ast.ParenExpr:
		return exprString(x.X)
	}
	return ""
}

// TestN_11_SourceLogKeysAllowlisted: every literal attribute key the framework, the example module and the CLI
// log is in the built-in allowlist, so turning the allowlist on in production loses none of them. A new log key
// fails here until it is added to defaultAllowedKeys (or logged under an existing key).
func TestN_11_SourceLogKeysAllowlisted(t *testing.T) {
	keys := sourceLogKeys(t, "../../..", "../../../../examples", "../../../../cmd")
	if len(keys) < 20 || keys["request_id"] == "" || keys["err"] == "" {
		t.Fatalf("the key scan found too little (%d keys): %v", len(keys), keys)
	}
	allowed := map[string]bool{}
	for _, k := range DefaultAllowedKeys() {
		allowed[k] = true
	}
	var missing []string
	for k, at := range keys {
		if !allowed[k] {
			missing = append(missing, k+" ("+at+")")
		}
	}
	sort.Strings(missing)
	if len(missing) > 0 {
		t.Fatalf("log keys outside the SEC-11 allowlist (add them to defaultAllowedKeys):\n%s", strings.Join(missing, "\n"))
	}
}
