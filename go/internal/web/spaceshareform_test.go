package web

import (
	"net/http/httptest"
	"strings"
	"testing"
	"zonewiki/internal/people"
	"zonewiki/internal/wiki/wikitest"
)

// The Share… form of a private space asks for its name as a space only
// where Share… can give it another (a wiki kept whole); under SpaceStores
// the space keeps its name (its folder is renamed whole), so the form
// asks none.
func TestSpaceShareFormAsksANameOnlyWhereItCanChange(t *testing.T) {
	const nameField = `aria-label="Its name as a space"`
	for _, stores := range []bool{false, true} {
		user := "[user alice]\npassword = " + people.HashPassword("p") + "\nrole = admin\n"
		wk, _ := wikitest.ConfigWikiSpaces(t, user, map[string]string{"~alice/journal": "title = Journal\n"})
		if stores {
			wikitest.OnSpaceStores(t, wk, "main", "~/alice/home", "~/alice/journal")
		}
		w := httptest.NewRecorder()
		web(wk).showSpaces(w, withUser(httptest.NewRequest("GET", "/spaces", nil), "alice"), 200, "", "", nil)
		body := w.Body.String()
		if !strings.Contains(body, `action="/spaces/private/journal/share"`) {
			t.Fatalf("SpaceStores %v: no Share… form for the journal: %d", stores, w.Code)
		}
		if got := strings.Contains(body, nameField); got == stores {
			t.Errorf("SpaceStores %v: the Share… form asks a name: %v", stores, got)
		}
	}
}
