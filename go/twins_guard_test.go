package main

import (
	"go/ast"
	"go/parser"
	"go/scanner"
	"go/token"
	"os"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/tasksyntax"
)

// The tests' helpers live once, in wikitest (go/internal/wiki/wikitest),
// which package main's tests and the wiki's external tests (package
// wiki_test) import. The wiki's internal tests (package wiki, those that
// name what is the wiki's alone) can't: wikitest imports the wiki. So they
// keep a copy of each helper they call, in internal/wiki/helpers_test.go,
// and this guard holds each copy to its twin in wikitest, so that the two
// can't drift apart: the same declaration, token for token, once "wiki."
// is taken out and the helpers' names are mapped to each other. A copy that
// isn't listed fails, and so does a listed one that is gone.

// wikiHelperTwins: each helper of helpers_test.go by its name there, and its
// twin's name in wikitest.
var wikiHelperTwins = map[string]string{
	"clock":         "Clock",
	"configWiki":    "ConfigWiki",
	"askDigest":     "AskDigest",
	"failingGit":    "FailingGit",
	"fileText":      "FileText",
	"headSHA":       "HeadSHA",
	"importOpWiki":  "ImportOpWiki",
	"must":          "Must",
	"mustList":      "MustList",
	"mustParse":     "MustParse",
	"newTestTask":   "NewTask",
	"openByID":      "OpenByID",
	"ownList":       "OwnList",
	"refusedWith":   "RefusedWith",
	"set":           "Set",
	"teamList":      "TeamList",
	"testWiki":      "New",
	"withGroups":    "WithGroups",
	"withUsers":     "WithUsers",
	"writeTestPage": "WritePage",
	"confirmOf":     "ConfirmOf",
}

// TestTheWikisHelpersAreWikitests: every declaration of helpers_test.go is
// a copy of its twin in wikitest, and every twin listed is in both files.
func TestTheWikisHelpersAreWikitests(t *testing.T) {
	copies := topDecls(t, "internal/wiki/helpers_test.go")
	twins := topDecls(t, "internal/wiki/wikitest/wikitest.go")
	back := map[string]string{}
	for name, twin := range wikiHelperTwins {
		back[twin] = name
	}
	for _, name := range tasksyntax.SortedKeys(copies) {
		twin, ok := wikiHelperTwins[name]
		if !ok {
			t.Errorf("internal/wiki/helpers_test.go declares %s, which is no copy of a helper of wikitest: "+
				"a helper the internal tests alone use goes in the file of the tests that use it, "+
				"one the tests of both packages use in wikitest, with its copy here listed in wikiHelperTwins.", name)
			continue
		}
		if twins[twin] == "" {
			t.Errorf("%s in internal/wiki/helpers_test.go is the copy of wikitest.%s, which isn't there: "+
				"take the copy out, or the entry in wikiHelperTwins if wikitest names it otherwise now.", name, twin)
			continue
		}
		if mine, theirs := helperTokens(copies[name], nil), helperTokens(twins[twin], back); !slices.Equal(mine, theirs) {
			t.Errorf("%s (internal/wiki/helpers_test.go) is no longer wikitest.%s: a helper is changed in both, the same way.\n"+
				"  here:     %s\n  wikitest: %s", name, twin, strings.Join(mine, " "), strings.Join(theirs, " "))
		}
	}
	for _, name := range tasksyntax.SortedKeys(wikiHelperTwins) {
		if copies[name] == "" {
			t.Errorf("wikiHelperTwins lists %s, which internal/wiki/helpers_test.go doesn't declare: take the entry out.", name)
		}
	}
}

// topDecls: the file's functions and variables by name, each as its text
// without its doc comment.
func topDecls(t *testing.T, path string) map[string]string {
	t.Helper()
	src, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, path, src, 0)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	text := func(n ast.Node) string {
		return string(src[fset.Position(n.Pos()).Offset:fset.Position(n.End()).Offset])
	}
	for _, d := range f.Decls {
		switch x := d.(type) {
		case *ast.FuncDecl:
			out[x.Name.Name] = text(x)
		case *ast.GenDecl:
			if x.Tok == token.VAR {
				out[x.Specs[0].(*ast.ValueSpec).Names[0].Name] = text(x)
			}
		}
	}
	if len(out) == 0 {
		t.Fatalf("%s declares nothing: the guard would compare nothing", path)
	}
	return out
}

// helperTokens: a declaration's tokens, "wiki." taken out, and each name
// rename maps (one not selected, not x.Name) written as it maps it.
func helperTokens(decl string, rename map[string]string) []string {
	var s scanner.Scanner
	fset := token.NewFileSet()
	s.Init(fset.AddFile("", -1, len(decl)), []byte(decl), nil, 0)
	var out []string
	prev := token.ILLEGAL
	for {
		_, tok, lit := s.Scan()
		if tok == token.EOF {
			break
		}
		word := tok.String()
		if lit != "" && tok != token.SEMICOLON { // a line's end is a semicolon as any other
			word = lit
		}
		if tok == token.IDENT && prev != token.PERIOD && rename[lit] != "" {
			word = rename[lit]
		}
		if tok == token.PERIOD && len(out) > 0 && out[len(out)-1] == "wiki" && prev == token.IDENT {
			out = out[:len(out)-1]
			prev = tok
			continue
		}
		out = append(out, word)
		prev = tok
	}
	return out
}
