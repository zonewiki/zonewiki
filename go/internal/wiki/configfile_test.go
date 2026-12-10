package wiki_test

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/people"
	"zonewiki/internal/settingsfile"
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
	os.Exit(m.Run())
}

func TestReloadSettings(t *testing.T) {
	wk, path := wikitest.ConfigWiki(t, "locale = de\n")
	if wk.Settings().Locale != "de" {
		t.Fatal("start")
	}
	hash := people.HashPassword("pw")
	wikitest.Rewrite(t, path, "locale = en-GB\n[user alice]\npassword = "+hash+"\n")
	wk.ReloadSettings()
	if s := wk.Settings(); s.Locale != "en-GB" || s.Users["alice"] == nil || wk.SettingsError() != "" {
		t.Fatalf("reload: %+v %q", s, wk.SettingsError())
	}
	// A broken file keeps the settings from before, and says why.
	before := wk.Settings()
	wikitest.Rewrite(t, path, "locale = en-GB\n[user alice]\npasword = "+hash+"\n")
	wk.ReloadSettings()
	if wk.Settings() != before || !strings.Contains(wk.SettingsError(), "line 3") ||
		!strings.Contains(wk.SettingsError(), "keeps its settings") {
		t.Fatalf("broken: %q", wk.SettingsError())
	}
	// Unchanged since: not read again, the error stays.
	wk.ReloadSettings()
	if wk.SettingsError() == "" {
		t.Fatal("error forgotten")
	}
	wikitest.Rewrite(t, path, "locale = fr\n[user alice]\npassword = "+hash+"\n")
	wk.ReloadSettings()
	if s := wk.Settings(); s.Locale != "fr" || s.Users["alice"] == nil || wk.SettingsError() != "" {
		t.Fatalf("fixed: %+v %q", s, wk.SettingsError())
	}
	// No users and no password: no login, which only a restart takes.
	before = wk.Settings()
	wikitest.Rewrite(t, path, "locale = fr\n")
	wk.ReloadSettings()
	if wk.Settings() != before || !strings.Contains(wk.SettingsError(), "without a login") {
		t.Fatalf("login off: %q", wk.SettingsError())
	}
	// A wiki password, or one with no-login = yes, in the users' place:
	// a named wiki keeps a user (format 2), so that is refused too.
	for _, text := range []string{"password = " + hash + "\n", "password = " + hash + "\nno-login = yes\n"} {
		wikitest.Rewrite(t, path, text)
		wk.ReloadSettings()
		if wk.Settings() != before || !strings.Contains(wk.SettingsError(), "names no user now") {
			t.Fatalf("users to %q: %q", text, wk.SettingsError())
		}
	}
	// Removed: kept (taking the users away could open the wiki), until it is back.
	before = wk.Settings()
	_ = os.Remove(path)
	wk.ReloadSettings()
	if wk.Settings() != before || !strings.Contains(wk.SettingsError(), "was removed") {
		t.Fatalf("removed: %q", wk.SettingsError())
	}
	wikitest.Rewrite(t, path, "locale = it\n[user alice]\npassword = "+hash+"\n")
	wk.ReloadSettings()
	if wk.Settings().Locale != "it" || wk.SettingsError() != "" {
		t.Fatal("back")
	}
	// At most once per ReloadEvery.
	wikitest.Set(t, &people.ReloadEvery, 1<<62)
	wikitest.Rewrite(t, path, "locale = es\n")
	wk.ReloadSettings()
	if wk.Settings().Locale != "it" {
		t.Error("looked again too soon")
	}
}

// The settings file emptied under a running wiki with users (a failed
// write, a truncation) keeps its login, and so does one that says
// no-login = yes: the running wiki had a login a moment ago, so no git is
// asked, and the log says what the next start takes.
func TestAReloadThatDropsTheLoginKeepsIt(t *testing.T) {
	wk, path := wikitest.ConfigWiki(t, "[user maria]\npassword = "+people.HashPassword("pw")+"\n")
	before := wk.Settings()
	for _, text := range []string{"", "# nothing\n", "no-login = yes\n"} {
		wikitest.Rewrite(t, path, text)
		if err := os.Chtimes(path, time.Now(), time.Now().Add(time.Duration(len(text))*time.Second)); err != nil {
			t.Fatal(err)
		}
		wk.ReloadSettings()
		if wk.Settings() != before || wk.Settings().Users["maria"] == nil ||
			!strings.Contains(wk.SettingsError(), "without a login") || !strings.Contains(wk.SettingsError(), "no-login = yes") {
			t.Errorf("%q: %q", text, wk.SettingsError())
		}
	}
}

// A reload's commit waits for the other commits (CommitMu), and the other
// requests don't wait for it: ReloadMu is free while it runs.
func TestReloadDoesNotCommit(t *testing.T) {
	wk, path := wikitest.ConfigWiki(t, "locale = de\n")
	wk.Cfg.GitEnabled = true
	wk.CommitMu.Lock() // a reload needs no git: the file isn't in it
	defer wk.CommitMu.Unlock()
	wikitest.Rewrite(t, path, "locale = fr\n")
	done := make(chan bool)
	go func() { wk.ReloadSettings(); close(done) }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the reload waited for git")
	}
	if wk.Settings().Locale != "fr" {
		t.Error("not taken")
	}
}

func TestReloadClearsNoshare(t *testing.T) {
	t.Parallel()
	wk, path := wikitest.ConfigWiki(t, "noshare = #secret\n")
	p := filepath.Join(wk.Cfg.Data, "a.md")
	_ = os.WriteFile(p, []byte("---\ntags: [diary]\n---\n# A\n"), 0o666)
	if wk.IsNoshare("a") {
		t.Fatal("hidden before")
	}
	wikitest.Rewrite(t, path, "noshare = #diary\n")
	wk.ReloadSettings()
	if !wk.IsNoshare("a") {
		t.Error("the noshare cache kept the old answer")
	}
}

// A group made of groups (docs/spec/users.md, Groups): [group product]
// includes = dev, design; who is in dev or in design is in product, and so
// on through what those include.
func TestGroupsOfGroups(t *testing.T) {
	t.Parallel()
	user := func(name, more string) string {
		return "[user " + name + "]\npassword = " + people.HashPassword("p") + "\n" + more
	}
	text := user("alice", "groups = dev\nrole = admin\n") + user("bob", "groups = design\n") + user("carol", "groups = sales, product\n") +
		user("dan", "groups = dev\ndisabled = yes\n") + user("eve", "") +
		"[group product]\nincludes = Dev, @design\n[group company]\nincludes = product, nobody-yet\n"
	f, err := people.ParseConfig(text)
	if err != nil {
		t.Fatal(err)
	}
	s, err := people.LoadSettings(f)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(s.Includes["product"], []string{"design", "dev"}) || !slices.Equal(s.Users["alice"].Groups, []string{"dev"}) ||
		!slices.Equal(s.Users["alice"].In, []string{"company", "dev", "product"}) ||
		!slices.Equal(s.Users["carol"].In, []string{"company", "product", "sales"}) || len(s.Users["eve"].In) != 0 {
		t.Errorf("includes %v, alice in %v, carol in %v", s.Includes, s.Users["alice"].In, s.Users["carol"].In)
	}
	for _, c := range []struct {
		user, group string
		want        bool
	}{
		{"alice", "dev", true}, {"alice", "product", true}, {"alice", "company", true}, {"alice", "design", false},
		{"bob", "product", true}, {"bob", "company", true}, {"bob", "dev", false},
		{"carol", "product", true}, {"carol", "dev", false}, // named on her: not in what it is made of
		{"dan", "dev", false}, {"dan", "product", false}, // disabled: in none
		{"eve", "product", false}, {"eve", "company", false},
		{"alice", "nobody-yet", false}, // an admin is in no group by being admin, and nobody is in this one
	} {
		if got := s.MemberOf(c.user, c.group); got != c.want {
			t.Errorf("MemberOf(%s, %s) = %v", c.user, c.group, got)
		}
	}
	if got := s.Groups(); !slices.Equal(got, []string{"company", "design", "dev", "product", "sales"}) {
		t.Errorf("groups %v", got)
	}
	if got := s.GroupMembers("product"); !slices.Equal(got, []string{"alice", "bob", "carol"}) {
		t.Errorf("members of product %v", got)
	}
	if got := s.GroupMembers("nobody-yet"); got != nil {
		t.Errorf("members of an empty group %v", got)
	}
	// The log says what changed.
	old, _ := people.LoadSettings(wikitest.MustParse(t, user("alice", "groups = dev\n")+"[group product]\nincludes = dev\n[group old]\nincludes = dev\n"))
	if got := people.SettingsChange(old, s); !strings.Contains(got, "company includes nobody-yet, product") ||
		!strings.Contains(got, "product includes design, dev") || !strings.Contains(got, "old includes no group") {
		t.Errorf("the change's line: %s", got)
	}
	// What the file can't say: a group that includes itself, by whatever way
	// round; a name that is no group's; a key a group doesn't have.
	for more, want := range map[string]string{
		"[group a]\nincludes = a\n":                                                      "line 4: [group a] includes itself.",
		"[group a]\nincludes = b\n[group b]\nincludes = a\n":                             "line 4: [group a] includes itself, by way of b",
		"[group a]\nincludes = x, b\n[group b]\nincludes = c\n[group c]\nincludes = a\n": "line 4: [group a] includes itself, by way of b, c",
		"[group a]\nincludes = dev, Not_One\n":                                           "line 4: [group a] includes Not_One, which isn't a group's name",
		"[group a]\nmembers = alice\n":                                                   "line 4: \"members\" isn't a group's setting",
		"[group A B]\n":                                                                  "line 3: \"A B\" isn't a group's name",
	} {
		f, err := people.ParseConfig(user("alice", "") + more)
		if err == nil {
			_, err = people.LoadSettings(f)
		}
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v, want %q", more, err, want)
		}
	}
	// A group with a section and nothing in it is a group nobody is in.
	if s := wiki.SettingsOf(user("alice", "") + "[group a]\n"); s.Users == nil || s.MemberOf("alice", "a") || !slices.Equal(s.Groups(), []string{"a"}) {
		t.Error("an empty section")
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
	_, err = wk.MakeGroupOp(access.AsUser("alice"), "Everyone", "")
	cantBe("MakeGroupOp", err)
	_, err = wk.RenameGroupOp(access.AsUser("alice"), "dev", "@everyone")
	cantBe("RenameGroupOp", err)
	if wikitest.FileText(t, path) != before {
		t.Errorf("a refused name changed the settings:\n%s", wikitest.FileText(t, path))
	}
}

func TestRolesInTheFile(t *testing.T) {
	t.Parallel()
	wk := wiki.NewWiki()
	hash := people.HashPassword("p")
	f, err := people.ParseConfig("[user a]\npassword = " + hash + "\nrole = Admin\n\n[user b]\npassword = " + hash +
		"\ndisabled = yes\n\n[user c]\npassword = " + hash + "\nrole = viewer\n")
	if err != nil {
		t.Fatal(err)
	}
	s, err := people.LoadSettings(f)
	if err != nil {
		t.Fatal(err)
	}
	if !s.IsAdmin("a") || s.IsAdmin("b") || s.Users["b"].Role != people.RoleEditor || !s.Users["b"].Disabled ||
		!wk.IsViewer(s, "c") || wk.IsViewer(s, "a") || !s.HasAdmin() {
		t.Errorf("%+v %+v %+v", s.Users["a"], s.Users["b"], s.Users["c"])
	}
	for text, want := range map[string]string{
		"[user a]\npassword = " + hash + "\nrole = boss\n":                                                                   "line 3: a's role boss isn't one",
		"[user a]\npassword = " + hash + "\ndisabled = maybe\n":                                                              "line 3: a's disabled = maybe isn't yes or no",
		"[user a]\npassword = " + hash + "\nshared = maybe\n":                                                                "line 3: a's shared = maybe isn't yes or no",
		"[user a]\npassword = " + hash + "\nrole = admin\n\n[user d]\npassword = " + hash + "\nrole = admin\nshared = yes\n": "line 8: d is shared and an admin",
		"role = admin\n": `"role" isn't a setting Zonewiki knows`,
	} {
		f, err := people.ParseConfig(text)
		if err == nil {
			_, err = people.LoadSettings(f)
		}
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v", text, err)
		}
	}
	// A disabled admin is no admin: KeepsAdmin counts the enabled ones.
	old, _ := people.LoadSettings(wikitest.MustParse(t, "[user a]\npassword = "+hash+"\nrole = admin\n"))
	now, _ := people.LoadSettings(wikitest.MustParse(t, "[user a]\npassword = "+hash+"\nrole = admin\ndisabled = yes\n"))
	if people.KeepsAdmin(old, now) == nil || people.KeepsAdmin(old, &wiki.Settings{}) != nil {
		t.Error("KeepsAdmin")
	}
	if got := people.SettingsChange(old, now); got != "Change settings: disable a" {
		t.Errorf("change: %q", got)
	}
	// A shared account: said in the file, and in what a change is called.
	one, _ := people.LoadSettings(wikitest.MustParse(t, "[user a]\npassword = "+hash+"\nrole = admin\n\n[user d]\npassword = "+hash+"\n"))
	many, _ := people.LoadSettings(wikitest.MustParse(t, "[user a]\npassword = "+hash+"\nrole = admin\n\n[user d]\npassword = "+hash+"\nshared = Yes\n"))
	if one.SharedAccount("d") || !many.SharedAccount("d") || many.SharedAccount("a") || many.SharedAccount("nobody") {
		t.Error("SharedAccount")
	}
	if got := people.SettingsChange(one, many); got != "Change settings: d is shared" {
		t.Errorf("change to shared: %q", got)
	}
	if got := people.SettingsChange(many, one); got != "Change settings: d is no longer shared" {
		t.Errorf("change from shared: %q", got)
	}
}

func TestTrustedProxies(t *testing.T) {
	t.Parallel()
	wk, _ := wikitest.ConfigWiki(t, "")
	if got := fmt.Sprint(wk.Settings().TrustedProxies); got != "[127.0.0.0/8 ::1/128]" {
		t.Errorf("default: %s", got)
	}
	wk, _ = wikitest.ConfigWiki(t, "trusted-proxies = 172.17.0.1, 10.1.2.3/8\n")
	if got := fmt.Sprint(wk.Settings().TrustedProxies); got != "[172.17.0.1/32 10.0.0.0/8]" {
		t.Errorf("set: %s", got)
	}
	wk, _ = wikitest.ConfigWiki(t, "trusted-proxies =\n")
	if len(wk.Settings().TrustedProxies) != 0 {
		t.Errorf("empty: none trusted, not %v", wk.Settings().TrustedProxies)
	}
	f := &settingsfile.File{Top: map[string]settingsfile.Value{"trusted-proxies": {Value: "my-proxy", Line: 3}}}
	if _, err := people.LoadSettings(f); err == nil || !strings.Contains(err.Error(), "line 3: trusted-proxies = my-proxy isn't an IP address") {
		t.Errorf("a name: %v", err)
	}
}

func TestGroupOwners(t *testing.T) {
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
	if !slices.Equal(s.Owners["apollo"], []string{"alice", "carol", "dan", "gone"}) || !slices.Equal(s.Owners["all"], []string{"bob"}) ||
		!slices.Equal(s.Groups(), []string{"all", "apollo", "dev"}) || !slices.Equal(s.DirectMembers("apollo"), []string{"alice", "bob"}) ||
		len(s.DirectMembers("all")) != 0 {
		t.Errorf("owners %v groups %v", s.Owners, s.Groups())
	}
	for _, c := range []struct {
		user, group    string
		owner, manages bool
	}{
		{"alice", "apollo", true, true},
		{"bob", "apollo", false, false},  // in it, not its owner
		{"carol", "apollo", true, false}, // a viewer changes nothing
		{"dan", "apollo", false, false},  // disabled
		{"gone", "apollo", false, false}, // no user (removed): no error, and no owner
		{"eve", "apollo", false, true},   // an admin says it of any group
		{"eve", "dev", false, true},
		{"bob", "all", true, true},
		{"alice", "all", false, false},
		{"alice", "dev", false, false}, // a group without owners is an admin's
	} {
		if s.OwnerOf(c.user, c.group) != c.owner || wk.ManagesGroup(s, c.user, c.group) != c.manages {
			t.Errorf("%s and %s: owner %v, manages %v", c.user, c.group, s.OwnerOf(c.user, c.group), wk.ManagesGroup(s, c.user, c.group))
		}
	}
	if _, err := people.ParseConfig(user("alice", "") + "[group apollo]\nmembers = alice\n"); err == nil {
		t.Error("a key a group's section doesn't have is an error")
	}
	if bad, _ := people.ParseConfig(user("alice", "") + "[group apollo]\nowners = alice, no_name\n"); bad != nil {
		if _, err := people.LoadSettings(bad); err == nil || !strings.Contains(err.Error(), "no_name") {
			t.Errorf("an owner that is no user's name: %v", err)
		}
	}
	// The line edits: a key that goes leaves the section while it says something else.
	wiki.SetIncludes(f, "all", nil)
	wiki.SetOwners(f, "apollo", []string{"alice"})
	wiki.DropOwner(f, "bob")
	if strings.Contains(f.Text(), "[group all]") || !strings.Contains(f.Text(), "[group apollo]\nowners = alice\n") {
		t.Errorf("after the edits:\n%s", f.Text())
	}
	// A rename: on the users, in what includes it, its section.
	f, _ = people.ParseConfig(text)
	wiki.RenameGroupInFile(f, wiki.SettingsOf(f.Text()), "apollo", "zeus")
	now := wiki.SettingsOf(f.Text())
	if !slices.Equal(now.Users["bob"].Groups, []string{"dev", "zeus"}) || !slices.Equal(now.Includes["all"], []string{"zeus"}) ||
		!slices.Equal(now.Owners["zeus"], []string{"alice", "carol", "dan", "gone"}) || slices.Contains(now.Groups(), "apollo") {
		t.Errorf("after the rename:\n%s", f.Text())
	}
}

// A wiki password written onto a file whose no-login = yes was written
// by hand drops it (noLoginBesideLogin), as a first user does
// (TestNoLoginNeverStaysBesideALogin): left beside the login, it would
// open the wiki once the password went.
func TestPasswordWrittenDropsNoLogin(t *testing.T) {
	t.Parallel()
	wk, path := wikitest.ConfigWiki(t, "password = "+people.HashPassword("old-password")+"\nno-login = yes\n")
	f, err := people.ReadConfigFile(path)
	if err != nil || f == nil {
		t.Fatal(err)
	}
	f.Set("", "password", people.HashPassword("new-password"))
	if err := wk.SaveConfig(f); err != nil {
		t.Fatal(err)
	}
	if f, err = people.ReadConfigFile(path); err != nil || f == nil {
		t.Fatal(err)
	}
	if _, set := f.Top["no-login"]; set || f.Top["password"].Line == 0 {
		t.Errorf("after a password written: %q", f.Text())
	}
}
