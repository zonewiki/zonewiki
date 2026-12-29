package web

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"zonewiki/internal/people"
	"zonewiki/internal/tasklogic"
	"zonewiki/internal/taskmodel"
	"zonewiki/internal/wiki/wikitest"
)

// commentWhoseAsk: the status of method on what is at path under the task of
// commentNoIDFile ("" the task itself), asked by who.
func commentWhoseAsk(nw taskNewsWiki, who, method, path, body string) int {
	w := httptest.NewRecorder()
	nw.mux.ServeHTTP(w, withUser(httptest.NewRequest(method, "/api/tasks/"+commentNoIDTask+path, strings.NewReader(body)), who))
	return w.Code
}

// commentWhoseKept: each of these requests by who is refused and leaves the
// file at path as it is.
func commentWhoseKept(t *testing.T, nw taskNewsWiki, path, who string, asks [][3]string) {
	t.Helper()
	before, err := suiteStoreRead(nw.sv.wk, path)
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range asks {
		if code := commentWhoseAsk(nw, who, a[0], a[1], a[2]); code < 400 || code >= 500 {
			t.Errorf("%s %s %s: %d, want a refusal", a[0], a[1], a[2], code)
		}
		if now, err := suiteStoreRead(nw.sv.wk, path); now != before || err != nil {
			t.Fatalf("%s %s %s: the file changed: %v\n%s", a[0], a[1], a[2], err, now)
		}
	}
}

// A by written by hand that is no text names someone all the same: the
// comment is not no one's, so nobody but its space's owners changes it, by
// its id, in the file or made, or by an undo made up.
func TestACommentByNoReadableNameIsNotAnyones(t *testing.T) {
	t.Parallel()
	for _, by := range []string{`5`, `true`, `["bob"]`, `[]`, `{"name": "bob"}`, `null`} {
		t.Run(by, func(t *testing.T) {
			nw := newTaskNewsWiki(t)
			for _, id := range []string{`"id": "c1", `, ``} {
				path := commentNoIDFile(t, nw, `{`+id+`"at": "2026-01-02T10:00", "by": `+by+`, "text": "Theirs"}`)
				cid := commentNoIDRead(t, nw, "alice")
				commentWhoseKept(t, nw, path, "alice", [][3]string{
					{http.MethodPut, "/comments/" + cid, `{"text": "Changed", "was": {"text": "Theirs"}}`},
					{http.MethodDelete, "/comments/" + cid, ""},
					{http.MethodPut, "", `{"undo": {"comment": {"id": "` + cid + `", "at": "2026-01-02T10:00", "text": "Changed", "after": ""}}}`},
				})
			}
		})
	}
}

// No id a request makes up reaches bob's comment, whatever it says the
// comment was: not one there twice, first or second, none, or no id at all.
func TestNoIDMadeUpReachesAnothersComment(t *testing.T) {
	t.Parallel()
	const (
		bobs  = `{"id": "c1", "at": "", "by": "bob", "text": "Bob's"}`
		bare  = `{"at": "", "by": "bob", "text": "Bob's"}`
		was   = `"was": {"at": "", "text": "Bob's"}`
		empty = `"was": {"at": "", "text": ""}`
	)
	made := tasklogic.NamedComments([]taskmodel.Comment{{Text: "Bob's"}})[0].ID
	var asks [][3]string
	for _, cid := range []string{"c1", "c2", made, "", "%20", "%0A", "..%2Fc1", strings.Repeat("a", 65)} {
		for _, w := range []string{was, empty, `"was": null`} {
			asks = append(asks, [3]string{http.MethodPut, "/comments/" + cid, `{"text": "Changed", ` + w + `}`},
				[3]string{http.MethodDelete, "/comments/" + cid, `{` + w + `}`})
		}
	}
	for _, comments := range []string{bobs, bobs + "," + bobs, bare, bare + "," + bare, bobs + "," + bare} {
		nw := newTaskNewsWiki(t)
		commentWhoseKept(t, nw, commentNoIDFile(t, nw, comments), "carol", asks)
	}
}

// Another comment added meanwhile, one of the same text too, writes each its
// id: a change by the id read before still reaches its comment alone.
func TestAChangeOfACommentWithoutAnIDAfterAnotherWasAdded(t *testing.T) {
	t.Parallel()
	nw := newTaskNewsWiki(t)
	commentNoIDFile(t, nw, `{"at": "", "text": "By hand"}`)
	cid := commentNoIDRead(t, nw, "alice")
	nw.ask("bob", "POST", "/api/tasks/"+commentNoIDTask+"/comments", `{"text": "By hand"}`)
	nw.ask("alice", "PUT", "/api/tasks/"+commentNoIDTask+"/comments/"+cid, `{"text": "Changed", "was": {"text": "By hand"}}`)
	if cs := nw.sv.wk.Access.TaskFiles.Find(commentNoIDTask).Comments; len(cs) != 2 || cs[0].Text != "Changed" || cs[1].Text != "By hand" || cs[1].By != "bob" {
		t.Errorf("%+v", cs)
	}
}

// Who only reads a space changes no comment there, no one's either.
func TestAReaderChangesNoCommentWithoutAnID(t *testing.T) {
	t.Parallel()
	pw := people.HashPassword("p")
	wk, _ := wikitest.ConfigWikiSpaces(t, "[user alice]\npassword = "+pw+"\n[user bob]\npassword = "+pw+"\n", map[string]string{"dev": "title = Dev\nmembers = alice:owns, bob:reads\n"})
	nw := taskNewsWiki{t: t, sv: web(wk), mux: http.NewServeMux()}
	nw.sv.tasksRoutes(nw.mux)
	path := wk.Access.TaskFiles.OpenPath(taskmodel.SpaceOwner("dev"))
	suiteByHand(t, wk, path, `[{"id": "`+commentNoIDTask+`", "title": "Shop", "comments": [{"at": "", "text": "By hand"}]}]`)
	comment := "/comments/" + tasklogic.NamedComments([]taskmodel.Comment{{Text: "By hand"}})[0].ID
	commentWhoseKept(t, nw, path, "bob", [][3]string{{http.MethodPut, comment, `{"text": "Changed"}`}, {http.MethodDelete, comment, ""}})
	if code := commentWhoseAsk(nw, "alice", http.MethodPut, comment, `{"text": "Changed"}`); code != 200 {
		t.Error("its owner:", code)
	}
}
