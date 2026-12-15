package wiki

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/settingsfile"
)

// The helpers of the test files that moved to go/internal/content
// (5.3-T1) which the wiki's tests still call, copied from there with a
// *Wiki: guidepulls_test.go, lastchange_test.go, membership_test.go,
// storage_test.go, timezone_test.go, usernames_test.go.

// pullsWiki: a wiki whose main space is owner's alone (members =
// owner:owns), with dana an admin outside it, who owns the space ops (her
// group's),
// and the files given (by their paths from the wiki); with git where git.
// dana writes the wiki's guide, as every admin does, but must never make it
// pull in a page of the main space, diary.md among them.
func pullsWiki(t *testing.T, git bool, files map[string]string) *Wiki {
	t.Helper()
	wk, _ := configWiki(t, entriesUser("owner", "")+entriesUser("dana", "role = admin\ngroups = ops\n")+"[group ops]\nowners = dana\n")
	if git {
		wk.Store.Cfg.Caps.History = true
		if err := wk.Store.GitSetup(); err != nil {
			t.Fatal(err)
		}
	}
	writeSpace(t, wk, place.MainSpaceFile, "members = owner:owns\n")
	writeSpace(t, wk, "ops", "members = dana:owns\n")
	files["diary.md"] = "# Diary\n\nsecret\n"
	for rel, text := range files {
		p := filepath.Join(wk.Store.Cfg.Data, filepath.FromSlash(rel))
		_ = os.MkdirAll(filepath.Dir(p), 0o777)
		if err := os.WriteFile(p, []byte(text), 0o666); err != nil {
			t.Fatal(err)
		}
	}
	if git {
		if r := wk.Store.RunGit("add", "-A"); r.Code != 0 {
			t.Fatal(r.Stderr)
		}
		if r := wk.Store.RunGit("commit", "-q", "-m", "The wiki's files"); r.Code != 0 {
			t.Fatal(r.Stderr)
		}
	}
	return wk
}

// wikiFile: the text of the file rel of the wiki, "" when it isn't there.
func wikiFile(wk *Wiki, rel string) string {
	b, _ := os.ReadFile(filepath.Join(wk.Store.Cfg.Data, filepath.FromSlash(rel)))
	return string(b)
}

// lastCommitsWiki: a wiki with users (alice, bob) in git, and LastCommits
// starting over in it.
func lastCommitsWiki(t *testing.T, users bool) *Wiki {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	text := ""
	if users {
		text = "[user alice]\npassword = " + people.HashPassword("alice-pw") + "\n[user bob]\npassword = " + people.HashPassword("bob-pw") + "\n"
	}
	wk, _ := configWiki(t, text)
	wk.Store.Cfg.Caps.History = true
	wk.Store.GitSetup()
	return wk
}

// writePageSaying writes a page whose text is what (each change another).
func writePageSaying(t *testing.T, wk *Wiki, rel, what string) string {
	t.Helper()
	path := filepath.Join(wk.Store.Cfg.Data, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(path), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("# P\n\n"+what+"\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	return path
}

// commitPage changes a page and commits it, by Zonewiki's Land.
func commitPage(t *testing.T, wk *Wiki, rel, user, msg string) string {
	t.Helper()
	commitText(t, wk, user, rel, "# P\n\n"+msg+"\n", msg)
	return filepath.Join(wk.Store.Cfg.Data, filepath.FromSlash(rel))
}

// membersWiki: a wiki whose users are in groups every way there is: alice
// in two (dev, ops) and, as dev is part of it, in product; bob in design
// and so in product; carol in dev but disabled; dana an admin in none; vera
// a viewer in ops; and the group old, which nobody is in.
func membersWiki(t *testing.T) *Wiki {
	t.Helper()
	wk := testWiki(t, nil)
	withGroups(t, wk, map[string][]string{"product": {"dev", "design"}, "old": {}}, "alice:dev,ops", "bob:design", "carol:dev", "dana", "vera:ops")
	wk.Store.Settings().Users["dana"].Role = people.RoleAdmin
	wk.Store.Settings().Users["vera"].Role = people.RoleViewer
	wk.Store.Settings().Users["carol"].Disabled = true
	return wk
}

// freshUsage: the next UsedBytes walks the wiki (the figure is the
// process's, not a test's).
func freshUsage(t *testing.T, wk *Wiki) {
	wk.Store.ForgetUsage()
	t.Cleanup(wk.Store.ForgetUsage)
}
func zoneSettings(t *testing.T, text string) (*Settings, error) {
	t.Helper()
	f, err := settingsfile.Parse("config", text, people.SettingsKeys)
	if err != nil {
		t.Fatal(err)
	}
	return people.LoadSettings(f)
}

// entriesUser: a user's section of a settings file, with more lines.
func entriesUser(name, more string) string {
	return "[user " + name + "]\npassword = " + people.HashPassword(name+"-pw") + "\n" + more
}

// membersOf: the space name's members value as its file has it now.
func membersOf(t *testing.T, wk *Wiki, name string) string {
	t.Helper()
	b, err := os.ReadFile(wk.Store.StatePath(people.SpaceFilesDir, name))
	if err != nil {
		t.Fatal(err)
	}
	f, err := settingsfile.Parse(name, string(b), people.SpaceKeys)
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	return f.Top["members"].Value
}
