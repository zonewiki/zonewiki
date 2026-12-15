package main

import (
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
