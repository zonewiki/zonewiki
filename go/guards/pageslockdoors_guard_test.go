package guards

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"path"
	"slices"
	"strings"
	"testing"
)

// pagesLockFuncName: fn's name, with its receiver's type for a method:
// "(*Wiki).MakeReady", "(startRunner).MakeReady", "MakeReady" for a func.
func pagesLockFuncName(fn *ast.FuncDecl) string {
	if fn.Recv == nil || len(fn.Recv.List) == 0 {
		return fn.Name.Name
	}
	star := ""
	if _, ok := fn.Recv.List[0].Type.(*ast.StarExpr); ok {
		star = "*"
	}
	return "(" + star + receiver(fn.Recv.List[0].Type) + ")." + fn.Name.Name
}

// pagesLockAllowed: p is one of the paths listed, or under one of the
// folders (ending in /).
func pagesLockAllowed(p string, listed []string) bool {
	for _, l := range listed {
		if p == l || strings.HasSuffix(l, "/") && strings.HasPrefix(p, l) {
			return true
		}
	}
	return false
}

// pagesHeldFree: where a PagesHeld may be made or kept beside package
// shared's own folder (internal/shared/, which makes it; its tests hand
// the zero value to CheckHeld): sharedtest, the tests' way to hold the
// lock (HoldPages returns one, after Fatalf the zero value). Those
// folders only: another package under shared, or under sharedtest, is
// held as any other.
var pagesHeldFree = []string{"internal/shared/sharedtest/"}

// TestNoPagesHeldIsMadeOutsideShared: outside package shared's folder
// and pagesHeldFree, in every Go file under go/ (tests too, whatever
// their build tags; testdata skipped), shared.PagesHeld (under any import name) is named only as a
// parameter's type, in a func's signature or a func type: so a value
// comes only from the WithPagesLocked that handed it down, or from a
// test's sharedtest.HoldPages, never a zero value. A dot import of shared
// fails too, since it names the type unseen. What it doesn't see: a
// generic function's zero value of a type parameter made PagesHeld
// elsewhere by inference, and reflection. CheckHeld refuses at run time
// what gets past it.
func TestNoPagesHeldIsMadeOutsideShared(t *testing.T) {
	fset := token.NewFileSet()
	for p, f := range readGoFiles(t, fset, func(string) bool { return true }) {
		for _, where := range pagesHeldZeroes(fset, p, f) {
			t.Errorf("%s: names shared.PagesHeld other than as a parameter's type, which can make one of no lock: "+
				"take the PagesHeld your door's WithPagesLocked handed you, or a test's sharedtest.HoldPages", where)
		}
	}
}

// pagesHeldZeroes: in file f at path p, where (p:line) shared.PagesHeld
// is named other than as a parameter's type, and where shared is
// imported with a dot; none in pagesHeldFree.
func pagesHeldZeroes(fset *token.FileSet, p string, f *ast.File) []string {
	if path.Dir(p) == "internal/shared" || pagesHeldInFolders(p, pagesHeldFree) {
		return nil
	}
	var found []string
	at := func(n ast.Node) string { return fmt.Sprintf("%s:%d", p, fset.Position(n.Pos()).Line) }
	names := map[string]bool{}
	for _, im := range f.Imports {
		if im.Path.Value != `"zonewiki/internal/shared"` {
			continue
		}
		switch {
		case im.Name == nil:
			names["shared"] = true
		case im.Name.Name == ".":
			found = append(found, at(im)+" (a dot import of shared)")
		case im.Name.Name != "_":
			names[im.Name.Name] = true
		}
	}
	params := map[ast.Expr]bool{} // the parameters' types
	ast.Inspect(f, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.FuncType:
			for _, field := range n.Params.List {
				params[field.Type] = true
			}
		case *ast.SelectorExpr:
			if x, ok := n.X.(*ast.Ident); ok && names[x.Name] && n.Sel.Name == "PagesHeld" && !params[n] {
				found = append(found, at(n))
			}
		}
		return true
	})
	return found
}

// pagesHeldZeroes reports every spelling that makes or keeps a PagesHeld
// of no lock: a literal, var, new, a struct field, a type alias, a named
// result, a type argument, a chan, the import under another name and a dot
// import; it passes a callback's parameter, a parameter handed on and
// sharedtest.
func TestThePagesHeldGuardCatchesAZeroValue(t *testing.T) {
	for _, c := range []struct {
		name, path, src string
		want            int
	}{
		{"literal", "internal/web/zz.go", `package web
import "zonewiki/internal/shared"
func f(sv *Server) { sv.write(shared.PagesHeld{}) }`, 1},
		{"var", "internal/web/zz_test.go", `package web
import "zonewiki/internal/shared"
func f(sv *Server) { var ph shared.PagesHeld; sv.write(ph) }`, 1},
		{"new", "internal/content/zz.go", `package content
import "zonewiki/internal/shared"
func f(cn *Content) { cn.write(*new(shared.PagesHeld)) }`, 1},
		{"struct field", "internal/spaces/zz.go", `package spaces
import "zonewiki/internal/shared"
type held struct{ ph shared.PagesHeld }`, 1},
		{"another name", "internal/spaces/zz.go", `package spaces
import sharedpkg "zonewiki/internal/shared"
func f(sps *Spaces) { sps.write(sharedpkg.PagesHeld{}) }`, 1},
		{"alias", "internal/web/zz.go", `package web
import "zonewiki/internal/shared"
type held = shared.PagesHeld`, 1},
		{"dot import", "internal/web/zz.go", `package web
import . "zonewiki/internal/shared"
func f(sv *Server) { sv.write(PagesHeld{}) }`, 1},
		{"named result", "internal/web/zz.go", `package web
import "zonewiki/internal/shared"
func f() (ph shared.PagesHeld) { return }`, 1},
		{"type argument", "internal/web/zz.go", `package web
import "zonewiki/internal/shared"
func zero[T any]() (z T) { return }
func f(sv *Server) { sv.write(zero[shared.PagesHeld]()) }`, 1},
		{"chan", "internal/web/zz.go", `package web
import "zonewiki/internal/shared"
func f(sv *Server, c chan shared.PagesHeld) { close(c); sv.write(<-c) }`, 1},
		{"callback and handed on", "internal/web/zz.go", `package web
import "zonewiki/internal/shared"
func f(sv *Server) { sv.wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) { g(sv, ph) }) }
func g(sv *Server, ph shared.PagesHeld) { sv.write(ph) }
type writer func(shared.PagesHeld, string) error`, 0},
		{"sharedtest", "internal/shared/sharedtest/zz.go", `package sharedtest
import "zonewiki/internal/shared"
func zero() shared.PagesHeld { return shared.PagesHeld{} }`, 0},
		{"shared's own tests", "internal/shared/zz_test.go", `package shared_test
import "zonewiki/internal/shared"
func zero() shared.PagesHeld { return shared.PagesHeld{} }`, 0},
		{"a sibling under shared", "internal/shared/heldx/zz.go", `package heldx
import "zonewiki/internal/shared"
var Z shared.PagesHeld`, 1},
		{"under sharedtest", "internal/shared/sharedtest/sub/zz.go", `package sub
import "zonewiki/internal/shared"
var Z shared.PagesHeld`, 1},
	} {
		fset := token.NewFileSet()
		f, err := parser.ParseFile(fset, c.path, c.src, parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		if got := pagesHeldZeroes(fset, c.path, f); len(got) != c.want {
			t.Errorf("%s: reported %v; want %d", c.name, got, c.want)
		}
	}
}

// pagesHeldInFolders: p's folder is one of folders (each ending in /),
// not a folder under one.
func pagesHeldInFolders(p string, folders []string) bool {
	return slices.Contains(folders, path.Dir(p)+"/")
}
