package main

import (
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
	"maps"
	"path"
	"slices"
	"testing"
)

// TestSearchShadowsNothingOfContent: no name of Search's own (its fields,
// its methods, and Search itself) is a field or method of content.Content,
// of the store's or of the access layer's, which Content embeds. Search
// embeds Content, so its names sit one level above theirs: a Search method
// named like one of theirs (CanSee, Finds, Settings) would take its place
// for every sr.X in search's code, and for a door's wk.Search.X, without a
// word from the compiler. The wiki holds Search as a named field, so from
// Wiki the compiler keeps it apart from Content (wk.Retrieve doesn't
// compile).
func TestSearchShadowsNothingOfContent(t *testing.T) {
	s, _ := readTypedSource(t)
	search, _ := s.search.Scope().Lookup("Search").(*types.TypeName)
	content, _ := s.content.Scope().Lookup("Content").(*types.TypeName)
	if search == nil || content == nil {
		t.Fatal("search.Search or content.Content isn't there: the guard would pass whatever they declare.")
	}
	in := types.NewPointer(content.Type())
	if obj, _, _ := types.LookupFieldOrMethod(in, true, s.wiki, "CanSee"); obj == nil {
		t.Fatal("content.Content's promoted CanSee isn't found: the guard would find no shadow.")
	}
	names := searchOwnNames(search.Type().(*types.Named))
	if len(names) < 50 {
		t.Fatalf("Search has %d names of its own, fewer than its 10 fields and 45 methods: the guard reads the wrong type.", len(names))
	}
	for _, name := range names {
		if obj, index, _ := types.LookupFieldOrMethod(in, true, s.wiki, name); obj != nil || index != nil {
			t.Errorf("Search.%s: content.Content has a field or method of that name (%v), so one shadows the other in search's code. Rename Search's.", name, obj)
		}
	}
}

// TestNewsShadowsNothingBelow: no name of News's own (its fields, its
// methods, and News itself) is a field or method of content.Content, or of
// the store's or the access layer's, which Content embeds. News embeds
// Content, so its names sit one level above theirs: a News method named
// like one of theirs (CanSee, Settings) would take its place for every
// nw.X in news' code without a word from the compiler. The wiki holds News
// as a named field, so from Wiki the compiler keeps them apart
// (wk.News.X; wk.Tellables doesn't compile).
func TestNewsShadowsNothingBelow(t *testing.T) {
	s, _ := readTypedSource(t)
	news, _ := s.news.Scope().Lookup("News").(*types.TypeName)
	content, _ := s.content.Scope().Lookup("Content").(*types.TypeName)
	if news == nil || content == nil {
		t.Fatal("news.News or content.Content isn't there: the guard would pass whatever they declare.")
	}
	below := types.NewPointer(content.Type())
	if obj, _, _ := types.LookupFieldOrMethod(below, true, s.news, "CanSee"); obj == nil {
		t.Fatal("content.Content's promoted CanSee isn't found: the guard would find no shadow.")
	}
	names := searchOwnNames(news.Type().(*types.Named))
	if len(names) < 50 {
		t.Fatalf("News has %d names of its own, fewer than its 5 fields and 45 methods: the guard reads the wrong type.", len(names))
	}
	for _, name := range names {
		if obj, index, _ := types.LookupFieldOrMethod(below, true, s.news, name); obj != nil || index != nil {
			t.Errorf("News.%s: content.Content has a field or method of that name (%v), so one shadows the other in news' code. Rename News's.", name, obj)
		}
	}
}

// TestSpacesShadowsNothingBelow: no name of Spaces' own (its fields, its
// methods, and Spaces itself) is a field or method of content.Content, or
// of the store's or the access layer's, which Content embeds. Spaces
// embeds Content, so its names sit one level above theirs: a Spaces method
// named like one of theirs (CanSee, Settings) would take its place for
// every sps.X in spaces' code without a word from the compiler. The wiki
// holds Spaces as a named field, so from Wiki the compiler keeps them
// apart (wk.Spaces.X; wk.EndSpaceOp doesn't compile).
func TestSpacesShadowsNothingBelow(t *testing.T) {
	s, _ := readTypedSource(t)
	spaces, _ := s.spaces.Scope().Lookup("Spaces").(*types.TypeName)
	content, _ := s.content.Scope().Lookup("Content").(*types.TypeName)
	if spaces == nil || content == nil {
		t.Fatal("spaces.Spaces or content.Content isn't there: the guard would pass whatever they declare.")
	}
	below := types.NewPointer(content.Type())
	if obj, _, _ := types.LookupFieldOrMethod(below, true, s.spaces, "CanSee"); obj == nil {
		t.Fatal("content.Content's promoted CanSee isn't found: the guard would find no shadow.")
	}
	names := searchOwnNames(spaces.Type().(*types.Named))
	if len(names) < 160 {
		t.Fatalf("Spaces has %d names of its own, fewer than its 8 fields and 159 methods: the guard reads the wrong type.", len(names))
	}
	for _, name := range names {
		if obj, index, _ := types.LookupFieldOrMethod(below, true, s.spaces, name); obj != nil || index != nil {
			t.Errorf("Spaces.%s: content.Content has a field or method of that name (%v), so one shadows the other in spaces' code. Rename Spaces'.", name, obj)
		}
	}
}

// searchOwnNames: the names Search (or News, or Spaces) declares itself: its own, its
// fields' but the embedded Content's, and its methods'.
func searchOwnNames(named *types.Named) []string {
	names := []string{named.Obj().Name()}
	st := named.Underlying().(*types.Struct)
	for i := range st.NumFields() {
		if f := st.Field(i); !f.Embedded() {
			names = append(names, f.Name())
		}
	}
	for i := range named.NumMethods() {
		names = append(names, named.Method(i).Name())
	}
	return names
}

// wikiLayerTypes: the types of the wiki's layers, as Wiki holds them in
// its pointer fields (read from wiki.Wiki by TestEachLayerHasOneSpelling,
// which fails if they aren't these).
var wikiLayerTypes = []string{"access.Access", "content.Content", "news.News", "pages.Pages", "search.Search",
	"shared.Shared", "spaces.Spaces", "store.Store", "tasks.Tasks"}

// TestEachLayerHasOneSpelling: outside the nine layer packages (the wiki's
// own code but its tests, and every other folder of go/ with its tests),
// each layer is spelled one way, as the wiki's field: a selection on a
// value of a layer's type (wikiLayerTypes, pointer or not) neither goes
// through a layer that type embeds (wk.Shared.CanSee is wk.Access.CanSee,
// wk.Content.TaskListsFor wk.Tasks.TaskListsFor, wk.Access.Settings
// wk.Store.Settings) nor selects one (wk.Content.Shared is wk.Shared). By
// the receiver's type, not the chain, so cn := wk.Content; cn.PageText
// counts too. In the same walk, no code there writes what assemble set
// (TestEveryLayerHoldsTheOneStore): a layer field of Wiki or a whole
// wiki.Wiki as an assignment's or a range's target, ++/--, or behind &
// (wk.Access = nil, *wk = …, &wk.Store); no door makes a wiki.Wiki{} (a
// wiki of nil or mixed layers whose methods would still run); and none
// copies a wiki or a layer (cp := *wk.Store: its locks' state copied, its
// maps shared, so writes through &cp would run unlocked against the
// wiki's), nor holds a wiki.Wiki by value (var w wiki.Wiki, new(wiki.Wiki),
// a field or an embedding of one: a zero wiki, nil layers). Not seen: a
// write the walk can't tell by its spelling, through a type parameter
// (func reset[T any](p *T) { var z T; *p = z }; reset(sv.wk)) or a copy
// through one (func cp[T any](p *T) T { return *p }; cp(sv.wk.Store)), reflection
// or a decoder (json.Unmarshal(b, sv.wk)); nor a zero wiki that no
// declaration or literal names: make([]wiki.Wiki, 1)[0], a chan of one, a
// named slice or a generic box holding one, new(T) with T = wiki.Wiki.
// Each takes deliberate code.
// Only assemble, which makes the layers, is exempt. The wiki's
// tests aren't read: theirs compare wk.Search.Content == wk.Content on
// purpose. Files built only with a tag (sqlitestore, faultpoints) aren't
// type-checked, so not read here (TestOnlyTheWikiMakesTheStore reads their
// store.X as written).
func TestEachLayerHasOneSpelling(t *testing.T) {
	s, _ := readTypedSource(t)
	shared := typedSource.im
	im := &internalImporter{t: t, pkgs: maps.Clone(shared.pkgs), std: shared.std,
		s: &source{fset: shared.s.fset, files: map[string]*ast.File{}, info: &types.Info{}}}
	wikiName, _ := s.wiki.Scope().Lookup("Wiki").(*types.TypeName)
	if wikiName == nil {
		t.Fatal("wiki.Wiki wasn't found: the guard would pass whatever the source says")
	}
	wikiType := wikiName.Type()
	fieldOf := map[*types.Named]string{} // a layer's type: Wiki's field that holds it
	layerField := map[types.Object]bool{}
	var names []string
	if st, ok := wikiType.Underlying().(*types.Struct); ok {
		for i := range st.NumFields() {
			if p, ok := st.Field(i).Type().(*types.Pointer); ok {
				if n, ok := p.Elem().(*types.Named); ok && n.Obj().Pkg() != nil {
					fieldOf[n], layerField[st.Field(i)] = st.Field(i).Name(), true
					names = append(names, n.Obj().Pkg().Name()+"."+n.Obj().Name())
				}
			}
		}
	}
	if slices.Sort(names); !slices.Equal(names, wikiLayerTypes) {
		t.Fatalf("wiki.Wiki's pointer fields are of %v, not of wikiLayerTypes' %v: the guard would miss a layer. "+
			"Correct the list (and this guard, if a layer isn't a pointer any more).", names, wikiLayerTypes)
	}
	layerOf := func(typ types.Type) *types.Named {
		if p, ok := typ.(*types.Pointer); ok {
			typ = p.Elem()
		}
		if n, ok := typ.(*types.Named); ok && fieldOf[n] != "" {
			return n
		}
		return nil
	}
	// holdsWiki: whether a value of typ holds a wiki.Wiki itself, not
	// behind a pointer (in an array, a slice, a map or a struct written out;
	// a named struct of a door's is reported at its field).
	var holdsWiki func(typ types.Type) bool
	holdsWiki = func(typ types.Type) bool {
		switch t := typ.(type) {
		case nil:
			return false
		case *types.Named, *types.Alias:
			return types.Identical(typ, wikiType)
		case *types.Array:
			return holdsWiki(t.Elem())
		case *types.Slice:
			return holdsWiki(t.Elem())
		case *types.Map:
			return holdsWiki(t.Key()) || holdsWiki(t.Elem())
		case *types.Struct:
			for i := range t.NumFields() {
				if holdsWiki(t.Field(i).Type()) {
					return true
				}
			}
		}
		return false
	}
	found := map[string]bool{}
	selections, fieldSelections := 0, 0
	var checked []string // the folders a file was read of
	walk := func(name string, f *ast.File, info *types.Info, inWiki bool) {
		if !slices.Contains(checked, path.Dir(name)) {
			checked = append(checked, path.Dir(name))
		}
		typeOf := func(e ast.Expr) types.Type {
			if tv, ok := info.Types[e]; ok && tv.IsValue() {
				return tv.Type
			}
			if id, ok := e.(*ast.Ident); ok {
				if v, ok := info.Defs[id].(*types.Var); ok {
					return v.Type()
				}
			}
			return nil
		}
		report := func(n ast.Node, format string, args ...any) {
			at := im.s.fset.Position(n.Pos())
			found[fmt.Sprintf("%s:%d: ", name, at.Line)+fmt.Sprintf(format, args...)] = true
		}
		target := func(e ast.Expr, what string) {
			e = ast.Unparen(e)
			if sel, ok := e.(*ast.SelectorExpr); ok && info.Selections[sel] != nil && layerField[info.Selections[sel].Obj()] {
				report(e, "%s is a layer field of the wiki (%s): only assemble sets the layers.", types.ExprString(e), what)
			} else if typ := typeOf(e); typ != nil && types.Identical(typ, wikiType) {
				report(e, "%s is a whole wiki.Wiki (%s): a wiki is made by NewWiki or NewWikiIn and handed on as a pointer.", types.ExprString(e), what)
			}
		}
		var stack []ast.Node
		ast.Inspect(f, func(n ast.Node) bool {
			if n == nil {
				stack = stack[:len(stack)-1]
				return false
			}
			if fn, ok := n.(*ast.FuncDecl); ok && inWiki && fn.Name.Name == "assemble" && fn.Recv != nil {
				return false // the one place that sets the layers, each spelled as it is made
			}
			var parent ast.Node
			for i := len(stack) - 1; i >= 0; i-- {
				if _, ok := stack[i].(*ast.ParenExpr); !ok {
					parent = stack[i]
					break
				}
			}
			stack = append(stack, n)
			switch n := n.(type) {
			case *ast.SelectorExpr:
				sel := info.Selections[n]
				if sel == nil {
					break
				}
				if layerField[sel.Obj()] {
					fieldSelections++
				}
				if layerOf(sel.Recv()) == nil {
					break
				}
				selections++
				typ, last := sel.Recv(), ""
				for i, idx := range sel.Index() {
					if i == len(sel.Index())-1 && sel.Kind() != types.FieldVal {
						break
					}
					if p, ok := typ.(*types.Pointer); ok {
						typ = p.Elem()
					}
					st, ok := typ.Underlying().(*types.Struct)
					if !ok {
						break
					}
					field := st.Field(idx)
					if l := layerOf(field.Type()); field.Embedded() && l != nil {
						last = fieldOf[l]
					}
					typ = field.Type()
				}
				if last == "" {
					break
				}
				spell := "wk." + last
				if !(sel.Kind() == types.FieldVal && sel.Obj().Name() == last && layerOf(sel.Obj().Type()) != nil) {
					spell += "." + n.Sel.Name
				}
				report(n, "%s reaches a layer through another that embeds it: spell it %s, as the wiki's own field.",
					types.ExprString(n), spell)
			case *ast.AssignStmt:
				for _, lhs := range n.Lhs {
					target(lhs, "an assignment's target")
				}
			case *ast.RangeStmt:
				for _, e := range []ast.Expr{n.Key, n.Value} {
					if e != nil {
						target(e, "a range's target")
					}
				}
			case *ast.IncDecStmt:
				target(n.X, "++ or --")
			case *ast.UnaryExpr:
				if _, lit := ast.Unparen(n.X).(*ast.CompositeLit); n.Op == token.AND && !lit {
					target(n.X, "its address taken")
				}
			case *ast.CompositeLit:
				// By its type, so an elided {…} of a []*wiki.Wiki, typed *wiki.Wiki, counts too.
				typ := typeOf(n)
				if p, ok := typ.(*types.Pointer); ok {
					typ = p.Elem()
				}
				if !inWiki && typ != nil && types.Identical(typ, wikiType) {
					report(n, "a wiki.Wiki is made outside package wiki: make one with NewWiki or NewWikiIn (wikitest.New), which assemble its layers.")
				}
			case *ast.CallExpr:
				fun, _ := ast.Unparen(n.Fun).(*ast.Ident)
				if b, ok := info.Uses[fun].(*types.Builtin); ok && !inWiki && b.Name() == "new" && len(n.Args) == 1 &&
					holdsWiki(info.Types[n.Args[0]].Type) {
					report(n, "new(…) makes a wiki.Wiki outside package wiki: make one with NewWiki or NewWikiIn (wikitest.New), which assemble its layers.")
				}
			case *ast.Ident:
				if v, ok := info.Defs[n].(*types.Var); ok && !inWiki && holdsWiki(v.Type()) {
					report(n, "%s holds a wiki.Wiki by value (a variable, parameter or field, embedded too), made zero outside "+
						"package wiki: hold a *wiki.Wiki from NewWiki or NewWikiIn (wikitest.New).", n.Name)
				}
			case *ast.StarExpr:
				typ, _ := typeOf(n.X).(*types.Pointer)
				if sel, ok := parent.(*ast.SelectorExpr); typ == nil || ok && ast.Unparen(sel.X) == n {
					break
				}
				if u, ok := parent.(*ast.UnaryExpr); ok && u.Op == token.AND {
					break
				}
				if layerOf(typ) != nil || types.Identical(typ.Elem(), wikiType) {
					report(n, "%s copies a layer or the wiki out of its pointer (its locks' state with it, its maps shared): "+
						"use the pointer, which every layer holds.", types.ExprString(n))
				}
			}
			return true
		})
	}
	for name, f := range s.files {
		if path.Dir(name) == "internal/wiki" {
			walk(name, f, s.info, true)
		}
	}
	for _, dir := range goFolders(t) {
		if slices.Contains(storeLayerFolders, dir) {
			continue
		}
		info := checkLayerFolderWithTests(t, im, dir)
		for name, f := range im.s.files {
			if path.Dir(name) == dir {
				walk(name, f, info, false)
			}
		}
	}
	for _, dir := range []string{".", "internal/web", "internal/mcp", "internal/wiki", "internal/wiki/wikitest"} {
		if !slices.Contains(checked, dir) {
			t.Fatalf("%s had no file read: the guard would pass whatever it says", dir)
		}
	}
	if selections == 0 || fieldSelections == 0 {
		t.Fatalf("%d selections on a layer and %d of Wiki's layer fields were read: the guard would pass whatever the source says",
			selections, fieldSelections)
	}
	for _, line := range slices.Sorted(maps.Keys(found)) {
		t.Error(line)
	}
}
