package main

import (
	"go/ast"
	"go/parser"
	"go/scanner"
	"go/token"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/tasksyntax"
)

// The tests' helpers live once, in wikitest (go/internal/wiki/wikitest),
// which package main's tests and the wiki's external tests (package
// wiki_test) import. The wiki's internal tests (package wiki, those that
// name what is the wiki's alone) can't: wikitest imports the wiki. So they
// keep a copy of each helper they call, in internal/wiki/helpers_test.go,
// and this guard holds each copy to its twin in wikitest, so that the two
// can't drift apart: the same declaration, token for token, once "wiki."
// is taken out and the helpers' names are mapped to each other. A copy that
// isn't listed fails, and so does a listed one that is gone.

// wikiHelperTwins: each helper of helpers_test.go by its name there, and its
// twin's name in wikitest.
var wikiHelperTwins = map[string]string{
	"clock":         "Clock",
	"configWiki":    "ConfigWiki",
	"configWikiOn":  "configWikiOn",
	"askDigest":     "AskDigest",
	"failingGit":    "FailingGit",
	"fileText":      "FileText",
	"importOpWiki":  "ImportOpWiki",
	"must":          "Must",
	"mustList":      "MustList",
	"mustParse":     "MustParse",
	"newIn":         "newIn",
	"newTestTask":   "NewTask",
	"openByID":      "OpenByID",
	"ownList":       "OwnList",
	"refusedWith":   "RefusedWith",
	"set":           "Set",
	"teamList":      "TeamList",
	"testWiki":      "New",
	"withGroups":    "WithGroups",
	"withUsers":     "WithUsers",
	"writeTestPage": "WritePage",
}

// TestTheWikisHelpersAreWikitests: every declaration of helpers_test.go is
// a copy of its twin in wikitest, and every twin listed is in both files.
func TestTheWikisHelpersAreWikitests(t *testing.T) {
	copies := topDecls(t, "internal/wiki/helpers_test.go")
	twins := topDecls(t, "internal/wiki/wikitest/wikitest.go")
	back := map[string]string{}
	for name, twin := range wikiHelperTwins {
		back[twin] = name
	}
	for _, name := range tasksyntax.SortedKeys(copies) {
		twin, ok := wikiHelperTwins[name]
		if !ok {
			t.Errorf("internal/wiki/helpers_test.go declares %s, which is no copy of a helper of wikitest: "+
				"a helper the internal tests alone use goes in the file of the tests that use it, "+
				"one the tests of both packages use in wikitest, with its copy here listed in wikiHelperTwins.", name)
			continue
		}
		if twins[twin] == "" {
			t.Errorf("%s in internal/wiki/helpers_test.go is the copy of wikitest.%s, which isn't there: "+
				"take the copy out, or the entry in wikiHelperTwins if wikitest names it otherwise now.", name, twin)
			continue
		}
		if mine, theirs := helperTokens(copies[name], nil), helperTokens(twins[twin], back); !slices.Equal(mine, theirs) {
			t.Errorf("%s (internal/wiki/helpers_test.go) is no longer wikitest.%s: a helper is changed in both, the same way.\n"+
				"  here:     %s\n  wikitest: %s", name, twin, strings.Join(mine, " "), strings.Join(theirs, " "))
		}
	}
	for _, name := range tasksyntax.SortedKeys(wikiHelperTwins) {
		if copies[name] == "" {
			t.Errorf("wikiHelperTwins lists %s, which internal/wiki/helpers_test.go doesn't declare: take the entry out.", name)
		}
	}
}

// topDecls: the file's functions, variables and types by name (a method
// by its type's and its own: newsSMTP.config), each as its text without
// its doc comment.
func topDecls(t *testing.T, path string) map[string]string {
	t.Helper()
	src, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, path, src, 0)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	text := func(n ast.Node) string {
		return string(src[fset.Position(n.Pos()).Offset:fset.Position(n.End()).Offset])
	}
	for _, d := range f.Decls {
		switch x := d.(type) {
		case *ast.FuncDecl:
			name := x.Name.Name
			if x.Recv != nil { // a method, by its type: newsSMTP.config
				recv := x.Recv.List[0].Type
				if star, ok := recv.(*ast.StarExpr); ok {
					recv = star.X
				}
				name = recv.(*ast.Ident).Name + "." + name
			}
			out[name] = text(x)
		case *ast.GenDecl:
			if x.Tok == token.VAR {
				out[x.Specs[0].(*ast.ValueSpec).Names[0].Name] = text(x)
			}
			if x.Tok == token.TYPE {
				out[x.Specs[0].(*ast.TypeSpec).Name.Name] = text(x)
			}
		}
	}
	if len(out) == 0 {
		t.Fatalf("%s declares nothing: the guard would compare nothing", path)
	}
	return out
}

// helperTokens: a declaration's tokens, "wiki." taken out, and each name
// rename maps (one not selected, not x.Name) written as it maps it.
func helperTokens(decl string, rename map[string]string) []string {
	return helperTokensOut(decl, rename, "wiki")
}

// helperTokensOut: helperTokens with the packages out whose names go
// ("wiki." of wiki.X, where the wiki's own tests say X); a name rename
// maps to a qualified one (a forward: people.User) is written as its
// three tokens, but where it names a field (User: …).
func helperTokensOut(decl string, rename map[string]string, out ...string) []string {
	var s scanner.Scanner
	fset := token.NewFileSet()
	s.Init(fset.AddFile("", -1, len(decl)), []byte(decl), nil, 0)
	var words []string
	prev, forwarded := token.ILLEGAL, "" // forwarded: the name just read as a forward
	for {
		_, tok, lit := s.Scan()
		if tok == token.EOF {
			break
		}
		word := tok.String()
		if lit != "" && tok != token.SEMICOLON { // a line's end is a semicolon as any other
			word = lit
		}
		if tok == token.COLON && forwarded != "" { // a field's name (Owner: …), no forward
			words = append(words[:len(words)-3], forwarded)
		}
		forwarded = ""
		if tok == token.IDENT && prev != token.PERIOD && rename[lit] != "" {
			word = rename[lit]
			if pkg, sel, ok := strings.Cut(word, "."); ok { // a forward: as the copy writes it
				words, word, forwarded = append(words, pkg, "."), sel, lit
			}
		}
		if tok == token.PERIOD && len(words) > 0 && slices.Contains(out, words[len(words)-1]) && prev == token.IDENT {
			words = words[:len(words)-1]
			prev = tok
			continue
		}
		words = append(words, word)
		prev = tok
	}
	return words
}

// News's tests (go/internal/news) keep copies of the wiki's test helpers
// they were written on, named news…: package news can't import the wiki's
// tests. This guard holds each copy to its twin among the wiki's tests as
// the one above holds the wiki's to wikitest: the same declaration, token
// for token, once the wiki's forwards are read as the qualified names
// they forward to (User as people.User: wikiForwards) and the helpers'
// names are mapped to each other; any other name, qualified or not, as
// written. A helper named news… that is neither listed as a copy nor
// in newsOwnHelpers with why fails, and so does a listed one that is gone.

// newsHelperTwins: each copy among news's tests by its name there, and its
// twin's name among the wiki's tests (a method as Type.name).
var newsHelperTwins = map[string]string{
	"newsWiki":          "", // the type only: mapped to Wiki, not compared
	"newsConfig":        "configWiki",
	"newsConfigOn":      "configWikiOn",
	"newsSet":           "set",
	"newsCommitPage":    "commitPage",
	"newsZoneSettings":  "zoneSettings",
	"newsWithGroups":    "withGroups",
	"newsWithUsers":     "withUsers",
	"newsCommitText":    "commitText",
	"newsFailingGit":    "failingGit",
	"newsStderrOf":      "stderrOf",
	"newsWriteTestPage": "writeTestPage",
	"newsWriteSpace":    "writeSpace",
}

// newsOwnHelpers: news's helpers named news… that are no copy, and why.
var newsOwnHelpers = map[string]string{
	"newsOnDiskOnly":     "wikitest's OnDiskOnly, which the wiki's internal tests don't call: no twin",
	"newsAskWiki":        "the wiki's askWiki, opsWiki and membersWiki in one: news has no spaces' ops to make them",
	"newsChangeByHand":   "the wiki's ownChangeByHand, moved here whole: no twin is left",
	"newsHistory":        "the wiki's historyWiki without its git set-up: testNews turns git on",
	"newsMailOn":         "digest_test's mailOn, moved here whole: no twin is left",
	"newsHeadOf":         "the wiki's headOf on the repository of a store it names (a repository per space): the wiki's tests are not converted yet",
	"newsMoveWiki":       "the wiki's moveWiki with its pages given to testNews, each store's first commit: the wiki's tests are not converted yet",
	"newsMakeRepos":      "testNews's repository per store, made in place as a format makes it: the wiki's testWiki keeps no git",
	"newsGitAt":          "git run in a folder by hand, for newsMakeRepos and newsGitIn: no twin",
	"newsGitIn":          "git by hand in a store's repository, where the wiki's tests ran RunGit at the wiki's top: no twin yet",
	"newsMovePageTo":     "the wiki's movePageTo through content's CheckRename and RenamePageOp, the wiki's door",
	"newsMoveWikiLanded": "newsMoveWiki with its pages landed in a store that keeps no file: the wiki's tests run on git alone",
	"newsYesTo":          "the wiki's yesTo with its digestOf in it",
	"newsSMTP":           "the wiki's fakeSMTP without STARTTLS",
	"newsSMTP.serve":     "fakeSMTP's serve without STARTTLS",
	"newsSMTP.config":    "fakeSMTP's config with a map's lookup for the wiki's envMap",
	"newsSMTP.mailsSent": "the wiki's mail tests ask fakeSMTP's fields: no twin",
	"newsStartSMTP":      "the wiki's startSMTP without STARTTLS",
}

// TestNewsHelpersAreTheWikis: every helper of news's tests named news… is
// a copy of its twin among the wiki's tests, or listed as its own.
func TestNewsHelpersAreTheWikis(t *testing.T) {
	checkHelperTwins(t, helperCopies{
		pkg: "news", twins: newsHelperTwins, own: newsOwnHelpers,
		rename: map[string]string{"newsWiki": "Wiki", "testNews": "testWiki", "newsSMTP": "fakeSMTP"},
	})
}

// Spaces' tests (go/internal/spaces) keep copies of the wiki's test
// helpers they were written on, named spaces…, as news's do, held to
// their twins the same way; the packages' names that differ are also
// "refusal." and "history." (refusal.Refusal, history.ChangesOf, where the
// wiki says Refusal and ChangesOf).

// spacesHelperTwins: each copy among spaces' tests by its name there, and
// its twin's name among the wiki's tests.
var spacesHelperTwins = map[string]string{
	"spacesTestWiki":    "", // the type only: mapped to Wiki, not compared
	"spacesAskDigest":   "askDigest",
	"spacesChangesSay":  "changesSay",
	"spacesClock":       "clock",
	"spacesConfig":      "configWiki",
	"spacesConfigOn":    "configWikiOn",
	"spacesDigestOf":    "digestOf",
	"spacesEntriesUser": "entriesUser",
	"spacesFailingGit":  "failingGit",
	"spacesGitIn":       "gitIn",
	"spacesGitOut":      "gitOut",
	"spacesHeadCommit":  "headCommit",
	"spacesMembersWiki": "membersWiki",
	"spacesMust":        "must",
	"spacesMustList":    "mustList",
	"spacesMustParse":   "mustParse",
	"spacesNewTestTask": "newTestTask",
	"spacesOldTask":     "oldTask",
	"spacesOpenByID":    "openByID",
	"spacesOwnList":     "ownList",
	"spacesRefusedWith": "refusedWith",
	"spacesSet":         "set",
	"spacesSpacesWiki":  "spacesWiki",
	"spacesStderrOf":    "stderrOf",
	"spacesTaskFilesOf": "taskFilesOf",
	"spacesTeamList":    "teamList",
	"spacesWithGroups":  "withGroups",
	"spacesWithUsers":   "withUsers",
	"spacesWriteSpace":  "writeSpace",
	"spacesYesTo":       "yesTo",
}

// spacesOwnHelpers: spaces' helpers named spaces… that are no copy, and
// why.
var spacesOwnHelpers = map[string]string{
	"spacesSpacedWiki":      "testSpaces on the stores of place.SpaceStores (SplitStores), which spaces' own guide count and private folders are asked under; wikitest.OnSpaceStores is a door's, which spaces' tests can't import",
	"spacesSpacedWikiOn":    "spacesSpacedWiki on stores a test names (a private space's beside a made space's of its name), for the same reason",
	"spacesSpacedPagesStay": "that a spaces test's pages are still on disk after a refused plan, by their files: the wiki's tests have no such check",
	"spacesSQLiteOpen":      "the SQLite store's opener for spaces' tests, set by its file under the tag sqlitestore alone; the wiki's tests have no seam yet (B6.8b2)",
	"spacesSQLiteOpener":    "spacesSQLiteOpen's value in the build with the tag sqlitestore, its stores closed when the test ends",
	"spacesOnSQLite":        "testSpaces on the SQLite store (store.OpenerInUse()), for who may take a name there; the wiki's tests have no such seam yet (B6.8b2)",
	"spacesSQLiteLand":      "a version by a user landed through the store, for spacesOnSQLite's names; spaces' own",
	"spacesS3Skips":         "plants the entries the store's listing skips (a pipe, a locked folder) for the strict listings of spaces' moves; no test of the wiki's plants them",
	"spacesS3Lock":          "a folder made unreadable until the test ends, for spacesS3Skips and an end's target; spaces' own",
	"spacesS3Each":          "runs a test of spaces' strict listings once per kind of skipped entry (spacesS3Skips)",
	"spacesS3Refused":       "an error that isn't the question asked before a yes, for spaces' strict listings",
	"spacesS3Still":         "a page still on disk after a refused move, for spaces' strict listings",
	"spacesEndIt":           "the wiki's endIt with the yes planned (spacesEndSpaceYes), not taken from EndSpaceOp's question: the wiki can't plan an end",
	"spacesEndSpaceYes":     "plans the end through spaces' unexported planSpaceEnd and endAsked: the wiki's tests take the yes from the question instead",
	"spacesRestoreSpaceYes": "asks spaces' unexported restoreAsk, which the wiki's tests can't: none of theirs restores a space",
	"spacesSpaceMembersYes": "asks spaces' unexported membersAsked; no test of the wiki's needs it",
	"spacesHookBody":        "TestTestSpacesWiresNewWikisHooks' reading of a hook's body: no twin",
	"spacesReadOnly":        "a user's connection that only reads: the wiki's tests have no copy since its one user went to tasks (newGeneralReadOnly)",
	"spacesByHand":          "wikitest.ByHand for spaces' wiki, which is no wiki.Wiki: a file on disk on git, landed in the store on SQLite",
	"spacesThere":           "a page or file there, on disk on git, in the store on SQLite; the wiki's tests ask the store through wikitest",
	"spacesTextOf":          "a page's or file's text, on disk on git, in the store on SQLite; the wiki's tests ask the store through wikitest",
	"spacesOnDiskOnly":      "wikitest.OnDiskOnly, which spaces' tests can't import (wikitest imports the wiki, which imports spaces)",
	"spacesFileText":        "the wiki's fileText once, now its writes and reads go through the store on SQLite (spacesByHand, spacesReadFile, spacesCommitAs); the wiki's tests do that through wikitest",
	"spacesGitOpsWiki":      "the wiki's gitOpsWiki once, now its writes and reads go through the store on SQLite (spacesByHand, spacesReadFile, spacesCommitAs); the wiki's tests do that through wikitest",
	"spacesHeadOf":          "the wiki's headOf once, now its writes and reads go through the store on SQLite (spacesByHand, spacesReadFile, spacesCommitAs); the wiki's tests do that through wikitest",
	"spacesHeadSHA":         "the wiki's headSHA once, now its writes and reads go through the store on SQLite (spacesByHand, spacesReadFile, spacesCommitAs); the wiki's tests do that through wikitest",
	"spacesImportOpWiki":    "the wiki's importOpWiki once, now its writes and reads go through the store on SQLite (spacesByHand, spacesReadFile, spacesCommitAs); the wiki's tests do that through wikitest",
	"spacesMembersOf":       "the wiki's membersOf once, now its writes and reads go through the store on SQLite (spacesByHand, spacesReadFile, spacesCommitAs); the wiki's tests do that through wikitest",
	"spacesNamingNamed":     "the wiki's namingNamed once, now its writes and reads go through the store on SQLite (spacesByHand, spacesReadFile, spacesCommitAs); the wiki's tests do that through wikitest",
	"spacesPutFile":         "the wiki's putFile once, now its writes and reads go through the store on SQLite (spacesByHand, spacesReadFile, spacesCommitAs); the wiki's tests do that through wikitest",
	"spacesPutTestFile":     "the wiki's putTestFile once, now its writes and reads go through the store on SQLite (spacesByHand, spacesReadFile, spacesCommitAs); the wiki's tests do that through wikitest",
	"spacesWriteTasks":      "the wiki's writeTasks once, now its writes and reads go through the store on SQLite (spacesByHand, spacesReadFile, spacesCommitAs); the wiki's tests do that through wikitest",
	"spacesWriteTestPage":   "the wiki's writeTestPage once, now its writes and reads go through the store on SQLite (spacesByHand, spacesReadFile, spacesCommitAs); the wiki's tests do that through wikitest",
	"spacesPathByHand":      "spacesByHand of a path in the wiki's folder, its mode kept on git",
	"spacesRelOf":           "a path's rel in the wiki's folder, for spacesByHand's helpers",
	"spacesTasksByHand":     "a task file written by hand: taskfiles.Write on git, landed in the store on SQLite",
	"spacesGoneByHand":      "a file taken away by hand: removed on git, its removal landed on SQLite",
	"spacesCommitAs":        "GitCommit on git, a landing by the user on SQLite; the wiki's tests land through wikitest.LandTexts",
	"spacesInStore":         "whether a path is asked of the store (SQLite, outside the dot files) or of the disk",
	"spacesReadFile":        "os.ReadFile, asked of the store on SQLite",
	"spacesPageText":        "a page's text read as spacesReadFile reads it",
	"spacesExists":          "pagefiles.Exists, asked of the store on SQLite",
	"spacesEntriesUnder":    "the store's files below a folder, for spacesExists and filesUnder",
	"spacesNamingWiki":      "the wiki's namingWiki once, calling helpers of spaces' own that ask the store on SQLite",
	"spacesOpsWiki":         "the wiki's opsWiki once, calling helpers of spaces' own that ask the store on SQLite",
	"spacesWritePages":      "the wiki's writePages once, calling helpers of spaces' own that ask the store on SQLite",
	"spacesEndedUploadsPut": "the wiki's endedUploadsPut, moved with its only test (TestAnEndedSpacesUploadsAreServedToNoOne)",
	"spacesCopiesSaid":      "the wiki's copiesSaid, moved with its only test (TestAnEndedSpacesUploadsAreServedToNoOne)",
}

// TestSpacesHelpersAreTheWikis: every helper of spaces' tests named
// spaces… is a copy of its twin among the wiki's tests, or listed as its
// own.
func TestSpacesHelpersAreTheWikis(t *testing.T) {
	checkHelperTwins(t, helperCopies{
		pkg: "spaces", twins: spacesHelperTwins, own: spacesOwnHelpers,
		rename: map[string]string{"spacesTestWiki": "Wiki", "testSpaces": "testWiki"},
	})
}

// helperCopies: the copies of the wiki's test helpers in the tests of
// go/internal/<pkg>, each named <pkg>…: twins maps a copy to the wiki's
// helper it copies ("" for a type only renamed), own names those that are
// no copy and why; rename maps the package's own names to the wiki's
// (besides the copies' to their twins).
type helperCopies struct {
	pkg        string
	twins, own map[string]string
	rename     map[string]string
}

// checkHelperTwins: every helper of c.pkg's tests named c.pkg… is a copy
// of its twin among the wiki's tests, token for token, or one of c.own;
// every name listed is declared. Names are compared as written, qualified:
// only the wiki's forwards (wikiForwards: User for people.User) are read
// as what they forward to, so a copy's content.X is no twin of a wiki's
// own X.
func checkHelperTwins(t *testing.T, c helperCopies) {
	t.Helper()
	copies, twins := testFilesDecls(t, "internal/"+c.pkg), testFilesDecls(t, "internal/wiki")
	forwards := wikiForwards(t)
	rename := maps.Clone(c.rename)
	for name, twin := range c.twins {
		if twin != "" && !strings.Contains(name, ".") {
			rename[name] = twin
		}
	}
	for _, name := range tasksyntax.SortedKeys(copies) {
		if !strings.HasPrefix(name, c.pkg) {
			continue
		}
		twin, ok := c.twins[name]
		switch {
		case !ok && c.own[name] == "":
			t.Errorf("%s's tests declare %s, neither a copy listed in %sHelperTwins nor one of %sOwnHelpers: "+
				"list the wiki's helper it copies, or say in %sOwnHelpers why it is %s's own.", c.pkg, name, c.pkg, c.pkg, c.pkg, c.pkg)
		case !ok || twin == "":
		case twins[twin] == "":
			t.Errorf("%s in %s's tests is the copy of the wiki's %s, which isn't there: "+
				"take the copy out, or change its entry in %sHelperTwins.", name, c.pkg, twin, c.pkg)
		default:
			mine := helperTokensOut(copies[name], rename)
			theirs := helperTokensOut(twins[twin], forwards)
			if !slices.Equal(mine, theirs) {
				t.Errorf("%s (%s's tests) is no longer the wiki's %s: a helper is changed in both, the same way.\n"+
					"  %s: %s\n  wiki: %s", name, c.pkg, twin, c.pkg, strings.Join(mine, " "), strings.Join(theirs, " "))
			}
		}
	}
	for _, name := range tasksyntax.SortedKeys(c.twins) {
		if copies[name] == "" {
			t.Errorf("%sHelperTwins lists %s, which %s's tests don't declare: take the entry out.", c.pkg, name, c.pkg)
		}
	}
	for _, name := range tasksyntax.SortedKeys(c.own) {
		if copies[name] == "" {
			t.Errorf("%sOwnHelpers lists %s, which %s's tests don't declare: take the entry out.", c.pkg, name, c.pkg)
		}
	}
}

// testFilesDecls: topDecls of every _test.go file of the folder, together.
// wikiForwards: the wiki's names that are another package's under the
// wiki's name (an alias or a value, Settings = people.Settings, in its
// files outside the tests), each as the qualified name it forwards to.
func wikiForwards(t *testing.T) map[string]string {
	t.Helper()
	paths, _ := filepath.Glob("internal/wiki/*.go")
	fset := token.NewFileSet()
	out := map[string]string{}
	for _, p := range paths {
		if strings.HasSuffix(p, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, p, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range f.Decls {
			g, ok := d.(*ast.GenDecl)
			if !ok {
				continue
			}
			for _, spec := range g.Specs {
				var names []*ast.Ident
				var values []ast.Expr
				switch x := spec.(type) {
				case *ast.TypeSpec:
					if x.Assign.IsValid() {
						names, values = []*ast.Ident{x.Name}, []ast.Expr{x.Type}
					}
				case *ast.ValueSpec:
					names, values = x.Names, x.Values
				}
				for i, v := range values {
					if sel, ok := v.(*ast.SelectorExpr); ok && i < len(names) {
						if pkg, ok := sel.X.(*ast.Ident); ok {
							out[names[i].Name] = pkg.Name + "." + sel.Sel.Name
						}
					}
				}
			}
		}
	}
	if out["Settings"] != "people.Settings" {
		t.Fatalf("the wiki's forwards weren't read (Settings: %q): the guard would compare unqualified names", out["Settings"])
	}
	return out
}

func testFilesDecls(t *testing.T, dir string) map[string]string {
	t.Helper()
	paths, err := filepath.Glob(filepath.Join(dir, "*_test.go"))
	if err != nil || len(paths) == 0 {
		t.Fatalf("%s: no tests found (%v): the guard would compare nothing", dir, err)
	}
	out := map[string]string{}
	for _, p := range paths {
		maps.Copy(out, topDecls(t, p))
	}
	return out
}

// Access's tests keep copies of wikitest's helpers for a wiki kept in
// another store (go/internal/access/onsqlite_test.go): package access
// can't import wikitest, which imports the wiki, which imports access.
// This guard holds each copy to its twin in wikitest as the one above
// holds the wiki's: the same declaration, token for token, once "wiki."
// is taken out, the access layer read as the wiki (ac as wk, Access as
// Wiki) and the helpers' names mapped to each other.

// accessHelperTwins: each copy in onsqlite_test.go by its name there, and
// its twin's name in wikitest.
var accessHelperTwins = map[string]string{
	"accessOnDiskOnly":     "OnDiskOnly",
	"accessNotYetOnSQLite": "NotYetOnSQLite",
	"accessByHand":         "ByHand",
	"accessLandTexts":      "LandTexts",
}

// accessOwnHelpers: onsqlite_test.go's helpers that are no copy, and why.
var accessOwnHelpers = map[string]string{
	"accessOpens":     "SafePath on git, PageNamed in another store: the access layer's own question, which wikitest has no need of",
	"accessStat":      "os.Stat on git, the store's Files.Stat in another store: no wikitest helper asks it",
	"accessByHandAll": "accessByHand's writes landed at once in another store, for a test that writes many times",
}

// TestAccessHelpersAreWikitests: every declaration of access's
// onsqlite_test.go is a copy of its twin in wikitest, or one of its own
// listed with why; every name listed is declared.
func TestAccessHelpersAreWikitests(t *testing.T) {
	const file = "internal/access/onsqlite_test.go"
	copies := topDecls(t, file)
	twins := topDecls(t, "internal/wiki/wikitest/wikitest.go")
	rename := map[string]string{"ac": "wk", "Access": "Wiki"}
	for name, twin := range accessHelperTwins {
		rename[name] = twin
	}
	for _, name := range tasksyntax.SortedKeys(copies) {
		twin, ok := accessHelperTwins[name]
		switch {
		case !ok && accessOwnHelpers[name] == "":
			t.Errorf("%s declares %s, neither a copy listed in accessHelperTwins nor one of accessOwnHelpers: "+
				"list wikitest's helper it copies, or say in accessOwnHelpers why it is access's own.", file, name)
		case !ok:
		case twins[twin] == "":
			t.Errorf("%s in %s is the copy of wikitest.%s, which isn't there: take the copy out, or change its entry.", name, file, twin)
		default:
			// wikitest's wk.Access.X is the copy's ac.X: Wiki holds its Access as a field.
			if mine, theirs := helperTokens(copies[name], rename), helperTokensOut(twins[twin], nil, "wiki", "Access"); !slices.Equal(mine, theirs) {
				t.Errorf("%s (%s) is no longer wikitest.%s: a helper is changed in both, the same way.\n"+
					"  here:     %s\n  wikitest: %s", name, file, twin, strings.Join(mine, " "), strings.Join(theirs, " "))
			}
		}
	}
	for _, name := range tasksyntax.SortedKeys(accessHelperTwins) {
		if copies[name] == "" {
			t.Errorf("accessHelperTwins lists %s, which %s doesn't declare: take the entry out.", name, file)
		}
	}
	for _, name := range tasksyntax.SortedKeys(accessOwnHelpers) {
		if copies[name] == "" {
			t.Errorf("accessOwnHelpers lists %s, which %s doesn't declare: take the entry out.", name, file)
		}
	}
}
