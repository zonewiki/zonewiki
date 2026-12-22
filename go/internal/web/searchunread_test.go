package web

import (
	"net/http"
	"strings"
	"testing"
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
