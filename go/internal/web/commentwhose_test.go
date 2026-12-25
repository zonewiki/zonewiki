package web

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"zonewiki/internal/people"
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
// its id, by its time and text, or by the list sent whole.
func TestACommentByNoReadableNameIsNotAnyones(t *testing.T) {
	const was = `"was": {"at": "2026-01-02T10:00", "text": "Theirs"}`
	for _, by := range []string{`5`, `true`, `["bob"]`, `[]`, `{"name": "bob"}`, `null`} {
		t.Run(by, func(t *testing.T) {
			nw := newTaskNewsWiki(t)
			for _, id := range []string{`"id": "c1", `, ``} {
				path := commentNoIDFile(t, nw, `{`+id+`"at": "2026-01-02T10:00", "by": `+by+`, "text": "Theirs"}`)
				commentWhoseKept(t, nw, path, "alice", [][3]string{
					{http.MethodPut, "/comments/c1", `{"text": "Changed", ` + was + `}`},
					{http.MethodDelete, "/comments/c1", `{` + was + `}`},
					{http.MethodPut, "", `{"comments": []}`},
					{http.MethodPut, "", `{"comments": [{"id": "c1", "at": "2026-01-02T10:00", "text": "Changed"}]}`},
				})
			}
		})
	}
}

// No id a request makes up reaches bob's comment, whatever it says the
// comment was: not one there twice, first or second, none, or no id at all.
func TestNoIDMadeUpReachesAnothersComment(t *testing.T) {
	const (
		bobs  = `{"id": "c1", "at": "", "by": "bob", "text": "Bob's"}`
		bare  = `{"at": "", "by": "bob", "text": "Bob's"}`
		was   = `"was": {"at": "", "text": "Bob's"}`
		empty = `"was": {"at": "", "text": ""}`
	)
	var asks [][3]string
	for _, cid := range []string{"c1", "c2", "", "%20", "%0A", "..%2Fc1", strings.Repeat("a", 65)} {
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

// Another comment added meanwhile gives each an id: a change told by time
// and text is refused then, and no comment is lost or changed.
func TestAChangeOfACommentWithoutAnIDAfterAnotherWasAdded(t *testing.T) {
	const was = `"was": {"at": "", "text": "By hand"}`
	nw := newTaskNewsWiki(t)
	path := commentNoIDFile(t, nw, `{"at": "", "text": "By hand"}`)
	nw.ask("bob", "POST", "/api/tasks/"+commentNoIDTask+"/comments", `{"text": "By hand"}`)
	commentWhoseKept(t, nw, path, "alice", [][3]string{
		{http.MethodPut, "/comments/c1", `{"text": "Changed", ` + was + `}`},
		{http.MethodDelete, "/comments/c1", `{` + was + `}`},
	})
}

// Who only reads a space changes no comment there, no one's either.
func TestAReaderChangesNoCommentWithoutAnID(t *testing.T) {
	pw := people.HashPassword("p")
	wk, _ := wikitest.ConfigWikiSpaces(t, "[user alice]\npassword = "+pw+"\n[user bob]\npassword = "+pw+"\n", map[string]string{"dev": "title = Dev\nmembers = alice:owns, bob:reads\n"})
	nw := taskNewsWiki{t: t, sv: web(wk), mux: http.NewServeMux()}
	nw.sv.tasksRoutes(nw.mux)
	path := wk.Access.TaskFiles.OpenPath(taskmodel.SpaceOwner("dev"))
	suiteByHand(t, wk, path, `[{"id": "`+commentNoIDTask+`", "title": "Shop", "comments": [{"at": "", "text": "By hand"}]}]`)
	const was = `"was": {"at": "", "text": "By hand"}`
	commentWhoseKept(t, nw, path, "bob", [][3]string{
		{http.MethodPut, "/comments/c1", `{"text": "Changed", ` + was + `}`},
		{http.MethodDelete, "/comments/c1", `{` + was + `}`},
		{http.MethodPut, "", `{"comments": []}`},
	})
	if code := commentWhoseAsk(nw, "alice", http.MethodPut, "/comments/c1", `{"text": "Changed", `+was+`}`); code != 200 {
		t.Error("its owner:", code)
	}
}

// The list sent whole says no other time of bob's comment than its own, cut
// to the minute as every write cuts it; with its own, it is taken.
func TestAWholeListKeepsTheTimeOfAnothersComment(t *testing.T) {
	nw := newTaskNewsWiki(t)
	path := commentNoIDFile(t, nw, `{"id": "c1", "at": "2026-01-02T10:00:30", "by": "bob", "text": "Bob's"}`)
	list := func(at string) string {
		return `{"comments": [{"id": "c1", "at": "` + at + `", "by": "bob", "text": "Bob's"}]}`
	}
	commentWhoseKept(t, nw, path, "carol", [][3]string{
		{http.MethodPut, "", list("2020-01-01T10:00")},
		{http.MethodPut, "", list("")},
	})
	if code := commentWhoseAsk(nw, "carol", http.MethodPut, "", list("2026-01-02T10:00:30")); code != 200 {
		t.Error("its own time:", code)
	}
}
