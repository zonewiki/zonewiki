package main

import (
	"go/ast"
	"go/token"
	"go/types"
	"strconv"
	"testing"
)

// Content is committed by the store's Land only (internal/store/land.go),
// which syncs a write's folders, commits its paths and tells who is to be
// told, with the fault points between: a commit made elsewhere would skip
// them. Counted, by what they are (a call or a value handed on, promoted
// through Content or Wiki): the store's GitCommit and GitCommitQuiet (one-line
// callers of Land, kept for the frozen start code), and commitChanged, the
// commit step of Land; and git's "commit" subcommand, written as a string in
// a list (an element of a literal) or handed to what runs git with an
// argument list (gitArgsCallers), anywhere, the store too. landOnlyToday
// lists today's, each function with how many; the list only gets shorter.
// Not seen: the tests and wikitest, which TestTheStoreIsReachedThroughTheWiki
// holds to the store's members they select (Land, not GitCommit); a
// "commit" held in a variable of its own before it reaches git.
func TestContentIsCommittedByLandOnly(t *testing.T) {
	s, _ := readTypedSource(t)
	git := gitArgsCallers(t, s)
	commits := map[types.Object]bool{}
	tn, _ := s.store.Scope().Lookup("Store").(*types.TypeName)
	for _, name := range []string{"GitCommit", "GitCommitQuiet", "commitChanged"} {
		var fn *types.Func
		if tn != nil {
			obj, _, _ := types.LookupFieldOrMethod(types.NewPointer(tn.Type()), true, s.store, name)
			fn, _ = obj.(*types.Func)
		}
		if fn == nil {
			t.Fatalf("the store has no method Store.%s: the guard would pass whatever the source says. Name what commits now.", name)
		}
		commits[fn] = true
	}
	// A "commit" literal handed to git: an element of a literal, or an
	// argument of a call of what runs git.
	toGit := map[*ast.BasicLit]bool{}
	for _, f := range s.files {
		ast.Inspect(f, func(n ast.Node) bool {
			switch x := n.(type) {
			case *ast.CompositeLit:
				for _, e := range x.Elts {
					landOnlyCommitWord(e, toGit)
				}
			case *ast.CallExpr:
				fun := ast.Unparen(x.Fun)
				if sel, ok := fun.(*ast.SelectorExpr); ok {
					fun = sel.Sel
				}
				if id, ok := fun.(*ast.Ident); ok && git[s.info.Uses[id]] {
					for _, a := range x.Args {
						landOnlyCommitWord(a, toGit)
					}
				}
			}
			return true
		})
	}
	found := s.outside(nil, func(n ast.Node) bool {
		if id, ok := n.(*ast.Ident); ok {
			return commits[s.info.Uses[id]]
		}
		lit, ok := n.(*ast.BasicLit)
		return ok && toGit[lit]
	})
	holdTo(t, nil, found, landOnlyToday, "a commit made outside Land (GitCommit, GitCommitQuiet, commitChanged, or git's \"commit\")",
		"Hand the write's paths to the store's Land (store.Landing), which syncs, commits and tells.")
}

// landOnlyCommitWord marks e where it is the string "commit".
func landOnlyCommitWord(e ast.Expr, marked map[*ast.BasicLit]bool) {
	if lit, ok := ast.Unparen(e).(*ast.BasicLit); ok && lit.Kind == token.STRING {
		if v, err := strconv.Unquote(lit.Value); err == nil && v == "commit" {
			marked[lit] = true
		}
	}
}

// landOnlyToday: Land's own commit step, the repository's first commit and
// the untrack's (neither a write of content), and the frozen start code
// (upgrade_*.go, NoteWikiFormat), which keeps GitCommit and GitCommitQuiet.
var landOnlyToday = map[string]int{
	"internal/store/land.go Store.Land":                 1,
	"internal/store/gitstore.go Store.commitChanged":    1,
	"internal/store/gitstore.go Store.GitSetup":         1,
	"internal/store/gitstore.go Store.commitUntrack":    1,
	"internal/store/wikiformat.go Store.NoteWikiFormat": 1,
	"internal/wiki/upgrade_steps.go saveUncommitted":    2,
	"internal/wiki/upgrade_steps.go commitSpacesMove":   1,
	"internal/wiki/upgrade_spaces.go noteSpacesFormat":  1,
}
