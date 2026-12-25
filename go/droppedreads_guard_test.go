package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"slices"
	"testing"
)

// droppedReadsStd: the standard library's reads of a file or a folder, by
// the names go/types gives them.
var droppedReadsStd = []string{
	"os.ReadDir", "os.ReadFile", "os.Stat", "os.Lstat", "os.Open", "os.OpenFile", "os.OpenInRoot", "os.OpenRoot", "os.Readlink",
	"(*os.File).ReadDir", "(*os.File).Readdir", "(*os.File).Readdirnames", "(*os.File).Stat",
	"(*os.Root).Open", "(*os.Root).OpenFile", "(*os.Root).OpenRoot", "(*os.Root).ReadFile", "(*os.Root).Stat", "(*os.Root).Lstat", "(*os.Root).Readlink",
	"io/fs.ReadDir", "io/fs.ReadFile", "io/fs.Stat", "io/fs.Glob", "path/filepath.Glob", "path/filepath.EvalSymlinks",
}

// droppedReadsHarmless: the functions that may drop a read's error, how
// often, and why nothing wrong is shown, kept or written for it. A new entry
// says what the code does when the read fails, not that it won't.
var droppedReadsHarmless = map[string]struct {
	n   int
	why string
}{
	"commands.go userCommand.remove":                      {1, "logged by RevokeGrantsOf, and the sweep of users gone ends them"},
	"internal/web/admin.go Server.userRemoveRoute":        {1, "logged by RevokeGrantsOf, and the sweep of users gone ends them"},
	"internal/spaces/links.go UseLink":                    {1, "logged by RevokeGrantsOf; the connections from before the reset ended before it (resetEnds)"},
	"internal/spaces/spaceops.go SpaceNameTaken":          {1, "SpaceFileThere answers there with its error: the name is taken"},
	"internal/web/changesweb.go Server.changesVias":       {1, "logged by grantsOf; a filter's choices are fewer"},
	"internal/atomicfile/atomicfile.go DropTemps":         {1, "leftovers stay until the next start"},
	"internal/pages/cuttemps.go SweepAtStart":             {1, "leftovers stay until the next start"},
	"internal/pages/moveuploads.go DropStagedCopies":      {2, "leftovers stay until the next start"},
	"internal/wiki/imports.go SweepImports":               {1, "nothing is swept until the next import route"},
	"internal/wiki/imports.go DropImportsOf":              {2, "the import stays its user's until its hour is over"},
	"internal/wiki/imports.go UserImport":                 {1, "refused as one that isn't there"},
	"internal/gitstore/drafts.go DraftMap.NoteDraft":      {1, "draftHash answers draftUnread, which no file read bears out"},
	"internal/gitstore/drafts.go DraftMap.KeepDraft":      {1, "draftHash answers draftUnread, which no file read bears out"},
	"internal/search/searchindex.go groupIndexDirs":       {1, "an index is built anew instead of read; one no longer used stays until the next start"},
	"internal/store/configfile.go Store.StartSettings":    {1, "no state kept: the next look reads the file again"},
	"internal/store/mendhistories.go Store.mendHistories": {1, "a mark not read names no store: each is checked"},
	"internal/store/startfolder.go Store.unlistedTemp":    {1, "words for the log alone, the general ones then"},
	"internal/gitrepo/gitrepo.go Repo.packs":              {1, "nothing is joined"},
	"internal/gitrepo/gitrepo.go Repo.removeTemps":        {1, "leftovers stay until the next time"},
	"internal/gitrepo/headid.go packedID":                 {1, "HeadID's \"\": the id isn't told, which its callers take for that"},
	"internal/gitrepo/mendlogs.go historyMend.logs":       {1, "not harmless, open: logs unread are taken for logs with nothing to mend, and no commit is lost by it"},
	"internal/mcp/mcptools.go Tools.zoneHelp":             {1, "Zonewiki's own docs: a title is its name"},
	"internal/shared/manual.go ManualPages":               {2, "Zonewiki's own docs: a page is missing in Help"},
	"internal/shared/manual.go ManualTopics":              {1, "Zonewiki's own docs: a topic is missing in Help"},
	"internal/web/help.go Server.ManualMain":              {1, "Zonewiki's own docs: a picture is missing in Help"},
	"internal/web/help.go Server.manualNeighbours":        {1, "Zonewiki's own docs: a link's title is its name"},
	"internal/web/help.go specDocs":                       {1, "Zonewiki's own docs: a doc is missing in Help"},
	"main.go licenseFiles":                                {1, "files built into the binary"},
}

// TestNoReadsErrorIsDropped: no code takes what a read of a file or a folder
// gives and throws its error away (x, _ := os.ReadDir(dir)): a disk away or a
// folder without permission would read as "nothing there" (Code quality in
// AGENTS.md). A read is one of droppedReadsStd, or a function or method of
// Zonewiki's that calls one, itself or through another, and gives a value
// and an error (droppedReadsCalls). Both builds are read, the SQLite
// store's too. Where the error does no harm, droppedReadsHarmless says why.
//
// Not seen: an error taken and not looked at (err == nil alone, a walk's
// callback that answers nil), one of a call through an interface or a
// function's value, fs.ErrNotExist answered as empty where a link leads
// nowhere, and a Glob, which never says that it couldn't read a folder: a
// Glob whose error is taken passes, so ask os.ReadDir where that matters.
func TestNoReadsErrorIsDropped(t *testing.T) {
	found := map[string][]string{}
	for _, s := range []*source{readTypedSource(t), readTaggedSource(t)} {
		reads := droppedReadsCalls(s)
		for where, at := range s.outside(nil, func(n ast.Node) bool { return droppedReadsDrops(s, reads, n) }) {
			if len(at) > len(found[where]) {
				found[where] = at
			}
		}
	}
	for where, at := range found {
		if n := droppedReadsHarmless[where].n; len(at) > n {
			t.Errorf("%s drops the error of a read %d times, and droppedReadsHarmless allows %d (%v): handle it, as a failed read is not \"nothing there\" "+
				"(people.ListSpaceFiles tells the two apart for a folder); only where a failure can make nothing wrong, list it with why", where, len(at), n, at)
		}
	}
	for where, h := range droppedReadsHarmless {
		if len(found[where]) < h.n || h.n == 0 || h.why == "" {
			t.Errorf("%s: droppedReadsHarmless lists %d (%q), and the source has %d: lower it, or take the entry out", where, h.n, h.why, len(found[where]))
		}
	}
}

// Each plant the guard is to refuse is refused, a wrapped read too, and a
// read whose error is taken, or another call's dropped one, passes.
func TestDroppedReadsGuardRefusesItsPlants(t *testing.T) {
	typed := readTypedSource(t)
	for body, refused := range map[string]bool{
		`x, _ := os.ReadDir("d"); _ = x`:                  true,
		`x, _ := (os.ReadFile("f")); _ = x`:               true,
		`var x, _ = os.Stat("f"); _ = x`:                  true,
		`var x os.FileInfo; x, _ = os.Lstat("f"); _ = x`:  true,
		`if f, _ := os.Open("f"); f != nil { f.Close() }`: true,
		`x, _ := filepath.Glob("*"); _ = x`:               true,
		`var r *os.Root; x, _ := r.ReadFile("f"); _ = x`:  true,
		`x, _ := wrapped(); _ = x`:                        true,
		`x, _ := twice(); _ = x`:                          true,
		`x, _ := store{}.read(); _ = x`:                   true,
		`x, err := os.ReadDir("d"); _, _ = x, err`:        false,
		`_, err := os.Stat("f"); _ = err`:                 false,
		`x, _ := filepath.Abs("f"); _ = x`:                false,
		`_ = os.Remove("f")`:                              false,
		`os := own{}; x, _ := os.ReadDir("d"); _ = x`:     false,
	} {
		s := &source{t: t, fset: token.NewFileSet(), files: map[string]*ast.File{}, info: &types.Info{Defs: map[*ast.Ident]types.Object{}, Uses: map[*ast.Ident]types.Object{}}}
		f, err := parser.ParseFile(s.fset, "x.go", `package x

import ("os"; "path/filepath")

type store struct{}
type own struct{}

func (store) read() ([]byte, error) { return os.ReadFile("f") }
func (own) ReadDir(string) (int, error) { return 0, nil }
func wrapped() ([]byte, error) { return os.ReadFile("f") }
func twice() (int, error) { b, err := wrapped(); return len(b), err }

var _ = filepath.Abs

func plant() { `+body+` }
`, parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := (&types.Config{Importer: typed.im}).Check("x", s.fset, []*ast.File{f}, s.info); err != nil {
			t.Fatalf("%s: %v", body, err)
		}
		s.files["x.go"] = f
		reads := droppedReadsCalls(s)
		if found := s.outside(nil, func(n ast.Node) bool { return droppedReadsDrops(s, reads, n) }); (len(found["x.go plant"]) == 1) != refused {
			t.Errorf("%s: found %v, want refused %v", body, found, refused)
		}
	}
}

// droppedReadsCalls: the names (types.Func's FullName) of the reads: the
// standard library's, and every function of the source that gives a value and
// an error and calls one of them, or one that does.
func droppedReadsCalls(s *source) map[string]bool {
	reads := map[string]bool{}
	for _, name := range droppedReadsStd {
		reads[name] = true
	}
	calls := map[string][]string{} // a function that gives a value and an error -> what it calls
	for _, f := range s.files {
		for _, d := range f.Decls {
			fd, ok := d.(*ast.FuncDecl)
			if !ok || fd.Body == nil {
				continue
			}
			fn, _ := s.info.Defs[fd.Name].(*types.Func)
			if fn == nil || !droppedReadsGivesError(fn) {
				continue
			}
			ast.Inspect(fd.Body, func(n ast.Node) bool {
				if call, ok := n.(*ast.CallExpr); ok {
					calls[fn.FullName()] = append(calls[fn.FullName()], droppedReadsCallee(s, call))
				}
				return true
			})
		}
	}
	for grown := true; grown; {
		grown = false
		for name, called := range calls {
			if !reads[name] && slices.ContainsFunc(called, func(c string) bool { return reads[c] }) {
				reads[name], grown = true, true
			}
		}
	}
	return reads
}

// droppedReadsGivesError: fn gives a value or more and, last, an error.
func droppedReadsGivesError(fn *types.Func) bool {
	res := fn.Signature().Results()
	return res.Len() > 1 && types.Identical(res.At(res.Len()-1).Type(), types.Universe.Lookup("error").Type())
}

// droppedReadsCallee: the full name of the function or method call calls,
// "" for a function's value or a conversion.
func droppedReadsCallee(s *source, call *ast.CallExpr) string {
	var id *ast.Ident
	switch fun := ast.Unparen(call.Fun).(type) {
	case *ast.Ident:
		id = fun
	case *ast.SelectorExpr:
		id = fun.Sel
	}
	if fn, ok := s.info.Uses[id].(*types.Func); ok {
		return fn.Origin().FullName()
	}
	return ""
}

// droppedReadsDrops: n takes what one of reads gives, its error as _.
func droppedReadsDrops(s *source, reads map[string]bool, n ast.Node) bool {
	var names, values []ast.Expr
	switch x := n.(type) {
	case *ast.AssignStmt:
		names, values = x.Lhs, x.Rhs
	case *ast.ValueSpec:
		for _, name := range x.Names {
			names = append(names, name)
		}
		values = x.Values
	}
	if len(values) != 1 || len(names) < 2 {
		return false
	}
	last, _ := names[len(names)-1].(*ast.Ident)
	call, _ := ast.Unparen(values[0]).(*ast.CallExpr)
	return last != nil && last.Name == "_" && call != nil && reads[droppedReadsCallee(s, call)]
}
