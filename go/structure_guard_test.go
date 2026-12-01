package main

import (
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
	"os"
	"strings"
	"testing"
)

// Two ratchets on the code's structure. Neither says how Zonewiki behaves:
// they keep two things that make the code hard to change and to test from
// growing while they are taken apart, a step at a time.
//
// What the process keeps: a variable at the top of a file that changes
// while Zonewiki runs (a setting read at start, a cache, a lock, a count) is
// state of the process, not of a wiki. A test can't have two of it, one
// test's leftovers are the next one's start, and a second wiki in one
// process would share it. So the state that is there today is listed, by
// name, and a new one fails: what a wiki keeps is a field of Wiki (wiki.go),
// where the listed ones move, one by one.
//
// Long functions: a function over maxFuncLines lines is listed with its
// length, and may get shorter, never longer; no new one joins the list.
//
// Both lists are today's exceptions and only get shorter: an entry whose
// variable is gone, or isn't state any more, or whose function fits now,
// fails until it is taken out.

// maxFuncLines: what a function may have, from its func to its closing
// brace, without being listed in TestNoFunctionGetsLonger.
const maxFuncLines = 100

// TestTheProcessKeepsNoNewState: the variables at the top of a file, in the
// package and in go/internal/, that are state (isState says which), are
// the ones listed in processState, no more and no fewer.
func TestTheProcessKeepsNoNewState(t *testing.T) {
	s, _ := readTypedSource(t)
	found := map[string]string{}
	for where, why := range stateVars(s) {
		found[where] = why
	}
	if os.Getenv("ZONE_GUARD_LIST") != "" {
		t.Log("\n" + listed(found, func(where string) string { return fmt.Sprintf("%q,", where) }))
	}
	today := map[string]bool{}
	for _, where := range processState {
		if today[where] {
			t.Errorf("%s is listed twice", where)
		}
		today[where] = true
	}
	for _, where := range sortedKeys(found) {
		if !today[where] {
			t.Errorf("%s: a variable at the top of a file that is state of the process (%s), and not among today's.\n"+
				"What a wiki keeps (a cache, a lock, a count, a setting) is a field of Wiki (wiki.go), "+
				"so that a test has its own and two wikis in one process share nothing. "+
				"A table that never changes isn't counted: make it one (no assignment, no pointer, no lock).",
				where, found[where])
		}
	}
	for _, where := range processState {
		if _, ok := found[where]; !ok {
			t.Errorf("%s: listed in processState, and it is gone or no state any more. The list only gets shorter: take the entry out.", where)
		}
	}
}

// TestNoFunctionGetsLonger: the functions over maxFuncLines lines, in the
// package and in go/internal/, are the ones longFuncs lists, none longer
// than it says.
func TestNoFunctionGetsLonger(t *testing.T) {
	s, _ := readTypedSource(t)
	found := map[string]int{}
	for name, f := range s.files {
		for _, d := range f.Decls {
			fn, ok := d.(*ast.FuncDecl)
			if !ok || fn.Body == nil {
				continue
			}
			lines := s.fset.Position(fn.End()).Line - s.fset.Position(fn.Pos()).Line + 1
			if lines > maxFuncLines {
				found[name+" "+declared(fn)[0].name] = lines
			}
		}
	}
	if os.Getenv("ZONE_GUARD_LIST") != "" {
		t.Log("\n" + listed(found, func(where string) string { return fmt.Sprintf("%q: %d,", where, found[where]) }))
	}
	for _, where := range sortedKeys(found) {
		lines, limit := found[where], longFuncs[where]
		switch {
		case limit == 0:
			t.Errorf("%s: %d lines, over the %d a function may have, and not among today's long ones.\n"+
				"Split it: the steps as functions of their own (read what is asked, check, work out what to do, do it), "+
				"a table where a switch or a row of calls repeats.", where, lines, maxFuncLines)
		case lines > limit:
			t.Errorf("%s: %d lines, where the list of today's long functions has %d: it may get shorter, not longer.\n"+
				"Put what is new in a function of its own, or take a step of this one out with it.", where, lines, limit)
		}
	}
	for _, where := range sortedKeys(longFuncs) {
		if found[where] == 0 {
			t.Errorf("%s: listed in longFuncs, and it is gone or within %d lines now. The list only gets shorter: take the entry out.",
				where, maxFuncLines)
		}
	}
}

// stateVars: the variables at the top of the source's files that are state
// of the process, each as "file.go name" (a file of go/internal/ by its
// path from go/) with why it counts.
//
// A variable is state when the code changes it after it is made:
//
//   - it, a field or an element of it is assigned (v = …, v.f = …, v[k] = …,
//     *v = …, v++) or its address taken (&v, &v.f);
//   - it is handed to delete or clear;
//   - a method that takes a pointer is called on it where it is a value
//     (cache.put(…) of a var cache someCache), since such a method may
//     change it;
//
// or when its type says that it is there to change: a pointer (but to a
// regular expression, which nothing changes once compiled), a channel, a
// type of package sync or sync/atomic, or a struct or array of the code's
// own that holds one. So a lock counts though nobody assigns it, and a
// table that is only read (a slice of keys, a map of names, a compiled
// pattern, an error to compare with) doesn't.
//
// Not seen: a variable only the tests change (now, environ, a timeout made
// short), which is a test's knob; a map or slice changed through another
// name (m := table; m[k] = v) or inside a function it is handed to; and
// what a function keeps in a closure instead of a variable
// (sync.OnceValue's result is a function: the variable holding it doesn't
// count, the value behind it never changes once made).
func stateVars(s *source) map[string]string {
	vars := map[types.Object]string{}
	for name, f := range s.files {
		for _, d := range f.Decls {
			gen, ok := d.(*ast.GenDecl)
			if !ok || gen.Tok != token.VAR {
				continue
			}
			for _, spec := range gen.Specs {
				for _, id := range spec.(*ast.ValueSpec).Names {
					if obj := s.info.Defs[id]; obj != nil && id.Name != "_" {
						vars[obj] = name + " " + id.Name
					}
				}
			}
		}
	}
	state := map[string]string{}
	for obj, where := range vars {
		if holdsState(obj.Type(), map[types.Type]bool{}) {
			state[where] = "its type is one that changes: " + types.TypeString(obj.Type(), func(p *types.Package) string { return p.Name() })
		}
	}
	changed := func(e ast.Expr, how string) {
		if obj := s.rootVar(e); obj != nil {
			if where, ok := vars[obj]; ok && state[where] == "" {
				p := s.fset.Position(e.Pos())
				state[where] = fmt.Sprintf("%s at %s:%d", how, p.Filename, p.Line)
			}
		}
	}
	for _, f := range s.files {
		ast.Inspect(f, func(n ast.Node) bool {
			switch x := n.(type) {
			case *ast.AssignStmt:
				if x.Tok != token.DEFINE {
					for _, lhs := range x.Lhs {
						changed(lhs, "assigned")
					}
				}
			case *ast.IncDecStmt:
				changed(x.X, "assigned")
			case *ast.RangeStmt:
				if x.Tok == token.ASSIGN {
					for _, e := range []ast.Expr{x.Key, x.Value} {
						if e != nil {
							changed(e, "assigned")
						}
					}
				}
			case *ast.UnaryExpr:
				if x.Op == token.AND {
					changed(x.X, "its address taken")
				}
			case *ast.CallExpr:
				if id, ok := x.Fun.(*ast.Ident); ok && (id.Name == "delete" || id.Name == "clear") && len(x.Args) > 0 {
					if _, builtin := s.info.Uses[id].(*types.Builtin); builtin {
						changed(x.Args[0], "handed to "+id.Name)
					}
				}
				sel, ok := x.Fun.(*ast.SelectorExpr)
				if !ok {
					break
				}
				if selection := s.info.Selections[sel]; selection != nil && selection.Kind() == types.MethodVal {
					recv := selection.Obj().(*types.Func).Type().(*types.Signature).Recv()
					_, wantsPointer := recv.Type().(*types.Pointer)
					_, isPointer := types.Unalias(s.info.Types[sel.X].Type).Underlying().(*types.Pointer)
					if wantsPointer && !isPointer {
						changed(sel.X, "a method that takes a pointer ("+sel.Sel.Name+") called on it")
					}
				}
			}
			return true
		})
	}
	return state
}

// rootVar: the variable an expression starts from, through fields, elements,
// slices and pointers (v, v.f, v[k], v[a:b], *v, (v)); a variable of another
// package by its name there (pkg.v). nil when it starts from something else
// (a call's result, a literal).
func (s *source) rootVar(e ast.Expr) types.Object {
	for {
		switch x := e.(type) {
		case *ast.ParenExpr:
			e = x.X
		case *ast.StarExpr:
			e = x.X
		case *ast.IndexExpr:
			e = x.X
		case *ast.SliceExpr:
			e = x.X
		case *ast.SelectorExpr:
			if id, ok := x.X.(*ast.Ident); ok {
				if _, pkg := s.info.Uses[id].(*types.PkgName); pkg {
					e = x.Sel
					continue
				}
			}
			e = x.X
		case *ast.Ident:
			if v, ok := s.info.Uses[x].(*types.Var); ok {
				return v
			}
			return nil
		default:
			return nil
		}
	}
}

// holdsState: a type whose values are there to change: a pointer (but to a
// compiled regular expression), a channel, a type of sync or sync/atomic,
// and a struct or array of the code's own with one inside. Another
// package's type is taken as a value (a time, a template's functions):
// what is in it is that package's.
func holdsState(t types.Type, seen map[types.Type]bool) bool {
	t = types.Unalias(t)
	if seen[t] {
		return false
	}
	seen[t] = true
	switch x := t.(type) {
	case *types.Named:
		pkg := x.Obj().Pkg()
		switch {
		case pkg == nil:
			return false
		case pkg.Path() == "sync" || pkg.Path() == "sync/atomic":
			return true
		case pkg.Path() == "main" || strings.HasPrefix(pkg.Path(), "zonewiki/"):
			return holdsState(x.Underlying(), seen)
		}
		return false
	case *types.Pointer:
		if named, ok := types.Unalias(x.Elem()).(*types.Named); ok && named.Obj().Pkg() != nil &&
			named.Obj().Pkg().Path() == "regexp" && named.Obj().Name() == "Regexp" {
			return false
		}
		return true
	case *types.Chan:
		return true
	case *types.Struct:
		for i := range x.NumFields() {
			if holdsState(x.Field(i).Type(), seen) {
				return true
			}
		}
	case *types.Array:
		return holdsState(x.Elem(), seen)
	}
	return false
}

// listed: a found list as the lines of its Go literal (ZONE_GUARD_LIST=1
// go test -run 'TestTheProcessKeepsNoNewState|TestNoFunctionGetsLonger' -v
// prints both), to compare with what is listed here, not to paste over it
// after a change that added to it.
func listed[V any](found map[string]V, line func(where string) string) string {
	var b strings.Builder
	for _, where := range sortedKeys(found) {
		b.WriteString("\t" + line(where) + "\n")
	}
	return b.String()
}

// processState: today's state of the process, each "file.go name". A step
// that makes one a field of Wiki (wiki.go) takes its line out.
var processState = []string{
	"access.go imports",
	"admin.go settingsAuthor",
	"config.go cfg",
	"configfile.go current",
	"configfile.go draining",
	"configfile.go flightDone",
	"configfile.go flightMu",
	"configfile.go inFlight",
	"configfile.go lastLook",
	"configfile.go lastStat",
	"configfile.go reloadMu",
	"configfile.go settingsErr",
	"configfile.go waiting",
	"configfile.go waits",
	"digest.go digestKick",
	"digest.go digestState",
	"digest.go digestsRunning",
	"digest.go wakeWritten",
	"email.go confirmsMu",
	"gitstore.go commitMu",
	"gitstore.go deletions",
	"gitstore.go grepPerl",
	"gitstore.go packing",
	"grants.go grantsCache",
	"grants.go grantsMu",
	"imports.go importsMu",
	"internal/encoder/workspace.go workspaces",
	"internal/taskfiles/taskfiles.go changes",
	"internal/taskfiles/taskfiles.go parsed",
	"internal/taskfiles/taskfiles.go parses",
	"internal/textsearch/search.go analyzeCache",
	"internal/textsearch/search.go analyzeMu",
	"internal/textsearch/search.go stopwords",
	"lastchange.go lastCommitGits",
	"lastchange.go lastCommits",
	"lastchange.go scannedCommits",
	"links.go linksMade",
	"links.go linksMu",
	"links.go welcomeThrottle",
	"manual.go docsDir",
	"manual.go manualIndex",
	"markdown.go blockRenderers",
	"markdown.go inlineRenderers",
	"mcpfiles.go uploadTickets",
	"merge.go drafts",
	"merge.go draftsMu",
	"merge.go givenBases",
	"merge.go writtenBases",
	"oauth.go authCodes",
	"pageops.go pagesMu",
	"pages.go metaCache",
	"pages.go metaMu",
	"pages.go metaPruned",
	"pages.go noshareCache",
	"pages.go noshareMu",
	"pages.go pageWalks",
	"pages.go wikiRoots",
	"retrieval.go chunkDocCache",
	"retrieval.go chunkIndexCache",
	"retrieval.go docTexts",
	"retrieval.go goneDoc",
	"retrieval.go pageReads",
	"retrieval.go queryLogMu",
	"retrieval.go searchDocCache",
	"retrieval.go searchIndexCache",
	"retrieval.go taskDocs",
	"retrieval.go viewTokens",
	"retrieval.go writeIndexFiles",
	"security.go forwarders",
	"security.go loginThrottle",
	"security.go mcpThrottle",
	"security.go refusedHosts",
	"security.go sessionKey",
	"server.go handedSocket",
	"server.go idle",
	"server.go onSocket",
	"server.go publicDir",
	"signout.go signedOut",
	"signup.go removedMu",
	"signup.go signupsByClient",
	"signup.go signupsInAll",
	"spool.go spoolMu",
	"static.go gzipped",
	"storage.go used",
	"taskby.go seenBy",
	"tasklogic.go taskFiles",
	"tasks.go brought",
	"taskseen.go seenStore",
	"taskseen.go seenWrite",
	"tasksembed.go countsKept",
	"tasksembed.go mineScopeParams",
	"tasksembed.go updatesParams",
	"tasksetup.go tasksSetUp",
	"uploads.go inlineTypes",
	"uploads.go unsavedFiles",
	"uploads.go uploadMu",
	"usage.go usageStats",
	"users.go keySlots",
	"users.go keysDerived",
	"views.go changeLookups",
	"views.go fileKinds",
	"views.go pageChanges",
	"views.go partials",
	"views.go views",
	"watch.go watchStore",
	"wiki.go wk", // the one way to a wiki's state, until every function is handed its wiki (Wiki, wiki.go)
}

// longFuncs: today's functions over maxFuncLines lines, each with the
// lines it may have at most.
var longFuncs = map[string]int{
	"changes.go undoOffers":                       142,
	"configfile.go loadSettings":                  189,
	"configfile.go settingsChange":                101,
	"digest.go digest.mail":                       103,
	"embed.go semanticIndex.doSync":               138,
	"eval.go evalMain":                            101,
	"gitstore.go commitPaths":                     111,
	"internal/encoder/encoder.go Model.load":      106,
	"internal/textsearch/indexfile.go MergeIndex": 117,
	"mcptasks.go mcpTaskText":                     101,
	"mcptasks.go searchTasks":                     156,
	"mcptasks.go taskFields":                      112,
	"mcptasks.go tasksBatchTool":                  115,
	"mcptasks.go updateTaskTool":                  110,
	"oauth.go oauthAuthorize":                     108,
	"pageops.go undoChangesOp":                    262,
	"routes.go apiSave":                           106,
	"routes.go editPage":                          112,
	"routes.go tasksPage":                         140,
	"routes.go viewPage":                          111,
	"server.go main":                              184,
	"tasklists.go deleteListOp":                   103,
	"tasklists.go renameListOp":                   172,
	"tasklogic.go newsAllIn":                      105,
	"tasks.go updateTaskLocked":                   115,
	"tasksapi.go apiImport":                       125,
	"tasksapi.go tasksRoutes":                     215,
	"tasksembed.go buildTasksEmbed":               153,
	"transfer.go exportMain":                      132,
	"transfer.go importMain":                      255,
}
