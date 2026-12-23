package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// asksWhetherATest: the program's code that asks whether go test built it
// (testing.Testing), "file.go declaration", each with why.
var asksWhetherATest = map[string]string{
	"internal/storage/scope.go Under":       `a mistaken Under("") panics in a test, where it is to be seen at once`,
	"internal/people/users.go HashPassword": "a test's new hash has few rounds",
	"internal/people/users.go dummyHash":    "the dummy hash has as many rounds as a new one",
}

// fewRoundsNames: what makes a hash with few rounds, and the declarations
// that may name each besides its own.
var fewRoundsNames = map[string][]string{
	"testIterations":   {"iterationsOfANew"},
	"iterationsOfANew": {"HashPassword", "dummyHash"},
	"hashPassword":     {"HashPassword"},
}

// fewRoundsBuildFiles: what builds the program, or says with which flags.
var fewRoundsBuildFiles = []string{"../run.sh", "../Containerfile*", "../compose*.yaml",
	"../.forgejo/workflows/*.yml", "../.github/workflows/*.yml"}

// TestOnlyATestHashesWithFewRounds: a new password's hash has few rounds in
// a binary go test built and nowhere else. No variable holds the number, so
// what could give a server few is code: this fails for code outside the
// _test.go files that asks testing.Testing where asksWhetherATest doesn't
// list it or imports testing under another name, for one of fewRoundsNames
// in another declaration of people or with another answer than
// testing.Testing's, and for naming the linker's variable behind that
// answer in the code or the build (fewRoundsBuildFiles). Not held: rounds
// HashPassword itself would take from elsewhere, such as the environment.
func TestOnlyATestHashesWithFewRounds(t *testing.T) {
	_, files := readEveryGoFile(t)
	found := map[string]bool{}
	for _, p := range slices.Sorted(maps.Keys(files)) {
		for _, why := range fewRoundsIn(p, files[p], found) {
			t.Error(why + ". The program hashes with hashIterations; a test gets few rounds by itself.")
		}
	}
	for k := range asksWhetherATest {
		if !found[k] {
			t.Errorf("%s asks testing.Testing no more: take it out of asksWhetherATest.", k)
		}
	}
	reads := slices.Sorted(maps.Keys(files))
	for _, glob := range fewRoundsBuildFiles {
		in, err := filepath.Glob(glob)
		if err != nil || len(in) == 0 {
			t.Fatalf("no build file %s (%v): the scan reads nothing there", glob, err)
		}
		reads = append(reads, in...)
	}
	for _, p := range reads {
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(b), "testing.testBinary") {
			t.Errorf("%s names testing.testBinary, which go test alone sets: with it a server hashes with few rounds.", p)
		}
	}
}

// fewRoundsIn: what TestOnlyATestHashesWithFewRounds refuses in file p;
// found gets the entries of asksWhetherATest it has.
func fewRoundsIn(p string, f *ast.File, found map[string]bool) (refused []string) {
	for _, im := range f.Imports {
		if im.Path.Value == `"testing"` && im.Name != nil {
			return []string{p + " imports testing under another name"}
		}
	}
	for _, d := range f.Decls {
		for _, in := range fewRoundsDeclared(d) {
			ast.Inspect(in.node, func(n ast.Node) bool {
				switch n := n.(type) {
				case *ast.CallExpr:
					if id, ok := n.Fun.(*ast.Ident); ok && id.Name == "iterationsOfANew" && (len(n.Args) != 1 || types.ExprString(n.Args[0]) != "testing.Testing()") {
						refused = append(refused, p+" "+in.name+" gives iterationsOfANew another answer than testing.Testing's")
					}
				case *ast.SelectorExpr:
					if types.ExprString(n) != "testing.Testing" {
						return true
					}
					if k := p + " " + in.name; asksWhetherATest[k] != "" {
						found[k] = true
					} else {
						refused = append(refused, k+" asks testing.Testing")
					}
				case *ast.Ident:
					if may, ok := fewRoundsNames[n.Name]; ok && path.Dir(p) == "internal/people" && in.name != n.Name && !slices.Contains(may, in.name) {
						refused = append(refused, p+" "+in.name+" names "+n.Name)
					}
				}
				return true
			})
		}
	}
	return refused
}

type fewRoundsDecl struct {
	name string
	node ast.Node
}

// fewRoundsDeclared: d's declarations: a function, or each spec of a
// var or const group by its first name.
func fewRoundsDeclared(d ast.Decl) (in []fewRoundsDecl) {
	switch d := d.(type) {
	case *ast.FuncDecl:
		in = append(in, fewRoundsDecl{d.Name.Name, d})
	case *ast.GenDecl:
		for _, s := range d.Specs {
			if v, ok := s.(*ast.ValueSpec); ok {
				in = append(in, fewRoundsDecl{v.Names[0].Name, v})
			}
		}
	}
	return in
}

// TestTheFewRoundsGuardSeesEachWay: what TestOnlyATestHashesWithFewRounds
// refuses, a plant each, and a control that passes.
func TestTheFewRoundsGuardSeesEachWay(t *testing.T) {
	const imp = "package people\nimport \"testing\"\n"
	for src, want := range map[string]string{
		imp + "func f() bool { return testing.Testing() }":                                   "f asks testing.Testing",
		imp + "var v = testing.Testing()":                                                    "v asks testing.Testing",
		imp + "var v = testing.Testing":                                                      "v asks testing.Testing",
		imp + "var ask = testing.Testing\nfunc HashPassword() { iterationsOfANew(ask()) }":   "another answer",
		"package people\nimport x \"testing\"\nvar v = x.Testing()":                          "under another name",
		"package people\nfunc HashPassword() { hashPassword(\"\", iterationsOfANew(true)) }": "another answer",
		"package people\nfunc f() { hashPassword(\"\", 7) }":                                 "f names hashPassword",
		"package people\nvar n = testIterations":                                             "n names testIterations",
		"package people\nfunc HashPassword() { hashPassword(\"\", testIterations) }":         "HashPassword names testIterations",
		"package people\nfunc f() { HashPassword(\"\") }":                                    "",
	} {
		f, err := parser.ParseFile(token.NewFileSet(), "plant.go", src, 0)
		if err != nil {
			t.Fatal(err)
		}
		got := strings.Join(fewRoundsIn("internal/people/plant.go", f, map[string]bool{}), "; ")
		if want == "" && got != "" || !strings.Contains(got, want) {
			t.Errorf("%s\nrefused: %q, want %q", src, got, want)
		}
	}
}
