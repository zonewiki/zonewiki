package main

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// pagesLockDoors: where the page writes' lock may be taken
// (Shared.WithPagesLocked): the doors, which hand its value (PagesHeld)
// down to what writes pages: package web, and package main (this
// folder's own files). A layer below takes no lock of its own: it is
// handed the value, a parameter of each of its writes.
var pagesLockDoors = []string{"internal/web/"}

// pagesLockStart: the functions of a file below the doors that may take
// it, by file, each named with its receiver's type (pagesLockFuncName):
// the wiki's start, which writes the home page before any door is open
// ((*Wiki).MakeReady). Only that method, and only by calling it: another
// function of the file (a plain func or another type's method of the same
// name too), a wrapper that took the lock for a layer, or a method value
// of it handed out of MakeReady fails.
var pagesLockStart = map[string][]string{"internal/wiki/startup.go": {"(*Wiki).MakeReady"}}

// pagesLockFree: what may name it beside the doors: sharedtest, the
// tests' way to hold the lock. The declaration (pagesheld.go) names it
// in no selector, so it needs no place here.
var pagesLockFree = []string{"internal/shared/sharedtest/"}

// TestOnlyTheDoorsTakeThePagesLock: no Go file go build takes (tests
// aren't counted, nor testdata) names WithPagesLocked as a selector
// (x.WithPagesLocked, a call or a method value) outside pagesLockDoors,
// this folder's package main, pagesLockStart's functions and
// pagesLockFree. It reads every file by syntax, whatever its build tags,
// so a file of another system or of a tag is seen too. What it doesn't
// see: the lock reached by another name (an interface's method of another
// name the Shared's satisfies, a function value handed up from a door),
// or by reflection.
func TestOnlyTheDoorsTakeThePagesLock(t *testing.T) {
	doors := 0
	err := filepath.WalkDir(".", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		p = filepath.ToSlash(p)
		if d.IsDir() && (p == "testdata" || strings.HasSuffix(p, "/testdata") || p == "vendor") {
			return filepath.SkipDir
		}
		if d.IsDir() || !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") {
			return nil
		}
		f, err := parser.ParseFile(token.NewFileSet(), p, nil, parser.SkipObjectResolution)
		if err != nil {
			return err
		}
		allowed, outside := pagesLockTakers(p, f)
		doors += allowed
		for _, where := range outside {
			t.Errorf("%s: takes the page writes' lock (WithPagesLocked), which only a door does (%s, package main, %v): "+
				"take a PagesHeld as the first parameter instead, from the door that calls it", where, strings.Join(pagesLockDoors, ", "), pagesLockStart)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if doors == 0 {
		t.Error("no door takes the page writes' lock: the walk read nothing, or the lock is taken by another name now")
	}
}

// pagesLockTakers: in file f at path p, how many selectors of
// WithPagesLocked are where the lock may be taken (allowed), and where
// each of the others is (outside: p and the function it is in); none in
// pagesLockFree.
func pagesLockTakers(p string, f *ast.File) (allowed int, outside []string) {
	if pagesLockAllowed(p, pagesLockFree) {
		return 0, nil
	}
	door := !strings.Contains(p, "/") && f.Name.Name == "main" || pagesLockAllowed(p, pagesLockDoors)
	for _, decl := range f.Decls {
		fn, _ := decl.(*ast.FuncDecl)
		in := ""
		if fn != nil {
			in = pagesLockFuncName(fn)
		}
		called := map[ast.Expr]bool{} // the selectors that are a call's Fun
		ast.Inspect(decl, func(n ast.Node) bool {
			if call, ok := n.(*ast.CallExpr); ok {
				called[call.Fun] = true
			}
			sel, ok := n.(*ast.SelectorExpr)
			switch {
			case !ok || sel.Sel.Name != "WithPagesLocked":
			case door || in != "" && called[sel] && slices.Contains(pagesLockStart[p], in):
				allowed++
			default:
				outside = append(outside, p+" "+in)
			}
			return true
		})
	}
	return allowed, outside
}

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

// pagesLockTakers fails a wrapper that takes the lock in the start's file
// beside MakeReady, and one in the lock's own file, pagesheld.go; in the
// start's file also another type's method MakeReady, a plain func
// MakeReady, and (*Wiki).MakeReady handing out the lock as a method value;
// the start's MakeReady calling it and a door pass.
func TestThePagesLockGuardCatchesAWrapper(t *testing.T) {
	for _, c := range []struct {
		path, src string
		allowed   int
		outside   []string
	}{
		{"internal/wiki/startup.go", `package wiki
func (wk *Wiki) MakeReady() { wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) { wk.ensureHomePage(ph) }) }
func (wk *Wiki) Locked(do func(shared.PagesHeld)) { wk.Shared.WithPagesLocked(do) }
`, 1, []string{"internal/wiki/startup.go (*Wiki).Locked"}},
		{"internal/shared/pagesheld.go", `package shared
func (sh *Shared) WithPagesLocked(do func(ph PagesHeld)) { do(PagesHeld{of: sh}) }
func (sh *Shared) RunWritten(do func(ph PagesHeld)) { sh.WithPagesLocked(do) }
`, 0, []string{"internal/shared/pagesheld.go (*Shared).RunWritten"}},
		{"internal/wiki/startup.go", `package wiki
type startRunner struct{ wk *Wiki }
func (r startRunner) MakeReady(do func(shared.PagesHeld)) { r.wk.Shared.WithPagesLocked(do) }
func MakeReady(wk *Wiki, do func(shared.PagesHeld)) { wk.Shared.WithPagesLocked(do) }
func (wk *Wiki) MakeReady() { wk.take = wk.Shared.WithPagesLocked }
`, 0, []string{"internal/wiki/startup.go (startRunner).MakeReady", "internal/wiki/startup.go MakeReady",
			"internal/wiki/startup.go (*Wiki).MakeReady"}},
		{"internal/web/zz.go", `package web
var take = func(sv *Server) { sv.wk.Shared.WithPagesLocked(nil) }
`, 1, nil},
	} {
		f, err := parser.ParseFile(token.NewFileSet(), c.path, c.src, parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		if allowed, outside := pagesLockTakers(c.path, f); allowed != c.allowed || !slices.Equal(outside, c.outside) {
			t.Errorf("%s: allowed %d, outside %v; want %d, %v", c.path, allowed, outside, c.allowed, c.outside)
		}
	}
}

// pagesHeldFree: where a PagesHeld may be made or kept: package shared,
// which makes it (its tests hand the zero value to CheckHeld), and
// sharedtest, the tests' way to hold the lock (HoldPages returns one,
// after Fatalf the zero value).
var pagesHeldFree = []string{"internal/shared/"}

// TestNoPagesHeldIsMadeOutsideShared: outside pagesHeldFree, in every Go
// file under go/ (tests too, whatever their build tags; testdata
// skipped), shared.PagesHeld (under any import name) is named only as a
// parameter's type, in a func's signature or a func type: so a value
// comes only from the WithPagesLocked that handed it down, or from a
// test's sharedtest.HoldPages, never a zero value. A dot import of shared
// fails too, since it names the type unseen. What it doesn't see: a
// generic function's zero value of a type parameter made PagesHeld
// elsewhere by inference, and reflection. CheckHeld refuses at run time
// what gets past it.
func TestNoPagesHeldIsMadeOutsideShared(t *testing.T) {
	read := 0
	err := filepath.WalkDir(".", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		p = filepath.ToSlash(p)
		if d.IsDir() && (p == "testdata" || strings.HasSuffix(p, "/testdata") || p == "vendor") {
			return filepath.SkipDir
		}
		if d.IsDir() || !strings.HasSuffix(p, ".go") {
			return nil
		}
		fset := token.NewFileSet()
		f, err := parser.ParseFile(fset, p, nil, parser.SkipObjectResolution)
		if err != nil {
			return err
		}
		read++
		for _, where := range pagesHeldZeroes(fset, p, f) {
			t.Errorf("%s: names shared.PagesHeld other than as a parameter's type, which can make one of no lock: "+
				"take the PagesHeld your door's WithPagesLocked handed you, or a test's sharedtest.HoldPages", where)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if read == 0 {
		t.Error("the walk read no Go file")
	}
}

// pagesHeldZeroes: in file f at path p, where (p:line) shared.PagesHeld
// is named other than as a parameter's type, and where shared is
// imported with a dot; none in pagesHeldFree.
func pagesHeldZeroes(fset *token.FileSet, p string, f *ast.File) []string {
	if pagesLockAllowed(p, pagesHeldFree) {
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
