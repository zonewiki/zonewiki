package guards

import (
	"go/ast"
	"go/constant"
	"go/token"
	"go/types"
	"slices"
	"strings"
	"testing"
)

// Whose tasks and lists are is a type, taskmodel.Owner, which alone knows
// how an owner is written (internal/taskmodel/owner.go: "" the shared one,
// a user's name, "@<group>" a group's). Its text is unexported, so the
// compiler holds that nothing else converts an owner to or from a string,
// uses a string constant as one, or indexes, slices or adds to one. What
// it can't hold is an owner's text taken apart once it is text, or text
// spelled into a constructor; this guard counts those, outside that file,
// in the package and in go/internal/ (the task store too):
//
//   - an owner's text (o.String()) compared, switched on, indexed, sliced or
//     measured (len), or handed to a function of package strings;
//   - text put together with + (UserOwner("@" + g)), or a constant that
//     starts with "@", handed to UserOwner, SpaceOwner, PrivateSpaceOwner or
//     ParseOwner.
//
// The list is today's exceptions, which only gets shorter, as the other
// guards' (holdTo). Not seen: an owner's text used other than by
// comparison, len or package strings (o.String()+"x" == "x", slices.Contains
// of a []string, a regular expression matched on it), or kept in a variable
// and compared later; text put together other than by + and handed to a
// constructor (fmt.Sprint, strings.Join, a variable); an owner's user
// compared with an asker's name (u, ok := o.User(); ok && u == user.Name),
// which is TestWhatIsTheirsIsAskedInOnePlace's question; a file go build
// leaves out here (another system's, ctime_other.go); and the tests.
func TestAnOwnerIsAskedNotSpelled(t *testing.T) {
	s := readTypedSource(t)
	model := typedSource.im.pkgs["zonewiki/internal/taskmodel"]
	ownerName, _ := model.Scope().Lookup("Owner").(*types.TypeName)
	if ownerName == nil || s.files[ownerFile[0]] == nil {
		t.Fatalf("taskmodel.Owner or %s wasn't found: the guard would see no owner", ownerFile[0])
	}
	owner := ownerName.Type()
	stringMethod, _, _ := types.LookupFieldOrMethod(owner, false, nil, "String")
	isText := func(e ast.Expr) bool { // o.String()
		call, ok := ast.Unparen(e).(*ast.CallExpr)
		if !ok {
			return false
		}
		sel, ok := call.Fun.(*ast.SelectorExpr)
		return ok && s.info.Selections[sel] != nil && s.info.Selections[sel].Obj() == stringMethod
	}
	isLen := func(fun ast.Expr) bool {
		id, ok := ast.Unparen(fun).(*ast.Ident)
		b, isBuiltin := s.info.Uses[id].(*types.Builtin)
		return ok && isBuiltin && b.Name() == "len"
	}
	isMaker := func(fun ast.Expr) bool { // taskmodel.UserOwner, SpaceOwner, PrivateSpaceOwner, ParseOwner
		var id *ast.Ident
		switch f := ast.Unparen(fun).(type) {
		case *ast.Ident:
			id = f
		case *ast.SelectorExpr:
			id = f.Sel
		}
		return id != nil && slices.ContainsFunc([]string{"UserOwner", "SpaceOwner", "PrivateSpaceOwner", "ParseOwner"}, func(name string) bool {
			return s.info.Uses[id] != nil && s.info.Uses[id] == model.Scope().Lookup(name)
		})
	}
	spelled := func(e ast.Expr) bool { // "@" + g, or "@dev"
		tv := s.info.Types[e]
		if tv.Value != nil {
			return tv.Value.Kind() == constant.String && strings.HasPrefix(constant.StringVal(tv.Value), "@")
		}
		bin, ok := ast.Unparen(e).(*ast.BinaryExpr)
		return ok && bin.Op == token.ADD
	}
	found := s.outside(ownerFile, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.CallExpr:
			if isLen(x.Fun) && len(x.Args) == 1 {
				return isText(x.Args[0])
			}
			if isMaker(x.Fun) {
				return slices.ContainsFunc(x.Args, spelled)
			}
			if sel, ok := x.Fun.(*ast.SelectorExpr); ok && s.imported(sel, "strings", sel.Sel.Name) {
				return slices.ContainsFunc(x.Args, isText)
			}
		case *ast.BinaryExpr:
			switch x.Op {
			case token.EQL, token.NEQ, token.LSS, token.LEQ, token.GTR, token.GEQ:
				return isText(x.X) || isText(x.Y)
			}
		case *ast.IndexExpr:
			return isText(x.X)
		case *ast.SliceExpr:
			return isText(x.X)
		case *ast.SwitchStmt:
			return x.Tag != nil && isText(x.Tag)
		}
		return false
	})
	holdTo(t, ownerFile, found, map[string]int{}, "an owner's text taken apart (compared, switched on, indexed, sliced, measured or handed to package strings) or spelled into a constructor",
		"Make an owner with taskmodel.SharedOwner(), UserOwner(name), SpaceOwner(group), PrivateSpaceOwner(user, space), or ParseOwner(text) for one read from text, "+
			"and ask it: Shared(), User(), Space(), Group(), Personal(), Private(); compare two owners with ==. Write one with String() only where text is "+
			"wanted (a key, a message). Who sees an owner's tasks is OwnerPlace(owner)'s to say, in go/internal/access/place.go. "+
			"What no method answers yet becomes a method of Owner in internal/taskmodel/owner.go.")
}

// ownerFile: the file that knows how an owner is written, as the source
// names it (its key in readTypedSource's files).
var ownerFile = []string{"internal/taskmodel/owner.go"}
