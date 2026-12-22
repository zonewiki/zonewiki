package web

import (
	"net/http/httptest"
	"strings"
	"testing"
	"zonewiki/internal/people"
	"zonewiki/internal/wiki/wikitest"
)

// Under SpaceStores the Users tab marks a user Private where any of their
// private stores holds a page (their home or another private space), as
// the users' folders' keys UserFoldersHeld gives (~/alice/home); a removal
// names the folder all their private stores lie in (~/bob/, where bob's
// pages are in ~/bob/journal, not his empty home), never a private
// space's name (an admin sees no private store's name).
func TestAdminPrivateSpacedMarksUsersByTheirStores(t *testing.T) {
	wk := wikitest.New(t, map[string]string{
		"main/index": "# Home\n", "~/alice/home/diary": "# Diary\n", "~/bob/journal/secretplan": "# Plan\n",
	})
	wikitest.OnSpaceStores(t, wk, "main", "~/alice/home", "~/bob/journal", "~/carol/home")
	wikitest.WithUsers(t, wk, "alice", "bob", "carol", "dana")
	wk.Store.Settings().Users["dana"].Role = people.RoleAdmin
	sv := web(wk)
	v := sv.usersData(withUser(httptest.NewRequest("GET", "/admin/users", nil), "dana"))
	want := map[string]bool{"alice": true, "bob": true}
	for _, u := range v.Users {
		if u.Private != want[u.Name] {
			t.Errorf("%s listed with private pages %v, want %v", u.Name, u.Private, want[u.Name])
		}
	}
	// The Remove dialog and the note on strays name the same folders.
	v.Stray = []string{"~/gone"}
	v.setShell(&pageShell{User: "dana"})
	var page strings.Builder
	if err := views["users.html"].ExecuteTemplate(&page, "body", v); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"in <code>~/alice/</code>, seen by no one", "in <code>~/bob/</code>, seen by no one", "A folder <code>~/&lt;name&gt;/</code> is for"} {
		if !strings.Contains(page.String(), want) {
			t.Errorf("the Users tab doesn't say %q", want)
		}
	}
	for name, folder := range map[string]string{"alice": "~/alice/, seen", "bob": "~/bob/, seen"} {
		delete(wk.Store.Settings().Users, name) // removed
		w := httptest.NewRecorder()
		sv.usersPage(w, withUser(httptest.NewRequest("GET", "/admin/users?done=remove-kept&user="+name, nil), "dana"))
		_, done, _ := strings.Cut(w.Body.String(), "users-done")
		done, _, _ = strings.Cut(done, "</")
		if !strings.Contains(done, "Their private pages and tasks stay in the wiki, in "+folder) || strings.Contains(done, "journal") {
			t.Errorf("%s removed: %d %q", name, w.Code, done)
		}
	}
}
