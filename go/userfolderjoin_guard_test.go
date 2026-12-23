package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// userFolderJoinSkips: the test-helper packages that build today's
// folders by hand (design-R7, R7h's list), which the guard doesn't read.
var userFolderJoinSkips = []string{"internal/storage/storagetest/", "internal/layouttest/"}

// userFolderJoinFiles: every Go file go build takes, but tests, relative to
// go/ and slash-separated.
func userFolderJoinFiles(t *testing.T) []string {
	t.Helper()
	var out []string
	for _, dir := range goFolders(t) {
		files, err := filepath.Glob(dir + "/*.go")
		if err != nil {
			t.Fatal(err)
		}
		for _, f := range files {
			if !strings.HasSuffix(f, "_test.go") {
				out = append(out, filepath.ToSlash(f))
			}
		}
	}
	return out
}

func userFolderJoinRead(t *testing.T, file string) string {
	t.Helper()
	b, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func userFolderJoinSkipped(s string, prefixes []string) bool {
	return slices.ContainsFunc(prefixes, func(p string) bool { return strings.HasPrefix(s, p) })
}

// A private space's folder is the layout's (PrivateSpaceFolder), never a
// user's folder joined to a name: the personal space's
// folder is ~/alice/home, and a private space ~/alice/journal lies beside
// it, not in it (design-R7, F6). A join is UserFolder(…) (package
// place's, or any function so named) followed, anywhere in a chain of +,
// by a string starting "/" with a name after it in the literal or in what
// is added next; or handed to path.Join or filepath.Join with more after
// it, or to fmt.Sprintf with a "/" and more after a verb
// (userFolderJoins). A prefix alone, UserFolder(…) + "/" as the last
// operand, is no join. Package place, which spells the folders, and the
// fixtures that build today's folders (userFolderJoinSkips) are not read;
// nor are tests.
func TestNoUserFolderIsJoinedToAName(t *testing.T) {
	read := 0
	for _, file := range userFolderJoinFiles(t) {
		if strings.HasPrefix(file, "internal/place/") || userFolderJoinSkipped(file, userFolderJoinSkips) {
			continue
		}
		read++
		for _, found := range userFolderJoins(file, userFolderJoinRead(t, file)) {
			t.Error(found)
		}
	}
	if read == 0 {
		t.Fatal("no Go file read: the guard would pass whatever the source says")
	}
}

// Each plant the join guard is to refuse is refused, and a prefix passes.
func TestUserFolderJoinGuardRefusesItsPlants(t *testing.T) {
	for _, c := range []struct {
		expr    string
		refused bool
	}{
		{`place.UserFolder(user) + "/" + space`, true},
		{`place.UserFolder(user) + "/journal"`, true},
		{`place.UserFolder(u) + "/" + s + "/index"`, true},
		{`(place.UserFolder(user) + "/") + space`, true},
		{`"x" + place.UserFolder(u) + "/" + s`, true},
		{`path.Join(place.UserFolder(u), s)`, true},
		{`filepath.Join(data, place.UserFolder(u), s)`, true},
		{`fmt.Sprintf("%s/%s", place.UserFolder(u), s)`, true},
		{`fmt.Sprintf("%s/journal", place.UserFolder(u))`, true},
		{`strings.ToLower(place.UserFolder(u)+"/"+s) + ".md"`, true},
		{`"x" + path.Join(place.UserFolder(u), s)`, true},
		{`"x" + fmt.Sprintf("%s/%s", place.UserFolder(u), s)`, true},
		{`filepath.Join(data, place.UserFolder(u))`, false},
		{`fmt.Sprintf("%s/", place.UserFolder(u))`, false},
		{`strings.CutPrefix(p, place.UserFolder(user)+"/")`, false},
		{`"in " + place.UserFolder(user) + "/"`, false},
		{`place.PrivateSpaceFolder(user, space)`, false},
		{`place.SpaceFolder(name) + "/" + rest`, false},
	} {
		src := "package x\n\nvar v = " + c.expr + "\n"
		if found := userFolderJoins("internal/web/x.go", src); (len(found) > 0) != c.refused {
			t.Errorf("%s: refused %v, want %v (%q)", c.expr, len(found) > 0, c.refused, found)
		}
	}
}

// userFolderJoins: where src, the file file, joins a user's folder to a
// name: in a chain of + (parenthesized parts read as one chain), a
// UserFolder(…) followed by a string starting "/" with a name after it
// or more added; path.Join or filepath.Join with a UserFolder(…) and
// anything after it; fmt.Sprintf with a UserFolder(…) argument and a
// verb followed by "/" and more in its format. Inside each part of a
// chain, and in every call's arguments, the same is looked for.
func userFolderJoins(file, src string) []string {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, file, src, parser.SkipObjectResolution)
	if err != nil {
		return []string{err.Error()}
	}
	var found []string
	refuse := func(n ast.Node) {
		found = append(found, fset.Position(n.Pos()).String()+": a user's folder joined to a name: ask place.PrivateSpaceFolder (or PrivateStoresFolder)")
	}
	var visit func(n ast.Node) bool
	visit = func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.BinaryExpr:
			if x.Op != token.ADD {
				return true
			}
			ops := userFolderChain(x)
			for i := 0; i+1 < len(ops); i++ {
				if lit := userFolderSlashLit(ops[i+1]); userFolderCall(ops[i]) && lit != "" && (len(lit) > 1 || i+2 < len(ops)) {
					refuse(x)
					break
				}
			}
			// The chain's parts read whole above; what is inside each
			// part (a call's arguments, a nested chain) is read here.
			for _, op := range ops {
				ast.Inspect(op, visit)
			}
			return false
		case *ast.CallExpr:
			if userFolderJoinCall(x) {
				refuse(x)
			}
		}
		return true
	}
	ast.Inspect(f, visit)
	return found
}

// userFolderChain: the operands of the chain of + at e, left to right,
// parentheses looked through.
func userFolderChain(e ast.Expr) []ast.Expr {
	if b, ok := ast.Unparen(e).(*ast.BinaryExpr); ok && b.Op == token.ADD {
		return append(userFolderChain(b.X), userFolderChain(b.Y)...)
	}
	return []ast.Expr{e}
}

// userFolderJoinCall: call is path.Join or filepath.Join with a
// UserFolder(…) before its last argument, or fmt.Sprintf with one among
// its arguments and a verb followed by "/" and more in its format.
func userFolderJoinCall(call *ast.CallExpr) bool {
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok {
		return false
	}
	pkg, _ := sel.X.(*ast.Ident)
	switch {
	case pkg == nil:
		return false
	case (pkg.Name == "path" || pkg.Name == "filepath") && sel.Sel.Name == "Join":
		return slices.ContainsFunc(call.Args[:max(len(call.Args)-1, 0)], userFolderCall)
	case pkg.Name == "fmt" && sel.Sel.Name == "Sprintf" && len(call.Args) > 1:
		lit, ok := call.Args[0].(*ast.BasicLit)
		if !ok {
			return false
		}
		format, err := strconv.Unquote(lit.Value)
		return err == nil && regexp.MustCompile(`%[a-z]/.`).MatchString(format) && slices.ContainsFunc(call.Args[1:], userFolderCall)
	}
	return false
}

// userFolderCall: e is a call of a function or method named UserFolder.
func userFolderCall(e ast.Expr) bool {
	call, ok := ast.Unparen(e).(*ast.CallExpr)
	if !ok {
		return false
	}
	switch fun := call.Fun.(type) {
	case *ast.SelectorExpr:
		return fun.Sel.Name == "UserFolder"
	case *ast.Ident:
		return fun.Name == "UserFolder"
	}
	return false
}

// userFolderSlashLit: e's value where it is a string literal starting with "/",
// else "".
func userFolderSlashLit(e ast.Expr) string {
	lit, ok := ast.Unparen(e).(*ast.BasicLit)
	if !ok || lit.Kind != token.STRING {
		return ""
	}
	v, err := strconv.Unquote(lit.Value)
	if err != nil || !strings.HasPrefix(v, "/") {
		return ""
	}
	return v
}
