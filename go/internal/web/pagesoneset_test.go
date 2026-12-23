package web

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/people"
	"zonewiki/internal/settingsfile"
	"zonewiki/internal/wiki/wikitest"
)

// An admin made none while a page is put together is shown nothing of what
// only an admin sees: not the Users tab, nor the folders no one sees that
// Groups and Spaces name. An admin still is shown both.
func TestAnAdminsRowsAreOfOneSet(t *testing.T) {
	password := people.HashPassword("a-password-1")
	for name, c := range map[string]struct {
		edit    func(f *settingsfile.File)
		code    int
		folders int
	}{
		"demoted":        {func(f *settingsfile.File) { f.Unset("bob", "role") }, http.StatusNotFound, 0},
		"an admin still": {func(f *settingsfile.File) { f.Set("carl", "password", password) }, http.StatusOK, 1},
	} {
		wk, _ := wikitest.ConfigWiki(t, "[user alice]\npassword = "+password+"\nrole = admin\n[user bob]\npassword = "+password+"\nrole = admin\n")
		if _, err := wk.Spaces.MakeLink(wk.Store.Settings(), "invite", "dan", people.RoleEditor, "alice"); err != nil {
			t.Fatal(err)
		}
		changed := 0
		change := func(edit func(f *settingsfile.File)) {
			if changed++; changed > 1 {
				return
			}
			if err := wk.Spaces.ChangeSettings("alice", func(f *settingsfile.File) error { edit(f); return nil }); err != nil {
				t.Error(err)
			}
		}
		sv, w := web(wk), httptest.NewRecorder()
		at := time.Now()
		wikitest.Set(t, &wk.Store.Clock, func() time.Time { change(c.edit); return at }) // asked as the open links are read
		sv.showUsers(w, withUser(httptest.NewRequest("GET", "/admin/users", nil), "bob"), http.StatusOK, "", "")
		if changed == 0 {
			t.Fatal("nothing changed while the page was made: the test sees nothing")
		}
		if w.Code != c.code {
			t.Errorf("%s: the Users tab %d, want %d", name, w.Code, c.code)
		}

		if err := wk.Spaces.ChangeSettings("alice", func(f *settingsfile.File) error { f.Set("bob", "role", "admin"); return nil }); err != nil {
			t.Fatal(err)
		}
		changed = 0
		got := sv.adminsFolders(access.AsUser("bob"), "a page", func() ([]string, error) { change(c.edit); return []string{"spaces/new"}, nil })
		if len(got) != c.folders {
			t.Errorf("%s: the folders %q", name, got)
		}
	}
}
