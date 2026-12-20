package main

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// versionFormGitOnly: the files that may still ask history.ShaRE, each
// with why: what only the git store reads (its own history below the
// store, an imported repository's state).
var versionFormGitOnly = map[string]string{
	"transferstate.go": "an imported git repository's watch marks: the transfer commands are git's alone (Caps.Transfer)",
}

// A version a person or an assistant hands in (a URL's, a tool's
// argument, a mark's) is asked of the wiki's store's form
// (storage.VersionForm, Shared.Version, Shared.PageVersion) before it reaches the
// history, never of git's alone (history.ShaRE): a store that names its
// versions otherwise (the SQLite store's decimal ids) would have every
// revision, diff and restore refused. Only the history package itself,
// the store's git side (internal/store) and versionFormGitOnly may.
func TestVersionsHandedInAreAskedOfTheStore(t *testing.T) {
	fset := token.NewFileSet()
	err := filepath.WalkDir(".", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && path != "." && (strings.HasPrefix(d.Name(), ".") || path == filepath.Join("internal", "history") || path == filepath.Join("internal", "store")) {
			return fs.SkipDir
		}
		if d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") || versionFormGitOnly[path] != "" {
			return nil
		}
		f, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			return err
		}
		name := ""
		for _, imp := range f.Imports {
			if p, _ := strconv.Unquote(imp.Path.Value); p == "zonewiki/internal/history" {
				name = "history"
				if imp.Name != nil {
					name = imp.Name.Name
				}
			}
		}
		if name == "" {
			return nil
		}
		ast.Inspect(f, func(n ast.Node) bool {
			if sel, ok := n.(*ast.SelectorExpr); ok && sel.Sel.Name == "ShaRE" {
				if pkg, ok := sel.X.(*ast.Ident); ok && pkg.Name == name {
					t.Errorf("%s: a version handed in is asked of the store's form (storage.VersionForm, Shared.Version, Shared.PageVersion), not of git's (history.ShaRE)", fset.Position(sel.Pos()))
				}
			}
			return true
		})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// versionsMadeToday: today's conversions of a string to a store's version
// (storage.Version(text)) outside the store's own packages, by function,
// with how many; ZONE_GUARD_LIST=1 go test -run
// TestVersionsAreMadeByTheStore -v prints what the source has. Each is an
// id the history handed out and a layer kept as a string a while (a log's
// head, a mark, an entry's id), handed back to the same store; none is a
// request's text, which comes in through Shared.Version or
// Shared.PageVersion. The list only gets shorter, as the carriers become
// storage.Version or storage.VersionAt (R5 and later).
var versionsMadeToday = map[string]int{
	"internal/content/undo.go ApplyUndo":              1, // the undo's own commit, read back in the plan's store (plan.Store beside it)
	"internal/history/versions.go ShortID":            1, // printing alone: a page door's id or a last commit's, as a person is shown it
	"internal/pages/deletedpages.go DeletedTitle":     1, // a deleted page's parent, from the store's own removal, carried by the deleted page's view
	"internal/pages/deletedpages.go deletedRemovals":  1, // the deletion scan's last head (a mark kept as text)
	"internal/pages/deletedpages.go deletedTexts":     1, // as deletedRemovals
	"internal/pages/lastchange.go lastCommitsSince":   2, // the last-change scan's heads (marks kept as text)
	"internal/pages/lastchange.go scanLastCommits":    1, // as lastCommitsSince
	"internal/pages/pagelog.go pageVersions":          1, // the page log's cursor, an entry's id
	"internal/pages/pagelog.go relLines":              1, // an entry of the page's log
	"internal/pages/pageopsundo.go UndoPlan.parentOf": 1, // an undo plan's change, the store's own id (the plan names its store)
	"internal/pages/pageopsundo.go undoFilesOf":       1, // as parentOf, with its store's key beside it
	"internal/pages/versions.go DiffRange":            2, // two entries of the page's log
	"internal/pages/versions.go TextBefore":           1, // an entry of the page's log
}

// Outside the store's own packages (storage, router, store, gitstore,
// sqlitestore) nothing makes a store's version out of a string: an id
// comes from the store as a storage.Version, or from a request through
// the one parse (Shared.Version, Shared.PageVersion), which knows which
// store it names. A conversion elsewhere is a version whose store was
// dropped on the way: on two roots it reaches the wrong store. Today's
// are versionsMadeToday's, each with why.
func TestVersionsAreMadeByTheStore(t *testing.T) {
	s := readTypedSource(t)
	found := s.outside(nil, func(n ast.Node) bool { return versionsMadeOfText(s, n) })
	for where := range found {
		for _, inside := range versionsMadeInside {
			if strings.HasPrefix(where, inside+"/") {
				delete(found, where)
			}
		}
	}
	if os.Getenv("ZONE_GUARD_LIST") != "" {
		t.Log("\n" + listed(found, func(where string) string { return fmt.Sprintf("%q: %d,", where, len(found[where])) }))
	}
	holdTo(t, versionsMadeInside, found, versionsMadeToday, "a string made a store's version (storage.Version(text))",
		"Carry the version as the store gave it (storage.Version, storage.VersionAt), or take a request's through Shared.Version or Shared.PageVersion.")
}

// versionsMadeInside: the store's own packages, which make its versions.
var versionsMadeInside = []string{"internal/storage", "internal/router", "internal/store", "internal/gitstore", "internal/sqlitestore"}

// versionsMadeOfText: n converts a value that isn't a constant to
// storage.Version.
func versionsMadeOfText(s *source, n ast.Node) bool {
	call, ok := n.(*ast.CallExpr)
	if !ok || len(call.Args) != 1 || !versionsType(s, call.Fun, "Version") {
		return false
	}
	return s.info.Types[call.Args[0]].Value == nil
}

// versionsType: e names the type storage.<name>.
func versionsType(s *source, e ast.Expr, name string) bool {
	var id *ast.Ident
	switch x := ast.Unparen(e).(type) {
	case *ast.Ident:
		id = x
	case *ast.SelectorExpr:
		id = x.Sel
	default:
		return false
	}
	tn, ok := s.info.Uses[id].(*types.TypeName)
	return ok && tn.Name() == name && tn.Pkg() != nil && tn.Pkg().Path() == "zonewiki/internal/storage"
}

// A version is never cut by a prefix (mdtext.RunePrefix, which a template
// called runePrefix): a git id is cut to 7 by storage.ShortVersion (and
// VersionAt.Short, history.ShortID), a SQLite id is never cut, and a
// version's outward form (<hash>@<space>) cut by a prefix loses its
// space. Nor is it sliced (string(v)[:7], sha[:12]): the cutters slice
// their own copy (storage.ShortVersion, VersionAt.Abbrev). Seen by type (a text that holds a
// storage.Version or VersionAt) and, while some are still strings, by
// name (sha, version, head, base, parent, oldest). Not seen: a version
// in a variable named otherwise (id, v, text), cut by fmt's precision
// (%.7s), or by a template's slice; a slice by a name only where it says
// a sha or a version (versionsSliceNamed).
func TestVersionsAreNotCutByAPrefix(t *testing.T) {
	s := readTypedSource(t)
	for where, at := range s.outside(nil, func(n ast.Node) bool { return versionsCutByPrefix(s, n) }) {
		t.Errorf("%s: a version cut by mdtext.RunePrefix (%s): print it with storage.ShortVersion, VersionAt.Short or history.ShortID", where, strings.Join(at, ", "))
	}
	for where, at := range s.outside(nil, func(n ast.Node) bool { return versionsSliced(s, n) }) {
		t.Errorf("%s: a version sliced (%s): print it with storage.ShortVersion, VersionAt.Short or history.ShortID", where, strings.Join(at, ", "))
	}
	err := filepath.WalkDir(filepath.Join("internal", "web", "templates"), func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := os.ReadFile(path)
		if err == nil && strings.Contains(string(b), "runePrefix") {
			t.Errorf("%s: a template cuts a text by runePrefix: a version is printed by .Short (or the view's own short field), and the function is gone", path)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}

// versionsCutByPrefix: n is a call of mdtext.RunePrefix whose text holds
// a version, by type or by name.
func versionsCutByPrefix(s *source, n ast.Node) bool {
	call, ok := n.(*ast.CallExpr)
	if !ok || len(call.Args) != 2 {
		return false
	}
	sel, ok := ast.Unparen(call.Fun).(*ast.SelectorExpr)
	if !ok {
		return false
	}
	fn, ok := s.info.Uses[sel.Sel].(*types.Func)
	if !ok || fn.Name() != "RunePrefix" || fn.Pkg() == nil || fn.Pkg().Path() != "zonewiki/internal/mdtext" {
		return false
	}
	return versionsHeld(s, call.Args[0], versionsNamed)
}

// versionsSliced: n slices a text that holds a version from its start
// (x[:n], x[0:n]).
func versionsSliced(s *source, n ast.Node) bool {
	sl, ok := n.(*ast.SliceExpr)
	if !ok || sl.High == nil || sl.Slice3 {
		return false
	}
	if lit, ok := sl.Low.(*ast.BasicLit); sl.Low != nil && (!ok || lit.Value != "0") {
		return false
	}
	return versionsHeld(s, sl.X, versionsSliceNamed)
}

// versionsSliceNamed: a name that says a version where a text is sliced:
// a sha (not a sha1 or sha256 hash's) or a version; head and base are
// as often a text's own parts there.
func versionsSliceNamed(name string) bool {
	l := strings.ToLower(name)
	return strings.Contains(l, "version") || strings.Contains(l, "sha") && !strings.Contains(l, "sha1") && !strings.Contains(l, "sha2")
}

// versionsHeld: e holds a version, by type or by a name named says one.
func versionsHeld(s *source, e ast.Expr, named func(string) bool) bool {
	version := false
	ast.Inspect(e, func(n ast.Node) bool {
		e, ok := n.(ast.Expr)
		if !ok {
			return true
		}
		if t := s.info.TypeOf(e); t != nil && (versionsTypeIs(t, "Version") || versionsTypeIs(t, "VersionAt")) {
			version = true
		}
		if id, ok := e.(*ast.Ident); ok && named(id.Name) {
			version = true
		}
		return !version
	})
	return version
}

// versionsTypeIs: t is storage.<name>.
func versionsTypeIs(t types.Type, name string) bool {
	nt, ok := t.(*types.Named)
	return ok && nt.Obj().Name() == name && nt.Obj().Pkg() != nil && nt.Obj().Pkg().Path() == "zonewiki/internal/storage"
}

// versionsNamed: a name that says a version.
func versionsNamed(name string) bool {
	l := strings.ToLower(name)
	switch l {
	case "head", "base", "parent", "oldest":
		return true
	}
	return strings.Contains(l, "sha") || strings.Contains(l, "version")
}
