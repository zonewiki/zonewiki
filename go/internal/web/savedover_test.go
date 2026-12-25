package web

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"zonewiki/internal/people"
	"zonewiki/internal/settingsfile"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// savedOverChange: a change of alice in the settings, posted by a form.
type savedOverChange struct {
	by, path string // by "": not signed in, and the wiki has no users
	form     url.Values
	before   func(f *settingsfile.File) // alice as the change finds her; nil: as she is
	done     func(u *people.User) bool  // the change is in effect
	said     string                     // of one saved over
	unknown  string                     // of one after which the file can't be read
}

// savedOverChanges: each change that looks at the settings again after its
// write (TookEffect), but those by a link.
func savedOverChanges() map[string]savedOverChange {
	const notChanged = "not changed: the settings were changed at the same time. Try again."
	const mayHold = "it may hold the change"
	hasNew := func(u *people.User) bool { return u != nil && people.CheckPassword("new-pw-123", u.PasswordHash) }
	return map[string]savedOverChange{
		"disable": {"bob", "/admin/users/alice/disable", url.Values{}, nil,
			func(u *people.User) bool { return u.Disabled }, notChanged, mayHold},
		"enable": {"bob", "/admin/users/alice/enable", url.Values{}, func(f *settingsfile.File) { f.Set("alice", "disabled", "yes") },
			func(u *people.User) bool { return !u.Disabled }, notChanged, mayHold},
		"approve": {"bob", "/admin/users/alice/enable", url.Values{}, func(f *settingsfile.File) { f.Set("alice", "pending", "yes") },
			func(u *people.User) bool { return !u.Disabled }, notChanged, mayHold},
		"role": {"bob", "/admin/users/alice/role", url.Values{"role": {"viewer"}}, nil,
			func(u *people.User) bool { return u.Role == people.RoleViewer }, notChanged, mayHold},
		"remove": {"bob", "/admin/users/alice/remove", url.Values{}, nil,
			func(u *people.User) bool { return u == nil }, notChanged + " They may be off the spaces' member lists already.", mayHold},
		"password": {"alice", "/password", url.Values{"current": {"alice-pw"}, "password": {"new-pw-123"}, "again": {"new-pw-123"}}, nil,
			hasNew, notChanged, mayHold},
		"address": {"alice", "/email/confirm/", url.Values{}, func(f *settingsfile.File) { f.Set("alice", "email-pending", "alice@example.org") },
			func(u *people.User) bool { return u.Email == "alice@example.org" && u.EmailPending == "" }, notChanged, mayHold},
		"address had already": {"alice", "/email/confirm/", url.Values{}, func(f *settingsfile.File) {
			f.Set("alice", "email", "alice@example.org")
			f.Set("alice", "email-pending", "alice@example.org")
		}, func(u *people.User) bool { return u.Email == "alice@example.org" && u.EmailPending == "" }, notChanged, mayHold},
		"setup": {"", "/setup", url.Values{"username": {"alice"}, "password": {"new-pw-123"}, "again": {"new-pw-123"}}, nil,
			hasNew, "you aren't in effect: send the form again.", "so the wiki may not be named"},
	}
}

// savedOverWiki: the wiki c is made in, and its form posted to the routes,
// past the checks, which wait for a look at the settings under way.
func savedOverWiki(t *testing.T, c savedOverChange) (*wiki.Wiki, func() *httptest.ResponseRecorder) {
	t.Helper()
	wk := raceWiki(t)
	if c.by == "" {
		wk, _ = wikitest.ConfigWiki(t, "")
		wk.SessionKey = []byte(strings.Repeat("k", 64))
	}
	if c.before != nil {
		change(t, wk, c.before)()
	}
	wikitest.Set(t, &wk.Store.Cfg.Mail.Spool, true)
	sv, path := web(wk), c.path
	if strings.HasSuffix(path, "/confirm/") {
		path += sv.confirmToken("alice", "alice@example.org", wk.Store.Now().Add(confirmLifetime))
	}
	return wk, func() *httptest.ResponseRecorder {
		req := httptest.NewRequest("POST", path, strings.NewReader(c.form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		if c.by != "" {
			req.AddCookie(gateSession(t, wk, c.by))
			req = withUser(req, c.by)
		}
		w := httptest.NewRecorder()
		sv.routes().ServeHTTP(w, req)
		return w
	}
}

// A change of a user the host's older text was saved over isn't said done:
// its page says to try again, signs no one in anew, and then it is made.
func TestAChangeOfAUserSavedOverIsNotSaidDone(t *testing.T) {
	for name, c := range savedOverChanges() {
		t.Run(name, func(t *testing.T) {
			wk, post := savedOverWiki(t, c)
			saved := wikitest.SaveOverNext(t, wk)
			w := post()
			saved()
			if w.Code < 400 || !strings.Contains(w.Body.String(), strings.ReplaceAll(c.said, "'", "&#39;")) || len(w.Result().Cookies()) != 0 {
				t.Errorf("saved over: %d to %q, cookies %v, %s", w.Code, w.Header().Get("Location"), w.Result().Cookies(), w.Body)
			}
			if c.done(wk.Store.Settings().Users["alice"]) {
				t.Fatal("the change is in effect: nothing was saved over it")
			}
			if w := post(); w.Code != http.StatusSeeOther || !c.done(wk.Store.Settings().Users["alice"]) {
				t.Errorf("again: %d, %s", w.Code, w.Body)
			}
		})
	}
}

// One after whose write the host leaves a file that can't be read isn't
// said done either, nor not made: it may be in the file.
func TestAChangeOfAUserInABrokenFileIsSaidNotKnown(t *testing.T) {
	for name, c := range savedOverChanges() {
		t.Run(name, func(t *testing.T) {
			wk, post := savedOverWiki(t, c)
			saved := wikitest.WriteOverNext(t, wk, func(_, now string) string { return "[user\n" + now })
			w := post()
			saved()
			if w.Code < 400 || !strings.Contains(w.Body.String(), c.unknown) || len(w.Result().Cookies()) != 0 {
				t.Errorf("%d to %q, cookies %v, %s", w.Code, w.Header().Get("Location"), w.Result().Cookies(), w.Body)
			}
		})
	}
}

// A naming saved over by one that gives its user another password signs no
// one in: the name alone isn't this form's user.
func TestANamingSavedOverByAnotherPasswordSignsNoOneIn(t *testing.T) {
	wk, post := savedOverWiki(t, savedOverChanges()["setup"])
	saved := wikitest.WriteOverNext(t, wk, func(_, _ string) string {
		return "[user alice]\npassword = " + people.HashPassword("the-hosts-pw") + "\nrole = admin\n"
	})
	w := post()
	saved()
	if w.Code != http.StatusBadRequest || len(w.Result().Cookies()) != 0 || !strings.Contains(w.Body.String(), "send the form again") {
		t.Errorf("%d, cookies %v, %s", w.Code, w.Result().Cookies(), w.Body)
	}
}

// savedOverEdited: the host's text, a settings file's with edit made to it.
func savedOverEdited(t *testing.T, text string, edit func(f *settingsfile.File)) string {
	f, err := people.ParseConfig(text)
	if err != nil {
		t.Error(err)
		return text
	}
	edit(f)
	return f.Text()
}

// A change of a user the host took out at that moment isn't said done, but
// for their removal, which is in effect whoever made it.
func TestAChangeOfAUserTakenOutMeanwhileIsNotSaidDone(t *testing.T) {
	for name, c := range savedOverChanges() {
		if c.by == "" {
			continue // the wiki's first user: none is there to take out
		}
		t.Run(name, func(t *testing.T) {
			wk, post := savedOverWiki(t, c)
			saved := wikitest.WriteOverNext(t, wk, func(old, _ string) string {
				return savedOverEdited(t, old, func(f *settingsfile.File) { f.RemoveUser("alice") })
			})
			w := post()
			saved()
			want := http.StatusConflict
			if name == "remove" {
				want = http.StatusSeeOther
			}
			if w.Code != want || len(w.Result().Cookies()) != 0 {
				t.Errorf("%d to %q, want %d, cookies %v, %s", w.Code, w.Header().Get("Location"), want, w.Result().Cookies(), w.Body)
			}
		})
	}
}

// An address confirmed is said so where another waits for its confirmation
// already: the change is in effect, and its link opens nothing any more.
func TestAnAddressConfirmedWhileAnotherComesIsSaidConfirmed(t *testing.T) {
	c := savedOverChanges()["address"]
	wk, post := savedOverWiki(t, c)
	saved := wikitest.WriteOverNext(t, wk, func(_, now string) string {
		return savedOverEdited(t, now, func(f *settingsfile.File) { f.Set("alice", "email-pending", "new@example.org") })
	})
	w := post()
	saved()
	if u := wk.Store.Settings().Users["alice"]; w.Code != http.StatusSeeOther || u.Email != "alice@example.org" || u.EmailPending != "new@example.org" {
		t.Errorf("%d, address %q, waiting %q, %s", w.Code, u.Email, u.EmailPending, w.Body)
	}
}
