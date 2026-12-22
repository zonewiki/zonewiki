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
	"zonewiki/internal/taskmodel"
)

// spacesNamingWiki: a wiki with git and its first commit, at format (0: none
// noted), with the user alice where users, without the main
// space's file, and a shared task in no list (as a wiki without users
// keeps its Inbox's).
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
		if _, err := wk.WriteWikiFormat(format); err != nil {
			t.Fatal(err)
		}
	}
	spacesWriteTasks(t, wk, taskmodel.SharedOwner(), &access.Task{ID: "x1", Title: "Stray", Owner: taskmodel.SharedOwner()})
	return wk
}

// spacesNamingNamed: wk is named as a naming at a reload leaves it:
// WikiFormat noted (in no commit: TestNameWikiFormat4CommitsNothingAtRoot), the main space's first list in effect, the Inbox's task in
// general.
func spacesNamingNamed(t *testing.T, wk *spacesTestWiki) {
	t.Helper()
	if got := spacesFileText(t, wk, wk.FormatPath()); got != strconv.Itoa(store.WikiFormat)+"\n" {
		t.Errorf(".zone-format: %q", got)
	}
	if text := spacesFileText(t, wk, wk.StatePath(people.SpaceFilesDir, place.MainSpaceFile)); !strings.Contains(text, "members") {
		t.Errorf("the main space's file: %q", text)
	}
	if !wk.ManagesSpace(access.AsUser("alice"), place.MainSpaceFile) {
		t.Error("the main space's file isn't in effect: alice, an admin, doesn't manage it")
	}
	for _, f := range spacesTaskFilesOf(t, wk, []access.Owner{taskmodel.SharedOwner()}) {
		tasks, err := wk.TaskFiles.ReadStrict(f.Path)
		if err != nil {
			t.Fatal(err)
		}
		for _, task := range tasks {
			if task.List == "" {
				t.Errorf("task %s in no list", task.ID)
			}
		}
	}
}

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
// from before in effect, the file taken back, the format as it was.
func namingReloadUnnamed(t *testing.T, wk *spacesTestWiki, what string) {
	t.Helper()
	if wk.Settings().Users != nil {
		t.Errorf("%s: the users are in effect", what)
	}
	if b, _ := spacesReadFile(t, wk, wk.ConfigPath()); strings.Contains(string(b), "[user alice]") {
		t.Errorf("%s: the settings file isn't taken back: %q", what, b)
	}
	if got := spacesFileText(t, wk, wk.FormatPath()); got != strconv.Itoa(store.ReposFormat)+"\n" {
		t.Errorf("%s: .zone-format: %q", what, got)
	}
}

// The first user set at /setup while Zonewiki runs names the wiki as a
// start does: its format noted, the main space's first list
// in effect, the Inbox's shared task in general; and no commit is made in
// the user's name on the way.
func TestNamingAtReload(t *testing.T) {
	t.Parallel()
	spacesOnDiskOnly(t, "git's authors")
	wk := spacesNamingWiki(t, store.ReposFormat, false)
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
// put in effect: when it returns, format 3 (WikiFormat) is written and the settings in
// effect are still those without users.
func TestNamingAtReloadPutsNoUserInEffect(t *testing.T) {
	t.Parallel()
	wk := spacesNamingWiki(t, store.ReposFormat, false)
	f := spacesMustParse(t, "[user alice]\npassword = "+people.HashPassword("alice-pw")+"\nrole = admin\n")
	s, err := people.LoadSettings(f)
	if err != nil {
		t.Fatal(err)
	}
	wk.ReloadMu.Lock()
	got, err := wk.nameAtReload(wk.LatestSettings(), s, f)
	wk.ReloadMu.Unlock()
	if err != nil || got == nil || got.Users["alice"] == nil {
		t.Fatalf("the naming: %v %v", got, err)
	}
	if wk.Settings().Users != nil {
		t.Error("the users are in effect before the reload puts them there")
	}
	if text := spacesFileText(t, wk, wk.FormatPath()); text != strconv.Itoa(store.WikiFormat)+"\n" {
		t.Errorf(".zone-format: %q", text)
	}
}

// A naming at /setup is refused where a start would refuse it: a folder
// in private/ or groups/ holding a page, a user's commit in the history
// (in format 4 only a backup is the way out); and where ending the connections and
// admin links from a time the wiki had users fails, before format 2. The
// form says why and how out of it, the change is taken back, the settings
// from before stay in effect, the format stays 1.
func TestNamingAtReloadRefused(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		set  func(t *testing.T, wk *spacesTestWiki)
		says []string
	}{
		"an old folder": {func(t *testing.T, wk *spacesTestWiki) { spacesWriteTestPage(t, wk, "groups/dev/plan.md") },
			[]string{"groups/dev holds a folder", "from one backup", "rename"}},
		"a user's commit": {namingReloadUsersCommit, []string{"maria made changes", "from one backup"}},
		"the connections can't be read": {func(t *testing.T, wk *spacesTestWiki) { namingReloadFolderAt(t, wk.GrantsPath()) },
			[]string{"ends every connection and admin link"}},
		"the links can't be read": {func(t *testing.T, wk *spacesTestWiki) { namingReloadFolderAt(t, wk.linksPath()) },
			[]string{"ends every connection and admin link"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			wk := spacesNamingWiki(t, store.ReposFormat, false)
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
	wk := spacesNamingWiki(t, store.ReposFormat, false)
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
	if got := spacesFileText(t, wk, wk.FormatPath()); got != strconv.Itoa(store.ReposFormat)+"\n" {
		t.Errorf(".zone-format: %q", got)
	}
}

// A naming at /setup that fails after its noshare was written into the
// settings file (noshare names private/, and .zone-format can't be
// written) leaves the file exactly as it was before the form: the first
// user's section and noshare's addition are taken back together, and no
// one comes in at the next start by a change the form said wasn't made.
func TestNamingAtReloadRefusedAfterItsNoshareTakesItAllBack(t *testing.T) {
	t.Parallel()
	wk := spacesNamingWiki(t, store.ReposFormat, false)
	before := "noshare = #noshare, private/\n"
	if err := os.WriteFile(wk.ConfigPath(), []byte(before), 0o600); err != nil {
		t.Fatal(err)
	}
	wk.ReloadSettings()
	if got := wk.Settings().NoshareFolder; len(got) != 1 {
		t.Fatalf("noshare in effect: %v %q", got, wk.SettingsError())
	}
	if err := os.Remove(wk.FormatPath()); err != nil || os.Mkdir(wk.FormatPath(), 0o700) != nil {
		t.Fatal("a folder where .zone-format goes")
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
	wk := spacesNamingWiki(t, store.ReposFormat, true)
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
	f := spacesMustParse(t, "[user alice]\npassword = "+people.HashPassword("alice-pw")+"\nrole = admin\n")
	s, err := people.LoadSettings(f)
	if err != nil {
		t.Fatal(err)
	}
	wk.ReloadMu.Lock()
	_, err = wk.nameAtReload(wk.LatestSettings(), s, f)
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

// A hand-written first user whose naming fails after its noshare was
// written (.zone-format a folder): the file is left as the host wrote it,
// and a later look doesn't take it again (LastStat): no noshare written
// and taken back at every look.
func TestNamingAtReloadHandEditTakenBackOnce(t *testing.T) {
	t.Parallel()
	wk := spacesNamingWiki(t, store.ReposFormat, false)
	if err := os.WriteFile(wk.ConfigPath(), []byte("noshare = #noshare, private/\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	wk.ReloadSettings()
	if err := os.Remove(wk.FormatPath()); err != nil || os.Mkdir(wk.FormatPath(), 0o700) != nil {
		t.Fatal("a folder where .zone-format goes")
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

// noshareTakenBack takes back only what the naming wrote: a file changed
// since by someone else stays as they wrote it; the file as the naming
// left it is the reload's read again.
func TestNamingAtReloadTakesBackOnlyItsOwn(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct{ others, want string }{
		"changed by someone else": {"# theirs\n", "# theirs\n"},
		"as the naming wrote it":  {"", "noshare = #noshare\n"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			wk := spacesNamingWiki(t, store.ReposFormat, false)
			read := "noshare = #noshare\n"
			f := spacesMustParse(t, read)
			f.Read = read
			f.Set("", "noshare", "#noshare, private/")
			now := c.others
			if now == "" {
				now = f.Text()
			}
			if err := os.WriteFile(wk.ConfigPath(), []byte(now), 0o600); err != nil {
				t.Fatal(err)
			}
			wk.noshareTakenBack(f)
			if b, _ := spacesReadFile(t, wk, wk.ConfigPath()); string(b) != c.want {
				t.Errorf("the file: %q, want %q", b, c.want)
			}
		})
	}
}

// changeSettings' take-back of a refused change: the file as before it,
// and nil; where the file isn't its change (as a naming whose own
// take-back failed leaves it, or a host wrote it since), an error, as the
// change may be in the file: never "not changed" (SettingsRefused).
func TestNamingAtReloadSetupSaysWhenNotTakenBack(t *testing.T) {
	t.Parallel()
	before := "noshare = #noshare, private/\n"
	for name, c := range map[string]struct {
		left  func(f *settingsfile.File) string
		fails bool
	}{
		"its own change": {func(f *settingsfile.File) string { return f.Text() }, false},
		"noshare left in by a naming": {func(f *settingsfile.File) string {
			return strings.Replace(f.Text(), "private/", "private/, spaces/~/", 1)
		}, true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			wk := spacesNamingWiki(t, store.ReposFormat, false)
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

// NamingRefused, asked by zonewiki user add: a format that can't be read
// refuses; a wiki in format 2 (its users' file lost) is let add a user
// whatever its history; one in format 1 with a user's commit is refused.
func TestNamingAtReloadRefusedAsUserAddAsks(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		format int
		set    func(t *testing.T, wk *spacesTestWiki)
		says   string
	}{
		"format can't be read": {1, func(t *testing.T, wk *spacesTestWiki) {
			if err := os.Remove(wk.FormatPath()); err != nil || os.Mkdir(wk.FormatPath(), 0o700) != nil {
				t.Fatal("a folder where .zone-format goes")
			}
		}, "can't be read"},
		"format 2, a user's commit": {2, namingReloadUsersCommit, ""},
		"format 1, a user's commit": {1, namingReloadUsersCommit, "maria made changes"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			wk := spacesNamingWiki(t, c.format, false)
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
	wk := spacesNamingWiki(t, store.ReposFormat, false)
	if err := store.WriteUnnamedIn(wk.Cfg.Data); err != nil {
		t.Fatal(err)
	}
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
