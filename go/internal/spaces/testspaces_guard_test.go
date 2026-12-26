package spaces

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/printer"
	"go/token"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// testSpaces wires each hook NewWiki wires to the same actions: the store's
// hooks NewWiki hands store.New and the Hooks it hands content.New
// (wiki.go) are start's functions (startup.go), and each one's body is
// the body of testSpaces' closure for it, statement for statement, once
// the wiki's names (wk, wk.Content, wk.newsHooks, wk.Spaces) and testSpaces'
// (cn, newsHooks, sps) are read as one (spacesHookBody). An action added to one
// of NewWiki's hooks, a condition or a goroutine around one, or a hook
// added, fails here until testSpaces has it too; so does a hook set
// anywhere else, in package wiki's code or in testSpaces. It reads the
// source of package wiki (../wiki: wiki.go, startup.go) and spaces' own;
// it alone catches EndFormerAdminsLinks dropped from the wiki's own
// settingsTaken.
func TestTestSpacesWiresNewWikisHooks(t *testing.T) {
	fset := token.NewFileSet()
	names, err := filepath.Glob("../wiki/*.go")
	if err != nil || len(names) == 0 {
		t.Fatal("no Go files of package wiki in ../wiki:", err)
	}
	own, err := filepath.Glob("*.go") // spaces' own: no hook is set here either
	if err != nil || !slices.Contains(own, "spaceshelpers_test.go") {
		t.Fatal("spaceshelpers_test.go isn't here:", err)
	}
	names = append(names, own...)
	files := map[string]*ast.File{} // by path as globbed: a spaces file never hides a wiki file of its name
	for _, n := range names {
		if files[n], err = parser.ParseFile(fset, n, nil, 0); err != nil {
			t.Fatal(err)
		}
	}
	decl := func(file, name string) *ast.FuncDecl {
		if f := files[file]; f != nil {
			for _, d := range f.Decls {
				if fn, ok := d.(*ast.FuncDecl); ok && fn.Name.Name == name && fn.Body != nil {
					return fn
				}
			}
		}
		t.Fatalf("%s isn't a function of %s: this test reads it", name, file)
		return nil
	}
	callOf := func(n ast.Node, pkg, name string) *ast.CallExpr { // the first call of pkg.name in n
		var found *ast.CallExpr
		ast.Inspect(n, func(x ast.Node) bool {
			if c, ok := x.(*ast.CallExpr); ok && found == nil {
				if sel, ok := c.Fun.(*ast.SelectorExpr); ok && sel.Sel.Name == name {
					if id, ok := sel.X.(*ast.Ident); ok && id.Name == pkg {
						found = c
					}
				}
			}
			return found == nil
		})
		if found == nil {
			t.Fatalf("no call of %s.%s where this test looks for it", pkg, name)
		}
		return found
	}
	hooks := func(call *ast.CallExpr) map[string]ast.Expr { // the Hooks{…} literal, a call's last argument, by key
		lit, ok := call.Args[len(call.Args)-1].(*ast.CompositeLit)
		if !ok {
			t.Fatalf("%s: the Hooks aren't a literal: this test reads them", fset.Position(call.Pos()))
		}
		out := map[string]ast.Expr{}
		for _, e := range lit.Elts {
			kv, ok := e.(*ast.KeyValueExpr)
			if ok {
				_, ok = kv.Key.(*ast.Ident)
			}
			if !ok {
				t.Fatalf("%s: a Hooks field not given by name", fset.Position(e.Pos()))
			}
			out[kv.Key.(*ast.Ident).Name] = kv.Value
		}
		return out
	}
	newWiki, mine := decl("../wiki/wiki.go", "NewWiki"), decl("spaceshelpers_test.go", "testSpaces")
	// NewWiki: store.New(wk.committed, wk.settingsTaken), then assemble's content.New(st, tasks.Hooks{…});
	// testSpaces: content.NewIn(dir, pages, settings, committed,
	// settingsTaken, tasks.Hooks{…}).
	storeNew, newIn := callOf(newWiki, "store", "New"), callOf(mine, "content", "NewIn")
	type pair struct {
		what       string
		wiki, mine ast.Expr
	}
	var pairs []pair
	fields := map[string]bool{"Committed": true, "SettingsTaken": true, "Hooks": true}
	for i, a := range storeNew.Args {
		if 3+i >= len(newIn.Args)-1 {
			t.Fatalf("NewWiki's store.New has a hook (%d) testSpaces' content.NewIn doesn't take", i)
		}
		pairs = append(pairs, pair{"store.New's hook " + fmt.Sprint(i), a, newIn.Args[3+i]})
	}
	theirs, ours := hooks(callOf(decl("../wiki/wiki.go", "assemble"), "content", "New")), hooks(newIn)
	for key, v := range theirs {
		pairs, fields[key] = append(pairs, pair{"Hooks." + key, v, ours[key]}), true
	}
	for key := range ours {
		if theirs[key] == nil {
			t.Errorf("testSpaces sets Hooks.%s, which NewWiki doesn't", key)
		}
	}
	// A hook is set where it is made and nowhere else: no assignment to a
	// hook's field in the wiki's code, spaces' or testSpaces.
	for n, f := range files {
		var in ast.Node = f
		if strings.HasSuffix(n, "_test.go") {
			if n != "spaceshelpers_test.go" {
				continue
			}
			in = mine
		}
		ast.Inspect(in, func(x ast.Node) bool {
			if as, ok := x.(*ast.AssignStmt); ok {
				for _, l := range as.Lhs {
					if sel, ok := l.(*ast.SelectorExpr); ok && fields[sel.Sel.Name] {
						t.Errorf("%s sets the hook %s after it is made", fset.Position(l.Pos()), sel.Sel.Name)
					}
				}
			}
			return true
		})
	}
	for _, p := range pairs {
		sel, ok := p.wiki.(*ast.SelectorExpr)
		if ok {
			id, isID := sel.X.(*ast.Ident)
			ok = isID && id.Name == "wk"
		}
		if !ok {
			t.Errorf("NewWiki's %s isn't a method of the wiki (wk.…)", p.what)
			continue
		}
		fn := decl("../wiki/startup.go", sel.Sel.Name)
		lit, ok := p.mine.(*ast.FuncLit)
		if p.mine == nil {
			t.Errorf("NewWiki sets %s (%s), testSpaces doesn't", p.what, sel.Sel.Name)
			continue
		}
		if !ok {
			t.Errorf("testSpaces' %s isn't a closure (func(…) {…}) this test can compare with NewWiki's %s", p.what, sel.Sel.Name)
			continue
		}
		if want, got := spacesHookBody(t, fset, fn.Type, fn.Body), spacesHookBody(t, fset, lit.Type, lit.Body); want != got {
			t.Errorf("%s: NewWiki's %s is\n%s\ntestSpaces' is\n%s", p.what, sel.Sel.Name, want, got)
		}
	}
}

// spacesHookBody: a hook's parameter names and its statements, printed one
// a line with their spaces collapsed, the wiki's names (wk., wk.Content.,
// wk.newsHooks., wk.Spaces.) and testSpaces' (cn., newsHooks., sps.) all read as x., so
// that NewWiki's hook and testSpaces' closure for it read the same where
// they do the same. Any other name or statement stays as it is, and
// differs; a hook with no statements is no hook.
func spacesHookBody(t *testing.T, fset *token.FileSet, typ *ast.FuncType, body *ast.BlockStmt) string {
	t.Helper()
	var params []string
	for _, f := range typ.Params.List {
		for _, n := range f.Names {
			params = append(params, n.Name)
		}
	}
	if body == nil || len(body.List) == 0 {
		t.Fatalf("%s: a hook that does nothing", fset.Position(typ.Pos()))
	}
	out := []string{"func(" + strings.Join(params, ", ") + ")"}
	for _, st := range body.List {
		var b strings.Builder
		if err := printer.Fprint(&b, fset, st); err != nil {
			t.Fatal(err)
		}
		out = append(out, strings.Join(strings.Fields(b.String()), " "))
	}
	return regexp.MustCompile(`\b(wk\.(Content|newsHooks|Spaces)|wk|cn|newsHooks|sps)\.`).ReplaceAllString(strings.Join(out, "\n"), "x.")
}
