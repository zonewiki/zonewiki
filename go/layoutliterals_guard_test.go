package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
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
	{"internal/web/spacesweb.go", "/spaces/private/"}: "a URL route of the Spaces page's actions, no wiki path",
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
			"Spell it with place.SpacesDir, place.UsersDir, place.SpaceFolder(name), place.UserFolder(name) or place.PrivateSpaceFolder(user, space); "+
			"or, where the literal is no path of the wiki's pages, list its file and value in layoutLiteralExceptions with why.", strings.Join(found, "\n"))
	}
	for key, why := range layoutLiteralExceptions {
		if !seen[key] {
			t.Errorf("layoutLiteralExceptions lists %q in %s (%s), which isn't there: remove the entry", key.value, key.file, why)
		}
	}
}

// indexLiteralExceptions: the literals "index" outside internal/place that
// are not the name of a folder's index page, keyed by file and value, each
// with why. A second "index" in a listed file is no exception.
// (A struct tag `json:"index"` is no literal here.)
var indexLiteralExceptions = map[layoutLiteral]string{
	{"internal/gitstore/history.go", "index"}:       ".git/index, git's own file",
	{"internal/mdimport/planner.go", "index"}:       "the folder's index page, but package mdimport doesn't reach package place, and guardlists_guard_test.go holds it out of heldFolders on that: left for the piece that decides it",
	{"internal/search/semantic.go", "index"}:        "the state folder .zone/index/ of the index files, no page",
	{"internal/search/searchindex.go", "index"}:     "the state folder .zone/index/ of the index files, no page",
	{"internal/tasks/taskrecords.go", "index"}:      "the state folder .zone/index/ of the task records, no page",
	{"internal/wiki/wikitest/wikitest.go", "index"}: "the state folder .zone/index/ of the embeddings, no page",
}

// The name of a folder's index page is place.IndexPage, never the literal
// "index" in a non-test file outside package place, so that the name is
// said once. Like the test above: every .go file under go/ is read, the
// literals indexLiteralExceptions lists pass, and only the exact value
// "index" is seen (not "/index" put on a folder, nor a case variant).
func TestNoIndexPageNameIsALiteralOutsidePlace(t *testing.T) {
	fset := token.NewFileSet()
	var found []string
	seen := map[layoutLiteral]bool{}
	err := filepath.WalkDir(".", func(p string, d fs.DirEntry, err error) error {
		name := filepath.ToSlash(p)
		if err != nil || d.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") ||
			strings.HasPrefix(name, "internal/place/") {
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
			if v, err := strconv.Unquote(lit.Value); err != nil || v != "index" {
				return true
			}
			if key := (layoutLiteral{name, "index"}); indexLiteralExceptions[key] != "" {
				seen[key] = true
			} else {
				found = append(found, fset.Position(lit.Pos()).String())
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
		t.Errorf("the literal \"index\" is outside package place:\n%s\nSpell a page's name with place.IndexPage; "+
			"or, where it is no page, list its file in indexLiteralExceptions with why.", strings.Join(found, "\n"))
	}
	for key, why := range indexLiteralExceptions {
		if !seen[key] {
			t.Errorf("indexLiteralExceptions lists %s (%s), which isn't there: remove the entry", key.file, why)
		}
	}
}
