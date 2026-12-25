package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// routeReadAs: how the checks that every route is probed find the routes
// (test_places.py, test_roles.py and test_public.py in tests/,
// spacedDoorsRoutes in internal/web), in the files of routesFolder.
var routeReadAs = regexp.MustCompile(`^HandleFunc\("([^"]+)"`)

// routesFolder: the one folder whose files those checks read.
const routesFolder = "internal/web"

// routesUnseen: the routes text, the file at path (from go/), registers
// that those checks don't read, each by its line, and how many they do:
// every use of a name Handle or HandleFunc of something (a mux, net/http
// itself; called or handed on) but a call written as routeReadAs reads
// it, its whole pattern the one literal, in a file of routesFolder.
func routesUnseen(t *testing.T, path string, text []byte) (unseen []string, seen int) {
	t.Helper()
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, path, text, parser.SkipObjectResolution)
	if err != nil {
		t.Fatal(err)
	}
	read := map[*ast.SelectorExpr]bool{}
	ast.Inspect(f, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.CallExpr: // before its Fun
			sel, ok := n.Fun.(*ast.SelectorExpr)
			if !ok || len(n.Args) == 0 || filepath.ToSlash(filepath.Dir(path)) != routesFolder {
				return true
			}
			lit, ok := n.Args[0].(*ast.BasicLit)
			if !ok {
				return true
			}
			pattern, _ := strconv.Unquote(lit.Value)
			m := routeReadAs.FindSubmatch(text[fset.Position(sel.Sel.Pos()).Offset:])
			read[sel] = m != nil && string(m[1]) == pattern
		case *ast.SelectorExpr:
			if n.Sel.Name != "Handle" && n.Sel.Name != "HandleFunc" {
				return true
			}
			if read[n] {
				seen++
			} else {
				unseen = append(unseen, fset.Position(n.Sel.Pos()).String())
			}
		}
		return true
	})
	return unseen, seen
}

// TestEveryRouteIsRegisteredWhereItsChecksSeeIt: every route of go/ is
// registered as mux.HandleFunc("METHOD /path", …) in internal/web, its
// pattern a literal. The checks that each route is probed for what it
// tells whom find the routes by that spelling alone, so one registered
// with mux.Handle, or with its pattern in a constant or a loop, would
// pass them all unprobed. There is no other today; one with a reason to be
// is named here with it, and probed by hand.
func TestEveryRouteIsRegisteredWhereItsChecksSeeIt(t *testing.T) {
	seen := 0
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
		text, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		unseen, n := routesUnseen(t, path, text)
		seen += n
		for _, at := range unseen {
			t.Errorf("%s: a route the checks of every route don't see: register it in %s as mux.HandleFunc(\"METHOD /path\", …), its pattern written there", at, routesFolder)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if seen == 0 {
		t.Error("no route was found: the guard sees nothing")
	}
}

// The guard finds each way to register a route that the checks don't read.
func TestARouteRegisteredOtherwiseIsFound(t *testing.T) {
	for _, c := range []struct {
		path, body string
		unseen     []string
		seen       int
	}{
		{"internal/web/a.go", `mux.HandleFunc("GET /a", h)`, nil, 1},
		{"internal/web/a.go", `mux.Handle("GET /a", h)`, []string{"internal/web/a.go:4:5"}, 0},
		{"internal/web/a.go", `http.Handle("GET /a", h)`, []string{"internal/web/a.go:4:6"}, 0},
		{"internal/web/a.go", `mux.HandleFunc(pattern, h)`, []string{"internal/web/a.go:4:5"}, 0},
		{"internal/web/a.go", `mux.HandleFunc("GET /"+name, h)`, []string{"internal/web/a.go:4:5"}, 0},
		{"internal/web/a.go", "mux.HandleFunc(`GET /a`, h)", []string{"internal/web/a.go:4:5"}, 0},
		{"internal/web/a.go", "mux.HandleFunc(\n\"GET /a\", h)", []string{"internal/web/a.go:4:5"}, 0},
		{"internal/web/a.go", `mux.HandleFunc("GET /\x61", h)`, []string{"internal/web/a.go:4:5"}, 0},
		{"internal/web/a.go", `for _, p := range all { mux.HandleFunc(p, h) }`, []string{"internal/web/a.go:4:29"}, 0},
		{"internal/web/a.go", `on := mux.HandleFunc; on("GET /a", h)`, []string{"internal/web/a.go:4:11"}, 0},
		{"internal/web/a.go", `(*http.ServeMux).HandleFunc(mux, "GET /a", h)`, []string{"internal/web/a.go:4:18"}, 0},
		{"internal/web/sub/a.go", `mux.HandleFunc("GET /a", h)`, []string{"internal/web/sub/a.go:4:5"}, 0},
		{"main.go", `mux.HandleFunc("GET /a", h)`, []string{"main.go:4:5"}, 0},
	} {
		unseen, seen := routesUnseen(t, c.path, []byte("package p\n\nfunc routes() {\n"+c.body+"\n}\n"))
		if !slices.Equal(unseen, c.unseen) || seen != c.seen {
			t.Errorf("%s in %s: unseen %v, seen %d; want %v, %d", c.body, c.path, unseen, seen, c.unseen, c.seen)
		}
	}
}
