package main

import (
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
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
//   - asUser(name) is the person themselves, with all they may: only for
//     a user Zonewiki knows by name and asks about (whom a task is given to,
//     who gets a mail, who loses a page in a move), in the functions listed
//     here. A new one is added to the list after a look at where its name
//     comes from: never from a request.
//   - Nothing makes an asker again from an asker's name (asUser(x.Name)),
//     which would give a narrowed asker everything back.
func TestAskersAreMadeInFewPlaces(t *testing.T) {
	// Where asUser is called, and for whom.
	asUserIn := []string{
		"applyAssignee",        // the new assignee: do they see the task's list
		"assigneeGone",         // a task's assignee: do they still see its list
		"assignedOutside",      // tasks' assignees: whom a list narrowed, or tasks moved into it, would leave out
		"canHaveNews",          // a user, by their seen-file: the tasks that can have news for them
		"digestFor",            // who the morning's mail goes to: what is new for them, of what they see
		"followersSeen",        // a follower: do they see the task
		"logMentions",          // who is mentioned: do they see the task's list
		"losers",               // each of a place's people: are they in the other place too
		"placeSeers",           // each user: are they in the place
		"tasksEveryReaderSees", // a private place's user, without groups, or no one: the tasks a page's text names, for the search index; the asker isn't handed out
		"tellAssigned",         // the assignee: do they see the task, before a mail
		"tellComment",          // who has or gave the task: do they see it, before a mail
		"tellMentioned",        // who was mentioned: do they see the task, before a mail
		"tellMentions",         // who a page names: do they see the page, before a note and a mail
		"withUser",             // a session's user, or a visitor
		"mcpAuthorized",        // an MCP token's user: a token is of no connection
	}
	// Where an asker is written out as a literal with a name.
	askerMakers := []string{"asker"} // less.asker: a connection's, from what its user gave it less

	fset := token.NewFileSet()
	files, _ := filepath.Glob("*.go")
	var uses, literals []string
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, name, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range f.Decls {
			fn, ok := d.(*ast.FuncDecl)
			if !ok || fn.Body == nil || fn.Name.Name == "asUser" {
				continue
			}
			ast.Inspect(fn.Body, func(n ast.Node) bool {
				switch x := n.(type) {
				case *ast.CallExpr:
					if id, ok := x.Fun.(*ast.Ident); ok && id.Name == "asUser" && len(x.Args) == 1 {
						if !slices.Contains(uses, fn.Name.Name) {
							uses = append(uses, fn.Name.Name)
						}
						// asUser(user.Name), asUser(rq.user.Name), asUser(userOf(r).Name)
						if sel, ok := x.Args[0].(*ast.SelectorExpr); ok && sel.Sel.Name == "Name" && isRequestsAsker(sel.X) {
							t.Errorf("%s: an asker made again from an asker's name, which gives a narrowed one everything back", fset.Position(x.Pos()))
						}
					}
				case *ast.CompositeLit:
					if id, ok := x.Type.(*ast.Ident); ok && id.Name == "asker" && len(x.Elts) > 0 {
						if !slices.Contains(literals, fn.Name.Name) {
							literals = append(literals, fn.Name.Name)
						}
					}
				}
				return true
			})
		}
	}
	slices.Sort(uses)
	slices.Sort(asUserIn)
	if !reflect.DeepEqual(uses, asUserIn) {
		t.Errorf("asUser is called in\n  %v\nand the list here says\n  %v\nA new one: where does its name come from? Never from a request (userOf(r)).", uses, asUserIn)
	}
	if !reflect.DeepEqual(literals, askerMakers) {
		t.Errorf("an asker is written out with its fields in %v, and the list here says %v: a request's asker is made where its token is checked", literals, askerMakers)
	}
}

// What an asker was given less (docs/spec/mcp.md, Connections given less)
// holds because the questions it changes are answered in go/membership.go
// alone: whose a private thing is (place.own, which canSeeTask and
// canSeeList ask) and who is in a group (inGroup, groupsFor). Elsewhere an
// owner compared with an asker's name, or the settings asked for an asker's
// groups, would give a narrowed asker its user's private place or groups
// back. Only membership.go is left out: place.go, access.go and
// placewords.go are held to this as any other file.
func TestWhatIsTheirsIsAskedInOnePlace(t *testing.T) {
	// file: the lines there that may, each said why.
	allowed := map[string][]string{
		"merge.go":      {`owner != "" && owner != user.Name`},                                                                                                 // whose a draft is: its author, for the commit
		"tasksyntax.go": {`t.Assignee == user.Name || t.Owner == taskmodel.UserOwner(user.Name)`},                                                              // "me" in a filter, of tasks already seen
		"groupsweb.go":  {"latestSettings().memberOf(userOf(r).Name, g)", "s.groupsOf(user.Name)", "s.memberOf(user.Name, g)", "s.memberOf(user.Name, group)"}, // the Groups page: who is in which, for the person in the browser
	}
	// An owner made of an asker's name (taskmodel.UserOwner) and compared is
	// the same question as the name compared, and so is an owner's user
	// (Owner.User) compared with the name on the line that asks for it.
	asks := `(user|rq\.user|rq\.who\(\)|userOf\(r\))\.Name`
	owner := regexp.MustCompile(`[Oo]wner [!=]= ` + asks + `|(user|rq\.user)\.Name [!=]= \w*[Oo]wner` +
		`|[Oo]wner [!=]= (\w+\.)?UserOwner\(` + asks + `\)|UserOwner\(` + asks + `\) [!=]= [\w.]*[Oo]wner` +
		`|\.User\(\)\W.*[!=]= ` + asks)
	groups := regexp.MustCompile(`(memberOf|groupsOf)\((user|rq\.user|rq\.who\(\)|userOf\(r\))\.Name`)
	files, _ := filepath.Glob("*.go")
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") || name == "membership.go" {
			continue
		}
		src, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		for i, line := range strings.Split(string(src), "\n") {
			if !owner.MatchString(line) && !groups.MatchString(line) {
				continue
			}
			if !slices.ContainsFunc(allowed[name], func(ok string) bool { return strings.Contains(line, ok) }) {
				t.Errorf("%s:%d: whose it is, or who is in a group, asked outside membership.go: %s", name, i+1, strings.TrimSpace(line))
			}
		}
	}
}

// isRequestsAsker: e is how the code names who asks: user, rq.user, userOf(r), rq.who().
func isRequestsAsker(e ast.Expr) bool {
	switch x := e.(type) {
	case *ast.Ident:
		return x.Name == "user"
	case *ast.SelectorExpr:
		return x.Sel.Name == "user"
	case *ast.CallExpr:
		switch f := x.Fun.(type) {
		case *ast.Ident:
			return f.Name == "userOf"
		case *ast.SelectorExpr:
			return f.Sel.Name == "who"
		}
	}
	return false
}

// An asker put where a name is written reads as the name.
func TestAnAskerIsWrittenAsItsName(t *testing.T) {
	a := asker{Name: "alice", ReadOnly: true}
	if b, _ := json.Marshal(map[string]any{"me": a}); string(b) != `{"me":"alice"}` {
		t.Errorf("in JSON: %s", b)
	}
	if s := "by " + a.String(); s != "by alice" {
		t.Error(s)
	}
}
