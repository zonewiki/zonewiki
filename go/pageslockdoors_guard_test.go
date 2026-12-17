package main

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"io/fs"
	"maps"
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
// ((*Wiki).MakeReady), and the wiki's idle saves' loop, which takes it
// once per draft it saves ((*Wiki).saveIdleDrafts): a loop the wiki keeps
// and Settle stops, beside no door. Only those methods, and only by calling it: another
// function of the file (a plain func or another type's method of the same
// name too), a wrapper that took the lock for a layer, or a method value
// of it handed out of MakeReady fails.
var pagesLockStart = map[string][]string{"internal/wiki/startup.go": {"(*Wiki).MakeReady"}, "internal/wiki/idlesaves.go": {"(*Wiki).saveIdleDrafts"}}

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

// pagesHeldTestFolders: the tests' helpers (wikitest, sharedtest), which
// may take a PagesHeld without checking it first: they hand it on to
// what checks it. Those folders only, not one under them.
var pagesHeldTestFolders = []string{"internal/wiki/wikitest/", "internal/shared/sharedtest/"}

// pagesHeldCheckFree: p is where an exported function may take a
// PagesHeld without checking it first: the doors (pagesLockDoors,
// package main), which take the lock and hand its value down, and
// pagesHeldTestFolders.
func pagesHeldCheckFree(p string) bool {
	return pagesLockAllowed(p, pagesLockDoors) || pagesHeldInFolders(p, pagesHeldTestFolders)
}

// pagesHeldInFolders: p's folder is one of folders (each ending in /),
// not a folder under one.
func pagesHeldInFolders(p string, folders []string) bool {
	return slices.Contains(folders, path.Dir(p)+"/")
}

// pagesHeldFuncValues: the exported func values whose type takes a
// PagesHeld that may stay, by folder and what the guard calls them
// ("var X", "field T.F", "result of F"), each with its reason. A func
// value has no first statement the guard can read. An entry the walk
// doesn't meet any more fails.
var pagesHeldFuncValues = map[string]string{
	"internal/mcp field mcpTool.Write": "a writing tool's function, set only in mcp's own tool table to unexported methods of Tools; " +
		"web calls it inside WithPagesLocked, and each hands ph to the layers' exported takers, which check first",
}

// pagesHeldTakersToday: how many exported takers below the doors the
// walk finds at least (CheckHeld aside), so that a reading that stopped
// seeing the parameter fails rather than passes with none.
const pagesHeldTakersToday = 61

// TestEveryPagesHeldTakerChecksFirst: below the doors (every file of
// go/internal/ the build type-checks, tests aside, but where
// pagesHeldCheckFree), every exported function or method with
// parameters of type shared.PagesHeld starts with the check of each of
// them, in order, named for itself:
//
//	if err := x.CheckHeld(ph, "Name"); err != nil {
//		return …, err // panic(err) where it returns no error
//	}
//
// x is the method's own receiver (or a field of it, wk.Shared), and
// x.CheckHeld resolves (go/types) to package shared's (*Shared).CheckHeld;
// a bare CheckHeld only to a plain func CheckHeld of package shared
// (none today); panic is the builtin. So a value of another wiki, or the
// zero value, is refused before anything is read or written, on every
// path, not only at a bottom some path skips. By type, an exported var,
// an exported struct field, and an exported function's result whose
// type holds a func taking a PagesHeld (through pointers, slices, maps,
// chans and named types) fail unless pagesHeldFuncValues lists them: a
// func value can't be read for its check. A file under go/internal/ the
// build doesn't type-check (another system's, a tag's) that names
// PagesHeld fails too, since the guard can't read it. What it doesn't
// see: an unexported function reached through an interface.
func TestEveryPagesHeldTakerChecksFirst(t *testing.T) {
	src := readTypedSource(t)
	ht, ok := pagesHeldTypesOf(src.info, src.shared)
	if !ok {
		t.Fatal("package shared's PagesHeld or (*Shared).CheckHeld wasn't found: the guard would pass whatever the source says")
	}
	takers, seen := 0, map[string]bool{}
	for _, p := range slices.Sorted(maps.Keys(src.files)) {
		n, unchecked := pagesHeldUnchecked(ht, p, src.files[p], pagesHeldFuncValues, seen)
		takers += n
		for _, what := range unchecked {
			t.Errorf("%s %s: takes a PagesHeld without checking it first: start it with "+
				`if err := <its receiver>.CheckHeld(ph, "<its name>"); err != nil { return …, err } for each PagesHeld `+
				"(panic(err) where it returns no error); a func value: make it a method, or list it in pagesHeldFuncValues with its reason", p, what)
		}
	}
	for _, key := range pagesHeldStale(pagesHeldFuncValues, seen) {
		t.Errorf("pagesHeldFuncValues lists %q, which the walk doesn't meet any more: drop it", key)
	}
	err := filepath.WalkDir("internal", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		p = filepath.ToSlash(p)
		if d.IsDir() && strings.HasSuffix(p, "/testdata") {
			return filepath.SkipDir
		}
		if d.IsDir() || !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") || src.files[p] != nil || pagesHeldCheckFree(p) {
			return nil
		}
		f, err := parser.ParseFile(token.NewFileSet(), p, nil, parser.SkipObjectResolution)
		if err != nil {
			return err
		}
		if pagesHeldMentioned(p, f) {
			t.Errorf("%s names PagesHeld but isn't in the build the guard type-checks, so its takers go unread: keep PagesHeld out of it", p)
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

// pagesHeldMentioned: file f at path p names shared's PagesHeld (under
// an import name of shared, or bare in package shared).
func pagesHeldMentioned(p string, f *ast.File) bool {
	names := pagesHeldNames(p, f)
	found := false
	ast.Inspect(f, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.SelectorExpr:
			x, ok := n.X.(*ast.Ident)
			found = found || ok && names[x.Name] && n.Sel.Name == "PagesHeld"
		case *ast.Ident:
			found = found || names[""] && n.Name == "PagesHeld"
		}
		return !found
	})
	return found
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

// pagesHeldTypes: what the D1 guard resolves names against: the types of
// the files (info), package shared's PagesHeld (held), its check
// (*Shared).CheckHeld (check), and a plain func CheckHeld of package
// shared (bare, nil where there is none).
type pagesHeldTypes struct {
	info        *types.Info
	held        types.Type
	check, bare types.Object
}

// pagesHeldTypesOf: the pagesHeldTypes of info with package shared;
// false where shared lacks PagesHeld or (*Shared).CheckHeld.
func pagesHeldTypesOf(info *types.Info, shared *types.Package) (pagesHeldTypes, bool) {
	if shared == nil {
		return pagesHeldTypes{}, false
	}
	held, _ := shared.Scope().Lookup("PagesHeld").(*types.TypeName)
	sh, _ := shared.Scope().Lookup("Shared").(*types.TypeName)
	if held == nil || sh == nil {
		return pagesHeldTypes{}, false
	}
	check, _, _ := types.LookupFieldOrMethod(types.NewPointer(sh.Type()), true, shared, "CheckHeld")
	if _, ok := check.(*types.Func); !ok {
		return pagesHeldTypes{}, false
	}
	bare, _ := shared.Scope().Lookup("CheckHeld").(*types.Func)
	ht := pagesHeldTypes{info: info, held: held.Type(), check: check}
	if bare != nil {
		ht.bare = bare
	}
	return ht, true
}

// pagesHeldUnchecked: in file f at path p, how many exported functions
// take a PagesHeld (takers, the check aside), and those (by
// pagesLockFuncName) that don't start with its checks, then the exported
// func values ("var X", "field T.F", "result of F") whose type holds a
// func taking one and that listed doesn't name (the ones it names are
// marked in seen); none outside go/internal/ or where pagesHeldCheckFree.
func pagesHeldUnchecked(ht pagesHeldTypes, p string, f *ast.File, listed map[string]string, seen map[string]bool) (takers int, unchecked []string) {
	if !strings.HasPrefix(p, "internal/") || pagesHeldCheckFree(p) {
		return 0, nil
	}
	var values []string
	value := func(what string, ty types.Type) {
		if ty == nil || !ht.holdsTaker(ty, map[*types.Named]bool{}) {
			return
		}
		if key := path.Dir(p) + " " + what; listed[key] != "" {
			seen[key] = true
			return
		}
		values = append(values, what)
	}
	for _, decl := range f.Decls {
		switch decl := decl.(type) {
		case *ast.FuncDecl:
			if !decl.Name.IsExported() {
				continue
			}
			name := pagesLockFuncName(decl)
			fn, _ := ht.info.Defs[decl.Name].(*types.Func)
			if fn == nil {
				unchecked = append(unchecked, name+" (unresolved)")
				continue
			}
			if res := fn.Type().(*types.Signature).Results(); res.Len() > 0 {
				value("result of "+name, res)
			}
			phs := ht.params(decl.Type)
			if len(phs) == 0 || fn == ht.check || fn == ht.bare {
				continue
			}
			takers++
			if !ht.checksFirst(decl, phs) {
				unchecked = append(unchecked, name)
			}
		case *ast.GenDecl:
			for _, spec := range decl.Specs {
				switch spec := spec.(type) {
				case *ast.ValueSpec:
					for _, n := range spec.Names {
						if obj := ht.info.Defs[n]; n.IsExported() && obj != nil {
							value("var "+n.Name, obj.Type())
						}
					}
				case *ast.TypeSpec:
					obj := ht.info.Defs[spec.Name]
					if obj == nil {
						continue
					}
					st, ok := obj.Type().Underlying().(*types.Struct)
					for i := 0; ok && i < st.NumFields(); i++ {
						if fd := st.Field(i); fd.Exported() && !fd.Embedded() {
							value("field "+spec.Name.Name+"."+fd.Name(), fd.Type())
						}
					}
				}
			}
		}
	}
	return takers, append(unchecked, values...)
}

// pagesHeldStale: the keys of listed that seen doesn't hold.
func pagesHeldStale(listed map[string]string, seen map[string]bool) []string {
	var stale []string
	for _, key := range slices.Sorted(maps.Keys(listed)) {
		if !seen[key] {
			stale = append(stale, key)
		}
	}
	return stale
}

// holdsTaker: ty is, or holds through pointers, slices, arrays, maps,
// chans, results, unnamed structs' exported fields and named types (but
// a named struct or interface, whose fields are held where it's
// declared), a func with a parameter of type PagesHeld. A func taking a
// func that takes one (a callback) doesn't count.
func (ht pagesHeldTypes) holdsTaker(ty types.Type, met map[*types.Named]bool) bool {
	switch ty := types.Unalias(ty).(type) {
	case *types.Named:
		if met[ty] {
			return false
		}
		met[ty] = true
		switch ty.Underlying().(type) {
		case *types.Struct, *types.Interface:
			return false
		}
		return ht.holdsTaker(ty.Underlying(), met)
	case *types.Pointer:
		return ht.holdsTaker(ty.Elem(), met)
	case *types.Slice:
		return ht.holdsTaker(ty.Elem(), met)
	case *types.Array:
		return ht.holdsTaker(ty.Elem(), met)
	case *types.Chan:
		return ht.holdsTaker(ty.Elem(), met)
	case *types.Map:
		return ht.holdsTaker(ty.Key(), met) || ht.holdsTaker(ty.Elem(), met)
	case *types.Tuple:
		for i := range ty.Len() {
			if ht.holdsTaker(ty.At(i).Type(), met) {
				return true
			}
		}
	case *types.Struct:
		for i := range ty.NumFields() {
			if ty.Field(i).Exported() && ht.holdsTaker(ty.Field(i).Type(), met) {
				return true
			}
		}
	case *types.Signature:
		for i := range ty.Params().Len() {
			if types.Identical(ty.Params().At(i).Type(), ht.held) {
				return true
			}
		}
		return ht.holdsTaker(ty.Results(), met)
	}
	return false
}

// params: the names of fn's parameters of type PagesHeld, in order; "_"
// for one unnamed.
func (ht pagesHeldTypes) params(fn *ast.FuncType) []string {
	var phs []string
	for _, field := range fn.Params.List {
		if ty := ht.info.TypeOf(field.Type); ty == nil || !types.Identical(ty, ht.held) {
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

// checksFirst: fn's first statements are, one for each of phs in order,
// if err := x.CheckHeld(ph, "<its name>"); err != nil { return …err },
// or { panic(err) } where fn returns no error.
func (ht pagesHeldTypes) checksFirst(fn *ast.FuncDecl, phs []string) bool {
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
			returnsError = returnsError || types.Identical(ht.info.TypeOf(r.Type), types.Universe.Lookup("error").Type())
		}
	}
	for i, ph := range phs {
		if !ht.isCheck(fn.Body.List[i], ph, fn.Name.Name, recv, returnsError) {
			return false
		}
	}
	return true
}

// isCheck: st is if err := x.CheckHeld(ph, "name"); err != nil
// { return …err } (where returnsError) or { panic(err) } (where not, the
// builtin panic), x.CheckHeld shared's (*Shared).CheckHeld with x rooted
// at recv (recv itself, or a field of it), or, where recv is "" (a plain
// function, an unnamed receiver), a bare CheckHeld that is shared's plain
// func.
func (ht pagesHeldTypes) isCheck(st ast.Stmt, ph, name, recv string, returnsError bool) bool {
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
	if err == nil || call == nil || len(call.Args) != 2 || !ht.checkOf(call.Fun, recv) || !pagesHeldIdent(call.Args[0], ph) ||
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
		if c == nil || returnsError || len(c.Args) != 1 || !pagesHeldIdent(c.Args[0], err.Name) {
			return false
		}
		id, _ := c.Fun.(*ast.Ident)
		builtin, _ := ht.info.Uses[id].(*types.Builtin)
		return id != nil && builtin != nil && builtin.Name() == "panic"
	}
	return false
}

// checkOf: fun is shared's (*Shared).CheckHeld selected on recv
// (recv.CheckHeld, recv.Field.CheckHeld …), or, where recv is "", the
// bare CheckHeld resolving to shared's plain func.
func (ht pagesHeldTypes) checkOf(fun ast.Expr, recv string) bool {
	if recv == "" {
		id, _ := fun.(*ast.Ident)
		return id != nil && id.Name == "CheckHeld" && ht.bare != nil && ht.info.Uses[id] == ht.bare
	}
	sel, ok := fun.(*ast.SelectorExpr)
	if !ok || sel.Sel.Name != "CheckHeld" {
		return false
	}
	if s := ht.info.Selections[sel]; s == nil || s.Obj() != ht.check {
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
// error, one naming itself otherwise, one under another import name, one
// in package shared, one checking through another receiver, a local
// CheckHeld (plain or a method not Shared's) or a shadowed panic, and one
// in a folder under sharedtest; an exported func value of any form (a
// func literal, parenthesised or not, a method value, a func by name, a
// method expression; a field of a func, named func, pointer, map or
// slice type; a result holding one) unless listed; it passes the check
// with a return, DropDraft's panic, a check through a field, shared's
// bare CheckHeld, an unexported taker, a func with no PagesHeld, a
// callback, CheckHeld itself, a door's file and wikitest.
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
}`, nil},
		{"bare check in shared", "internal/shared/zz.go", `package shared
func CheckHeld(ph PagesHeld, what string) error { return nil }
func LandAll(ph PagesHeld) error {
	if err := CheckHeld(ph, "LandAll"); err != nil {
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
		{"func value forms", "internal/pages/zz.go", `package pages
import "zonewiki/internal/shared"
var P = &Pages{}
func (pg *Pages) save(ph shared.PagesHeld) error { return nil }
func saveFn(ph shared.PagesHeld) error { return nil }
var SaveOp = P.save
var SaveFn = saveFn
var SaveExpr = (*Pages).save
var SaveLit = (func(ph shared.PagesHeld) error { return nil })`, []string{"var SaveOp", "var SaveFn", "var SaveExpr", "var SaveLit"}},
		{"func field forms", "internal/pages/zz.go", `package pages
import "zonewiki/internal/shared"
type Op func(shared.PagesHeld) error
type ops struct {
	Run  Op
	Ptr  *func(shared.PagesHeld) error
	ByID map[string]func(shared.PagesHeld) error
	All  []Op
}`, []string{"field ops.Run", "field ops.Ptr", "field ops.ByID", "field ops.All"}},
		{"closure result", "internal/pages/zz.go", `package pages
import "zonewiki/internal/shared"
func (pg *Pages) Saver() func(shared.PagesHeld) error { return nil }
func Savers() []func(shared.PagesHeld) error { return nil }`, []string{"result of (*Pages).Saver", "result of Savers"}},
		{"fake CheckHeld", "internal/pages/zz.go", `package pages
import "zonewiki/internal/shared"
func CheckHeld(ph any, what string) error { return nil }
func SaveOp(ph shared.PagesHeld) error {
	if err := CheckHeld(ph, "SaveOp"); err != nil {
		return err
	}
	return nil
}
func (*Pages) KeepOp(ph shared.PagesHeld) error {
	if err := CheckHeld(ph, "KeepOp"); err != nil {
		return err
	}
	return nil
}`, []string{"SaveOp", "(*Pages).KeepOp"}},
		{"fake CheckHeld method", "internal/pages/zz.go", `package pages
import "zonewiki/internal/shared"
type fake struct{}
func (fake) CheckHeld(ph shared.PagesHeld, what string) error { return nil }
type Other struct{ fake }
func (o *Other) SaveOp(ph shared.PagesHeld) error {
	if err := o.CheckHeld(ph, "SaveOp"); err != nil {
		return err
	}
	return nil
}`, []string{"(fake).CheckHeld", "(*Other).SaveOp"}},
		{"shadowed panic", "internal/pages/zz.go", `package pages
import "zonewiki/internal/shared"
func panic(err error) {}
func (pg *Pages) DropDraft(ph shared.PagesHeld) {
	if err := pg.CheckHeld(ph, "DropDraft"); err != nil {
		panic(err)
	}
}`, []string{"(*Pages).DropDraft"}},
		{"under sharedtest", "internal/shared/sharedtest/sub/zz.go", `package sub
import "zonewiki/internal/shared"
func Save(wk *Wiki, ph shared.PagesHeld) { wk.save(ph) }`, []string{"Save"}},
		{"CheckHeld", "internal/shared/pagesheld.go", `package shared
func (sh *Shared) CheckHeld(ph PagesHeld, what string) error { return nil }`, nil},
		{"door", "internal/web/zz.go", `package web
import "zonewiki/internal/shared"
func Save(sv *Server, ph shared.PagesHeld) { sv.save(ph) }`, nil},
		{"wikitest", "internal/wiki/wikitest/zz.go", `package wikitest
import "zonewiki/internal/shared"
func Save(wk *Wiki, ph shared.PagesHeld) { wk.save(ph) }`, nil},
	} {
		ht, f := pagesHeldCheckSnippet(t, c.path, c.src)
		if _, got := pagesHeldUnchecked(ht, c.path, f, pagesHeldFuncValues, map[string]bool{}); !slices.Equal(got, c.want) {
			t.Errorf("%s: reported %v; want %v", c.name, got, c.want)
		}
	}
}

// pagesHeldStale reports a listed func value the walk didn't meet, and
// not one it met.
func TestThePagesHeldCheckGuardDropsAStaleFuncValue(t *testing.T) {
	listed := map[string]string{"internal/mcp field mcpTool.Write": "why", "internal/pages field ops.Run": "why"}
	got := pagesHeldStale(listed, map[string]bool{"internal/mcp field mcpTool.Write": true})
	if !slices.Equal(got, []string{"internal/pages field ops.Run"}) {
		t.Errorf("reported %v; want [internal/pages field ops.Run]", got)
	}
}

// pagesHeldStubShared: package shared as the D1 self-test sees it: the
// type, and (pagesHeldStubCheck) its check, left out where a snippet in
// package shared declares its own.
const pagesHeldStubShared = `package shared
type PagesHeld struct{ of *Shared }
type Shared struct{}`

const pagesHeldStubCheck = `package shared
func (sh *Shared) CheckHeld(ph PagesHeld, what string) error { return nil }`

// pagesHeldPrelude: the types the snippets of another package take as
// receivers, embedding shared's Shared as the layers do.
const pagesHeldPrelude = `
import "zonewiki/internal/shared"
type Pages struct{ *shared.Shared }
type Wiki struct{ *shared.Shared }
type Spaces struct{ *shared.Shared }
type Tools struct{}
type Server struct{}`

// pagesHeldImporter: the packages a snippet imports, by path.
type pagesHeldImporter map[string]*types.Package

func (im pagesHeldImporter) Import(p string) (*types.Package, error) {
	if pkg := im[p]; pkg != nil {
		return pkg, nil
	}
	return nil, fmt.Errorf("no package %s", p)
}

// pagesHeldCheckSnippet: src parsed at path p and type-checked as its
// package, beside pagesHeldStubShared (and pagesHeldPrelude outside
// shared), with the pagesHeldTypes of it. Type errors (the snippets'
// helpers, left undeclared) are let pass: a name they leave unresolved
// fails the check, as it would in the source, which the real walk
// type-checks strictly.
func pagesHeldCheckSnippet(t *testing.T, p, src string) (pagesHeldTypes, *ast.File) {
	t.Helper()
	fset := token.NewFileSet()
	parse := func(name, text string) *ast.File {
		f, err := parser.ParseFile(fset, name, text, parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		return f
	}
	f := parse(p, src)
	info := &types.Info{Defs: map[*ast.Ident]types.Object{}, Uses: map[*ast.Ident]types.Object{},
		Selections: map[*ast.SelectorExpr]*types.Selection{}, Types: map[ast.Expr]types.TypeAndValue{}}
	stub := []*ast.File{parse("internal/shared/stub.go", pagesHeldStubShared)}
	if f.Name.Name != "shared" || !strings.Contains(src, ") CheckHeld(") {
		stub = append(stub, parse("internal/shared/stubcheck.go", pagesHeldStubCheck))
	}
	conf := types.Config{Error: func(error) {}}
	var shared *types.Package
	if f.Name.Name == "shared" {
		shared, _ = conf.Check("zonewiki/internal/shared", fset, append(stub, f), info)
	} else {
		shared, _ = conf.Check("zonewiki/internal/shared", fset, stub, info)
		conf.Importer = pagesHeldImporter{"zonewiki/internal/shared": shared}
		prelude := parse(path.Dir(p)+"/prelude.go", "package "+f.Name.Name+pagesHeldPrelude)
		conf.Check("zonewiki/"+path.Dir(p), fset, []*ast.File{prelude, f}, info)
	}
	ht, ok := pagesHeldTypesOf(info, shared)
	if !ok {
		t.Fatalf("%s: the stub of package shared lacks PagesHeld or its check", p)
	}
	return ht, f
}
