package spaces

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/modetest"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/settingsfile"
	"zonewiki/internal/store"
)

const (
	whoForNobody = "members = \n"
	whoForFirst  = "members = everyone:writes, admins:owns\n"
)

// whoForWiki: a wiki not named yet as its first start leaves it: the home
// page Zonewiki makes in main/, no list of the main space.
func whoForWiki(t *testing.T) *spacesTestWiki {
	t.Helper()
	wk := namingReloadWiki(t)
	mustDo(t, wk.PagesByHand(map[string]string{"main/index": wk.HomeText(place.Everyone())}))
	return wk
}

// The main space is looked at where it is kept, a database too: the home
// page as it is made leaves the question open, an upload beside it doesn't.
func TestWhoForLooksWhereTheMainSpaceIsKeptOnEveryStore(t *testing.T) {
	foldersOnStores(t, func(t *testing.T, wk *spacesTestWiki) {
		mustDo(t, os.RemoveAll(wk.StatePath(people.SpaceFilesDir)))
		mustDo(t, store.WriteUnnamedIn(wk.Cfg.Data))
		land := func(rel, text string) {
			t.Helper()
			spacesSQLiteLand(t, wk, "alice", rel, &text)
		}
		land("main/index.md", wk.HomeText(place.Everyone()))
		if err := wk.WhoForAsked(); err != nil {
			t.Errorf("with its home page alone: %v", err)
		}
		land("main/_assets/a.png", "x")
		if err := wk.WhoForAsked(); err == nil || !strings.Contains(err.Error(), "main/_assets/a.png is in it") {
			t.Errorf("with an upload: %v", err)
		}
	})
}

// whoForPut: text in the wiki's file rel, as a hand puts it.
func whoForPut(t *testing.T, wk *spacesTestWiki, rel, text string) {
	t.Helper()
	at := filepath.Join(wk.Cfg.Data, filepath.FromSlash(rel))
	mustDo(t, os.MkdirAll(filepath.Dir(at), 0o700))
	mustDo(t, os.WriteFile(at, []byte(text), 0o600))
}

// whoForRead: what the wiki's file rel says, "none" where it isn't there,
// "unread" where it can't be read.
func whoForRead(wk *spacesTestWiki, rel string) string {
	b, err := os.ReadFile(filepath.Join(wk.Cfg.Data, filepath.FromSlash(rel)))
	switch {
	case errors.Is(err, os.ErrNotExist):
		return "none"
	case err != nil:
		return "unread"
	}
	return string(b)
}

// whoForList: what the main space's file says.
func whoForList(wk *spacesTestWiki) string { return whoForRead(wk, ".zone/spaces/main") }

// whoForUser: the edit that adds the first user name, as /setup's does.
func whoForUser(name string) func(f *settingsfile.File) error {
	return func(f *settingsfile.File) error {
		if len(f.Users) > 0 {
			return errors.New("the wiki has a user")
		}
		f.Set(name, "password", people.HashPassword(name+"-pw"))
		f.Set(name, "role", people.RoleAdmin)
		return nil
	}
}

// whoForCommand: the first user alice added by a command with the answer.
func whoForCommand(t *testing.T, wk *spacesTestWiki, answer WhoFor) error {
	t.Helper()
	f, err := people.ReadConfigFile(wk.ConfigPath())
	mustDo(t, err)
	if f == nil {
		f = settingsfile.Empty()
	}
	mustDo(t, whoForUser("alice")(f))
	return wk.SaveConfigFor(f, answer)
}

// Each condition of who a new wiki is for, alone: the question is
// asked, and an answer kept, only on a wiki that is really new; else an
// answer handed over all the same is refused under the lock, in words that
// name no file to who isn't signed in, and neither the settings nor the
// list is touched. Whatever can't be looked at refuses too.
func TestWhoForIsAskedOnlyOfANewWiki(t *testing.T) {
	t.Parallel()
	list := func(text string) func(*testing.T, *spacesTestWiki) {
		return func(t *testing.T, wk *spacesTestWiki) { whoForPut(t, wk, ".zone/spaces/main", text) }
	}
	page := func(slug, text string) func(*testing.T, *spacesTestWiki) {
		return func(t *testing.T, wk *spacesTestWiki) {
			mustDo(t, wk.PagesByHand(map[string]string{slug: text}))
		}
	}
	file := func(rel string) func(*testing.T, *spacesTestWiki) {
		return func(t *testing.T, wk *spacesTestWiki) { whoForPut(t, wk, rel, "x") }
	}
	link := func(rel string) func(*testing.T, *spacesTestWiki) {
		return func(t *testing.T, wk *spacesTestWiki) {
			at := filepath.Join(wk.Cfg.Data, filepath.FromSlash(rel))
			mustDo(t, os.MkdirAll(filepath.Dir(at), 0o700))
			_ = os.Remove(at)
			mustDo(t, os.Symlink("nowhere", at))
		}
	}
	for _, c := range []struct {
		name string
		put  func(*testing.T, *spacesTestWiki)
		why  string // in the reason; "": it is asked
	}{
		{"as its start leaves it", func(*testing.T, *spacesTestWiki) {}, ""},
		{"its .gitignore", file("main/.gitignore"), ""},
		{"its folder gone after a start", func(t *testing.T, wk *spacesTestWiki) {
			mustDo(t, os.RemoveAll(filepath.Join(wk.Cfg.Data, "main")))
		}, "can't be told"},
		{"the first list", list(whoForFirst), ""},
		{"the first list in other words", list("members = Everyone, admins:owns"), ""},
		{"nobody's list", list("members =\n"), ""},

		{"named", func(t *testing.T, wk *spacesTestWiki) { mustDo(t, store.WriteFormatIn(wk.Cfg.Data)) }, "it has a user"},
		{"a format that can't be read", func(t *testing.T, wk *spacesTestWiki) {
			mustDo(t, os.WriteFile(wk.FormatPath(), []byte("nonsense\n"), 0o600))
		}, "can't be told"},
		{"imported", file(".zone/" + store.ImportedName), "imported"},
		{"public", func(_ *testing.T, wk *spacesTestWiki) { wk.Cfg.Public = store.PublicView }, "ZONE_PUBLIC"},

		{"the home page changed", page("main/index", "# Home\n\nWelcome.\n"), "main/index.md is in it"},
		{"another page", page("main/notes/plan", "# Plan\n"), "main/notes/plan.md is in it"},
		{"an upload", file("main/_assets/a.png"), "main/_assets/a.png is in it"},
		{"a list's tasks", file("main/_tasks/open.json"), "main/_tasks/open.json is in it"},
		{"a file Zonewiki doesn't know", file("main/.obsidian/app.json"), "main/.obsidian/app.json is in it"},
		{"a link", link("main/more"), "main/more is in it"},
		{"a link for its home page", link("main/index.md"), "main/index.md is in it"},
		{"a repository of someone's own", file("main/inner/.git/HEAD"), "can't be told"},

		{"a list of its own", list("members = alice:owns\n"), "a list of its own"},
		{"a list wider than the first", list("members = everyone:writes, admins:owns, bob:owns\n"), "a list of its own"},
		{"a list with a word that is no entry", list("members = every one\n"), "a list of its own"},
		{"nobody's list and a title", list("title = Ours\nmembers =\n"), "a list of its own"},
		{"a comment alone", list("# who?\n"), "a list of its own"},
		{"an empty file", list(""), "can't be told"},
		{"a file that can't be read", list("nonsense = 1\n"), "can't be told"},
		{"a home page that can't be read", func(t *testing.T, wk *spacesTestWiki) {
			modetest.Unreadable(t, filepath.Join(wk.Cfg.Data, "main", "index.md"))
		}, "can't be told"},
		{"a link for its list", link(".zone/spaces/main"), "can't be told"},
	} {
		for _, by := range []string{"alice", ""} { // at /setup, by a command
			name := c.name + map[string]string{"alice": ", at /setup", "": ", by a command"}[by]
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				wk := whoForWiki(t)
				c.put(t, wk)
				asked, keep := wk.JustMeRefused, func() error { return whoForCommand(t, wk, JustMe) }
				why := c.why
				if by != "" {
					asked, keep = wk.WhoForAsked, func() error { return wk.NameWikiFor(by, JustMe, whoForUser(by)) }
				} else if why == "ZONE_PUBLIC" {
					why = "" // a command may not know of it
				}
				settings, was := whoForRead(wk, ".zone/config"), whoForList(wk)
				err := asked()
				if why == "" {
					if err != nil {
						t.Errorf("not asked: %v", err)
					}
					if err := keep(); err != nil || whoForList(wk) != whoForNobody {
						t.Errorf("the answer isn't kept: %v, the list %q", err, whoForList(wk))
					}
					return
				}
				if err == nil || !strings.Contains(err.Error(), why) {
					t.Errorf("asked, or not for %q: %v", why, err)
				}
				err = keep()
				if !AnswerNotKept(err) {
					t.Fatalf("the answer isn't refused: %v", err)
				}
				if by != "" && err.Error() != msgWhoForGone.With().String() || by == "" && !strings.Contains(err.Error(), why) {
					t.Errorf("refused with %q", err)
				}
				if now := whoForRead(wk, ".zone/config"); now != settings {
					t.Errorf("the settings file is written: %q", now)
				}
				if now := whoForList(wk); now != was {
					t.Errorf("the list became %q, was %q", now, was)
				}
			})
		}
	}
}

// Both answers at /setup: the list is there as the wiki is named, and who
// comes after is in the main space or not by it; an answer replaces what
// one cut off before left, the list without its line in the log too. Each
// leaves a line in the log, and the Spaces page tells it.
func TestWhoForIsKept(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name, was string
		answer    WhoFor
		want      string
		shown     SpaceChange // but its time
	}{
		{"just me", "none", JustMe, whoForNobody, SpaceChange{By: "alice", AddsNobody: true}},
		{"me and others", "none", MeAndOthers, whoForFirst, SpaceChange{By: "alice", Added: []string{"everyone:writes", "admins:owns"}}},
		{"just me, again after a stop before its line", whoForNobody, JustMe, whoForNobody, SpaceChange{By: "alice", AddsNobody: true}},
		{"just me after me and others", whoForFirst, JustMe, whoForNobody, SpaceChange{By: "alice", Removed: []string{"everyone", "admins"}}},
		{"me and others after just me", whoForNobody, MeAndOthers, whoForFirst, SpaceChange{By: "alice", Added: []string{"everyone:writes", "admins:owns"}}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			wk := whoForWiki(t)
			if c.was != "none" {
				whoForPut(t, wk, ".zone/spaces/main", c.was)
			}
			mustDo(t, wk.NameWikiFor("alice", c.answer, whoForUser("alice")))
			if got := whoForList(wk); got != c.want {
				t.Errorf("the list: %q, want %q", got, c.want)
			}
			if got := spacesFileText(t, wk, wk.FormatPath()); got == namingReloadNotNamed {
				t.Error("the wiki isn't named")
			}
			alice := access.AsUser("alice")
			nobody := c.answer == JustMe
			if got := wk.Settings().NobodyInMain(); got != nobody {
				t.Errorf("nobody is in the main space: %v", got)
			}
			if got := wk.CanSee(alice, "main/index"); got == nobody {
				t.Errorf("alice sees its home page: %v", got)
			}
			got := wk.SpaceChanges(alice, place.MainSpaceFile)
			if want := map[bool]int{true: 1, false: 2}[nobody]; len(got) != want { // the newest: that alice came in
				t.Fatalf("the changes shown: %+v", got)
			}
			if g, w := got[len(got)-1], c.shown; g.By != w.By || g.AddsNobody != w.AddsNobody || strings.Join(g.Added, " ") != strings.Join(w.Added, " ") ||
				strings.Join(g.Removed, " ") != strings.Join(w.Removed, " ") {
				t.Errorf("the change shown: %+v, want %+v", g, w)
			}
			// So is an edit that changes no one's entry.
			mustDo(t, wk.ChangeSpaceFile("alice", place.MainSpaceFile, func(f *settingsfile.File, _ people.Space, _ *people.SpaceLogLine) error {
				f.Lines = append(f.Lines, "# a note")
				return nil
			}))
			if got := wk.SpaceChanges(alice, place.MainSpaceFile); !got[0].AddsNobody || got[0].By != "alice" {
				t.Errorf("after an edit that changes no entry: %+v", got)
			}
		})
	}
}

// An answer is for the first user, an admin, alone: handed over with a change
// that adds no admin, or of a wiki that has a user, though it isn't named
// yet, it is refused.
func TestWhoForIsTheFirstUsersAlone(t *testing.T) {
	t.Parallel()
	wk := whoForWiki(t)
	was := whoForRead(wk, ".zone/config")
	for what, edit := range map[string]func(f *settingsfile.File) error{
		"no user": func(f *settingsfile.File) error { f.Set("", "base-url", "https://wiki.example.org"); return nil },
		"a user who is no admin": func(f *settingsfile.File) error {
			f.Set("alice", "password", people.HashPassword("alice-pw"))
			return nil
		},
	} {
		if err := wk.NameWikiFor("alice", JustMe, edit); !AnswerNotKept(err) || whoForList(wk) != "none" || whoForRead(wk, ".zone/config") != was {
			t.Errorf("%s: %v, the list %q", what, err, whoForList(wk))
		}
	}
	mustDo(t, whoForCommand(t, wk, MeAndOthers))
	f, err := people.ReadConfigFile(wk.ConfigPath())
	mustDo(t, err)
	f.Set("bob", "password", people.HashPassword("bob-pw"))
	if err := wk.SaveConfigFor(f, JustMe); !AnswerNotKept(err) {
		t.Errorf("a second user's answer: %v", err)
	}
	if got := whoForList(wk); got != whoForFirst {
		t.Errorf("the list became %q", got)
	}
}

// Where the list, or "Just me"'s line in the log, can't be written, no user
// is added, and who isn't signed in is told no path, and what sending again may do.
func TestWhoForThatCantBeWrittenAddsNoOne(t *testing.T) {
	t.Parallel()
	const closed = "the lists' folder, closed to writes"
	for _, at := range []string{people.SpaceFilesDir, people.SpacesLogName, closed} {
		if at == closed && !modetest.FolderModeHolds(t) {
			continue
		}
		for _, by := range []string{"alice", ""} {
			wk := whoForWiki(t)
			path := wk.StatePath(at)
			switch at {
			case people.SpaceFilesDir:
				mustDo(t, os.RemoveAll(path))
				mustDo(t, os.WriteFile(path, nil, 0o600)) // a file for the folder of the lists
			case closed: // it is found and looked at, and the list's write fails
				path = wk.StatePath(people.SpaceFilesDir)
				mustDo(t, os.MkdirAll(path, 0o700))
				mustDo(t, os.Chmod(path, 0o500))
				t.Cleanup(func() { mustDo(t, os.Chmod(path, 0o700)) })
			default:
				mustDo(t, os.Mkdir(path, 0o700))
			}
			was := whoForRead(wk, ".zone/config")
			var err error
			if by == "" {
				err = whoForCommand(t, wk, JustMe)
			} else {
				err = wk.NameWikiFor(by, JustMe, whoForUser(by))
			}
			if !AnswerNotKept(err) || by != "" && (strings.Contains(err.Error(), ".zone") || !strings.Contains(err.Error(), "may set the wiki up without that choice")) {
				t.Errorf("%s by %q: %v", at, by, err)
			}
			if now := whoForRead(wk, ".zone/config"); now != was {
				t.Errorf("%s by %q: the settings file is written: %q", at, by, now)
			}
		}
	}
}

// What the host does while the answer's change is under way, here as alice's
// name is taken out of another space's list, leaves no answer behind: a first
// user written by hand isn't given it, and a page that came into main/ isn't
// closed to who comes later.
func TestWhoForLeavesWhatCameMeanwhile(t *testing.T) {
	t.Parallel()
	host := settingsfile.Empty()
	mustDo(t, whoForUser("bob")(host))
	for _, c := range []struct {
		name, rel, text string
		notKept         bool // else the settings moved
	}{
		{"a first user by hand", ".zone/config", host.Text(), false},
		{"a page", "main/plan.md", "# Plan\n", true},
	} {
		wk := whoForWiki(t)
		for _, list := range []string{"barn", "shed"} {
			whoForPut(t, wk, ".zone/spaces/"+list, "members = alice:owns, bob:owns\n")
		}
		settings, done := whoForRead(wk, ".zone/config"), false
		wk.Clock = func() time.Time { // asked for shed's line, barn's list written (twinsOnce)
			if !done && !strings.Contains(whoForRead(wk, ".zone/spaces/barn"), "alice") {
				done = true
				whoForPut(t, wk, c.rel, c.text)
			}
			return time.Now()
		}
		err := wk.NameWikiFor("alice", JustMe, whoForUser("alice"))
		if !done {
			t.Fatalf("%s: nothing was staged: %v", c.name, err)
		}
		if err == nil || AnswerNotKept(err) != c.notKept {
			t.Errorf("%s: %v, the answer refused: %v", c.name, err, AnswerNotKept(err))
		}
		if got := whoForList(wk); got != "none" {
			t.Errorf("%s: the answer is left: %q", c.name, got)
		}
		if !c.notKept {
			settings = c.text
		}
		if got := whoForRead(wk, ".zone/config"); got != settings {
			t.Errorf("%s: the settings became %q", c.name, got)
		}
	}
}

// An answer written whose user isn't, as the settings file can't be written
// or the naming is refused and taken back, leaves the list and no user: the
// question is open again, and the new answer replaces the one left.
func TestWhoForLeftWithoutItsUserIsAskedAgain(t *testing.T) {
	t.Parallel()
	for _, what := range []string{"the settings can't be written", "the naming is refused"} {
		wk := whoForWiki(t)
		var mend func()
		if what == "the naming is refused" {
			grants := wk.GrantsPath() // whose sweep a naming does last
			namingReloadFolderAt(t, grants)
			mend = func() { mustDo(t, os.RemoveAll(grants)) }
		} else {
			if !modetest.FolderModeHolds(t) {
				continue
			}
			mustDo(t, os.MkdirAll(wk.StatePath(people.SpaceFilesDir), 0o700))
			mustDo(t, os.WriteFile(wk.StatePath(people.SpacesLogName), nil, 0o600))
			mustDo(t, os.WriteFile(wk.StatePath(people.SpacesLogName+".lock"), nil, 0o600))
			mustDo(t, os.Chmod(wk.StatePath(), 0o500))
			mend = func() { mustDo(t, os.Chmod(wk.StatePath(), 0o700)) }
		}
		err := wk.NameWikiFor("alice", JustMe, whoForUser("alice"))
		mend()
		if err == nil || AnswerNotKept(err) || whoForList(wk) != whoForNobody || len(SettingsOf(whoForRead(wk, ".zone/config")).Users) > 0 {
			t.Errorf("%s: %v, the list %q", what, err, whoForList(wk))
		}
		if err := wk.WhoForAsked(); err != nil {
			t.Errorf("%s: not asked again: %v", what, err)
		}
		mustDo(t, wk.NameWikiFor("bob", MeAndOthers, whoForUser("bob")))
		if got := whoForList(wk); got != whoForFirst {
			t.Errorf("%s: the new answer left the list %q", what, got)
		}
	}
}

// Two answers at once: one user is added, and the list is the answer of
// that one, never the other's. First in the order that loses an answer most
// surely, the second's whole naming while the first has read the file.
func TestWhoForTwoAnswersAtOnce(t *testing.T) {
	t.Parallel()
	answers := map[string]WhoFor{"alice": JustMe, "bob": MeAndOthers}
	lists := map[string]string{"alice": whoForNobody, "bob": whoForFirst}
	check := func(t *testing.T, wk *spacesTestWiki, errs map[string]error) {
		t.Helper()
		users := SettingsOf(whoForRead(wk, ".zone/config")).Users
		if len(users) != 1 {
			t.Fatalf("%d users: %v", len(users), errs)
		}
		for name := range answers {
			_, in := users[name]
			if in != (errs[name] == nil) {
				t.Errorf("%s is added: %v, told %v", name, in, errs[name])
			}
			if in && whoForList(wk) != lists[name] {
				t.Errorf("%s's answer: the list %q", name, whoForList(wk))
			}
		}
	}
	for first, second := range map[string]string{"alice": "bob", "bob": "alice"} {
		wk := whoForWiki(t)
		errs := map[string]error{}
		errs[first] = wk.NameWikiFor(first, answers[first], func(f *settingsfile.File) error {
			errs[second] = wk.NameWikiFor(second, answers[second], whoForUser(second))
			return whoForUser(first)(f)
		})
		if errs[second] != nil || errs[first] == nil {
			t.Errorf("%s within %s: %v", second, first, errs)
		}
		check(t, wk, errs)
	}
	for range 5 {
		wk := whoForWiki(t)
		var mu sync.Mutex
		var both sync.WaitGroup
		errs := map[string]error{}
		for name, answer := range answers {
			both.Go(func() {
				err := wk.NameWikiFor(name, answer, whoForUser(name))
				mu.Lock()
				defer mu.Unlock()
				errs[name] = err
			})
		}
		both.Wait()
		check(t, wk, errs)
	}
}
