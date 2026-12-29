package web

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"zonewiki/internal/tasklogic"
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

// commentNoIDAsk: the status and the answer to method on the comment cid of
// the task, asked by who.
func commentNoIDAsk(nw taskNewsWiki, who, method, cid, body string) (int, string) {
	w := httptest.NewRecorder()
	nw.mux.ServeHTTP(w, withUser(httptest.NewRequest(method, "/api/tasks/"+commentNoIDTask+"/comments/"+cid, strings.NewReader(body)), who))
	return w.Code, w.Body.String()
}

// commentNoIDRead: the id the API tells who for the task's first comment.
func commentNoIDRead(t *testing.T, nw taskNewsWiki, who string) string {
	t.Helper()
	var tasks []struct{ Comments []taskmodel.Comment }
	if err := json.Unmarshal([]byte(nw.ask(who, "GET", "/api/tasks", "")), &tasks); err != nil || len(tasks) != 1 || tasks[0].Comments[0].ID == "" {
		t.Fatal(tasks, err)
	}
	return tasks[0].Comments[0].ID
}

// A comment written by hand without an id is changed and deleted by the one
// the API told for it, which reading writes nowhere. Whose it may be is asked
// as of any comment: one by no one is anyone's who writes the task, bob's is
// bob's alone. Refused, the file stays as it was. An id two have is refused
// after another write too, which gives both a new one: it takes neither for
// the other.
func TestACommentWithoutAnIDIsChanged(t *testing.T) {
	t.Parallel()
	const (
		noOnes = `{"at": "2026-01-02T10:00", "text": "By hand"}`
		bobs   = `{"at": "2026-01-02T10:00", "text": "By hand", "by": "bob"}`
		other  = `{"at": "2026-01-02T10:01", "text": "Other"}`
		edit   = `{"text": "Changed", "was": {"text": "By hand"}}`
	)
	stored := `{"id": "` + tasklogic.NamedComments([]taskmodel.Comment{{At: "2026-01-02T10:00", Text: "By hand"}})[0].ID + `", "at": "2026-01-02T10:00", "text": "Changed"}`
	for name, tc := range map[string]struct {
		who, method, comments, since, body string // since: the comments once they were read, "" the same
		code                               int
		want                               string // each comment left, "by: text", the read one's with a *; "" where refused
	}{
		"an edit":               {"alice", "PUT", noOnes + "," + other, "", edit, 200, "*: Changed|: Other"},
		"a delete":              {"alice", "DELETE", noOnes + "," + other, "", "", 200, ": Other"},
		"its author's edit":     {"bob", "PUT", bobs, "", edit, 200, "*bob: Changed"},
		"another's edit":        {"alice", "PUT", bobs, "", edit, 403, ""},
		"another's delete":      {"carol", "DELETE", bobs, "", "", 403, ""},
		"changed since":         {"alice", "PUT", noOnes, other, edit, 404, ""},
		"a delete, changed":     {"alice", "DELETE", noOnes, other, "", 404, ""},
		"twice, one is another": {"alice", "DELETE", noOnes + "," + bobs, "", "", 409, ""},
		"twice, one is stored":  {"alice", "DELETE", noOnes + "," + stored, "", "", 409, ""},
		"no text it was":        {"alice", "PUT", noOnes, "", `{"text": "Changed", "was": {"at": ""}}`, 400, ""},
		"was is no comment":     {"alice", "PUT", noOnes, "", `{"text": "Changed", "was": "By hand"}`, 400, ""},
	} {
		t.Run(name, func(t *testing.T) {
			nw := newTaskNewsWiki(t)
			path := commentNoIDFile(t, nw, tc.comments)
			cid := commentNoIDRead(t, nw, tc.who)
			if c := nw.sv.wk.Access.TaskFiles.Find(commentNoIDTask).Comments[0]; c.ID != "" {
				t.Error("read, and written:", c)
			}
			if tc.since != "" {
				path = commentNoIDFile(t, nw, tc.since)
			}
			before, err := suiteStoreRead(nw.sv.wk, path)
			if err != nil {
				t.Fatal(err)
			}
			code, answer := commentNoIDAsk(nw, tc.who, tc.method, cid, tc.body)
			if code != tc.code {
				t.Fatalf("%d %s, want %d", code, answer, tc.code)
			}
			if tc.want == "" {
				if now, err := suiteStoreRead(nw.sv.wk, path); now != before || err != nil {
					t.Error("refused, and the file changed", err)
				}
				if tc.code == 409 {
					nw.ask("alice", "POST", "/api/tasks/"+commentNoIDTask+"/comments", `{"text": "New"}`)
					code, answer := commentNoIDAsk(nw, tc.who, tc.method, cid, tc.body)
					if left := nw.sv.wk.Access.TaskFiles.Find(commentNoIDTask).Comments; code != 404 || len(left) != 3 {
						t.Errorf("after another write: %d %s, left %+v", code, answer, left)
					}
				}
				return
			}
			var left []string
			for _, c := range nw.sv.wk.Access.TaskFiles.Find(commentNoIDTask).Comments {
				mark := ""
				if c.ID == cid {
					mark = "*"
				}
				left = append(left, mark+c.By+": "+c.Text)
			}
			if got := strings.Join(left, "|"); got != tc.want {
				t.Errorf("%s, want %s", got, tc.want)
			}
		})
	}
}

// A deleted comment without an id comes back by the undo its delete answered,
// under the id it was read with, as no one's or its author's, not as who
// deleted it.
func TestAnUndoneDeleteOfACommentWithoutAnIDKeepsItsAuthor(t *testing.T) {
	t.Parallel()
	nw := newTaskNewsWiki(t)
	commentNoIDFile(t, nw, `{"at": "", "text": "By hand"}`)
	cid := commentNoIDRead(t, nw, "alice")
	code, answer := commentNoIDAsk(nw, "alice", http.MethodDelete, cid, "")
	var deleted struct{ Undo json.RawMessage }
	if err := json.Unmarshal([]byte(answer), &deleted); err != nil || code != 200 || deleted.Undo == nil {
		t.Fatal(code, answer, err)
	}
	nw.ask("alice", "PUT", "/api/tasks/"+commentNoIDTask, `{"undo": `+string(deleted.Undo)+`}`)
	if cs := nw.sv.wk.Access.TaskFiles.Find(commentNoIDTask).Comments; len(cs) != 1 || cs[0].By != "" || cs[0].ID != cid {
		t.Errorf("%+v", cs)
	}
}

// Who can't see the task learns nothing by the id a comment's time and text
// make: right, wrong or one there twice, the answer is that of a task that
// isn't there.
func TestACommentWithoutAnIDIsNotToldToWhoCantSeeTheTask(t *testing.T) {
	t.Parallel()
	nw := newTaskNewsWiki(t)
	const one = `{"at": "", "text": "By hand"}`
	path := nw.sv.wk.Access.TaskFiles.OpenPath(taskmodel.UserOwner("alice"))
	suiteByHand(t, nw.sv.wk, path, `[{"id": "`+commentNoIDTask+`", "title": "Shop", "comments": [`+one+`, {"at": "", "text": "Twice"}, {"at": "", "text": "Twice"}]}]`)
	for _, c := range tasklogic.NamedComments([]taskmodel.Comment{{Text: "By hand"}, {Text: "Twice"}, {Text: "Other"}}) {
		for _, method := range []string{"PUT", "DELETE"} {
			if code, answer := commentNoIDAsk(nw, "bob", method, c.ID, `{"text": "Mine"}`); code != 404 {
				t.Errorf("%s %s: %d %s", method, c.Text, code, answer)
			}
		}
	}
	if code, answer := commentNoIDAsk(nw, "alice", "PUT", commentNoIDRead(t, nw, "alice"), `{"text": "Mine"}`); code != 200 {
		t.Errorf("its user: %d %s", code, answer)
	}
}
