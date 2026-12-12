package main

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"slices"
	"strings"
	"testing"
)

// faultFoldPlants: the forms of ZONE_FAULT built of parts that
// TestOnlyTheMatrixBuildHasAFaultPoint must see, a file of package
// content each a variable zz…, and other's constant; zzControl is none.
var faultFoldPlants = map[string]string{
	"internal/content/plant.go": `package content

import (
	"fmt"
	"zonewiki/internal/other"
	. "zonewiki/internal/dotted"
)

type zzS string

const zzLocal = "ZONE_"

var zzDeep = "a"` + strings.Repeat(` + "a"`, 40) + ` + "ZONE_" + "FAULT"
var zzRight = "a" + ("a" + ("a" + ("ZONE_" + "FAULT")))
var zzTyped = zzS("ZONE_") + "FAULT"
var zzSliced = "ZONE_x"[:5] + "FAULT"
var zzOther = other.Part + "FAULT"
var zzDot = Dotted + "FAULT"
var zzConst = zzLocal + "FAULT"
var zzControl = "ZONE_" + "SYNC"
var zzLong = zzC40 + "FAULT"

const zzC0 = "ZONE_"
` + faultFoldChain(40),
	"internal/other/other.go":   "package other\n\nconst Part = \"ZONE_\"\n",
	"internal/dotted/dotted.go": "package dotted\n\nconst Dotted = \"ZONE\" + \"_\"\n",
}

// faultFoldChain: constants zzC1 … zzCn, each the one before it.
func faultFoldChain(n int) string {
	var b strings.Builder
	for i := 1; i <= n; i++ {
		fmt.Fprintf(&b, "const zzC%d = zzC%d\n", i, i-1)
	}
	return b.String()
}

// TestFaultConstFoldSeesEveryForm: each plant of faultFoldPlants folds to a
// string with ZONE_FAULT in it, zzControl to none; zzLong, a chain of
// constants past faultFoldLimit, folds to none and is noted as too deep, so
// that the guard fails on it.
func TestFaultConstFoldSeesEveryForm(t *testing.T) {
	fset, files := token.NewFileSet(), map[string]*ast.File{}
	for path, src := range faultFoldPlants {
		f, err := parser.ParseFile(fset, path, src, 0)
		if err != nil {
			t.Fatal(err)
		}
		files[path] = f
	}
	const path = "internal/content/plant.go"
	ff, n := newFaultFolder(files), 0
	for _, d := range files[path].Decls {
		g, ok := d.(*ast.GenDecl)
		if !ok || g.Tok != token.VAR {
			continue
		}
		vs := g.Specs[0].(*ast.ValueSpec)
		name := vs.Names[0].Name
		n++
		got := slices.ContainsFunc(ff.fold(path, vs.Values[0], 0), func(v string) bool { return strings.Contains(v, "ZONE_FAULT") })
		if got != (name != "zzControl" && name != "zzLong") {
			t.Errorf("%s folds to ZONE_FAULT: %v", name, got)
		}
		if deep := len(ff.tooDeep) > 0; deep != (name == "zzLong") {
			t.Errorf("%s noted as too deep: %v", name, deep)
		}
		ff.tooDeep = nil
	}
	if n != 9 {
		t.Fatalf("%d plants read, not 9", n)
	}
}
