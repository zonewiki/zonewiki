package main

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path"
	"path/filepath"
	"slices"
	"strconv"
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

// pagesHeldFree: where a PagesHeld may be made or kept beside package
// shared's own folder (internal/shared/, which makes it; its tests hand
// the zero value to CheckHeld): sharedtest, the tests' way to hold the
// lock (HoldPages returns one, after Fatalf the zero value). Another
// package under shared is held as any other.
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
	if path.Dir(p) == "internal/shared" || pagesLockAllowed(p, pagesHeldFree) {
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

// pagesHeldCheckFree: where an exported function may take a PagesHeld
// without checking it first: the doors (pagesLockDoors, package main),
// which take the lock and hand its value down; and the tests' helpers
// (wikitest, sharedtest), which hand it on to what checks it.
var pagesHeldCheckFree = append([]string{"internal/wiki/wikitest/", "internal/shared/sharedtest/"}, pagesLockDoors...)

// pagesHeldCheck: the check, which checks nothing before itself.
var pagesHeldCheck = map[string]string{"internal/shared/pagesheld.go": "(*Shared).CheckHeld"}

// pagesHeldFuncFields: the exported fields of func type taking a
// PagesHeld that may stay, by folder and "type.field", each with its
// reason. A func value has no first statement the guard can read.
var pagesHeldFuncFields = map[string]string{
	"internal/mcp mcpTool.Write": "a writing tool's function, set only in mcp's own tool table to unexported methods of Tools; " +
		"web calls it inside WithPagesLocked, and each hands ph to the layers' exported takers, which check first",
}

// pagesHeldTakersToday: how many exported takers below the doors the
// walk finds at least (CheckHeld aside), so that a reading that stopped
// seeing the parameter fails rather than passes with none.
const pagesHeldTakersToday = 61

// TestEveryPagesHeldTakerChecksFirst: below the doors (every file go
// build takes under go/internal/, whatever its build tags, tests aside,
// outside pagesHeldCheckFree), every exported function or method with
// parameters of type shared.PagesHeld (PagesHeld in package shared)
// starts with the check of each of them, in order, named for itself:
//
//	if err := x.CheckHeld(ph, "Name"); err != nil {
//		return …, err // panic(err) where it returns no error
//	}
//
// x is the method's own receiver (or a field of it, wk.Shared), or none
// in a plain function (a package's own CheckHeld). So a value of another
// wiki, or the zero value, is refused before anything is read or
// written, on every path, not only at a bottom some path skips. An
// exported var of func type taking one fails, and so does an exported
// struct field of such a type unless pagesHeldFuncFields lists it: a
// func value can't be read for its check. What it doesn't see: an
// unexported function reached through an interface, and a receiver's
// CheckHeld that is not Shared's.
func TestEveryPagesHeldTakerChecksFirst(t *testing.T) {
	takers := 0
	err := filepath.WalkDir("internal", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		p = filepath.ToSlash(p)
		if d.IsDir() && (strings.HasSuffix(p, "/testdata") || p == "vendor") {
			return filepath.SkipDir
		}
		if d.IsDir() || !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") {
			return nil
		}
		f, err := parser.ParseFile(token.NewFileSet(), p, nil, parser.SkipObjectResolution)
		if err != nil {
			return err
		}
		n, unchecked := pagesHeldUnchecked(p, f)
		takers += n
		for _, what := range unchecked {
			t.Errorf("%s %s: takes a PagesHeld without checking it first: start it with "+
				`if err := <its receiver>.CheckHeld(ph, "<its name>"); err != nil { return …, err } for each PagesHeld `+
				"(panic(err) where it returns no error); a func var or field: make it a method, or list a field in pagesHeldFuncFields with its reason", p, what)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if takers < pagesHeldTakersToday {
		t.Errorf("%d exported takers of a PagesHeld below the doors, under the %d of today: the walk doesn't see the parameter any more", takers, pagesHeldTakersToday)
	}
}

// pagesHeldNames: the names shared.PagesHeld goes by in file f at path p
// (an import name of shared, "" for the bare name in package shared
// itself), or nil where it names none.
func pagesHeldNames(p string, f *ast.File) map[string]bool {
	if strings.HasPrefix(p, "internal/shared/") && f.Name.Name == "shared" {
		return map[string]bool{"": true}
	}
	var names map[string]bool
	for _, im := range f.Imports {
		if im.Path.Value == `"zonewiki/internal/shared"` && (im.Name == nil || im.Name.Name != "_" && im.Name.Name != ".") {
			if names == nil {
				names = map[string]bool{}
			}
			if im.Name == nil {
				names["shared"] = true
			} else {
				names[im.Name.Name] = true
			}
		}
	}
	return names
}

// pagesHeldUnchecked: in file f at path p, how many exported functions
// take a PagesHeld (takers, the check aside), and those (by
// pagesLockFuncName) that don't start with its checks, then the exported
// func vars ("var X") and unlisted fields ("field T.F") of a func type
// taking one; none outside go/internal/ or in pagesHeldCheckFree.
func pagesHeldUnchecked(p string, f *ast.File) (takers int, unchecked []string) {
	names := pagesHeldNames(p, f)
	if names == nil || !strings.HasPrefix(p, "internal/") || pagesLockAllowed(p, pagesHeldCheckFree) {
		return 0, nil
	}
	var values []string
	for _, decl := range f.Decls {
		switch decl := decl.(type) {
		case *ast.FuncDecl:
			phs := pagesHeldParams(names, decl.Type)
			if !decl.Name.IsExported() || len(phs) == 0 || pagesHeldCheck[p] == pagesLockFuncName(decl) {
				continue
			}
			takers++
			if !pagesHeldChecksFirst(decl, phs) {
				unchecked = append(unchecked, pagesLockFuncName(decl))
			}
		case *ast.GenDecl:
			values = append(values, pagesHeldFuncValues(names, path.Dir(p), decl)...)
		}
	}
	return takers, append(unchecked, values...)
}

// pagesHeldFuncValues: in decl, the exported vars and the exported
// struct fields not in pagesHeldFuncFields (of folder dir) whose func
// type (or a func literal's, for a var) takes a PagesHeld.
func pagesHeldFuncValues(names map[string]bool, dir string, decl *ast.GenDecl) []string {
	takes := func(e ast.Expr) bool {
		switch e := e.(type) {
		case *ast.FuncType:
			return len(pagesHeldParams(names, e)) > 0
		case *ast.FuncLit:
			return len(pagesHeldParams(names, e.Type)) > 0
		}
		return false
	}
	var found []string
	for _, spec := range decl.Specs {
		switch spec := spec.(type) {
		case *ast.ValueSpec:
			for i, n := range spec.Names {
				if n.IsExported() && (takes(spec.Type) || i < len(spec.Values) && takes(spec.Values[i])) {
					found = append(found, "var "+n.Name)
				}
			}
		case *ast.TypeSpec:
			st, ok := spec.Type.(*ast.StructType)
			if !ok {
				continue
			}
			for _, field := range st.Fields.List {
				for _, n := range field.Names {
					name := spec.Name.Name + "." + n.Name
					if n.IsExported() && takes(field.Type) && pagesHeldFuncFields[dir+" "+name] == "" {
						found = append(found, "field "+name)
					}
				}
			}
		}
	}
	return found
}

// pagesHeldParams: the names of fn's parameters of type PagesHeld (as
// names spell it), in order; "_" for one unnamed.
func pagesHeldParams(names map[string]bool, fn *ast.FuncType) []string {
	var phs []string
	for _, field := range fn.Params.List {
		held := false
		switch ty := field.Type.(type) {
		case *ast.Ident:
			held = names[""] && ty.Name == "PagesHeld"
		case *ast.SelectorExpr:
			x, ok := ty.X.(*ast.Ident)
			held = ok && names[x.Name] && ty.Sel.Name == "PagesHeld"
		}
		if !held {
			continue
		}
		if len(field.Names) == 0 {
			phs = append(phs, "_")
		}
		for _, n := range field.Names {
			phs = append(phs, n.Name)
		}
	}
	return phs
}

// pagesHeldChecksFirst: fn's first statements are, one for each of phs
// in order, if err := x.CheckHeld(ph, "<its name>"); err != nil
// { return …err }, or { panic(err) } where fn returns no error.
func pagesHeldChecksFirst(fn *ast.FuncDecl, phs []string) bool {
	if fn.Body == nil || len(fn.Body.List) < len(phs) {
		return false
	}
	recv := ""
	if fn.Recv != nil && len(fn.Recv.List) == 1 && len(fn.Recv.List[0].Names) == 1 {
		recv = fn.Recv.List[0].Names[0].Name
	}
	returnsError := false
	if fn.Type.Results != nil {
		for _, r := range fn.Type.Results.List {
			returnsError = returnsError || pagesHeldIdent(r.Type, "error")
		}
	}
	for i, ph := range phs {
		if !pagesHeldIsCheck(fn.Body.List[i], ph, fn.Name.Name, recv, returnsError) {
			return false
		}
	}
	return true
}

// pagesHeldIsCheck: st is if err := x.CheckHeld(ph, "name"); err != nil
// { return …err } (where returnsError) or { panic(err) } (where not),
// x rooted at recv (recv itself, or a field of it), or no x where recv
// is "" (a plain function, the package's own CheckHeld).
func pagesHeldIsCheck(st ast.Stmt, ph, name, recv string, returnsError bool) bool {
	ifs, ok := st.(*ast.IfStmt)
	if !ok || ifs.Else != nil || len(ifs.Body.List) != 1 {
		return false
	}
	init, ok := ifs.Init.(*ast.AssignStmt)
	if !ok || len(init.Lhs) != 1 || len(init.Rhs) != 1 {
		return false
	}
	err, _ := init.Lhs[0].(*ast.Ident)
	call, _ := init.Rhs[0].(*ast.CallExpr)
	cond, _ := ifs.Cond.(*ast.BinaryExpr)
	if err == nil || call == nil || len(call.Args) != 2 || !pagesHeldCheckOf(call.Fun, recv) || !pagesHeldIdent(call.Args[0], ph) ||
		cond == nil || cond.Op != token.NEQ || !pagesHeldIdent(cond.X, err.Name) || !pagesHeldIdent(cond.Y, "nil") {
		return false
	}
	if what, _ := call.Args[1].(*ast.BasicLit); what == nil || what.Value != strconv.Quote(name) {
		return false
	}
	switch out := ifs.Body.List[0].(type) {
	case *ast.ReturnStmt:
		return returnsError && len(out.Results) > 0 && pagesHeldIdent(out.Results[len(out.Results)-1], err.Name)
	case *ast.ExprStmt:
		c, _ := out.X.(*ast.CallExpr)
		return !returnsError && c != nil && pagesHeldIdent(c.Fun, "panic") && len(c.Args) == 1 && pagesHeldIdent(c.Args[0], err.Name)
	}
	return false
}

// pagesHeldCheckOf: fun is CheckHeld of recv (recv.CheckHeld,
// recv.Field.CheckHeld …), or the bare CheckHeld where recv is "".
func pagesHeldCheckOf(fun ast.Expr, recv string) bool {
	if recv == "" {
		return pagesHeldIdent(fun, "CheckHeld")
	}
	sel, ok := fun.(*ast.SelectorExpr)
	if !ok || sel.Sel.Name != "CheckHeld" {
		return false
	}
	x := sel.X
	for {
		inner, ok := x.(*ast.SelectorExpr)
		if !ok {
			return pagesHeldIdent(x, recv)
		}
		x = inner.X
	}
}

// pagesHeldIdent: e is the identifier name.
func pagesHeldIdent(e ast.Expr, name string) bool {
	id, ok := e.(*ast.Ident)
	return ok && id.Name == name
}

// pagesHeldUnchecked fails an exported taker with no check, one with a
// statement before it, one checking another value, one dropping the
// error, one naming itself otherwise, one under another import name and
// one in package shared; it passes the check with a return, DropDraft's
// panic, an unexported taker, a func with no PagesHeld, CheckHeld itself,
// a door's file and wikitest.
func TestThePagesHeldCheckGuardCatchesALateCheck(t *testing.T) {
	for _, c := range []struct {
		name, path, src string
		want            []string
	}{
		{"unchecked", "internal/pages/zz.go", `package pages
import "zonewiki/internal/shared"
func (pg *Pages) SaveOp(ph shared.PagesHeld, slug string) error { return pg.save(ph, slug) }`, []string{"(*Pages).SaveOp"}},
		{"late", "internal/pages/zz.go", `package pages
import "zonewiki/internal/shared"
func (pg *Pages) SaveOp(ph shared.PagesHeld, slug string) error {
	pg.write(slug)
	if err := pg.CheckHeld(ph, "SaveOp"); err != nil {
		return err
	}
	return nil
}`, []string{"(*Pages).SaveOp"}},
		{"another value", "internal/pages/zz.go", `package pages
import "zonewiki/internal/shared"
func (pg *Pages) SaveOp(ph, mine shared.PagesHeld) error {
	if err := pg.CheckHeld(mine, "SaveOp"); err != nil {
		return err
	}
	return pg.save(ph)
}`, []string{"(*Pages).SaveOp"}},
		{"error dropped", "internal/pages/zz.go", `package pages
import "zonewiki/internal/shared"
func (pg *Pages) SaveOp(ph shared.PagesHeld) error {
	if err := pg.CheckHeld(ph, "SaveOp"); err != nil {
	}
	return pg.save(ph)
}`, []string{"(*Pages).SaveOp"}},
		{"another name", "internal/pages/zz.go", `package pages
import "zonewiki/internal/shared"
func (pg *Pages) SaveOp(ph shared.PagesHeld) error {
	if err := pg.CheckHeld(ph, "save"); err != nil {
		return err
	}
	return nil
}`, []string{"(*Pages).SaveOp"}},
		{"import name", "internal/spaces/zz.go", `package spaces
import sharedpkg "zonewiki/internal/shared"
func Make(sps *Spaces, ph sharedpkg.PagesHeld) error { return sps.make(ph) }`, []string{"Make"}},
		{"in shared", "internal/shared/zz.go", `package shared
func (sh *Shared) LandAll(ph PagesHeld) error { return sh.land(ph) }`, []string{"(*Shared).LandAll"}},
		{"func var", "internal/pages/zz.go", `package pages
import "zonewiki/internal/shared"
var SaveOp = func(ph shared.PagesHeld) error { return nil }
var DropOp func(shared.PagesHeld)
var saveOp = func(ph shared.PagesHeld) error { return nil }`, []string{"var SaveOp", "var DropOp"}},
		{"func field", "internal/pages/zz.go", `package pages
import "zonewiki/internal/shared"
type op struct {
	Run   func(ph shared.PagesHeld) error
	Name  string
	write func(ph shared.PagesHeld) error
}`, []string{"field op.Run"}},
		{"listed field", "internal/mcp/zz.go", `package mcp
import "zonewiki/internal/shared"
type mcpTool struct{ Write func(tl *Tools, ph shared.PagesHeld) (string, error) }`, nil},
		{"another receiver", "internal/pages/zz.go", `package pages
import "zonewiki/internal/shared"
func (pg *Pages) SaveOp(ph shared.PagesHeld, o *Pages) error {
	if err := o.CheckHeld(ph, "SaveOp"); err != nil {
		return err
	}
	return nil
}
func Save(o *Pages, ph shared.PagesHeld) error {
	if err := o.CheckHeld(ph, "Save"); err != nil {
		return err
	}
	return nil
}`, []string{"(*Pages).SaveOp", "Save"}},
		{"second unchecked", "internal/pages/zz.go", `package pages
import "zonewiki/internal/shared"
func (pg *Pages) SaveOp(ph, mine shared.PagesHeld) error {
	if err := pg.CheckHeld(ph, "SaveOp"); err != nil {
		return err
	}
	return pg.save(mine)
}
func (pg *Pages) BothOp(ph shared.PagesHeld, s string, mine shared.PagesHeld) error {
	if err := pg.CheckHeld(ph, "BothOp"); err != nil {
		return err
	}
	if err := pg.CheckHeld(mine, "BothOp"); err != nil {
		return err
	}
	return nil
}`, []string{"(*Pages).SaveOp"}},
		{"panic with an error to return", "internal/pages/zz.go", `package pages
import "zonewiki/internal/shared"
func (pg *Pages) SaveOp(ph shared.PagesHeld) error {
	if err := pg.CheckHeld(ph, "SaveOp"); err != nil {
		panic(err)
	}
	return nil
}`, []string{"(*Pages).SaveOp"}},
		{"through a field", "internal/wiki/zz.go", `package wiki
import "zonewiki/internal/shared"
func (wk *Wiki) SaveOp(ph shared.PagesHeld) error {
	if err := wk.Shared.CheckHeld(ph, "SaveOp"); err != nil {
		return err
	}
	return nil
}
func CheckedOp(ph shared.PagesHeld) error {
	if err := CheckHeld(ph, "CheckedOp"); err != nil {
		return err
	}
	return nil
}`, nil},
		{"checked", "internal/pages/zz.go", `package pages
import "zonewiki/internal/shared"
func (pg *Pages) SaveOp(ph shared.PagesHeld, slug string) (string, error) {
	if err := pg.CheckHeld(ph, "SaveOp"); err != nil {
		return "", err
	}
	return pg.save(ph, slug)
}
func (pg *Pages) DropDraft(ph shared.PagesHeld, slug string) {
	if err := pg.CheckHeld(ph, "DropDraft"); err != nil {
		panic(err)
	}
	pg.drop(slug)
}
func (pg *Pages) save(ph shared.PagesHeld, slug string) (string, error) { return "", nil }
func (pg *Pages) Run(do func(ph shared.PagesHeld)) {}`, nil},
		{"CheckHeld", "internal/shared/pagesheld.go", `package shared
func (sh *Shared) CheckHeld(ph PagesHeld, what string) error { return nil }`, nil},
		{"door", "internal/web/zz.go", `package web
import "zonewiki/internal/shared"
func Save(sv *Server, ph shared.PagesHeld) { sv.save(ph) }`, nil},
		{"wikitest", "internal/wiki/wikitest/zz.go", `package wikitest
import "zonewiki/internal/shared"
func Save(wk *Wiki, ph shared.PagesHeld) { wk.save(ph) }`, nil},
	} {
		f, err := parser.ParseFile(token.NewFileSet(), c.path, c.src, parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		if _, got := pagesHeldUnchecked(c.path, f); !slices.Equal(got, c.want) {
			t.Errorf("%s: reported %v; want %v", c.name, got, c.want)
		}
	}
}
