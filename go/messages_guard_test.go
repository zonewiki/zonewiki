package main

import (
	"fmt"
	"go/ast"
	"go/constant"
	"go/token"
	"go/types"
	"os"
	"path"
	"sort"
	"strings"
	"testing"
)

// The texts an operation refuses with are a catalog (messages.go): an
// operation refuses with a key and its values, refuse(msgNoNote, slug), and
// the sentence is the key's text. Two guards hold the code to it, in the
// package's source but its tests.
//
// TestRefuseTextOnlyGetsRarer: refuseText and refuseTextAs hand over a
// sentence made at the call, as every refusal did before the catalog.
// Their calls are counted per file and compared with refuseTexts: one more
// fails, and so does one fewer until the number is lowered, so the list
// only gets shorter.
//
// TestMessagesAreTheCatalogs: the catalog is the messages*.go files, and a
// key handed to refuse or refuseAs is one of its constants with values
// that fit its text. The compiler lets a string literal through where a
// key is wanted (refuse("Choose a page") compiles: an untyped constant
// becomes a message), and lets any values through; this guard doesn't.
//
// Not seen: refuse or refuseAs called through a function value
// (f := refuse), and a key or values handed to them through a slice
// (refuse(key, values...)), which the catalog guard refuses as well.

// refuseTexts: today's calls of refuseText and refuseTextAs, per file.
var refuseTexts = map[string]int{
	"access.go":     5,
	"gitstore.go":   1,
	"groups.go":     3,
	"pageops.go":    6,
	"pages.go":      1,
	"quicknotes.go": 1,
	"signup.go":     1,
	"tasklists.go":  3,
	"tasks.go":      4,
}

// TestRefuseTextOnlyGetsRarer: the calls of refuseText and refuseTextAs in
// each file are as many as refuseTexts says.
func TestRefuseTextOnlyGetsRarer(t *testing.T) {
	s, _ := readTypedSource(t)
	found := map[string]int{}
	for name, f := range packageFiles(s) {
		ast.Inspect(f, func(n ast.Node) bool {
			if call, ok := n.(*ast.CallExpr); ok && s.calls(call, "refuseText", "refuseTextAs") {
				found[name]++
			}
			return true
		})
	}
	if os.Getenv("ZONE_GUARD_LIST") != "" {
		t.Log("\n" + listed(found, func(name string) string { return fmt.Sprintf("%q: %d,", name, found[name]) }))
	}
	for _, name := range sortedKeys(found) {
		if n, today := found[name], refuseTexts[name]; n > today {
			t.Errorf("%s: %d calls of refuseText or refuseTextAs, where refuseTexts has %d: one that is new.\n"+
				"Put the text in the area's messages file (messages_notes.go …) as a message constant, "+
				"and refuse with its name and values: refuse(msgNoNote, slug), refuseAs(kind, msgNoNote, slug).", name, n, today)
		}
	}
	for _, name := range sortedKeys(refuseTexts) {
		if n, today := found[name], refuseTexts[name]; n < today {
			fix := fmt.Sprintf("lower the number: %q: %d,", name, n)
			if n == 0 {
				fix = "take the entry out."
			}
			t.Errorf("%s: listed in refuseTexts with %d, and the source has %d calls of refuseText or refuseTextAs now. "+
				"The list only gets shorter: %s", name, today, n, fix)
		}
	}
}

// TestMessagesAreTheCatalogs: a message constant is declared in a
// messages*.go file, and such a file declares nothing else (messages.go
// also the type message and its methods); every key handed to refuse or
// refuseAs is the name of one, with as many values as its text has verbs,
// each of the verb's kind (%d an integer; %s and %q a string, an error or a
// Stringer); a text has no other verb, isn't empty, is used, and is no
// other key's text.
func TestMessagesAreTheCatalogs(t *testing.T) {
	s, _ := readTypedSource(t)
	tn, ok := s.pkg.Scope().Lookup("message").(*types.TypeName)
	if !ok || s.function("refuse") == nil || s.function("refuseAs") == nil {
		t.Fatal("the type message, refuse or refuseAs isn't there: the guard would pass whatever the source says")
	}
	msg := tn.Type()
	keys := map[types.Object]bool{}
	for name, f := range packageFiles(s) {
		for _, d := range f.Decls {
			if what := catalogDecl(s, msg, name, d, keys); what != "" {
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
	byText := map[string][]string{}
	for key := range keys {
		text := constant.StringVal(key.(*types.Const).Val())
		byText[text] = append(byText[text], key.Name())
	}
	for _, text := range sortedKeys(byText) {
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
		case bad != "":
			t.Errorf("%s: %s has %s, a verb a text doesn't use. A text has %%s (a string, an error or a Stringer), "+
				"%%q (a string, quoted), %%d (an integer) and %%%% (a percent sign), nothing else.", s.fset.Position(key.Pos()), key.Name(), bad)
		case !used[key]:
			t.Errorf("%s: %s is used nowhere: take it out.", s.fset.Position(key.Pos()), key.Name())
		}
	}
	for _, f := range packageFiles(s) {
		ast.Inspect(f, func(n ast.Node) bool {
			if call, ok := n.(*ast.CallExpr); ok && s.calls(call, "refuse", "refuseAs") {
				for _, what := range refusesWith(s, keys, call) {
					t.Errorf("%s: %s", s.fset.Position(call.Pos()), what)
				}
			}
			return true
		})
	}
}

// catalogDecl: what is wrong with the declaration d in the file name, ""
// when nothing is: in a messages*.go file only constants of type message
// (msg), and in messages.go also the type and its methods. The constants
// of the catalog are added to keys.
func catalogDecl(s *source, msg types.Type, name string, d ast.Decl, keys map[types.Object]bool) string {
	if ok, _ := path.Match("messages*.go", name); !ok {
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
				if name != "messages.go" || sp.Name.Name != "message" {
					return name + " declares the type " + sp.Name.Name + ": a messages file holds message constants alone."
				}
			case *ast.ValueSpec:
				for _, id := range sp.Names {
					c, ok := s.info.Defs[id].(*types.Const)
					if !ok || !types.Identical(c.Type(), msg) {
						return name + " declares " + id.Name + ", which isn't a message constant: a messages file holds message constants alone."
					}
					keys[c] = true
				}
			}
		}
	case *ast.FuncDecl:
		if name != "messages.go" || x.Recv == nil || receiver(x.Recv.List[0].Type) != "message" {
			return name + " declares the function " + x.Name.Name + ": a messages file holds message constants alone " +
				"(messages.go also the type message and its methods)."
		}
	}
	return ""
}

// refusesWith: what is wrong with a call of refuse or refuseAs: its key
// isn't the name of a constant of the catalog (keys), or its values don't
// fit the key's text.
func refusesWith(s *source, keys map[types.Object]bool, call *ast.CallExpr) []string {
	args := call.Args
	if s.calls(call, "refuseAs") && len(args) > 0 {
		args = args[1:]
	}
	if call.Ellipsis.IsValid() {
		return []string{"its values are handed over as a slice: hand each over by itself, so that they can be held to the text."}
	}
	id, _ := ast.Unparen(args[0]).(*ast.Ident)
	var key *types.Const
	if id != nil {
		key, _ = s.info.Uses[id].(*types.Const)
	}
	if key == nil || !keys[key] {
		return []string{fmt.Sprintf("refused with %s, which isn't the name of a message of the catalog. "+
			"Put the text in its area's messages file (messages_notes.go …) and refuse with the constant's name.", types.ExprString(args[0]))}
	}
	want, _ := verbs(constant.StringVal(key.Val()))
	values := args[1:]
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

// calls: call calls one of the package's functions names.
func (s *source) calls(call *ast.CallExpr, names ...string) bool {
	return s.named(ast.Unparen(call.Fun), names...)
}

// packageFiles: the source's files of the package itself, not of
// go/internal/, by their names.
func packageFiles(s *source) map[string]*ast.File {
	files := map[string]*ast.File{}
	for name, f := range s.files {
		if !strings.Contains(name, "/") {
			files[name] = f
		}
	}
	return files
}
