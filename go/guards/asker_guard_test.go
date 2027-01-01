package guards

import (
	"fmt"
	"go/ast"
	"go/token"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// Who asks is an asker (AGENTS.md, Key Constraints): the source, every file
// of it (the access code too), is held to the three ways an
// asker comes to be, so that what a connection was given less is never
// dropped on the way to a permission question.
//
//   - A request's asker is made once, where its session or token is
//     checked (askerMakers); everything after takes it from userOf(r).
//     In web each is made as letIn(s, …), a token's as letInByToken(s, …)
//     (onlyBrowsersLetIn), which has it carry the settings
//     that let it in (Asker.Since), for a write to be asked under them too;
//     s is given its value once in the function, and no other set is read
//     there under another name (letInJudgedByOneSet).
//   - AsUser(name) is the person themselves, with all they may (and so
//     asker.User(name), which it calls, wherever the wiki's name for it
//     isn't at hand: package people): only for
//     a user Zonewiki knows by name and asks about (whom a task is given to,
//     who gets a mail, who loses a page in a move), in the functions listed
//     here. A new one is added to the list after a look at where its name
//     comes from: never from a request.
//   - Nothing makes an asker again from an asker's name (AsUser(x.Name)),
//     which would give a narrowed asker everything back.
func TestAskersAreMadeInFewPlaces(t *testing.T) {
	// Where AsUser is called, and for whom.
	asUserIn := []string{
		"withoutNews",        // a user, by their seen-file: which of the tasks they looked at can have no news for them
		"digestFor",          // who the morning's mail goes to: what is new for them, of what they see
		"digestMail",         // whose turn it is in the round of those mails: a name of the settings
		"followerTold",       // one follower, by the task's file: do they see the task
		"logMentions",        // who is mentioned: do they see the task's list
		"ownsListed",         // who asked to join, by an owner's watch file: is the space listed to them still, before their ask is shown
		"EveryReaderAsk",     // a private place's user, without groups, or no one: the tasks a page's text names, for the search index; the asker is handed only to TasksEveryReaderSees
		"tellAssigned",       // the assignee: do they see the task, before a mail
		"tellComment",        // who has or gave the task: do they see it, before a mail
		"tellMentioned",      // who was mentioned: do they see the task, before a mail
		"tellMentions",       // who a page names: do they see the page, before a note and a mail
		"UsersWhere",         // each user who can sign in: are they in a place without a member list, do they write there (PlacePeople: a task's files)
		"ProposerKeepsGuide", // whose assistant proposed a change of a guide, by its file in .zone/guide-proposals: do they write the guide still
		"makerWrites",        // who made a share link, by its entry in .zone/share-links: do they write there still
		"sessionRequest",     // a session's user, or a public wiki's visitor
		"tokenUser",          // an MCP token's user (for mcpAuthorized): a token is of no connection
		"ticketAsker",        // the user of an upload ticket handed out under their MCP token, while it is still theirs: of no connection, as mcpAuthorized
	}
	// Where an asker is written out as a literal with a name.
	askerMakers := []string{
		"Asker",  // Less.Asker: a connection's, from what its user gave it less
		"Nobody", // no name of a user's: who a share link's request is asked as, in no place
	}

	// Where letIn is called itself: for an asker that came with no token, and
	// by the one maker of a token's.
	onlyBrowsersLetIn := []string{
		"sessionRequest", // a session's user, or a public wiki's visitor
		"byShare",        // nobody, by a share link
		"letInByToken",   // marks the asker as a token's (Asker.ByToken)
	}

	fset := token.NewFileSet()
	files := packagePaths(t)
	var uses, literals []string
	made := 0 // askers made in web
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		f, err := parseGo(fset, name, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range f.Decls {
			fn, ok := d.(*ast.FuncDecl)
			if !ok || fn.Body == nil || fn.Name.Name == "AsUser" {
				continue
			}
			held := map[ast.Expr]bool{} // what letIn is given with a set at hand: letIn(s, …)
			for _, why := range letInJudgedByOneSet(fset, fn) {
				t.Error(why)
			}
			ast.Inspect(fn.Body, func(n ast.Node) bool {
				switch x := n.(type) {
				case *ast.CallExpr:
					if id, ok := x.Fun.(*ast.Ident); ok && letsIn(id.Name) && len(x.Args) == 2 {
						if id.Name == "letIn" && !slices.Contains(onlyBrowsersLetIn, fn.Name.Name) {
							t.Errorf("%s: %s lets an asker in with letIn, as from a signed-in browser: a token's is made with letInByToken", fset.Position(x.Pos()), fn.Name.Name)
						}
						if _, atHand := x.Args[0].(*ast.Ident); atHand {
							held[x.Args[1]] = true
						}
					}
					if strings.HasPrefix(name, "internal/web/") && makesAsker(f, x) {
						made++
						if !held[x] {
							t.Errorf("%s: a request's asker made without the settings that let it in: letIn(s, …), s the set it was judged by, not one read again (Settings())", fset.Position(x.Pos()))
						}
					}
					if (wikiName(x.Fun) == "AsUser" || importedName(f, x.Fun, "zonewiki/internal/asker") == "User") && len(x.Args) == 1 {
						if !slices.Contains(uses, fn.Name.Name) {
							uses = append(uses, fn.Name.Name)
						}
						// AsUser(user.Name), AsUser(rq.User.Name), AsUser(userOf(r).Name)
						if sel, ok := x.Args[0].(*ast.SelectorExpr); ok && sel.Sel.Name == "Name" && isRequestsAsker(sel.X) {
							t.Errorf("%s: an asker made again from an asker's name, which gives a narrowed one everything back", fset.Position(x.Pos()))
						}
					}
				case *ast.CompositeLit:
					if (wikiName(x.Type) == "Asker" || importedName(f, x.Type, "zonewiki/internal/asker") == "Asker") && len(x.Elts) > 0 {
						if !slices.Contains(literals, fn.Name.Name) {
							literals = append(literals, fn.Name.Name)
						}
					}
				}
				return true
			})
		}
	}
	if made == 0 {
		t.Error("no asker made in internal/web: the guard reads nothing there")
	}
	slices.Sort(uses)
	slices.Sort(asUserIn)
	if !reflect.DeepEqual(uses, asUserIn) {
		t.Errorf("AsUser is called in\n  %v\nand the list here says\n  %v\nA new one: where does its name come from? Never from a request (userOf(r)).", uses, asUserIn)
	}
	if !reflect.DeepEqual(literals, askerMakers) {
		t.Errorf("an asker is written out with its fields in %v, and the list here says %v: a request's asker is made where its token is checked", literals, askerMakers)
	}
}

// What an asker was given less (docs/spec/mcp.md, Connections given less)
// holds because the questions it changes are answered in go/internal/access/membership.go
// alone: whose a private thing is (Own, which CanSeeTask and
// CanSeeList ask) and who is in a group (inSpace, SpacesFor). Elsewhere an
// owner compared with an asker's name, or the settings asked for an asker's
// groups, would give a narrowed asker its user's private place or groups
// back. Only membership.go is left out: place.go, access.go and
// placewords.go are held to this as any other file.
func TestWhatIsTheirsIsAskedInOnePlace(t *testing.T) {
	// file: the lines there that may, each said why.
	allowed := map[string][]string{
		"internal/pages/merge.go":   {`owner != "" && owner != user.Name`},                                                               // whose a draft is: its author, for the commit
		"internal/web/groupsweb.go": {"Settings().MemberOf(userOf(r).Name, g)", "s.GroupsOf(user.Name)", "s.MemberOf(user.Name, group)"}, // the Groups page: who is in which, for the person in the browser
	}
	// An owner made of an asker's name (taskmodel.UserOwner) and compared is
	// the same question as the name compared, and so is an owner's user
	// (Owner.User) compared with the name on the line that asks for it.
	asks := `(user|rq\.User|rq\.Who\(\)|userOf\(r\))\.Name`
	owner := regexp.MustCompile(`[Oo]wner [!=]= ` + asks + `|(user|rq\.User)\.Name [!=]= \w*[Oo]wner` +
		`|[Oo]wner [!=]= (\w+\.)?UserOwner\(` + asks + `\)|UserOwner\(` + asks + `\) [!=]= [\w.]*[Oo]wner` +
		`|\.User\(\)\W.*[!=]= ` + asks)
	groups := regexp.MustCompile(`(MemberOf|GroupsOf)\((user|rq\.User|rq\.Who\(\)|userOf\(r\))\.Name`)
	files, matched := packagePaths(t), map[string]bool{}
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") || name == "internal/access/membership.go" {
			continue
		}
		src, err := readGo(name)
		if err != nil {
			t.Fatal(err)
		}
		for i, line := range strings.Split(string(src), "\n") {
			if !owner.MatchString(line) && !groups.MatchString(line) {
				continue
			}
			ok := false
			for _, allow := range allowed[name] {
				if strings.Contains(line, allow) {
					ok, matched[name+": "+allow] = true, true
				}
			}
			if !ok {
				t.Errorf("%s:%d: whose it is, or who is in a group, asked outside membership.go: %s", name, i+1, strings.TrimSpace(line))
			}
		}
	}
	// An entry no line needs any more would let such a line come back unseen.
	for name, allows := range allowed {
		for _, allow := range allows {
			if !matched[name+": "+allow] {
				t.Errorf("allowed holds %s: %q, which matches no line that asks it: take it out", name, allow)
			}
		}
	}
}

// wikiName: the name e is, where it is one: Name in the files of its
// package, wiki.Name, access.Name, mcp.Name or web.Name in the others' (""
// for anything else).
func wikiName(e ast.Expr) string {
	switch x := e.(type) {
	case *ast.Ident:
		return x.Name
	case *ast.SelectorExpr:
		if id, ok := x.X.(*ast.Ident); ok && (id.Name == "wiki" || id.Name == "access" || id.Name == "mcp" || id.Name == "web") {
			return x.Sel.Name
		}
	}
	return ""
}

// letsIn: the function name makes a request's asker of the settings that let
// it in and who it is.
func letsIn(name string) bool { return name == "letIn" || name == "letInByToken" }

// letInJudgedByOneSet: why fn, where it calls letIn(s, …), may judge an
// asker by other settings than s, which the asker then carries: s given a
// value more than once; a read of the settings kept besides the one s is
// (Settings(); any at all where s is a parameter), under
// whatever name or handed on; PublicMode(), which reads them itself. A read
// asked for one thing on the spot (Settings().UploadLimit()) isn't kept.
func letInJudgedByOneSet(fset *token.FileSet, fn *ast.FuncDecl) (why []string) {
	given, params := timesGiven(fn), map[string]bool{}
	for _, p := range fn.Type.Params.List {
		for _, id := range p.Names {
			params[id.Name] = true
		}
	}
	calls, may := false, 1
	askedOf := map[ast.Expr]bool{} // x of x.Name
	var reads []*ast.CallExpr
	ast.Inspect(fn.Body, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.SelectorExpr:
			askedOf[x.X] = true
		case *ast.CallExpr:
			name := ""
			switch f := x.Fun.(type) {
			case *ast.Ident:
				name = f.Name
			case *ast.SelectorExpr:
				name = f.Sel.Name
			}
			switch {
			case letsIn(name) && len(x.Args) == 2:
				calls = true
				if s, ok := x.Args[0].(*ast.Ident); ok {
					if given[s.Name] != 1 {
						why = append(why, fmt.Sprintf("%s: %s is given a value %d times in %s: the settings that let an asker in are read once, or it may carry others", fset.Position(x.Pos()), s.Name, given[s.Name], fn.Name.Name))
					}
					if params[s.Name] {
						may = 0
					}
				}
			case name == "PublicMode":
				why = append(why, fmt.Sprintf("%s: PublicMode() reads the settings in effect in %s, which lets an asker in: PublicModeIn(s)", fset.Position(x.Pos()), fn.Name.Name))
			case name == "Settings" && !askedOf[x]:
				reads = append(reads, x)
			}
		}
		return true
	})
	if !calls {
		return nil
	}
	for i, x := range reads {
		if i >= may {
			why = append(why, fmt.Sprintf("%s: the settings are read again in %s, which lets an asker in: judge it by the set it carries (letIn(s, …))", fset.Position(x.Pos()), fn.Name.Name))
		}
	}
	return why
}

// timesGiven: how often each name is given a value in fn: as a parameter
// (its own or a function's in it), in a var or a range, by := or =.
func timesGiven(fn *ast.FuncDecl) map[string]int {
	given := map[string]int{}
	count := func(es ...ast.Expr) {
		for _, e := range es {
			if id, ok := e.(*ast.Ident); ok {
				given[id.Name]++
			}
		}
	}
	ast.Inspect(fn, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.FuncType:
			for _, p := range x.Params.List {
				for _, id := range p.Names {
					count(id)
				}
			}
		case *ast.AssignStmt:
			count(x.Lhs...)
		case *ast.ValueSpec:
			for _, id := range x.Names {
				count(id)
			}
		case *ast.RangeStmt:
			count(x.Key, x.Value)
		}
		return true
	})
	return given
}

// makesAsker: x makes an asker of a user's name: AsUser(name), asker.User(name),
// or a connection's (Less.Asker, a Grant's).
func makesAsker(f *ast.File, x *ast.CallExpr) bool {
	if wikiName(x.Fun) == "AsUser" || importedName(f, x.Fun, "zonewiki/internal/asker") == "User" {
		return true
	}
	sel, ok := x.Fun.(*ast.SelectorExpr)
	return ok && sel.Sel.Name == "Asker" && len(x.Args) == 1
}

// importedName: the name e is where it is a name of the package imported
// in f from path, written with the package's name (asker.Asker: Asker; ""
// for anything else). The packages above the wiki name the asker's type
// so, or as access.Asker (wikiName), the access layer's name for it.
func importedName(f *ast.File, e ast.Expr, path string) string {
	sel, ok := e.(*ast.SelectorExpr)
	if !ok {
		return ""
	}
	id, ok := sel.X.(*ast.Ident)
	if !ok {
		return ""
	}
	for _, im := range f.Imports {
		if p, _ := strconv.Unquote(im.Path.Value); p == path {
			name := filepath.Base(p)
			if im.Name != nil {
				name = im.Name.Name
			}
			if id.Name == name {
				return sel.Sel.Name
			}
		}
	}
	return ""
}

// isRequestsAsker: e is how the code names who asks: user, rq.User, userOf(r), rq.Who().
func isRequestsAsker(e ast.Expr) bool {
	switch x := e.(type) {
	case *ast.Ident:
		return x.Name == "user"
	case *ast.SelectorExpr:
		return x.Sel.Name == "User"
	case *ast.CallExpr:
		switch f := x.Fun.(type) {
		case *ast.Ident:
			return f.Name == "userOf"
		case *ast.SelectorExpr:
			return f.Sel.Name == "Who"
		}
	}
	return false
}

// packagePaths: the files of the folders held (heldFolders), tests too, by
// their paths from go/ (main.go, internal/pages/pages.go), for a guard that
// reads their text: the code the guards hold. A folder with none fails the
// test, so that such a guard can't pass by reading nothing there.
func packagePaths(t *testing.T) []string {
	t.Helper()
	var paths []string
	for _, dir := range heldFolders {
		names, _ := globGo(filepath.Join(dir, "*.go"))
		if len(names) == 0 {
			t.Fatalf("no Go files in %s: the guard would read nothing there", dir)
		}
		for _, name := range names {
			paths = append(paths, filepath.ToSlash(name))
		}
	}
	return paths
}
