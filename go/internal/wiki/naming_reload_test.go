package wiki

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/people"
	"zonewiki/internal/settingsfile"
)

// namingReloadSetup: what /setup does with a name, the first user alice
// (an admin): the main space's file, then the settings changed and taken
// (ChangeSettings); its error.
func namingReloadSetup(wk *Wiki) error {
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
// from before in effect, the file taken back, format 1.
func namingReloadUnnamed(t *testing.T, wk *Wiki, what string) {
	t.Helper()
	if wk.Settings().Users != nil {
		t.Errorf("%s: the users are in effect", what)
	}
	if b, _ := os.ReadFile(wk.ConfigPath()); strings.Contains(string(b), "[user alice]") {
		t.Errorf("%s: the settings file isn't taken back: %q", what, b)
	}
	if got := fileText(t, wk.FormatPath()); got != "1\n" {
		t.Errorf("%s: .zone-format: %q", what, got)
	}
}

// The first user set at /setup while Zonewiki runs names the wiki as a
// start does: format 2 committed by Zonewiki, the main space's first list
// in effect, the Inbox's shared task in general; and no commit is made in
// the user's name on the way.
func TestNamingAtReload(t *testing.T) {
	t.Parallel()
	wk := namingWiki(t, 1, false)
	if err := namingReloadSetup(wk); err != nil {
		t.Fatal(err)
	}
	if wk.Settings().Users["alice"] == nil {
		t.Fatal("alice isn't in effect")
	}
	namingNamed(t, wk)
	if authors := gitIn(t, wk, "log", "--format=%an"); strings.Contains(authors, "alice") {
		t.Errorf("a commit in alice's name during the naming: %q", authors)
	}
}

// The reload's naming (nameAtReload) leaves the users to the reload to
// put in effect: when it returns, format 2 is written and the settings in
// effect are still those without users.
func TestNamingAtReloadPutsNoUserInEffect(t *testing.T) {
	t.Parallel()
	wk := namingWiki(t, 1, false)
	f := mustParse(t, "[user alice]\npassword = "+people.HashPassword("alice-pw")+"\nrole = admin\n")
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
	if text := fileText(t, wk.FormatPath()); text != "2\n" {
		t.Errorf(".zone-format: %q", text)
	}
}

// A naming at /setup is refused where a start would refuse it: a folder
// in private/ or groups/ holding a page, a user's commit in the history
// (only Zonewiki 0.8 takes those on); and where ending the connections and
// admin links from a time the wiki had users fails, before format 2. The
// form says why and how out of it, the change is taken back, the settings
// from before stay in effect, the format stays 1.
func TestNamingAtReloadRefused(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		set  func(t *testing.T, wk *Wiki)
		says []string
	}{
		"an old folder": {func(t *testing.T, wk *Wiki) { writeTestPage(t, wk, "groups/dev/plan.md") },
			[]string{"groups/dev holds a folder", "Zonewiki 0.8", "rename"}},
		"a user's commit": {func(t *testing.T, wk *Wiki) {
			writeTestPage(t, wk, "notes/q.md")
			wk.GitCommit("maria", "By maria", filepath.Join(wk.Cfg.Data, "notes", "q.md"))
		}, []string{"maria made changes", "Zonewiki 0.8"}},
		"the connections can't be read": {func(t *testing.T, wk *Wiki) { namingReloadFolderAt(t, wk.GrantsPath()) },
			[]string{"ends every connection and admin link"}},
		"the links can't be read": {func(t *testing.T, wk *Wiki) { namingReloadFolderAt(t, wk.linksPath()) },
			[]string{"ends every connection and admin link"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			wk := namingWiki(t, 1, false)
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
// to name (a folder in private/): the reload refuses it too, says why
// (SettingsError), and keeps the settings from before; the file stays, as
// the host wrote it.
func TestNamingAtReloadAfterUserAddRefused(t *testing.T) {
	t.Parallel()
	wk := namingWiki(t, 1, false)
	writeTestPage(t, wk, "private/bob/diary.md")
	text := "[user alice]\npassword = " + people.HashPassword("alice-pw") + "\nrole = admin\n"
	if err := os.WriteFile(wk.ConfigPath(), []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	wk.ReloadSettings()
	if wk.Settings().Users != nil || !strings.Contains(wk.SettingsError(), "Zonewiki 0.8") {
		t.Errorf("taken: users %v, %q", wk.Settings().Users != nil, wk.SettingsError())
	}
	if b, _ := os.ReadFile(wk.ConfigPath()); string(b) != text {
		t.Errorf("the file: %q", b)
	}
	if got := fileText(t, wk.FormatPath()); got != "1\n" {
		t.Errorf(".zone-format: %q", got)
	}
}
