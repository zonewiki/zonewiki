package main

import (
	"go/ast"
	"go/token"
	"go/types"
	"slices"
	"testing"
)

// TestNoLayerShadowsWhatItEmbeds: no name of a layer's own (its fields,
// its methods, and the type itself) is a field or method of a layer it
// embeds, or of what that one embeds in turn: Search, News and Spaces over
// Content; Content over Pages and Tasks; Pages and Tasks over Shared;
// Shared over Access; Access over the Store. Its own names sit one level
// above those, so a Search method named like one of Access's (CanSee,
// Finds, Settings) would take the place of Access's for every sr.X in
// search's code, and for a door's wk.Search.X, without a word from the
// compiler: an access question silently answered by someone else. The wiki
// holds each layer as a named field, so from Wiki the compiler keeps them
// apart (wk.Head doesn't compile). Each row's floor is a little under
// the names its type has, so a guard reading the wrong type fails.
func TestNoLayerShadowsWhatItEmbeds(t *testing.T) {
	s := readTypedSource(t)
	for _, row := range []struct {
		pkg       *types.Package
		name      string
		below     *types.Package
		belowName string
		floor     int
		known     string // a name the layer below surely has, so a lookup that finds nothing fails
	}{
		{s.search, "Search", s.content, "Content", 50, "CanSee"},
		{s.news, "News", s.content, "Content", 50, "CanSee"},
		{s.spaces, "Spaces", s.content, "Content", 160, "CanSee"},
		{s.pages, "Pages", s.shared, "Shared", 220, "CanSee"},
		{s.tasks, "Tasks", s.shared, "Shared", 240, "CanSee"},
		{s.content, "Content", s.pages, "Pages", 35, "CanSee"},
		{s.content, "Content", s.tasks, "Tasks", 35, "CanSee"},
		{s.shared, "Shared", s.access, "Access", 80, "CanSee"},
		{s.access, "Access", s.store, "Store", 270, "LandWrites"},
	} {
		layer, _ := row.pkg.Scope().Lookup(row.name).(*types.TypeName)
		embedded, _ := row.below.Scope().Lookup(row.belowName).(*types.TypeName)
		if layer == nil || embedded == nil {
			t.Fatalf("%s.%s or %s.%s isn't there: the guard would pass whatever they declare.",
				row.pkg.Name(), row.name, row.below.Name(), row.belowName)
		}
		below := types.NewPointer(embedded.Type())
		if obj, _, _ := types.LookupFieldOrMethod(below, true, row.pkg, row.known); obj == nil {
			t.Fatalf("%s.%s's %s isn't found: the guard would find no shadow.", row.below.Name(), row.belowName, row.known)
		}
		names := layerOwnNames(layer.Type().(*types.Named))
		if len(names) < row.floor {
			t.Fatalf("%s has %d names of its own, fewer than its floor %d: the guard reads the wrong type.", row.name, len(names), row.floor)
		}
		for _, name := range names {
			if obj, index, _ := types.LookupFieldOrMethod(below, true, row.pkg, name); obj != nil || index != nil {
				t.Errorf("%s.%s: %s.%s has a field or method of that name (%v), so one shadows the other in %s's code. Rename %s's.",
					row.name, name, row.below.Name(), row.belowName, obj, row.pkg.Name(), row.name)
			}
		}
	}
}

// layerOwnNames: the names a layer's type declares itself: its own, its
// fields' but the embedded layers', and its methods'.
func layerOwnNames(named *types.Named) []string {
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

// TestOnlyAssembleSetsTheLayers: a layer field of wiki.Wiki is set, or its
// address taken, in Wiki.assemble alone, and a wiki.Wiki{} made in NewWiki
// and NewWikiIn: a door that set wk.Pages or wk.Access would go on with
// layers that ask their questions of another store or settings, and every
// guard of who asks what would still pass. Copying a wiki or a layer is go
// vet's to refuse (copylocks). Tests aren't read.
func TestOnlyAssembleSetsTheLayers(t *testing.T) {
	s := readTypedSource(t)
	wikiType := s.wiki.Scope().Lookup("Wiki").Type()
	st := wikiType.Underlying().(*types.Struct)
	layers := map[types.Object]bool{}
	for i := range st.NumFields() {
		if _, ok := st.Field(i).Type().(*types.Pointer); ok {
			layers[st.Field(i)] = true
		}
	}
	layer := func(e ast.Expr) bool {
		sel, ok := ast.Unparen(e).(*ast.SelectorExpr)
		return ok && s.info.Selections[sel] != nil && layers[s.info.Selections[sel].Obj()]
	}
	found := s.outside(nil, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.AssignStmt:
			return slices.ContainsFunc(n.Lhs, layer)
		case *ast.RangeStmt:
			return n.Key != nil && layer(n.Key) || n.Value != nil && layer(n.Value)
		case *ast.UnaryExpr:
			return n.Op == token.AND && layer(n.X)
		case *ast.CompositeLit:
			return types.Identical(s.info.TypeOf(n), wikiType)
		}
		return false
	})
	for _, made := range []string{"NewWiki", "NewWikiIn", "assemble"} {
		where := "internal/wiki/wiki.go " + made
		if found[where] == nil {
			t.Fatalf("%s makes no wiki and sets no layer: the guard would pass whatever the source says", where)
		}
		delete(found, where)
	}
	holdTo(t, nil, found, nil, "a layer of the wiki set, or a wiki.Wiki made by hand",
		"Take the wiki from NewWiki or NewWikiIn, whose assemble makes the layers around one store, and hand it on as a pointer.")
}
