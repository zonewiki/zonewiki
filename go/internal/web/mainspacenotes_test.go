package web

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"zonewiki/internal/people"
	"zonewiki/internal/wiki/wikitest"
)

// While nobody is in the main space the Users tab says at Invite user and at
// the sign-up's line what a new user sees, with the way to add the space; not
// where its list takes people in, nor where its file is at fault. An invite is
// made all the same, and who signs up is told nothing of it.
func TestUsersTabSaysWhatANewUserSeesWhereNobodyIsInMain(t *testing.T) {
	t.Parallel()
	const (
		invite = "Nobody is in the main space. A user you invite sees only their own pages and the spaces that take them in; a viewer, who has no pages of their own, only those spaces."
		viewer = "so a new account sees only the spaces that take it in."
		editor = "so a new account sees only its own pages and the spaces that take it in."
		link   = `<a href="/spaces#main-space">Add the main space…</a>`
	)
	for _, c := range []struct {
		name, main, role string
		signup           bool
		want             []string
	}{
		{"sign-up off", "members =\n", "", false, []string{invite}},
		{"sign-up", "members =\n", "", true, []string{invite, viewer}},
		{"sign-up as editor", "members =\n", "editor", true, []string{invite, editor}},
		{"everyone in it", "members = everyone:writes, admins:owns\n", "", true, nil},
		{"an emptied file", "", "", true, nil},
		{"a file that can't be read", "nonsense = 1\n", "", true, nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			password := people.HashPassword("p")
			wk, _ := wikitest.ConfigWikiSpaces(t, "base-url = https://wiki.example.org\nsignup-role = "+c.role+
				"\n[user alice]\npassword = "+password+"\n[user dana]\npassword = "+password+"\nrole = admin\n", map[string]string{"main": c.main})
			oneSetTakes(wk)
			wk.Store.Cfg.Signup, wk.Store.Cfg.Mail.Host = c.signup, "smtp.example.org"
			w := httptest.NewRecorder()
			web(wk).usersPage(w, withUser(httptest.NewRequest("GET", "/admin/users", nil), "dana"))
			body := w.Body.String()
			for _, said := range []string{invite, viewer, editor} {
				if want := strings.Contains(strings.Join(c.want, "\n"), said); strings.Contains(body, said) != want {
					t.Errorf("says %q: %v, want %v", said, !want, want)
				}
			}
			if n := strings.Count(body, link); n != len(c.want) {
				t.Errorf("leads to the main space %d times, want %d", n, len(c.want))
			}

			w = httptest.NewRecorder()
			web(wk).linkRoute(w, withUser(httptest.NewRequest("POST", "/admin/users/invite", nil), "dana"), "invite", "eve", people.RoleViewer)
			if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "/welcome/") {
				t.Errorf("an invite: %d", w.Code)
			}
			if c.signup {
				w = httptest.NewRecorder()
				web(wk).signupRoute(w, httptest.NewRequest("GET", "/signup", nil))
				if w.Code != http.StatusOK || strings.Contains(w.Body.String(), "main space") {
					t.Errorf("/signup: %d\n%s", w.Code, w.Body)
				}
			}
			w = httptest.NewRecorder()
			web(wk).usersPage(w, withUser(httptest.NewRequest("GET", "/admin/users", nil), "alice"))
			if w.Code != http.StatusNotFound || strings.Contains(w.Body.String(), "main space") {
				t.Errorf("the Users tab to alice, no admin: %d", w.Code)
			}
		})
	}
}
