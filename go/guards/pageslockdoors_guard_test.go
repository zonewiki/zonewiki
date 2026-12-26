package guards

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"maps"
	"path"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// pagesLockDoors: where the page writes' lock may be taken
// (Shared.WithPagesLocked): the doors, which hand its value (PagesHeld)
// down to what writes pages: package web, and package main (this
// folder's own files). A layer below takes no lock of its own: it is
// handed the value, a parameter of each of its writes. That nothing else
// takes it is a row of namedOnly (namedonly_guard_test.go).
var pagesLockDoors = []string{"internal/web/"}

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
	"internal/mcp field mcpTool.Look": "a tool's search without the lock, set only in mcp's own tool table; web calls the function it " +
		"returns inside WithPagesLocked, and that hands ph to the layers' exported takers, which check first",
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
// panic is the builtin. A plain function has no receiver to check with, so
// it fails always: sharedtest.EveryTakerRefuses, which calls the layers'
// methods, wouldn't reach it. So a value of another wiki, or the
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
				"(panic(err) where it returns no error); a plain function: make it a method; a func value: that too, or list it in pagesHeldFuncValues with its reason", p, what)
		}
	}
	for _, key := range pagesHeldStale(pagesHeldFuncValues, seen) {
		t.Errorf("pagesHeldFuncValues lists %q, which the walk doesn't meet any more: drop it", key)
	}
	_, every := readEveryGoFile(t)
	for p, f := range every {
		if strings.HasPrefix(p, "internal/") && src.files[p] == nil && !pagesHeldCheckFree(p) && pagesHeldMentioned(p, f) {
			t.Errorf("%s names PagesHeld but isn't in the build the guard type-checks, so its takers go unread: keep PagesHeld out of it", p)
		}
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
// the files (info), package shared's PagesHeld (held) and its check
// (*Shared).CheckHeld (check).
type pagesHeldTypes struct {
	info  *types.Info
	held  types.Type
	check types.Object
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
	return pagesHeldTypes{info: info, held: held.Type(), check: check}, true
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
			if len(phs) == 0 || fn == ht.check {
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
// at recv (recv itself, or a field of it); never where recv is "" (a
// plain function, an unnamed receiver).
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
// (recv.CheckHeld, recv.Field.CheckHeld …).
func (ht pagesHeldTypes) checkOf(fun ast.Expr, recv string) bool {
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

// TestThePagesHeldCheckGuardCatchesALateCheck: the guard reports the
// shapes sharedtest.EveryTakerRefuses can't, and which no function of
// today has, so that nothing else would tell when the guard stops seeing
// them: a check after a read, two PagesHelds with one checked, a plain
// function checking through a parameter, and func values that take one.
// Each code is checked against the real package shared.
func TestThePagesHeldCheckGuardCatchesALateCheck(t *testing.T) {
	src := readTypedSource(t)
	const check = `if err := pg.CheckHeld(ph, "SaveOp"); err != nil { return err }; `
	for _, c := range []struct {
		name, code string
		want       []string
	}{
		{"after a read", `func (pg *Pages) SaveOp(ph shared.PagesHeld) error { _ = pg.Settings(); ` + check + `return nil }`, []string{"(*Pages).SaveOp"}},
		{"the first of two", `func (pg *Pages) SaveOp(ph, mine shared.PagesHeld) error { ` + check + `return pg.save(mine) }`, []string{"(*Pages).SaveOp"}},
		{"one of two, twice", `func (pg *Pages) SaveOp(ph, mine shared.PagesHeld) error { ` + check + check + `return pg.save(mine) }`, []string{"(*Pages).SaveOp"}},
		{"a plain function", `func SaveOp(pg *Pages, ph shared.PagesHeld) error { ` + check + `return nil }`, []string{"SaveOp"}},
		{"a var", `var SaveOp = (*Pages).save`, []string{"var SaveOp"}},
		{"a field", `type Op func(shared.PagesHeld) error; type ops struct { All map[string][]*Op }`, []string{"field ops.All"}},
		{"a result", `func (pg *Pages) Saver() func(shared.PagesHeld) error { return pg.save }`, []string{"result of (*Pages).Saver"}},
	} {
		f, err := parser.ParseFile(src.fset, "internal/pages/zz.go", `package pages
import "zonewiki/internal/shared"
type Pages struct{ *shared.Shared }
func (pg *Pages) save(ph shared.PagesHeld) error { return nil }
`+c.code, parser.SkipObjectResolution)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		info := &types.Info{Defs: map[*ast.Ident]types.Object{}, Uses: map[*ast.Ident]types.Object{},
			Selections: map[*ast.SelectorExpr]*types.Selection{}, Types: map[ast.Expr]types.TypeAndValue{}}
		if _, err := (&types.Config{Importer: typedSource.im}).Check("pages", src.fset, []*ast.File{f}, info); err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		ht, ok := pagesHeldTypesOf(info, src.shared)
		if !ok {
			t.Fatal("package shared's PagesHeld or (*Shared).CheckHeld wasn't found")
		}
		if _, got := pagesHeldUnchecked(ht, "internal/pages/zz.go", f, nil, nil); !slices.Equal(got, c.want) {
			t.Errorf("%s: reported %v; want %v", c.name, got, c.want)
		}
	}
	if got := pagesHeldStale(map[string]string{"var SaveOp": "met", "var Gone": "not met"}, map[string]bool{"var SaveOp": true}); !slices.Equal(got, []string{"var Gone"}) {
		t.Errorf("listed and not met: %v; want var Gone alone", got)
	}
}
