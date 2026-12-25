package web

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"zonewiki/internal/taskmodel"
)

const commentNoIDTask = "6f9619ff-8b86-4d11-b42d-00c04fc964ff"

// commentNoIDFile puts a shared task with the comments, as a hand wrote
// them, into its file, whose path it gives.
func commentNoIDFile(t *testing.T, nw taskNewsWiki, comments string) (path string) {
	t.Helper()
	path = nw.sv.wk.Access.TaskFiles.OpenPath(taskmodel.SharedOwner())
	suiteByHand(t, nw.sv.wk, path, `[{"id": "`+commentNoIDTask+`", "title": "Shop", "comments": [`+comments+`]}]`)
	return path
}

// commentNoIDAsk: the status and the answer to method on the comment c1 of
// the task, asked by who.
func commentNoIDAsk(nw taskNewsWiki, who, method, body string) (int, string) {
	w := httptest.NewRecorder()
	nw.mux.ServeHTTP(w, withUser(httptest.NewRequest(method, "/api/tasks/"+commentNoIDTask+"/comments/c1", strings.NewReader(body)), who))
	return w.Code, w.Body.String()
}

// An edit of a comment written by hand without an id changes that one, and
// adds none beside it; a delete takes it away. Whose it may be is asked as
// of any comment: one by no one is anyone's who writes the task, bob's is
// bob's alone. Refused, the file stays as it was.
func TestACommentWithoutAnIDIsChanged(t *testing.T) {
	const (
		noOnes = `{"at": "2026-01-02T10:00", "text": "By hand"}`
		bobs   = `{"at": "2026-01-02T10:00", "text": "By hand", "by": "bob"}`
		other  = `{"at": "2026-01-02T10:01", "text": "Other"}`
		was    = `"was": {"at": "2026-01-02T10:00", "text": "By hand"}`
	)
	for name, tc := range map[string]struct {
		who, method, comments, body string
		code                        int
		want                        string // each comment left, "id by: text"; "" where refused
	}{
		"an edit":               {"alice", "PUT", noOnes + "," + other, `{"text": "Changed", ` + was + `}`, 200, "c1 : Changed|? : Other"},
		"a delete":              {"alice", "DELETE", noOnes + "," + other, `{` + was + `}`, 200, "? : Other"},
		"its author's edit":     {"bob", "PUT", bobs, `{"text": "Changed", ` + was + `}`, 200, "c1 bob: Changed"},
		"another's edit":        {"alice", "PUT", bobs, `{"text": "Changed", ` + was + `}`, 403, ""},
		"another's delete":      {"carol", "DELETE", bobs, `{` + was + `}`, 403, ""},
		"changed since":         {"alice", "PUT", other, `{"text": "Changed", ` + was + `}`, 409, ""},
		"a delete, changed":     {"alice", "DELETE", other, `{` + was + `}`, 409, ""},
		"twice":                 {"alice", "PUT", noOnes + "," + noOnes, `{"text": "Changed", ` + was + `}`, 409, ""},
		"twice, one is another": {"alice", "DELETE", noOnes + "," + bobs, `{` + was + `}`, 409, ""},
		"not said which":        {"alice", "DELETE", noOnes, "", 404, ""},
		"no text to tell it by": {"alice", "PUT", noOnes, `{"text": "Changed", "was": {"at": ""}}`, 400, ""},
		"was is no comment":     {"alice", "DELETE", noOnes, `{"was": "By hand"}`, 400, ""},
	} {
		t.Run(name, func(t *testing.T) {
			nw := newTaskNewsWiki(t)
			path := commentNoIDFile(t, nw, tc.comments)
			before, err := suiteStoreRead(nw.sv.wk, path)
			if err != nil {
				t.Fatal(err)
			}
			code, answer := commentNoIDAsk(nw, tc.who, tc.method, tc.body)
			if code != tc.code {
				t.Fatalf("%d %s, want %d", code, answer, tc.code)
			}
			if tc.want == "" {
				if now, err := suiteStoreRead(nw.sv.wk, path); now != before || err != nil {
					t.Error("refused, and the file changed", err)
				}
				return
			}
			var left []string
			for _, c := range nw.sv.wk.Access.TaskFiles.Find(commentNoIDTask).Comments {
				id := c.ID
				if id != "" && id != "c1" {
					id = "?"
				}
				left = append(left, id+" "+c.By+": "+c.Text)
			}
			if got := strings.Join(left, "|"); got != tc.want {
				t.Errorf("%s, want %s", got, tc.want)
			}
		})
	}
}

// A deleted comment without an id comes back by the undo (the comments sent
// whole, it under the id its delete gave) as no one's or its author's, not
// as who deleted it.
func TestAnUndoneDeleteOfACommentWithoutAnIDKeepsItsAuthor(t *testing.T) {
	nw := newTaskNewsWiki(t)
	commentNoIDFile(t, nw, `{"at": "", "text": "By hand"}`)
	if code, answer := commentNoIDAsk(nw, "alice", http.MethodDelete, `{"was": {"at": "", "text": "By hand"}}`); code != 200 {
		t.Fatal(code, answer)
	}
	nw.ask("alice", "PUT", "/api/tasks/"+commentNoIDTask, `{"comments": [{"id": "c1", "at": "", "text": "By hand"}]}`)
	if cs := nw.sv.wk.Access.TaskFiles.Find(commentNoIDTask).Comments; len(cs) != 1 || cs[0].By != "" || cs[0].ID != "c1" {
		t.Errorf("%+v", cs)
	}
}

// Who can't see the task learns nothing by a comment's text: right, wrong or
// one there twice, the answer is that of a task that isn't there.
func TestACommentWithoutAnIDIsNotToldToWhoCantSeeTheTask(t *testing.T) {
	nw := newTaskNewsWiki(t)
	const one = `{"at": "", "text": "By hand"}`
	path := nw.sv.wk.Access.TaskFiles.OpenPath(taskmodel.UserOwner("alice"))
	suiteByHand(t, nw.sv.wk, path, `[{"id": "`+commentNoIDTask+`", "title": "Shop", "comments": [`+one+`, {"at": "", "text": "Twice"}, {"at": "", "text": "Twice"}]}]`)
	for _, text := range []string{"By hand", "Twice", "Other"} {
		for _, method := range []string{"PUT", "DELETE"} {
			if code, answer := commentNoIDAsk(nw, "bob", method, `{"text": "Mine", "was": {"at": "", "text": "`+text+`"}}`); code != 404 {
				t.Errorf("%s %s: %d %s", method, text, code, answer)
			}
		}
	}
	if code, answer := commentNoIDAsk(nw, "alice", "PUT", `{"text": "Mine", "was": `+one+`}`); code != 200 {
		t.Errorf("its user: %d %s", code, answer)
	}
}

// The id a request chooses reaches no other comment past its author's rule:
// bob's own id is bob's comment, whatever was says, and the undo's list puts
// no words under bob's name by way of an id given so.
func TestTheIDGivenTakesNoOnesComment(t *testing.T) {
	nw := newTaskNewsWiki(t)
	const mine, bobs = `{"at": "", "text": "By hand"}`, `{"id": "c1", "at": "", "text": "Bob's", "by": "bob"}`
	commentNoIDFile(t, nw, mine+","+bobs)
	for _, method := range []string{"PUT", "DELETE"} {
		if code, answer := commentNoIDAsk(nw, "carol", method, `{"text": "Changed", "was": `+mine+`}`); code != 403 {
			t.Errorf("%s: %d %s", method, code, answer)
		}
	}
	commentNoIDFile(t, nw, mine)
	if code, answer := commentNoIDAsk(nw, "carol", "PUT", `{"text": "Changed", "was": `+mine+`}`); code != 200 {
		t.Fatal(code, answer)
	}
	nw.ask("carol", "PUT", "/api/tasks/"+commentNoIDTask, `{"comments": [{"id": "c1", "at": "", "text": "Changed", "by": "bob"}]}`)
	if cs := nw.sv.wk.Access.TaskFiles.Find(commentNoIDTask).Comments; len(cs) != 1 || cs[0].By == "bob" {
		t.Errorf("%+v", cs)
	}
}
