package spaces

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/people"
	"zonewiki/internal/store"
)

// What ends before a wiki's first users take effect: every connection and
// every admin's link, though who made them is a user and an admin of the
// settings in effect, and every share link; the host's own link stays. A file that can't be
// read is an error, not "none there".
func TestNamedAccessFromBeforeEndsWhole(t *testing.T) {
	t.Parallel()
	wk := spacesNamingWiki(t, store.ReposFormat, true)
	if _, _, err := wk.Access.NewGrant("alice", "C", people.HashToken("c"), "client.example", access.Less{}, func(string) bool { return true }); err != nil {
		t.Fatal(err)
	}
	for name, by := range map[string]string{"carol": "alice", "dave": ""} {
		if _, err := wk.MakeLink(wk.Settings(), "invite", name, people.RoleEditor, by); err != nil {
			t.Fatal(err)
		}
	}
	shares := wk.StatePath("share-links")
	link := `[{"id": "S", "hash": "` + people.HashToken("s") + `", "target": "main/p", "folder": false, "by": "alice", "made": "2026-05-04T12:00:00Z", "until": "2026-08-02T12:00:00Z", "moving": false}]`
	if err := os.WriteFile(shares, []byte(link), 0o600); err != nil { // by hand: the main space has no list yet
		t.Fatal(err)
	}
	if err := wk.endAccessFromBefore(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(shares); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the share links' file is left: %v", err)
	}
	if err := os.MkdirAll(filepath.Join(shares, "in it"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := wk.endAccessFromBefore(); err == nil {
		t.Error("share links that can't be ended: no error")
	}
	if err := os.RemoveAll(shares); err != nil {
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

// The first user added by a command, which has no settings in effect, to a
// wiki that lost its users' file, while an invite there can't be ended: an
// error, nothing worse.
func TestNamedAccessFirstUserByACommandRefusedWhileAnInviteStays(t *testing.T) {
	t.Parallel()
	wk, _ := spacesConfig(t, linkStampUser("alice", "role = admin\n"))
	if err := store.WriteFormatIn(wk.Cfg.Data); err != nil {
		t.Fatal(err)
	}
	if _, err := wk.MakeLink(wk.Settings(), "invite", "carol", people.RoleEditor, ""); err != nil {
		t.Fatal(err)
	}
	h, err := wk.LockSettings()
	if err != nil {
		t.Fatal(err)
	}
	text, _, err := h.Text()
	h.Unlock()
	lock := wk.linksPath() + ".lock"
	if err := errors.Join(err, os.Remove(lock), os.Mkdir(lock, 0o700)); err != nil {
		t.Fatal(err)
	}
	wk.Current.Store(nil)
	if _, _, err := wk.ReadyForFirstUser(text); err == nil || !strings.Contains(err.Error(), "No user was added") {
		t.Errorf("%v, want it refused", err)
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
// refuses.
func TestNamedAccessNoAdoptBeforeTheNaming(t *testing.T) {
	t.Parallel()
	for _, users := range []bool{true, false} {
		wk := spacesNamingWiki(t, store.ReposFormat, users)
		format := func() string {
			_, refused := wk.AdoptSpaceChecks("barn", "", people.MainFirstList(), false)
			for _, r := range refused {
				if r.Word == "format" {
					return r.Text
				}
			}
			return ""
		}
		if got := format(); got != "" {
			t.Errorf("users %v, named: %s", users, got)
		}
		if err := store.WriteUnnamedIn(wk.Cfg.Data); err != nil {
			t.Fatal(err)
		}
		if got := format(); !strings.Contains(got, "add the first user first (zonewiki user add NAME), start Zonewiki once") {
			t.Errorf("users %v, not named: %q", users, got)
		}
		if err := os.WriteFile(wk.FormatPath(), []byte("4 un\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if got := format(); !strings.Contains(got, "can't be read") {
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
	if err := wk.NameAtStart(store.NameNow); err != nil {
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
// named wiki, which lost its users' file, the connections and the links
// from before end, the host's own link too, and no list is written for a
// main space that lost its own; on
// one not named yet the list is written, and the naming ends them. A
// sweep that fails, a main space's file that can't be looked at, or
// settings that can't be locked (a change of format cut off since the folder was
// taken) is an error with nothing written, and so is a settings file that
// isn't as the caller read it.
func TestNamedAccessReadyForFirstUser(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		unnamed bool
		set     func(t *testing.T, wk *spacesTestWiki)
		fails   bool
		left    int  // connections, and links by alice and by the host
		moved   bool // the settings file isn't as the caller read it
	}{
		"named":              {},
		"named, main's file": {set: func(t *testing.T, wk *spacesTestWiki) { spacesWriteSpace(t, wk, "main", "members = alice:owns\n") }},
		"named, links unreadable": {set: func(t *testing.T, wk *spacesTestWiki) {
			if err := os.Remove(wk.linksPath()); err != nil {
				t.Fatal(err)
			}
			namingReloadFolderAt(t, wk.linksPath())
		}, fails: true},
		"named, the settings can't be locked": {set: func(t *testing.T, wk *spacesTestWiki) {
			wk.FormatRefusal = func(string) error { return errors.New("cut off in its switch") }
		}, fails: true, left: 1},
		"named, main's file can't be looked at": {set: func(t *testing.T, wk *spacesTestWiki) {
			if err := os.WriteFile(wk.StatePath(people.SpaceFilesDir), nil, 0o600); err != nil {
				t.Fatal(err)
			}
		}, fails: true, left: 1},
		"named, the settings file put back": {moved: true, fails: true, left: 1},
		"named, the settings file can't be read": {set: func(t *testing.T, wk *spacesTestWiki) {
			if err := os.Remove(wk.ConfigPath()); err != nil {
				t.Fatal(err)
			}
			namingReloadFolderAt(t, wk.ConfigPath())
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
			for name, by := range map[string]string{"carol": "alice", "dave": ""} {
				if _, err := wk.MakeLink(wk.Settings(), "invite", name, people.RoleEditor, by); err != nil {
					t.Fatal(err)
				}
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
			read := ""
			if !c.moved {
				b, _ := os.ReadFile(wk.ConfigPath())
				read = string(b)
			}
			lost, ended, err := wk.ReadyForFirstUser(read)
			if (err != nil) != c.fails || err == nil && (lost == c.unnamed || ended != 2-2*c.left) {
				t.Errorf("lost %v, %d links ended, %v; want lost %v, %d, an error %v", lost, ended, err, !c.unnamed, 2-2*c.left, c.fails)
			}
			if links, err := wk.ReadLinks(); err == nil && len(links) != 2*c.left {
				t.Errorf("links: %+v; want %d", links, 2*c.left)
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

// The host's own link that can't be ended (the links read, their lock not
// had) is an error too, though no admin's link is there to end: else the
// first user would be saved with it open.
func TestNamedAccessHostsLinkThatCantBeEnded(t *testing.T) {
	t.Parallel()
	wk := spacesNamingWiki(t, store.ReposFormat, true)
	if _, err := wk.MakeLink(wk.Settings(), "invite", "dave", people.RoleAdmin, ""); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(wk.linksPath() + ".lock"); err != nil {
		t.Fatal(err)
	}
	namingReloadFolderAt(t, wk.linksPath()+".lock")
	if _, _, err := wk.ReadyForFirstUser(spacesFileText(t, wk, wk.ConfigPath())); err == nil || !strings.Contains(err.Error(), "No user was added") {
		t.Errorf("%v, want refused", err)
	}
}

// The main space is no one's where its file as it is now takes in none of
// the settings' users: not there, empty, or naming others alone; one that
// can't be read is said so, not taken for one that lets no one in or isn't
// there.
func TestNamedAccessMainSpaceNoOnes(t *testing.T) {
	t.Parallel()
	for file, want := range map[string][2]bool{
		"(none)": {true, false}, "": {true, true}, "members =\n": {true, true}, "members = bob:owns\n": {true, true}, "members = @dev:owns\n": {true, true},
		"members = alice:owns\n": {false, true}, "members = admins:owns\n": {false, true}, "members = everyone:reads\n": {false, true},
	} {
		wk := spacesNamingWiki(t, store.ReposFormat, true)
		if file != "(none)" {
			spacesWriteSpace(t, wk, "main", file)
		}
		if noOnes, there, err := wk.MainSpaceNoOnes(naming4Alice("")); noOnes != want[0] || there != want[1] || err != nil {
			t.Errorf("%q: no one's %v, there %v, %v; want %v", file, noOnes, there, err, want)
		}
	}
	for what, lay := range map[string]func(wk *spacesTestWiki) error{
		"a file in the folder's place": func(wk *spacesTestWiki) error { return os.WriteFile(wk.StatePath(people.SpaceFilesDir), nil, 0o600) },
		"the folder a link to nowhere": func(wk *spacesTestWiki) error { return os.Symlink("nowhere", wk.StatePath(people.SpaceFilesDir)) },
		"a link": func(wk *spacesTestWiki) error {
			spacesWriteSpace(t, wk, "dev", "members = bob:owns\n") // makes the folder
			return os.Symlink("dev", wk.StatePath(people.SpaceFilesDir, "main"))
		},
		"garbled": func(wk *spacesTestWiki) error { spacesWriteSpace(t, wk, "main", "nonsense = 1\n"); return nil },
	} {
		wk := spacesNamingWiki(t, store.ReposFormat, true)
		if err := lay(wk); err != nil {
			t.Fatal(err)
		}
		if noOnes, _, err := wk.MainSpaceNoOnes(naming4Alice("")); !noOnes || err == nil {
			t.Errorf("%s: no one's %v, %v; want an error", what, noOnes, err)
		}
	}
}
