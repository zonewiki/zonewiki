package main

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/wiki"
)

// Three ratchets on the code's structure. None says how Zonewiki behaves:
// they keep what makes the code hard to change and to test from growing
// while it is taken apart, a step at a time.
//
// What the process keeps: a variable at the top of a file that changes
// while Zonewiki runs (a setting read at start, a cache, a lock, a count) is
// state of the process, not of a wiki. A test can't have two of it, one
// test's leftovers are the next one's start, and a second wiki in one
// process would share it. So what a wiki keeps is a field of Wiki (wiki.go),
// and a new variable that is state fails. What is left is listed by name:
// what the process keeps on purpose, for every wiki it serves, each with
// its reason (processOwn), and a listener's few that wait for a process
// that serves several wikis (processState).
//
// Long functions: a function over maxFuncLines lines is listed with its
// length, and may get shorter, never longer; no new one joins the list.
//
// Complex functions: the same for a function whose cyclomatic complexity
// (complexity says how it is counted) is over maxComplexity.
//
// The lists are today's exceptions and only get shorter: an entry whose
// variable is gone, or isn't state any more, or whose function fits now,
// fails until it is taken out.

// maxFuncLines: what a function may have, from its func to its closing
// brace, without being listed in TestNoFunctionGetsLonger.
const maxFuncLines = 100

// maxComplexity: the cyclomatic complexity a function may have without
// being listed in TestNoFunctionGetsMoreComplex.
const maxComplexity = 15

// TestTheProcessKeepsNoNewState: the variables at the top of a file, in the
// package and in go/internal/, that are state (stateVars says which), are
// the ones listed in processOwn and processState, no more and no fewer.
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
	for _, where := range slices.Concat(processState, wiki.SortedKeys(processOwn)) {
		if today[where] {
			t.Errorf("%s is listed twice", where)
		}
		today[where] = true
	}
	for _, where := range wiki.SortedKeys(found) {
		if !today[where] {
			t.Errorf("%s: a variable at the top of a file that is state of the process (%s), and not among today's.\n"+
				"What a wiki keeps (a cache, a lock, a count, a setting) is a field of Wiki (wiki.go), "+
				"so that a test has its own and two wikis in one process share nothing. "+
				"A table that never changes isn't counted: make it one (made where it is declared, no assignment, no pointer, no lock). "+
				"What every wiki of the process is meant to share goes in processOwn, with the reason.",
				where, found[where])
		}
	}
	for where := range today {
		if _, ok := found[where]; !ok {
			t.Errorf("%s: listed in processState or processOwn, and it is gone or no state any more: take the entry out.", where)
		}
	}
}

// TestNoFunctionGetsLonger: the functions over maxFuncLines lines, in every
// Go file under go/ whatever its build constraints (readEveryGoFile), are
// the ones longFuncs lists, none longer than it says.
func TestNoFunctionGetsLonger(t *testing.T) {
	fset, files := readEveryGoFile(t)
	found := map[string]int{}
	for name, f := range files {
		for _, d := range f.Decls {
			fn, ok := d.(*ast.FuncDecl)
			if !ok || fn.Body == nil {
				continue
			}
			lines := fset.Position(fn.End()).Line - fset.Position(fn.Pos()).Line + 1
			if lines > maxFuncLines {
				keepFound(t, found, name+" "+declared(fn)[0].name, lines)
			}
		}
	}
	if os.Getenv("ZONE_GUARD_LIST") != "" {
		t.Log("\n" + listed(found, func(where string) string { return fmt.Sprintf("%q: %d,", where, found[where]) }))
	}
	for _, where := range wiki.SortedKeys(found) {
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
	for _, where := range wiki.SortedKeys(longFuncs) {
		if found[where] == 0 {
			t.Errorf("%s: listed in longFuncs, and it is gone or within %d lines now. The list only gets shorter: take the entry out.",
				where, maxFuncLines)
		}
	}
}

// TestNoFunctionGetsMoreComplex: the functions whose complexity is over
// maxComplexity, in every Go file under go/ whatever its build constraints
// (readEveryGoFile), are the ones complexFuncs lists, none more complex than
// it says.
func TestNoFunctionGetsMoreComplex(t *testing.T) {
	_, files := readEveryGoFile(t)
	found := map[string]int{}
	for name, f := range files {
		for _, d := range f.Decls {
			fn, ok := d.(*ast.FuncDecl)
			if !ok || fn.Body == nil {
				continue
			}
			if n := complexity(fn.Body); n > maxComplexity {
				keepFound(t, found, name+" "+declared(fn)[0].name, n)
			}
		}
	}
	if os.Getenv("ZONE_GUARD_LIST") != "" {
		t.Log("\n" + listed(found, func(where string) string { return fmt.Sprintf("%q: %d,", where, found[where]) }))
	}
	for _, where := range wiki.SortedKeys(found) {
		n, limit := found[where], complexFuncs[where]
		switch {
		case limit == 0:
			t.Errorf("%s: complexity %d, over the %d a function may have, and not among today's complex ones.\n"+
				"Split it: decisions moved into functions with a name or into a table, early returns rather than nested branches, "+
				"a function for each case of a big switch.", where, n, maxComplexity)
		case n > limit:
			t.Errorf("%s: complexity %d, where the list of today's complex functions has %d: it may get simpler, not more complex.\n"+
				"Put the new decision in a function of its own, or take one of this one's out with it.", where, n, limit)
		}
	}
	for _, where := range wiki.SortedKeys(complexFuncs) {
		if found[where] == 0 {
			t.Errorf("%s: listed in complexFuncs, and it is gone or within complexity %d now. The list only gets shorter: take the entry out.",
				where, maxComplexity)
		}
	}
}

// keepFound: a function over a limit, by its file and name, in found.
// Two of a file with one name (init twice, a method of Wiki and a function,
// both named as the function) would be one entry, which one of them could
// grow behind: that fails.
func keepFound(t *testing.T, found map[string]int, where string, n int) {
	t.Helper()
	if _, twice := found[where]; twice {
		t.Errorf("%s: two functions of the file have this name and are both over the limit, which the list can't tell apart: "+
			"rename one, or merge them.", where)
	}
	found[where] = n
}

// readEveryGoFile: every .go file under go/ but the tests, testdata/ and
// generated files, by its path from go/, whatever its build constraints say:
// a file go build leaves out on this machine (filelock_other.go, a kernel
// behind a GOEXPERIMENT) is code someone keeps all the same, so the limits
// on functions hold there too. Parsed only, not type-checked: two files of a
// package for two systems declare the same names.
func readEveryGoFile(t *testing.T) (*token.FileSet, map[string]*ast.File) {
	t.Helper()
	fset, files := token.NewFileSet(), map[string]*ast.File{}
	err := filepath.WalkDir(".", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if d.Name() == "testdata" {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") {
			return nil
		}
		f, err := parser.ParseFile(fset, p, nil, parser.ParseComments)
		if err != nil {
			return err
		}
		if !ast.IsGenerated(f) {
			files[filepath.ToSlash(p)] = f
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walking go/: %v", err)
	}
	if len(files) < 100 {
		t.Fatalf("only %d Go files found under go/: the walk looked in the wrong place", len(files))
	}
	return fset, files
}

// complexity: a function body's cyclomatic complexity, 1 and one for each
// if, for, range, case clause and select clause but the default, && and ||.
// A function literal inside counts toward the function it is in.
func complexity(body *ast.BlockStmt) int {
	n := 1
	ast.Inspect(body, func(node ast.Node) bool {
		switch x := node.(type) {
		case *ast.IfStmt, *ast.ForStmt, *ast.RangeStmt:
			n++
		case *ast.CaseClause:
			if x.List != nil {
				n++
			}
		case *ast.CommClause:
			if x.Comm != nil {
				n++
			}
		case *ast.BinaryExpr:
			if x.Op == token.LAND || x.Op == token.LOR {
				n++
			}
		}
		return true
	})
	return n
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
// go test -run 'TestTheProcessKeepsNoNewState|TestNoFunctionGetsLonger|TestNoFunctionGetsMoreComplex' -v
// prints them), to compare with what is listed here, not to paste over it
// after a change that added to it.
func listed[V any](found map[string]V, line func(where string) string) string {
	var b strings.Builder
	for _, where := range wiki.SortedKeys(found) {
		b.WriteString("\t" + line(where) + "\n")
	}
	return b.String()
}

// processOwn: the state that is the process's on purpose, each "file.go
// name" with why: a second wiki in the same process is meant to share it, or
// it is a value that never changes and only looks like state to stateVars (a
// pointer). A new entry needs such a reason; what a wiki keeps is a field of
// Wiki instead.
var processOwn = map[string]string{
	"internal/wiki/gitstore.go grepPerl":          "what the installed git can do (grep -P), found out once",
	"internal/encoder/workspace.go workspaces":    "the model's scratch memory, a pool: as many as passes run at once, whichever wiki's",
	"internal/render/markdown.go blockRenderers":  "markdown renderers, a pool: a render sets what it needs and clears it",
	"internal/render/markdown.go inlineRenderers": "as blockRenderers",
	"internal/taskfiles/taskfiles.go changes":     "the writes of task files, counted by the folder's path: another wiki's folders are other paths",
	"internal/taskfiles/taskfiles.go parsed":      "task files parsed, kept by the file's path: another wiki's files are other paths",
	"internal/taskfiles/taskfiles.go parses":      "a count for the tests and the bench (how often a task file was parsed)",
	"internal/textsearch/search.go analyzeCache":  "a text's words and stems, by the text alone",
	"internal/textsearch/search.go analyzeMu":     "analyzeCache's lock",
	"internal/wiki/manual.go manualIndex":         "the index of Zonewiki's own docs, the same for every wiki",
	"internal/wiki/searchindex.go goneDoc":        "a marker that is compared, never changed",
	"internal/web/static.go gzipped":              "Zonewiki's own browser files, gzipped once: the same for every wiki",
	"internal/web/tasksembed.go mineScopeParams":  "a fixed value",
	"internal/web/tasksembed.go updatesParams":    "a fixed value",
	"internal/wiki/users.go KeySlots":             "how many password hashes the machine works out at once, whoever asks",
	"internal/wiki/users.go KeysDerived":          "a count for the tests (a login checks one password)",
	"internal/web/views.go partials":              "the parsed templates, fixed from the start",
}

// processState: what the process still keeps that is one listener's, not
// the machine's: where it serves its browser files and docs from, the
// socket it was handed, when it was last asked. One process serves one wiki
// today, so they are variables; a process that serves several wikis decides
// where they go (which of them is a wiki's, which the listener's). This
// list only gets shorter.
var processState = []string{
	"internal/wiki/files.go PublicDir",
	"internal/wiki/manual.go DocsDir",
	"internal/web/server.go HandedSocket",
	"internal/web/server.go idle",
	"internal/web/server.go OnSocket",
}

// longFuncs: today's functions over maxFuncLines lines, each with the
// lines it may have at most.
var longFuncs = map[string]int{}

// complexFuncs: today's functions over maxComplexity, each with the
// complexity it may have at most.
var complexFuncs = map[string]int{
	"commands.go configMain":                                32,
	"commands.go groupMain":                                 40,
	"commands.go userCommand.parse":                         36,
	"commands.go userCommand.remove":                        18,
	"commands.go userMain":                                  27,
	"eval.go evalMain":                                      18,
	"internal/encoder/encoder.go Model.load":                21,
	"internal/encoder/safetensors.go openTensors":           19,
	"internal/mcp/mcp.go Tools.HandleMCP":                   20,
	"internal/mcp/mcpfiles.go Tools.uploadFileTool":         25,
	"internal/mcp/mcpguides.go Tools.folderGuides":          17,
	"internal/mcp/mcpguides.go Tools.guidedFolders":         16,
	"internal/mcp/mcpguides.go Tools.readGuides":            18,
	"internal/mcp/mcpreplace.go Tools.replaceArgs":          20,
	"internal/mcp/mcpreplace.go parseTemplate":              31,
	"internal/mcp/mcptasks.go Tools.matchingTasks":          18,
	"internal/mcp/mcptasks.go Tools.mcpTaskText":            30,
	"internal/mcp/mcptasks.go Tools.tagHints":               20,
	"internal/mcp/mcptasks.go Tools.taskFields":             35,
	"internal/mcp/mcptasks.go Tools.taskSearchAsked":        22,
	"internal/mcp/mcptools.go Tools.history":                25,
	"internal/mcp/mcptools.go Tools.listPages":              22,
	"internal/mcp/mcptools.go Tools.recentChanges":          25,
	"internal/mcp/mcptools.go Tools.zoneHelp":               20,
	"internal/mcp/mcpwrite.go Tools.editPageTool":           16,
	"internal/mcp/mcpwrite.go Tools.fileNote":               22,
	"internal/mcp/mcpwrite.go Tools.writePage":              19,
	"internal/mdimport/convert.go converter.resolve":        20,
	"internal/mdimport/convert.go converter.wikilink":       21,
	"internal/mdtext/mdtext.go InlineMath":                  17,
	"internal/mdtext/mdtext.go NoteAsSection":               17,
	"internal/mdtext/mdtext.go ParseFrontmatter":            19,
	"internal/render/markdown.go tocLabel":                  25,
	"internal/render/markdown.go zoneTransformer.Transform": 30,
	"internal/semantic/embed.go Index.loadCache":            19,
	"internal/settingsfile/settingsfile.go Parse":           18,
	"internal/taskfiles/lists.go ParseRegistry":             21,
	"internal/taskfiles/taskfiles.go Store.ClosedPage":      18,
	"internal/taskfiles/taskfiles.go Store.writePlanned":    18,
	"internal/taskmodel/task.go Task.Same":                  32,
	"internal/textsearch/indexfile.go MergeIndex":           20,
	"internal/textsearch/indexfile.go fileStore.check":      23,
	"internal/textsearch/search.go Index.HaveAll":           16,
	"internal/textsearch/search.go Index.SearchWhere":       19,
	"internal/textsearch/search.go Index.expand":            18,
	"internal/textsearch/search.go ParseQuery":              16,
	"internal/textsearch/search.go Query.AcceptsWith":       17,
	"internal/textsearch/search.go matchSpans":              23,
	"internal/textsearch/search.go stem":                    17,
	"internal/tokenizer/tokenizer.go Load":                  21,
	"internal/tokenizer/tokenizer.go Tokenizer.bpe":         18,
	"internal/web/help.go Server.ManualMain":                19,
	"internal/web/help.go docLinks":                         16,
	"internal/web/importsweb.go Server.importUpload":        18,
	"internal/web/importsweb.go Server.readImportForm":      16,
	"internal/web/linksweb.go Server.welcomeRoute":          19,
	"internal/web/mcpweb.go Server.mcpEndpoint":             19,
	"internal/web/oauth.go Server.grantTokensFor":           16,
	"internal/web/oauth.go Server.oauthAuthorize":           16,
	"internal/web/password.go Server.passwordRoute":         16,
	"internal/web/render.go Server.taskRefHTML":             17,
	"internal/web/retrievalweb.go Server.doSearch":          27,
	"internal/web/routes.go Server.apiToggleCheckbox":       17,
	"internal/web/routes.go Server.createPage":              16,
	"internal/web/routes.go Server.editViewOf":              17,
	"internal/web/server.go Server.checks":                  25,
	"internal/web/spacesweb.go Server.spacesDone":           16,
	"internal/web/tasksapi.go Server.apiBatchComplete":      27,
	"internal/web/tasksapi.go Server.apiBatchUpdate":        24,
	"internal/web/tasksapi.go Server.apiRestore":            19,
	"internal/web/tasksapi.go Server.planImport":            17,
	"internal/web/tasksembed.go Server.buildTasksEmbed":     35,
	"internal/web/tasksembed.go Server.embedSettingsFor":    17,
	"internal/web/tasksembed.go Server.taskMore":            19,
	"internal/web/uploadsweb.go Server.apiUpload":           21,
	"internal/web/usageweb.go Server.usagePage":             19,
	"internal/web/views.go Server.currentModule":            17,
	"internal/web/views.go Server.moduleLinks":              24,
	"internal/web/views.go Server.page":                     16,
	"internal/wiki/changes.go UndoOffers":                   18,
	"internal/wiki/changes.go undoneTogether":               20,
	"internal/wiki/config.go LoadWiki":                      16,
	"internal/wiki/configfile.go fileGroups":                16,
	"internal/wiki/configfile.go fileUsers":                 29,
	"internal/wiki/configfile.go takeSettings":              16,
	"internal/wiki/configfile.go userChanges":               23,
	"internal/wiki/digest.go digest.mail":                   26,
	"internal/wiki/digest.go digestFor":                     17,
	"internal/wiki/digest.go sendDigests":                   16,
	"internal/wiki/gitstore.go GitLogAll":                   23,
	"internal/wiki/gitstore.go GrepPages":                   28,
	"internal/wiki/gitstore.go commitCandidates":            16,
	"internal/wiki/grants.go ReachSaid":                     16,
	"internal/wiki/imports.go UnpackImport":                 19,
	"internal/wiki/listfollow.go FollowListOp":              17,
	"internal/wiki/mail.go LoadMail":                        24,
	"internal/wiki/mail.go SendMail":                        16,
	"internal/wiki/merge.go CommitOthersDrafts":             23,
	"internal/wiki/notify.go TellAssigned":                  16,
	"internal/wiki/pageops.go checkFolderPages":             21,
	"internal/wiki/pageops.go ImportOp":                     23,
	"internal/wiki/pageops.go RenameTagOp":                  18,
	"internal/wiki/pageops.go applyUndo":                    16,
	"internal/wiki/pageops.go writePagesOp":                 16,
	"internal/wiki/place.go HistoryPlaceOf":                 18,
	"internal/wiki/retrieval.go Retrieve":                   29,
	"internal/wiki/searchdocs.go TaskSearchDocs":            20,
	"internal/wiki/searchdocs.go seedChunkDocs":             17,
	"internal/wiki/searchrank.go BestSections":              19,
	"internal/wiki/settingsedit.go saveConfig":              19,
	"internal/wiki/spacefile.go loadSpaceBook":              18,
	"internal/wiki/spaceops.go sightSaid":                   19,
	"internal/wiki/spaceview.go SpacesChanges":              18,
	"internal/wiki/taskby.go othersCommentsKept":            16,
	"internal/wiki/tasklists.go PlanListDelete":             42,
	"internal/wiki/tasklists.go listDeleteTarget":           19,
	"internal/wiki/tasklists.go moveListTo":                 16,
	"internal/wiki/tasklogic.go SanitizeSnapshot":           19,
	"internal/wiki/tasklogic.go newsReader.ofHistory":       36,
	"internal/wiki/tasks.go CreateTask":                     20,
	"internal/wiki/tasks.go MoveStatus":                     18,
	"internal/wiki/tasks.go applyList":                      32,
	"internal/wiki/tasks.go applyRecurrence":                22,
	"internal/wiki/tasks.go manualOrder.makeRoom":           24,
	"internal/wiki/tasks.go manualOrder.placeBetween":       17,
	"internal/wiki/tasks.go mayUndoTask":                    20,
	"internal/wiki/tasks.go movesIn":                        17,
	"internal/wiki/tasks.go movesTo":                        21,
	"internal/wiki/tasks.go taskUndoLocked":                 20,
	"internal/wiki/tasks.go updateTaskLocked":               19,
	"internal/wiki/taskseen.go historyWithSeen":             17,
	"internal/wiki/tasksetup.go repinSpaceGenerals":         19,
	"internal/wiki/tasksyntax.go CheckEmbedSettings":        22,
	"internal/wiki/tasksyntax.go ParseTaskFilter":           30,
	"internal/wiki/tasksyntax.go taskFilter.Matches":        31,
	"internal/wiki/tell.go TellPage":                        16,
	"internal/wiki/upgrade_spaces.go spacesMove.scanFormer": 17,
	"internal/wiki/upgrade_spaces.go spacesMoveDryRun":      18,
	"internal/wiki/upgrade_steps.go uncommittedSaves":       16,
	"internal/wiki/uploads.go moveFilesInto":                17,
	"internal/wiki/watch.go changeWatches":                  17,
	"internal/wikiarchive/unpack.go Unpack":                 19,
	"internal/wikiarchive/wikiarchive.go Read":              22,
	"transferstate.go importedWatch":                        26,
}

// The read-first docs: AGENTS.md and docs/structure.md are read by everyone
// who starts work on the code, and by an assistant on every task, which
// rereads them on every call. So they stay short: structure.md is a map
// (what each package and folder is for, where to look for which kind of
// thing), and what a single file is for is said in that file's own header
// comment, which TestEveryGoFileSaysWhatItIsFor keeps there.

// maxReadFirstBytes and maxStructureBytes: what AGENTS.md and
// docs/structure.md may have together, and structure.md alone.
const (
	maxReadFirstBytes = 46000
	maxStructureBytes = 16000
)

// TestReadFirstDocsStaySmall: AGENTS.md and docs/structure.md together
// within maxReadFirstBytes, structure.md alone within maxStructureBytes.
func TestReadFirstDocsStaySmall(t *testing.T) {
	size := func(name string) int {
		b, err := os.ReadFile(filepath.Join("..", name))
		if err != nil {
			t.Fatalf("reading %s: %v", name, err)
		}
		return len(b)
	}
	agents, structure := size("AGENTS.md"), size("docs/structure.md")
	const what = "Move the detail out: what one file is for goes in its header comment, how a feature behaves in its docs/spec/ file; " +
		"docs/structure.md says per package or folder what lives there and where to look."
	if structure > maxStructureBytes {
		t.Errorf("docs/structure.md has %d bytes, over the %d it may have. %s", structure, maxStructureBytes, what)
	}
	if agents+structure > maxReadFirstBytes {
		t.Errorf("AGENTS.md (%d bytes) and docs/structure.md (%d) have %d together, over the %d they may have. %s",
			agents, structure, agents+structure, maxReadFirstBytes, what)
	}
}

// headerExempt: the .go files under go/ that need no header comment
// (generated or vendored ones), by their path from go/. None today.
var headerExempt = map[string]bool{}

// TestEveryGoFileSaysWhatItIsFor: every .go file under go/ but the tests,
// testdata/ and headerExempt has a comment before or at its package clause
// that says what the file is for (build constraints and other //go: lines
// don't count).
func TestEveryGoFileSaysWhatItIsFor(t *testing.T) {
	fset := token.NewFileSet()
	seen := 0
	err := filepath.WalkDir(".", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if d.Name() == "testdata" {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") || headerExempt[filepath.ToSlash(p)] {
			return nil
		}
		f, err := parser.ParseFile(fset, p, nil, parser.PackageClauseOnly|parser.ParseComments)
		if err != nil {
			return err
		}
		seen++
		if !saysWhatItIsFor(f) {
			t.Errorf("%s: no comment before its package clause saying what the file is for.\n"+
				"Add one or two lines at its top (what lives here, and where to look for the rest); "+
				"docs/structure.md only maps the packages.", p)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walking go/: %v", err)
	}
	if seen < 100 {
		t.Fatalf("only %d Go files found under go/: the walk looked in the wrong place", seen)
	}
}

// saysWhatItIsFor: a file has text in a comment that ends at or before its
// package clause, other than //go: directives and // +build lines.
func saysWhatItIsFor(f *ast.File) bool {
	for _, g := range f.Comments {
		if g.Pos() > f.Package {
			break
		}
		for _, c := range g.List {
			text := strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(strings.TrimPrefix(c.Text, "//"), "/*"), "*/"))
			if text != "" && !strings.HasPrefix(c.Text, "//go:") && !strings.HasPrefix(text, "+build") &&
				!strings.HasPrefix(text, "Code generated") && !strings.HasPrefix(text, "SPDX-") {
				return true
			}
		}
	}
	return false
}
