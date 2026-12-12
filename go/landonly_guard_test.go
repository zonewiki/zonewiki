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
// through Content or Wiki): the store's GitCommit (a one-line caller of
// Land, kept for the format's note), and the git store's commitChanged,
// the commit step of Land (go/internal/gitstore); and a git subcommand
// that makes a commit (landOnlySubcommands), as a string: in the store,
// the git store and gitrepo, where an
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
	var fn *types.Func
	if tn != nil {
		obj, _, _ := types.LookupFieldOrMethod(types.NewPointer(tn.Type()), true, s.store, "GitCommit")
		fn, _ = obj.(*types.Func)
	}
	if gs := typedSource.im.pkgs["zonewiki/internal/gitstore"]; fn != nil && gs != nil {
		commits[fn] = true
		fn, _ = gs.Scope().Lookup("commitChanged").(*types.Func)
	}
	if fn == nil {
		t.Fatal("the store has no method Store.GitCommit, or the git store no function commitChanged: the guard would pass whatever the source says. Name what commits now.")
	}
	commits[fn] = true
	// A subcommand's literal: in the store and gitrepo any; elsewhere one
	// in an argument of a call of what runs git, and "commit" as an element
	// of a literal too (the other words are a form's or a tool's there:
	// "notes", "merge").
	toGit := map[*ast.BasicLit]bool{}
	for name, f := range s.files {
		gitLists := strings.HasPrefix(name, "internal/store/") || strings.HasPrefix(name, "internal/gitrepo/") || strings.HasPrefix(name, "internal/gitstore/")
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
	holdTo(t, nil, found, landOnlyToday, "a commit made outside Land (GitCommit, commitChanged, or a git subcommand that commits: "+strings.Join(landOnlySubcommands, ", ")+")",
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

// landOnlyToday: Land's own commit step (the git store's commitChanged:
// git's "commit" and the word a failure names, commitFailed's; and
// commitRels, its one caller), the repository's first commit and the untrack's
// (neither a write of content), and the format's note (NoteFormat), which
// keeps GitCommit.
var landOnlyToday = map[string]int{
	"internal/gitstore/commit.go commitChanged":      2,
	"internal/gitstore/commit.go commitRels":         1,
	"internal/gitstore/historylog.go Store.resolve":  1, // "commit" is the object type cat-file answers for a version, not a subcommand: it commits nothing
	"internal/store/gitstore.go Store.GitSetup":      1,
	"internal/store/gitstore.go Store.commitUntrack": 1,
	"internal/store/wikiformat.go Store.NoteFormat":  1,
}

// A content write hands the store its writes (store.Landing's Writes,
// with an Expect each) through one door, content's landFiles, which asks
// first what WriteFiles asks (GuidePullsRefused) and lands them all or
// none; a write still made above the store hands in its files written
// (Paths), the second list, landOnPathsToday, which only gets shorter as
// B6.1's pieces move each onto landFiles. Counted, outside internal/store
// (and the tests): each use of either field (a key of a literal, a
// selection), by what it is.
func TestContentLandsItsWritesThroughOneDoor(t *testing.T) {
	s, _ := readTypedSource(t)
	tn, _ := s.store.Scope().Lookup("Landing").(*types.TypeName)
	var writes, paths, also types.Object
	if tn != nil {
		writes, _, _ = types.LookupFieldOrMethod(tn.Type(), false, s.store, "Writes")
		paths, _, _ = types.LookupFieldOrMethod(tn.Type(), false, s.store, "Paths")
		also, _, _ = types.LookupFieldOrMethod(tn.Type(), false, s.store, "Also")
	}
	if _, ok := writes.(*types.Var); !ok {
		t.Fatal("the store's Landing has no field Writes: the guard would pass whatever the source says. Name the door now.")
	}
	if _, ok := also.(*types.Var); !ok {
		t.Fatal("the store's Landing has no field Also: the guard would pass whatever the source says. Name the door now.")
	}
	if _, ok := paths.(*types.Var); !ok {
		t.Fatal("the store's Landing has no field Paths: the guard would pass whatever the source says. Name the door now.")
	}
	uses := func(field types.Object) map[string][]string {
		found := map[string][]string{}
		for where, at := range s.outside(nil, func(n ast.Node) bool {
			id, ok := n.(*ast.Ident)
			return ok && s.info.Uses[id] == field
		}) {
			if !strings.HasPrefix(where, "internal/store/") {
				found[where] = at
			}
		}
		return found
	}
	holdTo(t, nil, uses(writes), map[string]int{"internal/content/pageops.go landFiles": 2},
		"a Landing's Writes handed to the store", "Hand a content write to landFiles, which asks the guide's pulls of all of it first.")
	holdTo(t, nil, uses(also), commitsWhatIsThere, "a Landing committing files as they are (Also)",
		"Commit what is left uncommitted through content's commitThere, called by those who say whose it is (KeepPending, CommitOthersDraft).")
	holdTo(t, nil, uses(paths), landOnPathsToday, "a Landing of files written above the store (Paths)",
		"Land the write's files through landFiles (Writes, each with its Expect), all or none.")
}

// commitsWhatIsThere: the one commit of text left uncommitted (a draft,
// an edit on disk) as it is (Also), its callers naming whose it is: the
// third list.
var commitsWhatIsThere = map[string]int{
	"internal/content/merge.go commitThere": 1,
}

// landOnPathsToday: the writes still made above the store, each handing
// its files in as Paths (the landonly guard's second list).
var landOnPathsToday = map[string]int{
	"internal/access/accessstruct.go commitTasks":       1,
	"internal/access/placefolders.go RemovePlaceFolder": 1,
	"internal/content/listrename.go ApplyListRename":    1,
	"internal/content/pagemoves.go MoveFolder":          1,
	"internal/content/pagemoves.go movePage":            1,
	"internal/content/pageops.go EnsurePrivateHome":     1,
	"internal/content/pageopsedit.go ChangePageOp":      1,
	"internal/content/pageopsedit.go DeletePageOp":      1,
	"internal/content/pageopsedit.go SetAsideOp":        2,
	"internal/content/pageopsedit.go WritePagesOp":      1, // the import's uploads beside its pages' Writes, until B6.2b
	"internal/content/pageopsedit.go restoreText":       1,
	"internal/content/pageopsimport.go importHome":      1,
	"internal/content/pageopsrename.go RenameTagOp":     1,
	"internal/content/pageopsundo.go ApplyUndo":         1,
	"internal/content/quicknotes.go AppendQuicknote":    1,
	"internal/content/repointlinks.go commitApart":      1,
	"internal/content/taskfilesmend.go MendTaskFiles":   1,
	"internal/content/tasklists.go CommitLists":         1,
	"internal/content/tasklogic.go catchUpTasks":        1,
	"internal/content/uploads.go StoreUpload":           1,
	"internal/spaces/spaceops.go MakeGroupHomeOp":       1,
	"internal/spaces/spaceops.go keepPlainLists":        1,
	"internal/spaces/spaceops.go shareHome":             1,
	"internal/wiki/startup.go ensureHomePage":           1,
}
