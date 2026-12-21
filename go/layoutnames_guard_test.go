package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// The layouts by name (place.OneStore, place.SpaceStores) are handed only
// where the layout is the subject: package place, which answers for each;
// store, which keeps the wiki's; test-helper packages that build today's
// folders (layoutTodayFolders); and the funcs of layoutTodayFuncs: in
// access those that branch on the wiki's layout or answer for one alone
// (design-R7 section 1), elsewhere those whose subject is today's layout
// on disk. Anywhere
// else code asks the wiki's (Store.Layout()), so nothing outside these
// answers for a layout the wiki isn't in: a name there is refused unless
// it is compared with a layout read so (==, !=, a switch's case), which
// hands it to nothing. Tests (_test.go) may name either. Not seen: a
// layout spelled as place.StoreLayout(n), or through a variable of
// package place's.
func TestLayoutsAreNamedOnlyWhereTheyAreTheSubject(t *testing.T) {
	read, seen := 0, map[layoutFunc]bool{}
	for _, file := range layoutNamesFiles(t) {
		src := layoutNamesRead(t, file)
		read++
		for _, found := range layoutNamesFound(file, src, seen) {
			t.Error(found)
		}
	}
	if read == 0 {
		t.Fatal("no Go file read: the guard would pass whatever the source says")
	}
	for key, why := range layoutTodayFuncs {
		if !seen[key] {
			t.Errorf("layoutTodayFuncs lists %s in %s (%s), which names no layout there: remove the entry", key.fn, key.file, why)
		}
	}
}

// Each plant the guard is to refuse is refused, and what it allows passes.
func TestLayoutNamesGuardRefusesItsPlants(t *testing.T) {
	for _, c := range []struct {
		body    string
		refused bool
	}{
		{"f := place.FromPage(place.SpaceStores, rel)", true},
		{"l := place.OneStore", true},
		{"return place.OneStore.UserFolder(name)", true},
		{"if l == place.SpaceStores { return }", false},
		{"if place.OneStore != l { return }", false},
		{"switch l { case place.OneStore, place.SpaceStores: }", false},
		{"return l.UserFolder(name)", false},
	} {
		src := "package x\n\nfunc g() {\n" + c.body + "\n}\n"
		found := layoutNamesFound("internal/web/x.go", src, map[layoutFunc]bool{})
		if refused := len(found) > 0; refused != c.refused {
			t.Errorf("%q: refused %v, want %v (%q)", c.body, refused, c.refused, found)
		}
		if found := layoutNamesFound("internal/access/place.go", src, map[layoutFunc]bool{}); (len(found) > 0) != c.refused {
			t.Errorf("%q in an unlisted func of access: refused %v, want %v (%q)", c.body, len(found) > 0, c.refused, found)
		}
	}
	// views.go's listed decl is its var funcs alone: another var there is refused.
	for name, refused := range map[string]bool{"funcs": false, "other": true} {
		found := layoutNamesFound("internal/web/views.go", "package x\n\nvar "+name+" = place.OneStore\n", map[layoutFunc]bool{})
		if (len(found) > 0) != refused {
			t.Errorf("var %s of views.go naming a layout: refused %v, want %v", name, len(found) > 0, refused)
		}
	}
}

// layoutFunc: a func of a file (relative to go/), a method as
// Type.Method, a package-level var, const or type by its (first) name.
type layoutFunc struct{ file, fn string }

// layoutTodayPackages: the packages that may name a layout: the folders
// whose files' subject is the layout, below go/.
var layoutTodayPackages = []string{"internal/place/", "internal/store/"}

// layoutTodayFolders: the test-helper packages that build today's
// folders by hand (design-R7, R7h's list).
var layoutTodayFolders = []string{"internal/storage/storagetest/", "internal/layouttest/"}

// layoutTodayFuncs: the funcs outside layoutTodayPackages that name a
// layout as a value, each with why: in access, the layout is the
// subject (a branch's arm, or a reading of one layout's paths alone);
// elsewhere today's layout on disk.
var layoutTodayFuncs = map[layoutFunc]string{
	{"internal/adopt/journal.go", "storeKey"}:                   "adopt runs on format 4 alone (design-8 4.1), whose keys are SpaceStores': a journal's key read as one",
	{"internal/access/pagepaths.go", "Access.SpaceStoreRules"}:  "adopt runs on format 4 alone, where a space is a store of its own: the rules its folder's paths are judged by are SpaceStores'",
	{"internal/adopt/name.go", "KeyKind"}:                       "adopt runs on format 4 alone (design-8 4.1): a key's owner read as one store per space reads it (FolderOwner)",
	{"adoptreport.go", "adoptRun.adoptReaders"}:                 "adopt runs on format 4 alone (design-8 4.1): a private or personal space's user read from its key as KeyKind reads it (FolderOwner)",
	{"internal/access/place.go", "Access.HistoryPlaceOf"}:       "branches on the wiki's layout",
	{"internal/access/place.go", "Access.historyPlaceOfSpaced"}: "HistoryPlaceOf's SpaceStores arm",
	{"internal/access/place.go", "Access.KeptNowhere"}:          "branches on the wiki's layout",
	{"internal/access/place.go", "Access.ListsOwnerAt"}:         "branches on the wiki's layout",
	{"internal/access/place.go", "Access.OwnersOnDisk"}:         "branches on the wiki's layout",
	{"internal/access/place.go", "Access.SpaceTopByName"}:       "branches on the wiki's layout",
	{"internal/access/place.go", "spaceTopByNameOneStore"}:      "SpaceTopByName's OneStore arm",
	{"internal/access/place.go", "Access.StrayPrivate"}:         "branches on the wiki's layout",
	{"internal/access/place.go", "Access.isMainTaskFile"}:       "branches on the wiki's layout",
	{"internal/access/place.go", "Access.placeOfOneStore"}:      "PlaceOf's OneStore arm",
	{"internal/access/place.go", "SpaceStoresPlaceOf"}:          "the new layout's reading itself, free of an Access, for PlaceOf's SpaceStores arm and the format's readers check",
	{"internal/reformat/plan.go", "Plan.table"}:                 "the format's spaces table: each space's folder in the old layout",
	{"internal/reformat/plan.go", "Plan.key"}:                   "the format's plan: a space's store's key in the new layout",
	{"internal/reformat/text.go", "Text"}:                       "the format's rewrite: a page's links read under the old layout, written under the new",
	{"internal/reformat/state.go", "config"}:                    "the format's rewrite: the imprint's and privacy policy's links read under the old layout, written under the new",
	{"internal/reformat/state.go", "usersPrefix"}:               "the format's rewrite: a noshare folder of or holding the users' read under the old layout, written under the new",
	{"internal/reformat/tasks.go", "TaskText"}:                  "the format's rewrite: a task's text read from its owner's top under the old layout, the new",
	{"internal/reformat/uploads.go", "linkRewrite.upload"}:      "the format's rewrite: an upload link of a page's own space written relative under the new layout",
	{"internal/reformat/uploads.go", "uploadsDir"}:              "the format's rewrite: the uploads' folder's name in the old layout",
	{"internal/reformat/uploads.go", "oldUploadRel"}:            "the format's rewrite: where the old layout keeps an upload link's file",
	{"internal/access/pagepaths.go", "OneStoreTaskFolderOwner"}: "the old layout's reading of a task folder itself, free of an Access, for the format",
	{"internal/access/place.go", "OneStorePlaceOf"}:             "the old layout's reading itself, free of an Access, for PlaceOf's OneStore arm and the format",
	{"internal/access/place.go", "appendStoreFolder"}:           "SpaceStores' store folders, called from its arms alone",
	{"internal/access/place.go", "inMainFolder"}:                "OneStore's main folder, called from guidePullable's OneStore arm alone",
	{"transfer.go", "countPages"}:                               "an import's tree as the archive's layout keeps it on disk (design-R7, R7h's list)",
	{"transfer.go", "importRun.checkRepoOwners"}:                "an archive's repositories in users' and spaces' folders, which only a wiki kept per space has (no wiki's Store yet)",
	{"transfer.go", "importRun.writeState"}:                     "an import's repositories given the uploads' globs of the archive's layout, read from its list (no wiki's Store yet)",
	{"internal/history/gitstore.go", "NoDeltaForUploads"}:       "the uploads' globs of the one repository at Data/.git (design-R7 section 5, F11)",
	{"internal/pagefiles/pages.go", "LinkTarget"}:               "6b's, until it is handed a From (design-R7, R7h's list)",
	{"internal/pagefiles/pages.go", "RelHref"}:                  "6b's, until it is handed a From (design-R7, R7h's list)",
	{"internal/web/views.go", "funcs"}:                          "the templates' folder words: templates are 6e's (design-R7 section 5)",
	{"internal/wiki/wikitest/wikitest.go", "OldLayout"}:         "the upgrade from 0.7's folders into today's, for the tests",
	{"internal/wiki/wikitest/spacestores.go", "OnSpaceStores"}:  "the tests' split of a wiki among stores (store.Store.SplitStores)",
	{"internal/wiki/wikitest/wikitest.go", "New"}:               "a test's pages named by wiki rels of today's layout, one in no store's folder refused (place.StoreOf)",
}

// layoutNamesFiles: every Go file go build takes, but tests, relative to
// go/ and slash-separated.
func layoutNamesFiles(t *testing.T) []string {
	t.Helper()
	var out []string
	for _, dir := range goFolders(t) {
		files, err := filepath.Glob(dir + "/*.go")
		if err != nil {
			t.Fatal(err)
		}
		for _, f := range files {
			if !strings.HasSuffix(f, "_test.go") {
				out = append(out, filepath.ToSlash(f))
			}
		}
	}
	return out
}

func layoutNamesRead(t *testing.T, file string) string {
	t.Helper()
	b, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// layoutNamesFound: where src, the file file, names a layout where it may
// not; the listed funcs it names one in marked in seen.
func layoutNamesFound(file, src string, seen map[layoutFunc]bool) []string {
	if layoutNamesHasPrefix(file, layoutTodayPackages) || layoutNamesHasPrefix(file, layoutTodayFolders) {
		return nil
	}
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, file, src, parser.SkipObjectResolution)
	if err != nil {
		return []string{err.Error()}
	}
	compared := map[ast.Expr]bool{}
	var found []string
	var check func(fn string, n ast.Node)
	check = func(fn string, n ast.Node) {
		ast.Inspect(n, func(n ast.Node) bool {
			switch x := n.(type) {
			case *ast.BinaryExpr:
				if x.Op == token.EQL || x.Op == token.NEQ {
					compared[x.X], compared[x.Y] = true, true
				}
			case *ast.CaseClause:
				for _, e := range x.List {
					compared[e] = true
				}
			case *ast.SelectorExpr:
				if !layoutName(x) || compared[x] {
					return true
				}
				if key := (layoutFunc{file, fn}); layoutTodayFuncs[key] != "" {
					seen[key] = true
					return true
				}
				found = append(found, fset.Position(x.Pos()).String()+": place."+x.Sel.Name+
					" handed outside the code whose subject is the layout: ask the wiki's (Store.Layout()), "+
					"or, where the subject is today's layout on disk, list the func in layoutTodayFuncs with why")
			}
			return true
		})
	}
	for _, d := range f.Decls {
		switch x := d.(type) {
		case *ast.FuncDecl:
			fn := x.Name.Name
			if x.Recv != nil && len(x.Recv.List) == 1 {
				fn = layoutNamesRecv(x.Recv.List[0].Type) + "." + fn
			}
			check(fn, x)
		case *ast.GenDecl:
			for _, spec := range x.Specs {
				check(layoutNamesSpec(spec), spec)
			}
		}
	}
	return found
}

// layoutNamesSpec: the name a package-level spec is listed by in
// layoutTodayFuncs: a var's or const's first name, a type's name; ""
// for an import.
func layoutNamesSpec(spec ast.Spec) string {
	switch x := spec.(type) {
	case *ast.ValueSpec:
		return x.Names[0].Name
	case *ast.TypeSpec:
		return x.Name.Name
	}
	return ""
}

// layoutName: sel is place.OneStore or place.SpaceStores.
func layoutName(sel *ast.SelectorExpr) bool {
	id, ok := sel.X.(*ast.Ident)
	return ok && id.Name == "place" && (sel.Sel.Name == "OneStore" || sel.Sel.Name == "SpaceStores")
}

func layoutNamesRecv(e ast.Expr) string {
	switch x := e.(type) {
	case *ast.StarExpr:
		return layoutNamesRecv(x.X)
	case *ast.IndexExpr:
		return layoutNamesRecv(x.X)
	case *ast.Ident:
		return x.Name
	}
	return ""
}

func layoutNamesHasPrefix(s string, prefixes []string) bool {
	return slices.ContainsFunc(prefixes, func(p string) bool { return strings.HasPrefix(s, p) })
}

// A private space's folder is the layout's (PrivateSpaceFolder), never a
// user's folder joined to a name: under SpaceStores the personal space's
// folder is ~/alice/home, and a private space ~/alice/journal lies beside
// it, not in it (design-R7, F6). A join is UserFolder(…) (a layout's, or
// any function so named) followed, anywhere in a chain of +, by a string
// starting "/" with a name after it in the literal or in what is added
// next; or handed to path.Join or filepath.Join with more after it, or to
// fmt.Sprintf with a "/" and more after a verb (userFolderJoins). A prefix
// alone, UserFolder(…) + "/" as the last operand, is no join. Package place,
// which spells the folders, and the fixtures that build today's folders
// (layoutTodayFolders) are not read; nor are tests.
func TestNoUserFolderIsJoinedToAName(t *testing.T) {
	read := 0
	for _, file := range layoutNamesFiles(t) {
		if strings.HasPrefix(file, "internal/place/") || layoutNamesHasPrefix(file, layoutTodayFolders) {
			continue
		}
		read++
		for _, found := range userFolderJoins(file, layoutNamesRead(t, file)) {
			t.Error(found)
		}
	}
	if read == 0 {
		t.Fatal("no Go file read: the guard would pass whatever the source says")
	}
}

// Each plant the join guard is to refuse is refused, and a prefix passes.
func TestUserFolderJoinGuardRefusesItsPlants(t *testing.T) {
	for _, c := range []struct {
		expr    string
		refused bool
	}{
		{`l.UserFolder(user) + "/" + space`, true},
		{`l.UserFolder(user) + "/journal"`, true},
		{`place.OneStore.UserFolder(u) + "/" + s + "/index"`, true},
		{`(l.UserFolder(user) + "/") + space`, true},
		{`"x" + l.UserFolder(u) + "/" + s`, true},
		{`path.Join(l.UserFolder(u), s)`, true},
		{`filepath.Join(data, l.UserFolder(u), s)`, true},
		{`fmt.Sprintf("%s/%s", l.UserFolder(u), s)`, true},
		{`fmt.Sprintf("%s/journal", l.UserFolder(u))`, true},
		{`strings.ToLower(l.UserFolder(u)+"/"+s) + ".md"`, true},
		{`"x" + path.Join(l.UserFolder(u), s)`, true},
		{`"x" + fmt.Sprintf("%s/%s", l.UserFolder(u), s)`, true},
		{`filepath.Join(data, l.UserFolder(u))`, false},
		{`fmt.Sprintf("%s/", l.UserFolder(u))`, false},
		{`strings.CutPrefix(p, l.UserFolder(user)+"/")`, false},
		{`"in " + l.UserFolder(user) + "/"`, false},
		{`l.PrivateSpaceFolder(user, space)`, false},
		{`l.SpaceFolder(name) + "/" + rest`, false},
	} {
		src := "package x\n\nvar v = " + c.expr + "\n"
		if found := userFolderJoins("internal/web/x.go", src); (len(found) > 0) != c.refused {
			t.Errorf("%s: refused %v, want %v (%q)", c.expr, len(found) > 0, c.refused, found)
		}
	}
}

// userFolderJoins: where src, the file file, joins a user's folder to a
// name: in a chain of + (parenthesized parts read as one chain), a
// UserFolder(…) followed by a string starting "/" with a name after it
// or more added; path.Join or filepath.Join with a UserFolder(…) and
// anything after it; fmt.Sprintf with a UserFolder(…) argument and a
// verb followed by "/" and more in its format. Inside each part of a
// chain, and in every call's arguments, the same is looked for.
func userFolderJoins(file, src string) []string {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, file, src, parser.SkipObjectResolution)
	if err != nil {
		return []string{err.Error()}
	}
	var found []string
	refuse := func(n ast.Node) {
		found = append(found, fset.Position(n.Pos()).String()+": a user's folder joined to a name: ask the layout's PrivateSpaceFolder (or PrivateStoresFolder)")
	}
	var visit func(n ast.Node) bool
	visit = func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.BinaryExpr:
			if x.Op != token.ADD {
				return true
			}
			ops := userFolderChain(x)
			for i := 0; i+1 < len(ops); i++ {
				if lit := userFolderSlashLit(ops[i+1]); userFolderCall(ops[i]) && lit != "" && (len(lit) > 1 || i+2 < len(ops)) {
					refuse(x)
					break
				}
			}
			// The chain's parts read whole above; what is inside each
			// part (a call's arguments, a nested chain) is read here.
			for _, op := range ops {
				ast.Inspect(op, visit)
			}
			return false
		case *ast.CallExpr:
			if userFolderJoinCall(x) {
				refuse(x)
			}
		}
		return true
	}
	ast.Inspect(f, visit)
	return found
}

// userFolderChain: the operands of the chain of + at e, left to right,
// parentheses looked through.
func userFolderChain(e ast.Expr) []ast.Expr {
	if b, ok := ast.Unparen(e).(*ast.BinaryExpr); ok && b.Op == token.ADD {
		return append(userFolderChain(b.X), userFolderChain(b.Y)...)
	}
	return []ast.Expr{e}
}

// userFolderJoinCall: call is path.Join or filepath.Join with a
// UserFolder(…) before its last argument, or fmt.Sprintf with one among
// its arguments and a verb followed by "/" and more in its format.
func userFolderJoinCall(call *ast.CallExpr) bool {
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok {
		return false
	}
	pkg, _ := sel.X.(*ast.Ident)
	switch {
	case pkg == nil:
		return false
	case (pkg.Name == "path" || pkg.Name == "filepath") && sel.Sel.Name == "Join":
		return slices.ContainsFunc(call.Args[:max(len(call.Args)-1, 0)], userFolderCall)
	case pkg.Name == "fmt" && sel.Sel.Name == "Sprintf" && len(call.Args) > 1:
		lit, ok := call.Args[0].(*ast.BasicLit)
		if !ok {
			return false
		}
		format, err := strconv.Unquote(lit.Value)
		return err == nil && regexp.MustCompile(`%[a-z]/.`).MatchString(format) && slices.ContainsFunc(call.Args[1:], userFolderCall)
	}
	return false
}

// userFolderCall: e is a call of a function or method named UserFolder.
func userFolderCall(e ast.Expr) bool {
	call, ok := ast.Unparen(e).(*ast.CallExpr)
	if !ok {
		return false
	}
	switch fun := call.Fun.(type) {
	case *ast.SelectorExpr:
		return fun.Sel.Name == "UserFolder"
	case *ast.Ident:
		return fun.Name == "UserFolder"
	}
	return false
}

// userFolderSlashLit: e's value where it is a string literal starting with "/",
// else "".
func userFolderSlashLit(e ast.Expr) string {
	lit, ok := ast.Unparen(e).(*ast.BasicLit)
	if !ok || lit.Kind != token.STRING {
		return ""
	}
	v, err := strconv.Unquote(lit.Value)
	if err != nil || !strings.HasPrefix(v, "/") {
		return ""
	}
	return v
}
