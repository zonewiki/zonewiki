package guards

import (
	"fmt"
	"go/ast"
	"go/constant"
	"go/token"
	"go/types"
	"maps"
	"path"
	"slices"
	"sort"
	"strconv"
	"strings"
	"testing"
	"zonewiki/internal/tasksyntax"
)

// The texts an operation refuses with are a catalog (messages.go): an
// operation refuses with a key and its values, refusal.Refuse(msgNoNote,
// slug) (package refusal's Refuse, RefuseAs and RefuseSaid), and
// the sentence is the key's text; a helper that says why for a refusal and
// other doors returns the key with its values, msgNoPage.With(slug) (a
// said). A guard holds the code to it, in the package's source but its
// tests. The two types are internal/said's (Message, Said), named message
// and said in the wiki (messages.go); the guard reads the wiki, the tools,
// the web, package main and the rest of go/internal/, so a text said with
// said.Message in a package below the wiki is held to the catalog too.
//
// TestMessagesAreTheCatalogs: the catalog is the messages*.go files (the
// wiki's, and package people's, refusal's and tasksyntax's messages.go),
// and a key (by its name, or with its package's in front) handed to Refuse
// or RefuseAs, or given its values by with, is one of its constants with
// values that fit its text. The compiler lets a string
// literal through where a key is wanted (Refuse("Choose a page") compiles:
// an untyped constant becomes a message), and lets any values through;
// this guard doesn't. A said is made by with alone: one written as a
// composite literal (said{key, values}) would carry a key past the check.
//
// Refuse, RefuseAs and With are only called: taken as a value (f :=
// refusal.Refuse, handed to a helper) they would say what the value is
// called with unseen, so the guard refuses that, as it refuses a key or
// values handed to them through a slice (Refuse(key, values...)); Refuse
// and RefuseAs themselves hand their key and values on to with that way,
// and are held to the catalog at their own calls instead. A refusal is
// made by them and RefuseSaid alone: a *refusalError written anywhere else
// could carry no text, or one past the catalog.

// catalogNames: the files of the catalog that name the types message and
// said, the wiki's, shared's, pages', tasks' and spaces'; catalogTypes: the
// file that declares them, internal/said's Message and Said, whose
// composite literal With writes.
var catalogNames = []string{"internal/wiki/messages.go", "internal/shared/messages.go", "internal/pages/messages.go", "internal/tasks/messages.go", "internal/spaces/messages_spaces.go"}

const catalogTypes = "internal/said/said.go"

// catalogFiles: the catalog's files, the wiki's, shared's, pages', tasks'
// and spaces' messages*.go, the store's
// messages.go (a wiki with no room left), package people's messages.go
// (the texts of the settings file's parser and the space book, which the
// wiki's refusals repeat), package refusal's (the
// text of its own ErrNotFound) and package tasksyntax's (a list's name,
// owners and place, an embed's settings; MsgSpaceMain, which the wiki says
// too), package tasklogic's (a task request's fields, its position and
// recurrence, an undo of tasks; MsgQuoted and MsgPosition*, which the wiki
// says too), package pagefiles's (a page's name and title, a moved page
// not written) and package taskfiles's (a task moved back before its
// earlier move is finished). Each pattern has a file, or the guard
// fails: a catalog moved away would leave its texts unheld.
var catalogFiles = []string{"internal/wiki/messages*.go", "internal/shared/messages*.go", "internal/pages/messages*.go", "internal/tasks/messages*.go", "internal/spaces/messages*.go", "internal/store/messages.go", "internal/access/messages.go", "internal/people/messages.go", "internal/refusal/messages.go", "internal/tasksyntax/messages.go",
	"internal/tasklogic/messages.go", "internal/pagefiles/messages.go", "internal/taskfiles/messages.go"}

// refusalPath: the package whose Refuse and RefuseAs say a text of the
// catalog, which every operation refuses with.
const refusalPath = "zonewiki/internal/refusal"

// refusers: package refusal's Refuse and RefuseAs, found among what the
// wiki imports; nil for one that isn't there.
func refusers(s *source) (refuse, refuseAs *types.Func) {
	for _, p := range s.wiki.Imports() {
		if p.Path() == refusalPath {
			refuse, _ = p.Scope().Lookup("Refuse").(*types.Func)
			refuseAs, _ = p.Scope().Lookup("RefuseAs").(*types.Func)
		}
	}
	return refuse, refuseAs
}

// callee: the function call calls by its name, f(…) or pkg.F(…), whatever
// the package is called where it is imported; nil for any other call.
func callee(s *source, call *ast.CallExpr) types.Object {
	switch f := ast.Unparen(call.Fun).(type) {
	case *ast.Ident:
		return s.info.Uses[f]
	case *ast.SelectorExpr:
		if _, ok := f.X.(*ast.Ident); ok {
			return s.info.Uses[f.Sel]
		}
	}
	return nil
}

// wholeTexts: the keys whose text is "%s" alone, a text from outside the
// program passed on whole, and why it can't be the catalog's. Any other
// text says something of its own around its values.
var wholeTexts = map[string]string{
	"msgGrepBadPattern": "the grep's own words for what is wrong with a pattern (git's or Go's regexp's): only it knows them",
}

// TestMessagesAreTheCatalogs: a message constant is declared in a
// messages*.go file, and such a file declares nothing else (messages.go
// also the names message and said of internal/said's types, a package
// that declares those types and their methods alone); every key handed to
// refuse or RefuseAs, or given its values by with, is the name of one, with
// as many values as its text has verbs, each of the verb's kind (%d an
// integer; %s and %q a string, an error or a Stringer); a text has no other
// verb, isn't empty, isn't "%s" alone but for wholeTexts, is used, and is
// no other key's text; a key forwarded under the wiki's name (MsgReadOnly =
// access.MsgReadOnly) is no text of its own, and an exported one is named
// wiki.X by the web, the tools or main (namedWikiXAbove); no said is
// written as a composite literal outside internal/said.
func TestMessagesAreTheCatalogs(t *testing.T) {
	s := readTypedSource(t)
	tn, ok := s.lookup("message").(*types.TypeName)
	sn, okSaid := s.lookup("said").(*types.TypeName)
	refuse, refuseAs := refusers(s)
	if !ok || !okSaid || refuse == nil || refuseAs == nil {
		t.Fatal("the type message or said, or package refusal's Refuse or RefuseAs, isn't there: the guard would pass whatever the source says")
	}
	msg := tn.Type()
	with, _, _ := types.LookupFieldOrMethod(msg, false, tn.Pkg(), "With")
	if with == nil {
		t.Fatal("message has no method With: the guard would pass whatever the source says")
	}
	refuseSaid := refuse.Pkg().Scope().Lookup("RefuseSaid")
	refusalError, _ := refuse.Pkg().Scope().Lookup("refusalError").(*types.TypeName)
	if refuseSaid == nil || refusalError == nil {
		t.Fatal("package refusal's RefuseSaid or refusalError isn't there: the guard would pass a refusal made elsewhere")
	}
	keys := map[types.Object]bool{}
	forwards := map[types.Object]types.Object{} // a key named in another catalog (msgNoPage = access.MsgNoPage) → that catalog's key
	for _, pattern := range catalogFiles {
		if !slices.ContainsFunc(slices.Collect(maps.Keys(s.files)), func(name string) bool { ok, _ := path.Match(pattern, name); return ok }) {
			t.Fatalf("no file of the catalog is %s: the guard would pass whatever is said there", pattern)
		}
	}
	if s.files[catalogTypes] == nil {
		t.Fatalf("%s isn't there: the guard would pass whatever the source says", catalogTypes)
	}
	for name, f := range s.files {
		for _, d := range f.Decls {
			if what := catalogDecl(s, msg, name, d, keys, forwards); what != "" {
				t.Errorf("%s: %s", s.fset.Position(d.Pos()), what)
			}
		}
	}
	for id, obj := range s.info.Defs {
		if c, ok := obj.(*types.Const); ok && types.Identical(c.Type(), msg) && !keys[c] {
			t.Errorf("%s: %s, a message declared outside the catalog. The texts are the messages*.go files' constants: "+
				"put it in its area's file.", s.fset.Position(id.Pos()), id.Name)
		}
	}
	used := map[types.Object]bool{}
	for _, obj := range s.info.Uses {
		used[obj] = true
	}
	// An exported forward is the wiki's name of a key for the web, the tools
	// and main, held to a use of wiki.X there. Only the wiki's catalog may
	// have one: an exported forward in another catalog fails, even when a
	// key of the wiki's has its name.
	above := namedWikiXAbove(t)
	byText := map[string][]string{}
	for key := range keys {
		if to, ok := forwards[key]; ok {
			if !keys[to] || forwards[to] != nil {
				t.Errorf("%s: %s names %s, which is no key of a catalog's own: name the key itself.", s.fset.Position(key.Pos()), key.Name(), to.Name())
			}
			continue // the key it names, whose text it is: not a text of its own
		}
		text := constant.StringVal(key.(*types.Const).Val())
		byText[text] = append(byText[text], key.Name())
	}
	for _, text := range tasksyntax.SortedKeys(byText) {
		if names := byText[text]; len(names) > 1 {
			sort.Strings(names)
			t.Errorf("%s have the same text, %q: one text is one key. Refuse with one of them everywhere "+
				"and take the others out; when two areas use it, the key is in messages.go, named without an area's noun.",
				strings.Join(names, ", "), text)
		}
	}
	for key := range keys {
		text := constant.StringVal(key.(*types.Const).Val())
		_, bad := verbs(text)
		switch {
		case text == "":
			t.Errorf("%s: %s is an empty text.", s.fset.Position(key.Pos()), key.Name())
		case text == "%s" && wholeTexts[key.Name()] == "":
			t.Errorf("%s: %s is \"%%s\" alone, a text made elsewhere passed on whole. A text says what it says in the catalog, "+
				"its values only the names and numbers in it; one from outside the program (git's own words) is listed in wholeTexts, with why.",
				s.fset.Position(key.Pos()), key.Name())
		case bad != "":
			t.Errorf("%s: %s has %s, a verb a text doesn't use. A text has %%s (a string, an error or a Stringer), "+
				"%%q (a string, quoted), %%d (an integer) and %%%% (a percent sign), nothing else.", s.fset.Position(key.Pos()), key.Name(), bad)
		case forwards[key] != nil && key.Exported() && !(key.Pkg().Path() == "zonewiki/internal/wiki" && above[key.Name()]):
			t.Errorf("%s: %s forwards %s for the layers above, and no file of the web, the tools or main names wiki.%s: "+
				"take it out; the wiki's own code names the key where it is (%s.%s).",
				s.fset.Position(key.Pos()), key.Name(), forwards[key].Name(), key.Name(), forwards[key].Pkg().Name(), forwards[key].Name())
		case !used[key] && !(forwards[key] != nil && key.Exported()):
			t.Errorf("%s: %s is used nowhere: take it out.", s.fset.Position(key.Pos()), key.Name())
		}
	}
	for _, name := range tasksyntax.SortedKeys(wholeTexts) {
		if c, ok := s.lookup(name).(*types.Const); !ok || !keys[c] || constant.StringVal(c.Val()) != "%s" {
			t.Errorf("%s is listed in wholeTexts, and is no key of the catalog whose text is \"%%s\": take it out of the list.", name)
		}
	}
	called := map[*ast.Ident]bool{} // the names of Refuse, RefuseAs and With where they are called
	var unread []*ast.FuncDecl      // Refuse and RefuseAs, whose bodies the walk skips
	for name, f := range s.files {
		var makers []*ast.FuncDecl // Refuse, RefuseAs and RefuseSaid, which make a *refusalError
		ast.Inspect(f, func(n ast.Node) bool {
			switch x := n.(type) {
			case *ast.FuncDecl:
				// Refuse and RefuseAs hand their key and values on to with,
				// and are held to the catalog at their own calls.
				// Package refusal's two, not a function of the same name in
				// another package.
				def := s.info.Defs[x.Name]
				if def != nil && x.Recv == nil && (def == refuse || def == refuseAs || def == refuseSaid) {
					makers = append(makers, x)
				}
				if def != nil && x.Recv == nil && (def == refuse || def == refuseAs) {
					unread = append(unread, x)
				}
				return x.Recv != nil || def == nil || def != refuse && def != refuseAs
			case *ast.CompositeLit:
				typ := s.info.Types[x].Type
				if typ != nil && types.Identical(typ, sn.Type()) && name != catalogTypes {
					t.Errorf("%s: a said written as a composite literal: make it with with, msgNoPage.With(slug), "+
						"so that its key and values are held to the catalog.", s.fset.Position(x.Pos()))
				}
				if typ != nil && types.Identical(typ, refusalError.Type()) &&
					!slices.ContainsFunc(makers, func(d *ast.FuncDecl) bool { return d.Pos() <= x.Pos() && x.End() <= d.End() }) {
					t.Errorf("%s: a refusalError written outside Refuse, RefuseAs and RefuseSaid: a refusal is made by them, "+
						"so that its text is a key of the catalog with its values.", s.fset.Position(x.Pos()))
				}
			case *ast.CallExpr:
				if id := calleeName(x); id != nil {
					called[id] = true
				}
				if key, values, ok := saysText(s, with, refuse, refuseAs, x); ok {
					for _, what := range textWith(s, keys, x, key, values) {
						t.Errorf("%s: %s", s.fset.Position(x.Pos()), what)
					}
				}
			}
			return true
		})
	}
	for id, obj := range s.info.Uses {
		inUnread := slices.ContainsFunc(unread, func(d *ast.FuncDecl) bool { return d.Pos() <= id.Pos() && id.End() <= d.End() })
		if (obj == refuse || obj == refuseAs || obj == with) && !called[id] && !inUnread && s.files[s.fset.Position(id.Pos()).Filename] != nil {
			t.Errorf("%s: %s taken as a value: the guard sees what is said only where it is called. Call it with the key "+
				"and its values, refusal.Refuse(msgNoNote, slug), msgNoNote.With(slug).", s.fset.Position(id.Pos()), id.Name)
		}
	}
}

// saysText: call says a text of the catalog, and its key and values:
// refusal.Refuse(key, values…), refusal.RefuseAs(kind, key, values…),
// key.With(values…).
func saysText(s *source, with, refuse, refuseAs types.Object, call *ast.CallExpr) (key ast.Expr, values []ast.Expr, ok bool) {
	switch fn := callee(s, call); {
	case fn == refuse && len(call.Args) > 0:
		return call.Args[0], call.Args[1:], true
	case fn == refuseAs && len(call.Args) > 1:
		return call.Args[1], call.Args[2:], true
	}
	if sel, isSel := ast.Unparen(call.Fun).(*ast.SelectorExpr); isSel && s.info.Uses[sel.Sel] == with {
		return sel.X, call.Args, true
	}
	return nil, nil, false
}

// catalogDecl: what is wrong with the declaration d in the file name, ""
// when nothing is: in a messages*.go file only constants of type message
// (msg), and in messages.go also the names message and said; in
// internal/said the types Message, Said and SpaceName and their methods alone. The
// constants of the catalog are added to keys.
func catalogDecl(s *source, msg types.Type, name string, d ast.Decl, keys map[types.Object]bool, forwards map[types.Object]types.Object) string {
	if path.Dir(name) == path.Dir(catalogTypes) {
		return typesDecl(name, d)
	}
	if !slices.ContainsFunc(catalogFiles, func(pattern string) bool { ok, _ := path.Match(pattern, name); return ok }) {
		return ""
	}
	switch x := d.(type) {
	case *ast.GenDecl:
		if x.Tok == token.IMPORT {
			return ""
		}
		for _, spec := range x.Specs {
			switch sp := spec.(type) {
			case *ast.TypeSpec:
				if !slices.Contains(catalogNames, name) || sp.Name.Name != "message" && sp.Name.Name != "said" {
					return name + " declares the type " + sp.Name.Name + ": a messages file holds message constants alone " +
						"(messages.go also the names message and said of internal/said's types)."
				}
			case *ast.ValueSpec:
				for _, id := range sp.Names {
					c, ok := s.info.Defs[id].(*types.Const)
					if !ok || !types.Identical(c.Type(), msg) {
						return name + " declares " + id.Name + ", which isn't a message constant: a messages file holds message constants alone."
					}
					keys[c] = true
					if to := otherCatalogKey(s, msg, sp, id); to != nil {
						forwards[c] = to
					}
				}
			}
		}
	case *ast.FuncDecl:
		return name + " declares the function " + x.Name.Name + ": a messages file holds message constants alone " +
			"(messages.go also the names message and said of internal/said's types)."
	}
	return ""
}

// otherCatalogKey: the key of another package's catalog that the constant
// id of the spec sp is declared as, written pkg.Key alone (the wiki's
// msgNoPage = access.MsgNoPage: a name of that key, not a text of its own);
// nil for any other.
func otherCatalogKey(s *source, msg types.Type, sp *ast.ValueSpec, id *ast.Ident) types.Object {
	if len(sp.Names) != 1 || len(sp.Values) != 1 || sp.Names[0] != id {
		return nil
	}
	sel, ok := sp.Values[0].(*ast.SelectorExpr)
	if !ok {
		return nil
	}
	if x, ok := sel.X.(*ast.Ident); !ok || s.info.Uses[x] == nil {
		return nil
	} else if _, ok := s.info.Uses[x].(*types.PkgName); !ok {
		return nil
	}
	if c, ok := s.info.Uses[sel.Sel].(*types.Const); ok && types.Identical(c.Type(), msg) {
		return c
	}
	return nil
}

// typesDecl: what is wrong with the declaration d in name, a file of
// internal/said, "" when nothing is: it declares the types Message,
// Said and SpaceName and the methods of the first two, nothing else (a text there would be outside the
// catalog).
func typesDecl(name string, d ast.Decl) string {
	why := ": internal/said holds the types Message, Said and SpaceName and their methods alone; the texts are the wiki's messages*.go."
	switch x := d.(type) {
	case *ast.GenDecl:
		if x.Tok == token.IMPORT {
			return ""
		}
		for _, spec := range x.Specs {
			sp, ok := spec.(*ast.TypeSpec)
			if !ok {
				return name + " declares " + types.ExprString(spec.(*ast.ValueSpec).Names[0]) + why
			}
			if !slices.Contains([]string{"Message", "Said", "SpaceName"}, sp.Name.Name) {
				return name + " declares the type " + sp.Name.Name + why
			}
		}
	case *ast.FuncDecl:
		if x.Recv == nil || receiver(x.Recv.List[0].Type) != "Message" && receiver(x.Recv.List[0].Type) != "Said" {
			return name + " declares the function " + x.Name.Name + why
		}
	}
	return ""
}

// textWith: what is wrong with a call that says a text (saysText): its
// key isn't the name of a constant of the catalog (keys), by itself or
// with its package's name in front, or its values
// don't fit the key's text.
func textWith(s *source, keys map[types.Object]bool, call *ast.CallExpr, keyExpr ast.Expr, values []ast.Expr) []string {
	if call.Ellipsis.IsValid() {
		return []string{"its values are handed over as a slice: hand each over by itself, so that they can be held to the text."}
	}
	id, _ := ast.Unparen(keyExpr).(*ast.Ident)
	if sel, ok := ast.Unparen(keyExpr).(*ast.SelectorExpr); ok {
		// pkg.Key, a key of another package's catalog (tasksyntax.MsgSpaceMain):
		// the constant it names, whatever the package is called where it is
		// imported, held to keys as any other.
		if x, ok := sel.X.(*ast.Ident); ok {
			if _, ok := s.info.Uses[x].(*types.PkgName); ok {
				id = sel.Sel
			}
		}
	}
	var key *types.Const
	if id != nil {
		key, _ = s.info.Uses[id].(*types.Const)
	}
	if key == nil || !keys[key] {
		return []string{fmt.Sprintf("said with %s, which isn't the name of a message of the catalog. "+
			"Put the text in its area's messages file (messages_notes.go …) and say it by the constant's name: "+
			"refusal.Refuse(msgNoNote, slug), msgNoNote.With(slug).", types.ExprString(keyExpr))}
	}
	want, _ := verbs(constant.StringVal(key.Val()))
	if len(values) != len(want) {
		return []string{fmt.Sprintf("%s's text takes %d values, and the call hands over %d: one for each %%s, %%q and %%d of the text, in their order.",
			key.Name(), len(want), len(values))}
	}
	var wrong []string
	for i, v := range values {
		if typ := s.info.Types[v].Type; !fits(want[i], typ) {
			wrong = append(wrong, fmt.Sprintf("%s's %%%c is handed %s, of type %s: %%d takes an integer, "+
				"%%s and %%q a string, an error or a Stringer.", key.Name(), want[i], types.ExprString(v), typ))
		}
	}
	return wrong
}

// calleeName: the name call calls, f in f(…), F in x.F(…); nil for a call
// of anything else (a function literal, an index).
func calleeName(call *ast.CallExpr) *ast.Ident {
	switch f := ast.Unparen(call.Fun).(type) {
	case *ast.Ident:
		return f
	case *ast.SelectorExpr:
		return f.Sel
	}
	return nil
}

// verbs: the verbs of a text in their order (s, q or d; %% is none), and
// the first other one, "" when there is none.
func verbs(text string) (verbs []byte, bad string) {
	for i := 0; i < len(text); i++ {
		if text[i] != '%' {
			continue
		}
		if i+1 == len(text) {
			return verbs, "a % at its end"
		}
		i++
		switch text[i] {
		case 's', 'q', 'd':
			verbs = append(verbs, text[i])
		case '%':
		default:
			return verbs, fmt.Sprintf("%%%c", text[i])
		}
	}
	return verbs, ""
}

// fits: a value of type typ is one the verb takes.
func fits(verb byte, typ types.Type) bool {
	if typ == nil {
		return false
	}
	basic, _ := typ.Underlying().(*types.Basic)
	if verb == 'd' {
		return basic != nil && basic.Info()&types.IsInteger != 0
	}
	if basic != nil && basic.Info()&types.IsString != 0 {
		return true
	}
	errorType := types.Universe.Lookup("error").Type()
	str := types.NewSignatureType(nil, nil, nil, nil, types.NewTuple(types.NewVar(token.NoPos, nil, "", types.Typ[types.String])), false)
	stringer := types.NewInterfaceType([]*types.Func{types.NewFunc(token.NoPos, nil, "String", str)}, nil).Complete()
	return types.Implements(typ, errorType.Underlying().(*types.Interface)) || types.Implements(typ, stringer)
}

// heldFolders: the folders of the code the guards hold, by their paths from
// go/: package main, the wiki, its content and what content rests on (shared), search, news, spaces and store, the tools, the web, place,
// people, the task syntax (tasksyntax: who manages a list, and what is in My tasks, are
// asked there), the task logic (tasklogic: who is told what of a task,
// what is given to others, which an asker's name decides), history (what a
// commit's reader is told of it), the pages' files (pagefiles: a page is
// written there, WriteText, and its path is checked, ResolvePath,
// RelInside), and adopt's pure parts (adopt:
// what of a folder becomes whose).
var heldFolders = []string{".", "internal/adopt", "internal/wiki", "internal/content", "internal/shared", "internal/pages", "internal/tasks", "internal/search", "internal/news", "internal/spaces", "internal/store", "internal/access", "internal/mcp", "internal/web", "internal/place", "internal/people", "internal/tasksyntax",
	"internal/tasklogic", "internal/history", "internal/pagefiles"}

// packageFiles: the source's files of the folders held (heldFolders), the
// code the guards hold, each by its path from go/ (main.go,
// internal/pages/pages.go); not those of the rest of go/internal/.
func packageFiles(s *source) map[string]*ast.File {
	files := map[string]*ast.File{}
	for name, f := range s.files {
		if slices.Contains(heldFolders, path.Dir(name)) {
			files[name] = f
		}
	}
	return files
}

// namedWikiXAbove: the names the files of the web, the tools (mcp) and
// main, their tests and the guards too, write as wiki.X (the package, not a local of that
// name). For the guards that hold what the wiki forwards to the layers
// above (the catalog's forwards) to what they read.
func namedWikiXAbove(t *testing.T) map[string]bool {
	t.Helper()
	fset := token.NewFileSet()
	mains, _ := globGo("*.go")
	guards, _ := globGo("guards/*.go")
	web, _ := globGo("internal/web/*.go")
	mcp, _ := globGo("internal/mcp/*.go")
	if len(mains) == 0 || len(guards) == 0 || len(web) == 0 || len(mcp) == 0 {
		t.Fatal("no files in go/, guards, internal/web or internal/mcp: the guard would pass whatever the wiki forwards")
	}
	used := map[string]bool{}
	for _, name := range slices.Concat(mains, guards, web, mcp) {
		g, err := parseGo(fset, name, 0)
		if err != nil {
			t.Fatal(err)
		}
		local := ""
		for _, im := range g.Imports {
			if path, _ := strconv.Unquote(im.Path.Value); path == "zonewiki/internal/wiki" {
				local = "wiki"
				if im.Name != nil {
					local = im.Name.Name
				}
			}
		}
		ast.Inspect(g, func(n ast.Node) bool {
			if sel, ok := n.(*ast.SelectorExpr); ok && local != "" {
				if x, ok := sel.X.(*ast.Ident); ok && x.Name == local && x.Obj == nil { // the package, not a local of that name (go/parser resolves locals, not imports)
					used[sel.Sel.Name] = true
				}
			}
			return true
		})
	}
	if len(used) == 0 {
		t.Fatal("no file of the web, the tools or main names wiki.X: the guard would pass whatever the wiki forwards")
	}
	return used
}
