package main

import (
	"go/ast"
	"go/types"
	"slices"
	"testing"
)

// Place.Folder, Place.AddressFolder and a layout's Folder (l.Folder(p),
// StoreLayout.Folder) answer ok false for no one's place, whose folder is
// "": the main space's folder (MainFolder) under OneStore, so a caller
// that drops the ok (f, _ := p.Folder(); f, _ := l.Folder(p)) reads no
// one's as the main space again. No file but a test drops it: a caller that means "a user's
// or a space's folder" asks LinkedFolder, one that may meet the main space
// keeps the ok and refuses on false. Either is called where it is named:
// a method value (fn := p.Folder) is refused, as the guard couldn't follow
// it to the call that drops the ok. Not seen, and for review to catch: a
// function of its own that returns a place's folder and its ok, whose
// callers drop that ok; a call through an interface or a type parameter;
// p.Folder() passed straight to a function that ignores the bool; and
// code the guard doesn't read (tests, test-helper packages, files behind
// the sqlitestore tag).
func TestTheFoldersOkIsNeverDropped(t *testing.T) {
	s := readTypedSource(t)
	methods := []types.Object{s.member("Place", "Folder"), s.member("Place", "AddressFolder"), s.member("StoreLayout", "Folder")}
	if slices.Contains(methods, nil) {
		t.Fatal("Place.Folder, Place.AddressFolder or StoreLayout.Folder wasn't found: the guard would pass whatever the source says")
	}
	folderSel := func(e ast.Expr) (*ast.SelectorExpr, bool) {
		sel, ok := ast.Unparen(e).(*ast.SelectorExpr)
		return sel, ok && slices.Contains(methods, s.info.Uses[sel.Sel])
	}
	folderCall := func(e ast.Expr) bool {
		call, ok := ast.Unparen(e).(*ast.CallExpr)
		if !ok {
			return false
		}
		_, ok = folderSel(call.Fun)
		return ok
	}
	called := map[*ast.SelectorExpr]bool{}
	blank := func(e ast.Expr) bool { id, ok := e.(*ast.Ident); return ok && id.Name == "_" }
	calls := 0
	for _, f := range s.files {
		ast.Inspect(f, func(n ast.Node) bool {
			var lhs []ast.Expr
			var rhs []ast.Expr
			switch x := n.(type) {
			case *ast.CallExpr:
				if sel, ok := folderSel(x.Fun); ok {
					called[sel] = true
					calls++
				}
				return true
			case *ast.SelectorExpr:
				if _, ok := folderSel(x); ok && !called[x] {
					t.Errorf("%s names a place's Folder or AddressFolder without calling it: call it where it is named, and keep its ok", s.fset.Position(x.Pos()))
				}
				return true
			case *ast.AssignStmt:
				lhs, rhs = x.Lhs, x.Rhs
			case *ast.ValueSpec:
				for _, id := range x.Names {
					lhs = append(lhs, id)
				}
				rhs = x.Values
			case *ast.ExprStmt:
				if folderCall(x.X) {
					t.Errorf("%s drops a place's folder and its ok", s.fset.Position(x.Pos()))
				}
				return true
			default:
				return true
			}
			if len(lhs) == 2 && len(rhs) == 1 && folderCall(rhs[0]) && blank(lhs[1]) {
				t.Errorf("%s drops the ok of a place's folder: no one's would read as the main space. "+
					"Ask LinkedFolder for a user's or a space's folder, or keep the ok and refuse on false.", s.fset.Position(n.Pos()))
			}
			return true
		})
	}
	if calls == 0 {
		t.Fatal("no call of Place.Folder or AddressFolder was found: the guard reads no source")
	}
}
