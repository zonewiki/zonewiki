package main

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
// doorsRules says what else each package's rule holds.

// doorsRule: one layer whose top-level names the doors name only from its
// lists. Its ForDoors names any folder may name; its NotForDoors names only
// the package itself, the folders on skip, and those its grants name.
type doorsRule struct {
	name                  string // the wiki's field, and the subtest's name: Pages, Store
	dir                   string // the package's folder: internal/pages
	forDoors, notForDoors []string
	grants                []doorsGrant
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

// doorsGrant: names of a NotForDoors list a folder (every folder, if dir is
// "") may name too, in the files whose names end in only ("" for all); if
// tagged, only in the files the faultpoints build doesn't take (built only
// with another tag, sqlitestore), not in a file every build takes that is
// merely named so.
type doorsGrant struct {
	list   string // the list's name, for the errors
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

// doorsRules: the eight layers. Their variations:
//   - content: search, news and spaces name its type (contentForLayers),
//     their tests NewIn too; no door names any of it.
//   - pages and shared: the wiki may name what their ForLayers lists give
//     it, read by syntax in its tests (doorsNamedInTheWiki); content makes
//     their one value, so it names only its ForLayers names too.
//   - shared: pages' and tasks' tests make a Shared of their own test store
//     (sharedForLayerTests).
//   - tasks: the wiki and content name all of it; search, news and spaces
//     their ForLayers names, their tests tasksForLayerTests' too.
//   - news: spaces names newsForSpaces' names, and its tests news.New.
//   - search: wikitest names searchForTestWikis' names.
//   - store: the layers that hold the one store name all of it; wikitest,
//     main and main's tests names of their own lists, and a test built only
//     with the tag sqlitestore storeForSQLiteTests'; it exports no variable.
var doorsRules = []doorsRule{
	{name: "Content", dir: "internal/content", forDoors: contentForDoors, notForDoors: contentNotForDoors,
		grants: slices.Concat(doorsGrantsOf("contentForLayers", contentForLayers, ""),
			doorsGrantsOf("contentForLayerTests", contentForLayerTests, "_test.go")),
		skip: []string{"internal/wiki"},
		mustCheck: []string{".", "internal/web", "internal/mcp", "internal/wiki/wikitest", "internal/search", "internal/news",
			"internal/spaces", "internal/pages", "internal/shared", "internal/tasks", "internal/access", "internal/store"},
		holder: "only the wiki makes and holds the Content", risk: "it can't stand beside the wiki's pages, tasks and locks"},
	{name: "Pages", dir: "internal/pages", forDoors: pagesForDoors, notForDoors: pagesNotForDoors,
		grants: doorsGrantsOf("pagesForLayers", pagesForLayers, ""),
		mustCheck: []string{".", "internal/web", "internal/mcp", "internal/wiki", "internal/wiki/wikitest", "internal/content",
			"internal/spaces", "internal/news", "internal/search", "internal/shared", "internal/store"},
		holder: "only content makes the Pages and the wiki holds it", risk: "it can't stand beside the wiki's caches"},
	{name: "Shared", dir: "internal/shared", forDoors: sharedForDoors, notForDoors: sharedNotForDoors,
		grants: slices.Concat(doorsGrantsOf("sharedForLayers", sharedForLayers, ""),
			doorsGrantsOf("sharedForLayerTests", sharedForLayerTests, "_test.go")),
		mustCheck: []string{".", "internal/web", "internal/mcp", "internal/wiki", "internal/wiki/wikitest", "internal/content",
			"internal/pages", "internal/tasks", "internal/spaces", "internal/news", "internal/search", "internal/store", "internal/access"},
		holder: "only content makes the Shared and the wiki holds it", risk: "it can't stand beside the wiki's locks and tickets"},
	{name: "Tasks", dir: "internal/tasks", forDoors: tasksForDoors, notForDoors: tasksNotForDoors,
		grants: slices.Concat(doorsGrantsOf("tasksForLayers", tasksForLayers, ""),
			doorsGrantsOf("tasksForLayerTests", map[string][]string{"internal/search": tasksForLayerTests,
				"internal/news": tasksForLayerTests, "internal/spaces": tasksForLayerTests}, "_test.go")),
		skip: []string{"internal/wiki", "internal/content"},
		mustCheck: []string{".", "internal/web", "internal/mcp", "internal/wiki/wikitest", "internal/search", "internal/news",
			"internal/spaces", "internal/pages", "internal/shared", "internal/access"},
		holder: "only content makes the Tasks and the wiki holds them", risk: "it can't stand beside the wiki's tasks"},
	{name: "News", dir: "internal/news", forDoors: newsForDoors, notForDoors: newsNotForDoors,
		grants: []doorsGrant{{list: "newsForSpaces", dir: "internal/spaces", names: newsForSpaces},
			{list: "newsForSpacesTests", dir: "internal/spaces", names: newsForSpacesTests, only: "_test.go"}},
		skip:      []string{"internal/wiki"},
		mustCheck: []string{".", "internal/web", "internal/mcp", "internal/wiki/wikitest", "internal/search", "internal/spaces"},
		holder:    "only the wiki makes and holds the News", risk: "it can't mail or tell a second time"},
	{name: "Search", dir: "internal/search", forDoors: searchForDoors, notForDoors: searchNotForDoors,
		grants: []doorsGrant{{list: "searchForTestWikis", dir: "internal/wiki/wikitest", names: searchForTestWikis}},
		skip:   []string{"internal/wiki"},
		mustCheck: []string{".", "internal/web", "internal/mcp", "internal/wiki/wikitest", "internal/spaces", "internal/news",
			"internal/textsearch", "internal/content"},
		holder: "only the wiki makes and holds the Search", risk: "it can't stand beside the wiki's caches"},
	{name: "Spaces", dir: "internal/spaces", forDoors: spacesForDoors, notForDoors: spacesNotForDoors,
		skip:      []string{"internal/wiki"},
		mustCheck: []string{".", "internal/web", "internal/mcp", "internal/wiki/wikitest"},
		holder:    "only the wiki makes and holds the Spaces", risk: "it can't pass a limit or a lock"},
	{name: "Store", dir: "internal/store", forDoors: storeForDoors, notForDoors: storeNotForDoors,
		grants: []doorsGrant{{list: "storeForWikitest", dir: "internal/wiki/wikitest", names: storeForWikitest},
			{list: "storeForStoretest", dir: "internal/store/storetest", names: storeForStoretest},
			{list: "storeForMain", dir: ".", names: storeForMain},
			{list: "storeForMainTests", dir: ".", names: storeForMainTests, only: "_test.go"},
			{list: "storeForAdopt", dir: "internal/adopt", names: storeForAdopt},
			{list: "storeForReformatTests", dir: "internal/reformat", names: storeForReformatTests, only: "_test.go"},
			// tagged: a file the faultpoints build doesn't take. That it is one
			// only the tag sqlitestore builds rests on checkLayerFolderWithTests,
			// whose Fatal refuses an unbuilt file importing zonewiki/ unless
			// sqliteTaggedTestMayImport finds its //go:build sqlitestore line
			// (sqliteTagged): loosen that and this grant opens with it.
			{list: "storeForSQLiteTests", names: storeForSQLiteTests, only: "_sqlite_test.go", tagged: true}},
		skip:      storeLayerFolders,
		mustCheck: []string{".", "internal/web", "internal/mcp", "internal/wiki/wikitest"},
		holder:    "only the wiki makes and holds the Store", risk: "it can't make, open or write a store", noVars: true},
}

// doorsFolder: a folder as the doors guards read it, once for all rules:
// its code and tests type-checked with the tag faultpoints too
// (checkLayerFolderWithTests), and the files that build doesn't take (the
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
// pages.New), which the doors would name as wiki.X; TestEveryLayerNameIsOnAList
// holds the lists themselves.
func TestOnlyTheWikiMakes(t *testing.T) {
	readTypedSource(t)
	typed := typedSource.im
	im := &internalImporter{t: t, pkgs: maps.Clone(typed.pkgs), std: typed.std,
		s: &source{fset: typed.s.fset, files: map[string]*ast.File{}, info: &types.Info{}}}
	folders := map[string]*doorsFolder{}
	read := func(t *testing.T, dir string) *doorsFolder {
		if folders[dir] == nil {
			folders[dir] = readDoorsFolder(t, im, dir)
		}
		return folders[dir]
	}
	for _, rule := range doorsRules {
		t.Run(rule.name, func(t *testing.T) {
			im.t = t // a failed import fails the subtest that read it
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
	folder := &doorsFolder{info: checkLayerFolderWithTests(t, im, dir, "faultpoints")}
	ctx := build.Default
	ctx.BuildTags = append(slices.Clone(ctx.BuildTags), "faultpoints")
	names, _ := filepath.Glob(filepath.Join(dir, "*.go"))
	for _, name := range names {
		if match, err := ctx.MatchFile(dir, filepath.Base(name)); err != nil || match {
			continue // type-checked (an error failed checkLayerFolderWithTests)
		}
		f, err := parser.ParseFile(im.s.fset, name, nil, 0)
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
		t.Errorf("%s.%s is named outside the wiki and its layers (%s): %s, and a door names of package %s only what "+
			"%sForDoors lists (%sdoors_guard_test.go). Use the wiki's (wk.%s), or, if a door needs the name and %s, put it "+
			"on %sForDoors with why.", pkg.Name(), name, strings.Join(found[name], ", "), rule.holder, pkg.Name(), pkg.Name(),
			pkg.Name(), rule.name, rule.risk, pkg.Name())
	}
}

// allows: whether a file of dir (tagged: one the faultpoints build doesn't
// take) may name the layer's top-level name.
func (rule doorsRule) allows(name, dir, file string, tagged bool) bool {
	if slices.Contains(rule.forDoors, name) {
		return true
	}
	for _, g := range rule.grants {
		if (g.dir == "" || g.dir == dir) && strings.HasSuffix(file, g.only) && (tagged || !g.tagged) && slices.Contains(g.names, name) {
			return true
		}
	}
	return false
}

// doorsBelowTestsImportNot: no test file of dir, a folder pkg imports
// (itself or through others), imports pkg.
func doorsBelowTestsImportNot(t *testing.T, dir string, pkg *types.Package) {
	t.Helper()
	tests, err := filepath.Glob(filepath.Join(dir, "*_test.go"))
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range tests {
		f, err := parser.ParseFile(token.NewFileSet(), file, nil, parser.ImportsOnly)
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
	tests, err := filepath.Glob("internal/wiki/*_test.go")
	if err != nil || len(tests) == 0 {
		t.Fatalf("the wiki's tests weren't found (%v): the guard would pass whatever they say", err)
	}
	fset := token.NewFileSet()
	for _, file := range tests {
		f, err := parser.ParseFile(fset, file, nil, 0)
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

// TestEveryLayerNameIsOnAList: for each layer of doorsRules, each exported
// name at the package's top is on its ForDoors or its NotForDoors list, on
// one only, each name of the two is still declared there, and its grants
// list only names of NotForDoors; the store exports no variable, which a
// door could write (the opener, the folder lock's error, the environment)
// and no use check here holds. Without it a name exported later would be
// open to the doors, or a renamed one would drop out of the guard unseen.
func TestEveryLayerNameIsOnAList(t *testing.T) {
	readTypedSource(t)
	checkDoorsRulesCoverTheWiki(t)
	for _, rule := range doorsRules {
		t.Run(rule.name, func(t *testing.T) {
			pkg := typedSource.im.pkgs["zonewiki/"+rule.dir]
			if pkg == nil {
				t.Fatalf("package %s wasn't read: the guard would pass whatever the source says", rule.dir)
			}
			checkDoorsLists(t, rule, pkg)
		})
	}
}

// checkDoorsLists: TestEveryLayerNameIsOnAList for one layer.
func checkDoorsLists(t *testing.T, rule doorsRule, pkg *types.Package) {
	base := path.Base(rule.dir)
	doors, notDoors := base+"ForDoors", base+"NotForDoors"
	listed := map[string]string{}
	for _, list := range []string{doors, notDoors} {
		names := rule.forDoors
		if list == notDoors {
			names = rule.notForDoors
		}
		for _, name := range names {
			if other, ok := listed[name]; ok {
				t.Errorf("%s is on %s and on %s: it is on one list once.", name, other, list)
			}
			if obj := pkg.Scope().Lookup(name); obj == nil || !obj.Exported() {
				t.Errorf("%s lists %s, which package %s doesn't declare (exported): take it out, or name what it is now.", list, name, base)
			}
			listed[name] = list
		}
	}
	for _, g := range rule.grants {
		for _, name := range g.names {
			if listed[name] != notDoors {
				t.Errorf("%s lists %s, which isn't on %s: list it there too, or take it out.", g.list, name, notDoors)
			}
		}
	}
	for _, name := range pkg.Scope().Names() {
		if !ast.IsExported(name) {
			continue
		}
		if _, ok := pkg.Scope().Lookup(name).(*types.Var); ok && rule.noVars {
			t.Errorf("package %s exports the variable %s: every package that imports %s could write it. Make it "+
				"a function, a constant or unexported (with a function that sets it, as UseStore).", base, name, base)
		}
		if _, ok := listed[name]; !ok {
			t.Errorf("package %s exports %s, which is on neither %s nor %s (%sdoors_guard_test.go): put it on %s (only the "+
				"wiki and its layers may name it), or, if a door needs it, on %s with why.", base, name, doors, notDoors, base, notDoors, doors)
		}
	}
}

// doorsLayersWithoutARule: the packages of go/internal/ whose types
// Wiki's fields hold that doorsRules has no row for, each with the guard
// that holds who makes their value.
var doorsLayersWithoutARule = map[string]string{
	"internal/access": "only the wiki's layer shared names access.NewAccess, and the doors none of accessExports " +
		"(TestOnlyTheWikiAsksTheAccessLayer); its names are each on accessForDoors or accessExports (TestEveryAccessNameIsOnAList)",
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
