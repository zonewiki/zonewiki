package web

import (
	"bytes"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"zonewiki/internal/access"
	"zonewiki/internal/asker"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/shared"
	"zonewiki/internal/store"
	"zonewiki/internal/wiki"
)

// otherEditorPost: a post to path in user's session, from an editor opened
// for named (nil: it names no one), through the whole handler.
func otherEditorPost(t *testing.T, wk *wiki.Wiki, user string, named *string, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	r := httptest.NewRequest("POST", "http://localhost"+path, strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	if named != nil {
		r.Header.Set("Zone-Editor-User", *named)
	}
	r.AddCookie(gateSession(t, wk, user))
	w := httptest.NewRecorder()
	web(wk).NewHandler().ServeHTTP(w, r)
	return w
}

// otherEditorTasks: the titles of the open tasks user sees.
func otherEditorTasks(t *testing.T, wk *wiki.Wiki, user string) string {
	t.Helper()
	r := httptest.NewRequest("GET", "http://localhost/api/tasks", nil)
	r.AddCookie(gateSession(t, wk, user))
	w := httptest.NewRecorder()
	web(wk).NewHandler().ServeHTTP(w, r)
	var tasks []struct{ Title string }
	if err := json.Unmarshal(w.Body.Bytes(), &tasks); err != nil {
		t.Fatalf("%s's tasks: %d %v", user, w.Code, err)
	}
	titles := []string{}
	for _, task := range tasks {
		titles = append(titles, task.Title)
	}
	return strings.Join(titles, ", ")
}

// alice's session ended without Sign out and bob signed in in the same
// browser: her editor's Make task and its undo, which name her, make and
// delete nothing of his, a visitor's editor's neither. Named for him, or
// for no one (a script from before a deploy, the task app), they do.
func TestAnotherUsersEditorMakesAndDeletesNoTask(t *testing.T) {
	wk := editSavesOnSQLiteOrGit(t, map[string]string{"main/notes": "# Notes\n"})
	kept, err := wk.Tasks.CreateTask(access.AsUser("bob"), jsonobj.Obj{"title": json.RawMessage(`"Kept"`)}, "")
	if err != nil {
		t.Fatal(err)
	}
	remove := `{"ids": ["` + kept.ID + `"]}`
	alice, bob, visitor := "alice", "bob", ""
	for _, c := range []struct {
		named *string
		want  string
	}{
		{&alice, "Not saved: you’re no longer signed in as alice in this browser"},
		{&visitor, "Not saved: someone has signed in in this browser"},
	} {
		for path, body := range map[string]string{"/api/tasks": `{"title": "Made"}`, "/api/tasks/batch-delete": remove} {
			w := otherEditorPost(t, wk, "bob", c.named, path, body)
			var said struct{ Error string }
			_ = json.Unmarshal(w.Body.Bytes(), &said)
			if w.Code != http.StatusForbidden || !strings.HasPrefix(said.Error, c.want) {
				t.Errorf("%s for %q in bob's session: %d %.300s", path, *c.named, w.Code, w.Body)
			}
			if got := otherEditorTasks(t, wk, "bob"); got != "Kept" {
				t.Fatalf("after %s for %q: bob's tasks %s", path, *c.named, got)
			}
		}
	}
	if w := otherEditorPost(t, wk, "bob", &bob, "/api/tasks", `{"title": "His"}`); w.Code != http.StatusCreated {
		t.Errorf("bob's own editor: %d %.300s", w.Code, w.Body)
	}
	if w := otherEditorPost(t, wk, "bob", nil, "/api/tasks/batch-delete", remove); w.Code != http.StatusNoContent {
		t.Errorf("a delete that names no one: %d %.300s", w.Code, w.Body)
	}
	if got := otherEditorTasks(t, wk, "bob"); got != "His" {
		t.Errorf("bob's tasks at last: %s", got)
	}
}

// Her editor's question whether its page changed, under bob's session:
// refused in a save's words, with none of the page's text, bob not noted
// as editing; its last word (leaving=1) doesn't drop the note of his own
// editor. A page bob may not see answers the same.
func TestAnotherUsersEditorAsksNothingOfThePage(t *testing.T) {
	wk := editSavesOnSQLiteOrGit(t, map[string]string{"main/notes": "# Notes\n\nKept words.\n"})
	alice, bob := "alice", "bob"
	asks := &shared.Req{User: asker.User("alice")}
	editing := func() bool { return wk.Pages.IsEditingNow(asks, "main/notes", "bob", wk.Store.Now()) }
	ask := func(named *string, slug, query string) *httptest.ResponseRecorder {
		return otherEditorPost(t, wk, "bob", named, "/api/page-hash/"+slug+"?"+query, "")
	}
	refused := func(slug, query string) {
		t.Helper()
		w := ask(&alice, slug, query)
		if want := otherUserSaveRefused("alice") + "\n"; w.Code != http.StatusForbidden || w.Body.String() != want {
			t.Errorf("%s?%s for alice in bob's session: %d %.300s", slug, query, w.Code, w.Body)
		}
	}
	refused("main/notes", "hash=0000")
	refused("main/not-there", "hash=0000")
	if editing() {
		t.Error("bob noted as editing by alice's editor")
	}
	if w := ask(&bob, "main/notes", "hash=0000"); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "Kept words.") || !editing() {
		t.Errorf("bob's own editor: %d %.300s, noted %v", w.Code, w.Body, editing())
	}
	refused("main/notes", "leaving=1")
	if !editing() {
		t.Error("alice's editor leaving dropped bob's note")
	}
	if w := ask(nil, "main/notes", "leaving=1"); w.Code != http.StatusOK || editing() {
		t.Errorf("a last word that names no one: %d %.300s, still noted %v", w.Code, w.Body, editing())
	}
}

// A file put into alice's editor, or into its Make task's dialog, under
// bob's session: refused, nothing kept; the new task's id not claimed for
// bob, so alice makes the task once she is back.
func TestAnotherUsersEditorUploadsNothing(t *testing.T) {
	wk := editSavesOnSQLiteOrGit(t, map[string]string{"main/notes": "# Notes\n"})
	alice, id := "alice", "0b0f3c1e-6a55-4c1e-9d3a-1f2e3d4c5b6a"
	upload := func(user, field, value string) *httptest.ResponseRecorder {
		var b bytes.Buffer
		m := multipart.NewWriter(&b)
		_ = m.WriteField(field, value)
		f, _ := m.CreateFormFile("file", "hers.txt")
		_, _ = f.Write([]byte("alice's words"))
		_ = m.Close()
		r := httptest.NewRequest("POST", "http://localhost/api/upload", &b)
		r.Header.Set("Content-Type", m.FormDataContentType())
		r.Header.Set(editorUserHeader, alice)
		r.AddCookie(gateSession(t, wk, user))
		w := httptest.NewRecorder()
		web(wk).NewHandler().ServeHTTP(w, r)
		return w
	}
	for field, value := range map[string]string{"page": "main/notes", "task": id} {
		w := upload("bob", field, value)
		if want := "Not saved: " + otherUserSaveRefused("alice") + "\n"; w.Code != http.StatusForbidden || w.Body.String() != want {
			t.Errorf("alice's file for a %s in bob's session: %d %.300s", field, w.Code, w.Body)
		}
	}
	if w := otherEditorPost(t, wk, "alice", &alice, "/api/tasks", `{"title": "Hers", "id": "`+id+`"}`); w.Code != http.StatusCreated {
		t.Errorf("alice's task after it: %d %.300s", w.Code, w.Body)
	}
	if w := upload("alice", "page", "main/notes"); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "hers.txt") {
		t.Errorf("alice's own file, its name still free: %d %.300s", w.Code, w.Body)
	}
}

// A visitor's editor (a wiki visitors edit) names no one, sent empty: its
// question is answered, and refused once someone signed in.
func TestAVisitorsEditorAsksAsBefore(t *testing.T) {
	wk := editSavesOnSQLiteOrGit(t, map[string]string{"main/notes": "# Notes\n"})
	wk.Store.Cfg.Public = store.PublicEdit
	ask := func(user string) int {
		r := httptest.NewRequest("POST", "/api/page-hash/main/notes", nil)
		r.SetPathValue("slug", "main/notes")
		r.Header.Set("Zone-Editor-User", "")
		w := httptest.NewRecorder()
		web(wk).apiPageHash(w, withUser(r, user))
		return w.Code
	}
	if got := ask(store.Visitor); got != http.StatusOK {
		t.Errorf("a visitor's question: %d", got)
	}
	if got := ask("bob"); got != http.StatusForbidden {
		t.Errorf("a visitor's editor in bob's session: %d", got)
	}
}

// A replay that has no editor_user at all is refused, as every replay
// names its copy's user; the same post, no replay, is an editor's from
// before a deploy and is saved.
func TestAReplayNamingNoUserIsRefused(t *testing.T) {
	text, mine := "# Notes\n\nKept words.\n", "# Notes\n\nWhose words.\n"
	wk := editSavesOnSQLiteOrGit(t, map[string]string{"main/notes": text})
	sv := web(wk)
	form := url.Values{"content": {mine}, "file_hash": {mdtext.ContentHash(text)}, "merge": {"1"}, "replay": {"1"}}
	post := func() int {
		return editSavesSQLitePost(sv, underPagesLock(sv, sv.apiSave), "bob", "/api/save/main/notes", "main/notes", form).Code
	}
	if got := post(); got != http.StatusForbidden {
		t.Errorf("a replay naming no user: %d", got)
	}
	if got, err := wk.Pages.PageText(nil, "main/notes"); err != nil || got != text {
		t.Errorf("notes after the replay: %q, %v", got, err)
	}
	form.Del("replay")
	if got := post(); got != http.StatusOK {
		t.Errorf("a save naming no user: %d", got)
	}
}
