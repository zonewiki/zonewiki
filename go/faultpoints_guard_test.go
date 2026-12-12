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
// The string is seen written whole, and built of parts by + out of string
// literals and constants (faultConstFold): "ZONE_"+"FAULT", or a constant
// of the package or of another of go/ that is part of it.
func TestOnlyTheMatrixBuildHasAFaultPoint(t *testing.T) {
	fset := token.NewFileSet()
	var paths []string
	files := map[string]*ast.File{}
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
		if err != nil {
			return err
		}
		path = filepath.ToSlash(path)
		paths, files[path] = append(paths, path), f
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if files[faultPointsFile] == nil || len(files) < 10 {
		t.Fatalf("%s or the rest of go/ wasn't read (%d files): the guard would pass whatever the source says. Name the file that reads ZONE_FAULT.", faultPointsFile, len(files))
	}
	fold := faultConstFold(files)
	seen := map[string]bool{}
	for _, path := range paths {
		f := files[path]
		ast.Inspect(f, func(n ast.Node) bool {
			var what string
			switch x := n.(type) {
			case *ast.BasicLit:
				if v, err := strconv.Unquote(x.Value); x.Kind == token.STRING && err == nil && strings.Contains(v, "ZONE_FAULT") {
					what = "the string ZONE_FAULT"
				}
			case *ast.BinaryExpr:
				if slices.ContainsFunc(fold(path, f, x, 0), func(v string) bool { return strings.Contains(v, "ZONE_FAULT") }) {
					what = "the string ZONE_FAULT built of parts"
				}
			case *ast.Ident:
				if x.Name == "faultAt" {
					what = "the name faultAt"
				}
			}
			if what != "" && path == faultPointsFile {
				seen[what] = true
			} else if what != "" {
				t.Errorf("%s: %s, outside %s: only the matrix's build reads the variable and sets the fault point.", fset.Position(n.Pos()), what, faultPointsFile)
			}
			return !strings.HasSuffix(what, "of parts") // the parts aren't said again
		})
		if path == faultPointsFile && !faultPointsTagged(f) {
			t.Errorf("%s has no //go:build faultpoints line: Zonewiki's own build would read ZONE_FAULT.", path)
		}
	}
	if !seen["the string ZONE_FAULT"] || !seen["the name faultAt"] {
		t.Fatalf("%s doesn't read ZONE_FAULT and set faultAt (%v): the guard would pass whatever the source says. Name the file that does.", faultPointsFile, seen)
	}
}

// faultConstFold: a function that hands back the strings an expression of
// the file f (at path) may be, folded as the compiler would (go/constant):
// a string literal, a + of two, a conversion string(…), and a constant's
// name, of f's package or (pkg.Name) of another package of go/, whatever
// its build tags or scope. A name declared as a constant more than once in
// a package (in files of other tags, or in two functions) may be each of
// them; faultPointsFile's constants are left out, so that its own don't
// count against the files beside it. Anything else is no string (none).
func faultConstFold(files map[string]*ast.File) func(path string, f *ast.File, e ast.Expr, depth int) []string {
	consts := map[string]map[string][]ast.Expr{} // folder -> name -> values
	where := map[ast.Expr]string{}               // a value -> its file
	for path, f := range files {
		if path == faultPointsFile {
			continue
		}
		dir := pathpkg.Dir(path)
		if consts[dir] == nil {
			consts[dir] = map[string][]ast.Expr{}
		}
		ast.Inspect(f, func(n ast.Node) bool {
			g, ok := n.(*ast.GenDecl)
			if !ok || g.Tok != token.CONST {
				return true
			}
			for _, spec := range g.Specs {
				vs := spec.(*ast.ValueSpec)
				for i, name := range vs.Names {
					if i < len(vs.Values) {
						consts[dir][name.Name] = append(consts[dir][name.Name], vs.Values[i])
						where[vs.Values[i]] = path
					}
				}
			}
			return true
		})
	}
	var fold func(path string, f *ast.File, e ast.Expr, depth int) []string
	named := func(dir, name string, depth int) []string {
		var out []string
		for _, v := range consts[dir][name] {
			out = append(out, fold(where[v], files[where[v]], v, depth+1)...)
		}
		return out
	}
	fold = func(path string, f *ast.File, e ast.Expr, depth int) []string {
		if depth > 32 || f == nil {
			return nil
		}
		switch x := e.(type) {
		case *ast.BasicLit:
			if v := constant.MakeFromLiteral(x.Value, x.Kind, 0); v.Kind() == constant.String {
				return []string{constant.StringVal(v)}
			}
		case *ast.ParenExpr:
			return fold(path, f, x.X, depth+1)
		case *ast.CallExpr:
			if id, ok := x.Fun.(*ast.Ident); ok && id.Name == "string" && len(x.Args) == 1 {
				return fold(path, f, x.Args[0], depth+1)
			}
		case *ast.BinaryExpr:
			if x.Op != token.ADD {
				return nil
			}
			var out []string
			for _, a := range fold(path, f, x.X, depth+1) {
				for _, b := range fold(path, f, x.Y, depth+1) {
					if len(out) < 64 {
						out = append(out, a+b)
					}
				}
			}
			return out
		case *ast.Ident:
			return named(pathpkg.Dir(path), x.Name, depth)
		case *ast.SelectorExpr:
			id, ok := x.X.(*ast.Ident)
			if !ok {
				return nil
			}
			for _, im := range f.Imports {
				p, _ := strconv.Unquote(im.Path.Value)
				dir, ok := strings.CutPrefix(p, "zonewiki/")
				if !ok {
					continue
				}
				if im.Name != nil && im.Name.Name == id.Name || im.Name == nil && pathpkg.Base(p) == id.Name {
					return named(dir, x.Sel.Name, depth)
				}
			}
		}
		return nil
	}
	return fold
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
