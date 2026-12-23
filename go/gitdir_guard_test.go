package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// gitDirFolders: the packages that speak of git's own folder, .git, by
// name: the git store, which reads the history's stamp from it
// (gitstore/history.go), gitrepo, which runs git in it, history, git's
// formats, the storage interface's name rules and contract, which refuse
// it as a name (storage plan, DESIGN.md section 2: "the web's .git stats"),
// and adopt's checks, which read a repository Zonewiki didn't make by its
// files because no git may run on it (design-8 4.1): no store holds it.
var gitDirFolders = []string{"internal/gitstore/", "internal/gitrepo/", "internal/history/", "internal/storage/", "internal/adopt/"}

// gitDirToday: the other files that write the name .git in a string
// today, each with how many and why; the list only gets shorter, as each
// area moves into the store. A new one (the web's own stat of .git, say) is
// a read of git past the store: ask the store's History.
var gitDirToday = map[string]int{
	"transfer.go":                               3, // export and import: the archive is a repository by nature
	"format.go":                                 2, // the format: whether a stopped wiki has its history, and a merge or rebase under way in it, before it writes
	"formatswitch.go":                           2, // the format's switch: the old .git moved whole to the archive, and left out of the tree's renames
	"internal/pages/cuttemps.go":                1, // the start's sweep stops at a folder that is a person's repository (not a store's), and takes away the packs a stopped git left in each store's .git (cutPacks)
	"internal/mdimport/convert.go":              1, // an import leaves a repository's folder out
	"internal/wiki/imports.go":                  1, // an import leaves a repository's folder out
	"internal/store/clone.go":                   1, // a clone: the git folder upload-pack is named, checked to hold its own objects (step 9)
	"internal/store/config.go":                  1, // the start's kind: a folder with a history (until B6.8a, Upkeep)
	"internal/store/gitstore.go":                6, // one: the .git a start made and could not set up, taken away; git set up, the lock (until B6.8a, Upkeep), who owns it (OwnerError)
	"internal/store/initfolder.go":              7, // --init: a history at the top or at any depth of a folder is never moved into main/, nor main/'s taken on (P3 b)
	"internal/wikiarchive/wikiarchive.go":       2, // an export's layout: the repository in it
	"internal/branchlocktest/branchlocktest.go": 1, // the tests' lock of a branch's ref, so git refuses a commit (Zonewiki's git runs no hook)
}

// gitDirName: a string that names .git as a part of a path (not .github,
// .gitignore and their kin), in any case (a folder that ignores case, as
// macOS's and Windows' do, takes .GIT for .git).
var gitDirName = regexp.MustCompile(`(?i)(^|[^a-z0-9_-])\.git($|[^a-z0-9_-])`)

// TestOnlyTheStoreNamesGitsFolder: a string literal that names .git (a
// path to stat, a folder to skip, a message) stands only in gitDirFolders'
// packages, and elsewhere only as gitDirToday lists. Every file is read
// by syntax, whatever its build tags. Not seen: the name put together
// ("." + "git", bytes), or taken from a constant or variable of a listed
// file. Comments don't count; the tests don't either (they set
// repositories up).
func TestOnlyTheStoreNamesGitsFolder(t *testing.T) {
	found := map[string]int{}
	for _, dir := range goFolders(t) {
		names, _ := filepath.Glob(filepath.Join(dir, "*.go"))
		for _, p := range names {
			p = filepath.ToSlash(p)
			if strings.HasSuffix(p, "_test.go") || gitDirFree(p) {
				continue
			}
			f, err := parser.ParseFile(token.NewFileSet(), p, nil, parser.SkipObjectResolution)
			if err != nil {
				t.Fatal(err)
			}
			ast.Inspect(f, func(n ast.Node) bool {
				if lit, ok := n.(*ast.BasicLit); ok && lit.Kind == token.STRING {
					if v, err := strconv.Unquote(lit.Value); err == nil && gitDirName.MatchString(v) {
						found[p]++
					}
				}
				return true
			})
		}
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

// gitDirFree: whether the file at p (from go/) is in one of gitDirFolders.
func gitDirFree(p string) bool {
	for _, folder := range gitDirFolders {
		if strings.HasPrefix(filepath.ToSlash(p), folder) {
			return true
		}
	}
	return false
}
