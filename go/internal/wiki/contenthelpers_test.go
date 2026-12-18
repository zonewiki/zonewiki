package wiki

import (
	"os"
	"path/filepath"
	"testing"
	"zonewiki/internal/people"
	"zonewiki/internal/settingsfile"
)

// The helpers of the test files that moved to go/internal/content
// (5.3-T1) which the wiki's tests still call, copied from there with a
// *Wiki: guidepulls_test.go, lastchange_test.go, membership_test.go,
// storage_test.go, timezone_test.go, usernames_test.go.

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
