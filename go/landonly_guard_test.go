package main

import (
	"go/ast"
	"go/token"
	"go/types"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// Content is committed by the store's Land only (internal/store/land.go),
// which syncs a write's folders, commits its paths and tells who is to be
// told, with the fault points between: a commit made elsewhere would skip
// them. Counted, by what they are (a call or a value handed on, promoted
// through Content or Wiki): the store's GitCommit and GitCommitQuiet (one-line
// callers of Land, kept for the frozen start code), and commitChanged, the
// commit step of Land; and a git subcommand that makes a commit
// (landOnlySubcommands), as a string: in the store and gitrepo, where an
// argument list for git is written, every such string wherever it goes (a
// constant, a wrapper's argument, an append); elsewhere, where
// TestGitIsAskedThroughTheStore holds every call of git, one in a list (an
// element of a literal) or handed to what runs git with an argument list
// (gitArgsCallers). landOnlyToday lists today's, each function (or
// constant) with how many; the list only gets shorter. Not seen: the tests
// and wikitest, which TestTheStoreIsReachedThroughTheWiki holds to the
// store's members they select (Land, not GitCommit); a subcommand put
// together from pieces ("com"+"mit").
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
	// A subcommand's literal: in the store and gitrepo any; elsewhere one
	// in an argument of a call of what runs git, and "commit" as an element
	// of a literal too (the other words are a form's or a tool's there:
	// "notes", "merge").
	toGit := map[*ast.BasicLit]bool{}
	for name, f := range s.files {
		gitLists := strings.HasPrefix(name, "internal/store/") || strings.HasPrefix(name, "internal/gitrepo/")
		ast.Inspect(f, func(n ast.Node) bool {
			switch x := n.(type) {
			case *ast.BasicLit:
				if gitLists {
					landOnlyCommitWord(x, toGit)
				}
			case *ast.CompositeLit:
				for _, e := range x.Elts {
					if lit, ok := ast.Unparen(e).(*ast.BasicLit); ok && lit.Value == `"commit"` {
						landOnlyCommitWord(e, toGit)
					}
				}
			case *ast.CallExpr:
				fun := ast.Unparen(x.Fun)
				if sel, ok := fun.(*ast.SelectorExpr); ok {
					fun = sel.Sel
				}
				if id, ok := fun.(*ast.Ident); ok && git[s.info.Uses[id]] {
					for _, a := range x.Args {
						ast.Inspect(a, func(m ast.Node) bool {
							if e, ok := m.(ast.Expr); ok {
								landOnlyCommitWord(e, toGit)
							}
							return true
						})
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
	holdTo(t, nil, found, landOnlyToday, "a commit made outside Land (GitCommit, GitCommitQuiet, commitChanged, or a git subcommand that commits: "+strings.Join(landOnlySubcommands, ", ")+")",
		"Hand the write's paths to the store's Land (store.Landing), which syncs, commits and tells.")
}

// landOnlySubcommands: git's subcommands that make a commit or move a
// branch onto one.
var landOnlySubcommands = []string{"commit", "commit-tree", "revert", "merge", "cherry-pick", "am", "rebase", "stash", "notes"}

// landOnlyCommitWord marks e where it is one of landOnlySubcommands as a string.
func landOnlyCommitWord(e ast.Expr, marked map[*ast.BasicLit]bool) {
	if lit, ok := ast.Unparen(e).(*ast.BasicLit); ok && lit.Kind == token.STRING {
		if v, err := strconv.Unquote(lit.Value); err == nil && slices.Contains(landOnlySubcommands, v) {
			marked[lit] = true
		}
	}
}

// landOnlyToday: Land's own commit step (commitChanged: git's "commit" and
// the word a failure names, history.CommitFailed's), the step's name
// (StepCommit, no git), the repository's first commit and the untrack's
// (neither a write of content), and the frozen start code (upgrade_*.go,
// NoteWikiFormat), which keeps GitCommit and GitCommitQuiet.
var landOnlyToday = map[string]int{
	"internal/store/land.go Store.Land":                 1,
	"internal/store/gitstore.go Store.commitChanged":    2,
	"internal/store/land.go StepCommit":                 1,
	"internal/store/gitstore.go Store.GitSetup":         1,
	"internal/store/gitstore.go Store.commitUntrack":    1,
	"internal/store/wikiformat.go Store.NoteWikiFormat": 1,
	"internal/wiki/upgrade_steps.go saveUncommitted":    2,
	"internal/wiki/upgrade_steps.go commitSpacesMove":   1,
	"internal/wiki/upgrade_spaces.go noteSpacesFormat":  1,
}
