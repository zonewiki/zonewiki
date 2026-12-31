package spaces

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/settingsfile"
	"zonewiki/internal/store"
)

// spacesNamingWiki: a wiki with git and its first commit, at format (0: none
// noted), with the user alice where users, without the main
// space's file. The format says a wiki named already
// (namingReloadWiki: one not named yet).
func spacesNamingWiki(t *testing.T, format int, users bool) *spacesTestWiki {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	text := ""
	if users {
		text = "[user alice]\npassword = " + people.HashPassword("alice-pw") + "\nrole = admin\n"
	}
	wk, _ := spacesConfig(t, text)
	if err := os.RemoveAll(wk.StatePath(people.SpaceFilesDir)); err != nil || os.Remove(wk.StatePath(people.SpacesLogName)) != nil {
		t.Fatal("the spaces' files are still there")
	}
	wk.TakeSpacesNow()
	wk.Cfg.Caps.History = true
	if err := wk.GitSetup(); err != nil {
		t.Fatal(err)
	}
	if format != 0 {
		if err := store.WriteFormatIn(wk.Cfg.Data); err != nil {
			t.Fatal(err)
		}
	}
	return wk
}

// namingReloadWiki: spacesNamingWiki without users as a new wiki's start
// leaves it: its format file says that it is not named yet.
func namingReloadWiki(t *testing.T) *spacesTestWiki {
	t.Helper()
	wk := spacesNamingWiki(t, 0, false)
	if err := store.WriteUnnamedIn(wk.Cfg.Data); err != nil {
		t.Fatal(err)
	}
	return wk
}

// spacesNamingNamed: wk is named as a naming at a reload leaves it:
// WikiFormat noted (in no commit: TestNameWikiFormat4CommitsNothingAtRoot), the main space's first list in effect.
func spacesNamingNamed(t *testing.T, wk *spacesTestWiki) {
	t.Helper()
	if got := spacesFileText(t, wk, wk.FormatPath()); got != strconv.Itoa(store.WikiFormat)+"\n" {
		t.Errorf(".zone/format: %q", got)
	}
	if text := spacesFileText(t, wk, wk.StatePath(people.SpaceFilesDir, place.MainSpaceFile)); !strings.Contains(text, "members") {
		t.Errorf("the main space's file: %q", text)
	}
	if !wk.ManagesSpace(access.AsUser("alice"), place.MainSpaceFile) {
		t.Error("the main space's file isn't in effect: alice, an admin, doesn't manage it")
	}
}

// namingReloadNotNamed: what the format file of a wiki not named yet says
// (store.WriteUnnamedIn).
var namingReloadNotNamed = strconv.Itoa(store.ReposFormat) + " unnamed\n"

// namingReloadSetup: what /setup does with a name, the first user alice
// (an admin): the main space's file, then the settings changed and taken
// (ChangeSettings); its error.
func namingReloadSetup(wk *spacesTestWiki) error {
	if err := wk.WriteMainSpace(""); err != nil {
		return err
	}
	return wk.ChangeSettings("alice", func(f *settingsfile.File) error {
		f.Set("alice", "password", people.HashPassword("alice-pw"))
		f.Set("alice", "role", "admin")
		return nil
	})
}

// namingReloadUnnamed: wk as a refused naming leaves it: the settings
// from before in effect, the file taken back, the format still saying that
// the wiki is not named yet.
func namingReloadUnnamed(t *testing.T, wk *spacesTestWiki, what string) {
	t.Helper()
	if wk.Settings().Users != nil {
		t.Errorf("%s: the users are in effect", what)
	}
	if b, _ := spacesReadFile(t, wk, wk.ConfigPath()); strings.Contains(string(b), "[user alice]") {
		t.Errorf("%s: the settings file isn't taken back: %q", what, b)
	}
	if got := spacesFileText(t, wk, wk.FormatPath()); got != namingReloadNotNamed {
		t.Errorf("%s: .zone/format: %q", what, got)
	}
}

// The first user set at /setup while Zonewiki runs names the wiki as a
// start does: its format noted, the main space's first list
// in effect; and no commit is made in the user's name on the way.
func TestNamingAtReload(t *testing.T) {
	t.Parallel()
	spacesOnDiskOnly(t, "git's authors")
	wk := namingReloadWiki(t)
	if err := namingReloadSetup(wk); err != nil {
		t.Fatal(err)
	}
	if wk.Settings().Users["alice"] == nil {
		t.Fatal("alice isn't in effect")
	}
	spacesNamingNamed(t, wk)
	if authors := spacesGitIn(t, wk, "main", "log", "--format=%an"); strings.Contains(authors, "alice") {
		t.Errorf("a commit in alice's name during the naming: %q", authors)
	}
}

// The reload's naming (nameAtReload) leaves the users to the reload to
// put in effect: when it returns, the format says the wiki is named and the
// settings in effect are still those without users.
func TestNamingAtReloadPutsNoUserInEffect(t *testing.T) {
	t.Parallel()
	wk := namingReloadWiki(t)
	f := spacesMustParse(t, "[user alice]\npassword = "+people.HashPassword("alice-pw")+"\nrole = admin\n")
	s, err := people.LoadSettings(f)
	if err != nil {
		t.Fatal(err)
	}
	wk.ReloadMu.Lock()
	err = wk.nameAtReload(wk.Settings(), s)
	wk.ReloadMu.Unlock()
	if err != nil {
		t.Fatalf("the naming: %v", err)
	}
	if wk.Settings().Users != nil {
		t.Error("the users are in effect before the reload puts them there")
	}
	if text := spacesFileText(t, wk, wk.StatePath(people.SpaceFilesDir, place.MainSpaceFile)); !strings.Contains(text, "members") {
		t.Errorf("the main space's file, which no door wrote before: %q", text)
	}
	if text := spacesFileText(t, wk, wk.FormatPath()); text != strconv.Itoa(store.WikiFormat)+"\n" {
		t.Errorf(".zone/format: %q", text)
	}
}

// Pages in private/ or groups/ at the top of a wiki not named yet, put
// there by hand, don't keep it from being named, and are no one's after,
// alice's own name on the folder or not.
func TestNamingAtReloadLeavesOldFoldersNoOnes(t *testing.T) {
	t.Parallel()
	wk := namingReloadWiki(t)
	olds := []string{"private/alice/x.md", "groups/dev/plan.md"}
	for _, rel := range olds {
		spacesWriteTestPage(t, wk, rel)
	}
	if err := namingReloadSetup(wk); err != nil {
		t.Fatal(err)
	}
	spacesNamingNamed(t, wk)
	for _, rel := range olds {
		if wk.CanSeePath(access.AsUser("alice"), rel) {
			t.Errorf("alice, an admin, sees %s", rel)
		}
	}
}

// A naming at /setup is refused where a start would refuse it: a user's commit in the history
// (in format 4 only a backup is the way out); and where ending the connections and
// admin links from a time the wiki had users fails, before the format is
// noted. The form says why and how out of it, the change is taken back, the
// settings from before stay in effect, the wiki stays not named.
func TestNamingAtReloadRefused(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		set  func(t *testing.T, wk *spacesTestWiki)
		says []string
	}{
		"a user's commit": {namingReloadUsersCommit, []string{"maria made changes", "from one backup"}},
		"the connections can't be read": {func(t *testing.T, wk *spacesTestWiki) { namingReloadFolderAt(t, wk.GrantsPath()) },
			[]string{"ends every connection and admin link"}},
		"the links can't be read": {func(t *testing.T, wk *spacesTestWiki) { namingReloadFolderAt(t, wk.linksPath()) },
			[]string{"ends every connection and admin link"}},
		"the share links can't be ended": {func(t *testing.T, wk *spacesTestWiki) {
			namingReloadFolderAt(t, filepath.Join(wk.StatePath("share-links"), "in it"))
		}, []string{"ends every connection and admin link", ".zone/share-links"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			wk := namingReloadWiki(t)
			c.set(t, wk)
			err := namingReloadSetup(wk)
			var refused *SettingsRefused
			if !errors.As(err, &refused) {
				t.Fatalf("not refused: %v", err)
			}
			for _, says := range c.says {
				if !strings.Contains(err.Error(), says) {
					t.Errorf("the refusal doesn't say %q: %v", says, err)
				}
			}
			namingReloadUnnamed(t, wk, name)
		})
	}
}

// namingReloadFolderAt: a folder where the file at path goes, so it can't
// be read.
func namingReloadFolderAt(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(path, 0o700); err != nil {
		t.Fatal(err)
	}
}

// zonewiki user add while Zonewiki runs, on a wiki a start would refuse
// to name (a user's commit in its history): the reload refuses it too, says why
// (SettingsError), and keeps the settings from before; the file stays, as
// the host wrote it.
func TestNamingAtReloadAfterUserAddRefused(t *testing.T) {
	t.Parallel()
	wk := namingReloadWiki(t)
	namingReloadUsersCommit(t, wk)
	text := "[user alice]\npassword = " + people.HashPassword("alice-pw") + "\nrole = admin\n"
	if err := os.WriteFile(wk.ConfigPath(), []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	wk.ReloadSettings()
	if wk.Settings().Users != nil || !strings.Contains(wk.SettingsError(), "maria made changes in its history") {
		t.Errorf("taken: users %v, %q", wk.Settings().Users != nil, wk.SettingsError())
	}
	if b, _ := spacesReadFile(t, wk, wk.ConfigPath()); string(b) != text {
		t.Errorf("the file: %q", b)
	}
	if got := spacesFileText(t, wk, wk.FormatPath()); got != namingReloadNotNamed {
		t.Errorf(".zone/format: %q", got)
	}
}

// A format file changed by hand under a running Zonewiki whose wiki isn't
// named yet: the first user the settings file gets then doesn't name the
// wiki. The reload says why, no user is in effect, nothing of the naming is
// written, and the format file stays as it was.
func TestNamingAtReloadRefusesAFormatNotServed(t *testing.T) {
	t.Parallel()
	for format, says := range map[string]string{"5\n": "a newer Zonewiki wrote", "3\n": "both say a format"} {
		wk := namingReloadWiki(t)
		text := "[user alice]\npassword = " + people.HashPassword("alice-pw") + "\nrole = admin\n"
		if err := errors.Join(os.WriteFile(wk.FormatPath(), []byte(format), 0o600), os.WriteFile(wk.ConfigPath(), []byte(text), 0o600)); err != nil {
			t.Fatal(err)
		}
		wk.ReloadSettings()
		if wk.Settings().Users != nil || !strings.Contains(wk.SettingsError(), says) {
			t.Errorf("format %q: users in effect %v, %q, want %q", format, wk.Settings().Users != nil, wk.SettingsError(), says)
		}
		if got := spacesFileText(t, wk, wk.FormatPath()); got != format {
			t.Errorf(".zone/format: %q, want %q", got, format)
		}
		if there, err := wk.SpaceFileThere(place.MainSpaceFile); there || err != nil {
			t.Errorf("format %q: the main space's file is written: %v, %v", format, there, err)
		}
	}
}

// A naming at /setup that fails at its last step (.zone/format can't be
// written) leaves the settings file exactly as it was before the form,
// a noshare naming private/ too: the first user's section is taken back,
// and no one comes in at the next start by a change the form said wasn't
// made.
func TestNamingAtReloadRefusedAfterItsNoshareTakesItAllBack(t *testing.T) {
	t.Parallel()
	wk := namingReloadWiki(t)
	before := "noshare = #noshare, private/\n"
	if err := os.WriteFile(wk.ConfigPath(), []byte(before), 0o600); err != nil {
		t.Fatal(err)
	}
	wk.ReloadSettings()
	if got := wk.Settings().NoshareFolder; len(got) != 1 {
		t.Fatalf("noshare in effect: %v %q", got, wk.SettingsError())
	}
	if err := os.Remove(wk.FormatPath()); err != nil || os.Mkdir(wk.FormatPath(), 0o700) != nil {
		t.Fatal("a folder where .zone/format goes")
	}
	var refused *SettingsRefused
	if err := namingReloadSetup(wk); !errors.As(err, &refused) {
		t.Fatalf("not refused: %v", err)
	}
	if b, _ := spacesReadFile(t, wk, wk.ConfigPath()); string(b) != before {
		t.Errorf("the settings file isn't as it was: %q", b)
	}
	if wk.Settings().Users != nil {
		t.Error("the users are in effect")
	}
}

// The reload's naming ends, before the users are in effect, every
// connection and admin link from a time the wiki had users, against the
// settings without users (old): alice's own, as alice comes again now.
func TestNamingAtReloadEndsTheConnectionsAndLinksFromBefore(t *testing.T) {
	t.Parallel()
	wk := spacesNamingWiki(t, store.ReposFormat, false)
	f := spacesMustParse(t, "[user alice]\npassword = "+people.HashPassword("alice-pw")+"\nrole = admin\n")
	s, err := people.LoadSettings(f)
	if err != nil {
		t.Fatal(err)
	}
	wk.StartSettings(s) // no home of hers made: one there refuses the naming
	if _, _, err := wk.NewGrant("alice", "C", people.HashToken("c"), "client.example", access.Less{}, func(string) bool { return true }); err != nil {
		t.Fatal(err)
	}
	if _, err := wk.MakeLink(wk.Settings(), "invite", "carol", people.RoleEditor, "alice"); err != nil {
		t.Fatal(err)
	}
	none, err := people.LoadSettings(nil)
	if err != nil {
		t.Fatal(err)
	}
	wk.StartSettings(none) // the users lost since, alice named again now
	wk.ReloadMu.Lock()
	err = wk.nameAtReload(wk.Settings(), s)
	wk.ReloadMu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	if grants, _ := wk.ReadGrants(); len(grants) != 0 {
		t.Errorf("connections left: %+v", grants)
	}
	if links, _ := wk.ReadLinks(); len(links) != 0 {
		t.Errorf("links left: %+v", links)
	}
}

// A hand-written first user whose naming fails at its last step
// (.zone/format a folder): the file is left as the host wrote it, by the
// first look and by a later one: nothing is written into it and taken
// back at every look.
func TestNamingAtReloadHandEditTakenBackOnce(t *testing.T) {
	t.Parallel()
	wk := namingReloadWiki(t)
	if err := os.WriteFile(wk.ConfigPath(), []byte("noshare = #noshare, private/\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	wk.ReloadSettings()
	if err := os.Remove(wk.FormatPath()); err != nil || os.Mkdir(wk.FormatPath(), 0o700) != nil {
		t.Fatal("a folder where .zone/format goes")
	}
	text := "noshare = #noshare, private/\n[user alice]\npassword = " + people.HashPassword("alice-pw") + "\nrole = admin\n"
	if err := os.WriteFile(wk.ConfigPath(), []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	var looks []os.FileInfo
	for range 2 {
		wk.ReloadMu.Lock()
		wk.LastLook = time.Time{}
		wk.ReloadMu.Unlock()
		wk.ReloadSettings()
		st, err := os.Stat(wk.ConfigPath())
		if err != nil {
			t.Fatal(err)
		}
		looks = append(looks, st)
	}
	if b, _ := spacesReadFile(t, wk, wk.ConfigPath()); string(b) != text {
		t.Errorf("the file isn't as the host wrote it: %q", b)
	}
	if wk.Settings().Users != nil || wk.SettingsError() == "" {
		t.Errorf("taken: users %v, %q", wk.Settings().Users != nil, wk.SettingsError())
	}
	if !os.SameFile(looks[0], looks[1]) {
		t.Error("the second look wrote the file again")
	}
}

// changeSettings' take-back of a refused change: the file as before it,
// and nil; where the file isn't its change (as a host wrote it since), an error, as the
// change may be in the file: never "not changed" (SettingsRefused).
func TestNamingAtReloadSetupSaysWhenNotTakenBack(t *testing.T) {
	t.Parallel()
	before := "noshare = #noshare, private/\n"
	for name, c := range map[string]struct {
		left  func(f *settingsfile.File) string
		fails bool
	}{
		"its own change": {func(f *settingsfile.File) string { return f.Text() }, false},
		"changed since by a host": {func(f *settingsfile.File) string {
			return strings.Replace(f.Text(), "private/", "private/, spaces/~/", 1)
		}, true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			wk := namingReloadWiki(t)
			f := spacesMustParse(t, before)
			f.Read = before
			f.Set("alice", "role", "admin")
			left := c.left(f)
			if err := os.WriteFile(wk.ConfigPath(), []byte(left), 0o600); err != nil {
				t.Fatal(err)
			}
			err := wk.settingsChangeTakenBack(f, true)
			b, _ := spacesReadFile(t, wk, wk.ConfigPath())
			switch {
			case c.fails && (err == nil || string(b) != left):
				t.Errorf("said %v, the file %q", err, b)
			case !c.fails && (err != nil || string(b) != before):
				t.Errorf("not taken back: %v, the file %q", err, b)
			}
		})
	}
}

// A naming the look after it couldn't read, taken up by another request's
// look before it is taken back, stays: the file goes on naming its user,
// and it isn't said "not changed".
func TestNamingAtReloadTakenMeanwhileStays(t *testing.T) {
	t.Parallel()
	wk := namingReloadWiki(t)
	f := settingsfile.Empty()
	f.Set("alice", "password", people.HashPassword("alice-pw"))
	f.Set("alice", "role", "admin")
	if err := settingsfile.Write(wk.ConfigPath(), f.Text()); err != nil {
		t.Fatal(err)
	}
	followLook(wk)
	err := wk.namingRefused(f, false, errors.New("permission denied"))
	if !errors.As(err, new(takeBackFailed)) || strings.Contains(err.Error(), "not changed") {
		t.Errorf("said %v", err)
	}
	if b, _ := spacesReadFile(t, wk, wk.ConfigPath()); string(b) != f.Text() || wk.Settings().Users["alice"] == nil {
		t.Errorf("alice in effect %v, the file %q", wk.Settings().Users["alice"] != nil, b)
	}
}

// NamingRefused, asked by zonewiki user add: a format that can't be read
// refuses; a named wiki (its users' file lost) is let add a user whatever
// its history; one not named yet with a user's commit is refused.
func TestNamingAtReloadRefusedAsUserAddAsks(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		named bool
		set   func(t *testing.T, wk *spacesTestWiki)
		says  string
	}{
		"format can't be read": {false, func(t *testing.T, wk *spacesTestWiki) {
			if err := os.Remove(wk.FormatPath()); err != nil || os.Mkdir(wk.FormatPath(), 0o700) != nil {
				t.Fatal("a folder where .zone/format goes")
			}
		}, "can't be read"},
		"named, a user's commit":     {true, namingReloadUsersCommit, ""},
		"not named, a user's commit": {false, namingReloadUsersCommit, "maria made changes"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			wk := namingReloadWiki(t)
			if c.named {
				if err := store.WriteFormatIn(wk.Cfg.Data); err != nil {
					t.Fatal(err)
				}
			}
			c.set(t, wk)
			err := wk.NamingRefused()
			if c.says == "" && err != nil || c.says != "" && (err == nil || !strings.Contains(err.Error(), c.says)) {
				t.Errorf("NamingRefused: %v, want %q", err, c.says)
			}
		})
	}
}

// namingReloadUsersCommit: a commit by maria in wk's history (the page
// written on disk first: on the SQLite store a page landed by hand before
// would leave maria's landing of the same text no version).
func namingReloadUsersCommit(t *testing.T, wk *spacesTestWiki) {
	t.Helper()
	p := filepath.Join(wk.Cfg.Data, "main", "notes", "q.md")
	if err := os.MkdirAll(filepath.Dir(p), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte("# P\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	if err := spacesCommitAs(t, wk, "maria", "By maria", p); err != nil {
		t.Fatal(err)
	}
}

// A naming at a reload whose sweep of the connections from before fails
// leaves the format file saying the wiki is not named yet, so the next
// try, or the next start, sweeps again; one that goes through takes the
// word away as its last step.
func TestNamingAtReloadKeepsTheWordUntilItsEnd(t *testing.T) {
	t.Parallel()
	wk := namingReloadWiki(t)
	if err := os.Mkdir(wk.GrantsPath(), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := namingReloadSetup(wk); err == nil {
		t.Error("a naming whose sweep fails goes through")
	}
	if unnamed, err := store.UnnamedIn(wk.Cfg.Data); !unnamed || err != nil {
		t.Errorf("after the failed sweep: not named %v, %v", unnamed, err)
	}
	if err := os.Remove(wk.GrantsPath()); err != nil {
		t.Fatal(err)
	}
	if err := namingReloadSetup(wk); err != nil {
		t.Fatal(err)
	}
	spacesNamingNamed(t, wk)
}
