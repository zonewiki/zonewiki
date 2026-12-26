package web

import (
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/search"
	"zonewiki/internal/shared"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// /search and /api/search beside a space that can't be read: who doesn't
// see it gets the healthy wiki's answer, who does the sentence.
func TestSearchPastAnUnreadSpaceOnSQLiteToo(t *testing.T) {
	t.Parallel()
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
		if w := team15aGet(t, wk, "bob", target); w.Code != http.StatusInternalServerError || strings.TrimSpace(w.Body.String()) != wiki.MsgPartUnread.With().String() {
			t.Errorf("%s, bob: %d %s", target, w.Code, w.Body)
		}
	}
}

// /changes beside a space whose tasks can't be read: who doesn't see it gets
// the healthy wiki's page, byte for byte but the nonce and the changes' ages, though a commit
// names a task deleted for good ("other tasks").
func TestChangesPastUnreadTasksOnSQLiteToo(t *testing.T) {
	t.Parallel()
	wk := wikitest.New(t, map[string]string{"main/a": "# A\n\nThe ferry leaves.\n"})
	wikitest.WithGroups(t, wk, nil, "alice", "bob:dev", "carol")
	wk.Store.Settings().Users["carol"].Role = "admin"
	storetest.GitOn(t, wk.Store, "dev")
	wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) {
		kept := wikitest.NewTask(ph, t, wk, "alice", "Kept", false, "list", "general").ID
		gone := wikitest.NewTask(ph, t, wk, "alice", "Goner", false, "list", "general").ID
		wikitest.NewTask(ph, t, wk, "bob", "Sink the ferry", false, "list", "dev/general")
		if _, _, err := wk.Tasks.TagTasks(access.AsUser("alice"), []string{kept, gone}, []string{"wet"}, nil, "Tag both", nil); err != nil {
			t.Fatal(err)
		}
		if err := wk.Tasks.DeleteTask(access.AsUser("alice"), gone, ""); err != nil {
			t.Fatal(err)
		}
	})
	varies := regexp.MustCompile(`nonce="[^"]*"|title="\d+ (second|minute)s? ago"`)
	changes := func(who string) string {
		w := team15aGet(t, wk, who, "/changes")
		return fmt.Sprint(w.Code, " ", varies.ReplaceAllString(w.Body.String(), ""))
	}
	before := map[string]string{"alice": changes("alice"), "carol": changes("carol")}
	wikitest.TasksUnread(t, wk, "dev", "lists/general/tasks.json")
	for who, was := range before {
		if !strings.HasPrefix(was, "200 ") || !strings.Contains(was, "other tasks") {
			t.Errorf("%s, all read: %s", who, was)
		}
		if got := changes(who); got != was {
			t.Errorf("%s: %s\nwant as before: %s", who, got, was)
		}
	}
}

// dev's tasks fail once a search has asked whether all could be read: it is
// refused after it for bob, who sees dev, not for alice.
func TestASearchIsRefusedForWhatFailsMeanwhileOnSQLiteToo(t *testing.T) {
	t.Parallel()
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
