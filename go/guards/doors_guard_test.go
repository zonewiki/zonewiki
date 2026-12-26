package guards

import (
	"fmt"
	"go/ast"
	"go/build"
	"go/parser"
	"go/token"
	"go/types"
	"maps"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// The doors guards: the wiki's layers below it (content, pages, shared,
// tasks, news, search, spaces, store) are imported by the doors (web, mcp, main,
// wikitest), which reach the wiki's one of each through its fields
// (wk.Pages) and may name of the package's top only what its ForDoors list
// gives them: a door that named pages.New, or &store.Store{}, would have a
// second Pages or Store beside the wiki's, with caches, locks and limits of
// its own. Go doesn't stop it (every package is under go/internal/, which
// all of go/ may import), so this table does. Each package's lists stay in
// its own file (pagesdoors_guard_test.go …), with why each name is there;
// a marked layer's names have marks instead, //zone:door where each is declared
// (zonemarks_guard_test.go). doorsRules says what else each package's rule
// holds.

// doorsRule: one layer whose top-level names the doors name only from its
// lists. Its ForDoors names any folder may name; every other exported name,
// a new one too, only the package itself, the folders on skip, and those its
// grants give it to (allows).
type doorsRule struct {
	name     string // the wiki's field, and the subtest's name: Pages, Store
	dir      string // the package's folder: internal/pages
	forDoors []string
	grants   []doorsGrant
	// marked: the names of forDoors and of the grants are read from the
	// package's //zone:door marks (fromMarks), not listed here.
	marked bool
	// members: the type whose fields and methods the doors select through
	// the wiki's field (wk.Store.GitBlob, wk.Store.ReloadMu), so that one
	// may go past the wiki's operations, which check who may: only the
	// folders on skip and those memberGrants give one to select it
	// (TestTheStoreIsReachedThroughTheWiki). "": no member is held.
	members      string
	memberGrants []doorsGrant
	// skip: the folders beside dir that may name all of the package (the
	// wiki, content, the layers that hold the one store). The wiki not on
	// it is read by syntax (doorsNamedInTheWiki).
	skip []string
	// mustCheck: folders the rule reads (or, if below the package, whose
	// tests it reads), so that a folder dropped from the walk fails.
	mustCheck []string
	holder    string // who makes and holds the package's one value, for the error
	risk      string // what a name a door may name can't do, for the error
	noVars    bool   // the package exports no variable: a door could write it
}

// doorsGrant: names not on the layer's ForDoors list that a folder (every
// folder, if dir is "") may name too, in the files whose names end in only
// ("" for all); if tagged, only in the files the faultpoints build doesn't
// take (built only with another tag, sqlitestore), not in a file every
// build takes that is merely named so.
type doorsGrant struct {
	list   string // the list's name, for the errors; of a marked rule, the word in its marks
	dir    string
	names  []string
	only   string
	tagged bool
}

// doorsGrantsOf: a grant per folder of byDir, named list[folder].
func doorsGrantsOf(list string, byDir map[string][]string, only string) []doorsGrant {
	var grants []doorsGrant
	for _, dir := range slices.Sorted(maps.Keys(byDir)) {
		grants = append(grants, doorsGrant{list: list + "[" + dir + "]", dir: dir, names: byDir[dir], only: only})
	}
	return grants
}

// doorsLayerGrants: a marked rule's grants for layers beside it: each word is
// a folder of internal/ (search), or with _test its tests alone (search_test).
func doorsLayerGrants(words ...string) []doorsGrant {
	var grants []doorsGrant
	for _, word := range words {
		dir, tests := strings.CutSuffix(word, "_test")
		g := doorsGrant{list: word, dir: "internal/" + dir}
		if tests {
			g.only = "_test.go"
		}
		grants = append(grants, g)
	}
	return grants
}

// doorsRules: the eight layers. Their variations:
//   - content: search, news and spaces name its type, their tests NewIn too;
//     no door names any of it (a door reaches wk.Content without its type).
//   - pages and shared: the wiki may name what their ForLayers lists give
//     it, read by syntax in its tests (doorsNamedInTheWiki); content makes
//     their one value, so it names only its ForLayers names too.
//   - shared: pages' and tasks' tests make a Shared of their own test store
//     (sharedForLayerTests).
//   - tasks: the wiki and content name all of it; search, news and spaces
//     their ForLayers names, their tests tasksForLayerTests' too.
//   - news: spaces names newsForSpaces' names, and its tests news.New.
//   - search: wikitest names the caches it empties and the places' docs.
//   - store: its names have marks (storeGrants says their words); the layers
//     that hold the one store name all of it, and its Store's members are
//     held too; it exports no variable.
var doorsRules = []doorsRule{
	{name: "Content", dir: "internal/content", marked: true,
		grants: doorsLayerGrants("search", "news", "spaces", "search_test", "news_test", "spaces_test"),
		skip:   []string{"internal/wiki"},
		mustCheck: []string{".", "internal/web", "internal/mcp", "internal/wiki/wikitest", "internal/search", "internal/news",
			"internal/spaces", "internal/pages", "internal/shared", "internal/tasks", "internal/access", "internal/store"},
		holder: "only the wiki makes and holds the Content", risk: "it can't stand beside the wiki's pages, tasks and locks"},
	{name: "Pages", dir: "internal/pages", forDoors: pagesForDoors,
		grants: doorsGrantsOf("pagesForLayers", pagesForLayers, ""),
		mustCheck: []string{".", "internal/web", "internal/mcp", "internal/wiki", "internal/wiki/wikitest", "internal/content",
			"internal/spaces", "internal/news", "internal/search", "internal/shared", "internal/store"},
		holder: "only content makes the Pages and the wiki holds it", risk: "it can't stand beside the wiki's caches"},
	{name: "Shared", dir: "internal/shared", forDoors: sharedForDoors,
		grants: slices.Concat(doorsGrantsOf("sharedForLayers", sharedForLayers, ""),
			doorsGrantsOf("sharedForLayerTests", sharedForLayerTests, "_test.go")),
		mustCheck: []string{".", "internal/web", "internal/mcp", "internal/wiki", "internal/wiki/wikitest", "internal/content",
			"internal/pages", "internal/tasks", "internal/spaces", "internal/news", "internal/search", "internal/store", "internal/access"},
		holder: "only content makes the Shared and the wiki holds it", risk: "it can't stand beside the wiki's locks and tickets"},
	{name: "Tasks", dir: "internal/tasks", forDoors: tasksForDoors,
		grants: slices.Concat(doorsGrantsOf("tasksForLayers", tasksForLayers, ""),
			doorsGrantsOf("tasksForLayerTests", map[string][]string{"internal/search": tasksForLayerTests,
				"internal/news": tasksForLayerTests, "internal/spaces": tasksForLayerTests}, "_test.go")),
		skip: []string{"internal/wiki", "internal/content"},
		mustCheck: []string{".", "internal/web", "internal/mcp", "internal/wiki/wikitest", "internal/search", "internal/news",
			"internal/spaces", "internal/pages", "internal/shared", "internal/access"},
		holder: "only content makes the Tasks and the wiki holds them", risk: "it can't stand beside the wiki's tasks"},
	{name: "News", dir: "internal/news", forDoors: newsForDoors,
		grants: []doorsGrant{{list: "newsForSpaces", dir: "internal/spaces", names: newsForSpaces},
			{list: "newsForSpacesTests", dir: "internal/spaces", names: newsForSpacesTests, only: "_test.go"}},
		skip:      []string{"internal/wiki"},
		mustCheck: []string{".", "internal/web", "internal/mcp", "internal/wiki/wikitest", "internal/search", "internal/spaces"},
		holder:    "only the wiki makes and holds the News", risk: "it can't mail or tell a second time"},
	{name: "Search", dir: "internal/search", marked: true,
		grants: []doorsGrant{{list: "wikitest", dir: "internal/wiki/wikitest"}},
		skip:   []string{"internal/wiki"},
		mustCheck: []string{".", "internal/web", "internal/mcp", "internal/wiki/wikitest", "internal/spaces", "internal/news",
			"internal/textsearch", "internal/content"},
		holder: "only the wiki makes and holds the Search", risk: "it can't stand beside the wiki's caches"},
	{name: "Spaces", dir: "internal/spaces", forDoors: spacesForDoors,
		skip:      []string{"internal/wiki"},
		mustCheck: []string{".", "internal/web", "internal/mcp", "internal/wiki/wikitest"},
		holder:    "only the wiki makes and holds the Spaces", risk: "it can't pass a limit or a lock"},
	{name: "Store", dir: "internal/store", marked: true, grants: storeGrants,
		members: "Store", memberGrants: storeMemberGrants,
		skip:      storeLayerFolders,
		mustCheck: []string{".", "internal/web", "internal/mcp", "internal/wiki/wikitest"},
		holder:    "only the wiki makes and holds the Store", risk: "it can't make, open or write a store", noVars: true},
}

// doorsFolder: a folder as the doors guards read it, once for all rules:
// its code and tests type-checked with the tag faultpoints too
// (readTestedFolder), and the files that build doesn't take (the
// sqlitestore ones, today) parsed as written.
type doorsFolder struct {
	info   *types.Info
	tagged []*ast.File
}

// TestOnlyTheWikiMakes: for each layer of doorsRules, no folder of go/ but
// the layer's own and those on its skip, tests included, names a name
// declared at the package's top that its ForDoors list doesn't give it nor
// a grant of its rule. The packages the layer imports, itself or through
// others (found from its imports, not a list), can't import it back, but
// their external tests (package x_test) could: there no test file may
// import it at all. Every other folder is type-checked with its tests
// (those of the tag faultpoints too) and a use is matched by the object it
// names, so a name of a door's own spelled the same doesn't count; the
// wiki's tests are read by syntax (doorsNamedInTheWiki), and so are the
// files no type-check here takes (the sqlitestore ones): their pkg.X read
// as written, an identifier the file doesn't declare, so a name reached
// another way there (a value of the layer's type) isn't seen. What it
// doesn't see: a forwarder the wiki might declare again (var X =
// pages.New), which the doors would name as wiki.X; TestTheDoorsListsHold
// holds the lists themselves.
func TestOnlyTheWikiMakes(t *testing.T) {
	im := testedImporter(t)
	folders := map[string]*doorsFolder{}
	read := func(t *testing.T, dir string) *doorsFolder {
		if folders[dir] == nil {
			folders[dir] = readDoorsFolder(t, im, dir)
		}
		return folders[dir]
	}
	for _, rule := range doorsRules {
		t.Run(rule.name, func(t *testing.T) {
			rule, _ := rule.fromMarks(t) // a faulty mark opens nothing; TestTheDoorsListsHold says it
			checkDoorsRule(t, im, rule, read)
		})
	}
	for _, dir := range []string{".", "internal/web", "internal/mcp"} {
		if folders[dir] == nil || len(folders[dir].tagged) == 0 {
			t.Fatalf("no file of %s built only with a tag was read (its sqlitestore tests are): the guard would pass "+
				"whatever they name of the layers", dir)
		}
	}
}

// readDoorsFolder: dir type-checked with its tests and the tag
// faultpoints, and its files that build doesn't take parsed.
func readDoorsFolder(t *testing.T, im *internalImporter, dir string) *doorsFolder {
	t.Helper()
	folder := &doorsFolder{info: readTestedFolder(t, dir, "faultpoints").info}
	ctx := build.Default
	ctx.BuildTags = append(slices.Clone(ctx.BuildTags), "faultpoints")
	names, _ := globGo(filepath.Join(dir, "*.go"))
	for _, name := range names {
		if match, err := matchGo(&ctx, dir, filepath.Base(name)); err != nil || match {
			continue // type-checked (an error failed readTestedFolder)
		}
		f, err := parseGo(im.s.fset, name, 0)
		if err != nil {
			t.Fatal(err)
		}
		folder.tagged = append(folder.tagged, f)
	}
	return folder
}

// checkDoorsRule: TestOnlyTheWikiMakes for one layer.
func checkDoorsRule(t *testing.T, im *internalImporter, rule doorsRule, read func(*testing.T, string) *doorsFolder) {
	pkg := im.pkgs["zonewiki/"+rule.dir]
	if pkg == nil {
		t.Fatalf("package %s wasn't read: the guard would pass whatever the source says", rule.dir)
	}
	below := map[string]bool{}
	var down func(p *types.Package)
	down = func(p *types.Package) {
		for _, q := range p.Imports() {
			if !below[q.Path()] {
				below[q.Path()] = true
				down(q)
			}
		}
	}
	down(pkg)
	found, uses := map[string][]string{}, 0
	note := func(obj types.Object, dir, file string, line int, tagged bool) {
		if uses++; !rule.allows(obj.Name(), dir, file, tagged) {
			found[obj.Name()] = append(found[obj.Name()], fmt.Sprintf("%s:%d", file, line))
		}
	}
	var checked []string
	for _, dir := range goFolders(t) {
		switch {
		case dir == rule.dir || slices.Contains(rule.skip, dir):
			continue
		case below["zonewiki/"+dir]:
			doorsBelowTestsImportNot(t, dir, pkg)
		case dir == "internal/wiki": // its tests import wikitest, which imports it: read apart
			doorsNamedInTheWiki(t, pkg, func(obj types.Object, file string, line int) { note(obj, dir, file, line, false) })
		default:
			doorsFolderNames(t, im, read(t, dir), pkg, func(obj types.Object, file string, line int, tagged bool) {
				note(obj, dir, file, line, tagged)
			})
		}
		checked = append(checked, dir)
	}
	for _, dir := range rule.mustCheck {
		if !slices.Contains(checked, dir) {
			t.Fatalf("%s wasn't checked: the guard would pass whatever it says", dir)
		}
	}
	if uses == 0 {
		t.Fatalf("no name of package %s was found used in the folders checked: the package read isn't the one they "+
			"import, so the guard would pass whatever the source says", pkg.Name())
	}
	for _, name := range slices.Sorted(maps.Keys(found)) {
		slices.Sort(found[name])
		open, how := pkg.Name()+"ForDoors lists ("+pkg.Name()+"doors_guard_test.go)", "put it on "+pkg.Name()+
			"ForDoors with why; if a layer of the wiki needs it, on its grant there (doorsRules)"
		if rule.marked {
			open, how = "a mark at its declaration opens to it", "write //zone:door as the last line of the name's doc comment, which says why, "+
				"with who needs it unless every door may ("+strings.ReplaceAll(strings.Join(doorsWords(rule.grants), ", "), "//zone:door ", "")+")"
		}
		t.Errorf("%s.%s is named outside the wiki and its layers (%s): %s, and a door names of package %s only what %s. "+
			"Use the wiki's (wk.%s), or, if a door needs the name and %s, %s.",
			pkg.Name(), name, strings.Join(found[name], ", "), rule.holder, pkg.Name(), open, rule.name, rule.risk, how)
	}
}

// allows: whether a file of dir (tagged: one the faultpoints build doesn't
// take) may name the layer's top-level name.
func (rule doorsRule) allows(name, dir, file string, tagged bool) bool {
	return slices.Contains(rule.forDoors, name) ||
		slices.ContainsFunc(rule.grants, func(g doorsGrant) bool { return g.gives(name, dir, file, tagged) })
}

// gives: whether the grant lets a file of dir name name.
func (g doorsGrant) gives(name, dir, file string, tagged bool) bool {
	return (g.dir == "" || g.dir == dir) && strings.HasSuffix(file, g.only) && (tagged || !g.tagged) && slices.Contains(g.names, name)
}

// doorsBelowTestsImportNot: no test file of dir, a folder pkg imports
// (itself or through others), imports pkg.
func doorsBelowTestsImportNot(t *testing.T, dir string, pkg *types.Package) {
	t.Helper()
	tests, err := globGo(filepath.Join(dir, "*_test.go"))
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range tests {
		f, err := parseGo(token.NewFileSet(), file, parser.ImportsOnly)
		if err != nil {
			t.Fatalf("%s: %v: the guard can't tell whether it imports %s", file, err, pkg.Name())
		}
		for _, imp := range f.Imports {
			if imp.Path.Value == strconv.Quote(pkg.Path()) {
				t.Errorf("%s imports package %s, which its package lies below: test it from %s's tests, or from a layer's above.",
					file, pkg.Name(), pkg.Name())
			}
		}
	}
}

// doorsFolderNames: hands named each exported name at pkg's top that
// folder's type-checked files use, matched by object, and each pkg.X its
// files no type-check takes name, read as written.
func doorsFolderNames(t *testing.T, im *internalImporter, folder *doorsFolder, pkg *types.Package,
	named func(obj types.Object, file string, line int, tagged bool)) {
	t.Helper()
	for id, obj := range folder.info.Uses {
		if f, ok := obj.(*types.Func); ok {
			obj = f.Origin()
		}
		if obj.Pkg() == pkg && obj.Parent() == pkg.Scope() && obj.Exported() {
			at := im.s.fset.Position(id.Pos())
			named(obj, at.Filename, at.Line, false)
		}
	}
	for _, f := range folder.tagged {
		file := im.s.fset.Position(f.Package).Filename
		local := doorsImportName(t, f, file, pkg)
		if local == "" {
			continue
		}
		ast.Inspect(f, func(n ast.Node) bool {
			sel, ok := n.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			if id, ok := sel.X.(*ast.Ident); ok && id.Name == local && id.Obj == nil {
				if obj := pkg.Scope().Lookup(sel.Sel.Name); obj != nil && obj.Exported() {
					named(obj, file, im.s.fset.Position(sel.Pos()).Line, true)
				} else if obj == nil {
					t.Errorf("%s names %s.%s, which package %s doesn't declare", file, local, sel.Sel.Name, pkg.Name())
				}
			}
			return true
		})
	}
}

// doorsImportName: the name f imports pkg by, "" if it doesn't; a dot
// import fails, as its names would be read bare.
func doorsImportName(t *testing.T, f *ast.File, file string, pkg *types.Package) string {
	t.Helper()
	for _, spec := range f.Imports {
		if spec.Path.Value != strconv.Quote(pkg.Path()) {
			continue
		}
		if spec.Name == nil {
			return pkg.Name()
		}
		if spec.Name.Name == "." {
			t.Errorf("%s imports package %s with a dot: its names would be read bare, unseen by this guard; import it as %s.",
				file, pkg.Name(), pkg.Name())
		}
		return spec.Name.Name
	}
	return ""
}

// doorsNamedInTheWiki: TestOnlyTheWikiMakes for the wiki
// (go/internal/wiki), whose tests can't be type-checked beside the packages
// read once (they import wikitest, which imports the wiki): its code by the
// objects readTypedSource found, its tests by each selector X on their
// import of the layer's package pg (pages.X, shared.X; which may not be a
// dot import: its names would be bare). Each exported name of pg's top
// goes to named with its place.
func doorsNamedInTheWiki(t *testing.T, pg *types.Package, named func(obj types.Object, file string, line int)) {
	t.Helper()
	s := readTypedSource(t)
	for id, obj := range s.info.Uses {
		at := s.fset.Position(id.Pos())
		if filepath.ToSlash(filepath.Dir(at.Filename)) == "internal/wiki" && obj.Pkg() == pg && obj.Parent() == pg.Scope() && obj.Exported() {
			named(obj, at.Filename, at.Line)
		}
	}
	tests, err := globGo("internal/wiki/*_test.go")
	if err != nil || len(tests) == 0 {
		t.Fatalf("the wiki's tests weren't found (%v): the guard would pass whatever they say", err)
	}
	fset := token.NewFileSet()
	for _, file := range tests {
		f, err := parseGo(fset, file, 0)
		if err != nil {
			t.Fatalf("%s: %v: the guard can't tell what it names of %s", file, err, pg.Name())
		}
		name := doorsImportName(t, f, file, pg)
		if name == "" || name == "." {
			continue
		}
		ast.Inspect(f, func(n ast.Node) bool {
			sel, isSel := n.(*ast.SelectorExpr)
			if !isSel {
				return true
			}
			if x, isID := sel.X.(*ast.Ident); !isID || x.Name != name || !ast.IsExported(sel.Sel.Name) {
				return true
			}
			if obj := pg.Scope().Lookup(sel.Sel.Name); obj != nil {
				named(obj, file, fset.Position(sel.Pos()).Line)
			} else {
				t.Errorf("%s names %s.%s, which package %s doesn't declare", file, name, sel.Sel.Name, pg.Name())
			}
			return true
		})
	}
}

// TestTheDoorsListsHold: for each layer of doorsRules, each name on its
// ForDoors list and its grants is an exported one its package declares, on
// ForDoors once, and no grant gives what ForDoors gives every folder; the
// store exports no variable, which a door could write (the opener, the
// folder lock's error, the environment) and no use check here holds. A
// name on no list needs no entry: TestOnlyTheWikiMakes refuses it where it
// is first named. Without this check a list could keep a name that is gone,
// and give it to every door the day it is declared again. Of a layer with
// marks, each is one that can be read, at an exported name (markedIn).
func TestTheDoorsListsHold(t *testing.T) {
	readTypedSource(t)
	checkDoorsRulesCoverTheWiki(t)
	for _, rule := range doorsRules {
		t.Run(rule.name, func(t *testing.T) {
			pkg := typedSource.im.pkgs["zonewiki/"+rule.dir]
			if pkg == nil {
				t.Fatalf("package %s wasn't read: the guard would pass whatever the source says", rule.dir)
			}
			rule, faults := rule.fromMarks(t)
			for _, fault := range faults {
				t.Error(fault)
			}
			checkDoorsLists(t, rule, pkg)
		})
	}
}

// checkDoorsLists: TestTheDoorsListsHold for one layer.
func checkDoorsLists(t *testing.T, rule doorsRule, pkg *types.Package) {
	base := path.Base(rule.dir)
	doors := base + "ForDoors"
	if rule.marked {
		doors = "//zone:door"
	}
	declared := func(list, name string) {
		if obj := pkg.Scope().Lookup(name); obj == nil || !obj.Exported() {
			t.Errorf("%s lists %s, which package %s doesn't declare (exported): take it out, or name what it is now.", list, name, base)
		}
	}
	listed := map[string]bool{}
	for _, name := range rule.forDoors {
		if listed[name] {
			t.Errorf("%s is on %s twice: it is on it once.", name, doors)
		}
		declared(doors, name)
		listed[name] = true
	}
	for _, g := range rule.grants {
		for _, name := range g.names {
			if listed[name] {
				t.Errorf("%s lists %s, which %s lets every folder name already: take it out of one of them.", g.list, name, doors)
			}
			declared(g.list, name)
		}
	}
	for _, name := range pkg.Scope().Names() {
		if _, ok := pkg.Scope().Lookup(name).(*types.Var); ok && rule.noVars && ast.IsExported(name) {
			t.Errorf("package %s exports the variable %s: every package that imports %s could write it. Make it "+
				"a function, a constant or unexported (with a function that sets it, as UseStore).", base, name, base)
		}
	}
}

// doorsLayersWithoutARule: the packages of go/internal/ whose types
// Wiki's fields hold that doorsRules has no row for, each with the guard
// that holds who makes their value.
var doorsLayersWithoutARule = map[string]string{
	"internal/access": "only the wiki's layer shared names access.NewAccess, and the doors only what accessForDoors lists " +
		"(TestOnlyTheWikiAsksTheAccessLayer)",
}

// checkDoorsRulesCoverTheWiki: each package of go/internal/ whose named
// type a field of Wiki holds, by value or through pointers, slices, arrays,
// maps, channels, unnamed structs or type arguments (wk.Pages …), has a
// row of doorsRules or is on doorsLayersWithoutARule, not both, and each
// entry there is such a package; without it a row dropped, or a layer
// added without one, would leave its names open to the doors unseen, and a
// stale entry would say a guard holds what nothing holds.
func checkDoorsRulesCoverTheWiki(t *testing.T) {
	t.Helper()
	wk := typedSource.im.pkgs["zonewiki/internal/wiki"]
	if wk == nil {
		t.Fatal("package wiki wasn't read: the guard can't tell its layers")
	}
	st, ok := wk.Scope().Lookup("Wiki").Type().Underlying().(*types.Struct)
	if !ok {
		t.Fatal("wiki.Wiki isn't a struct: the guard can't tell its layers")
	}
	held := map[string]string{} // a package's folder: the first field holding a type of it
	for field := range st.Fields() {
		for _, dir := range doorsInternalFoldersIn(field.Type()) {
			if held[dir] == "" {
				held[dir] = field.Name()
			}
		}
	}
	rowed := func(dir string) bool {
		return slices.ContainsFunc(doorsRules, func(r doorsRule) bool { return r.dir == dir })
	}
	for _, dir := range slices.Sorted(maps.Keys(held)) {
		if _, ok := doorsLayersWithoutARule[dir]; !ok && !rowed(dir) {
			t.Errorf("Wiki's field %s holds a type of %s, which has no row in doorsRules (doors_guard_test.go): add one, so the "+
				"doors name of it only what its ForDoors list gives them.", held[dir], dir)
		}
	}
	for _, dir := range slices.Sorted(maps.Keys(doorsLayersWithoutARule)) {
		switch {
		case held[dir] == "":
			t.Errorf("doorsLayersWithoutARule names %s, which no field of Wiki holds a type of: take it out.", dir)
		case rowed(dir):
			t.Errorf("doorsLayersWithoutARule names %s, which has a row in doorsRules: take it out.", dir)
		}
	}
	for _, r := range doorsRules {
		if held[r.dir] == "" {
			t.Errorf("doorsRules has a row for %s, which no field of Wiki holds a type of: the guard can't tell its layers.", r.dir)
		}
	}
}

// doorsInternalFoldersIn: the folders of the packages of go/internal/
// whose named types typ is or holds through pointers, slices, arrays,
// maps, channels, unnamed structs and type arguments; a named type's own
// fields aren't looked into (a layer's are its own).
func doorsInternalFoldersIn(typ types.Type) []string {
	switch typ := types.Unalias(typ).(type) {
	case *types.Named:
		var dirs []string
		if p := typ.Obj().Pkg(); p != nil && strings.HasPrefix(p.Path(), "zonewiki/internal/") {
			dirs = append(dirs, strings.TrimPrefix(p.Path(), "zonewiki/"))
		}
		for arg := range typ.TypeArgs().Types() {
			dirs = append(dirs, doorsInternalFoldersIn(arg)...)
		}
		return dirs
	case *types.Pointer:
		return doorsInternalFoldersIn(typ.Elem())
	case *types.Slice:
		return doorsInternalFoldersIn(typ.Elem())
	case *types.Array:
		return doorsInternalFoldersIn(typ.Elem())
	case *types.Chan:
		return doorsInternalFoldersIn(typ.Elem())
	case *types.Map:
		return append(doorsInternalFoldersIn(typ.Key()), doorsInternalFoldersIn(typ.Elem())...)
	case *types.Struct:
		var dirs []string
		for field := range typ.Fields() {
			dirs = append(dirs, doorsInternalFoldersIn(field.Type())...)
		}
		return dirs
	}
	return nil
}
