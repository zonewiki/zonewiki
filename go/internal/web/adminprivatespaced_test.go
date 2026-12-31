package web

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/people"
	"zonewiki/internal/settingsfile"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/wiki/wikitest"
)

// Where each space is a store, the Users tab marks a user Private where any of their
// private stores holds a page (their home or another private space), as
// the users' folders' keys UserFoldersHeld gives (~/alice/home); the
// Remove dialog names the folder all their private stores lie in (~/bob/,
// where bob's pages are in ~/bob/journal, not his empty home).
func TestAdminPrivateSpacedMarksUsersByTheirStores(t *testing.T) {
	t.Parallel()
	wk := wikitest.New(t, map[string]string{
		"main/index": "# Home\n", "~/alice/home/diary": "# Diary\n", "~/bob/journal/secretplan": "# Plan\n",
	})
	wikitest.OnStores(t, wk, "main", "~/alice/home", "~/bob/journal", "~/carol/home")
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
	if err := templates.ExecuteTemplate(&page, "users.html/body", v); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"in <code>~/alice/</code>, seen by no one", "in <code>~/bob/</code>, seen by no one", "Add the user of that name, or delete the folder under <strong>Closed</strong>"} {
		if !strings.Contains(page.String(), want) {
			t.Errorf("the Users tab doesn't say %q", want)
		}
	}
}

// removalWiki: a wiki of a store per space whose settings file names dana,
// an admin, and alice, bob and carol: alice has a page in her personal
// space, bob one in another private space, carol nothing. Its stores follow
// the settings (not OnStores, whose set stays): a removed user's is
// listed no more.
func removalWiki(t *testing.T) *Server {
	t.Helper()
	hash := people.HashPassword("a-password")
	cfg := "[user dana]\npassword = " + hash + "\nrole = admin\n"
	for _, name := range []string{"alice", "bob", "carol"} {
		cfg += "[user " + name + "]\npassword = " + hash + "\n"
	}
	wk, _ := wikitest.ConfigWikiSpaces(t, cfg, map[string]string{"~bob/journal": "title = Journal\n"})
	storetest.GitOn(t, wk.Store, "~/alice/home", "~/bob/journal", "~/carol/home")
	diary, plan := "# Diary\n", "# Plan\n"
	wikitest.LandTexts(t, wk, "alice", "Diary", map[string]*string{"~/alice/home/diary.md": &diary})
	wikitest.LandTexts(t, wk, "bob", "Plan", map[string]*string{"~/bob/journal/secretplan.md": &plan})
	return web(wk)
}

// failingListing: r with its context ended, so the store's listing of the
// users' folders fails.
func failingListing(r *http.Request) *http.Request {
	ctx, stop := context.WithCancel(r.Context())
	stop()
	return r.WithContext(ctx)
}

// A removal says what stays, as it was before it: the folder of all of the
// user's private spaces, never a space's name; nothing of one who has
// nothing; and where the listing failed that it couldn't be read, never as
// if nothing stayed. The user is removed all the same.
func TestAdminRemovalSaysWhatStays(t *testing.T) {
	t.Parallel()
	const stay = " Their private pages and tasks stay in the wiki, in "
	const unread = " Whether they have private pages or tasks couldn&#39;t be read: any there are stay in the wiki, in "
	for _, c := range []struct {
		name  string
		fails bool
		want  string
	}{
		{"alice", false, "Removed alice." + stay + "~/alice/, seen by no one."},
		{"bob", false, "Removed bob." + stay + "~/bob/, seen by no one."},
		{"carol", false, "Removed carol."},
		{"alice", true, "Removed alice." + unread + "~/alice/, seen by no one."},
		{"carol", true, "Removed carol." + unread + "~/carol/, seen by no one."},
	} {
		sv := removalWiki(t)
		r := withUser(httptest.NewRequest("POST", "/admin/users/"+c.name+"/remove", nil), "dana")
		r.SetPathValue("name", c.name)
		if c.fails {
			r = failingListing(r)
		}
		w := httptest.NewRecorder()
		sv.writesPages(sv.userRemoveRoute)(w, r)
		if w.Code != http.StatusSeeOther || sv.wk.Store.Settings().Users[c.name] != nil {
			t.Errorf("%s, the listing failing %v: %d, not removed: %.300s", c.name, c.fails, w.Code, w.Body.String())
			continue
		}
		page := httptest.NewRecorder()
		sv.usersPage(page, withUser(httptest.NewRequest("GET", w.Header().Get("Location"), nil), "dana"))
		_, done, _ := strings.Cut(page.Body.String(), `users-done" role="status">`)
		done, _, _ = strings.Cut(done, "</")
		if done != c.want {
			t.Errorf("%s, the listing failing %v: the page says %q, want %q", c.name, c.fails, done, c.want)
		}
	}
}

// A user isn't removed while the assistants' connections can't be read (a
// folder in the file's place): the tab says which file, not where it lies,
// and nothing is changed.
func TestAdminRemovalRefusedWhileTheGrantsCantBeRead(t *testing.T) {
	t.Parallel()
	sv := removalWiki(t)
	if err := os.Mkdir(sv.wk.Store.StatePath("grants"), 0o700); err != nil {
		t.Fatal(err)
	}
	r := withUser(httptest.NewRequest("POST", "/admin/users/carol/remove", nil), "dana")
	r.SetPathValue("name", "carol")
	w := httptest.NewRecorder()
	sv.writesPages(sv.userRemoveRoute)(w, r)
	if b := w.Body.String(); w.Code != http.StatusConflict || !strings.Contains(b, ".zone/grants") || strings.Contains(b, sv.wk.Store.Cfg.Data) {
		t.Errorf("%d, want 409 naming .zone/grants alone: %.300s", w.Code, b)
	}
	if sv.wk.Store.Settings().Users["carol"] == nil {
		t.Error("carol is removed")
	}
	if _, err := os.Lstat(sv.wk.Store.StatePath("removed-users")); !os.IsNotExist(err) {
		t.Errorf("carol is noted as removed: %v", err)
	}
}

// A user isn't removed while their open invite can't be ended (.zone/links
// unreadable, or not to be written): it would make a new user of the name.
func TestAdminRemovalRefusedWhileTheInviteCantBeEnded(t *testing.T) {
	t.Parallel()
	for what, blocked := range map[string]string{"unwritable": "links.lock", "unreadable": "links"} {
		t.Run(what, func(t *testing.T) {
			sv := removalWiki(t)
			inviteCarol(t, sv)
			path := sv.wk.Store.StatePath(blocked)
			if err := errors.Join(os.Rename(path, path+".kept"), os.Mkdir(path, 0o700)); err != nil {
				t.Fatal(err)
			}
			w := removeCarol(sv)
			if b := w.Body.String(); w.Code != http.StatusConflict || !strings.Contains(b, ".zone/links") || strings.Contains(b, sv.wk.Store.Cfg.Data) {
				t.Errorf("%d, want 409 naming .zone/links alone: %.300s", w.Code, b)
			}
			if sv.wk.Store.Settings().Users["carol"] == nil {
				t.Error("carol is removed")
			}
		})
	}
}

// A removal that fails after the user's open link has ended says that it
// has: here the settings file can't be locked for the save.
func TestAdminRemovalFailedSaysWhatHasEnded(t *testing.T) {
	t.Parallel()
	sv := removalWiki(t)
	inviteCarol(t, sv)
	lock := sv.wk.Store.StatePath("config.lock")
	if err := os.Remove(lock); err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	if err := os.Mkdir(lock, 0o700); err != nil {
		t.Fatal(err)
	}
	w := removeCarol(sv)
	if b := w.Body.String(); w.Code != http.StatusConflict || !strings.Contains(b, "already ended: their open link") {
		t.Errorf("%d, want 409 saying that the link has ended: %.300s", w.Code, b)
	}
	if sv.wk.Store.Settings().Users["carol"] == nil {
		t.Error("carol is removed")
	}
}

// A removal whose save the settings file refuses (saved by hand with an
// error, so not in effect) ends nothing first: carol's connection and her
// link stay, she isn't noted as removed, and the answer says why. Refused for
// a wrong value elsewhere, and where the error goes with carol but the file
// has no admin any more: the settings in effect still have one.
func TestAdminRemovalRefusedByTheFileEndsNothing(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		from   string   // the file by hand starts at this line
		byHand []string // old, new, …
		want   string
	}{
		"an error elsewhere":           {"", []string{"[user bob]\n", "[user bob]\nrole = boss\n"}, "boss"},
		"her own error, no admin left": {"", []string{"[user carol]\n", "[user carol]\nrole = boss\n", "role = admin\n", ""}, "without an admin"},
		"her own error, no user left":  {"[user carol]\n", []string{"[user carol]\n", "[user carol]\nrole = boss\n"}, "without a user"},
	} {
		t.Run(name, func(t *testing.T) {
			sv := removalWiki(t)
			inviteCarol(t, sv)
			if _, _, err := sv.wk.Access.NewGrant("carol", "C", people.HashToken("c"), "client.example", access.Less{}, func(string) bool { return true }); err != nil {
				t.Fatal(err)
			}
			path := sv.wk.Store.StatePath("config")
			text, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			byHand := strings.NewReplacer(c.byHand...).Replace(string(text[strings.Index(string(text), c.from):]))
			if err := settingsfile.Write(path, byHand); err != nil {
				t.Fatal(err)
			}
			w := removeCarol(sv)
			if b := w.Body.String(); w.Code != http.StatusConflict || !strings.Contains(b, c.want) || strings.Contains(b, "already ended") {
				t.Errorf("%d, want 409 saying %q, nothing ended: %.300s", w.Code, c.want, b)
			}
			if now, err := os.ReadFile(path); err != nil || string(now) != byHand {
				t.Errorf("the file is changed: %v\n%s", err, now)
			}
			if left, err := sv.wk.Access.ReadGrants(); err != nil || len(left) != 1 {
				t.Errorf("connections left: %v, %v", left, err)
			}
			if left, err := sv.wk.Spaces.ReadLinks(); err != nil || len(left) != 1 {
				t.Errorf("links left: %v, %v", left, err)
			}
			if _, err := os.Lstat(sv.wk.Store.StatePath("removed-users")); !os.IsNotExist(err) {
				t.Errorf("carol is noted as removed: %v", err)
			}
		})
	}
}

// inviteCarol: an open invite for carol, from before she was a user.
func inviteCarol(t *testing.T, sv *Server) {
	t.Helper()
	nobody := &people.Settings{Users: map[string]*people.User{}}
	if _, err := sv.wk.Spaces.MakeLink(nobody, "invite", "carol", people.RoleEditor, ""); err != nil {
		t.Fatal(err)
	}
}

// removeCarol: dana's Remove of carol, and its answer.
func removeCarol(sv *Server) *httptest.ResponseRecorder {
	r := withUser(httptest.NewRequest("POST", "/admin/users/carol/remove", nil), "dana")
	r.SetPathValue("name", "carol")
	w := httptest.NewRecorder()
	sv.writesPages(sv.userRemoveRoute)(w, r)
	return w
}

// Where the listing fails, each Remove dialog says that what stays
// couldn't be read, and none that it stays.
func TestAdminRemoveDialogSaysTheListingFailed(t *testing.T) {
	t.Parallel()
	sv := removalWiki(t)
	w := httptest.NewRecorder()
	sv.usersPage(w, failingListing(withUser(httptest.NewRequest("GET", "/admin/users", nil), "dana")))
	b := w.Body.String()
	for _, name := range []string{"alice", "bob", "carol"} {
		if !strings.Contains(b, "couldn't be read: any there are stay in the wiki, in <code>~/"+name+"/</code>, seen by no one") {
			t.Errorf("%s's dialog doesn't say the listing failed", name)
		}
	}
	if strings.Contains(b, "Their private pages, notes and tasks stay") {
		t.Error("a dialog says pages stay though none could be listed")
	}
}

// carol's home closed, a file at its place: Settings, Users says of her
// alone that what she has couldn't be read, and of the others what they have.
func TestAClosedHomeIsUnreadInItsUsersRowAlone(t *testing.T) {
	t.Parallel()
	wikitest.OnDiskOnly(t, "a file at a store's place")
	sv := removalWiki(t)
	storetest.Unmade(t, sv.wk.Store, "~/carol/home")
	sv.wk.Store.Settings().Users["erin"] = &people.User{Name: "erin"} // has nothing
	home := filepath.Join(sv.wk.Store.Cfg.Data, "~", "carol", "home")
	if err := errors.Join(os.MkdirAll(filepath.Dir(home), 0o777), os.WriteFile(home, nil, 0o666)); err != nil {
		t.Fatal(err)
	}
	storetest.ReadAgain(sv.wk.Store)
	w := httptest.NewRecorder()
	sv.usersPage(w, withUser(httptest.NewRequest("GET", "/admin/users", nil), "dana"))
	const unread, stay = "Whether they have private pages, notes or tasks couldn't be read", "Their private pages, notes and tasks stay"
	b := w.Body.String()
	for name, want := range map[string][2]bool{"alice": {false, true}, "bob": {false, true}, "carol": {true, false}, "erin": {false, false}} {
		_, row, _ := strings.Cut(b, "Remove "+name+" from this wiki?")
		row, _, _ = strings.Cut(row, "</p>")
		if got := [2]bool{strings.Contains(row, unread), strings.Contains(row, stay)}; got != want {
			t.Errorf("%s: unread and stay said: %v, want %v: %.300s", name, got, want, row)
		}
	}
}
