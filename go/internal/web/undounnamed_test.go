package web

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/shared"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/taskmodel"
	"zonewiki/internal/wiki/wikitest"
)

// A tag's write takes along a hand edit that removed one of two tasks
// without an id. Its Undo on Changes is refused and says why, and the
// task file stays as it was. (Before, the undo put the removed task in
// the other's place, which was lost.)
func TestAnUndoOverAHandEditOfUnnamedTasksIsRefused(t *testing.T) {
	t.Parallel()
	wk := wikitest.New(t, nil)
	wikitest.WithUsers(t, wk, "alice")
	storetest.GitOn(t, wk.Store, "~/alice/home")
	var id string
	wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) {
		id = wikitest.NewTask(ph, t, wk, "alice", "Named", false, "list", "").ID
	})
	const a, b = `{"title":"A","created_at":"2026-01-01T00:00:00Z"}`, `{"title":"B","created_at":"2026-01-02T00:00:00Z"}`
	named := `{"id":"` + id + `","title":"Named","created_at":"2026-01-03T00:00:00Z"}`
	path := wk.Access.TaskFiles.OpenPath(taskmodel.UserOwner("alice"))
	tag := func(name string) {
		t.Helper()
		if _, _, err := wk.Tasks.TagTasks(access.AsUser("alice"), []string{id}, []string{name}, nil, "Tag", nil); err != nil {
			t.Fatal(err)
		}
	}
	suiteByHand(t, wk, path, "["+a+","+b+","+named+"]\n")
	tag("x")
	suiteByHand(t, wk, path, "["+b+","+named+"]\n")
	if !suiteOnSQLite { // there the hand edit is a version of its own
		tag("y")
	}
	sha, text := tagUndoChangedTop(t, wk), suiteStoreText(t, wk, path)
	sv := web(wk)
	w := saveChangedPost(wk, "alice", "/changes/undo", url.Values{"sha": {sha}}, underPagesLock(sv, sv.undoChangesRoute))
	back, err := url.Parse(w.Header().Get("Location"))
	if err != nil || w.Code != http.StatusSeeOther || back.Query().Get("undo_refused") == "" {
		t.Fatalf("the undo: %d %q %s", w.Code, w.Header().Get("Location"), w.Body)
	}
	said := sv.undoRefused(&shared.Req{User: access.AsUser("alice")}, back.Query()["undo_refused"], back.Query().Get("refused"))
	if !strings.HasPrefix(said, "Not undone. Change ") || !strings.Contains(said, " changed tasks that have no id") {
		t.Errorf("said back: %q", said)
	}
	if now := suiteStoreText(t, wk, path); now != text || tagUndoChangedTop(t, wk) != sha {
		t.Errorf("written though refused:\n%s\nbefore it:\n%s", now, text)
	}
}

// A batch that names a task by no id is refused: nothing tells which of the
// tasks without one it means. (Before, a delete took the first of them, a tag
// went to each.)
func TestABatchNamesNoTaskWithoutAnID(t *testing.T) {
	t.Parallel()
	wk := wikitest.New(t, nil)
	wikitest.WithUsers(t, wk, "alice")
	storetest.GitOn(t, wk.Store, "~/alice/home")
	path := wk.Access.TaskFiles.OpenPath(taskmodel.UserOwner("alice"))
	suiteByHand(t, wk, path, `[{"title":"A"},{"title":"B"}]`+"\n")
	text, sv := suiteStoreText(t, wk, path), web(wk)
	for name, c := range map[string]struct {
		ask  func(http.ResponseWriter, *http.Request) error
		body string
	}{
		"delete":   {sv.apiBatchDelete, `{"ids": [""]}`},
		"complete": {sv.apiBatchComplete, `{"ids": [""]}`},
		"tag":      {sv.apiBatchTag, `{"ids": [""], "add": ["x"], "remove": []}`},
		"update":   {sv.apiBatchUpdate, `{"tasks": [{"id": "", "title": "C"}]}`},
	} {
		w := httptest.NewRecorder()
		tasksRoute(c.ask)(w, withUser(httptest.NewRequest("POST", "/api/tasks/batch-"+name, strings.NewReader(c.body)), "alice"))
		if now := suiteStoreText(t, wk, path); w.Code != http.StatusBadRequest || now != text {
			t.Errorf("%s: %d %s; the file\n%s", name, w.Code, w.Body, now)
		}
	}
}
