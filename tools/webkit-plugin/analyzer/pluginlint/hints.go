package pluginlint

import (
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
	"regexp"
	"slices"
	"sort"
	"strings"

	"golang.org/x/tools/go/analysis"
	"golang.org/x/tools/go/types/typeutil"
)

// Hints (PR-13, plan v2 §6.1): performance findings that are always warnings, whatever the isolation, and the only
// findings a `//webkit:allow <rule> <reason>` comment (same line or the line above) can silence. A silenced hint is
// still reported, with category "suppressed" and the reason, so `webkit-plugin check` prints it. An allow comment that
// names any other rule (every data-protection finding of this analyzer), an unknown rule or no reason is itself a
// finding with the severity of the plugin (an error for an isolated plugin): there is no per-line or global way to
// switch a security rule off.

// SeveritySuppressed is the category of a hint silenced by a webkit:allow comment.
const SeveritySuppressed = "suppressed"

// HintRules are the rule ids of the hints.
var HintRules = map[string]string{
	"perf/n-plus-one":                 "a Directory lookup or a direct pgx query inside a loop",
	"policy/unused-suppression":       "a webkit:allow comment that silences nothing",
	"workspace/prefer-deps-workspace": "os.MkdirTemp / os.CreateTemp called directly (Deps.Workspace has the quota, TTL and cleanup)",
}

// loopLookups are the single-row lookups that become N+1 inside a loop, with the batch call to use instead.
var loopLookups = map[string]string{
	"(" + webkitRoot + "go/module.DirectoryUsers).Get":             "collect the ids and call module.LoadUsers (Directory.Users.GetMany) once",
	"(" + webkitRoot + "go/module.DirectoryGroups).Get":            "collect the ids and call module.LoadGroups (Directory.Groups.GetMany) once",
	"(" + webkitRoot + "go/module.DirectoryMemberships).HasMember": "read the members once with Directory.Memberships.MembersPage (or UserGroupsPage) and test membership in memory",
	"(" + webkitRoot + "go/module.UserReader).Get":                 "collect the ids and call Deps.Users.GetMany once",
}

var allowRE = regexp.MustCompile(`^//\s*webkit:allow(?:\s+(\S+))?(?:\s+(.*?))?\s*$`)

type allowComment struct {
	pos    token.Pos
	line   int
	rules  []string
	reason string
	used   bool
}

func hintList() string {
	ids := make([]string, 0, len(HintRules))
	for id := range HintRules {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return strings.Join(ids, ", ")
}

// fileAllows returns the webkit:allow comments of f; malformed ones and ones naming a non-hint rule are reported.
func fileAllows(pass *analysis.Pass, f *ast.File) []*allowComment {
	var out []*allowComment
	for _, cg := range f.Comments {
		for _, c := range cg.List {
			m := allowRE.FindStringSubmatch(c.Text)
			if m == nil {
				continue
			}
			reason, _, _ := strings.Cut(m[2], "//") // a trailing comment is not part of the reason
			a := &allowComment{pos: c.Pos(), line: pass.Fset.Position(c.Pos()).Line, reason: strings.TrimSpace(reason)}
			for _, r := range strings.Split(m[1], ",") {
				if r = strings.TrimSpace(r); r != "" {
					a.rules = append(a.rules, r)
				}
			}
			bad := len(a.rules) == 0 || a.reason == ""
			if bad {
				report(pass, c.Pos(), "webkit:allow needs a rule id and a reason (//webkit:allow <rule> <why this is fine>)")
			}
			for _, r := range a.rules {
				if _, ok := HintRules[r]; !ok {
					bad = true
					report(pass, c.Pos(), "webkit:allow %s cannot be used: only the warning hints (%s) can be suppressed; data-protection rules have no per-line exception", r, hintList())
				}
			}
			if !bad {
				out = append(out, a)
			}
		}
	}
	return out
}

// hint reports a warning-level finding of rule, or a suppressed one when an allow comment covers its line.
func hint(pass *analysis.Pass, allows []*allowComment, pos token.Pos, rule, format string, args ...any) {
	msg := fmt.Sprintf(format, args...) + " [" + rule + "]"
	line := pass.Fset.Position(pos).Line
	for _, a := range allows {
		if slices.Contains(a.rules, rule) && (a.line == line || a.line == line-1) {
			a.used = true
			pass.Report(analysis.Diagnostic{Pos: pos, Category: SeveritySuppressed, Message: "[suppressed] " + msg + ": " + a.reason})
			return
		}
	}
	pass.Report(analysis.Diagnostic{Pos: pos, Category: SeverityWarning, Message: "[warning] " + msg})
}

// directQueryHelpers marks functions in this package containing a direct
// query. Skip nested function literals, which might never execute.
func directQueryHelpers(pass *analysis.Pass) map[*types.Func]bool {
	helpers := map[*types.Func]bool{}
	for _, file := range pass.Files {
		if isTestFile(pass, file) {
			continue
		}
		for _, decl := range file.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Body == nil {
				continue
			}
			obj, ok := pass.TypesInfo.Defs[fn.Name].(*types.Func)
			if !ok {
				continue
			}
			ast.Inspect(fn.Body, func(n ast.Node) bool {
				if helpers[obj] {
					return false
				}
				switch n := n.(type) {
				case *ast.FuncLit:
					return false
				case *ast.CallExpr:
					target, ok := typeutil.Callee(pass.TypesInfo, n).(*types.Func)
					if ok {
						_, lookup := loopLookups[target.FullName()]
						if lookup || isPGXQuery(target) {
							helpers[obj] = true
						}
					}
				}
				return true
			})
		}
	}
	return helpers
}

// checkHints runs the hints over one (non-test) file.
func checkHints(pass *analysis.Pass, f *ast.File, helpers map[*types.Func]bool) {
	allows := fileAllows(pass, f)
	var stack []ast.Node
	ast.Inspect(f, func(n ast.Node) bool {
		if n == nil {
			stack = stack[:len(stack)-1]
			return true
		}
		stack = append(stack, n)
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		fn, _ := typeutil.Callee(pass.TypesInfo, call).(*types.Func)
		if fn == nil {
			return true
		}
		if name := fn.FullName(); name == "os.MkdirTemp" || name == "os.CreateTemp" {
			// A5 (plan v2 PR-16C): still allowed, not an error. New plugins should use Deps.Workspace; a plugin that
			// needs the OS temp dir (for example a library that insists on a path) says why with webkit:allow.
			hint(pass, allows, call.Pos(), "workspace/prefer-deps-workspace",
				"%s writes to the shared OS temp dir, which has no quota, TTL or cleanup after a crash; use Deps.Workspace (module.Workspace)", name)
			return true
		}
		fix, ok := loopLookups[fn.FullName()]
		if !ok && isPGXQuery(fn) {
			if inLoopBody(stack, call) {
				hint(pass, allows, call.Pos(), "perf/n-plus-one", "%s inside a loop may issue one database query per iteration (N+1); batch or move the query outside the loop", fn.FullName())
			}
			return true
		}
		if !inLoopBody(stack, call) {
			return true
		}
		if ok {
			hint(pass, allows, call.Pos(), "perf/n-plus-one", "%s.%s inside a loop: one query per iteration (N+1); %s",
				recvName(fn), fn.Name(), fix)
		} else if helpers[fn.Origin()] {
			hint(pass, allows, call.Pos(), "perf/n-plus-one", "%s inside a loop calls a helper containing a database lookup; batch or hoist the lookup", fn.Name())
		}
		return true
	})
	for _, a := range allows {
		if !a.used && !slices.Contains(a.rules, "policy/unused-suppression") {
			pass.Report(analysis.Diagnostic{Pos: a.pos, Category: SeverityWarning,
				Message: fmt.Sprintf("[warning] webkit:allow %s suppresses nothing on this line or the next: remove it [policy/unused-suppression]", strings.Join(a.rules, ","))})
		}
	}
}

// isPGXQuery recognizes only the pgx query entry points, avoiding SQL text heuristics.
func isPGXQuery(fn *types.Func) bool {
	pkg := fn.Pkg()
	if pkg == nil || (pkg.Path() != "github.com/jackc/pgx/v5" && pkg.Path() != "github.com/jackc/pgx/v5/pgxpool") {
		return false
	}
	return fn.Name() == "Query" || fn.Name() == "QueryRow"
}

// inLoopBody reports whether call (the top of stack) runs once per iteration of an enclosing for/range loop of the
// same function declaration (function literals inside the loop count: they usually run per iteration).
func inLoopBody(stack []ast.Node, call *ast.CallExpr) bool {
	for i := len(stack) - 2; i >= 0; i-- {
		switch l := stack[i].(type) {
		case *ast.FuncDecl:
			return false
		case *ast.ForStmt:
			if l.Body != nil && l.Body.Pos() <= call.Pos() && call.End() <= l.Body.End() {
				return true
			}
		case *ast.RangeStmt:
			if l.Body != nil && l.Body.Pos() <= call.Pos() && call.End() <= l.Body.End() {
				return true
			}
		}
	}
	return false
}

// recvName is "module.DirectoryUsers" for a method of that interface.
func recvName(fn *types.Func) string {
	sig, _ := fn.Type().(*types.Signature)
	if sig == nil || sig.Recv() == nil {
		return fn.Pkg().Name()
	}
	t := sig.Recv().Type()
	if p, ok := t.(*types.Pointer); ok {
		t = p.Elem()
	}
	if n, ok := types.Unalias(t).(*types.Named); ok && n.Obj().Pkg() != nil {
		return n.Obj().Pkg().Name() + "." + n.Obj().Name()
	}
	return t.String()
}
