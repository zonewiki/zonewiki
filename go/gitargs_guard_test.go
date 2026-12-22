package main

import (
	"fmt"
	"go/ast"
	"go/types"
	"os"
	"slices"
	"strings"
	"testing"
)

// Git is asked through the store's operations: an argument list for git is
// written in the store (go/internal/store), the git store
// (go/internal/gitstore, which takes the store's git over: storage plan
// B6) or in gitrepo, which runs git (go/internal/gitrepo), and above them a layer asks an operation that says
// what it reads (the git store's History). So the
// rules a git call keeps (a pathspec after "--", a commit's id checked, the
// repository's own diff settings left out) are kept in one place, and a new
// call above the store is a new operation of the store, not one more list.
// Counted, by what they are (any import name, a call or a value handed on,
// a method promoted through a layer that embeds the store): the store's RunGit,
// RunGitFor, RunGitIn, RunGitEnv, RunGitPaths, RunGitShares and WikiRepo,
// gitrepo.Repo's Run and Stream; a function declared above the store that
// takes a list of strings and hands it on, or a copy of it, to one of
// those (transferGit), whose callers are held as the calls themselves are;
// a method of an interface (named, literal or a constraint) that one of
// those implements, called through
// it; and os/exec's Command and CommandContext anywhere but gitrepo. gitArgsToday
// lists today's, each function with how many; the list only gets shorter.
// Not seen: the tests, which set repositories up with git, and wikitest,
// which only tests import.
func TestGitIsAskedThroughTheStore(t *testing.T) {
	s := readTypedSource(t)
	git := gitArgsCallers(t, s)
	found := map[string][]string{}
	for where, at := range s.outside(nil, func(n ast.Node) bool {
		id, ok := n.(*ast.Ident)
		return ok && git[s.info.Uses[id]]
	}) {
		if !strings.HasPrefix(where, "internal/store/") && !strings.HasPrefix(where, "internal/gitstore/") && !strings.HasPrefix(where, "internal/gitrepo/") {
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
	holdTo(t, []string{"internal/store", "internal/gitstore", "internal/gitrepo"}, found, gitArgsToday, "git called with an argument list (or a program started)",
		"Ask the store's operation for it (the git store's History, internal/gitstore), or add one there that says what it reads.")
}

// gitArgsCallers: what runs git with an argument list: the store's and
// gitrepo's functions, and each function declared above them that takes
// ...string or []string (of string itself: a list of ids, as the git
// store's Changes takes []storage.Version, is no git arguments) and hands it on to one of them in its arguments
// (f(args...), f(append(own, args...)...), f(paths, …); and so on, until
// none is new). Not one that makes its own list of what it is handed.
// Fails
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
		if gitArgsInterfaces(s, git) {
			grew = true
		}
	}
	return git
}

// The guard's spread reaches into the git store: a function there that
// takes ...string and hands it to gitrepo's Run (historyGit) is one that
// runs git, so a layer above that called such a wrapper would be caught;
// its Changes, which takes ids ([]storage.Version) and makes its own list,
// is not.
func TestGitArgsGuardSpreadsThroughTheGitStore(t *testing.T) {
	s := readTypedSource(t)
	git := gitArgsCallers(t, s)
	gitstore := typedSource.im.pkgs["zonewiki/internal/gitstore"]
	if gitstore == nil {
		t.Fatal("package gitstore wasn't read")
	}
	tn, _ := gitstore.Scope().Lookup("Store").(*types.TypeName)
	if tn == nil {
		t.Fatal("gitstore has no Store")
	}
	for name, want := range map[string]bool{"historyGit": true, "Changes": false} {
		obj, _, _ := types.LookupFieldOrMethod(types.NewPointer(tn.Type()), true, gitstore, name)
		if obj == nil {
			t.Fatalf("gitstore.Store has no method %s: name another", name)
		}
		if git[obj] != want {
			t.Errorf("gitstore.Store.%s counted as running git: %v, want %v", name, git[obj], want)
		}
	}
}

// gitArgsInterfaces marks each interface method the source calls or names,
// whatever declares the interface (a type, a parameter's interface{ … }, a
// type parameter's constraint), that a type with one of git's methods of
// that name implements, itself or as a pointer: a call through the
// interface is a call of the method (a wrapper's too, once it is marked).
// True where one is new.
func gitArgsInterfaces(s *source, git map[types.Object]bool) bool {
	grew, byName := false, map[string][]types.Type{}
	for g := range git {
		if recv := g.(*types.Func).Signature().Recv(); recv != nil {
			byName[g.Name()] = append(byName[g.Name()], recv.Type())
		}
	}
	for _, obj := range s.info.Uses {
		m, ok := obj.(*types.Func)
		if !ok || byName[m.Name()] == nil || git[m] || m.Signature().Recv() == nil {
			continue
		}
		iface, ok := m.Signature().Recv().Type().Underlying().(*types.Interface)
		if !ok {
			continue
		}
		for _, recv := range byName[m.Name()] {
			if types.Implements(recv, iface) || types.Implements(types.NewPointer(recv), iface) {
				git[m], grew = true, true
				break
			}
		}
	}
	return grew
}

// gitArgsStringLists: fd's parameters that are lists of strings (...string
// or []string, of the type string itself: not of a named type such as
// storage.Version), and each list of strings in its body that one of them is
// copied into (own := args, own = append(own, args...), copy(own, args),
// var own = slices.Clone(args); and so on, until none is new).
func gitArgsStringLists(s *source, fd *ast.FuncDecl) map[types.Object]bool {
	lists := map[types.Object]bool{}
	isList := func(obj types.Object) bool {
		if obj == nil {
			return false
		}
		sl, ok := obj.Type().Underlying().(*types.Slice)
		if !ok {
			return false
		}
		b, ok := types.Unalias(sl.Elem()).(*types.Basic)
		return ok && b.Kind() == types.String
	}
	for _, field := range fd.Type.Params.List {
		for _, name := range field.Names {
			if isList(s.info.Defs[name]) {
				lists[s.info.Defs[name]] = true
			}
		}
	}
	names := func(e ast.Expr) bool {
		found := false
		ast.Inspect(e, func(n ast.Node) bool {
			if id, ok := n.(*ast.Ident); ok && lists[s.info.Uses[id]] {
				found = true
			}
			return !found
		})
		return found
	}
	for grew := len(lists) > 0; grew; {
		grew = false
		into := func(lhs ast.Expr, rhs ...ast.Expr) {
			id, ok := ast.Unparen(lhs).(*ast.Ident)
			if !ok {
				return
			}
			obj := s.info.Defs[id]
			if obj == nil {
				obj = s.info.Uses[id]
			}
			if !isList(obj) || lists[obj] || !slices.ContainsFunc(rhs, names) {
				return
			}
			lists[obj], grew = true, true
		}
		ast.Inspect(fd.Body, func(n ast.Node) bool {
			switch x := n.(type) {
			case *ast.AssignStmt:
				for i, lhs := range x.Lhs {
					if len(x.Lhs) == len(x.Rhs) {
						into(lhs, x.Rhs[i])
					} else {
						into(lhs, x.Rhs...)
					}
				}
			case *ast.ValueSpec:
				for i, name := range x.Names {
					if len(x.Names) == len(x.Values) {
						into(name, x.Values[i])
					} else {
						into(name, x.Values...)
					}
				}
			case *ast.CallExpr:
				if id, ok := ast.Unparen(x.Fun).(*ast.Ident); ok && len(x.Args) == 2 {
					if b, ok := s.info.Uses[id].(*types.Builtin); ok && b.Name() == "copy" {
						into(x.Args[0], x.Args[1])
					}
				}
			}
			return true
		})
	}
	return lists
}

// gitArgsToday: today's calls with an argument list for git above the
// store, by function, with how many; ZONE_GUARD_LIST=1 go test -run
// TestGitIsAskedThroughTheStore -v prints what the source has.
// The history reads of 6.2 (a page's log, its renames, its uncommitted
// change, the mentions' earlier text) have none any more, nor access's
// reads of the past and a name's (6.4-A), nor search, merge and the
// uploads' cleanup (6.4-C1), nor the last-change scan and the tasks'
// checks (6.4-C2); the 19 left: the upgrade's, which runs once at start
// (frozen), import and export's (another repository than the wiki's),
// and stty.
var gitArgsToday = map[string]int{
	"internal/people/users.go EchoOff":     1, // stty, not git: a password typed at the terminal isn't echoed
	"transfer.go checkedOutSize":           1, // import and export: another repository than the wiki's (transferGit)
	"transfer.go exportRun.cloneWiki":      3, // the copy's files checked out apart from the clone, once its attributes are written
	"transfercut.go exportRun.catchUp":     3, // export: its copies of the repositories, not the wiki's (the new commits fetched into them)
	"transfercut.go lastCommit":            1, // export: HEAD of a repository and of its copy, held against each other
	"transfer.go importRun.fetchHistory":   1,
	"transfer.go importRun.fetchRepo":      1,
	"transfer.go notInGit":                 1,
	"formatstill.go formatRun.uncommitted": 1, // the format's stage (P1-P5): the old repo's leftovers, asked before they are committed and again before the switch; its head listed; each space's repo made and verified (transferGit)
	"formatstage.go formatRun.oldHead":     1,
	"formatstage.go formatRun.commitLeft":  1, // P1's add and commit, let finish (no stop context): never killed in the live repo
	"formatstage.go formatRun.git":         1,
	"formatstage.go formatRun.headFiles":   1,
	"formatstage.go formatRun.stageRepos":  1,
	"formatstage.go formatRun.verify":      1,
	"format.go formatOS":                   1, // the format's checks of a stopped wiki before it writes: its git dir, status and files (transferGit)
	"transfer.go transferGit":              1,
}
