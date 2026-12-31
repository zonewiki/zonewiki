package guards

import (
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
	"maps"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// The doors (web, mcp, main, wikitest) may use of package access what a mark
// opens, //zone:door in the doc comment of a name at its top or of a method
// or field of one of its types (doorsRules' row; zonemarks_guard_test.go
// reads them). Every other exported name is the wiki's own layers' alone
// (accessClosed), a new one too until it is marked: they are access's inner
// questions and steps (SettingsUnder, SeesIn, TakeSpaces …), which the wiki's
// own operations wrap, and a door that asked one would ask a raw question an
// operation answers with what it checks beside. Nothing is marked that a
// door doesn't need. A door reads the variables among them and never assigns
// one (accessVarReads).

// accessLayerFolders: access and the layers above it, which may ask it
// anything, and accesstest, their tests' helpers, which only they import.
var accessLayerFolders = append(slices.DeleteFunc(slices.Clone(storeLayerFolders),
	func(dir string) bool { return dir == "internal/store" }), "internal/access/accesstest")

// TestOnlyTheWikiAsksTheAccessLayer: no package of go/ but go/internal/wiki
// (with its layers content, search, news and spaces) and go/internal/access
// (their tests, internal/wiki/wikitest, web, mcp, main and the rest, test
// files included) uses a method or field of package access's types that no
// mark opens (accessClosed), or the wiki's forwarder of a name at its top
// that none does; the names at the top themselves are TestOnlyTheWikiMakes'.
// Each package is type-checked with its tests against readTypedSource's
// packages, and a use is matched by the object it names, so
// wk.Access.SeesIn, or search's sr.SeesIn promoted through its Content's
// Shared, counts and a name of the web's own spelled the same doesn't; an interface method of the package's own named as one of Access's
// counts too, since a *wiki.Wiki held as that interface would answer it.
// Of the wiki's layers (content, shared, pages, tasks, search, news,
// spaces) and their tests, only shared names access.NewAccess
// (accessMaker): a second Access would have a task store of its own.
// What it doesn't see: a call by reflection (MethodByName), an interface
// declared in a file not built on linux (checkLayerFolderWithTests skips one
// that imports nothing of Zonewiki's), in package wiki or in the standard
// library, an interface naming a method of OwnerHeld or PastSeer, and a
// name moved out of package access, which its new package's guard holds, if
// it has one. And no
// package but access itself, the wiki and its layers included, names a
// variable of package access's top other than as an argument of errors.Is
// or as accessVarReads lists (a regexp's match, an entry read, a refusal
// returned, each where it is used today), parentheses looked through:
// access.NewFromRE decides what a private place's link makes,
// access.ErrNoGrant is what its grants' check returns, and the doors name
// them since Wiki holds its Access as a field (they had the wiki's copies
// before, of the same pointers). errors.Is is told by the function it
// names, in the wiki's tests (untyped) by a file that imports errors by its
// own name and names errors no other way (accessErrorsIsIn). Not seen: a
// change through reflection or unsafe, by errors.Is's err (an Is method of
// its own is handed the variable: access's errors have no field it could
// set).
func TestOnlyTheWikiAsksTheAccessLayer(t *testing.T) {
	im := testedImporter(t)
	closed := accessClosed(t, im, doorsRuleOf(t, "internal/access"))
	denied := accessDenied(t, im.pkgs["zonewiki/internal/wiki"], closed)
	deniedMethods := map[string]bool{}
	for name := range closed {
		if typ, member, ok := strings.Cut(name, "."); ok && typ == "Access" {
			deniedMethods[member] = true
		}
	}
	found, named, uses, varUses := map[string][]string{}, map[string][]string{}, 0, 0
	newAccess, made := im.pkgs["zonewiki/internal/access"].Scope().Lookup("NewAccess"), []string(nil)
	if newAccess == nil {
		t.Fatal("package access declares no NewAccess: the guard can't tell who makes an Access")
	}
	var checked []string
	for _, dir := range goFolders(t) {
		// internal/search: a layer of the wiki's own, as content is (Wiki
		// holds it as a field): which places' docs an asker finds is its index's.
		// internal/news: the same (Wiki holds it as a field): who reads a page,
		// asked for each person it tells. internal/spaces: the same (Wiki
		// holds it as a field): it asks the access layer for every operation.
		if dir == "internal/access" {
			continue
		}
		if dir == "internal/wiki" { // its tests import wikitest, which imports it: read apart (accessVarUsesInTheWiki)
			varUses += accessVarUsesInTheWiki(t, im.pkgs["zonewiki/internal/access"], named)
			continue
		}
		if slices.Contains(accessLayerFolders, dir) { // access and the wiki are above
			folder := readTestedFolder(t, dir, "faultpoints") // content's and the wiki's fault points' tests too
			varUses += accessVarUses(im.s.fset, folder.files, dir, accessObjOf(folder.info), named)
			if dir != accessMaker {
				accessMadeIn(im.s.fset, folder.info, newAccess, &made)
			}
			continue
		}
		folder := readTestedFolder(t, dir)
		info := folder.info
		varUses += accessVarUses(im.s.fset, folder.files, dir, accessObjOf(info), named)
		checked, uses = append(checked, dir), uses+len(info.Uses)
		// An interface of the package's own with a method named as one of
		// Access's would let it ask that method through a *wiki.Wiki held
		// as the interface, which info.Uses sees as the interface's method.
		for id, obj := range info.Defs {
			if f, ok := obj.(*types.Func); ok && deniedMethods[f.Name()] {
				if sig := f.Type().(*types.Signature); sig.Recv() != nil && types.IsInterface(sig.Recv().Type()) {
					at := im.s.fset.Position(id.Pos())
					name := "an interface's " + f.Name()
					found[name] = append(found[name], fmt.Sprintf("%s:%d", at.Filename, at.Line))
				}
			}
		}
		for id, obj := range info.Uses {
			if f, ok := obj.(*types.Func); ok {
				obj = f.Origin()
			}
			if name, ok := denied[obj]; ok {
				at := im.s.fset.Position(id.Pos())
				found[name] = append(found[name], fmt.Sprintf("%s:%d", at.Filename, at.Line))
			}
		}
	}
	for _, dir := range []string{".", "internal/web", "internal/mcp", "internal/wiki/wikitest"} {
		if !slices.Contains(checked, dir) {
			t.Fatalf("%s wasn't checked: the guard would pass whatever it says", dir)
		}
	}
	if uses == 0 {
		t.Fatal("no name was found used in the packages checked: the guard would pass whatever the source says")
	}
	if varUses == 0 {
		t.Fatal("no variable of package access was seen named in the packages checked: the guard would pass whatever they do with one")
	}
	for _, name := range slices.Sorted(maps.Keys(found)) {
		slices.Sort(found[name])
		t.Errorf("%s is used outside the wiki (%s): it is the access layer's, which only the wiki's own layers ask. "+
			"Call the wiki's operation that asks it instead; only if a door needs it, write //zone:door as the last line of its "+
			"doc comment, which says why (a method or field: where its own type declares it, a type on the members of access's "+
			"row in doorsRules).", name, strings.Join(found[name], ", "))
	}
	if len(made) > 0 {
		slices.Sort(made)
		t.Errorf("access.NewAccess is named in a layer of the wiki (%s): only %s makes the wiki's one Access (the "+
			"one its Shared embeds), and a second would have its own task store and codes beside it. Use the Access the layer holds.",
			strings.Join(made, ", "), accessMaker)
	}
	for _, name := range slices.Sorted(maps.Keys(named)) {
		slices.Sort(named[name])
		t.Errorf("%s is named outside package access other than as accessVarReads lets its folder (%s): it is access's own, "+
			"which its decisions read; read it only so (or list a new read-only form with why), and never change it.", name, strings.Join(named[name], ", "))
	}
}

// accessMaker: the one layer of the wiki that names access.NewAccess
// (shared.New makes the Access its Shared embeds, which the wiki holds as
// wk.Access). Beside it only access itself and the wiki (its code, and
// accessstruct_test.go, which checks NewAccess refuses a nil hook) name
// it, and the doors are refused it as every name without a mark.
const accessMaker = "internal/shared"

// accessMadeIn: appends to made the place of each use of newAccess in info.
func accessMadeIn(fset *token.FileSet, info *types.Info, newAccess types.Object, made *[]string) {
	for id, obj := range info.Uses {
		if obj == newAccess {
			at := fset.Position(id.Pos())
			*made = append(*made, fmt.Sprintf("%s:%d", at.Filename, at.Line))
		}
	}
}

// accessVarReads: the only ways a variable of package access's top may be
// named outside access (TestOnlyTheWikiAsksTheAccessLayer), each with the
// folders that may (nil: any): "X.M" the variable as the receiver of a call
// of its method M; "X[]" an entry of the map X, whose entries are of a
// basic type, read: not on an assignment's left, ++ or --, a range's key or
// value, a unary operator's operand; "X return" the variable as one of a
// return's results. Parentheses are looked through on every side, so
// (access.GuideFiles[k]) = true is the write it is. Every other appearance
// is reported, whatever it does: taken into a local, passed, converted,
// its address taken or dereferenced, deleted from, ranged over, an index of
// another, a method value, any other method; so a way to change access's
// own variables (*access.NewFromRE = …, access.NewFromRE.Longest(),
// delete(access.GuideFiles, …)) can't pass unlisted. errors.Is(err,
// access.ErrX) reads a variable anywhere.
var accessVarReads = map[string][]string{
	// A regexp's read-only matches: the web's ?from= of a new page's link
	// (viewpage.go).
	"NewFromRE.MatchString": nil,
	// An entry read (not written) of the guides' names: pages' guide
	// names, spaces' share of a folder's guides.
	"GuideFiles[]": {"internal/pages", "internal/spaces"},
	// The refusal returned: OpenShare's one answer for all a share link
	// doesn't show, the same FindShare gives (pages' openshare.go), and its
	// door's where the link ended meanwhile (web's shareweb.go).
	"ErrNoShare return": {"internal/pages", "internal/web"},
}

// accessVarUses: adds to found, under "access.X", each place where a file of
// dir among files names a variable X of package access's top other than as
// accessVarReads lets dir; obj answers the object an identifier or a
// selector names (nil for none). It answers how many such names it read, so
// that a guard that reads none fails.
func accessVarUses(fset *token.FileSet, files map[string]*ast.File, dir string, obj func(ast.Expr) types.Object, found map[string][]string) int {
	allowed := func(form string) bool {
		dirs, ok := accessVarReads[form]
		return ok && (dirs == nil || slices.Contains(dirs, dir))
	}
	// read: whether v, named by e, is read as listed. Parentheses are looked
	// through on every side: parent is the nearest node above e that is no
	// ParenExpr and grand the nearest above parent, and e and p stand for
	// what they hold as their child, parentheses included, so a write
	// spelled (access.GuideFiles[k]) = true is the write it is.
	read := func(v *types.Var, e ast.Expr, parent ast.Node, p ast.Expr, grand ast.Node) bool {
		switch par := parent.(type) {
		case *ast.CallExpr:
			f, _ := obj(ast.Unparen(par.Fun)).(*types.Func)
			return slices.Contains(par.Args, e) && f != nil && f.Pkg() != nil && f.Pkg().Path() == "errors" && f.Name() == "Is"
		case *ast.SelectorExpr:
			call, ok := grand.(*ast.CallExpr)
			return ok && call.Fun == p && allowed(v.Name()+"."+par.Sel.Name)
		case *ast.IndexExpr:
			// An entry of a map of a basic type is a value no one can
			// change but by writing the entry: a map of anything else, or
			// a slice (whose entry has an address), isn't read so.
			if m, ok := v.Type().Underlying().(*types.Map); !ok {
				return false
			} else if _, ok := m.Elem().Underlying().(*types.Basic); !ok {
				return false
			}
			switch g := grand.(type) {
			case *ast.AssignStmt:
				if slices.Contains(g.Lhs, p) {
					return false
				}
			case *ast.IncDecStmt, *ast.UnaryExpr:
				return false
			case *ast.RangeStmt:
				if g.Key == p || g.Value == p {
					return false
				}
			}
			return allowed(v.Name() + "[]")
		case *ast.ReturnStmt:
			return allowed(v.Name() + " return")
		}
		return false
	}
	seen := 0
	for name, f := range files {
		if path.Dir(filepath.ToSlash(name)) != dir {
			continue
		}
		var stack []ast.Node
		ast.Inspect(f, func(n ast.Node) bool {
			if n == nil {
				stack = stack[:len(stack)-1]
				return false
			}
			if e, ok := n.(ast.Expr); ok {
				if v, ok := obj(e).(*types.Var); ok && v.Pkg() != nil && v.Pkg().Path() == "zonewiki/internal/access" && v.Parent() == v.Pkg().Scope() {
					seen++
					// Up from e past its parentheses to parent, then from
					// parent past its own to grand.
					i, child := len(stack)-1, e
					for ; i >= 0; i-- {
						if _, ok := stack[i].(*ast.ParenExpr); !ok {
							break
						}
						child = stack[i].(ast.Expr)
					}
					var parent, grand ast.Node
					var p ast.Expr
					if i >= 0 {
						parent, p = stack[i], nil
						if pe, ok := parent.(ast.Expr); ok {
							p = pe
						}
						for i--; i >= 0; i-- {
							if _, ok := stack[i].(*ast.ParenExpr); !ok {
								break
							}
							p = stack[i].(ast.Expr)
						}
						if i >= 0 {
							grand = stack[i]
						}
					}
					if !read(v, child, parent, p, grand) {
						at := fset.Position(e.Pos())
						found["access."+v.Name()] = append(found["access."+v.Name()], fmt.Sprintf("%s:%d", at.Filename, at.Line))
					}
					return false
				}
			}
			stack = append(stack, n)
			return true
		})
	}
	return seen
}

// accessObjOf: obj for accessVarUses by info, the type-checked uses: what
// an identifier, or a selector's name, names.
func accessObjOf(info *types.Info) func(ast.Expr) types.Object {
	return func(e ast.Expr) types.Object {
		if sel, ok := e.(*ast.SelectorExpr); ok {
			e = sel.Sel
		}
		if id, ok := e.(*ast.Ident); ok {
			return info.Uses[id]
		}
		return nil
	}
}

// accessVarUsesInTheWiki: accessVarUses for the wiki (go/internal/wiki),
// whose tests can't be type-checked beside the packages read once
// (doorsNamedInTheWiki): its code by readTypedSource's uses, its tests by
// each selector X on their import of package access (its variable X) and
// errors.Is where accessErrorsIsIn finds it the package's. An import of
// either under another name is reported.
func accessVarUsesInTheWiki(t *testing.T, access *types.Package, found map[string][]string) int {
	t.Helper()
	s := readTypedSource(t)
	seen := accessVarUses(s.fset, s.files, "internal/wiki", accessObjOf(s.info), found)
	tests, err := globGo("internal/wiki/*_test.go")
	if err != nil || len(tests) == 0 {
		t.Fatalf("the wiki's tests weren't found (%v): the guard would pass whatever they name", err)
	}
	fset, files := token.NewFileSet(), map[string]*ast.File{}
	isErrorsIs := map[*ast.SelectorExpr]bool{}
	for _, file := range tests {
		f, err := parseGo(fset, file, 0)
		if err != nil {
			t.Fatalf("%s: %v: the guard can't tell what it names", file, err)
		}
		files[file] = f
		importsErrors := false
		for _, imp := range f.Imports {
			if (imp.Path.Value == strconv.Quote(access.Path()) || imp.Path.Value == `"errors"`) && imp.Name != nil {
				t.Errorf("%s imports %s as %s, so the guard can't tell its names: import it by its own name.", file, imp.Path.Value, imp.Name.Name)
			}
			importsErrors = importsErrors || imp.Path.Value == `"errors"` && imp.Name == nil
		}
		for sel, ok := range accessErrorsIsIn(f) {
			isErrorsIs[sel] = ok && importsErrors
		}
	}
	errorsIs := types.NewFunc(token.NoPos, types.NewPackage("errors", "errors"), "Is", nil)
	return seen + accessVarUses(fset, files, "internal/wiki", func(e ast.Expr) types.Object {
		if sel, ok := e.(*ast.SelectorExpr); ok {
			if x, ok := sel.X.(*ast.Ident); ok && x.Name == "access" {
				return access.Scope().Lookup(sel.Sel.Name)
			} else if isErrorsIs[sel] {
				return errorsIs
			}
		}
		return nil
	}, found)
}

// accessErrorsIsIn: each selector errors.Is of f, untyped, with whether it
// is the package's: so only when f names errors nowhere but as a
// selector's package (a declaration of its own, a parameter, a field, a
// key, x.errors all name it so), since a package's name can be used no
// other way. A file that also imports errors by that name (the caller's
// part) keeps the package from declaring errors in any of its files: Go
// refuses a name declared in a file's block and its package's both.
func accessErrorsIsIn(f *ast.File) map[*ast.SelectorExpr]bool {
	sels, asPackage, other := map[*ast.SelectorExpr]bool{}, map[*ast.Ident]bool{}, false
	ast.Inspect(f, func(n ast.Node) bool {
		if sel, ok := n.(*ast.SelectorExpr); ok {
			if x, ok := sel.X.(*ast.Ident); ok && x.Name == "errors" {
				asPackage[x] = true
				if sel.Sel.Name == "Is" {
					sels[sel] = true
				}
			}
		}
		return true
	})
	ast.Inspect(f, func(n ast.Node) bool {
		if id, ok := n.(*ast.Ident); ok && id.Name == "errors" && !asPackage[id] {
			other = true
		}
		return true
	})
	for sel := range sels {
		sels[sel] = !other
	}
	return sels
}

// accessDenied: what accessClosed's names declare, to the name, for the uses
// this guard looks for: each method and field, and of a name at the top
// what package wiki declares under it (an alias of the type, a function,
// variable or constant forwarding it), which a door would name instead.
func accessDenied(t *testing.T, wiki *types.Package, closed map[string]types.Object) map[types.Object]string {
	t.Helper()
	if wiki == nil {
		t.Fatal("package wiki wasn't read: the guard would pass whatever it forwards")
	}
	denied := map[types.Object]string{}
	for _, name := range slices.Sorted(maps.Keys(closed)) {
		if strings.Contains(name, ".") {
			denied[closed[name]] = name
		} else if forward := wiki.Scope().Lookup(name); forward != nil {
			// A forwarder is found by its name: one under another name in wiki
			// (none today) would go unseen; give it the access name.
			denied[forward] = "wiki." + name + " (forwarding access." + name + ")"
		}
	}
	return denied
}

// accessClosed: the exported names of package access (accessExported) that
// only the wiki's own layers use, each with what it declares: all but those
// rule's marks open. A method or field is open by the mark where its own
// type declares it, whichever type it is asked of (Grant.ReadOnly by
// Less.ReadOnly's).
func accessClosed(t *testing.T, im *internalImporter, rule doorsRule) map[string]types.Object {
	t.Helper()
	access, members := im.pkgs["zonewiki/"+rule.dir], membersOf(t, im, rule)
	closed := map[string]types.Object{}
	for name := range accessExported(access) {
		typ, member, isMember := strings.Cut(name, ".")
		obj, marked := access.Scope().Lookup(typ), name
		if isMember {
			obj, _, _ = types.LookupFieldOrMethod(obj.Type(), true, access, member)
			marked = members[obj]
		}
		if obj == nil || obj.Pkg() != access {
			t.Fatalf("package access exports %s, and another field or method of the name hides it: the guard can't tell its uses", name)
		}
		if !slices.Contains(rule.forDoors, marked) {
			closed[name] = obj
		}
	}
	return closed
}

// accessExported: each exported name at package access's top, and each
// exported method and field of its types, as "Type.Member".
func accessExported(access *types.Package) map[string]bool {
	exported := map[string]bool{}
	for _, name := range access.Scope().Names() {
		if ast.IsExported(name) {
			exported[name] = true
		}
		named, ok := access.Scope().Lookup(name).(*types.TypeName)
		if !ok || named.IsAlias() {
			continue
		}
		// Every method package access declares that a value of the type
		// answers, promoted from an embedded type at any depth too (a method
		// of an unexported type embedded in Access is wk.X as much as one of
		// Access's own); the store's promoted ones are package store's, which
		// TestTheStoreIsReachedThroughTheWiki holds.
		var recv types.Type = types.NewPointer(named.Type())
		if types.IsInterface(named.Type()) {
			recv = named.Type()
		}
		for sel := range types.NewMethodSet(recv).Methods() {
			if m := sel.Obj(); m.Exported() && m.Pkg() == access {
				exported[name+"."+m.Name()] = true
			}
		}
		// Every exported field, promoted from a struct embedded at any depth
		// too (a type of access's, an alias of an anonymous struct, a pointer
		// to either, an instance of a generic one): a field the doors are
		// handed is read or called as v.X as much as a method is. The store's
		// promoted ones are package store's, as above.
		for _, field := range accessFieldsOf(named.Type(), access, map[*types.Struct]bool{}) {
			exported[name+"."+field] = true
		}
	}
	return exported
}

// accessFieldsOf: the names of the exported fields of typ's struct (none
// if it is no struct), and of those of each struct embedded in it at any
// depth, looked at by its structure (types.Unalias, pointer, Underlying)
// rather than its spelling, so that no way of embedding one hides it; one
// of a named type of another package is that package's, and left out.
func accessFieldsOf(typ types.Type, access *types.Package, seen map[*types.Struct]bool) []string {
	typ = types.Unalias(typ)
	if p, ok := typ.Underlying().(*types.Pointer); ok {
		typ = types.Unalias(p.Elem())
	}
	if n, ok := typ.(*types.Named); ok && n.Obj().Pkg() != access {
		return nil
	}
	st, ok := typ.Underlying().(*types.Struct)
	if !ok || seen[st] {
		return nil
	}
	seen[st] = true
	var names []string
	for f := range st.Fields() {
		if f.Exported() {
			names = append(names, f.Name())
		}
		if f.Embedded() {
			names = append(names, accessFieldsOf(f.Type(), access, seen)...)
		}
	}
	return names
}
