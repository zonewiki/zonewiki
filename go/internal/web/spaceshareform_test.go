package web

import (
	"net/http/httptest"
	"strings"
	"testing"
	"zonewiki/internal/people"
	"zonewiki/internal/wiki/wikitest"
)

// The Share… form of a private space asks for no name: with a repository
// per space the space keeps its own (its folder is renamed whole).
func TestSpaceShareFormAsksNoName(t *testing.T) {
	const nameField = `aria-label="Its name as a space"`
	user := "[user alice]\npassword = " + people.HashPassword("p") + "\nrole = admin\n"
	wk, _ := wikitest.ConfigWikiSpaces(t, user, map[string]string{"~alice/journal": "title = Journal\n"})
	wikitest.OnSpaceStores(t, wk, "main", "~/alice/home", "~/alice/journal")
	w := httptest.NewRecorder()
	web(wk).showSpaces(w, withUser(httptest.NewRequest("GET", "/spaces", nil), "alice"), 200, "", "", nil)
	body := w.Body.String()
	if !strings.Contains(body, `action="/spaces/private/journal/share"`) {
		t.Fatalf("no Share… form for the journal: %d", w.Code)
	}
	if strings.Contains(body, nameField) {
		t.Error("the Share… form asks a name")
	}
}
