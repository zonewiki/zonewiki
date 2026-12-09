package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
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
func TestOnlyTheMatrixBuildHasAFaultPoint(t *testing.T) {
	fset, seen := token.NewFileSet(), map[string]bool{}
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
		ast.Inspect(f, func(n ast.Node) bool {
			var what string
			switch x := n.(type) {
			case *ast.BasicLit:
				if v, err := strconv.Unquote(x.Value); x.Kind == token.STRING && err == nil && strings.Contains(v, "ZONE_FAULT") {
					what = "the string ZONE_FAULT"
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
			return true
		})
		if path == faultPointsFile && !faultPointsTagged(f) {
			t.Errorf("%s has no //go:build faultpoints line: Zonewiki's own build would read ZONE_FAULT.", path)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if !seen["the string ZONE_FAULT"] || !seen["the name faultAt"] {
		t.Fatalf("%s doesn't read ZONE_FAULT and set faultAt (%v): the guard would pass whatever the source says. Name the file that does.", faultPointsFile, seen)
	}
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
