package web

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/people"
	"zonewiki/internal/settingsfile"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// An admin made none while a page is put together is shown nothing of what
// only an admin sees: not the Users tab, nor the folders no one sees that
// Groups and Spaces name (adminsFolders; the pages:
// TestTheFoldersNoOneSeesAreAnAdminsOnThePages). An admin still is shown both.
func TestAnAdminsRowsAreOfOneSet(t *testing.T) {
	t.Parallel()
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

// oneSetWiki: admins alice and bob.
func oneSetWiki(t *testing.T) *wiki.Wiki {
	t.Helper()
	password := people.HashPassword("a-password-1")
	wk, _ := wikitest.ConfigWiki(t, "[user alice]\npassword = "+password+"\nrole = admin\n[user bob]\npassword = "+password+"\nrole = admin\n")
	return wk
}

// oneSetTakes: the files changed by hand taken up now.
func oneSetTakes(wk *wiki.Wiki) {
	wk.Store.LastLook = time.Time{}
	wk.Spaces.ReloadSettings()
}

// oneSetDemotes: bob made no admin, by alice.
func oneSetDemotes(t *testing.T, wk *wiki.Wiki) {
	t.Helper()
	if err := wk.Spaces.ChangeSettings("alice", func(f *settingsfile.File) error { f.Unset("bob", "role"); return nil }); err != nil {
		t.Error(err)
	}
}

// oneSetCtx: a request's context that runs change as it is used for the
// at-th time: asked who the request is by, or whether it is over, as the
// wiki's pages are listed for it.
type oneSetCtx struct {
	context.Context
	used   *int
	at     int
	change func()
}

func (c oneSetCtx) Value(key any) any {
	if key == (askerKey{}) {
		c.use()
	}
	return c.Context.Value(key)
}
func (c oneSetCtx) Done() <-chan struct{} { c.use(); return c.Context.Done() }
func (c oneSetCtx) Err() error            { c.use(); return c.Context.Err() }

func (c oneSetCtx) use() {
	if *c.used++; *c.used == c.at {
		c.change()
	}
}

// oneSetShown: what show answers bob, demoted as it uses his request's
// context for the at-th time (0: never).
func oneSetShown(t *testing.T, wk *wiki.Wiki, path string, at int, show func(w http.ResponseWriter, r *http.Request)) *httptest.ResponseRecorder {
	t.Helper()
	r, used := withUser(httptest.NewRequest("GET", path, nil), "bob"), 0
	w := httptest.NewRecorder()
	show(w, r.WithContext(oneSetCtx{r.Context(), &used, at, func() { oneSetDemotes(t, wk) }}))
	if used < at {
		t.Fatalf("%s: its context used %d times: nothing changed, the test sees nothing", path, used)
	}
	return w
}

// The Wiki tab is an admin's as it is made, not only as it begins.
func TestTheWikiTabIsAnAdminsAsItIsMade(t *testing.T) {
	t.Parallel()
	for at, code := range map[int]int{0: http.StatusOK, 2: http.StatusNotFound} {
		wk := oneSetWiki(t)
		w := oneSetShown(t, wk, "/admin/wiki", at, func(w http.ResponseWriter, r *http.Request) {
			web(wk).showAdminWiki(w, r, http.StatusOK, "", "", "")
		})
		if w.Code != code {
			t.Errorf("demoted at %d: %d, want %d", at, w.Code, code)
		}
	}
}

// Groups and Spaces, made for who was an admin as they began and is none as
// the folders no one sees are listed, name none of them.
func TestTheFoldersNoOneSeesAreAnAdminsOnThePages(t *testing.T) {
	t.Parallel()
	for page, c := range map[string]struct {
		at   int
		show func(sv *Server) func(w http.ResponseWriter, r *http.Request)
	}{
		"/groups": {1, func(sv *Server) func(w http.ResponseWriter, r *http.Request) {
			return func(w http.ResponseWriter, r *http.Request) {
				sv.showGroups(w, r, http.StatusOK, "", "", "", "")
			}
		}},
		"/spaces": {3, func(sv *Server) func(w http.ResponseWriter, r *http.Request) {
			return func(w http.ResponseWriter, r *http.Request) { sv.showSpaces(w, r, http.StatusOK, "", "", nil) }
		}},
	} {
		for _, at := range []int{0, c.at} {
			wk, body := oneSetWiki(t), "# Left\n"
			file := wk.Store.StatePath(people.SpaceFilesDir, "nobodys")
			if err := settingsfile.Write(file, "members = alice:owns\n"); err != nil {
				t.Fatal(err)
			}
			oneSetTakes(wk)
			wikitest.LandTexts(t, wk, "alice", "Add left", map[string]*string{"nobodys/left.md": &body})
			if err := os.Remove(file); err != nil {
				t.Fatal(err)
			}
			oneSetTakes(wk)
			w := oneSetShown(t, wk, page, at, c.show(web(wk)))
			if w.Code != http.StatusOK || strings.Contains(w.Body.String(), "nobodys") != (at == 0) {
				t.Errorf("%s, demoted at %d: %d, the folder named: %v", page, at, w.Code, strings.Contains(w.Body.String(), "nobodys"))
			}
		}
	}
}

// The page after a link is made is the Users tab, an admin's as it is made:
// who was demoted once the link was is shown neither it nor the tab.
func TestAMadeLinksPageIsAnAdmins(t *testing.T) {
	t.Parallel()
	for demoted, code := range map[bool]int{false: http.StatusOK, true: http.StatusNotFound} {
		wk, changed, at := oneSetWiki(t), !demoted, time.Now()
		wikitest.Set(t, &wk.Store.Clock, func() time.Time { // asked as the open links are read
			if b, err := os.ReadFile(wk.Store.StatePath("links")); !changed && err == nil && strings.Contains(string(b), "eve") {
				changed = true
				oneSetDemotes(t, wk)
			}
			return at
		})
		w := httptest.NewRecorder()
		web(wk).linkRoute(w, withUser(httptest.NewRequest("POST", "/admin/users/invite", nil), "bob"), "invite", "eve", people.RoleEditor)
		if !changed {
			t.Fatal("nothing changed while the page was made: the test sees nothing")
		}
		if w.Code != code || strings.Contains(w.Body.String(), "/welcome/") == demoted || strings.Contains(w.Body.String(), "alice") == demoted {
			t.Errorf("demoted %v: %d, want %d\n%s", demoted, w.Code, code, w.Body)
		}
	}
}

// Groups names a group's spaces of the set its people are of, not the title
// one has only since.
func TestAGroupsRowIsOfOneSet(t *testing.T) {
	t.Parallel()
	password := people.HashPassword("a-password-1")
	wk, path := wikitest.ConfigWiki(t, "[user alice]\npassword = "+password+"\nrole = admin\n[user bob]\npassword = "+password+"\ngroups = cooks\n")
	file := func(title string) {
		dir := filepath.Join(filepath.Dir(path), people.SpaceFilesDir)
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		wikitest.Rewrite(t, filepath.Join(dir, "recipes"), "title = "+title+"\nmembers = alice:owns, @cooks:reads\n")
		oneSetTakes(wk)
	}
	file("Soups")
	before := wk.Store.Settings()
	file("Secret now")
	for s, titles := range map[*wiki.Settings][2]string{before: {"Soups", "Secret now"}, wk.Store.Settings(): {"Secret now", "Soups"}} {
		got := web(wk).groupLinks(s, access.AsUser("bob"), []string{"cooks"})
		if len(got) != 1 || !slices.Contains(got[0].Spaces, titles[0]) || slices.Contains(got[0].Spaces, titles[1]) {
			t.Errorf("of the set with %q: %+v", titles[0], got)
		}
	}
}
