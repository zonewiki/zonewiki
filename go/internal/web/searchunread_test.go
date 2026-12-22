package web

import (
	"errors"
	"net/http"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/search"
	"zonewiki/internal/shared"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/wiki/wikitest"
)

// /search and /api/search beside a space that can't be read: who doesn't
// see it gets the healthy wiki's answer, who does the sentence.
func TestSearchPastAnUnreadSpaceOnSQLiteToo(t *testing.T) {
	wk := wikitest.New(t, map[string]string{"main/a": "# A\n\nThe ferry leaves.\n"})
	wikitest.WithGroups(t, wk, nil, "alice", "bob:dev")
	storetest.GitOn(t, wk.Store, "dev")
	text := "# D\n\nThe ferry of dev.\n"
	wikitest.LandTexts(t, wk, "bob", "Add dev's page", map[string]*string{"dev/a.md": &text})
	targets := []string{"/api/search?q=ferry", "/search?q=ferry"}
	before := map[string]string{}
	for _, target := range targets {
		w := team15aGet(t, wk, "alice", target)
		if before[target] = w.Body.String(); w.Code != http.StatusOK || !strings.Contains(before[target], "main/a") {
			t.Fatalf("%s: %d %s", target, w.Code, w.Body)
		}
	}
	wikitest.Unlisted(t, wk, "dev", "dev/a")
	for _, target := range targets {
		if w := team15aGet(t, wk, "alice", target); w.Code != http.StatusOK || w.Body.String() != before[target] {
			t.Errorf("%s, alice: %d %s\nwant as before: %s", target, w.Code, w.Body, before[target])
		}
		if w := team15aGet(t, wk, "bob", target); w.Code != http.StatusInternalServerError || strings.TrimSpace(w.Body.String()) != msgPartUnread {
			t.Errorf("%s, bob: %d %s", target, w.Code, w.Body)
		}
	}
}

// dev's tasks fail once a search has asked whether all could be read: it is
// refused after it for bob, who sees dev, not for alice.
func TestASearchIsRefusedForWhatFailsMeanwhileOnSQLiteToo(t *testing.T) {
	for _, who := range []string{"alice", "bob"} {
		t.Run(who, func(t *testing.T) {
			wk := wikitest.New(t, map[string]string{"main/a": "# A\n\nThe ferry leaves.\n"})
			wikitest.WithGroups(t, wk, nil, "alice", "bob:dev")
			storetest.GitOn(t, wk.Store, "dev")
			wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) {
				wikitest.NewTask(ph, t, wk, "bob", "Sink the ferry", false, "list", "dev/general")
			})
			rq := &shared.Req{User: access.AsUser(who)}
			if err := wk.Search.PagesListed(rq); err != nil {
				t.Fatal(err)
			}
			wikitest.TasksUnread(t, wk, "dev", "lists/general/tasks.json")
			if _, err := web(wk).searched(rq, "ferry", false, 10, false); errors.Is(err, search.ErrPartUnread) != (who == "bob") {
				t.Errorf("%v", err)
			}
		})
	}
}
