package web

import (
	"strings"
	"testing"
	"zonewiki/internal/place"
)

// The view of a folder of the main space whose page named "page" the
// wiki's guide pulls in is the main space's: its crumb leads to main's
// folder, and its Move folder… dialog opens on main and the folder's path.
func TestAFoldersViewIsItsPlacesNotAPulledPages(t *testing.T) {
	d := linksDoorsWiki(t, place.SpaceStores, map[string]string{
		"main/wiki-guide": "# Guide\n\n@notes/page.md\n", "main/notes/page": "# Page\n", "main/notes/x": "# X\n",
	})
	if !d.wk.Access.PlaceOf("main/notes/page").WikiGuide() {
		t.Fatal("the guide pulls in no page of notes")
	}
	const at = "/folder/main/notes"
	if form := folderMoveForm(d, at); form.Get("space") != "main" || form.Get("path") != "notes" {
		t.Errorf("the dialog opens with %v, want main and notes", form)
	}
	if body := d.do("alice", "GET", at, nil).Body.String(); !strings.Contains(body, `href="/folder/main"`) {
		t.Errorf("no crumb to the main space's folder: %.600s", body)
	}
}
