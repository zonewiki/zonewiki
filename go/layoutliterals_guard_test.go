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

// layoutLiteralExceptions: the files outside internal/place and
// internal/access that still hold a string literal the guard reads as a
// path under spaces/, each with why it is no such path or can't be spelled
// with place's names.
var layoutLiteralExceptions = map[string]string{
	"internal/mdtext/mdtext.go":           "package place imports mdtext, so it can't import place: ToSlug reads the folder names spaces and ~ by themselves",
	"internal/people/spacefile.go":        "SpaceFilesDir is the folder .zone/spaces/ of the state, not a folder of the wiki's pages",
	"internal/search/searchindex.go":      "groupIndexes is the folder .zone/index/spaces/ of the index files, not a folder of the wiki's pages",
	"internal/wikiarchive/wikiarchive.go": "SpacesFolder is the folder .zone/spaces/ of the state in an archive, not a folder of the wiki's pages",
	"internal/wiki/wikitest/setuprace.go": "the folder .zone/spaces/ of the state, not a folder of the wiki's pages",
	"internal/web/views.go":               "the settings' module and tab named spaces, no path",
	"internal/web/spacesweb.go":           "the Spaces page's name as a template shell setting and a throttle key, no path",
	"transfer.go":                         "the plural word \"spaces\" in a message, no path",
}

// A path under spaces/ is spelled with place's names (SpacesDir, UsersDir,
// SpaceFolder, UserFolder, PrivateSpaceFolder), never as a string literal
// in the code outside package place and package access, so that a change
// of the layout is made there alone. The test fails for a string literal
// of a non-test file that is "spaces", starts with "spaces/" or "/spaces/",
// or holds "spaces/~", but for the files layoutLiteralExceptions lists. A
// comment may give an example path. Not seen: a path put together from
// parts that are no literal of this kind ("sp" + "aces"). Every .go file
// under go/ is read, whatever its build tags, the test helper packages
// (storagetest, wikitest) too.
func TestNoPathUnderSpacesIsALiteralOutsidePlace(t *testing.T) {
	fset := token.NewFileSet()
	var found []string
	seen := map[string]bool{}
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
			if _, ok := layoutLiteralExceptions[name]; ok {
				seen[name] = true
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
			"or, where the literal is no path of the wiki's pages, list its file in layoutLiteralExceptions with why.", strings.Join(found, "\n"))
	}
	for name, why := range layoutLiteralExceptions {
		if !seen[name] {
			t.Errorf("layoutLiteralExceptions lists %s (%s), which holds no such literal (or isn't there): remove the entry", name, why)
		}
	}
}
