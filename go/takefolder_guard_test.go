package main

import (
	"go/ast"
	"go/token"
	"go/types"
	"testing"
)

// The wiki's folder is set on the store (Store.Cfg) by TakeFolder alone,
// and the layout of its stores (the table's repos.layout) by setLayout
// alone, which TakeFolder and the tests' SplitStores call (design-6e 11):
// a setter of its own would leave the layout of the folder before, and
// its table, with the new folder. Every assignment and address taken of
// a Store's Cfg (or of a field in it) is read, and every assignment of a
// field layout of a field repos, outside the tests.
func TestCfgSetOnlyByTakeFolder(t *testing.T) {
	s := readTypedSource(t)
	seen := 0
	cfgOf := func(e ast.Expr) bool {
		for {
			switch x := e.(type) {
			case *ast.SelectorExpr:
				if x.Sel.Name == "Cfg" && takeFolderOnStore(s.info, x) {
					return true
				}
				e = x.X
			case *ast.ParenExpr:
				e = x.X
			case *ast.StarExpr:
				e = x.X
			case *ast.IndexExpr:
				e = x.X
			default:
				return false
			}
		}
	}
	layoutOf := func(e ast.Expr) bool {
		sel, ok := e.(*ast.SelectorExpr)
		if !ok || sel.Sel.Name != "layout" {
			return false
		}
		repos, ok := sel.X.(*ast.SelectorExpr)
		return ok && repos.Sel.Name == "repos" && takeFolderOnStore(s.info, repos)
	}
	found := s.outside(nil, func(n ast.Node) bool {
		var lhs []ast.Expr
		switch x := n.(type) {
		case *ast.AssignStmt:
			lhs = x.Lhs
		case *ast.IncDecStmt:
			lhs = []ast.Expr{x.X}
		case *ast.UnaryExpr:
			if x.Op == token.AND {
				lhs = []ast.Expr{x.X}
			}
		}
		for _, e := range lhs {
			if cfgOf(e) || layoutOf(e) {
				seen++
				return true
			}
		}
		return false
	})
	allowed := map[string]bool{"internal/store/takefolder.go Store.TakeFolder": true, "internal/store/repos.go Store.setLayout": true}
	for where, at := range found {
		if !allowed[where] {
			t.Errorf("%s sets the store's folder or layout (%v): only TakeFolder sets Cfg, and setLayout the layout", where, at)
		}
	}
	if seen < 2 {
		t.Fatalf("%d setters found: the guard would pass whatever the source says", seen)
	}
}

// takeFolderOnStore: sel selects a field of the store's Store (Cfg,
// repos), on a value of it, a pointer to one or a type embedding it.
func takeFolderOnStore(info *types.Info, sel *ast.SelectorExpr) bool {
	sl := info.Selections[sel]
	if sl == nil || sl.Kind() != types.FieldVal || sl.Obj().Pkg() == nil {
		return false
	}
	return sl.Obj().Pkg().Path() == "zonewiki/internal/store"
}
