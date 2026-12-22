package spaces

import (
	"os"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/people"
	"zonewiki/internal/store"
)

// What ends before a wiki's first users take effect: every connection and
// every admin's link, though who made them is a user and an admin of the
// settings in effect; the host's own link stays. A file that can't be
// read is an error, not "none there".
func TestNamedAccessFromBeforeEndsWhole(t *testing.T) {
	t.Parallel()
	wk := spacesNamingWiki(t, store.ReposFormat, true)
	if _, _, err := wk.Access.NewGrant("alice", "C", people.HashToken("c"), "client.example", access.Less{}, func(string) bool { return true }); err != nil {
		t.Fatal(err)
	}
	for name, by := range map[string]string{"carol": "alice", "dave": ""} {
		if _, err := wk.MakeLink(wk.LatestSettings(), "invite", name, people.RoleEditor, by); err != nil {
			t.Fatal(err)
		}
	}
	if err := wk.endAccessFromBefore(); err != nil {
		t.Fatal(err)
	}
	if grants, err := wk.Access.ReadGrants(); len(grants) != 0 || err != nil {
		t.Errorf("connections left: %+v, %v", grants, err)
	}
	if links, err := wk.ReadLinks(); err != nil || len(links) != 1 || links[0].User != "dave" {
		t.Errorf("links left: %+v, %v; want the host's alone", links, err)
	}
	for what, path := range map[string]string{"connections": wk.GrantsPath(), "links": wk.linksPath()} {
		if err := os.RemoveAll(path); err != nil || os.Mkdir(path, 0o700) != nil {
			t.Fatal("no folder in the file's place")
		}
		if err := wk.endAccessFromBefore(); err == nil {
			t.Errorf("%s that can't be read: no error", what)
		}
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
	}
}

// A wiki in format 4 not named yet whose history names a user is refused
// its first one, as the naming would refuse it; the same history on a
// named one, which lost its users' file, isn't asked.
func TestNamedAccessNamingRefusedInFormat4(t *testing.T) {
	t.Parallel()
	for _, unnamed := range []bool{true, false} {
		wk := spacesNamingWiki(t, store.ReposFormat, false)
		if unnamed {
			if err := store.WriteUnnamedIn(wk.Cfg.Data); err != nil {
				t.Fatal(err)
			}
		}
		if err := wk.NamingRefused(); err != nil {
			t.Errorf("not named %v, Zonewiki's commits alone: %v", unnamed, err)
		}
		namingReloadUsersCommit(t, wk)
		err := wk.NamingRefused()
		if unnamed != (err != nil && strings.Contains(err.Error(), "this wiki had users before (maria made changes in its history)")) || !unnamed && err != nil {
			t.Errorf("not named %v, a user's commit: %v", unnamed, err)
		}
	}
}

// No repository is adopted into a wiki not named yet, one with its first
// user in the settings and not started since too: a user's commit in it
// would refuse the naming for good. A format file that can't be read
// refuses; a run that finishes a switch isn't asked.
func TestNamedAccessNoAdoptBeforeTheNaming(t *testing.T) {
	t.Parallel()
	for _, users := range []bool{true, false} {
		wk := spacesNamingWiki(t, store.ReposFormat, users)
		format := func(at AdoptResume) string {
			for _, r := range wk.AdoptSpaceChecks("barn", "", people.MainFirstList(), at) {
				if r.Word == "format" {
					return r.Text
				}
			}
			return ""
		}
		if got := format(AdoptFirst); got != "" {
			t.Errorf("users %v, named: %s", users, got)
		}
		if err := store.WriteUnnamedIn(wk.Cfg.Data); err != nil {
			t.Fatal(err)
		}
		if got := format(AdoptFirst); !strings.Contains(got, "add the first user first (zonewiki user add NAME), start Zonewiki once") {
			t.Errorf("users %v, not named: %q", users, got)
		}
		if got := format(AdoptInSwitch); got != "" {
			t.Errorf("users %v, a switch to finish: %s", users, got)
		}
		if err := os.WriteFile(wk.FormatPath(), []byte("4 un\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if got := format(AdoptFirst); !strings.Contains(got, "can't be read") {
			t.Errorf("users %v, the format file cut off: %q", users, got)
		}
	}
}

// A start that names a wiki in format 4 has no noshare step, as a reload
// has none (TestNameWikiFormat4NoNoshareStep): noshare naming private/
// and groups/ folders stays as written, in the file and in effect.
func TestNamedAccessStartInFormat4LeavesNoshare(t *testing.T) {
	t.Parallel()
	wk := spacesNamingWiki(t, 0, false)
	if err := store.WriteUnnamedIn(wk.Cfg.Data); err != nil {
		t.Fatal(err)
	}
	text := naming4Alice("noshare = #noshare, private/alice/diary/, groups/\n")
	s, err := people.LoadSettings(spacesMustParse(t, text))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(wk.ConfigPath(), []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	wk.StartSettings(s)
	if err := wk.NameAtStart(store.ReposFormat, store.NameNow); err != nil {
		t.Fatal(err)
	}
	if got := spacesFileText(t, wk, wk.ConfigPath()); got != text {
		t.Errorf("the settings file changed: %q", got)
	}
	if got := strings.Join(wk.Settings().NoshareFolder, " "); got != "private/alice/diary/ groups/" {
		t.Errorf("noshare in effect: %q", got)
	}
}

// What zonewiki user add does before a wiki's first user is saved: on a
// named wiki, which lost its users' file, the connections from before end
// and no list is written for a main space that lost its own (said so); on
// one not named yet the list is written, and the naming ends them. A
// sweep that fails, or a main space's file that can't be looked at, is an
// error with nothing written.
func TestNamedAccessReadyForFirstUser(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		unnamed bool
		set     func(t *testing.T, wk *spacesTestWiki)
		lost    bool
		fails   bool
		left    int // connections
	}{
		"named":                   {lost: true},
		"named, main's file":      {set: func(t *testing.T, wk *spacesTestWiki) { spacesWriteSpace(t, wk, "main", "members = alice:owns\n") }},
		"named, links unreadable": {set: func(t *testing.T, wk *spacesTestWiki) { namingReloadFolderAt(t, wk.linksPath()) }, fails: true},
		"named, main's file can't be looked at": {set: func(t *testing.T, wk *spacesTestWiki) {
			if err := os.WriteFile(wk.StatePath(people.SpaceFilesDir), nil, 0o600); err != nil {
				t.Fatal(err)
			}
		}, fails: true, left: 1},
		"not named yet": {unnamed: true, left: 1},
		"the format file cut off": {set: func(t *testing.T, wk *spacesTestWiki) {
			if err := os.WriteFile(wk.FormatPath(), []byte("4 un\n"), 0o600); err != nil {
				t.Fatal(err)
			}
		}, fails: true, left: 1},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			wk := spacesNamingWiki(t, store.ReposFormat, true)
			if _, _, err := wk.Access.NewGrant("alice", "C", people.HashToken("c"), "client.example", access.Less{}, func(string) bool { return true }); err != nil {
				t.Fatal(err)
			}
			if c.unnamed {
				if err := store.WriteUnnamedIn(wk.Cfg.Data); err != nil {
					t.Fatal(err)
				}
			}
			main := wk.StatePath(people.SpaceFilesDir, "main")
			if c.set != nil {
				c.set(t, wk)
			}
			was, _ := os.ReadFile(main)
			lost, err := wk.ReadyForFirstUser()
			if lost != c.lost || (err != nil) != c.fails {
				t.Errorf("main's list lost %v, %v; want %v, an error %v", lost, err, c.lost, c.fails)
			}
			if grants, err := wk.Access.ReadGrants(); len(grants) != c.left || err != nil {
				t.Errorf("connections: %+v, %v; want %d", grants, err, c.left)
			}
			now, _ := os.ReadFile(main)
			if wrote := string(now) != string(was); wrote != c.unnamed {
				t.Errorf("the main space's file written: %v, want %v: %q", wrote, c.unnamed, now)
			}
		})
	}
}
