package main

import (
	"go/ast"
	"go/constant"
	"go/parser"
	"go/token"
	"io/fs"
	pathpkg "path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// faultPointsFile: the one file that reads ZONE_FAULT and sets the fault
// point (faultAt), built only with the tag faultpoints, for the fault matrix.
const faultPointsFile = "internal/atomicfile/faultpoints.go"

// TestOnlyTheMatrixBuildHasAFaultPoint: the string ZONE_FAULT and the name
// faultAt are written in faultPointsFile only, which go build takes only
// with the tag faultpoints, so that Zonewiki's own build reads no such
// variable and has no fault point to set. Every Go file of go/ but the
// tests is parsed here as it is (go/parser), whatever its build tags: the
// typed guards read only what go build takes, so they never see the file.
// The string is seen written whole, and built by + of parts the compiler
// folds (faultFolder): "ZONE_"+"FAULT", a constant of the package (a
// dot-imported one too) or of another of go/, a conversion, a slice of a
// literal. A fold too deep to follow fails rather than pass. Out of
// reach: a variable holding a part, and a string built at run time
// (strings.Join, fmt.Sprintf, a []byte).
func TestOnlyTheMatrixBuildHasAFaultPoint(t *testing.T) {
	fset, paths, files := faultReadFiles(t)
	ff := newFaultFolder(files)
	seen := map[string]bool{}
	for _, path := range paths {
		ast.Inspect(files[path], func(n ast.Node) bool {
			what := ff.what(path, n)
			if what == "" {
				return true
			}
			if path == faultPointsFile {
				seen[what] = true
			} else {
				t.Errorf("%s: %s, outside %s: only the matrix's build reads the variable and sets the fault point.", fset.Position(n.Pos()), what, faultPointsFile)
			}
			return !strings.HasSuffix(what, "of parts") // the parts aren't said again
		})
	}
	if !faultPointsTagged(files[faultPointsFile]) {
		t.Errorf("%s has no //go:build faultpoints line: Zonewiki's own build would read ZONE_FAULT.", faultPointsFile)
	}
	for _, at := range ff.tooDeep {
		t.Errorf("%s: a string of too many constants or parts to fold: the guard can't tell it isn't ZONE_FAULT. Write it in fewer.", fset.Position(at))
	}
	if !seen["the string ZONE_FAULT"] || !seen["the name faultAt"] {
		t.Fatalf("%s doesn't read ZONE_FAULT and set faultAt (%v): the guard would pass whatever the source says. Name the file that does.", faultPointsFile, seen)
	}
}

// faultReadFiles: every Go file of go/ but the tests, whatever its build
// tags, by its path from go/ (paths in the walk's order); fails when
// faultPointsFile or the rest of go/ isn't read.
func faultReadFiles(t *testing.T) (*token.FileSet, []string, map[string]*ast.File) {
	t.Helper()
	fset, files := token.NewFileSet(), map[string]*ast.File{}
	var paths []string
	err := filepath.WalkDir(".", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && path != "." && (strings.HasPrefix(d.Name(), ".") || d.Name() == "testdata") {
			return filepath.SkipDir
		}
		if d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		f, err := parser.ParseFile(fset, path, nil, parser.ParseComments)
		path = filepath.ToSlash(path)
		paths, files[path] = append(paths, path), f
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if files[faultPointsFile] == nil || len(files) < 10 {
		t.Fatalf("%s or the rest of go/ wasn't read (%d files): the guard would pass whatever the source says. Name the file that reads ZONE_FAULT.", faultPointsFile, len(files))
	}
	return fset, paths, files
}

// faultFolder: the strings an expression of go/ may be, folded as the
// compiler would: a string literal, a + of parts (a chain of any length,
// flat), a conversion (any call of one argument), a slice of a string with
// literal bounds, and a constant's name, of the file's package or a
// dot-imported one or (pkg.Name) another package of go/, whatever its
// build tags or scope. A name declared as a constant more than once in a
// package (in files of other tags, or in two functions) may be each of
// them; faultPointsFile's constants are left out, so that its own don't
// count against the files beside it. Anything else is no string (none).
// A fold past faultFoldLimit (constants looked up one through another, or
// strings it may be) is noted in tooDeep, for the guard to fail on.
type faultFolder struct {
	files   map[string]*ast.File
	consts  map[string]map[string][]faultConst // folder -> name -> values
	tooDeep []token.Pos
}

// faultConst: a constant's value and the file it is in.
type faultConst struct {
	path  string
	value ast.Expr
}

// faultFoldLimit: how many constants a fold looks up one through another,
// and how many strings one may be, before it gives up (tooDeep).
const faultFoldLimit = 32

// newFaultFolder: a faultFolder of files, its constants collected.
func newFaultFolder(files map[string]*ast.File) *faultFolder {
	ff := &faultFolder{files: files, consts: map[string]map[string][]faultConst{}}
	for path, f := range files {
		if path == faultPointsFile {
			continue
		}
		ast.Inspect(f, func(n ast.Node) bool {
			if g, ok := n.(*ast.GenDecl); ok && g.Tok == token.CONST {
				ff.addConsts(path, g)
			}
			return true
		})
	}
	return ff
}

// addConsts: the constants g declares with a value, under path's folder.
func (ff *faultFolder) addConsts(path string, g *ast.GenDecl) {
	dir := pathpkg.Dir(path)
	if ff.consts[dir] == nil {
		ff.consts[dir] = map[string][]faultConst{}
	}
	for _, spec := range g.Specs {
		vs := spec.(*ast.ValueSpec)
		for i, name := range vs.Names[:min(len(vs.Names), len(vs.Values))] {
			ff.consts[dir][name.Name] = append(ff.consts[dir][name.Name], faultConst{path, vs.Values[i]})
		}
	}
}

// what: what of the fault point n, in the file at path, is: the string
// ZONE_FAULT whole or built of parts, the name faultAt, or "".
func (ff *faultFolder) what(path string, n ast.Node) string {
	switch x := n.(type) {
	case *ast.BasicLit:
		if v, err := strconv.Unquote(x.Value); x.Kind == token.STRING && err == nil && strings.Contains(v, "ZONE_FAULT") {
			return "the string ZONE_FAULT"
		}
	case *ast.BinaryExpr:
		before := len(ff.tooDeep)
		strs := ff.fold(path, x, 0)
		if len(ff.tooDeep) > before { // said where the expression is, not where the fold gave up
			ff.tooDeep = append(ff.tooDeep[:before], x.Pos())
		}
		if slices.ContainsFunc(strs, func(v string) bool { return strings.Contains(v, "ZONE_FAULT") }) {
			return "the string ZONE_FAULT built of parts"
		}
	case *ast.Ident:
		if x.Name == "faultAt" {
			return "the name faultAt"
		}
	}
	return ""
}

// fold: the strings e, in the file at path, may be, after lookups
// constants looked up one through another; a + chain is read flat, its
// terms one by one.
func (ff *faultFolder) fold(path string, e ast.Expr, lookups int) []string {
	out := []string{""}
	for _, term := range addTerms(e) {
		vs := ff.term(path, term, lookups)
		if len(vs) == 0 {
			return nil
		}
		var next []string
		for _, a := range out {
			for _, b := range vs {
				next = append(next, a+b)
			}
		}
		if len(next) > faultFoldLimit {
			ff.tooDeep = append(ff.tooDeep, term.Pos())
			return nil
		}
		out = next
	}
	return out
}

// addTerms: the terms of a + chain (e itself if it is none), left to
// right, parentheses taken away, without recursion.
func addTerms(e ast.Expr) []ast.Expr {
	var terms []ast.Expr
	stack := []ast.Expr{e}
	for len(stack) > 0 {
		x := ast.Unparen(stack[len(stack)-1])
		stack = stack[:len(stack)-1]
		if b, ok := x.(*ast.BinaryExpr); ok && b.Op == token.ADD {
			stack = append(stack, b.Y, b.X)
			continue
		}
		terms = append(terms, x)
	}
	return terms
}

// term: the strings one term of a + chain may be.
func (ff *faultFolder) term(path string, e ast.Expr, lookups int) []string {
	switch x := e.(type) {
	case *ast.BasicLit:
		if v := constant.MakeFromLiteral(x.Value, x.Kind, 0); v.Kind() == constant.String {
			return []string{constant.StringVal(v)}
		}
	case *ast.CallExpr:
		if len(x.Args) == 1 { // string(…), a named string type's conversion; anything else folds to nothing that matters
			return ff.fold(path, x.Args[0], lookups)
		}
	case *ast.SliceExpr:
		return sliced(ff.fold(path, x.X, lookups), x)
	case *ast.Ident:
		return ff.named(append(ff.dotDirs(path), pathpkg.Dir(path)), x, lookups)
	case *ast.SelectorExpr:
		return ff.selected(path, x, lookups)
	}
	return nil
}

// sliced: each of strs sliced as x says, where its bounds are literals that
// fit.
func sliced(strs []string, x *ast.SliceExpr) []string {
	var out []string
	for _, s := range strs {
		lo, okLo := sliceBound(x.Low, 0)
		hi, okHi := sliceBound(x.High, len(s))
		if okLo && okHi && !x.Slice3 && lo <= hi && hi <= len(s) {
			out = append(out, s[lo:hi])
		}
	}
	return out
}

// sliceBound: a slice's bound written as a literal, def where none is.
func sliceBound(e ast.Expr, def int) (int, bool) {
	if e == nil {
		return def, true
	}
	lit, ok := e.(*ast.BasicLit)
	if !ok || lit.Kind != token.INT {
		return 0, false
	}
	n, err := strconv.Atoi(lit.Value)
	return n, err == nil && n >= 0
}

// named: the strings the constant id, of one of dirs' packages, may be.
func (ff *faultFolder) named(dirs []string, id *ast.Ident, lookups int) []string {
	if lookups >= faultFoldLimit {
		ff.tooDeep = append(ff.tooDeep, id.Pos())
		return nil
	}
	var out []string
	for _, dir := range dirs {
		for _, c := range ff.consts[dir][id.Name] {
			out = append(out, ff.fold(c.path, c.value, lookups+1)...)
		}
	}
	return out
}

// selected: the strings pkg.Name, a constant of another package of go/
// imported by the file at path, may be.
func (ff *faultFolder) selected(path string, x *ast.SelectorExpr, lookups int) []string {
	id, ok := x.X.(*ast.Ident)
	if !ok {
		return nil
	}
	for _, im := range ff.files[path].Imports {
		p, _ := strconv.Unquote(im.Path.Value)
		dir, ours := strings.CutPrefix(p, "zonewiki/")
		if ours && (im.Name != nil && im.Name.Name == id.Name || im.Name == nil && pathpkg.Base(p) == id.Name) {
			return ff.named([]string{dir}, x.Sel, lookups)
		}
	}
	return nil
}

// dotDirs: the folders of the packages of go/ the file at path imports
// with a dot.
func (ff *faultFolder) dotDirs(path string) []string {
	var dirs []string
	for _, im := range ff.files[path].Imports {
		p, _ := strconv.Unquote(im.Path.Value)
		if dir, ours := strings.CutPrefix(p, "zonewiki/"); ours && im.Name != nil && im.Name.Name == "." {
			dirs = append(dirs, dir)
		}
	}
	return dirs
}

// faultPointsTagged: f's build line is exactly //go:build faultpoints.
func faultPointsTagged(f *ast.File) bool {
	for _, g := range f.Comments {
		if g.Pos() > f.Package {
			break
		}
		for _, c := range g.List {
			if c.Text == "//go:build faultpoints" {
				return true
			}
		}
	}
	return false
}
