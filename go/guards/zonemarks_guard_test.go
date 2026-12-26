package guards

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"maps"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// A mark is a comment //zone:WORD … in the doc comment of a declaration, by
// which a guard knows it as an exception, so that it moves with the code:
// //zone:complex (structure_guard_test.go) and //zone:door, which says who
// outside a layer may name what it declares:
//
//	//zone:door                 every door
//	//zone:door main wikitest   only those (the words: the rule's grants)
//
// An exported name without a mark is closed to the doors. Only a layer with a
// row in doorsRules has door marks.

// zoneMark: a comment that is a mark, or is meant as one: its word (complex,
// door), and the comment, whose form the word's guard checks.
type zoneMark struct {
	word string
	*ast.Comment
}

// zoneMarks: the marks in groups (nil for a declaration without a doc
// comment), those of one of words, or all if none is given.
func zoneMarks(groups []*ast.CommentGroup, words ...string) []zoneMark {
	var marks []zoneMark
	for _, group := range groups {
		if group == nil {
			continue
		}
		for _, c := range group.List {
			said, ok := strings.CutPrefix(strings.TrimLeft(c.Text, "/* \t\n"), "zone:")
			if !ok {
				continue
			}
			word := said
			if end := strings.IndexAny(said, " \t\n"); end >= 0 {
				word = said[:end]
			}
			if len(words) == 0 || slices.Contains(words, word) {
				marks = append(marks, zoneMark{word, c})
			}
		}
	}
	return marks
}

// TestEveryZoneMarkIsRead: each mark in the code has a word a guard reads,
// in a folder where it reads it: a mark that was misspelled, or a door's in
// a package without a row in doorsRules, or one in a test file, would say
// something no guard holds. The guards' own files are left out: their
// comments show marks.
func TestEveryZoneMarkIsRead(t *testing.T) {
	fset := token.NewFileSet()
	files := readGoFiles(t, fset, func(p string) bool { return path.Dir(p) != "guards" })
	for _, name := range slices.Sorted(maps.Keys(files)) {
		for _, fault := range unreadMarks(fset, name, files[name]) {
			t.Error(fault)
		}
	}
}

// unreadMarks: TestEveryZoneMarkIsRead for one file, by its path from go/.
func unreadMarks(fset *token.FileSet, name string, f *ast.File) []string {
	var faults []string
	for _, m := range zoneMarks(f.Comments) {
		at := fset.Position(m.Pos())
		if strings.HasSuffix(name, "_test.go") {
			faults = append(faults, fmt.Sprintf("%s: %s: a test file's marks aren't read: delete it.", at, m.Text))
			continue
		}
		switch m.word {
		case "complex":
		case "door":
			if !slices.ContainsFunc(doorsRules, func(r doorsRule) bool { return r.dir == path.Dir(name) }) {
				faults = append(faults, fmt.Sprintf("%s: %s: this package is no layer whose marks are read (doorsRules): delete the mark.", at, m.Text))
			}
		default:
			faults = append(faults, fmt.Sprintf("%s: %q is a mark no guard reads: the words are zone:complex and zone:door.", at, m.Text))
		}
	}
	return faults
}

// fromMarks: the rule with the names its package's marks open: on
// forDoors those of a mark without a word, on each grant those whose mark
// has its word (its list), on the member grants as "Store.Cfg", a member's
// without a word on forDoors as "Grant.User"; and what is wrong with the
// marks, which opens nothing.
func (rule doorsRule) fromMarks(t *testing.T) (doorsRule, []string) {
	t.Helper()
	names, err := globGo(filepath.Join(rule.dir, "*.go"))
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	var files []*ast.File
	for _, name := range names {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		f, err := parseGo(fset, name, parser.ParseComments)
		if err != nil {
			t.Fatal(err)
		}
		files = append(files, f)
	}
	return rule.markedIn(fset, files)
}

// markedIn: fromMarks over the package's files, whatever system they are
// for. A name declared for several systems has the same mark in each.
func (rule doorsRule) markedIn(fset *token.FileSet, files []*ast.File) (doorsRule, []string) {
	var faults []string
	fault := func(at token.Pos, format string, args ...any) {
		faults = append(faults, fset.Position(at).String()+": "+fmt.Sprintf(format, args...))
	}
	words := map[string][]string{} // a name declared: its mark's words, nil without a (valid) mark
	for _, f := range files {
		astray := zoneMarks(f.Comments, "door")
		for _, d := range doorsDeclared(f, rule.members) {
			own := zoneMarks([]*ast.CommentGroup{d.doc}, "door")
			astray = slices.DeleteFunc(astray, func(m zoneMark) bool { return slices.Contains(own, m) })
			var said []string
			if len(own) > 1 {
				fault(own[1].Pos(), "%s has two marks: make them one.", d.name)
			} else if len(own) == 1 {
				var wrong string
				if said, wrong = rule.markWords(own[0].Text, d.member); wrong != "" {
					fault(own[0].Pos(), "%s: %s: %s", d.name, own[0].Text, wrong)
				} else if d.unsaid() {
					fault(own[0].Pos(), "%s has a mark and no doc comment beyond its name: say what it is, and why it is open.", d.name)
					said = nil
				}
			}
			if before, ok := words[d.name]; ok && !slices.Equal(before, said) {
				fault(d.at, "%s is declared for another system too, with another mark or none: give each the same.", d.name)
				said = nil
			}
			words[d.name] = said
		}
		where := "one exported function, type, constant or variable"
		if len(rule.members) > 0 {
			where += ", or one field or method of " + strings.Join(rule.members, ", ")
		}
		for _, m := range astray {
			fault(m.Pos(), "%s stands in the doc comment of no name a door could use: put it right above %s, or delete it.", m.Text, where)
		}
	}
	return rule.opened(words), faults
}

// everyDoor: what markWords says for a mark without a word.
const everyDoor = "*"

// opened: the rule with each name of words on the grants its words name.
func (rule doorsRule) opened(words map[string][]string) doorsRule {
	named := func(word string, member bool) []string {
		var names []string
		for _, name := range slices.Sorted(maps.Keys(words)) {
			if strings.Contains(name, ".") == member && slices.Contains(words[name], word) {
				names = append(names, name)
			}
		}
		return names
	}
	fill := func(grants []doorsGrant, member bool) []doorsGrant {
		grants = slices.Clone(grants)
		for i := range grants {
			grants[i].names = named(grants[i].list, member)
			grants[i].list = "//zone:door " + grants[i].list
		}
		return grants
	}
	rule.forDoors = slices.Concat(named(everyDoor, false), named(everyDoor, true))
	rule.grants, rule.memberGrants = fill(rule.grants, false), fill(rule.memberGrants, true)
	return rule
}

// markWords: the words of a door mark, everyDoor for none, or what is wrong
// with it. A member's has to have one where the rule has words for members
// (Store's), and has none where it has not (access's).
func (rule doorsRule) markWords(mark string, member bool) (words []string, wrong string) {
	grants := rule.grants
	if member {
		grants = rule.memberGrants
	}
	known := doorsWords(grants)
	words = strings.Fields(strings.TrimLeft(mark, "/* \t\n"))[1:]
	for i, word := range words {
		if !slices.Contains(known, word) {
			return nil, fmt.Sprintf("%q is no word it may have here (%s).", word, doorsWordsSaid(grants))
		}
		if slices.Contains(words[:i], word) {
			return nil, fmt.Sprintf("it has %q twice.", word)
		}
		if folder, ok := strings.CutSuffix(word, "_test"); ok && slices.Contains(words, folder) {
			return nil, fmt.Sprintf("%q opens it to those tests already: delete %q.", folder, word)
		}
	}
	switch {
	case mark != strings.Join(append([]string{"//zone:door"}, words...), " "):
		return nil, "it isn't of the form //zone:door or //zone:door main wikitest."
	case len(words) > 0:
		return words, ""
	case member && len(grants) > 0:
		return nil, "a field or method isn't opened to every door: name who uses it (" + strings.Join(known, ", ") + ")."
	}
	return []string{everyDoor}, ""
}

// doorsWords: the words of a rule's grants.
func doorsWords(grants []doorsGrant) []string {
	var words []string
	for _, g := range grants {
		words = append(words, g.list)
	}
	return words
}

// doorsWordsSaid: doorsWords for a message, read from the marks or not.
func doorsWordsSaid(grants []doorsGrant) string {
	if len(grants) == 0 {
		return "none, so only //zone:door alone"
	}
	return strings.ReplaceAll(strings.Join(doorsWords(grants), ", "), "//zone:door ", "")
}

// doorsName: an exported name a door could use, as a file declares it.
type doorsName struct {
	name   string // "Config"; a member's with its type, "Store.Cfg"
	member bool
	at     token.Pos
	doc    *ast.CommentGroup
}

// unsaid: the name's doc comment, its marks aside, says nothing but the name.
func (d doorsName) unsaid() bool {
	name := d.name[strings.LastIndex(d.name, ".")+1:]
	return strings.Trim(strings.TrimPrefix(strings.TrimSpace(d.doc.Text()), name), " :.\n") == ""
}

// doorsDeclared: the exported names f declares at its top, and the exported
// fields and methods of its types on members (Store), each with its doc
// comment; not several names of one line, which would share one. A member
// is its type's that declares it: one promoted from an embedded type is
// marked there, and so opened on both (membersOf).
func doorsDeclared(f *ast.File, members []string) []doorsName {
	var names []doorsName
	add := func(of string, doc *ast.CommentGroup, ids ...*ast.Ident) {
		if len(ids) == 1 && ids[0].IsExported() {
			names = append(names, doorsName{of + ids[0].Name, of != "", ids[0].Pos(), doc})
		}
	}
	for _, d := range f.Decls {
		switch d := d.(type) {
		case *ast.FuncDecl:
			if d.Recv == nil {
				add("", d.Doc, d.Name)
			} else if of := receiver(d.Recv.List[0].Type); slices.Contains(members, of) {
				add(of+".", d.Doc, d.Name)
			}
		case *ast.GenDecl:
			for _, spec := range d.Specs {
				switch spec := spec.(type) {
				case *ast.ValueSpec:
					add("", doorsSpecDoc(d, spec.Doc), spec.Names...)
				case *ast.TypeSpec:
					add("", doorsSpecDoc(d, spec.Doc), spec.Name)
					if st, ok := spec.Type.(*ast.StructType); ok && slices.Contains(members, spec.Name.Name) {
						for _, field := range st.Fields.List {
							add(spec.Name.Name+".", field.Doc, doorsFieldNames(field)...)
						}
					}
				}
			}
		}
	}
	return names
}

// doorsFieldNames: the names of the fields a line of a struct declares, an
// embedded one's its type's.
func doorsFieldNames(field *ast.Field) []*ast.Ident {
	typ := field.Type
	if star, ok := typ.(*ast.StarExpr); ok {
		typ = star.X
	}
	if sel, ok := typ.(*ast.SelectorExpr); ok {
		typ = sel.Sel
	}
	if id, ok := typ.(*ast.Ident); ok && len(field.Names) == 0 {
		return []*ast.Ident{id}
	}
	return field.Names
}

// doorsSpecDoc: the doc comment of a declaration in d: its own in a group
// in parentheses, whose comment is no one name's, else d's.
func doorsSpecDoc(d *ast.GenDecl, own *ast.CommentGroup) *ast.CommentGroup {
	if d.Lparen.IsValid() {
		return own
	}
	return d.Doc
}

// TestTheMarksSayWhatTheyOpen: what a mark opens, and each fault of one,
// which opens nothing: under a rule with words, as the store's, and one
// with none and members of several types, as access's.
func TestTheMarksSayWhatTheyOpen(t *testing.T) {
	const astray = "stands in the doc comment of no name a door could use"
	checkMarks(t, doorsRule{dir: "internal/store", members: []string{"Store"}, grants: storeGrants, memberGrants: storeMemberGrants}, []marksCase{
		{"none", "func F() {}\n", "", ""},
		{"every door", "// F: x.\n//\n//zone:door\nfunc F() {}\n", "F *", ""},
		{"some", "// F: x.\n//\n//zone:door main wikitest\nfunc F() {}\n", "F main, F wikitest", ""},
		{"a type, and in a group", "// T: x.\n//\n//zone:door\ntype T int\n\nconst (\n\t// A: x.\n\t//\n\t//zone:door adopt\n\tA = 1 // a\n\tB = 2\n)\n", "A adopt, T *", ""},
		{"members", "type Store struct {\n\t// Cfg: x.\n\t//\n\t//zone:door web\n\tCfg int\n}\n\n// M: x.\n//\n//zone:door mcp\nfunc (s *Store) M() {}\n", "Store.Cfg web, Store.M mcp", ""},
		{"beside a mark on complexity", "// F: x.\n//\n//zone:complex 19\n//zone:door\nfunc F() {}\n", "F *", ""},
		{"without a doc comment", "//zone:complex 19\n//zone:door\nfunc F() {}\n", "", "x.go:4:1: F has a mark and no doc comment"},
		{"a doc comment that is the name", "// F:\n//\n//zone:door\nfunc F() {}\n", "", "x.go:5:1: F has a mark and no doc comment"},
		{"a folder and its tests", "// F: x.\n//\n//zone:door main main_test\nfunc F() {}\n", "", `"main" opens it to those tests already`},
		{"an unknown word", "//zone:door main wikitests\nfunc F() {}\n", "", `x.go:3:1: F: //zone:door main wikitests: "wikitests" is no word`},
		{"a member's word at the top", "//zone:door web\nfunc F() {}\n", "", `"web" is no word it may have here`},
		{"a word twice", "//zone:door main main\nfunc F() {}\n", "", `it has "main" twice`},
		{"a member for every door", "//zone:door\nfunc (s *Store) M() {}\n", "", "isn't opened to every door"},
		{"a space before it", "// zone:door\nfunc F() {}\n", "", "isn't of the form"},
		{"two spaces", "//zone:door  main\nfunc F() {}\n", "", "isn't of the form"},
		{"two marks", "//zone:door\n//zone:door main\nfunc F() {}\n", "", "x.go:4:1: F has two marks"},
		{"an unexported name", "//zone:door\nfunc f() {}\n", "", "x.go:3:1: //zone:door " + astray},
		{"another type's method", "//zone:door web\nfunc (s T) M() {}\n", "", astray},
		{"a group's comment", "//zone:door\nconst (\n\tA = 1\n)\n", "", astray},
		{"several names", "//zone:door\nconst A, B = 1, 2\n", "", astray},
		{"apart from its name", "//zone:door\n\nfunc F() {}\n", "", astray},
		{"behind its name", "const A = 1 //zone:door\n", "", astray},
		{"a misspelled mark", "//zone:doors\nfunc F() {}\n", "", `"//zone:doors" is a mark no guard reads`},
		{"another system's without it", "// F: x.\n//\n//zone:door\nfunc F() {}\n---func F() {}\n", "", "F is declared for another system too"},
		{"another system's the same", "// F: x.\n//\n//zone:door\nfunc F() {}\n---// F: x.\n//\n//zone:door\nfunc F() {}\n", "F *", ""},
	})
	checkMarks(t, doorsRule{dir: "internal/access", members: []string{"Grant", "Less"}}, []marksCase{
		{"members of two types", "type Grant struct {\n\t// Less: x.\n\t//\n\t//zone:door\n\tLess\n\tID int\n}\n\n// Same: x.\n//\n//zone:door\nfunc (l *Less) Same() {}\n",
			"Grant.Less *, Less.Same *", ""},
		{"an embedded type of another package", "type Grant struct {\n\t// Store: x.\n\t//\n\t//zone:door\n\t*store.Store\n}\n", "Grant.Store *", ""},
		{"a word where there is none", "// M: x.\n//\n//zone:door web\nfunc (g Grant) M() {}\n", "", `"web" is no word it may have here (none, so only //zone:door alone)`},
		{"fields of one line", "type Less struct {\n\t// A, B: x.\n\t//\n\t//zone:door\n\tA, B int\n}\n", "", astray + ": put it right above one exported function, type, constant or variable, or one field or method of Grant, Less"},
		{"a member of a type not on members", "// M: x.\n//\n//zone:door\nfunc (g grant) M() {}\n", "", astray},
	})
	f, err := parser.ParseFile(token.NewFileSet(), "x.go", "package x\n\n//zone:door\nfunc F() {}\n", parser.ParseComments)
	if err != nil {
		t.Fatal(err)
	}
	if got := unreadMarks(token.NewFileSet(), "internal/web/x.go", f); len(got) != 1 {
		t.Errorf("a door mark in a package with no rule: refused %q, want one fault", got)
	}
	if got := unreadMarks(token.NewFileSet(), "internal/store/x_test.go", f); len(got) != 1 {
		t.Errorf("a door mark in a test file: refused %q, want one fault", got)
	}
}

// marksCase: a source (files apart by "---"), the pairs it opens, and the
// one fault it is refused with ("" for none).
type marksCase struct{ name, src, opens, want string }

// checkMarks: each case read by rule.
func checkMarks(t *testing.T, rule doorsRule, cases []marksCase) {
	t.Helper()
	for _, c := range cases {
		fset := token.NewFileSet()
		var files []*ast.File
		var unread []string
		for _, src := range strings.Split(c.src, "---") {
			f, err := parser.ParseFile(fset, rule.dir+"/x.go", "package x\n\n"+src, parser.ParseComments)
			if err != nil {
				t.Fatal(err)
			}
			files, unread = append(files, f), append(unread, unreadMarks(fset, rule.dir+"/x.go", f)...)
		}
		read, faults := rule.markedIn(fset, files)
		if got := strings.Join(read.pairs(), ", "); got != c.opens {
			t.Errorf("%s: opens %q, want %q", c.name, got, c.opens)
		}
		faults = append(faults, unread...)
		if c.want == "" && len(faults) > 0 || c.want != "" && (len(faults) != 1 || !strings.Contains(faults[0], c.want)) {
			t.Errorf("%s: refused %q, want %q", c.name, faults, c.want)
		}
	}
}

// pairs: each name a rule opens with the word it is opened by (everyDoor
// for all), "Config *", sorted.
func (rule doorsRule) pairs() []string {
	var pairs []string
	for _, name := range rule.forDoors {
		pairs = append(pairs, name+" "+everyDoor)
	}
	for _, g := range slices.Concat(rule.grants, rule.memberGrants) {
		for _, name := range g.names {
			pairs = append(pairs, name+" "+strings.TrimPrefix(g.list, "//zone:door "))
		}
	}
	slices.Sort(pairs)
	return pairs
}
