package commitwords

import (
	"go/ast"
	"go/parser"
	"go/token"
	"strconv"
	"strings"
	"testing"
)

// TestCommitsAreReadOnlyThroughTheTable: the readers of commit subjects
// (a page's history, Changes, what a reader is told of a list) have no
// pattern of their own: no regular expression, and no text that begins as
// an entry's words do.
func TestCommitsAreReadOnlyThroughTheTable(t *testing.T) {
	for _, file := range []string{"../history/versions.go", "../content/changes.go", "../pages/pagelog.go", "../access/access.go",
		"../access/guidepages.go", "../access/seenpages.go", "../access/seenpaths.go", "../access/taskaccess.go", "../access/hidenames.go"} {
		f, err := parser.ParseFile(token.NewFileSet(), file, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, imp := range f.Imports {
			if imp.Path.Value == `"regexp"` {
				t.Errorf("%s reads with regexp: a commit wording goes in commitwords.go", file)
			}
		}
		ast.Inspect(f, func(n ast.Node) bool {
			lit, ok := n.(*ast.BasicLit)
			if !ok || lit.Kind != token.STRING {
				return true
			}
			s, _ := strconv.Unquote(lit.Value)
			for _, w := range allWordings {
				if start := strings.Split(w.words, "%s")[0]; len(start) > 4 && strings.HasPrefix(s, start) {
					t.Errorf("%s spells %q, the words of the entry %q: Say or read it", file, s, w.words)
				}
			}
			return true
		})
	}
}
