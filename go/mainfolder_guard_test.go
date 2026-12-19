package main

import (
	"go/ast"
	"go/types"
	"slices"
	"testing"
)

// Place.Folder and Place.AddressFolder answer ok false for no one's place,
// whose folder is "": the main space's folder (MainFolder) today, so a
// caller that drops the ok (f, _ := p.Folder()) reads no one's as the main
// space again. No file but a test drops it: a caller that means "a user's
// or a space's folder" asks LinkedFolder, one that may meet the main space
// keeps the ok and refuses on false.
func TestTheFoldersOkIsNeverDropped(t *testing.T) {
	s := readTypedSource(t)
	methods := []types.Object{s.member("Place", "Folder"), s.member("Place", "AddressFolder")}
	if slices.Contains(methods, nil) {
		t.Fatal("Place.Folder or Place.AddressFolder wasn't found: the guard would pass whatever the source says")
	}
	folderCall := func(e ast.Expr) bool {
		call, ok := ast.Unparen(e).(*ast.CallExpr)
		if !ok {
			return false
		}
		sel, ok := ast.Unparen(call.Fun).(*ast.SelectorExpr)
		return ok && slices.Contains(methods, s.info.Uses[sel.Sel])
	}
	blank := func(e ast.Expr) bool { id, ok := e.(*ast.Ident); return ok && id.Name == "_" }
	calls := 0
	for _, f := range s.files {
		ast.Inspect(f, func(n ast.Node) bool {
			var lhs []ast.Expr
			var rhs []ast.Expr
			switch x := n.(type) {
			case *ast.CallExpr:
				if folderCall(x) {
					calls++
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
