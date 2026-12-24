package wiki

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/history"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/people"
	"zonewiki/internal/settingsfile"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/taskmodel"
	"zonewiki/internal/tasksyntax"
)

// mineSeedStartWiki: a wiki in git of alice (an admin) and vera (a
// viewer), not started yet.
func mineSeedStartWiki(t *testing.T) *Wiki {
	t.Helper()
	user := func(name, more string) string {
		return "[user " + name + "]\npassword = " + people.HashPassword(name+"-pw") + "\n" + more
	}
	wk, _ := configWiki(t, user("alice", "role = admin\n")+user("vera", "role = viewer\n"))
	storetest.GitOn(t, wk.Store)
	return wk
}

// mineSeedStartTabs: the names of name's tabs of My tasks as their
// registry has them, and the tab My tasks opens on; "" for no key.
func mineSeedStartTabs(wk *Wiki, name string) (tabs, view string) {
	reg := wk.Tasks.TaskFiles.ReadLists(taskmodel.UserOwner(name))
	raw := reg.Raw(tasksyntax.MineTabs.Key())
	if raw == nil {
		return "", reg.Mine["view"]
	}
	got, _ := tasksyntax.DecodeTabs(raw)
	var names []string
	for _, t := range got {
		names = append(names, t.Name)
	}
	return strings.Join(names, ","), reg.Mine["view"]
}

// mineSeedStart: a start of wk as main makes it, from its format on.
func mineSeedStart(t *testing.T, wk *Wiki) {
	t.Helper()
	if _, err := wk.Store.CheckWikiFormat(); err != nil {
		t.Fatal(err)
	}
	wk.MakeReady(store.Named)
}

// My tasks' tabs are given at a start and at a reload of the settings (a
// user added while Zonewiki runs has them before their first visit), to
// who has My tasks alone (no viewer); a set saved, Open alone, stays
// through a reload and a start; the commits are Zonewiki's.
func TestMyTasksTabsAreGivenAtAStartAndAReload(t *testing.T) {
	wk := mineSeedStartWiki(t)
	mineSeedStart(t, wk)
	if tabs, view := mineSeedStartTabs(wk, "alice"); tabs != "Open,Today" || view != "Today" {
		t.Errorf("alice after the start: %q, opens on %q", tabs, view)
	}
	if tabs, _ := mineSeedStartTabs(wk, "vera"); tabs != "" {
		t.Errorf("the viewer was given %q", tabs)
	}
	// Alice deletes Today: her key holds Open alone.
	if err := func() error {
		wk.Tasks.TaskFiles.Lock()
		defer wk.Tasks.TaskFiles.Unlock()
		reg, err := wk.Tasks.TaskFiles.ReadListsStrict(taskmodel.UserOwner("alice"))
		if err != nil {
			return err
		}
		reg.SetRaw(tasksyntax.MineTabs.Key(), tasksyntax.EncodeTabs([]tasksyntax.TaskTab{{Name: "Open", Open: true}}, 4))
		paths, err := wk.Tasks.TaskFiles.WriteListsOf(taskmodel.UserOwner("alice"), reg)
		if err != nil {
			return err
		}
		return wk.Tasks.CommitLists(access.AsUser("alice"), "Delete Today", paths)
	}(); err != nil {
		t.Fatal(err)
	}
	if err := wk.Spaces.ChangeSettings("alice", func(f *settingsfile.File) error {
		f.Set("bob", "password", people.HashPassword("bob-pw"))
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if tabs, view := mineSeedStartTabs(wk, "bob"); tabs != "Open,Today" || view != "Today" {
		t.Errorf("bob, added, after the reload: %q, opens on %q", tabs, view)
	}
	mineSeedStart(t, wk)
	if tabs, _ := mineSeedStartTabs(wk, "alice"); tabs != "Open" {
		t.Errorf("alice's Open alone after a reload and a start: %q", tabs)
	}
	if tabs, _ := mineSeedStartTabs(wk, "vera"); tabs != "" {
		t.Errorf("the viewer was given %q", tabs)
	}
	log := storetest.GitIn(t, wk.Store, layouttest.Own("bob"), "log", "--format=%an %s", "--", layouttest.ListsFile("")).Stdout
	if strings.TrimSpace(log) != "Zonewiki Give My tasks its tabs" {
		t.Errorf("bob's registry's history:\n%s", log)
	}
}

// A start makes the repositories of the users and spaces that have none, a
// viewer's home and a private space too, before it serves; the command that
// added them (the settings alone taken) made none.
func TestAStartMakesTheRepositoriesMissing(t *testing.T) {
	if storetest.KeptWhole() {
		t.Skip("a wiki kept whole makes no repositories")
	}
	wk := testWiki(t, nil)
	storetest.GitOn(t, wk.Store)
	s := wk.Store.Settings()
	s.Users = map[string]*User{"alice": {Name: "alice", Role: people.RoleAdmin}, "vera": {Name: "vera", Role: people.RoleViewer}}
	storetest.StartUnmade(t, wk.Store, s)
	spaceFile := func(name string) {
		p := wk.Store.StatePath(people.SpaceFilesDir, name)
		if err := errors.Join(os.MkdirAll(filepath.Dir(p), 0o700), os.WriteFile(p, []byte("title = X\n"), 0o600)); err != nil {
			t.Fatal(err)
		}
	}
	spaceFile("dev")
	spaceFile("~alice/journal")
	wk.Access.TakeSpacesNow()
	keys := []string{"dev", "~/alice/home", "~/alice/journal", "~/vera/home"}
	for _, key := range keys {
		if _, err := os.Lstat(filepath.Join(wk.Store.Cfg.Data, key)); !os.IsNotExist(err) {
			t.Errorf("%s is there before the start: %v", key, err)
		}
	}
	mineSeedStart(t, wk)
	for _, key := range keys {
		if git, err := history.HasGitDir(filepath.Join(wk.Store.Cfg.Data, key)); !git || err != nil {
			t.Errorf("%s has no repository after the start (%v)", key, err)
		}
	}
}
