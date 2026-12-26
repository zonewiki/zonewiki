package web

import (
	"bytes"
	"encoding/json"
	"os"
	"regexp"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/shared"
	"zonewiki/internal/taskmodel"
	"zonewiki/internal/tasksyntax"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

const writerCasesFile = "../../testdata/writer_cases.json"

// writerCase: a wiki of writer_cases.json: the member lists of its main
// space and of the made space orchard, who looks at the page (in sharing
// mode or not), what the page is told then, and of some lists who can be
// given a task there, who still has theirs, and why not ("reads", "not in
// it", "either" where the page can't tell; none for who can be given no
// task anywhere, or none in a private place). Page, where it is given, is
// what the browser answers instead ("can", "has" or both), PageBecause why:
// its test reads them.
type writerCase struct {
	Name, Main, Orchard, Asks string
	Sharing                   bool
	PageBecause               string `json:"page_because"`
	Told                      json.RawMessage
	Answers                   []struct {
		List, Who, Why string
		Can, Has       bool
		Page           map[string]bool
	}
}

// Who can have a task, by the server (WritesIn, as ApplyAssignee asks it,
// and AssigneeGone) and by the browser (writesIn, assigneeGone and
// notWriterWhy in public/tasks-core.js, TestWriterCases in
// tests/test_tasks_core.py): one table of cases. The browser goes by what
// the page is told, which names no more people than it must (WritersSaid),
// so that part of a case is the server's own answer, which this writes (in
// go/; check the differences the test names first):
//
//	../run.sh ask env ZONE_WRITERS_UPDATE=1 go test -count=1 -run 'TestWriterCases$' ./internal/web
//
// A new case has "told": null on a line of its own until then.
func TestWriterCases(t *testing.T) {
	t.Parallel()
	raw, err := os.ReadFile(writerCasesFile)
	if err != nil {
		t.Fatal(err)
	}
	var cases []writerCase
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&cases); err != nil {
		t.Fatal(err)
	}
	update := os.Getenv("ZONE_WRITERS_UPDATE") == "1"
	told := make([][]byte, len(cases))
	for i, c := range cases {
		t.Run(c.Name, func(t *testing.T) {
			sv := writerCaseWiki(t, c)
			told[i] = writerCaseTold(t, sv, c)
			if !bytes.Equal(told[i], c.Told) {
				say := t.Errorf
				if update {
					say = t.Logf
				}
				say("the page is told\n%s\nand the case says\n%s", told[i], c.Told)
			}
			checkWriterCase(t, sv, c)
		})
	}
	if update && !t.Failed() {
		writeWriterCasesTold(t, raw, told)
	}
}

// writerCaseWiki: the wiki of c: ann, ben, cat and dan are editors, vic a
// viewer and gus disabled; ann has a private space journal.
func writerCaseWiki(t *testing.T, c writerCase) *Server {
	t.Helper()
	wk := wikitest.New(t, nil)
	gitDoorSpaceFile(t, wk, place.MainSpaceFile, "members = "+c.Main+"\n")
	gitDoorSpaceFile(t, wk, "orchard", "members = "+c.Orchard+"\n")
	gitDoorSpaceFile(t, wk, "~ann/journal", "title = Journal\n")
	wikitest.WithUsers(t, wk, "ann", "ben", "cat", "dan", "vic", "gus")
	users := wk.Store.Settings().Users
	users["vic"].Role, users["gus"].Disabled = people.RoleViewer, true
	wikitest.FileSettings(t, wk) // the spaces' files taken up with them
	return web(wk)
}

// writerCaseOwner: whose the list ref is to who asks, "" their Inbox.
func writerCaseOwner(t *testing.T, sv *Server, asks, ref string) (taskmodel.Owner, string) {
	t.Helper()
	inbox := sv.wk.Tasks.InboxOwner(access.AsUser(asks))
	if ref == "" {
		return inbox, ""
	}
	owner, name, ok := tasksyntax.AddressedList(ref, taskmodel.SharedOwner(), inbox)
	if !ok {
		t.Fatalf("%q names no list", ref)
	}
	return owner, name
}

// writerCaseTold: what the page is told of people as c.Asks looks at it, as
// JSON: GET /api/tasks/assignable's answer (peopleToAssign), and the members
// of c's lists as the page's lists say them (listChoiceOf).
func writerCaseTold(t *testing.T, sv *Server, c writerCase) []byte {
	t.Helper()
	user := access.AsUser(c.Asks)
	told, members := sv.peopleToAssign(c.Sharing, user), map[string][]string{}
	for _, a := range c.Answers {
		owner, name := writerCaseOwner(t, sv, c.Asks, a.List)
		l := wiki.ListInfo{Name: name, Ref: a.List, Owner: owner}
		if in := sv.listChoiceOf(&shared.Req{User: user, Sharing: c.Sharing}, l, "").Members; len(in) > 0 {
			members[a.List] = in
		}
	}
	told["members"] = members
	out, err := json.Marshal(told)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// checkWriterCase: the server's answers are c's: whom c.Asks can give a
// task of each list to, and what the refusal says else (ApplyAssignee), and
// who still has one (AssigneeGone).
func checkWriterCase(t *testing.T, sv *Server, c writerCase) {
	t.Helper()
	says := map[string]string{"reads": " only reads the space ", "not in it": " isn't in the space "}
	for _, a := range c.Answers {
		owner, name := writerCaseOwner(t, sv, c.Asks, a.List)
		who, _ := json.Marshal(a.Who)
		err := sv.wk.Tasks.ApplyAssignee(access.AsUser(c.Asks), &access.Task{Owner: owner, List: name}, jsonobj.Obj{"assignee": who})
		if (err == nil) != a.Can {
			t.Errorf("%q: a task given to %s: %v, want it taken: %v", a.List, a.Who, err, a.Can)
		}
		why := ""
		for word, text := range says {
			if err != nil && strings.Contains(err.Error(), text) {
				why = word
			}
		}
		if a.Why != why && (a.Why != "either" || why == "") {
			t.Errorf("%q: a task given to %s is refused as %q (%v), want %q", a.List, a.Who, why, err, a.Why)
		}
		if has := !sv.wk.Tasks.AssigneeGone(&access.Task{Owner: owner, List: name, Assignee: a.Who}); has != a.Has {
			t.Errorf("%q: %s still has a task: %v, want %v", a.List, a.Who, has, a.Has)
		}
	}
}

// writeWriterCasesTold: the cases' file raw with told, one of each case in
// their order, in the place of its lines "told"; the rest stays as written.
func writeWriterCasesTold(t *testing.T, raw []byte, told [][]byte) {
	t.Helper()
	line, i := regexp.MustCompile(`(?m)^  "told": .*,$`), 0
	if n := len(line.FindAll(raw, -1)); n != len(told) {
		t.Fatalf("%s has %d lines \"told\" for %d cases", writerCasesFile, n, len(told))
	}
	out := line.ReplaceAllFunc(raw, func([]byte) []byte {
		i++
		return []byte(`  "told": ` + string(told[i-1]) + ",")
	})
	if err := os.WriteFile(writerCasesFile, out, 0o644); err != nil {
		t.Fatal(err)
	}
}
