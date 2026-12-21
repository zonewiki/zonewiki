package main

import (
	"go/ast"
	"go/constant"
	"go/parser"
	"go/token"
	"go/types"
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
	"internal/store/gitstore.go":                7, // git set up, the untracking index, the lock (until B6.8a, Upkeep), who owns it (OwnerError)
	"internal/store/startkind.go":               1, // the start's message, which names the folder
	"internal/store/initfolder.go":              6, // --init: a history at the top or at any depth of a folder is never moved into main/, nor main/'s taken on (P3 b)
	"internal/wikiarchive/wikiarchive.go":       2, // an export's layout: the repository in it
	"internal/branchlocktest/branchlocktest.go": 1, // the tests' lock of a branch's ref, so git refuses a commit (Zonewiki's git runs no hook)
}

// gitDirName: a string that names .git as a part of a path (not .github,
// .gitignore and their kin), in any case (a folder that ignores case, as
// macOS's and Windows' do, takes .GIT for .git).
var gitDirName = regexp.MustCompile(`(?i)(^|[^a-z0-9_-])\.git($|[^a-z0-9_-])`)

// TestOnlyTheStoreNamesGitsFolder: the name .git is written (a path to
// stat, a folder to skip, a message) only in gitDirFolders' packages, and
// elsewhere only as gitDirToday lists. What counts is the value of a
// constant expression, as go/types folds it (readTypedSource): a literal,
// a concatenation ("." + "git"), a slice or array of bytes or runes
// written out ([]byte{46, 103, 105, 116}), and a name of a constant or of
// a variable declared with such a value (gitDirVars) used in another file
// than its declaration's, of any package (history.GitFolder, a listed
// file's constant used in the web): a name used in its own file counts
// once, at its declaration. Not seen: a string built at run time
// (fmt.Sprintf, strings.Join, a variable + "git", a list built in init)
// or a function that answers the name. A file go build
// doesn't take here (another system's, a tag's) is read without types: its
// string literals only. Comments don't count; the tests don't either (they
// set repositories up).
func TestOnlyTheStoreNamesGitsFolder(t *testing.T) {
	s := readTypedSource(t)
	vars := gitDirVars(s)
	found := map[string]int{}
	err := filepath.WalkDir(".", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && (p == "testdata" || strings.HasSuffix(p, "/testdata") || p == "vendor") {
			return filepath.SkipDir
		}
		if d.IsDir() || !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") || gitDirFree(p) {
			return nil
		}
		p = filepath.ToSlash(p)
		if f := s.files[p]; f != nil {
			found[p] += gitDirTyped(s, f, vars)
			return nil
		}
		f, err := parser.ParseFile(token.NewFileSet(), p, nil, parser.SkipObjectResolution)
		if err != nil {
			return err
		}
		ast.Inspect(f, func(n ast.Node) bool {
			if lit, ok := n.(*ast.BasicLit); ok && lit.Kind == token.STRING {
				if v, err := strconv.Unquote(lit.Value); err == nil && gitDirName.MatchString(v) {
					found[p]++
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

// gitDirFree: whether the file at p (from go/) is in one of gitDirFolders.
func gitDirFree(p string) bool {
	for _, folder := range gitDirFolders {
		if strings.HasPrefix(filepath.ToSlash(p), folder) {
			return true
		}
	}
	return false
}

// gitDirTyped: how many times the type-checked file f names .git, by the
// values of its outermost constant expressions, written-out byte and rune
// lists, and names of gitDirVars used here though declared in another file
// (TestOnlyTheStoreNamesGitsFolder).
func gitDirTyped(s *source, f *ast.File, vars map[types.Object]bool) int {
	n := 0
	ast.Inspect(f, func(node ast.Node) bool {
		e, ok := node.(ast.Expr)
		if !ok {
			return true
		}
		if tv, ok := s.info.Types[e]; ok && tv.Value != nil {
			if tv.Value.Kind() == constant.String && gitDirCounts(s, f, e) && gitDirName.MatchString(constant.StringVal(tv.Value)) {
				n++
			}
			return false
		}
		if id, ok := e.(*ast.Ident); ok && vars[s.info.Uses[id]] && !gitDirSameFile(s, f, s.info.Uses[id]) {
			n++
			return false
		}
		if v, ok := gitDirChars(s, e); ok && gitDirName.MatchString(v) {
			n++
			return false
		}
		return true
	})
	return n
}

// gitDirCounts: whether a constant expression counts in the file f: all do
// but a name of a constant declared in f, counted once, at its declaration.
// One declared in another file counts at each use, whatever its package:
// a file's allowance, or a free package's constant, isn't handed on.
func gitDirCounts(s *source, f *ast.File, e ast.Expr) bool {
	id, ok := ast.Unparen(e).(*ast.Ident)
	if sel, isSel := ast.Unparen(e).(*ast.SelectorExpr); isSel {
		id, ok = sel.Sel, true
	}
	if !ok {
		return true
	}
	c, ok := s.info.Uses[id].(*types.Const)
	return !ok || !gitDirSameFile(s, f, c)
}

// gitDirSameFile: whether obj is declared in the file f.
func gitDirSameFile(s *source, f *ast.File, obj types.Object) bool {
	return obj.Pos().IsValid() && s.fset.File(obj.Pos()) == s.fset.File(f.Pos())
}

// gitDirVars: the variables at the top of a file of the source, free
// packages' too, whose value as declared names .git (var GitFolder =
// ".git"): each use in another file counts, as a constant's does. One set
// later, or holding the name inside a list, isn't seen.
func gitDirVars(s *source) map[types.Object]bool {
	vars := map[types.Object]bool{}
	for _, f := range s.files {
		for _, d := range f.Decls {
			gd, ok := d.(*ast.GenDecl)
			if !ok || gd.Tok != token.VAR {
				continue
			}
			for _, spec := range gd.Specs {
				vs := spec.(*ast.ValueSpec)
				if len(vs.Values) != len(vs.Names) {
					continue
				}
				for i, v := range vs.Values {
					text, ok := "", false
					if tv := s.info.Types[v]; tv.Value != nil && tv.Value.Kind() == constant.String {
						text, ok = constant.StringVal(tv.Value), true
					} else {
						text, ok = gitDirChars(s, v)
					}
					if ok && gitDirName.MatchString(text) {
						vars[s.info.Defs[vs.Names[i]]] = true
					}
				}
			}
		}
	}
	return vars
}

// gitDirChars: the text of a slice or array of bytes or runes written out
// with constant elements ([]byte{'.', 'g', 'i', 't'}).
func gitDirChars(s *source, e ast.Expr) (string, bool) {
	lit, ok := e.(*ast.CompositeLit)
	if !ok {
		return "", false
	}
	var elem types.Type
	switch u := s.info.TypeOf(lit).Underlying().(type) {
	case *types.Slice:
		elem = u.Elem()
	case *types.Array:
		elem = u.Elem()
	default:
		return "", false
	}
	if b, ok := elem.Underlying().(*types.Basic); !ok || b.Info()&types.IsInteger == 0 {
		return "", false
	}
	var out []rune
	for _, el := range lit.Elts {
		if kv, ok := el.(*ast.KeyValueExpr); ok {
			el = kv.Value // keyed: the order written, enough for a name spelled out
		}
		tv := s.info.Types[el]
		if tv.Value == nil {
			return "", false
		}
		r, ok := constant.Int64Val(constant.ToInt(tv.Value))
		if !ok {
			return "", false
		}
		out = append(out, rune(r))
	}
	return string(out), true
}
