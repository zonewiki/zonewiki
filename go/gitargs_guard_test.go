package main

import (
	"fmt"
	"go/ast"
	"go/types"
	"os"
	"strings"
	"testing"
)

// Git is asked through the store's operations: an argument list for git is
// written in the store (go/internal/store) or in gitrepo, which runs git
// (go/internal/gitrepo), and above them a layer asks an operation that says
// what it reads (FileLog, UncommittedDiff … in pagehistory.go). So the
// rules a git call keeps (a pathspec after "--", a commit's id checked, the
// repository's own diff settings left out) are kept in one place, and a new
// call above the store is a new operation of the store, not one more list.
// Counted, by what they are (any import name, a call or a value handed on,
// a method promoted through Content or Wiki): the store's RunGit,
// RunGitFor, RunGitIn, RunGitEnv, RunGitPaths, RunGitShares and WikiRepo,
// gitrepo.Repo's Run and Stream; a function declared above the store that
// takes a list of strings and hands it on to one of those
// (lastCommitGit), whose callers are held as the calls themselves are; and
// os/exec's Command and CommandContext anywhere but gitrepo. gitArgsToday
// lists today's, each function with how many; the list only gets shorter.
// Not seen: the tests, which set repositories up with git, and wikitest,
// which only tests import.
func TestGitIsAskedThroughTheStore(t *testing.T) {
	s, _ := readTypedSource(t)
	git := gitArgsCallers(t, s)
	found := map[string][]string{}
	for where, at := range s.outside(nil, func(n ast.Node) bool {
		id, ok := n.(*ast.Ident)
		return ok && git[s.info.Uses[id]]
	}) {
		if !strings.HasPrefix(where, "internal/store/") && !strings.HasPrefix(where, "internal/gitrepo/") {
			found[where] = append(found[where], at...)
		}
	}
	for where, at := range s.outside(nil, func(n ast.Node) bool {
		id, ok := n.(*ast.Ident)
		fn, isFunc := s.info.Uses[id].(*types.Func)
		return ok && isFunc && fn.Pkg() != nil && fn.Pkg().Path() == "os/exec" && (fn.Name() == "Command" || fn.Name() == "CommandContext")
	}) {
		if !strings.HasPrefix(where, "internal/gitrepo/") {
			found[where] = append(found[where], at...)
		}
	}
	if os.Getenv("ZONE_GUARD_LIST") != "" {
		t.Log("\n" + listed(found, func(where string) string { return fmt.Sprintf("%q: %d,", where, len(found[where])) }))
	}
	holdTo(t, []string{"internal/store", "internal/gitrepo"}, found, gitArgsToday, "git called with an argument list (or a program started)",
		"Ask the store's operation for it (internal/store/pagehistory.go), or add one there that says what it reads.")
}

// gitArgsCallers: what runs git with an argument list: the store's and
// gitrepo's functions, and each function declared above them that takes
// ...string or []string and hands it on to one of them in its arguments
// (f(args...), f(append(own, args...)...), f(paths, …); and so on, until
// none is new). Not one that makes its own list of what it is handed
// (FolderHasHistory's folders, each a pathspec after "--"). Fails
// where one of those named isn't found, as the guard would pass anything.
func gitArgsCallers(t *testing.T, s *source) map[types.Object]bool {
	t.Helper()
	git := map[types.Object]bool{}
	method := func(pkg *types.Package, typ string, names ...string) {
		tn, _ := pkg.Scope().Lookup(typ).(*types.TypeName)
		for _, name := range names {
			var fn *types.Func
			if tn != nil {
				obj, _, _ := types.LookupFieldOrMethod(types.NewPointer(tn.Type()), true, pkg, name)
				fn, _ = obj.(*types.Func)
			}
			if fn == nil {
				t.Fatalf("%s has no method %s.%s: the guard would pass whatever the source says. Name what runs git now.", pkg.Path(), typ, name)
			}
			git[fn] = true
		}
	}
	method(s.store, "Store", "RunGit", "RunGitFor", "RunGitIn", "RunGitEnv", "RunGitPaths", "RunGitShares", "WikiRepo")
	gitrepo := typedSource.im.pkgs["zonewiki/internal/gitrepo"]
	if gitrepo == nil {
		t.Fatal("package gitrepo wasn't read: the guard would pass whatever the source says")
	}
	method(gitrepo, "Repo", "Run", "Stream")
	for grew := true; grew; {
		grew = false
		for name, f := range s.files {
			if strings.HasPrefix(name, "internal/store/") || strings.HasPrefix(name, "internal/gitrepo/") {
				continue
			}
			for _, d := range f.Decls {
				fd, ok := d.(*ast.FuncDecl)
				if !ok || fd.Body == nil || git[s.info.Defs[fd.Name]] {
					continue
				}
				lists := gitArgsStringLists(s, fd)
				ast.Inspect(fd.Body, func(n ast.Node) bool {
					call, ok := n.(*ast.CallExpr)
					if !ok || len(lists) == 0 {
						return true
					}
					fun := ast.Unparen(call.Fun)
					if sel, ok := fun.(*ast.SelectorExpr); ok {
						fun = sel.Sel
					}
					if id, ok := fun.(*ast.Ident); !ok || !git[s.info.Uses[id]] {
						return true
					}
					for _, arg := range call.Args {
						ast.Inspect(arg, func(m ast.Node) bool {
							if id, ok := m.(*ast.Ident); ok && lists[s.info.Uses[id]] {
								git[s.info.Defs[fd.Name]], grew = true, true
							}
							return true
						})
					}
					return true
				})
			}
		}
	}
	return git
}

// gitArgsStringLists: fd's parameters that are lists of strings (...string
// or []string).
func gitArgsStringLists(s *source, fd *ast.FuncDecl) map[types.Object]bool {
	lists := map[types.Object]bool{}
	for _, field := range fd.Type.Params.List {
		for _, name := range field.Names {
			if sl, ok := s.info.Defs[name].Type().(*types.Slice); ok {
				if b, ok := sl.Elem().Underlying().(*types.Basic); ok && b.Kind() == types.String {
					lists[s.info.Defs[name]] = true
				}
			}
		}
	}
	return lists
}

// gitArgsToday: today's calls with an argument list for git above the
// store, by function, with how many; ZONE_GUARD_LIST=1 go test -run
// TestGitIsAskedThroughTheStore -v prints what the source has.
// The history reads of 6.2 (a page's log, its renames, its uncommitted
// change, the mentions' earlier text) have none any more; the rest are for
// the steps after it (6.4): access's reads of the past, content's search
// scan and tasks, the upgrade's, deleted pages (taken out in 6.2-B).
var gitArgsToday = map[string]int{
	"internal/access/access.go listsNamedAt":           1,
	"internal/access/access.go registryAt":             1,
	"internal/access/placefolders.go FolderHasHistory": 1,
	"internal/access/taskfilespast.go MixedPast":       1,
	"internal/access/taskfilespast.go committedBefore": 3,
	"internal/access/taskfilespast.go mixedPastOfGit":  4,
	"internal/content/grep.go GrepPages":               1,
	"internal/content/lastchange.go LastCommitsNow":    2, // search's whole-history scan: the repository captured, its gits counted (lastCommitGit)
	"internal/content/lastchange.go headOf":            1,
	"internal/content/lastchange.go lastCommitGit":     1,
	"internal/content/lastchange.go lastCommitsSince":  1,
	"internal/content/lastchange.go scanLastCommits":   1,
	"internal/content/lastchange.go startScan":         1,
	"internal/content/merge.go MergeText":              1,
	"internal/content/moveuploads.go untracked":        1,
	"internal/content/tasklogic.go taskFileChangedIDs": 1,
	"internal/content/tasksetup.go TasksChecked":       2,
	"internal/content/tasksetup.go markTasksChecked":   1,
	"internal/people/users.go EchoOff":                 1, // stty, not git: a password typed at the terminal isn't echoed
	"internal/wiki/signup.go authoredBy":               1,
	"internal/wiki/upgrade_spaces.go dropTakenBack":    1,
	"internal/wiki/upgrade_spaces.go journalCutOff":    1,
	"internal/wiki/upgrade_steps.go commitSpacesMove":  1,
	"internal/wiki/upgrade_steps.go headCommit":        1,
	"internal/wiki/upgrade_steps.go headIsMoved":       3,
	"internal/wiki/upgrade_steps.go spacesCommitted":   2,
	"internal/wiki/upgrade_steps.go spacesLinked":      1,
	"internal/wiki/upgrade_steps.go uncommittedNow":    1,
	"transfer.go checkedOutSize":                       1, // import and export: another repository than the wiki's (transferGit)
	"transfer.go exportRun.cloneWiki":                  2,
	"transfer.go importRun.fetchHistory":               2,
	"transfer.go notInGit":                             1,
	"transfer.go transferGit":                          1,
}
