package guards

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"zonewiki/internal/tasksyntax"
)

// Two ratchets on the code's structure. None says how Zonewiki behaves:
// they keep what makes the code hard to change and to test from growing
// while it is taken apart, a step at a time.
//
// What the process keeps: a variable at the top of a file that changes
// while Zonewiki runs (a setting read at start, a cache, a lock, a count) is
// state of the process, not of a wiki. A test can't have two of it, one
// test's leftovers are the next one's start, and a second wiki in one
// process would share it. So what a wiki keeps is a field of Wiki or of its Store (wiki.go, store.go),
// and a new variable that is state fails. What is left is listed by name:
// what the process keeps on purpose, for every wiki it serves, each with
// its reason (processOwn), and a listener's few that wait for a process
// that serves several wikis (processState).
//
// Complex functions: a function whose cyclomatic complexity (complexity
// says how it is counted) is over maxComplexity has it in a mark, the last
// line of its doc comment (//zone:complex 19), which moves with it. It may
// get simpler, never more complex; no new function gets a mark.
//
// The lists and marks are today's exceptions and only get fewer: an entry
// whose variable is gone, or isn't state any more, and a mark whose function
// fits now, fails until it is taken out.

// maxComplexity: the cyclomatic complexity a function may have without
// a mark (TestNoFunctionGetsMoreComplex).
const maxComplexity = 15

// TestTheProcessKeepsNoNewState: the variables at the top of a file, in the
// package and in go/internal/, that are state (stateVars says which), are
// the ones listed in processOwn and processState, no more and no fewer.
func TestTheProcessKeepsNoNewState(t *testing.T) {
	s := readTypedSource(t)
	found := map[string]string{}
	for where, why := range stateVars(s) {
		found[where] = why
	}
	if os.Getenv("ZONE_GUARD_LIST") != "" {
		t.Log("\n" + listed(found, func(where string) string { return fmt.Sprintf("%q,", where) }))
	}
	today := map[string]bool{}
	for _, where := range slices.Concat(processState, tasksyntax.SortedKeys(processOwn)) {
		if today[where] {
			t.Errorf("%s is listed twice", where)
		}
		today[where] = true
	}
	for _, where := range tasksyntax.SortedKeys(found) {
		if !today[where] {
			t.Errorf("%s: a variable at the top of a file that is state of the process (%s), and not among today's.\n"+
				"What a wiki keeps (a cache, a lock, a count, a setting) is a field of Wiki or of its Content (its Shared, Pages, Tasks), Search, News, Spaces or Store (wiki.go, sharedstruct.go, pagesstruct.go, tasksstruct.go, searchstruct.go, newsstruct.go, spacesstruct.go, store.go), "+
				"so that a test has its own and two wikis in one process share nothing. "+
				"A table that never changes isn't counted: make it one (made where it is declared, no assignment, no pointer, no lock). "+
				"What every wiki of the process is meant to share goes in processOwn, with the reason.",
				where, found[where])
		}
	}
	for where := range today {
		if _, ok := found[where]; !ok {
			t.Errorf("%s: listed in processState or processOwn, and it is gone or no state any more: take the entry out.", where)
		}
	}
}

// TestNoFunctionGetsMoreComplex: in every Go file under go/ whatever its
// build constraints (readEveryGoFile), the functions whose complexity is
// over maxComplexity are the ones with a mark, none more complex than its
// mark says (complexityFaults). It only parses, so ./run.sh quick runs it
// with -noguards too.
func TestNoFunctionGetsMoreComplex(t *testing.T) {
	fset, files := readEveryGoFile(t)
	for _, name := range tasksyntax.SortedKeys(files) {
		for _, fault := range complexityFaults(fset, files[name]) {
			t.Error(fault)
		}
	}
}

// complexityFaults: what a file has against the limit on complexity: a
// function over maxComplexity without a mark or over its mark's number, a
// mark on a function that fits without it, one that can't be read, and one
// that isn't in the doc comment of a function with a body.
func complexityFaults(fset *token.FileSet, f *ast.File) []string {
	var faults []string
	fault := func(at token.Pos, format string, args ...any) {
		faults = append(faults, fset.Position(at).String()+": "+fmt.Sprintf(format, args...))
	}
	marks := complexMarks(f.Comments...)
	for _, d := range f.Decls {
		fn, ok := d.(*ast.FuncDecl)
		if !ok || fn.Body == nil {
			continue
		}
		name, n, limit := declared(fn)[0].name, complexity(fn.Body), maxComplexity
		for i, c := range complexMarks(fn.Doc) {
			marks = slices.DeleteFunc(marks, func(m *ast.Comment) bool { return m == c })
			m := complexMark.FindStringSubmatch(c.Text)
			switch {
			case m == nil || i > 0:
				fault(c.Pos(), "%s: %q isn't one mark of the form //zone:complex 19.", name, c.Text)
			case n <= maxComplexity:
				fault(c.Pos(), "%s: complexity %d fits in %d now: delete this line, %s", name, n, maxComplexity, c.Text)
			default:
				mark, _ := strconv.Atoi(m[1])
				limit = max(limit, mark)
			}
		}
		if n > limit {
			fault(fn.Pos(), "%s: complexity %d, may have %d: take out %d. Most decisions: %s.\n"+
				"Move decisions into functions with a name or into a table, return early rather than nest, "+
				"give each case of a big switch a function. A mark is never added or raised.",
				name, n, limit, n-limit, mostDecisions(fset, fn.Body))
		}
	}
	for _, c := range marks {
		fault(c.Pos(), "%s stands in no function's doc comment: put it right above its function, or delete it.", c.Text)
	}
	return faults
}

// complexMarks: the comments of groups (nil for a function without a doc
// comment) that are marks, or are meant as one.
func complexMarks(groups ...*ast.CommentGroup) []*ast.Comment {
	var marks []*ast.Comment
	for _, group := range groups {
		if group == nil {
			continue
		}
		for _, c := range group.List {
			if strings.HasPrefix(strings.TrimLeft(c.Text, "/* \t\n"), "zone:complex") {
				marks = append(marks, c)
			}
		}
	}
	return marks
}

// complexMark: a mark, with the complexity its function may have at most.
var complexMark = regexp.MustCompile(`^//zone:complex ([1-9][0-9]{0,2})$`)

// mostDecisions: the up to three statements at the top of a function's body
// that add most to its complexity, the greatest first: "lines 120-148 (7),
// 160-171 (4)".
func mostDecisions(fset *token.FileSet, body *ast.BlockStmt) string {
	stmts := slices.DeleteFunc(slices.Clone(body.List), func(s ast.Stmt) bool { return decisions(s) == 0 })
	slices.SortStableFunc(stmts, func(a, b ast.Stmt) int { return decisions(b) - decisions(a) })
	var places []string
	for _, s := range stmts[:min(3, len(stmts))] {
		lines := strconv.Itoa(fset.Position(s.Pos()).Line)
		if end := strconv.Itoa(fset.Position(s.End()).Line); end != lines {
			lines += "-" + end
		}
		places = append(places, fmt.Sprintf("%s (%d)", lines, decisions(s)))
	}
	return "lines " + strings.Join(places, ", ")
}

// TestTheComplexityGuardSeesEachFault: what TestNoFunctionGetsMoreComplex
// refuses, a plant each, and what passes. Each plant's function f starts on
// line 3 or below its doc comment.
func TestTheComplexityGuardSeesEachFault(t *testing.T) {
	ifs := func(n int) string { return strings.Repeat("\tif a {\n\t}\n", n) }
	f := func(decisions int) string { return "func f(a bool) {\n" + ifs(decisions) + "}\n" }
	places := "func f(a bool) {\n\tif a {\n\t}\n\tfor a {\n" + ifs(6) + "\t}\n\ta = a && a || a\n\tswitch {\n\tcase a:\n" + ifs(8) + "\tdefault:\n\t}\n}\n"
	for _, c := range []struct{ name, src, want string }{
		{"at the limit", f(14), ""},
		{"over it, unmarked", f(15), "x.go:3:1: f: complexity 16, may have 15: take out 1. "},
		{"at its mark", "//zone:complex 19\n" + f(18), ""},
		{"below its mark", "//zone:complex 19\n" + f(17), ""},
		{"the mark below a doc comment", "// f: x.\n//\n//zone:complex 19\n" + f(18), ""},
		{"over its mark", "//zone:complex 19\n" + f(20), "x.go:4:1: f: complexity 21, may have 19: take out 2. "},
		{"a mark on one that fits", "//zone:complex 19\n" + f(14), "x.go:3:1: f: complexity 15 fits in 15 now: delete this line, //zone:complex 19"},
		{"no number", "//zone:complex\n" + f(1), `x.go:3:1: f: "//zone:complex" isn't one mark`},
		{"not a number", "//zone:complex 19x\n" + f(1), `x.go:3:1: f: "//zone:complex 19x" isn't one mark`},
		{"a space before it", "// zone:complex 19\n" + f(1), `x.go:3:1: f: "// zone:complex 19" isn't one mark`},
		{"a block comment", "/*zone:complex 19*/\n" + f(1), `x.go:3:1: f: "/*zone:complex 19*/" isn't one mark`},
		{"two marks", "//zone:complex 19\n//zone:complex 30\n" + f(18), `x.go:4:1: f: "//zone:complex 30" isn't one mark`},
		{"a mark apart from its function", "//zone:complex 19\n\n" + f(1), "x.go:3:1: //zone:complex 19 stands in no function's doc comment"},
		{"a mark on a type", "//zone:complex 19\ntype x int\n", "x.go:3:1: //zone:complex 19 stands in no function's doc comment"},
		{"a mark in a body", "func f() {\n\t//zone:complex 19\n}\n", "x.go:4:2: //zone:complex 19 stands in no function's doc comment"},
		{"where the decisions are", places, "f: complexity 20, may have 15: take out 5. Most decisions: lines 21-40 (9), 6-19 (7), 20 (2).\n"},
	} {
		// The same in any package: a mark moves with its function.
		for _, file := range []string{"internal/web/x.go", "internal/pages/x.go"} {
			fset := token.NewFileSet()
			parsed, err := parser.ParseFile(fset, file, "package x\n\n"+c.src, parser.ParseComments)
			if err != nil {
				t.Fatal(err)
			}
			got := complexityFaults(fset, parsed)
			if c.want == "" && len(got) > 0 || c.want != "" && (len(got) != 1 || !strings.Contains(got[0], c.want)) {
				t.Errorf("%s, in %s: refused %q, want %q", c.name, file, got, c.want)
			}
		}
	}
}

// readEveryGoFile: every .go file under go/ but the tests and testdata/, by
// its path from go/, whatever its build constraints say:
// a file go build leaves out on this machine (filelock_other.go, a kernel
// behind a GOEXPERIMENT) is code someone keeps all the same, so the limits
// on functions hold there too. Parsed only, not type-checked: two files of a
// package for two systems declare the same names.
func readEveryGoFile(t *testing.T) (*token.FileSet, map[string]*ast.File) {
	t.Helper()
	fset := token.NewFileSet()
	return fset, readGoFiles(t, fset, func(p string) bool { return !strings.HasSuffix(p, "_test.go") })
}

// readGoFiles: readEveryGoFile's walk into fset, for the .go files want
// takes by their path, the tests' too.
func readGoFiles(t *testing.T, fset *token.FileSet, want func(p string) bool) map[string]*ast.File {
	t.Helper()
	files := map[string]*ast.File{}
	err := walkGo(".", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if d.Name() == "testdata" {
				return filepath.SkipDir
			}
			return nil
		}
		slashed := filepath.ToSlash(p)
		if !strings.HasSuffix(p, ".go") || !want(slashed) {
			return nil
		}
		f, err := parseGo(fset, p, parser.ParseComments)
		if err != nil {
			return err
		}
		files[slashed] = f
		return nil
	})
	if err != nil {
		t.Fatalf("walking go/: %v", err)
	}
	if len(files) < 100 {
		t.Fatalf("only %d Go files found under go/: the walk looked in the wrong place", len(files))
	}
	return files
}

// complexity: a function body's cyclomatic complexity, 1 and its decisions.
func complexity(body *ast.BlockStmt) int { return 1 + decisions(body) }

// decisions: one for each if, for, range, case clause and select clause but
// the default, && and || in a piece of code. A function literal inside
// counts toward the function it is in.
func decisions(code ast.Node) int {
	n := 0
	ast.Inspect(code, func(node ast.Node) bool {
		switch x := node.(type) {
		case *ast.IfStmt, *ast.ForStmt, *ast.RangeStmt:
			n++
		case *ast.CaseClause:
			if x.List != nil {
				n++
			}
		case *ast.CommClause:
			if x.Comm != nil {
				n++
			}
		case *ast.BinaryExpr:
			if x.Op == token.LAND || x.Op == token.LOR {
				n++
			}
		}
		return true
	})
	return n
}

// stateVars: the variables at the top of the source's files that are state
// of the process, each as "file.go name" (a file of go/internal/ by its
// path from go/) with why it counts.
//
// A variable is state when the code changes it after it is made:
//
//   - it, a field or an element of it is assigned (v = …, v.f = …, v[k] = …,
//     *v = …, v++) or its address taken (&v, &v.f);
//   - it is handed to delete or clear;
//   - a method that takes a pointer is called on it where it is a value
//     (cache.put(…) of a var cache someCache), since such a method may
//     change it;
//
// or when its type says that it is there to change: a pointer (but to a
// regular expression, which nothing changes once compiled), a channel, a
// type of package sync or sync/atomic, or a struct or array of the code's
// own that holds one. So a lock counts though nobody assigns it, and a
// table that is only read (a slice of keys, a map of names, a compiled
// pattern, an error to compare with) doesn't.
//
// Not seen: a variable only the tests change (now, environ, a timeout made
// short), which is a test's knob; a map or slice changed through another
// name (m := table; m[k] = v) or inside a function it is handed to; and
// what a function keeps in a closure instead of a variable
// (sync.OnceValue's result is a function: the variable holding it doesn't
// count, the value behind it never changes once made).
func stateVars(s *source) map[string]string {
	vars := map[types.Object]string{}
	for name, f := range s.files {
		for _, d := range f.Decls {
			gen, ok := d.(*ast.GenDecl)
			if !ok || gen.Tok != token.VAR {
				continue
			}
			for _, spec := range gen.Specs {
				for _, id := range spec.(*ast.ValueSpec).Names {
					if obj := s.info.Defs[id]; obj != nil && id.Name != "_" {
						vars[obj] = name + " " + id.Name
					}
				}
			}
		}
	}
	state := map[string]string{}
	for obj, where := range vars {
		if holdsState(obj.Type(), map[types.Type]bool{}) {
			state[where] = "its type is one that changes: " + types.TypeString(obj.Type(), func(p *types.Package) string { return p.Name() })
		}
	}
	changed := func(e ast.Expr, how string) {
		if obj := s.rootVar(e); obj != nil {
			if where, ok := vars[obj]; ok && state[where] == "" {
				p := s.fset.Position(e.Pos())
				state[where] = fmt.Sprintf("%s at %s:%d", how, p.Filename, p.Line)
			}
		}
	}
	for _, f := range s.files {
		ast.Inspect(f, func(n ast.Node) bool {
			switch x := n.(type) {
			case *ast.AssignStmt:
				if x.Tok != token.DEFINE {
					for _, lhs := range x.Lhs {
						changed(lhs, "assigned")
					}
				}
			case *ast.IncDecStmt:
				changed(x.X, "assigned")
			case *ast.RangeStmt:
				if x.Tok == token.ASSIGN {
					for _, e := range []ast.Expr{x.Key, x.Value} {
						if e != nil {
							changed(e, "assigned")
						}
					}
				}
			case *ast.UnaryExpr:
				if x.Op == token.AND {
					changed(x.X, "its address taken")
				}
			case *ast.CallExpr:
				if id, ok := x.Fun.(*ast.Ident); ok && (id.Name == "delete" || id.Name == "clear") && len(x.Args) > 0 {
					if _, builtin := s.info.Uses[id].(*types.Builtin); builtin {
						changed(x.Args[0], "handed to "+id.Name)
					}
				}
				sel, ok := x.Fun.(*ast.SelectorExpr)
				if !ok {
					break
				}
				if selection := s.info.Selections[sel]; selection != nil && selection.Kind() == types.MethodVal {
					recv := selection.Obj().(*types.Func).Type().(*types.Signature).Recv()
					_, wantsPointer := recv.Type().(*types.Pointer)
					_, isPointer := types.Unalias(s.info.Types[sel.X].Type).Underlying().(*types.Pointer)
					if wantsPointer && !isPointer {
						changed(sel.X, "a method that takes a pointer ("+sel.Sel.Name+") called on it")
					}
				}
			}
			return true
		})
	}
	return state
}

// rootVar: the variable an expression starts from, through fields, elements,
// slices and pointers (v, v.f, v[k], v[a:b], *v, (v)); a variable of another
// package by its name there (pkg.v). nil when it starts from something else
// (a call's result, a literal).
func (s *source) rootVar(e ast.Expr) types.Object {
	for {
		switch x := e.(type) {
		case *ast.ParenExpr:
			e = x.X
		case *ast.StarExpr:
			e = x.X
		case *ast.IndexExpr:
			e = x.X
		case *ast.SliceExpr:
			e = x.X
		case *ast.SelectorExpr:
			if id, ok := x.X.(*ast.Ident); ok {
				if _, pkg := s.info.Uses[id].(*types.PkgName); pkg {
					e = x.Sel
					continue
				}
			}
			e = x.X
		case *ast.Ident:
			if v, ok := s.info.Uses[x].(*types.Var); ok {
				return v
			}
			return nil
		default:
			return nil
		}
	}
}

// holdsState: a type whose values are there to change: a pointer (but to a
// compiled regular expression), a channel, a type of sync or sync/atomic,
// and a struct or array of the code's own with one inside. Another
// package's type is taken as a value (a time, a template's functions):
// what is in it is that package's.
func holdsState(t types.Type, seen map[types.Type]bool) bool {
	t = types.Unalias(t)
	if seen[t] {
		return false
	}
	seen[t] = true
	switch x := t.(type) {
	case *types.Named:
		pkg := x.Obj().Pkg()
		switch {
		case pkg == nil:
			return false
		case pkg.Path() == "sync" || pkg.Path() == "sync/atomic":
			return true
		case pkg.Path() == "main" || strings.HasPrefix(pkg.Path(), "zonewiki/"):
			return holdsState(x.Underlying(), seen)
		}
		return false
	case *types.Pointer:
		if named, ok := types.Unalias(x.Elem()).(*types.Named); ok && named.Obj().Pkg() != nil &&
			named.Obj().Pkg().Path() == "regexp" && named.Obj().Name() == "Regexp" {
			return false
		}
		return true
	case *types.Chan:
		return true
	case *types.Struct:
		for i := range x.NumFields() {
			if holdsState(x.Field(i).Type(), seen) {
				return true
			}
		}
	case *types.Array:
		return holdsState(x.Elem(), seen)
	}
	return false
}

// listed: a found list as the lines of its Go literal (ZONE_GUARD_LIST=1
// go test -run TestTheProcessKeepsNoNewState -v prints them), to compare with
// what is listed here, not to paste over it after a change that added to it.
func listed[V any](found map[string]V, line func(where string) string) string {
	var b strings.Builder
	for _, where := range tasksyntax.SortedKeys(found) {
		b.WriteString("\t" + line(where) + "\n")
	}
	return b.String()
}

// processOwn: the state that is the process's on purpose, each "file.go
// name" with why: a second wiki in the same process is meant to share it, or
// it is a value that never changes and only looks like state to stateVars (a
// pointer). A new entry needs such a reason; what a wiki keeps is a field of
// Wiki instead.
var processOwn = map[string]string{
	"internal/gitstore/grep.go grepPerl":                 "what the installed git can do (grep -P), found out once",
	"internal/gitstore/stamp_linux.go openBelowPartWise": "whether the kernel or the sandbox refuses openat2, found out once",
	"internal/store/openstore.go openStore":              "the store the build keeps every wiki in, set once at start from the environment (main, UseStore)",
	"internal/encoder/workspace.go workspaces":           "the model's scratch memory, a pool: as many as passes run at once, whichever wiki's",
	"internal/render/markdown.go blockRenderers":         "markdown renderers, a pool: a render sets what it needs and clears it",
	"internal/render/markdown.go inlineRenderers":        "as blockRenderers",
	"internal/taskfiles/fileio.go changes":               "the writes of task files, counted by the folder's path: another wiki's folders are other paths",
	"internal/taskfiles/fileio.go parses":                "a count for the tests and the bench (how often a task file was parsed)",
	"internal/textsearch/search.go analyzeCache":         "a text's words and stems, by the text alone",
	"internal/textsearch/search.go analyzeMu":            "analyzeCache's lock",
	"internal/shared/manual.go manualIndex":              "the index of Zonewiki's own docs, the same for every wiki",
	"internal/search/searchindex.go goneDoc":             "a marker that is compared, never changed",
	"internal/web/static.go gzipped":                     "Zonewiki's own browser files, gzipped once: the same for every wiki",
	"internal/web/tasksembed.go mineScopeParams":         "a fixed value",
	"internal/web/tasksembed.go updatesParams":           "a fixed value",
	"internal/people/users.go keySlots":                  "how many password hashes the machine works out at once, whoever asks",
	"internal/people/users.go KeysDerived":               "a count for the tests (a login checks one password)",
	"internal/web/views.go partials":                     "the parsed templates, fixed from the start",
}

// processState: what the process still keeps that is one listener's, not
// the machine's: where it serves its browser files and docs from, the
// socket it was handed, when it was last asked. One process serves one wiki
// today, so they are variables; a process that serves several wikis decides
// where they go (which of them is a wiki's, which the listener's). This
// list only gets shorter.
var processState = []string{
	"internal/shared/files.go PublicDir",
	"internal/shared/manual.go DocsDir",
	"internal/web/server.go HandedSocket",
	"internal/web/server.go idle",
	"internal/web/server.go OnSocket",
}

// The read-first docs: AGENTS.md and docs/structure.md are read by everyone
// who starts work on the code, and by an assistant on every task, which
// rereads them on every call. So they stay short: structure.md is a map
// (what each package and folder is for, where to look for which kind of
// thing), and what a single file is for is said in that file's own header
// comment (AGENTS.md; the reviewer sees that it is there).

// maxReadFirstBytes and maxStructureBytes: what AGENTS.md and
// docs/structure.md may have together, and structure.md alone.
const (
	maxReadFirstBytes = 40000
	maxStructureBytes = 16000
)

// TestReadFirstDocsStaySmall: AGENTS.md and docs/structure.md together
// within maxReadFirstBytes, structure.md alone within maxStructureBytes.
func TestReadFirstDocsStaySmall(t *testing.T) {
	size := func(name string) int {
		b, err := readGo(filepath.Join("..", name))
		if err != nil {
			t.Fatalf("reading %s: %v", name, err)
		}
		return len(b)
	}
	agents, structure := size("AGENTS.md"), size("docs/structure.md")
	const what = "Move the detail out: what one file is for goes in its header comment, how a feature behaves in its docs/spec/ file; " +
		"docs/structure.md says per package or folder what lives there and where to look."
	if structure > maxStructureBytes {
		t.Errorf("docs/structure.md has %d bytes, over the %d it may have. %s", structure, maxStructureBytes, what)
	}
	if agents+structure > maxReadFirstBytes {
		t.Errorf("AGENTS.md (%d bytes) and docs/structure.md (%d) have %d together, over the %d they may have. %s",
			agents, structure, agents+structure, maxReadFirstBytes, what)
	}
}
