package main

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// A contributor starts reading a package at its exported names: what the
// packages above call, and what go doc and an editor show. So every one of
// them says in a comment what it is or gives, and why or when, in the
// colon form the code uses ("// Name: …"): what the arguments mean where
// the types don't say it, what comes back for the empty or failing case,
// which lock is held or taken, what it must not be used for.
//
// Two kinds of name are left out, by rule and not by a list. A method that
// fulfils an interface declared outside Zonewiki, in a package its code
// imports (Error, Write, WriteHeader, Unwrap, MarshalJSON, goldmark's Kind
// and Dump …): the type implements the interface, and the method has its
// name and signature, so the interface's documentation says what it does,
// and the type's comment says once why the type is one ("It is an
// http.ResponseWriter: …"). And a constant or variable in a group whose
// comment says what the group is.

// docFolders: the packages whose exported names are held to a comment, by
// their folders from go/: the wiki, its content and what that rests on
// (shared), its store, the tools, the web, the
// renderer, the semantic index, the task syntax and logic, markdown source
// text, the pages' files, the tests' wiki and helpers, the history, and
// the leaves whose names all say what they are (asker, place, refusal …).
// Every other folder of go/internal/ is in docFoldersNot, with why.
var docFolders = []string{"internal/wiki", "internal/reformat", "internal/adopt", "internal/content", "internal/shared", "internal/pages", "internal/tasks", "internal/search", "internal/news", "internal/spaces", "internal/store", "internal/access", "internal/mcp", "internal/web", "internal/render", "internal/semantic", "internal/tasksyntax",
	"internal/tasklogic", "internal/mdtext", "internal/pagefiles", "internal/embeds", "internal/wiki/wikitest", "internal/modetest", "internal/branchlocktest", "internal/layouttest", "internal/probetest", "internal/shared/sharedtest", "internal/store/storetest", "internal/history",
	"internal/asker", "internal/atomicfile", "internal/commitwords", "internal/gitrepo", "internal/mdimport", "internal/oplog", "internal/place", "internal/refusal", "internal/said", "internal/settingsfile",
	"internal/storage", "internal/storage/storagetest", "internal/gitstore", "internal/sqlitestore", "internal/router", "internal/router/routertest", "internal/textdiff", "internal/textmerge"}

// TestExportedNamesSayWhatTheyAre: every exported function, method, type,
// constant and variable of docFolders' packages (their tests aside) has a
// doc comment, but for a method that implements an interface declared
// outside Zonewiki (fulfilsOutside) and a constant or variable in a
// commented group.
func TestExportedNamesSayWhatTheyAre(t *testing.T) {
	s := readTypedSource(t)
	typed, outside := packagesOf(s)
	ifaces := interfacesOf(outside)
	if len(ifaces["Error"]) == 0 || len(ifaces["Write"]) == 0 || typed["internal/render"] == nil {
		t.Fatal("the interfaces of the packages outside Zonewiki weren't read: the guard would exempt nothing, or everything")
	}
	fset := token.NewFileSet()
	held := 0
	var exempt []string // the methods without a comment that fulfil an interface from outside, for ZONE_GUARD_LIST
	for _, dir := range docFolders {
		bare, n, ex := undocumentedIn(t, fset, dir, typed[dir], ifaces)
		held, exempt = held+n, append(exempt, ex...)
		for _, b := range bare {
			t.Errorf("%s has no doc comment. Contributors start reading a package at its exported names: "+
				"say above it what it is or gives, and why or when, in the colon form the code uses (\"// Name: …\"), "+
				"in plain full sentences; what the arguments mean where the types don't say it, what comes back for "+
				"the empty or failing case, which lock is held or taken, what it must not be used for. "+
				"Not the signature again: what a reader can't get from the name and the types.", b)
		}
	}
	if os.Getenv("ZONE_GUARD_LIST") != "" {
		t.Logf("%d methods without a comment fulfil an interface declared outside Zonewiki:\n%s", len(exempt), strings.Join(exempt, "\n"))
	}
	if held < 1000 {
		t.Fatalf("only %d exported names read in %s: the guard would pass whatever they say", held, strings.Join(docFolders, ", "))
	}
}

// undocumentedIn: TestExportedNamesSayWhatTheyAre's reading of the folder
// dir (from go/; pkg its package): its exported names without a doc comment
// ("file:line: the function F"), how many exported names it read, and the
// methods without one that fulfil an interface declared outside Zonewiki.
// No Go file there fails the test.
func undocumentedIn(t *testing.T, fset *token.FileSet, dir string, pkg *types.Package, ifaces map[string][]*types.Interface) (bare []string, held int, exempt []string) {
	t.Helper()
	names, _ := filepath.Glob(filepath.Join(dir, "*.go"))
	if len(names) == 0 {
		t.Fatalf("no Go files in %s: the guard would read nothing there", dir)
	}
	for _, name := range names {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, name, nil, parser.ParseComments)
		if err != nil {
			t.Fatal(err)
		}
		say := func(pos token.Pos, what string) { bare = append(bare, fmt.Sprintf("%s: %s", fset.Position(pos), what)) }
		for _, d := range f.Decls {
			switch x := d.(type) {
			case *ast.FuncDecl:
				if !x.Name.IsExported() {
					continue
				}
				held++
				if x.Doc != nil {
					continue
				}
				if x.Recv == nil {
					say(x.Pos(), "the function "+x.Name.Name)
				} else if typ := receiver(x.Recv.List[0].Type); !fulfilsOutside(pkg, typ, x.Name.Name, ifaces) {
					say(x.Pos(), "the method "+typ+"."+x.Name.Name)
				} else {
					exempt = append(exempt, fmt.Sprintf("%s %s.%s", fset.Position(x.Pos()), typ, x.Name.Name))
				}
			case *ast.GenDecl:
				for _, spec := range x.Specs {
					switch sp := spec.(type) {
					case *ast.TypeSpec:
						if !sp.Name.IsExported() {
							continue
						}
						held++
						if sp.Doc == nil && (x.Lparen.IsValid() || x.Doc == nil) {
							say(sp.Pos(), "the type "+sp.Name.Name)
						}
					case *ast.ValueSpec:
						for _, id := range sp.Names {
							if !id.IsExported() {
								continue
							}
							held++
							if sp.Doc == nil && sp.Comment == nil && x.Doc == nil {
								say(id.Pos(), "the "+x.Tok.String()+" "+id.Name)
							}
						}
					}
				}
			}
		}
	}
	return bare, held, exempt
}

// packagesOf: Zonewiki's packages the source holds, by their folders from
// go/ (package main as "main"), and the packages outside Zonewiki that
// they import (the standard library's, goldmark's).
func packagesOf(s *source) (typed map[string]*types.Package, outside []*types.Package) {
	typed = map[string]*types.Package{}
	var walk func(p *types.Package)
	walk = func(p *types.Package) {
		path, ok := strings.CutPrefix(p.Path(), "zonewiki/")
		if p != s.pkg && !ok || typed[path] != nil {
			return
		}
		typed[path] = p
		for _, im := range p.Imports() {
			if !strings.HasPrefix(im.Path(), "zonewiki/") && im.Path() != "zonefiles" && !slices.Contains(outside, im) {
				outside = append(outside, im)
			}
			walk(im)
		}
	}
	walk(s.pkg)
	return typed, outside
}

// interfacesOf: the interfaces the packages declare at their top, error
// too, by the names of their methods; unexported ones as well, which the
// package itself asks a value for (net/http's for Unwrap, which
// http.ResponseController reaches a wrapped writer by).
func interfacesOf(pkgs []*types.Package) map[string][]*types.Interface {
	out := map[string][]*types.Interface{}
	add := func(obj types.Object) {
		tn, ok := obj.(*types.TypeName)
		if !ok {
			return
		}
		if named, ok := tn.Type().(*types.Named); ok && named.TypeParams().Len() > 0 {
			return
		}
		iface, ok := tn.Type().Underlying().(*types.Interface)
		if !ok {
			return
		}
		for m := range iface.Methods() {
			out[m.Name()] = append(out[m.Name()], iface)
		}
	}
	add(types.Universe.Lookup("error"))
	for _, p := range pkgs {
		for _, name := range p.Scope().Names() {
			add(p.Scope().Lookup(name))
		}
	}
	return out
}

// fulfilsOutside: the method name of the type typ of pkg is one of an
// interface declared outside Zonewiki (ifaces) that the type, or a pointer
// to it, implements: the same name and signature. False where pkg wasn't
// type-checked (wikitest, which the source the guards read doesn't hold).
func fulfilsOutside(pkg *types.Package, typ, name string, ifaces map[string][]*types.Interface) bool {
	if pkg == nil {
		return false
	}
	tn, ok := pkg.Scope().Lookup(typ).(*types.TypeName)
	if !ok {
		return false
	}
	obj, _, _ := types.LookupFieldOrMethod(tn.Type(), true, pkg, name)
	fn, ok := obj.(*types.Func)
	if !ok {
		return false
	}
	return slices.ContainsFunc(ifaces[name], func(iface *types.Interface) bool {
		for m := range iface.Methods() {
			if m.Name() == name && types.Identical(m.Signature(), fn.Signature()) {
				return types.Implements(tn.Type(), iface) || types.Implements(types.NewPointer(tn.Type()), iface)
			}
		}
		return false
	})
}
