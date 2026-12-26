package web

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/people"
	"zonewiki/internal/settingsfile"
	"zonewiki/internal/spaces"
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
	// Alice in the group dev, or not, which bob owns.
	in := func(f *settingsfile.File) { f.SetGroup("dev", "owners", "bob"); f.Set("alice", "groups", "dev") }
	out := func(f *settingsfile.File) { f.SetGroup("dev", "owners", "bob") }
	has := func(groups ...string) func(u *people.User) bool {
		return func(u *people.User) bool { return slices.Equal(u.In, groups) }
	}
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
			func(u *people.User) bool { return u == nil }, notChanged, mayHold},
		"password": {"alice", "/password", url.Values{"current": {"alice-pw"}, "password": {"new-pw-123"}, "again": {"new-pw-123"}}, nil,
			hasNew, notChanged, mayHold},
		"address": {"alice", "/email/confirm/", url.Values{}, func(f *settingsfile.File) { f.Set("alice", "email-pending", "alice@example.org") },
			func(u *people.User) bool { return u.Email == "alice@example.org" && u.EmailPending == "" }, notChanged, mayHold},
		"address had already": {"alice", "/email/confirm/", url.Values{}, func(f *settingsfile.File) {
			f.Set("alice", "email", "alice@example.org")
			f.Set("alice", "email-pending", "alice@example.org")
		}, func(u *people.User) bool { return u.Email == "alice@example.org" && u.EmailPending == "" }, notChanged, mayHold},
		"set one's address": {"alice", "/email", url.Values{"email": {"new@example.org"}, "password": {"alice-pw"}},
			func(f *settingsfile.File) { f.Set("alice", "email", "alice@example.org") },
			func(u *people.User) bool { return u.Email == "" && u.EmailPending == "new@example.org" }, notChanged, mayHold},
		"take one's address": {"alice", "/email", url.Values{"remove": {"1"}, "password": {"alice-pw"}},
			func(f *settingsfile.File) { f.Set("alice", "email", "alice@example.org") },
			func(u *people.User) bool { return u.Email == "" && u.EmailPending == "" }, notChanged, mayHold},
		"set a user's address": {"bob", "/admin/users/alice/email", url.Values{"email": {"new@example.org"}}, nil,
			func(u *people.User) bool { return u.EmailPending == "new@example.org" }, notChanged, mayHold},
		"take a user's address": {"bob", "/admin/users/alice/email", url.Values{"email": {""}},
			func(f *settingsfile.File) { f.Set("alice", "email-pending", "alice@example.org") },
			func(u *people.User) bool { return u.Email == "" && u.EmailPending == "" }, notChanged, mayHold},
		"make a token": {"alice", "/assistant/token", url.Values{"password": {"alice-pw"}}, nil,
			func(u *people.User) bool { return u.MCPToken != "" }, notChanged, mayHold},
		"make a reading token": {"alice", "/assistant/token", url.Values{"password": {"alice-pw"}, "kind": {"read"}},
			func(f *settingsfile.File) { f.Set("alice", people.TokenKey(true), people.HashToken("old")) },
			func(u *people.User) bool { return u.MCPReadToken != people.HashToken("old") }, notChanged, mayHold},
		"take a token": {"alice", "/assistant/revoke", url.Values{}, func(f *settingsfile.File) { f.Set("alice", people.TokenKey(false), people.HashToken("old")) },
			func(u *people.User) bool { return u.MCPToken == "" }, notChanged, mayHold},
		"take a reading token": {"alice", "/assistant/revoke", url.Values{"kind": {"read"}},
			func(f *settingsfile.File) { f.Set("alice", people.TokenKey(true), people.HashToken("old")) },
			func(u *people.User) bool { return u.MCPReadToken == "" }, notChanged, mayHold},
		"put in a group":           {"bob", "/admin/users/alice/groups", url.Values{"groups": {"dev"}}, out, has("dev"), notChanged, mayHold},
		"take groups":              {"bob", "/admin/users/alice/groups", url.Values{"groups": {""}}, in, has(), notChanged, mayHold},
		"put in one's group":       {"bob", "/groups/dev/people", url.Values{"people": {"alice"}, "owners": {"bob"}}, out, has("dev"), notChanged, mayHold},
		"take from one's group":    {"bob", "/groups/dev/people", url.Values{"people": {""}, "owners": {"bob"}}, in, has(), notChanged, mayHold},
		"take oneself off a group": {"alice", "/groups/dev/leave", url.Values{}, in, has(), notChanged, mayHold},
		"make a group":             {"bob", "/groups", url.Values{"name": {"dev"}, "people": {"alice"}}, nil, has("dev"), notChanged, mayHold},
		"rename a group": {"bob", "/groups/dev/rename", url.Values{"name": {"build"}}, in, has("build"),
			notChanged, mayHold},
		"end a group": {"bob", "/groups/dev/remove", url.Values{}, in, has(),
			notChanged, mayHold},
		"take the last of groups": {"bob", "/admin/users/alice/groups", url.Values{"groups": {""}},
			func(f *settingsfile.File) { f.Set("alice", "groups", "dev, ops") }, has(),
			notChanged, mayHold},
		"include a group": {"bob", "/groups/includes", url.Values{"group": {"all"}, "includes": {"dev"}, "new": {"1"}}, in, has("all", "dev"), notChanged, mayHold},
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
	if u := wk.Store.Settings().Users["alice"]; strings.Contains(path, "group") && u != nil { // the form as the page shows it now
		dev := spaces.ShownGroup(wk.Store.Settings(), "dev")
		c.form.Set("id", dev.ID)
		c.form.Set("was", dev.People)
		c.form.Set("was-owners", dev.Owners)
		if strings.HasPrefix(path, "/admin/") {
			c.form.Set("was", spaces.GroupsWithIDs(wk.Store.Settings(), u.Groups))
		}
	}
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
			if w := post(); w.Code >= 400 || !c.done(wk.Store.Settings().Users["alice"]) {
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
// for their removal and what is taken from them ("take …"), which are in
// effect whoever made them, and who is put in a group ("put …"): the page
// says who is in it.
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
			if name == "remove" || strings.HasPrefix(name, "take ") || strings.HasPrefix(name, "put ") {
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

// What is taken away is gone, and said so, where another of its kind
// came right after: only what the change took is looked for. So with who is
// put in a group while others come and go.
func TestWhatIsTakenIsSaidGoneWhereAnotherComesRightAfter(t *testing.T) {
	for name, next := range map[string]func(f *settingsfile.File){
		"take a token":          func(f *settingsfile.File) { f.Set("alice", people.TokenKey(false), people.HashToken("new")) },
		"take a reading token":  func(f *settingsfile.File) { f.Set("alice", people.TokenKey(true), people.HashToken("new")) },
		"take one's address":    func(f *settingsfile.File) { f.Set("alice", "email-pending", "new@example.org") },
		"take a user's address": func(f *settingsfile.File) { f.Set("alice", "email-pending", "new@example.org") },
		"take groups":           func(f *settingsfile.File) { f.Set("alice", "groups", "hiring") },
		"take from one's group": func(f *settingsfile.File) { f.Set("bob", "groups", "dev") },
		"put in one's group": func(f *settingsfile.File) {
			f.Set("alice", "groups", "dev, hiring")
			f.SetGroup("dev", "owners", "alice, bob")
		},
	} {
		t.Run(name, func(t *testing.T) {
			wk, post := savedOverWiki(t, savedOverChanges()[name])
			saved := wikitest.WriteOverNext(t, wk, func(_, now string) string { return savedOverEdited(t, now, next) })
			w := post()
			saved()
			if w.Code != http.StatusSeeOther {
				t.Errorf("%d, %s", w.Code, w.Body)
			}
		})
	}
}

// A renaming, an end or a removal saved over leaves the spaces' lists as
// they were, and sent again it is made, the lists with it.
func TestAChangeSavedOverIsMadeAgainWithTheListsAsTheyWere(t *testing.T) {
	const was = "members = bob:owns, alice:reads, @dev:writes\n"
	for name, want := range map[string]string{
		"rename a group": "members = bob:owns, alice:reads, @build:writes\n",
		"end a group":    "members = bob:owns, alice:reads\n",
		"remove":         "members = bob:owns, @dev:writes\n",
	} {
		c := savedOverChanges()[name]
		if name == "remove" { // the group stays, with its owner
			c.before = func(f *settingsfile.File) { f.SetGroup("dev", "owners", "bob") }
		}
		wk, post := savedOverWiki(t, c)
		named := func() string {
			t.Helper()
			b, err := os.ReadFile(wk.Store.StatePath(people.SpaceFilesDir, "shed"))
			if err != nil {
				t.Fatal(err)
			}
			return string(b)
		}
		gitDoorSpaceFile(t, wk, "shed", was)
		wk.Spaces.ReloadSettings()
		saved := wikitest.SaveOverNext(t, wk)
		w := post()
		saved()
		if w.Code != http.StatusConflict || named() != was {
			t.Errorf("%s, saved over: %d, the list: %s", name, w.Code, named())
		}
		if w := post(); w.Code != http.StatusSeeOther || named() != want {
			t.Errorf("%s, again: %d, the list: %s, want %s", name, w.Code, named(), want)
		}
	}
}

// No link is mailed for an address that isn't kept, by whoever set it, nor
// where another was set right after: it would lead nowhere.
func TestNoLinkIsMailedForAnAddressSavedOver(t *testing.T) {
	for _, name := range []string{"set one's address", "set a user's address"} {
		for by, host := range map[string]func(old, now string) string{
			"the older text": func(old, _ string) string { return old + "# a note\n" },
			"another address": func(_, now string) string {
				return savedOverEdited(t, now, func(f *settingsfile.File) { f.Set("alice", "email-pending", "other@example.org") })
			},
			"a broken file": func(_, now string) string { return "[user\n" + now },
		} {
			t.Run(name+", "+by, func(t *testing.T) {
				wk, post := savedOverWiki(t, savedOverChanges()[name])
				saved := wikitest.WriteOverNext(t, wk, host)
				w := post()
				saved()
				if _, err := os.Stat(wk.Store.StatePath("confirms")); w.Code != http.StatusConflict || !errors.Is(err, os.ErrNotExist) {
					t.Errorf("%d to %q, links counted: %v", w.Code, w.Header().Get("Location"), err)
				}
			})
		}
	}
}

// A setting of the Wiki tab saved over isn't said done either, then it is
// made; with a broken file it isn't known, and another setting changed right
// after leaves it done.
func TestASettingOfTheWikiSavedOverIsNotSaidDone(t *testing.T) {
	for name, c := range map[string]struct {
		form url.Values
		done func(s *wiki.Settings) bool
	}{
		"timezone":      {url.Values{"timezone": {"Europe/Vienna"}}, func(s *wiki.Settings) bool { return s.Timezone == "Europe/Vienna" }},
		"listed-spaces": {url.Values{"listed": {"no"}}, func(s *wiki.Settings) bool { return !s.ListedSpaces }},
		"editor":        {url.Values{"editor": {"visual"}}, func(s *wiki.Settings) bool { return s.Editor == people.EditorVisual }},
	} {
		t.Run(name, func(t *testing.T) {
			change := savedOverChange{by: "bob", path: "/admin/wiki/" + name, form: c.form}
			wk, post := savedOverWiki(t, change)
			saved := wikitest.SaveOverNext(t, wk)
			w := post()
			saved()
			if w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "not changed: the settings were changed at the same time.") || c.done(wk.Store.Settings()) {
				t.Errorf("saved over: %d to %q, %s", w.Code, w.Header().Get("Location"), w.Body)
			}
			if w := post(); w.Code != http.StatusSeeOther || !c.done(wk.Store.Settings()) {
				t.Errorf("again: %d, %s", w.Code, w.Body)
			}
			for host, want := range map[string]int{"[user\n": http.StatusConflict, "signup-role = viewer\n": http.StatusSeeOther} {
				wk, post := savedOverWiki(t, change)
				saved := wikitest.WriteOverNext(t, wk, func(_, now string) string { return host + now })
				w := post()
				saved()
				if w.Code != want || want == http.StatusConflict && !strings.Contains(w.Body.String(), "it may hold the change") {
					t.Errorf("%q written before it: %d, want %d, %s", host, w.Code, want, w.Body)
				}
			}
		})
	}
}

// What the Wiki tab sets back to its default is looked for as well.
func TestASettingOfTheWikiTakenBackIsSaidDone(t *testing.T) {
	t.Parallel()
	for name, form := range map[string]url.Values{"timezone": {"timezone": {""}}, "listed-spaces": {"listed": {"yes"}}, "editor": {"editor": {people.EditorMarkdown}}} {
		_, post := savedOverWiki(t, savedOverChange{by: "bob", path: "/admin/wiki/" + name, form: form, before: func(f *settingsfile.File) {
			f.Set("", "timezone", "Europe/Vienna")
			f.Set("", "listed-spaces", "no")
			f.Set("", "editor", people.EditorVisual)
		}})
		if w := post(); w.Code != http.StatusSeeOther {
			t.Errorf("%s: %d, %s", name, w.Code, w.Body)
		}
	}
}

// A renaming that holds, but whose new name was taken off a list that names
// a group of the old name too, is answered as made, not as refused; the page
// after it says that lists lost the name, and which space's isn't said.
func TestARenamingThatLostSomeListsIsAnsweredAsMade(t *testing.T) {
	wk, post := savedOverWiki(t, savedOverChanges()["rename a group"])
	gitDoorSpaceFile(t, wk, "barn", "title = Barn\nmembers = @dev:writes\n")
	gitDoorSpaceFile(t, wk, "shed", "title = Shed\nmembers = @dev:owns\n")
	saved := wikitest.WriteOverNext(t, wk, func(_, now string) string {
		gitDoorSpaceFile(t, wk, "shed", "title = Shed\nmembers = @build:owns\n") // by hand: the renamed group's alone
		return savedOverEdited(t, now, func(f *settingsfile.File) { f.SetGroup("dev", "owners", "alice") })
	})
	w := post()
	saved()
	if w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/groups?done=renamed-lost&group=build" {
		t.Fatalf("%d to %q, %s", w.Code, w.Header().Get("Location"), w.Body)
	}
	req := withUser(httptest.NewRequest("GET", w.Header().Get("Location"), nil), "bob")
	req.AddCookie(gateSession(t, wk, "bob"))
	page := httptest.NewRecorder()
	web(wk).routes().ServeHTTP(page, req)
	_, said, _ := strings.Cut(page.Body.String(), "The group is called build now, but ")
	said, _, _ = strings.Cut(said, "</p>")
	if page.Code != http.StatusOK || !strings.Contains(said, "@build taken off") || strings.Contains(said, "arn") {
		t.Errorf("the page after it: %d, says %q", page.Code, said)
	}
}
