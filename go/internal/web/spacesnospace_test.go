package web

import (
	"net/http/httptest"
	"strings"
	"testing"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/people"
	"zonewiki/internal/wiki/wikitest"
)

// Spaces tells an admin what to do with a folder no space's file is of:
// moved away, or space adopt.
func TestSpacesSaysWhatToDoWithAFolderOfNoSpace(t *testing.T) {
	t.Parallel()
	wk, _ := wikitest.ConfigWikiSpaces(t, "[user alice]\npassword = "+people.HashPassword("p")+"\nrole = admin\n", nil)
	page := "# P\n"
	wikitest.ByHand(t, wk, layouttest.Space("stray", "page.md"), &page)
	w := httptest.NewRecorder()
	web(wk).showSpaces(w, withUser(httptest.NewRequest("GET", "/spaces", nil), "alice"), 200, "", "", nil)
	const says = "zonewiki space adopt"
	_, said, there := strings.Cut(w.Body.String(), "No space:")
	said, _, _ = strings.Cut(said, "</p>")
	if !there || !strings.Contains(said, "<code>"+layouttest.Space("stray")+"</code>") || !strings.Contains(said, says) {
		t.Errorf("Spaces says %q; want stray named, with %s", said, says)
	}
}
