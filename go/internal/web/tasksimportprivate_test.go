package web

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/shared"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/wiki/wikitest"
)

// The answer to an import counts the private tasks it left out (private),
// for one with no private folder (no one signed in to a wiki with no
// users), and says nothing of them for alice, who keeps them, but how many
// went to her Inbox instead of where they asked (inbox): never their
// titles.
func TestTheImportAnswerCountsThePrivateTasksLeftOut(t *testing.T) {
	t.Parallel()
	const body = `{"file": [{"title": "Milk", "list": "shop"}, {"title": "Diary", "private": true}, {"title": "Gift", "list": "gone", "private": true}]}`
	for _, c := range []struct {
		user                  string
		added, private, inbox float64
	}{{"", 1, 2, 0}, {"alice", 3, 0, 1}} {
		wk := wikitest.New(t, nil)
		if c.user != "" {
			wikitest.WithUsers(t, wk, c.user)
		}
		wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) {
			if _, err := wk.Tasks.CreateListOp(ph, access.AsUser(c.user), "shop", false, false, "", ""); err != nil {
				t.Fatal(err)
			}
		})
		storetest.GitOn(t, wk.Store) // alice's import reaches main's store and hers, which needs history (without: refused, TestAnImportOfPrivateTasksWithoutHistoryIsRefused in wiki)
		mux := http.NewServeMux()
		web(wk).tasksRoutes(mux)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, withUser(httptest.NewRequest("POST", "/api/tasks/import", strings.NewReader(body)), c.user))
		var got map[string]any
		if err := json.Unmarshal(w.Body.Bytes(), &got); w.Code != http.StatusOK || err != nil {
			t.Fatalf("%q: %d %s", c.user, w.Code, w.Body)
		}
		private, said := got["private"]
		if got["added"] != c.added || said != (c.private > 0) || said && private != c.private {
			t.Errorf("%q: %v; want %v added, %v private left out", c.user, got, c.added, c.private)
		}
		if inbox, said := got["inbox"]; said != (c.inbox > 0) || said && inbox != c.inbox {
			t.Errorf("%q: %v; want %v in the Inbox", c.user, got, c.inbox)
		}
		if strings.Contains(w.Body.String(), "Diary") || strings.Contains(w.Body.String(), "Gift") {
			t.Errorf("%q: the answer names a private task: %s", c.user, w.Body)
		}
	}
}

// The answer to an import says kept where its importer may not delete all
// it added again (the notice has no Undo then), and nothing where they may:
// dana, an admin, brings bob's task and her own into a space she doesn't own.
func TestTheImportAnswerSaysItCantBeUndone(t *testing.T) {
	t.Parallel()
	wk, _ := wikitest.ConfigWikiSpaces(t, storetest.EntriesUser("alice", "")+storetest.EntriesUser("bob", "")+storetest.EntriesUser("dana", "role = admin\n"),
		map[string]string{"garden": "members = alice:owns, bob:writes, dana:writes\n"})
	wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) {
		if _, err := wk.Tasks.CreateListOp(ph, access.AsUser("alice"), "beds", false, false, "garden", ""); err != nil {
			t.Fatal(err)
		}
	})
	storetest.GitOn(t, wk.Store, "garden")
	mux := http.NewServeMux()
	web(wk).tasksRoutes(mux)
	for maker, want := range map[string]any{"bob": true, "dana": nil} {
		w := httptest.NewRecorder()
		body := `{"list": "garden/beds", "file": [{"title": "Sow", "created_by": "` + maker + `"}]}`
		mux.ServeHTTP(w, withUser(httptest.NewRequest("POST", "/api/tasks/import", strings.NewReader(body)), "dana"))
		var got map[string]any
		if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || got["added"] != 1.0 || got["kept"] != want {
			t.Errorf("%s's task: %d %s, want kept %v", maker, w.Code, w.Body, want)
		}
	}
}
