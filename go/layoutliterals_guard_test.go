package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// layoutLiteralExceptions: the string literals outside internal/place and
// internal/access that the guard reads as a path under spaces/, keyed by
// their file and their value, each with why it is no such path or can't be
// spelled with place's names. A literal of another value in a listed file
// is no exception.
var layoutLiteralExceptions = map[layoutLiteral]string{
	{"internal/mdtext/mdtext.go", "spaces"}:           "package place imports mdtext, so it can't import place: ToSlug reads the folder names spaces and ~ by themselves",
	{"internal/people/spacefile.go", "spaces"}:        "SpaceFilesDir is the folder .zone/spaces/ of the state, not a folder of the wiki's pages",
	{"internal/search/searchindex.go", "spaces"}:      "groupIndexes is the folder .zone/index/spaces/ of the index files, not a folder of the wiki's pages",
	{"internal/wikiarchive/wikiarchive.go", "spaces"}: "SpacesFolder is the folder .zone/spaces/ of the state in an archive, not a folder of the wiki's pages",
	{"internal/web/views.go", "spaces"}:               "the settings' module and tab named spaces, no path",
	{"internal/web/spacesweb.go", "spaces"}:           "the Spaces page's template shell setting, no path",
	{"internal/web/spacesweb.go", "/spaces/"}:         "a URL route of the Spaces page's actions, no wiki path",
	{"transfer.go", "spaces"}:                         "the plural word \"spaces\" in a message, no path",
}

// layoutLiteral: a string literal's file, relative to go/, and its value.
type layoutLiteral struct{ file, value string }

// A path under spaces/ is spelled with place's names (SpacesDir, UsersDir,
// SpaceFolder, UserFolder, PrivateSpaceFolder), never as a string literal
// in the code outside package place and package access, so that a change
// of the layout is made there alone. The test fails for a string literal
// of a non-test file that is "spaces", starts with "spaces/" or "/spaces/",
// or holds "spaces/~", but for the literals layoutLiteralExceptions lists. A
// comment may give an example path. Not seen: a path put together from
// parts that are no literal of this kind ("sp" + "aces"), nor a case
// variant ("SPACES/dev"), nor a second use of a listed literal's value in
// its file. Every .go file under go/ is read, whatever its build tags,
// the test helper packages (storagetest, wikitest) too.
func TestNoPathUnderSpacesIsALiteralOutsidePlace(t *testing.T) {
	fset := token.NewFileSet()
	var found []string
	seen := map[layoutLiteral]bool{}
	err := filepath.WalkDir(".", func(p string, d fs.DirEntry, err error) error {
		name := filepath.ToSlash(p)
		if err != nil || d.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") ||
			strings.HasPrefix(name, "internal/place/") || strings.HasPrefix(name, "internal/access/") {
			return err
		}
		f, err := parser.ParseFile(fset, p, nil, 0)
		if err != nil {
			return err
		}
		ast.Inspect(f, func(n ast.Node) bool {
			lit, ok := n.(*ast.BasicLit)
			if !ok || lit.Kind != token.STRING {
				return true
			}
			v, err := strconv.Unquote(lit.Value)
			if err != nil || !(v == "spaces" || strings.HasPrefix(v, "spaces/") || strings.HasPrefix(v, "/spaces/") || strings.Contains(v, "spaces/~")) {
				return true
			}
			if key := (layoutLiteral{name, v}); layoutLiteralExceptions[key] != "" {
				seen[key] = true
			} else {
				found = append(found, fset.Position(lit.Pos()).String()+" "+lit.Value)
			}
			return true
		})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(found)
	if len(found) > 0 {
		t.Errorf("a path under spaces/ is a string literal outside package place and package access:\n%s\n"+
			"Spell it with the wiki's layout (Store.Layout()): l.SpaceFolder(name), l.UserFolder(name), l.PrivateSpaceFolder(user, space), l.PrivateStoresFolder(user) or l.MainFolder(); "+
			"place.SpacesDir and place.UsersDir for today's folders by name; "+
			"or, where the literal is no path of the wiki's pages, list its file and value in layoutLiteralExceptions with why.", strings.Join(found, "\n"))
	}
	for key, why := range layoutLiteralExceptions {
		if !seen[key] {
			t.Errorf("layoutLiteralExceptions lists %q in %s (%s), which isn't there: remove the entry", key.value, key.file, why)
		}
	}
}

// indexLiteralExceptions: the literals naming the index page ("index", or
// a path ending in "/index") outside internal/place that may stay, keyed by
// their file, the func they are in ("" outside one; a method as
// Type.Method) and their value, each with why. The same literal in another
// func of a listed file, or another value, is no exception.
// (A struct tag `json:"index"` is no literal here.)
var indexLiteralExceptions = map[indexLiteral]string{
	{"internal/gitstore/history.go", "RepoStamp", "index"}:               ".git/index, git's own file",
	{"internal/reformat/state.go", "StateKept", "index"}:                 "the state folder .zone/index/ of the index files, which the format doesn't carry over (rebuilt): no page",
	{"formatswitch.go", "", "index"}:                                     "the state folder .zone/index/ of the index files, which the format's switch removes (rebuilt): no page",
	{"internal/search/semantic.go", "Search.SemanticFromEnv", "index"}:   "the state folder .zone/index/ of the index files, no page",
	{"internal/search/semantic.go", "Search.SemanticForTest", "index"}:   "the state folder .zone/index/ of the index files, no page",
	{"internal/search/searchindex.go", "Search.groupIndexDirs", "index"}: "the state folder .zone/index/ of the index files, no page",
	{"internal/search/searchindex.go", "Search.throughLink", "index"}:    "the state folder .zone/index/ of the index files, no page",
	{"internal/search/searchindex.go", "IndexCache.PlacePath", "index"}:  "the state folder .zone/index/ of the index files, no page",
	{"internal/search/searchindex.go", "IndexCache.sweep", "index"}:      "the state folder .zone/index/ of the index files, no page",
	{"internal/search/spacedrop.go", "Search.dropSpaceIndex", "index"}:   "the state folder .zone/index/ of the index files, no page",
	{"internal/search/spacedrop.go", "Search.dropSpaceVectors", "index"}: "the state folder .zone/index/ of the index files, no page",
	{"internal/tasks/spacedrop.go", "Tasks.DropArchiveDocs", "index"}:    "the state folder .zone/index/ of the task records, no page",
	{"internal/tasks/taskrecords.go", "Tasks.ArchiveDocsPath", "index"}:  "the state folder .zone/index/ of the task records, no page",
	{"internal/wiki/wikitest/wikitest.go", "CachePath", "index"}:         "the state folder .zone/index/ of the embeddings, no page",
	{"internal/mdimport/planner.go", "planner.plan", "/index"}:           mdimportIndex,
	{"internal/mdimport/planner.go", "planner.part", "index"}:            mdimportIndex,
	{"internal/mdimport/dokuwiki.go", "dokuwiki.readPage", "/index"}:     mdimportIndex,
	{"internal/mdimport/dokuwiki.go", "dokuwiki.wouldBe", "/index"}:      mdimportIndex,
}

// mdimportIndex: why package mdimport spells the index page itself.
const mdimportIndex = "the folder's index page, but package mdimport is a leaf that imports mdtext alone (layers_guard_test.go) " +
	"and doesn't reach package place, which guardlists_guard_test.go holds it out of heldFolders on: left for the piece that decides it"

// indexLiteral: a literal's file, relative to go/, the func it is in, and
// its value.
type indexLiteral struct{ file, fn, value string }

// indexLiteralFolders: the folders (each package's own, not its
// subfolders') whose literals the index guard doesn't read, each with why.
var indexLiteralFolders = map[string]string{
	"internal/place/":               "the package that names the index page",
	"internal/storage/storagetest/": "the contract tests' fixtures are file names in a store that names no place (index.md beside ../index), not the page",
}

// The name of a folder's index page is place.IndexPage, and a folder's
// index place.IndexOf(folder), never a literal "index" or one ending in
// "/index" in a non-test file outside the folders indexLiteralFolders
// lists, so that the name is said once. Like the test above: every .go
// file under go/ is read, and the literals indexLiteralExceptions lists
// pass. Not seen: a case variant, nor "index" put together from parts.
func TestNoIndexPageNameIsALiteralOutsidePlace(t *testing.T) {
	fset := token.NewFileSet()
	var found []string
	seen := map[indexLiteral]bool{}
	err := filepath.WalkDir(".", func(p string, d fs.DirEntry, err error) error {
		name := filepath.ToSlash(p)
		if err != nil || d.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") ||
			indexLiteralFolders[path.Dir(name)+"/"] != "" {
			return err
		}
		f, err := parser.ParseFile(fset, p, nil, 0)
		if err != nil {
			return err
		}
		for _, decl := range f.Decls {
			fn := ""
			if d, ok := decl.(*ast.FuncDecl); ok {
				fn = indexLiteralFunc(d)
			}
			ast.Inspect(decl, func(n ast.Node) bool {
				lit, ok := n.(*ast.BasicLit)
				if !ok || lit.Kind != token.STRING {
					return true
				}
				v, err := strconv.Unquote(lit.Value)
				if err != nil || v != "index" && !strings.HasSuffix(v, "/index") {
					return true
				}
				if key := (indexLiteral{name, fn, v}); indexLiteralExceptions[key] != "" {
					seen[key] = true
				} else {
					found = append(found, fset.Position(lit.Pos()).String()+" "+lit.Value)
				}
				return true
			})
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(found)
	if len(found) > 0 {
		t.Errorf("the index page's name is a literal outside package place:\n%s\nSpell it with place.IndexPage, a folder's index with place.IndexOf(folder); "+
			"or, where it is no page, list its file, func and value in indexLiteralExceptions with why.", strings.Join(found, "\n"))
	}
	for key, why := range indexLiteralExceptions {
		if !seen[key] {
			t.Errorf("indexLiteralExceptions lists %q in %s %s (%s), which isn't there: remove the entry", key.value, key.file, key.fn, why)
		}
	}
}

// indexLiteralFunc: d's name as indexLiteralExceptions keys it, Type.Method
// for a method.
func indexLiteralFunc(d *ast.FuncDecl) string {
	if d.Recv == nil || len(d.Recv.List) == 0 {
		return d.Name.Name
	}
	t := d.Recv.List[0].Type
	if s, ok := t.(*ast.StarExpr); ok {
		t = s.X
	}
	if id, ok := t.(*ast.Ident); ok {
		return id.Name + "." + d.Name.Name
	}
	return d.Name.Name
}
