package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// gitDirFolders: the packages that speak of git's own folder, .git, by
// name: the git store, which reads the history's stamp from it
// (gitstore/history.go), gitrepo, which runs git in it, history, git's
// formats, and the storage interface's name rules and contract, which refuse
// it as a name (storage plan, DESIGN.md section 2: "the web's .git stats").
var gitDirFolders = []string{"internal/gitstore/", "internal/gitrepo/", "internal/history/", "internal/storage/"}

// gitDirToday: the other files that write the name .git in a string
// today, each with how many and why; the list only gets shorter, as each
// area moves into the store. A new one (the web's own stat of .git, say) is
// a read of git past the store: ask the store's History.
var gitDirToday = map[string]int{
	"transfer.go":                         5, // export and import: the archive is a repository by nature
	"internal/content/cuttemps.go":        1, // the start's sweep stops at a folder that is a repository of its own
	"internal/content/tasksetup.go":       1, // whether the wiki has a history yet (until B6.3)
	"internal/mdimport/convert.go":        1, // an import leaves a repository's folder out
	"internal/wiki/imports.go":            1, // an import leaves a repository's folder out
	"internal/store/config.go":            2, // the start's kind: a folder with a history (until B6.8a, Upkeep)
	"internal/store/gitstore.go":          6, // git set up, the untracking index, the lock (until B6.8a, Upkeep)
	"internal/store/startkind.go":         2, // the start's messages, which name the folder
	"internal/store/storage.go":           1, // the usage count leaves git's folder out
	"internal/wikiarchive/wikiarchive.go": 4, // an export's layout: the repository in it
}

// gitDirName: a string that names .git as a part of a path (not .github,
// .gitignore and their kin).
var gitDirName = regexp.MustCompile(`(^|[^A-Za-z0-9_-])\.git($|[^A-Za-z0-9_-])`)

// TestOnlyTheStoreNamesGitsFolder: the name .git is written in a string
// (a path to stat, a folder to skip, a message) only in gitDirFolders'
// packages, and elsewhere only as gitDirToday lists. Comments don't count;
// the tests don't either (they set repositories up).
func TestOnlyTheStoreNamesGitsFolder(t *testing.T) {
	found := map[string]int{}
	fset := token.NewFileSet()
	err := filepath.WalkDir(".", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && (p == "testdata" || strings.HasSuffix(p, "/testdata") || p == "vendor") {
			return filepath.SkipDir
		}
		if d.IsDir() || !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") {
			return nil
		}
		for _, folder := range gitDirFolders {
			if strings.HasPrefix(p, folder) {
				return nil
			}
		}
		f, err := parser.ParseFile(fset, p, nil, parser.SkipObjectResolution)
		if err != nil {
			return err
		}
		ast.Inspect(f, func(n ast.Node) bool {
			if lit, ok := n.(*ast.BasicLit); ok && lit.Kind == token.STRING {
				if v, err := strconv.Unquote(lit.Value); err == nil && gitDirName.MatchString(v) {
					found[filepath.ToSlash(p)]++
				}
			}
			return true
		})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(found) == 0 {
		t.Fatal("no .git found anywhere: the guard would pass anything")
	}
	for file, n := range found {
		if n > gitDirToday[file] {
			t.Errorf("%s writes .git %d times, and gitDirToday allows %d: git's folder is the store's (internal/gitstore): ask its History "+
				"(History.Stamp) or another operation of the store rather than its files", file, n, gitDirToday[file])
		}
	}
	for file, n := range gitDirToday {
		if found[file] < n {
			t.Errorf("%s: gitDirToday lists %d, and the source has %d: lower it, or take the entry out (the list only gets shorter)", file, n, found[file])
		}
	}
}
