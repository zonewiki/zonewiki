package wiki

import (
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/history"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/people"
	"zonewiki/internal/settingsfile"
	"zonewiki/internal/store"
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
	wk.Store.Cfg.Caps.History = true
	if r := wk.Store.RunGit("init"); r.Code != 0 {
		t.Fatalf("git init: %s", r.Stderr)
	}
	wk.Store.SetCommitter()
	history.ExcludeState(wk.Store.Cfg.Data)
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
	format, err := wk.Store.CheckWikiFormat()
	if err != nil {
		t.Fatal(err)
	}
	wk.MakeReady(format, store.Named)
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
	log := wk.Store.RunGit("log", "--format=%an %s", "--", layouttest.ListsFile(layouttest.Own("bob"))).Stdout
	if strings.TrimSpace(log) != "Zonewiki Give My tasks its tabs" {
		t.Errorf("bob's registry's history:\n%s", log)
	}
}
