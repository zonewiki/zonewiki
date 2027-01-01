package guards

import (
	"cmp"
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"maps"
	"slices"
	"strings"
	"testing"
)

// namedRow: names that only the places in may write, why, and what else to
// do. A place is a folder and what is under it ("internal/web/"), a file, or
// a function of a file ("internal/access/pagepaths.go (*Access).wikiPages"),
// which may only call the name, not hand it on.
type namedRow struct {
	names   []string
	in      []string
	why     string
	instead string
	// of: the package that declares each of the names, from go/, or one of
	// Go's own ("net/http"); on: its types that each have them as a method,
	// nil for names of the package's own.
	of string
	on []string
	// onlyOf: other things have the name too: where the types are known, only
	// of's counts.
	onlyOf bool
}

// namedOnly: what is named only in a few places, since a use elsewhere
// compiles and passes a question or a lock by.
var namedOnly = []namedRow{
	{names: []string{"SplitStores"}, of: "internal/store", on: []string{"Store"}, in: []string{"internal/wiki/wikitest/spacestores.go"},
		why:     "it changes the stores under a running wiki, which are set as it starts",
		instead: "Only a test splits a wiki, through wikitest.OnStores."},
	{names: []string{"PagesByHand"}, of: "internal/store", on: []string{"Store"}, in: []string{"internal/wiki/wikitest/wikitest.go"},
		why:     "it writes pages with no access check, author, hook or page lock, and on SQLite closes them under a running wiki",
		instead: "Only a test puts pages in by hand, through wikitest's New; land a write through the wiki."},
	{names: []string{"ShaRE"}, of: "internal/history", in: []string{"internal/history/", "transferstate.go"}, // an imported git repository's watch marks
		why:     "a store that names its versions otherwise (the SQLite store, in decimal) would have every revision, diff and restore refused",
		instead: "Ask storage.VersionForm (or Shared.Version, Shared.PageVersion) before a version handed in reaches the history."},
	{names: []string{"OpenPages"}, of: "internal/store", on: []string{"Store"}, in: []string{"internal/access/pagepaths.go (*Access).wikiPages"},
		why:     "the store keeps the name rules of its first opening, so another caller's would hold for the access layer's pages",
		instead: "Ask Access.PageStore for the pages, which opens them on the access layer's name rules."},
	{names: []string{"NewsAllAs", "NewsIn", "NewsAllIn"}, of: "internal/tasklogic", in: []string{"internal/tasklogic/", "internal/tasks/"},
		why:     "it tells a task's news to whoever its caller says the reader is, past the wiki's Private check",
		instead: "Ask the wiki (NewsFor, NewsAll), which asks who they are to the task."},
	{names: []string{"Words"}, of: "internal/embeds", on: []string{"Kind", "Kinds"}, onlyOf: true, in: []string{"internal/embeds/", "internal/search/"},
		why:     "it reads the tasks of any page it is handed, asking no one; search filters its texts by reader",
		instead: "Name of the kinds what reads no task (Strip, IsEmbed), or show the page's text to its reader through the renderer."},
	{names: []string{"WithPagesLocked"}, of: "internal/shared", on: []string{"Shared"}, in: []string{"internal/web/", "internal/shared/sharedtest/",
		// The start, before a door is open, the idle saves' loop, beside none, and a command, a door itself.
		"internal/wiki/startup.go (*Wiki).MakeReady", "internal/wiki/idlesaves.go (*Wiki).saveIdleDrafts",
		"internal/wiki/wiki.go (*Wiki).BeginRemovalByCommand"},
		why:     "only a door takes the page writes' lock: a layer that took it below one that holds it would wait for ever",
		instead: "Take a PagesHeld as the first parameter instead, from the door that calls it."},
	{names: []string{"PagesHeld"}, of: "internal/shared", in: []string{"internal/shared/", "internal/pages/", "internal/tasks/",
		"internal/content/", "internal/spaces/", "internal/wiki/", "internal/web/", "internal/mcp/"}, // the layers with a test of EveryTakerRefuses, and the doors
		why:     "no test asks another package's methods that take one whether they refuse another wiki's",
		instead: "Write pages through content's operations; a layer that must take one gets a test with sharedtest.EveryTakerRefuses, then its place here."},
	{names: []string{"StartDigests"}, of: "internal/news", on: []string{"News"}, in: []string{"main.go main"},
		why:     "a second loop would look for the morning's mail beside the first",
		instead: "Leave it to main, which starts the loop once."},
	{names: []string{"Mails"}, of: "internal/news", on: []string{"News"}, in: []string{"internal/news/", "internal/spaces/spaceask.go (*Spaces).AskToJoin"},
		why:     "who asks it goes on to mail someone, beside what news's hooks tell once",
		instead: "Tell through news (TellPage), which asks it itself."},
	{names: []string{"TellCommit", "KickDigests", "TaskWritten", "Kicked"}, of: "internal/news", on: []string{"Hooks"}, onlyOf: true, in: []string{"internal/news/",
		"internal/wiki/startup.go (*Wiki).committed", "internal/wiki/startup.go (*Wiki).settingsTaken", "internal/wiki/startup.go (*Wiki).taskWritten"},
		why:     "it tells again what start's hook told once",
		instead: "Leave it to start's hooks; a door tells through TellPage."},
	{names: []string{"newsHooks"}, of: "internal/wiki", on: []string{"Wiki"}, onlyOf: true, in: []string{"internal/wiki/wiki.go", "internal/wiki/startup.go"},
		why:     "a method that hands them on is a door to news's hooks",
		instead: "Leave them to start's hooks."},
	{names: []string{"committed", "settingsTaken", "taskWritten"}, of: "internal/wiki", on: []string{"Wiki"}, onlyOf: true, in: []string{"internal/wiki/wiki.go"},
		why:     "a method that calls one or hands it on is a door to news's hooks",
		instead: "Leave them to the store and content, which NewWiki hands them to."},
	{names: []string{"SetCookie"}, of: "net/http", in: []string{"internal/web/prefcookies.go", "internal/web/security.go (*Server).writeSession"},
		why:     "a browser drops a __Host- cookie without Secure or Path=/ and says nothing, and one that isn't declared stays when its user signs out",
		instead: "Declare it in prefCookies and set it with setPrefCookie."},
}

// TestNamedOnlyWhereListed: no Go file under go/ but the tests, whatever
// its build tags, writes a name of namedOnly but where its row says, each
// place listed still does, and each name is still declared where its row
// says (a renamed one would be held nowhere). A name counts wherever it is
// written (a call, a method value, of any receiver, an interface's method)
// but in its function's own declaration. Not seen: the same thing reached
// by another name, a function value handed on from a place listed,
// reflection, and in a row with onlyOf (Words) the method of an interface
// declared outside of's package, though it is given of's type.
func TestNamedOnlyWhereListed(t *testing.T) {
	if len(namedOnly) == 0 {
		t.Fatal("namedOnly is empty: it holds no name to its places")
	}
	s := readTypedSource(t)
	files := readGoFiles(t, s.fset, func(p string) bool { return !strings.HasSuffix(p, "_test.go") })
	maps.Copy(files, s.files) // those go build takes with their types
	for _, row := range namedOnly {
		for _, name := range row.gone(cmp.Or(typedSource.im.pkgs["zonewiki/"+row.of], typedSource.im.pkgs[row.of])) {
			t.Errorf("namedOnly names %s, which isn't declared there: name what it is now, or take it out", name)
		}
		used := map[string]bool{}
		for name, f := range files {
			in, outside := namedUses(row, name, f, func(id *ast.Ident) bool {
				obj := s.info.Uses[id]
				return !row.onlyOf || s.files[name] == nil || obj != nil && obj.Pkg() != nil && obj.Pkg().Path() == "zonewiki/"+row.of
			})
			for _, place := range in {
				used[place] = true
			}
			for _, id := range outside {
				t.Errorf("%s: %s named, which only %s may: %s. %s", s.fset.Position(id.Pos()), id.Name, strings.Join(row.in, ", "), row.why, row.instead)
			}
		}
		for _, place := range row.in {
			if !used[place] {
				t.Errorf("%s doesn't name %s any more: take it out of namedOnly's row", place, strings.Join(row.names, ", "))
			}
		}
	}
}

// gone: the names of row that pkg, its of, doesn't declare, each as
// "internal/store Store.OpenPages"; all of them where pkg is nil.
func (row namedRow) gone(pkg *types.Package) []string {
	var gone []string
	for _, name := range row.names {
		if row.on == nil && (pkg == nil || pkg.Scope().Lookup(name) == nil) {
			gone = append(gone, row.of+" "+name)
		}
		for _, on := range row.on {
			var method types.Object
			if pkg != nil && pkg.Scope().Lookup(on) != nil {
				method, _, _ = types.LookupFieldOrMethod(pkg.Scope().Lookup(on).Type(), true, pkg, name)
			}
			if method == nil || method.Pkg() != pkg {
				gone = append(gone, row.of+" "+on+"."+name)
			}
		}
	}
	return gone
}

// namedUses: where the file f at path writes a name of row that is one of
// its (is): the places of row that let it, and the others.
func namedUses(row namedRow, path string, f *ast.File, is func(*ast.Ident) bool) (in []string, outside []*ast.Ident) {
	for _, decl := range f.Decls {
		fn, _ := decl.(*ast.FuncDecl)
		called := map[*ast.Ident]bool{} // the names that are a call's own
		ast.Inspect(decl, func(n ast.Node) bool {
			if call, ok := n.(*ast.CallExpr); ok {
				switch fun := ast.Unparen(call.Fun).(type) {
				case *ast.SelectorExpr:
					called[fun.Sel] = true
				case *ast.Ident:
					called[fun] = true
				}
			}
			id, ok := n.(*ast.Ident)
			if !ok || fn != nil && id == fn.Name || !slices.Contains(row.names, id.Name) || !is(id) {
				return true
			}
			at := slices.IndexFunc(row.in, func(place string) bool {
				file, function, ofFunction := strings.Cut(place, " ")
				if ofFunction {
					return path == file && fn != nil && called[id] && pagesLockFuncName(fn) == function
				}
				return pagesLockAllowed(path, []string{place})
			})
			if at < 0 {
				outside = append(outside, id)
			} else {
				in = append(in, row.in[at])
			}
			return true
		})
	}
	return in, outside
}

// TestNamedOnlyCatchesAWrapper: a function that may take the page writes'
// lock is told by its receiver too, and may not hand the lock out: the
// lines namedUses finds outside its row.
func TestNamedOnlyCatchesAWrapper(t *testing.T) {
	at := slices.IndexFunc(namedOnly, func(r namedRow) bool { return slices.Contains(r.names, "WithPagesLocked") })
	if at < 0 {
		t.Fatal("namedOnly has no row of WithPagesLocked: any layer may take the page writes' lock")
	}
	lock := namedOnly[at]
	for _, c := range []struct {
		path, src string
		in        int
		outside   []int
	}{
		{"internal/wiki/startup.go", `package wiki
func (wk *Wiki) MakeReady() { wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) { wk.ensureHomePage(ph) }) }
func (wk *Wiki) Locked(do func(shared.PagesHeld)) { wk.Shared.WithPagesLocked(do) }
`, 1, []int{3}},
		{"internal/shared/pagesheld.go", `package shared
func (sh *Shared) WithPagesLocked(do func(ph PagesHeld)) { do(PagesHeld{of: sh}) }
func (sh *Shared) RunWritten(do func(ph PagesHeld)) { sh.WithPagesLocked(do) }
`, 0, []int{3}},
		{"internal/wiki/startup.go", `package wiki
func (r startRunner) MakeReady(do func(shared.PagesHeld)) { r.wk.Shared.WithPagesLocked(do) }
func MakeReady(wk *Wiki, do func(shared.PagesHeld)) { wk.Shared.WithPagesLocked(do) }
func (wk *Wiki) MakeReady() { wk.take = wk.Shared.WithPagesLocked }
`, 0, []int{2, 3, 4}},
		{"internal/web/zz.go", `package web
var take = func(sv *Server) { sv.wk.Shared.WithPagesLocked(nil) }
`, 1, nil},
	} {
		fset := token.NewFileSet()
		f, err := parser.ParseFile(fset, c.path, c.src, parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		in, outside := namedUses(lock, c.path, f, func(*ast.Ident) bool { return true })
		var lines []int
		for _, id := range outside {
			lines = append(lines, fset.Position(id.Pos()).Line)
		}
		if len(in) != c.in || !slices.Equal(lines, c.outside) {
			t.Errorf("%s: %d let, outside on lines %v; want %d, %v", c.path, len(in), lines, c.in, c.outside)
		}
	}
}
