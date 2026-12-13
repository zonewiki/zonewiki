package commitwords

import (
	"go/ast"
	"go/parser"
	"go/token"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// The guard that every commit subject Zonewiki writes is said with the
// table's words (commitwords.go). It reads the code, not what runs: what a
// writer gives the functions that take a commit message (subjectTakers)
// must be said, which is
//   - an entry's Say (commitwords.PageCreated.Say(slug), PageCreated.Say
//     in this package),
//   - a said value with what isn't text of its own after it (the suffix of
//     who wrote it through what: PageDeleted.Say(slug)+suffix),
//   - a call of a function that says one (subjectSayers, each of whose
//     returns is checked) or passes one on (subjectPassers: the argument
//     is checked),
//   - a variable of the function each of whose values is said, one of
//     the package said where it is made, a parameter of a function that
//     is itself a taker of it (a function that passes its parameter on to
//     a taker and isn't listed fails), or a field that holds a message
//     (subjectFields), each of whose keyed values and assignments in the
//     code is said.
//
// What it can't see: what a slot holds (PageUpdated.Say("Upload x") is
// said); a suffix that is text of its own made elsewhere and kept in a
// variable; a message carried in a map, a slice, a func value, a field
// not listed or a struct literal without its fields' names; a commit git
// is asked for directly (RunGit "commit": the first import's, the
// untrack's, both said with entries today); a ChangePageOp's action,
// which ChangePageOp's changePage puts before the page's name (subjectsLeft: its
// callers pass words of their own, "Update", "Append to", "Link to … on").

// subjectTakers: the functions that take a commit message, by name, and
// which of their arguments it is (several for a function that takes more).
var subjectTakers = map[string][]int{
	"GitCommit": {1},
	"landTasks": {1}, "landOrAlso": {1}, "landAlso": {1}, "ArchiveOldClosed": {1, 2}, "FileByListLocked": {1}, "FileMendedLocked": {1}, "CommitFilesLocked": {1}, "CommitLists": {1},
	"WriteBothLocked": {3}, "WriteBothCommitted": {3},
	"movePage": {5}, "MoveFolder": {3}, "MoveWithLinks": {4}, "landMove": {5}, "landTheirs": {2}, "landPlace": {2}, "landAppend": {4}, "MoveListTo": {3},
	"deletePlaceFolder": {3}, "RemovePlaceFolder": {2}, "placeRemoval": {2}, "moveFolderInto": {4, 5},
	"commitApart": {1}, "ReorderTasks": {3}, "DeleteTasksLocked": {2}, "ReplacePagesOp": {2},
	"WriteOpenLocked": {2}, "commitTasks": {1}, "CreateTask": {2}, "writeNewTaskLocked": {3}, "AddComment": {3},
	"DeleteTask": {2}, "TagTasks": {4}, "ReorderMine": {1}, "PositionMine": {3},
	"commitThere": {1}, "changeRegistry": {2}, "changeRegistryLocked": {2}, "landPage": {4},
	"landUndo": {2}, "undoWrittenAbove": {3},
}

// subjectLiterals: the types whose literals take a commit message, by
// name, and the field that holds it (store.Landing's, which Land takes:
// commitPaths' message before it). A literal of them that doesn't name
// its fields is refused, and so is a literal of a slice, an array or a map
// of them (its own literals leave their type out): their message goes
// unread. The field set after the literal (l.Message = …) must be said,
// whatever value's field it is.
// A field it names, read from a parameter of its type, holds a said
// message (w.Message of a PagesWrite, which WritePagesOp hands to Land:
// literalField).
var subjectLiterals = map[string]string{"Landing": "Message", "PagesWrite": "Message"}

// subjectsLeft: the functions that build a subject of words given them,
// which the guard doesn't read: ChangePageOp (through changePage, which
// ChangePagePointsOp shares) puts its action before the page's name, and
// their callers (the tests among them) give it words of their own.
var subjectsLeft = []string{"ChangePageOp", "changePage"}

// subjectSayers: functions that return a said subject; subjectPassers:
// those whose result is said when their argument at the index is (a
// message with the trailers or the suffix put on).
var (
	subjectSayers  = []string{"CommitMessage", "StatusMessage", "MovedMessage", "PageCreatedMessage", "Message", "arrivedOnTop"}
	subjectPassers = map[string]int{"WithTrailers": 0, "commitMsg": 0}
	subjectFields  = []string{"message"}
)

// guardedSources: the files of the packages that write commits, of the
// task logic and history (whose StatusMessage, MovedMessage, CommitMessage
// and WithTrailers say or pass on subjects the wiki commits), and of this
// one, parsed.
func guardedSources(t *testing.T) map[string]*ast.File {
	t.Helper()
	files := map[string]*ast.File{}
	for _, dir := range []string{".", "../wiki", "../spaces", "../content", "../store", "../access", "../web", "../mcp", "../taskfiles", "../tasklogic", "../history"} {
		names, err := filepath.Glob(filepath.Join(dir, "*.go"))
		if err != nil || len(names) == 0 {
			t.Fatalf("no Go files in %s (%v)", dir, err)
		}
		for _, name := range names {
			if strings.HasSuffix(name, "_test.go") {
				continue
			}
			src, err := os.ReadFile(name)
			if err != nil {
				t.Fatal(err)
			}
			f, err := parser.ParseFile(token.NewFileSet(), name, src, 0)
			if err != nil {
				t.Fatal(err)
			}
			files[name] = f
		}
	}
	return files
}

// tableEntries: the names of the entries commitwords.go makes.
func tableEntries(f *ast.File) map[string]bool {
	entries := map[string]bool{}
	for _, d := range f.Decls {
		g, ok := d.(*ast.GenDecl)
		if !ok || g.Tok != token.VAR {
			continue
		}
		for _, s := range g.Specs {
			vs := s.(*ast.ValueSpec)
			for i, v := range vs.Values {
				if callsName(v, "commitWords") {
					entries[vs.Names[i].Name] = true
				}
			}
		}
	}
	return entries
}

// callsName: n holds a call of the function name.
func callsName(n ast.Node, name string) bool {
	found := false
	ast.Inspect(n, func(n ast.Node) bool {
		if c, ok := n.(*ast.CallExpr); ok && calleeName(c) == name {
			found = true
		}
		return !found
	})
	return found
}

// calleeName: the name of the function c calls (x.f and f alike).
func calleeName(c *ast.CallExpr) string {
	switch f := c.Fun.(type) {
	case *ast.Ident:
		return f.Name
	case *ast.SelectorExpr:
		return f.Sel.Name
	}
	return ""
}

// subjectCheck: what the guard knows while it reads one function.
type subjectCheck struct {
	entries map[string]bool
	inTable bool // the function is of this package, which names an entry without commitwords.
	fn      *ast.FuncDecl
	seen    map[string]bool // variables being checked (a loop of assignments)
	words   map[string]bool // variables read as holding an entry, or not
	globals map[string]ast.Expr
}

// said: e is a said subject (the comment at the top).
func (c *subjectCheck) said(e ast.Expr) bool {
	switch e := e.(type) {
	case *ast.ParenExpr:
		return c.said(e.X)
	case nil:
		return false
	case *ast.BinaryExpr:
		return e.Op == token.ADD && c.said(e.X) && !holdsText(e.Y)
	case *ast.CallExpr:
		name := calleeName(e)
		if i, ok := subjectPassers[name]; ok {
			return len(e.Args) > i && c.said(e.Args[i])
		}
		if name == "Message" || name == "message" {
			return len(e.Args) == 0 // a method (undoPlan.Message()); with an argument, a conversion of raw words
		}
		return name == "Say" && c.isEntry(e.Fun.(*ast.SelectorExpr).X) || slices.Contains(subjectSayers, name)
	case *ast.SelectorExpr:
		if x, ok := e.X.(*ast.Ident); ok && x.Name == "content" {
			return c.said(e.Sel) // package content's variable, as the wiki names it (content.SpacesLinksMessage)
		}
		return slices.Contains(subjectFields, e.Sel.Name) || c.literalField(e)
	case *ast.Ident:
		return c.saidVariable(e.Name)
	}
	return false
}

// literalField: e reads the message field of a variable of a type
// subjectLiterals names (w.Message of WritePagesOp's w PagesWrite), whose
// literals are read where they are made: every declaration of the name in
// the function is a parameter or the receiver (or a closure's parameter) of that type (not a result,
// not a parameter of a func type written elsewhere), and nothing else binds
// or assigns it. Not seen: a value of the type made without a literal
// (json.Unmarshal, a conversion from a look-alike struct), or a literal
// at the package level (only function bodies are read). A field of the same name on another type says nothing.
func (c *subjectCheck) literalField(e *ast.SelectorExpr) bool {
	x, ok := e.X.(*ast.Ident)
	if !ok {
		return false
	}
	typed, other := 0, false
	named := func(id ast.Expr) bool { i, ok := id.(*ast.Ident); return ok && i.Name == x.Name }
	params := map[*ast.Field]bool{} // the function's own parameters and its closures'
	ast.Inspect(c.fn, func(n ast.Node) bool {
		var ft *ast.FuncType
		switch n := n.(type) {
		case *ast.FuncDecl:
			ft = n.Type
			if n.Recv != nil { // a method's receiver is read as a parameter (Landing.storage's l)
				for _, f := range n.Recv.List {
					params[f] = true
				}
			}
		case *ast.FuncLit:
			ft = n.Type
		}
		if ft != nil && ft.Params != nil {
			for _, f := range ft.Params.List {
				params[f] = true
			}
		}
		return true
	})
	ast.Inspect(c.fn, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.Field:
			if slices.ContainsFunc(n.Names, func(id *ast.Ident) bool { return named(id) }) {
				t := n.Type
				if star, ok := t.(*ast.StarExpr); ok {
					t = star.X
				}
				if params[n] && subjectLiterals[typeName(t)] == e.Sel.Name {
					typed++
				} else {
					other = true
				}
			}
		case *ast.AssignStmt:
			other = other || slices.ContainsFunc(n.Lhs, named) // := binds it anew, = fills it from anything
		case *ast.RangeStmt:
			other = other || n.Tok == token.DEFINE && (named(n.Key) || named(n.Value))
		case *ast.ValueSpec:
			other = other || slices.ContainsFunc(n.Names, func(id *ast.Ident) bool { return named(id) })
		}
		return true
	})
	return typed > 0 && !other
}

// valueAt: the value assigned to the i-th of lhs: the call whose first
// result it is (msg, err := commitMsg(…)), nil for one not told.
func valueAt[L any](lhs []L, rhs []ast.Expr, i int) ast.Expr {
	switch {
	case len(rhs) == len(lhs):
		return rhs[i]
	case len(rhs) == 1 && i == 0:
		return rhs[0]
	}
	return nil
}

// isEntry: x names an entry of the table (commitwords.PageCreated, or
// PageCreated in this package), or holds one: a parameter of type Word
// (made in commitwords.go alone), a variable each of whose values is an
// entry.
func (c *subjectCheck) isEntry(x ast.Expr) bool {
	switch x := x.(type) {
	case *ast.Ident:
		return c.inTable && c.entries[x.Name] || c.wordVariable(x.Name)
	case *ast.SelectorExpr:
		pkg, ok := x.X.(*ast.Ident)
		return ok && pkg.Name == "commitwords" && c.entries[x.Sel.Name]
	}
	return false
}

// wordVariable: name is a parameter of type Word in the function
// (or a closure in it), or a variable each of whose values is an entry.
func (c *subjectCheck) wordVariable(name string) bool {
	if known, ok := c.words[name]; ok {
		return known // false while it is being read: a loop of assignments
	}
	c.words[name] = false
	typed, values, ok := false, 0, true
	ast.Inspect(c.fn, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.Field:
			for _, id := range n.Names {
				if id.Name == name && c.isWordType(n.Type) {
					typed = true
				}
			}
		case *ast.AssignStmt:
			for i, l := range n.Lhs {
				if id, isId := l.(*ast.Ident); isId && id.Name == name {
					values++
					ok = ok && len(n.Rhs) == len(n.Lhs) && c.isEntry(n.Rhs[i])
				}
			}
		}
		return true
	})
	c.words[name] = typed || ok && values > 0
	return c.words[name]
}

// isWordType: t is the type Word (commitwords.Word, or Word in this
// package).
func (c *subjectCheck) isWordType(t ast.Expr) bool {
	switch t := t.(type) {
	case *ast.Ident:
		return c.inTable && t.Name == "Word"
	case *ast.SelectorExpr:
		pkg, ok := t.X.(*ast.Ident)
		return ok && pkg.Name == "commitwords" && t.Sel.Name == "Word"
	}
	return false
}

// holdsText: e has a string of its own in it.
func holdsText(e ast.Expr) bool {
	found := false
	ast.Inspect(e, func(n ast.Node) bool {
		if l, ok := n.(*ast.BasicLit); ok && (l.Kind == token.STRING || l.Kind == token.CHAR) {
			found = true
		}
		return !found
	})
	return found
}

// saidVariable: the variable name of the function is said: a parameter of
// a taker at the index of its message, or a local each of whose values is.
func (c *subjectCheck) saidVariable(name string) bool {
	if idx, ok := c.paramIndex(name); ok {
		return slices.Contains(subjectTakers[c.fn.Name.Name], idx)
	}
	if c.seen[name] {
		return true
	}
	c.seen[name] = true
	values := 0
	ok := true
	ast.Inspect(c.fn.Body, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.AssignStmt:
			for i, l := range n.Lhs {
				if id, isId := l.(*ast.Ident); isId && id.Name == name {
					values++
					if n.Tok == token.ADD_ASSIGN || !c.said(valueAt(n.Lhs, n.Rhs, i)) {
						ok = false
					}
				}
			}
		case *ast.ValueSpec:
			for i, id := range n.Names {
				if id.Name == name {
					values++
					if v := valueAt(n.Names, n.Values, i); v == nil || !c.said(v) {
						ok = false
					}
				}
			}
		}
		return true
	})
	if v, global := c.globals[name]; global && values == 0 {
		return c.said(v)
	}
	return ok && values > 0
}

// paramIndex: the index of the parameter name among the function's (its
// receiver not counted).
func (c *subjectCheck) paramIndex(name string) (int, bool) {
	i := 0
	for _, field := range c.fn.Type.Params.List {
		if len(field.Names) == 0 {
			i++
		}
		for _, id := range field.Names {
			if id.Name == name {
				return i, true
			}
			i++
		}
	}
	return 0, false
}

// unsaidSubjects: where in the files a commit message is not said, and
// where Say is called on what is not an entry.
func unsaidSubjects(files map[string]*ast.File, entries map[string]bool) []string {
	var bad []string
	globals := map[string]ast.Expr{}
	for _, f := range files {
		for _, d := range f.Decls {
			if g, ok := d.(*ast.GenDecl); ok && (g.Tok == token.VAR || g.Tok == token.CONST) {
				for _, s := range g.Specs {
					vs := s.(*ast.ValueSpec)
					for i, id := range vs.Names {
						globals[id.Name] = valueAt(vs.Names, vs.Values, i)
					}
				}
			}
		}
	}
	for _, name := range slices.Sorted(maps.Keys(files)) {
		for _, d := range files[name].Decls {
			fn, ok := d.(*ast.FuncDecl)
			if !ok || fn.Body == nil || slices.Contains(subjectsLeft, fn.Name.Name) {
				continue
			}
			c := &subjectCheck{entries: entries, inTable: files[name].Name.Name == "commitwords", fn: fn, seen: map[string]bool{}, words: map[string]bool{}, globals: globals}
			where := name + ": " + fn.Name.Name + ": "
			ast.Inspect(fn.Body, func(n ast.Node) bool {
				switch n := n.(type) {
				case *ast.CallExpr:
					callee := calleeName(n)
					for _, i := range subjectTakers[callee] {
						if i < len(n.Args) && !c.said(n.Args[i]) {
							bad = append(bad, where+callee+" is given a message not said with the table's words")
						}
					}
					if sel, ok := n.Fun.(*ast.SelectorExpr); ok && callee == "Say" && !c.isEntry(sel.X) {
						bad = append(bad, where+"Say on what is not an entry of the table")
					}
					if callee == "commitWords" && name != "commitwords.go" {
						bad = append(bad, where+"an entry made outside the table")
					}
				case *ast.ReturnStmt:
					if slices.Contains(subjectSayers, fn.Name.Name) && len(n.Results) > 0 && !c.said(n.Results[0]) {
						bad = append(bad, where+"returns a message not said with the table's words")
					}
				case *ast.CompositeLit:
					if _, ok := subjectLiterals[elemName(n.Type)]; ok {
						bad = append(bad, where+"a literal of "+elemName(n.Type)+"s, whose message goes unread: make each with its type")
					}
					if field, ok := subjectLiterals[typeName(n.Type)]; ok {
						for _, e := range n.Elts {
							kv, keyed := e.(*ast.KeyValueExpr)
							if !keyed {
								bad = append(bad, where+"a "+typeName(n.Type)+" without its fields' names")
								break
							} else if k, _ := kv.Key.(*ast.Ident); k != nil && k.Name == field && !c.said(kv.Value) {
								bad = append(bad, where+"a "+typeName(n.Type)+"'s message not said with the table's words")
							}
						}
					}
				case *ast.KeyValueExpr:
					if k, ok := n.Key.(*ast.Ident); ok && slices.Contains(subjectFields, k.Name) && !c.said(n.Value) {
						bad = append(bad, where+"a message field not said with the table's words")
					}
				case *ast.AssignStmt:
					for i, l := range n.Lhs {
						if s, ok := l.(*ast.SelectorExpr); ok && (slices.Contains(subjectFields, s.Sel.Name) || slices.Contains(slices.Collect(maps.Values(subjectLiterals)), s.Sel.Name)) &&
							(n.Tok != token.ASSIGN || !c.said(valueAt(n.Lhs, n.Rhs, i))) {
							bad = append(bad, where+"a message field set to what is not said with the table's words")
						}
					}
				}
				return true
			})
		}
	}
	return bad
}

// TestCommitSubjectsAreSaidWithTheTable: no code outside the table
// builds a commit subject of its own words (the comment at the top), and
// Say is called on the table's entries alone; every function
// subjectSayers, subjectPassers and subjectTakers name is declared in its
// folder of listedFolders, so that one moved or renamed fails rather than
// go unchecked.
func TestCommitSubjectsAreSaidWithTheTable(t *testing.T) {
	files := guardedSources(t)
	for _, bad := range unsaidSubjects(files, tableEntries(files["commitwords.go"])) {
		t.Error(bad)
	}
	listed := slices.Concat(subjectSayers, slices.Collect(maps.Keys(subjectPassers)), slices.Collect(maps.Keys(subjectTakers)),
		slices.Collect(maps.Keys(subjectLiterals)))
	for _, name := range listed {
		if dir := listedFolders[name]; dir == "" || !declaresFunc(files, dir, name) {
			t.Errorf("subjectSayers, subjectPassers, subjectTakers or subjectLiterals names %s, which no file of %q declares (listedFolders): "+
				"what it says, passes or takes goes unread. Say in listedFolders where it is now, and add that folder to "+
				"guardedSources; or take it off the list if it is gone.", name, dir)
		}
	}
	for name := range listedFolders {
		if !slices.Contains(listed, name) {
			t.Errorf("listedFolders names %s, which no list of sayers, passers or takers has: take it out", name)
		}
	}
}

// A conversion to said's Message type (or the wiki's message) around raw
// words says no subject, though it is a call named as a sayer is: only
// the methods, which take no argument, say one.
func TestCommitWordsGuardRefusesAMessageConversion(t *testing.T) {
	src := `package content
func (cn *Content) save(slug string, p undoPlan) {
	cn.GitCommit(author, saidpkg.Message("Saved "+slug), path)
	cn.GitCommit(author, message("Saved "+slug), path)
	cn.GitCommit(author, p.Message(), path)
}`
	f, err := parser.ParseFile(token.NewFileSet(), "plant.go", src, 0)
	if err != nil {
		t.Fatal(err)
	}
	files := guardedSources(t)
	bad := unsaidSubjects(map[string]*ast.File{"plant.go": f}, tableEntries(files["commitwords.go"]))
	if len(bad) != 2 {
		t.Errorf("the two conversions are to be refused and p.Message() taken; the guard says %q", bad)
	}
}

// listedFolders: the folder of guardedSources that declares each function
// of subjectSayers, subjectPassers and subjectTakers, so that one of the
// name declared elsewhere doesn't stand in for it.
var listedFolders = map[string]string{
	"CommitMessage": "../history", "StatusMessage": "../tasklogic", "MovedMessage": "../tasklogic",
	"PageCreatedMessage": ".", "Message": "../content", "arrivedOnTop": "../web",
	"WithTrailers": "../history", "commitMsg": "../mcp",
	"GitCommit": "../store", "Landing": "../store", "PagesWrite": "../content",
	"landTasks": "../taskfiles", "landOrAlso": "../taskfiles", "landAlso": "../taskfiles", "ArchiveOldClosed": "../taskfiles", "FileByListLocked": "../taskfiles", "FileMendedLocked": "../taskfiles", "CommitFilesLocked": "../taskfiles", "CommitLists": "../content",
	"WriteBothLocked": "../taskfiles", "WriteBothCommitted": "../taskfiles", "WriteOpenLocked": "../taskfiles",
	"movePage": "../content", "MoveFolder": "../content", "MoveWithLinks": "../content", "landMove": "../content", "landTheirs": "../content", "landPlace": "../content", "landAppend": "../content", "MoveListTo": "../content",
	"deletePlaceFolder": "../spaces", "RemovePlaceFolder": "../access", "placeRemoval": "../access", "moveFolderInto": "../spaces",
	"commitApart": "../content", "ReorderTasks": "../content", "DeleteTasksLocked": "../content", "ReplacePagesOp": "../content",
	"commitTasks": "../access", "CreateTask": "../content", "writeNewTaskLocked": "../content", "AddComment": "../content",
	"DeleteTask": "../content", "TagTasks": "../content", "ReorderMine": "../content", "PositionMine": "../content",
	"commitThere": "../content", "changeRegistry": "../content", "changeRegistryLocked": "../content", "landPage": "../content",
	"landUndo": "../content", "undoWrittenAbove": "../content",
}

// typeName: the name of a literal's type (Landing, store.Landing); "" for
// one of no name.
func typeName(e ast.Expr) string {
	switch e := e.(type) {
	case *ast.Ident:
		return e.Name
	case *ast.SelectorExpr:
		return e.Sel.Name
	}
	return ""
}

// elemName: the name of the type of what a slice's, an array's or a
// map's literal holds (Landing of []*store.Landing); "" for another.
func elemName(e ast.Expr) string {
	var el ast.Expr
	switch e := e.(type) {
	case *ast.ArrayType:
		el = e.Elt
	case *ast.MapType:
		el = e.Value
	default:
		return ""
	}
	if star, ok := el.(*ast.StarExpr); ok {
		el = star.X
	}
	return typeName(el)
}

// declaresFunc: a file of files in the folder dir declares a function or
// method called name, or a type of subjectLiterals.
func declaresFunc(files map[string]*ast.File, dir, name string) bool {
	for path, f := range files {
		if filepath.Dir(path) != filepath.Clean(dir) {
			continue
		}
		for _, d := range f.Decls {
			if fn, ok := d.(*ast.FuncDecl); ok && fn.Name.Name == name {
				return true
			}
			if g, ok := d.(*ast.GenDecl); ok && g.Tok == token.TYPE && slices.ContainsFunc(g.Specs, func(s ast.Spec) bool {
				return s.(*ast.TypeSpec).Name.Name == name && subjectLiterals[name] != ""
			}) {
				return true
			}
		}
	}
	return false
}

// A Landing's message is read as a taker's is: raw words, and a literal
// without its fields' names, are refused; a said message is taken.
func TestCommitWordsGuardReadsALanding(t *testing.T) {
	src := `package content
func (cn *Content) save(slug string, paths []string) {
	cn.Land(store.Landing{User: author, Message: "Saved " + slug, Paths: paths})
	cn.Land(store.Landing{author, commitwords.PageCreated.Say(slug), paths, false})
	cn.Land(store.Landing{User: author, Message: commitwords.PageCreated.Say(slug), Paths: paths})
}`
	f, err := parser.ParseFile(token.NewFileSet(), "plant.go", src, 0)
	if err != nil {
		t.Fatal(err)
	}
	files := guardedSources(t)
	bad := unsaidSubjects(map[string]*ast.File{"plant.go": f}, tableEntries(files["commitwords.go"]))
	if len(bad) != 2 {
		t.Errorf("the raw message and the unkeyed literal are to be refused, the said one taken; the guard says %q", bad)
	}
}

// A Landing's message set after its literal is read as the literal's is,
// and a literal of Landings, whose own literals leave their type out, is
// refused: the guard reads no types, so it can't tell those are Landings.
func TestCommitWordsGuardReadsALandingsShapes(t *testing.T) {
	src := `package content
func (cn *Content) save(slug string, l store.Landing) {
	l.Message = "Saved " + slug
	l.Message = commitwords.PageCreated.Say(slug)
	ls := []store.Landing{{Message: commitwords.PageCreated.Say(slug)}}
	ps := map[string]*Landing{"a": {Message: "Saved"}}
}`
	f, err := parser.ParseFile(token.NewFileSet(), "plant.go", src, 0)
	if err != nil {
		t.Fatal(err)
	}
	files := guardedSources(t)
	bad := unsaidSubjects(map[string]*ast.File{"plant.go": f}, tableEntries(files["commitwords.go"]))
	if len(bad) != 3 {
		t.Errorf("the raw message set and the two literals of Landings are to be refused, the said one set taken; the guard says %q", bad)
	}
}

// A Message field is said only where its value is of a type
// subjectLiterals names (WritePagesOp's w PagesWrite, whose literals are
// read where they are made): another struct's Message carries raw words
// to git unread.
func TestCommitWordsGuardRefusesAMessageOfAnotherType(t *testing.T) {
	src := `package content
type plantIn struct{ Message string }
func (cn *Content) PlantC2(user access.Asker, in plantIn, paths []string) error {
	_, err := cn.Land(store.Landing{User: user.Name, Message: in.Message, Paths: paths})
	cn.GitCommit(user.Name, in.Message, paths...)
	return err
}
func (cn *Content) WritePagesOp(user access.Asker, w PagesWrite) (kept int, err error) {
	_, err = cn.Land(store.Landing{User: user.Name, Message: w.Message})
	return 0, err
}
func (cn *Content) shadowed(user access.Asker, w PagesWrite) {
	func(w plantIn) { cn.GitCommit(user.Name, w.Message) }(plantIn{})
}`
	f, err := parser.ParseFile(token.NewFileSet(), "plant.go", src, 0)
	if err != nil {
		t.Fatal(err)
	}
	files := guardedSources(t)
	bad := unsaidSubjects(map[string]*ast.File{"plant.go": f}, tableEntries(files["commitwords.go"]))
	if len(bad) != 3 {
		t.Errorf("in.Message twice and the shadowing w.Message are to be refused and WritePagesOp's w.Message taken; the guard says %q", bad)
	}
}
