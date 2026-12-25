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

// layoutLiteralExceptions: the string literals outside internal/place that the guard reads as a path under spaces/, keyed by
// their file and their value, each with why it is no such path or can't be
// spelled with place's names. A literal of another value in a listed file
// is no exception.
var layoutLiteralExceptions = map[layoutLiteral]string{
	{"internal/access/grants.go", "spaces"}:           "the plural word \"spaces\" in a message, no path",
	{"internal/mdtext/mdtext.go", "spaces"}:           "package place imports mdtext, so it can't import place: ToSlug reads the folder names spaces and ~ by themselves",
	{"internal/people/spacefile.go", "spaces"}:        "SpaceFilesDir is the folder .zone/spaces/ of the state, not a folder of the wiki's pages",
	{"internal/search/searchindex.go", "spaces"}:      "groupIndexes is the folder .zone/index/spaces/ of the index files, not a folder of the wiki's pages",
	{"internal/wikiarchive/wikiarchive.go", "spaces"}: "SpacesFolder is the folder .zone/spaces/ of the state in an archive, not a folder of the wiki's pages",
	{"internal/web/sidebar.go", "spaces"}:             "the module and the settings' tab named spaces, no path",
	{"internal/web/views.go", "spaces"}:               "the settings' tab named spaces, no path",
	{"internal/web/spacesweb.go", "spaces"}:           "the Spaces page's template shell setting, no path",
	{"internal/web/spacesweb.go", "/spaces/"}:         "a URL route of the Spaces page's actions, no wiki path",
	{"transfer.go", "spaces"}:                         "the plural word \"spaces\" in a message, no path",
}

// layoutLiteral: a string literal's file, relative to go/, and its value.
type layoutLiteral struct{ file, value string }

// A path under spaces/ is spelled with place's names (SpacesDir,
// SpaceFolder, UserFolder, PrivateSpaceFolder), never as a string literal
// in the code outside package place, package access's too, so that a change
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
		t.Errorf("a path under spaces/ is a string literal outside package place:\n%s\n"+
			"Spell it with package place: place.SpaceFolder(name), place.UserFolder(name), place.PrivateSpaceFolder(user, space), place.PrivateStoresFolder(user) or place.MainFolder(); "+
			"place.SpacesDir for the first name of an upload's older address; "+
			"or, where the literal is no path of the wiki's pages, list its file and value in layoutLiteralExceptions with why.", strings.Join(found, "\n"))
	}
	for key, why := range layoutLiteralExceptions {
		if !seen[key] {
			t.Errorf("layoutLiteralExceptions lists %q in %s (%s), which isn't there: remove the entry", key.value, key.file, why)
		}
	}
}
