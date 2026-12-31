package wiki_test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/people"
	"zonewiki/internal/spaces"
	"zonewiki/internal/testlogtrim"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// TestMain: the settings file is looked at again on every reload, in all
// the wiki's tests, as configWiki and wikitest.ConfigWiki would set it for
// each test that calls them; set once here, before the tests start, those
// that run at once (t.Parallel) don't each change it under the others.
// Only tests that reload the settings ask it, and each of them makes its
// wiki with one of the two.
func TestMain(m *testing.M) {
	people.ReloadEvery = 0
	os.Exit(testlogtrim.Run(m))
}

func TestReloadSettings(t *testing.T) {
	wk, path := wikitest.ConfigWiki(t, "locale = de\n")
	if wk.Store.Settings().Locale != "de" {
		t.Fatal("start")
	}
	hash := people.HashPassword("pw")
	wikitest.Rewrite(t, path, "locale = en-GB\n[user alice]\npassword = "+hash+"\n")
	wk.Spaces.ReloadSettings()
	if s := wk.Store.Settings(); s.Locale != "en-GB" || s.Users["alice"] == nil || wk.Store.SettingsError() != "" {
		t.Fatalf("reload: %+v %q", s, wk.Store.SettingsError())
	}
	// A broken file keeps the settings from before, and says why.
	before := wk.Store.Settings()
	wikitest.Rewrite(t, path, "locale = en-GB\n[user alice]\npasword = "+hash+"\n")
	wk.Spaces.ReloadSettings()
	if wk.Store.Settings() != before || !strings.Contains(wk.Store.SettingsError(), "line 3") ||
		!strings.Contains(wk.Store.SettingsError(), "keeps its settings") {
		t.Fatalf("broken: %q", wk.Store.SettingsError())
	}
	// Unchanged since: not read again, the error stays.
	wk.Spaces.ReloadSettings()
	if wk.Store.SettingsError() == "" {
		t.Fatal("error forgotten")
	}
	wikitest.Rewrite(t, path, "locale = fr\n[user alice]\npassword = "+hash+"\n")
	wk.Spaces.ReloadSettings()
	if s := wk.Store.Settings(); s.Locale != "fr" || s.Users["alice"] == nil || wk.Store.SettingsError() != "" {
		t.Fatalf("fixed: %+v %q", s, wk.Store.SettingsError())
	}
	// No users and no password: a named wiki keeps a user.
	before = wk.Store.Settings()
	wikitest.Rewrite(t, path, "locale = fr\n")
	wk.Spaces.ReloadSettings()
	if wk.Store.Settings() != before || !strings.Contains(wk.Store.SettingsError(), "names no user now") {
		t.Fatalf("login off: %q", wk.Store.SettingsError())
	}
	// A password outside a section, with an old no-login = yes or not, in the
	// users' place: refused as the line it is.
	for _, text := range []string{"password = " + hash + "\n", "password = " + hash + "\nno-login = yes\n"} {
		wikitest.Rewrite(t, path, text)
		wk.Spaces.ReloadSettings()
		if wk.Store.Settings() != before || !strings.Contains(wk.Store.SettingsError(), "line 1: password is no setting") {
			t.Fatalf("users to %q: %q", text, wk.Store.SettingsError())
		}
	}
	// Removed: kept (taking the users away could open the wiki), until it is back.
	before = wk.Store.Settings()
	_ = os.Remove(path)
	wk.Spaces.ReloadSettings()
	if wk.Store.Settings() != before || !strings.Contains(wk.Store.SettingsError(), "was removed") {
		t.Fatalf("removed: %q", wk.Store.SettingsError())
	}
	wikitest.Rewrite(t, path, "locale = it\n[user alice]\npassword = "+hash+"\n")
	wk.Spaces.ReloadSettings()
	if wk.Store.Settings().Locale != "it" || wk.Store.SettingsError() != "" {
		t.Fatal("back")
	}
	// At most once per ReloadEvery.
	wikitest.Set(t, &people.ReloadEvery, 1<<62)
	wikitest.Rewrite(t, path, "locale = es\n")
	wk.Spaces.ReloadSettings()
	if wk.Store.Settings().Locale != "it" {
		t.Error("looked again too soon")
	}
}

// The settings file emptied under a running wiki with users (a failed
// write, a truncation) keeps its login, and so does one with an old
// no-login = yes, which is ignored: the running wiki had a login a moment ago, so no git is
// asked, and the log says what the next start takes.
func TestAReloadThatDropsTheLoginKeepsIt(t *testing.T) {
	wk, path := wikitest.ConfigWiki(t, "[user maria]\npassword = "+people.HashPassword("pw")+"\n")
	before := wk.Store.Settings()
	for _, text := range []string{"", "# nothing\n", "no-login = yes\n"} {
		wikitest.Rewrite(t, path, text)
		if err := os.Chtimes(path, time.Now(), time.Now().Add(time.Duration(len(text))*time.Second)); err != nil {
			t.Fatal(err)
		}
		wk.Spaces.ReloadSettings()
		if wk.Store.Settings() != before || wk.Store.Settings().Users["maria"] == nil ||
			!strings.Contains(wk.Store.SettingsError(), "names no user now") || strings.Contains(wk.Store.SettingsError(), "no-login") {
			t.Errorf("%q: %q", text, wk.Store.SettingsError())
		}
	}
}

// A reload's commit waits for the other commits (CommitMu), and the other
// requests don't wait for it: ReloadMu is free while it runs.
func TestReloadDoesNotCommit(t *testing.T) {
	wk, path := wikitest.ConfigWiki(t, "locale = de\n")
	wk.Store.Cfg.Caps.History = true
	wk.Store.CommitMu.Lock() // a reload needs no git: the file isn't in it
	defer wk.Store.CommitMu.Unlock()
	wikitest.Rewrite(t, path, "locale = fr\n")
	done := make(chan bool)
	go func() { wk.Spaces.ReloadSettings(); close(done) }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the reload waited for git")
	}
	if wk.Store.Settings().Locale != "fr" {
		t.Error("not taken")
	}
}

func TestReloadClearsNoshare(t *testing.T) {
	t.Parallel()
	wk, path := wikitest.ConfigWiki(t, "noshare = #secret\n")
	p := filepath.Join(wk.Store.Cfg.Data, "main", "a.md")
	_ = os.WriteFile(p, []byte("---\ntags: [diary]\n---\n# A\n"), 0o666)
	if wk.Pages.IsNoshare("main/a") {
		t.Fatal("hidden before")
	}
	wikitest.Rewrite(t, path, "noshare = #diary\n")
	wk.Spaces.ReloadSettings()
	if !wk.Pages.IsNoshare("main/a") {
		t.Error("the noshare cache kept the old answer")
	}
}

// everyone is no group's name (docs/spec/users.md, A name that is taken): a
// task list for everyone is a shared list, and everyone on a member list every user,
// so a group of the name would be read as everyone. Refused as a name that
// can't be used, never as taken: by the field that names groups, a new
// group, a rename, and the settings file, which then keeps the settings
// from before, as for any word that is no group's name.
func TestEveryoneIsNoGroupsName(t *testing.T) {
	t.Parallel()
	for _, value := range []string{"everyone", "dev, @Everyone", "EVERYONE"} {
		if _, bad := people.ParseGroups(value); !people.NoGroupsName(bad) {
			t.Errorf("ParseGroups(%q): bad %q", value, bad)
		}
	}
	if got, bad := people.ParseGroups("everyones, every-one"); bad != "" || len(got) != 2 {
		t.Errorf("names that only hold it: %v, %q", got, bad)
	}
	cantBe := func(how string, err error) {
		t.Helper()
		if err == nil || !strings.Contains(err.Error(), "can't be a group's name") || strings.Contains(err.Error(), "taken") {
			t.Errorf("%s: %v", how, err)
		}
	}
	_, err := access.OneGroupName("everyone")
	cantBe("OneGroupName", err)
	_, err = access.GroupsNamed("dev, everyone", []string{"dev", "everyone"})
	cantBe("GroupsNamed", err)
	user := func(name, more string) string {
		return "[user " + name + "]\npassword = " + people.HashPassword("p") + "\n" + more
	}
	for more, line := range map[string]string{
		user("bob", "groups = dev, everyone\n"):             "line 7:",
		"[group everyone]\nowners = alice\n":                "line 5:",
		"[group product]\nincludes = dev, @everyone\n":      "line 6:",
		"[group product]\nincludes = dev\nwas = everyone\n": "line 7:",
	} {
		f, err := people.ParseConfig(user("alice", "groups = dev\nrole = admin\n") + more)
		if err == nil {
			_, err = people.LoadSettings(f)
		}
		cantBe(more, err)
		if err != nil && !strings.Contains(err.Error(), line) {
			t.Errorf("%q: %v, not on its %s", more, err, line)
		}
	}
	// The doors that make a group or rename one.
	wk, path := wikitest.ConfigWiki(t, user("alice", "groups = dev\nrole = admin\n"))
	before := wikitest.FileText(t, path)
	_, err = wk.Spaces.MakeGroupOp(access.AsUser("alice"), "Everyone", "")
	cantBe("MakeGroupOp", err)
	_, err = wk.Spaces.RenameGroupOp(access.AsUser("alice"), "dev", "", "@everyone")
	cantBe("RenameGroupOp", err)
	if wikitest.FileText(t, path) != before {
		t.Errorf("a refused name changed the settings:\n%s", wikitest.FileText(t, path))
	}
}

// Who manages a group (its owners and the admins, no viewer), and the
// edits of a group's section; who owns a group as the file says is
// people's TestGroupOwners.
func TestWhoManagesAGroupAndTheGroupEdits(t *testing.T) {
	t.Parallel()
	wk := wiki.NewWiki()
	user := func(name, more string) string {
		return "[user " + name + "]\npassword = " + people.HashPassword("p") + "\n" + more
	}
	text := user("alice", "groups = apollo\n") + user("bob", "groups = apollo, dev\n") + user("carol", "role = viewer\n") +
		user("dan", "disabled = yes\n") + user("eve", "role = admin\n") +
		"[group apollo]\nowners = Alice, @carol, dan, gone\n[group all]\nincludes = apollo\nowners = bob\n"
	f, err := people.ParseConfig(text)
	if err != nil {
		t.Fatal(err)
	}
	s, err := people.LoadSettings(f)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		user, group string
		manages     bool
	}{
		{"alice", "apollo", true},
		{"bob", "apollo", false},   // in it, not its owner
		{"carol", "apollo", false}, // a viewer changes nothing
		{"dan", "apollo", false},   // disabled
		{"gone", "apollo", false},  // no user (removed): no error, and no owner
		{"eve", "apollo", true},    // an admin says it of any group
		{"eve", "dev", true},
		{"bob", "all", true},
		{"alice", "all", false},
		{"alice", "dev", false}, // a group without owners is an admin's
	} {
		if wk.Access.ManagesGroup(s, c.user, c.group) != c.manages {
			t.Errorf("%s and %s: manages %v", c.user, c.group, wk.Access.ManagesGroup(s, c.user, c.group))
		}
	}
	// The line edits: a key that goes leaves the section while it says something else.
	spaces.SetIncludes(f, "all", nil)
	spaces.SetOwners(f, "apollo", []string{"alice"})
	if err := wk.Spaces.RemoveUserInFile(f, "bob"); err != nil {
		t.Error(err)
	}
	if strings.Contains(f.Text(), "[group all]") || !strings.Contains(f.Text(), "[group apollo]\nowners = alice\n") {
		t.Errorf("after the edits:\n%s", f.Text())
	}
	// A rename: on the users, in what includes it, its section.
	f, _ = people.ParseConfig(text)
	spaces.RenameGroupInFile(f, spaces.SettingsOf(f.Text()), "apollo", "zeus")
	now := spaces.SettingsOf(f.Text())
	if !slices.Equal(now.Users["bob"].Groups, []string{"dev", "zeus"}) || !slices.Equal(now.Includes["all"], []string{"zeus"}) ||
		!slices.Equal(now.Owners["zeus"], []string{"alice", "carol", "dan", "gone"}) || slices.Contains(now.Groups(), "apollo") {
		t.Errorf("after the rename:\n%s", f.Text())
	}
}
