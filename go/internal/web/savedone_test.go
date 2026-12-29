package web

// Done at the save API (POST /api/save with done=1): an auto-save that
// also commits, and the only one whose answer says so.

import (
	"encoding/json"
	"net/http"
	"net/url"
	"path/filepath"
	"testing"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/shared"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// saveDonePost: the save form of user's to notes, naming the user as the
// editor does, its answer's status and JSON.
func saveDonePost(t *testing.T, sv *Server, user string, form url.Values) (int, map[string]any) {
	t.Helper()
	save := func(w http.ResponseWriter, r *http.Request) {
		r.Header.Set(pageUserHeader, user)
		underPagesLock(sv, sv.apiSave)(w, r)
	}
	w := postForm(save, user, "/api/save/main/notes", "main/notes", form)
	var said map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &said); err != nil {
		t.Fatalf("%d %.300s: %v", w.Code, w.Body.String(), err)
	}
	return w.Code, said
}

// saveDoneState: what notes holds, whether some of it is in no version, and
// its last version's author ("" for none).
func saveDoneState(t *testing.T, wk *wiki.Wiki) (text string, draft bool, author string) {
	t.Helper()
	text, err := wk.Pages.PageText(nil, "main/notes")
	if err != nil {
		t.Fatal(err)
	}
	wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) {
		d, err := wk.Pages.DraftHeld(ph, "main/notes.md")
		if err != nil {
			t.Fatal(err)
		}
		draft = len(d.Writers) > 0
	})
	log, err := wk.Pages.GitLog(filepath.Join(wk.Store.Cfg.Data, "main", "notes.md"), 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(log) > 0 {
		author = log[0].Author
	}
	return text, draft, author
}

// done=1 commits the text and says done; unchanged, it commits the draft
// there in its writer's name. Without it, or for Keep mine, a draft stays
// one and the answer never says done, nor for a copy posted again. A clash writes and commits nothing,
// nor does a new page's name taken meanwhile.
func TestOnSQLiteOrGitDonesSaveCommitsAndSaysSo(t *testing.T) {
	text, drafted, mine := "# Notes\n\nKept words.\n", "# Notes\n\nAlice's draft.\n", "# Notes\n\nBob's words.\n"
	on := func(of string) []string { return []string{mdtext.ContentHash(of)} }
	for name, c := range map[string]struct {
		form   url.Values
		status int
		done   bool
		text   string
		draft  bool
		author string
	}{
		"changed":          {url.Values{"content": {mine}, "file_hash": on(drafted), "done": {"1"}}, http.StatusOK, true, mine, false, "bob"},
		"unchanged":        {url.Values{"content": {drafted}, "file_hash": on(drafted), "done": {"1"}}, http.StatusOK, true, drafted, false, "alice"},
		"an auto-save":     {url.Values{"content": {mine}, "file_hash": on(drafted)}, http.StatusOK, false, mine, true, ""},
		"Keep mine":        {url.Values{"content": {mine}, "overwrite": {"1"}, "done": {"1"}}, http.StatusOK, false, mine, true, "alice"},
		"a replay":         {url.Values{"content": {mine}, "file_hash": on(drafted), "leaving": {"1"}, "replay": {"1"}, "done": {"1"}}, http.StatusOK, false, mine, true, ""},
		"a clash":          {url.Values{"content": {mine}, "file_hash": on(text), "merge": {"1"}, "done": {"1"}}, http.StatusConflict, false, drafted, true, ""},
		"a new page taken": {url.Values{"content": {mine}, "new": {"1"}, "done": {"1"}}, http.StatusConflict, false, drafted, true, ""},
	} {
		t.Run(name, func(t *testing.T) {
			wk := editSavesOnSQLiteOrGit(t, map[string]string{"main/notes": text})
			sv := web(wk)
			wk.Pages.KeepGivenBase(text)
			if code, said := saveDonePost(t, sv, "alice", url.Values{"content": {drafted}, "file_hash": on(text)}); code != http.StatusOK || said["done"] != nil {
				t.Fatalf("alice's auto-save: %d %v", code, said)
			}
			_, _, before := saveDoneState(t, wk)
			if c.author == "" {
				c.author = before
			}
			code, said := saveDonePost(t, sv, "bob", c.form)
			if code != c.status || (said["done"] == true) != c.done {
				t.Errorf("the answer: %d %v", code, said)
			}
			if got, draft, author := saveDoneState(t, wk); got != c.text || draft != c.draft || author != c.author {
				t.Errorf("notes: %q, a draft %v, last version %q's; want %q, %v, %q", got, draft, author, c.text, c.draft, c.author)
			}
		})
	}
}

// The editor's address takes no text: a POST to it is refused, nothing written.
func TestNothingIsSavedAtTheEditorsAddress(t *testing.T) {
	t.Parallel()
	text := "# Notes\n\nKept words.\n"
	wk := wikitest.New(t, map[string]string{"main/notes": text})
	wikitest.WithUsers(t, wk, "alice")
	header := http.Header{"Cookie": {gateSession(t, wk, "alice").String()}}
	w := gatesDo(t, web(wk).NewHandler(), "POST", "localhost", "/edit/main/notes", header, url.Values{"content": {"# Notes\n\nOthers.\n"}})
	if w.Code != http.StatusMethodNotAllowed {
		t.Errorf("a POST to the editor: %d %.200s", w.Code, w.Body.String())
	}
	if got, err := wk.Pages.PageText(nil, "main/notes"); err != nil || got != text {
		t.Errorf("notes after it: %q, %v", got, err)
	}
}
