package web

import (
	"net/http/httptest"
	"strings"
	"testing"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/people"
	"zonewiki/internal/wiki/wikitest"
)

// Spaces tells an admin what to do with a folder no space's file is of as
// the wiki's store can do it: on git, a repository per space, no space is
// made on the folder (space adopt, or moved away), while SQLite's keeps
// its pages and has space add --existing-folder take them (TakesFolders,
// told of each store by the start's warnings' test in internal/wiki).
func TestSpacesSaysWhatToDoWithAFolderOfNoSpace(t *testing.T) {
	t.Parallel()
	wk, _ := wikitest.ConfigWikiSpaces(t, "[user alice]\npassword = "+people.HashPassword("p")+"\nrole = admin\n", nil)
	page := "# P\n"
	wikitest.ByHand(t, wk, layouttest.Space("stray", "page.md"), &page)
	w := httptest.NewRecorder()
	web(wk).showSpaces(w, withUser(httptest.NewRequest("GET", "/spaces", nil), "alice"), 200, "", "", nil)
	says, not := "zonewiki space adopt", "--existing-folder"
	if wk.Spaces.TakesFolders() {
		says, not = not, says
	}
	_, said, there := strings.Cut(w.Body.String(), "No space:")
	said, _, _ = strings.Cut(said, "</p>")
	if !there || !strings.Contains(said, "<code>"+layouttest.Space("stray")+"</code>") || !strings.Contains(said, says) || strings.Contains(said, not) {
		t.Errorf("Spaces says %q; want stray named, with %s", said, says)
	}
}
