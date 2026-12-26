package web

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"zonewiki/internal/people"
	"zonewiki/internal/settingsfile"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// adminStillWiki: admins alice and bob, carl an editor, a group and an open
// link of alice's for dan; carl disabled where rt enables him.
func adminStillWiki(t *testing.T, password string, rt adminStillRoute) *wiki.Wiki {
	t.Helper()
	carl := ""
	if strings.HasSuffix(rt.path, "/enable") {
		carl = "disabled = yes\n"
	}
	wk, _ := wikitest.ConfigWiki(t, "[user alice]\npassword = "+password+"\nrole = admin\n[user bob]\npassword = "+password+
		"\nrole = admin\n[user carl]\npassword = "+password+"\ngroups = dev\n"+carl)
	if _, err := wk.Spaces.MakeLink(wk.Store.Settings(), "invite", "dan", people.RoleEditor, "alice"); err != nil {
		t.Fatal(err)
	}
	return wk
}

// adminStillFiles: what the admin routes write.
func adminStillFiles(t *testing.T, wk *wiki.Wiki) string {
	t.Helper()
	all := ""
	for _, p := range []string{wk.Store.StatePath("config"), wk.Store.StatePath("links"), wk.Store.StatePath("removed-users"), wk.Store.StatePath("confirms")} {
		b, err := os.ReadFile(p)
		if err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
		all += p + "\n" + string(b)
	}
	return all
}

// adminStillLosses: how bob stops being an admin.
var adminStillLosses = map[string]func(f *settingsfile.File){
	"demoted":  func(f *settingsfile.File) { f.Unset("bob", "role") },
	"disabled": func(f *settingsfile.File) { f.Set("bob", "disabled", "yes") },
	"removed":  func(f *settingsfile.File) { f.RemoveUser("bob") },
}

// adminStillRoute: an admin route that changes something. noForm: it reads
// no form, so its window is its own time: run with the loss between
// adminOnly's question and the route itself.
type adminStillRoute struct {
	path, form string
	noForm     func(sv *Server) http.HandlerFunc
}

// adminStillRoutes: each POST registered with adminOnly has a row here
// (TestAnAdminRouteAsksAgainAsItWrites reads them), with a form that makes
// its change.
var adminStillRoutes = []adminStillRoute{
	{"/admin/users/carl/role", "role=admin", nil},
	{"/admin/users/carl/groups", "groups=&was=dev+-", nil},
	{"/admin/users/carl/email", "email=carl@example.org", nil},
	{"/admin/users/invite", "name=eve&role=admin", nil},
	{"/admin/wiki/timezone", "timezone=Europe/Vienna", nil},
	{"/admin/wiki/listed-spaces", "listed=no", nil},
	{"/admin/wiki/editor", "editor=visual", nil},
	{"/groups/includes", "group=all&includes=dev&new=1", nil},
	{"/admin/users/carl/disable", "", func(sv *Server) http.HandlerFunc { return sv.userDisableRoute }},
	{"/admin/users/carl/enable", "", func(sv *Server) http.HandlerFunc { return sv.userDisableRoute }},
	{"/admin/users/carl/remove", "", func(sv *Server) http.HandlerFunc { return sv.writesPages(sv.userRemoveRoute) }},
	{"/admin/users/carl/reset", "", func(sv *Server) http.HandlerFunc { return sv.resetRoute }},
	{"/admin/users/dan/revoke", "", func(sv *Server) http.HandlerFunc { return sv.revokeRoute }},
}

// adminStillUnchanged: forms an admin route answers without a change, and
// what an admin gets for them. No route's row: they don't reach its change.
var adminStillUnchanged = []struct {
	path, form string
	code       int
}{
	{"/admin/users/carl/role", "role=zz", http.StatusBadRequest},
	{"/admin/users/carl/groups", "groups=nosuch&was=dev+-", http.StatusBadRequest},
	{"/admin/users/carl/email", "email=zz", http.StatusBadRequest},
	{"/admin/users/carl/email", "email=", http.StatusSeeOther}, // as it is
	{"/admin/wiki/timezone", "timezone=zz", http.StatusBadRequest},
	{"/admin/wiki/editor", "editor=zz", http.StatusBadRequest},
	{"/groups/includes", "group=dev&new=1", http.StatusBadRequest},
	{"/groups/includes", "group=dev&includes=nosuch&id=&was=", http.StatusBadRequest},
}

// adminStillPost: bob posts to rt, and meanwhile runs after adminOnly has
// let him in and before the route makes its change.
func adminStillPost(t *testing.T, wk *wiki.Wiki, rt adminStillRoute, meanwhile func()) *httptest.ResponseRecorder {
	t.Helper()
	sv, w := web(wk), httptest.NewRecorder()
	r := httptest.NewRequest("POST", rt.path, nil)
	if rt.noForm != nil {
		r.SetPathValue("name", strings.Split(rt.path, "/")[3])
		sv.adminOnly(func(w http.ResponseWriter, r *http.Request) {
			meanwhile()
			rt.noForm(sv)(w, r)
		})(w, withUser(r, "bob"))
		return w
	}
	r.AddCookie(gateSession(t, wk, "bob"))
	form := pageUserField + "=bob&" + rt.form // as the browser sends it: the checks read no further
	r.Body = &swapBody{r: strings.NewReader(form), swap: meanwhile}
	r.ContentLength = int64(len(form))
	r.Host = "localhost:5000"
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	sv.NewHandler().ServeHTTP(w, r)
	return w
}

// An admin disabled, demoted or removed while their request runs (its body
// held open as long as one likes) changes nothing with it and gets
// adminOnly's 404, whether that change is Zonewiki's own or only in the
// file yet. Left an admin, each route makes its change.
func TestAnAdminNoMoreChangesNothing(t *testing.T) {
	t.Parallel()
	password := people.HashPassword("a-password-1")
	for _, rt := range adminStillRoutes {
		t.Run(strings.TrimPrefix(rt.path, "/")+" "+rt.form, func(t *testing.T) {
			wk := adminStillWiki(t, password, rt)
			before := adminStillFiles(t, wk)
			w := adminStillPost(t, wk, rt, func() {})
			answered := w.Code == http.StatusSeeOther || w.Code == http.StatusOK
			if made := adminStillFiles(t, wk) != before; !answered || !made {
				t.Fatalf("an admin's own change: %d, made %v", w.Code, made)
			}
			for how, lose := range adminStillLosses {
				for _, inFileOnly := range []bool{false, true} {
					wk := adminStillWiki(t, password, rt)
					after := ""
					w := adminStillPost(t, wk, rt, func() {
						if inFileOnly {
							f, err := people.ReadConfigFile(wk.Store.StatePath("config"))
							if err != nil {
								t.Fatal(err)
							}
							lose(f)
							wikitest.Rewrite(t, wk.Store.StatePath("config"), f.Text())
						} else {
							change(t, wk, lose)()
						}
						after = adminStillFiles(t, wk)
					})
					if after == "" {
						t.Fatalf("%s: the loss never came", how)
					}
					if got := adminStillFiles(t, wk); w.Code != http.StatusNotFound || got != after {
						t.Errorf("%s (in the file only: %v): %d, something written: %v", how, inFileOnly, w.Code, got != after)
					}
				}
			}
		})
	}
}

// Nor does who is no admin any more learn anything from a form that changes
// nothing (whether an address is a user's, whether a group is there): the
// 404 too, by the settings Zonewiki has taken.
func TestAnAdminNoMoreIsToldNothing(t *testing.T) {
	t.Parallel()
	password := people.HashPassword("a-password-1")
	for _, form := range adminStillUnchanged {
		t.Run(strings.TrimPrefix(form.path, "/")+" "+form.form, func(t *testing.T) {
			rt := adminStillRoute{path: form.path, form: form.form}
			wk := adminStillWiki(t, password, rt)
			before := adminStillFiles(t, wk)
			if w := adminStillPost(t, wk, rt, func() {}); w.Code != form.code || adminStillFiles(t, wk) != before {
				t.Fatalf("an admin's own: %d, want %d, something written: %v", w.Code, form.code, adminStillFiles(t, wk) != before)
			}
			for how, lose := range adminStillLosses {
				wk := adminStillWiki(t, password, rt)
				if w := adminStillPost(t, wk, rt, change(t, wk, lose)); w.Code != http.StatusNotFound {
					t.Errorf("%s: %d", how, w.Code)
				}
			}
		})
	}
}

// A loss between the look at the file and its write: the write is refused
// as onto another file, and the answer is the 404 too, not the users' list.
func TestAnAdminLostAsTheChangeIsWrittenGetsThe404(t *testing.T) {
	t.Parallel()
	wk := adminStillWiki(t, people.HashPassword("a-password-1"), adminStillRoute{})
	sv, w := web(wk), httptest.NewRecorder()
	refuse := func(_ http.ResponseWriter, _ *http.Request, err error) {
		t.Errorf("answered as an admin's refused change: %v", err)
	}
	made := sv.adminChange(w, withUser(httptest.NewRequest("POST", "/x", nil), "bob"), refuse, func(f *settingsfile.File) error {
		change(t, wk, adminStillLosses["disabled"])()
		f.Set("carl", "role", people.RoleAdmin)
		return nil
	})
	if made || w.Code != http.StatusNotFound || wk.Store.Settings().IsAdmin("carl") {
		t.Errorf("made %v, %d, carl an admin: %v", made, w.Code, wk.Store.Settings().IsAdmin("carl"))
	}
}

// An admin who lowers themselves is one as the change is made: it is made,
// and they are sent home, the users' list being no longer theirs.
func TestAnAdminLowersThemselves(t *testing.T) {
	t.Parallel()
	wk := adminStillWiki(t, people.HashPassword("a-password-1"), adminStillRoute{})
	w := adminStillPost(t, wk, adminStillRoute{path: "/admin/users/bob/role", form: url.Values{"role": {"viewer"}}.Encode()}, func() {})
	if w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/" || wk.Store.Settings().IsAdmin("bob") {
		t.Errorf("%d to %q, still an admin: %v", w.Code, w.Header().Get("Location"), wk.Store.Settings().IsAdmin("bob"))
	}
}

// A settings file with an error counts for nothing (the settings in effect
// stand), so an admin still mends it here.
func TestAnAdminMendsABrokenSettingsFile(t *testing.T) {
	t.Parallel()
	wk := adminStillWiki(t, people.HashPassword("a-password-1"), adminStillRoute{})
	path := wk.Store.StatePath("config")
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	wikitest.Rewrite(t, path, "timezone = Nowhere/Atall\n"+string(b))
	if f, err := people.ReadConfigFile(path); err == nil {
		if _, err = people.LoadSettings(f); err == nil {
			t.Fatal("the file has no error")
		}
	}
	w := adminStillPost(t, wk, adminStillRoute{path: "/admin/wiki/timezone", form: "timezone=UTC"}, func() {})
	if w.Code != http.StatusSeeOther || wk.Store.Settings().Timezone != "UTC" {
		t.Errorf("%d, timezone %q", w.Code, wk.Store.Settings().Timezone)
	}
}
