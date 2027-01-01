package main

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/settingsfile"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/wiki"
)

// userAddLostStarted: the wiki in dir opened with the settings text and
// started, as a process does.
func userAddLostStarted(t *testing.T, dir, text string) *wiki.Wiki {
	t.Helper()
	wk, err := wiki.NewWikiIn(dir, nil, text)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(wk.Settle)
	wk.Store.Cfg.Caps.History = true
	wk.MakeReady(wk.StartFromSettings(wk.Store.Settings()))
	return wk
}

// userAddLostWiki: the folder of a wiki named by its start with the admin
// alice, her connection, an invite and a share link she made in it, which
// then lost its settings file.
func userAddLostWiki(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	wk := userAddLostStarted(t, dir, "[user alice]\npassword = "+people.HashPassword("alice-pw")+"\nrole = admin\n")
	if _, _, err := wk.Access.NewGrant("alice", "C", people.HashToken("c"), "client.example", access.Less{}, func(string) bool { return true }); err != nil {
		t.Fatal(err)
	}
	if _, err := wk.Spaces.MakeLink(wk.Store.Settings(), "invite", "carol", people.RoleEditor, "alice"); err != nil {
		t.Fatal(err)
	}
	link := `[{"id": "S", "hash": "` + people.HashToken("s") + `", "target": "main/p", "folder": false, "by": "alice", "made": "2026-05-04T12:00:00Z", "until": "2026-08-02T12:00:00Z", "moving": false}]`
	if err := os.WriteFile(filepath.Join(dir, ".zone", "share-links"), []byte(link), 0o600); err != nil {
		t.Fatal(err)
	}
	wk.Settle()
	if err := os.Remove(filepath.Join(dir, people.ConfigName())); err != nil {
		t.Fatal(err)
	}
	return dir
}

// userAddLostAdd: zonewiki user add of name on the wiki in dir; its exit
// code, stdout and stderr.
func userAddLostAdd(t *testing.T, dir, name string) (int, string, string) {
	t.Helper()
	getenv := func(k string) string { return map[string]string{"ZONE_DATA": dir}[k] }
	var out, errs bytes.Buffer
	code := userMain(wiki.NewWiki(), []string{"add", name}, getenv, strings.NewReader("password\npassword\n"), &out, &errs)
	return code, out.String(), errs.String()
}

// userAddLostText: what the file rel of dir holds, "(none)" where it isn't there.
func userAddLostText(t *testing.T, dir, rel string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(rel)))
	if errors.Is(err, fs.ErrNotExist) {
		return "(none)"
	} else if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// userAddLostEnds: zonewiki user add on the named wiki in dir, which lost
// its settings, ends the connection, the admin link and the share link
// from before: the next start, which takes alice for the user she always
// was, finds none (the share link looked for before it, as it ends them
// all where they are off).
func userAddLostEnds(t *testing.T, dir string) {
	t.Helper()
	if code, _, errs := userAddLostAdd(t, dir, "alice"); code != 0 {
		t.Fatalf("user add: %d %s", code, errs)
	}
	if got := userAddLostText(t, dir, ".zone/share-links"); got != "(none)" {
		t.Errorf("share links left: %s", got)
	}
	wk := userAddLostStarted(t, dir, userAddLostText(t, dir, people.ConfigName()))
	if wk.Store.Settings().Users["alice"] == nil {
		t.Fatal("alice is no user")
	}
	if grants, err := wk.Access.ReadGrants(); len(grants) != 0 || err != nil {
		t.Errorf("connections left: %+v, %v", grants, err)
	}
	if links, err := wk.Spaces.ReadLinks(); len(links) != 0 || err != nil {
		t.Errorf("links left: %+v, %v", links, err)
	}
}

// userAddLostSkip: skipped without git, or on another store (whose test
// is the SQLite build's own).
func userAddLostSkip(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil || storetest.KeptWhole() {
		t.Skip("no git store")
	}
}

// A new alice, added where the users' file was lost, never gets the old
// one's connection, nor stays an invite the old one made open: with the
// users' folder (~/) there and with main/ alone.
func TestUserAddAfterLostSettingsEndsAccessFromBefore(t *testing.T) {
	userAddLostSkip(t)
	for _, home := range []bool{true, false} {
		dir := userAddLostWiki(t)
		if home {
			if err := os.MkdirAll(filepath.Join(dir, "~", "alice", "home"), 0o777); err != nil {
				t.Fatal(err)
			}
		}
		userAddLostEnds(t, dir)
	}
}

// Where the connections or the links from before can't be ended (a file
// that can't be read), no user is added and nothing is written.
func TestUserAddAfterLostSettingsRefusesWhereItsSweepFails(t *testing.T) {
	userAddLostSkip(t)
	for _, file := range []string{"connections", "links"} {
		dir := userAddLostWiki(t)
		wk, err := wiki.NewWikiIn(dir, nil, "")
		if err != nil {
			t.Fatal(err)
		}
		path := map[string]string{"connections": wk.Store.StatePath("grants"), "links": wk.Store.StatePath("links")}[file]
		wk.Settle()
		if err := os.Remove(filepath.Join(dir, people.ConfigName())); err != nil && !errors.Is(err, fs.ErrNotExist) {
			t.Fatal(err)
		}
		if err := os.Remove(path); err != nil || os.Mkdir(path, 0o700) != nil {
			t.Fatal("no folder in the file's place")
		}
		main := people.SpaceFileName(place.MainSpaceFile)
		if err := os.Remove(filepath.Join(dir, filepath.FromSlash(main))); err != nil {
			t.Fatal(err)
		}
		code, out, errs := userAddLostAdd(t, dir, "alice")
		if code == 0 || out != "" || !strings.Contains(errs, "No user was added") {
			t.Errorf("%s: %d %q %q, want refused", file, code, out, errs)
		}
		for _, rel := range []string{people.ConfigName(), main} {
			if got := userAddLostText(t, dir, rel); got != "(none)" {
				t.Errorf("%s: %s written: %q", file, rel, got)
			}
		}
	}
}

// userAddLostMainList: the main space's first list is written for a
// wiki's first user only where the wiki isn't named yet. A named one
// that lost the list too stays closed, and the host is told the line.
func userAddLostMainList(t *testing.T, database bool) {
	t.Helper()
	const list = "members = everyone:writes, admins:owns"
	main := people.SpaceFileName(place.MainSpaceFile)
	for format, written := range map[string]bool{"": true, "4 unnamed\n": true, "4\n": false} {
		if database && format == "" {
			continue // a database without its format file is no new wiki
		}
		dir := t.TempDir()
		if format != "" {
			userAddLostStarted(t, dir, "").Settle()
			if err := os.WriteFile(filepath.Join(dir, filepath.FromSlash(store.FormatFileName)), []byte(format), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		code, out, errs := userAddLostAdd(t, dir, "alice")
		if code != 0 {
			t.Fatalf("%q: %d %s", format, code, errs)
		}
		want := "(none)"
		if written {
			want = list + "\n"
		}
		if got := userAddLostText(t, dir, main); got != want {
			t.Errorf("%q: the main space's file %q, want %q", format, got, want)
		}
		if said := strings.Contains(out, main+" isn't there") && strings.Contains(out, list); said == written {
			t.Errorf("%q: the line to write said: %v: %q", format, said, out)
		}
	}
	dir := t.TempDir()
	userAddLostStarted(t, dir, "").Settle()
	if err := os.WriteFile(filepath.Join(dir, filepath.FromSlash(store.FormatFileName)), []byte("4 un\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if code, out, _ := userAddLostAdd(t, dir, "alice"); code == 0 || out != "" || userAddLostText(t, dir, main) != "(none)" {
		t.Errorf("a format file cut off: %d %q, the main space's file %q", code, out, userAddLostText(t, dir, main))
	}
}

func TestUserAddWritesMainsListOnlyBeforeTheNaming(t *testing.T) {
	userAddLostSkip(t)
	userAddLostMainList(t, false)
}

// userAddLostLinks: the first user added to a lost wiki ends every link
// from before, the host's own too, and says how many there were; one that
// names the new user doesn't refuse them. Where there was none, or on a
// wiki not named yet, nothing is said of links.
func userAddLostLinks(t *testing.T) {
	t.Helper()
	const said = "ended every invite and reset link from before"
	dir := userAddLostWiki(t) // an invite for carol, by alice
	wk, err := wiki.NewWikiIn(dir, nil, "[user alice]\npassword = "+people.HashPassword("alice-pw")+"\nrole = admin\n")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := wk.Spaces.MakeLink(wk.Store.Settings(), "invite", "dave", people.RoleAdmin, ""); err != nil {
		t.Fatal(err)
	}
	wk.Settle()
	if err := os.Remove(filepath.Join(dir, people.ConfigName())); err != nil {
		t.Fatal(err)
	}
	code, out, errs := userAddLostAdd(t, dir, "carol")
	if code != 0 || !strings.Contains(out, said+" (2)") {
		t.Fatalf("user add carol: %d %q %q", code, out, errs)
	}
	if got := strings.TrimSpace(userAddLostText(t, dir, ".zone/links")); got != "[]" {
		t.Errorf("links left: %s", got)
	}
	if err := os.Remove(filepath.Join(dir, people.ConfigName())); err != nil {
		t.Fatal(err)
	}
	if code, out, errs := userAddLostAdd(t, dir, "alice"); code != 0 || strings.Contains(out, said) {
		t.Errorf("without links: %d %q %q", code, out, errs)
	}
	dir = t.TempDir()
	userAddLostStarted(t, dir, "").Settle()
	if code, out, errs := userAddLostAdd(t, dir, "alice"); code != 0 || strings.Contains(out, said) {
		t.Errorf("a wiki not named yet: %d %q %q", code, out, errs)
	}
}

func TestUserAddAfterLostSettingsSaysTheLinksEnded(t *testing.T) {
	userAddLostSkip(t)
	userAddLostLinks(t)
}

// userAddLostNoOnes: user add says that the main space is no one's by its
// list as the save leaves it, where that names only who is gone; that
// nobody is in it, and how an admin adds it, where the list says so: one that
// named the lost user alone loses the entry to the new one's name. One that
// takes the new user in is fine.
func userAddLostNoOnes(t *testing.T) {
	t.Helper()
	main := people.SpaceFileName(place.MainSpaceFile)
	for list, want := range map[string]string{"alice:owns": "nobody", "": "nobody", "bob:owns": "no one's", "admins:owns": "", "everyone:reads": ""} {
		dir := userAddLostWiki(t)
		if err := os.WriteFile(filepath.Join(dir, filepath.FromSlash(main)), []byte("members = "+list+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		code, out, errs := userAddLostAdd(t, dir, "alice")
		if code != 0 {
			t.Fatalf("%q: %d %s", list, code, errs)
		}
		noOnes, nobody := strings.Contains(out, main+" lets no user in: the main space is no one's"), strings.Contains(out, justMeSays)
		if noOnes != (want == "no one's") || nobody != (want == "nobody") {
			t.Errorf("%q: said no one's: %v, nobody: %v, want %q: %q", list, noOnes, nobody, want, out)
		}
	}
}

func TestUserAddAfterLostSettingsSaysTheMainSpaceIsNoOnes(t *testing.T) {
	userAddLostSkip(t)
	userAddLostNoOnes(t)
	dir := t.TempDir() // the look at the file fails: said so, not that it is there or isn't
	wk := userAddLostStarted(t, dir, "")
	spaces := filepath.Join(dir, people.StateDirName, people.SpaceFilesDir)
	if err := errors.Join(os.RemoveAll(spaces), os.WriteFile(spaces, nil, 0o600)); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	(&userCommand{f: settingsfile.Empty(), stdout: &out}).sayMainNoOnes(wk, false)
	if said := out.String(); !strings.Contains(said, people.SpaceFileName(place.MainSpaceFile)+" can't be read (") || strings.Contains(said, " lets no user in: ") {
		t.Errorf("a file that can't be read: %q", said)
	}
}

// A folder that holds a git repository at its root and nothing else,
// which no start takes, isn't taken by a command either: refused in the start's words, nothing written. (The SQLite
// store refuses any .git before: OtherStoreError.)
func TestUserAddRefusesARootRepository(t *testing.T) {
	userAddLostSkip(t)
	dir := t.TempDir()
	if out, err := exec.Command("git", "init", "-q", dir).CombinedOutput(); err != nil {
		t.Fatalf("git init: %v %s", err, out)
	}
	code, out, errs := userAddLostAdd(t, dir, "alice")
	if code == 0 || out != "" || !strings.Contains(errs, "has a git repository at its root and isn't a wiki yet") {
		t.Errorf("%d %q %q, want refused", code, out, errs)
	}
	if got := userAddLostText(t, dir, people.ConfigName()); got != "(none)" {
		t.Errorf("the settings file written: %q", got)
	}
}

// userAddLostState: on the SQLite store a wiki.db whose .zone was lost,
// and then its guard at the root too, is
// no new wiki: zonewiki user add refuses in the start's words and writes
// neither a user nor the main space's first list, which may be wider than
// the one lost.
func userAddLostState(t *testing.T) {
	t.Helper()
	dir := userAddLostWiki(t)
	for _, c := range []struct{ lost, says string }{
		{".zone", "Restore .zone from a backup, or write 4 into .zone/format"},
		{store.OldFormatFileName, "has no .zone/format, so it isn't a new wiki: put the format file back"},
	} {
		if err := os.RemoveAll(filepath.Join(dir, c.lost)); err != nil {
			t.Fatal(err)
		}
		code, out, errs := userAddLostAdd(t, dir, "mallory")
		if code == 0 || out != "" || !strings.Contains(errs, c.says) {
			t.Errorf("%s lost: %d %q %q, want refused", c.lost, code, out, errs)
		}
	}
	for _, rel := range []string{people.ConfigName(), people.SpaceFileName(place.MainSpaceFile), people.StateDirName + "/" + people.SpacesLogName} {
		if got := userAddLostText(t, dir, rel); got != "(none)" {
			t.Errorf("%s written: %q", rel, got)
		}
	}
	dir = t.TempDir() // a new wiki, before its first start
	if code, _, errs := userAddLostAdd(t, dir, "alice"); code != 0 || !strings.Contains(userAddLostText(t, dir, people.ConfigName()), "[user alice]") {
		t.Errorf("a new wiki: %d %q", code, errs)
	}
}

// userAddLostPrompt: stdin of zonewiki user add, whose first read, the
// password's, comes after what then did.
type userAddLostPrompt struct {
	then func()
	text *strings.Reader
}

func (p *userAddLostPrompt) Read(b []byte) (int, error) {
	if p.then != nil {
		p.then()
		p.then = nil
	}
	return p.text.Read(b)
}

// userAddLostRestored: the settings file put back while zonewiki user add
// waits for the password: the wiki has its users again, so nothing of
// theirs ends, and no user is added.
func userAddLostRestored(t *testing.T) {
	t.Helper()
	dir := userAddLostWiki(t)
	back := "[user alice]\npassword = " + people.HashPassword("alice-pw") + "\nrole = admin\n"
	grants, links := userAddLostText(t, dir, ".zone/grants"), userAddLostText(t, dir, ".zone/links")
	in := &userAddLostPrompt{text: strings.NewReader("password\npassword\n"), then: func() {
		if err := os.WriteFile(filepath.Join(dir, people.ConfigName()), []byte(back), 0o600); err != nil {
			t.Error(err)
		}
	}}
	getenv := func(k string) string { return map[string]string{"ZONE_DATA": dir}[k] }
	var out, errs bytes.Buffer
	if code := userMain(wiki.NewWiki(), []string{"add", "bob"}, getenv, in, &out, &errs); code == 0 || !strings.Contains(errs.String(), "changed while this command ran") {
		t.Errorf("%d %q %q, want refused", code, out.String(), errs.String())
	}
	for rel, want := range map[string]string{people.ConfigName(): back, ".zone/grants": grants, ".zone/links": links} {
		if got := userAddLostText(t, dir, rel); got != want {
			t.Errorf("%s: %q, want it as it was: %q", rel, got, want)
		}
	}
}

func TestUserAddEndsNothingWhereTheSettingsCameBack(t *testing.T) {
	userAddLostSkip(t)
	userAddLostRestored(t)
}

// A later user isn't added where the links can't be read, as one may be
// an open invite for them: refused, the file named, nothing written.
func TestUserAddRefusesWhereTheLinksCantBeRead(t *testing.T) {
	userAddLostSkip(t)
	dir := userAddLostWiki(t)
	if code, _, errs := userAddLostAdd(t, dir, "alice"); code != 0 {
		t.Fatalf("the first user: %d %s", code, errs)
	}
	was := userAddLostText(t, dir, people.ConfigName())
	for name, set := range map[string]func(path string) error{
		"cut off":  func(path string) error { return os.WriteFile(path, []byte("[{"), 0o600) },
		"a folder": func(path string) error { return errors.Join(os.Remove(path), os.Mkdir(path, 0o700)) },
	} {
		if err := set(filepath.Join(dir, ".zone", "links")); err != nil {
			t.Fatal(err)
		}
		code, out, errs := userAddLostAdd(t, dir, "carol")
		if code == 0 || out != "" || !strings.Contains(errs, ".zone/links") {
			t.Errorf("%s: %d %q %q, want refused", name, code, out, errs)
		}
		if got := userAddLostText(t, dir, people.ConfigName()); got != was {
			t.Errorf("%s: the settings file written: %q", name, got)
		}
		if err := os.RemoveAll(filepath.Join(dir, ".zone", "links")); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, ".zone", "links"), []byte("[]\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

// A git repository put at the root of a wiki stops the commands that
// change it, as the start, but not an export: it only reads, and is the
// backup taken before the repository is moved away.
func TestExportBesideARootRepository(t *testing.T) {
	userAddLostSkip(t)
	dir := t.TempDir()
	userAddLostStarted(t, dir, "[user alice]\npassword = "+people.HashPassword("alice-pw")+"\nrole = admin\n").Settle()
	if out, err := exec.Command("git", "init", "-q", dir).CombinedOutput(); err != nil {
		t.Fatalf("git init: %v %s", err, out)
	}
	if code, _, errs := userAddLostAdd(t, dir, "bob"); code == 0 || !strings.Contains(errs, "has a git repository at its root") {
		t.Errorf("user add: %d %q, want refused", code, errs)
	}
	getenv := func(k string) string { return map[string]string{"ZONE_DATA": dir}[k] }
	var out, errs bytes.Buffer
	if code := spaceMain(wiki.NewWiki(), []string{"list"}, getenv, &out, &errs); code == 0 || !strings.Contains(errs.String(), "has a git repository at its root") {
		t.Errorf("space list: %d %q, want refused", code, errs.String())
	}
	errs.Reset()
	if code := exportMain(wiki.NewWiki(), []string{"--output", filepath.Join(t.TempDir(), "w.tar.gz")}, getenv, &out, &errs); code != 0 {
		t.Errorf("export: %d %s", code, errs.String())
	}
}
