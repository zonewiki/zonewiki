package wiki

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"zonewiki/internal/history"
	"zonewiki/internal/people"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"
)

// unstartedWiki: a wiki in git of alice (an admin) and vera (a
// viewer), not started yet.
func unstartedWiki(t *testing.T) *Wiki {
	t.Helper()
	user := func(name, more string) string {
		return "[user " + name + "]\npassword = " + people.HashPassword(name+"-pw") + "\n" + more
	}
	wk, _ := configWiki(t, user("alice", "role = admin\n")+user("vera", "role = viewer\n"))
	storetest.GitOn(t, wk.Store)
	return wk
}

// startAsMain: a start of wk as main makes it, from its format on.
func startAsMain(t *testing.T, wk *Wiki) {
	t.Helper()
	if _, err := wk.Store.CheckWikiFormat(); err != nil {
		t.Fatal(err)
	}
	wk.MakeReady(store.Named)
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
	startAsMain(t, wk)
	for _, key := range keys {
		if git, err := history.HasGitDir(filepath.Join(wk.Store.Cfg.Data, key)); !git || err != nil {
			t.Errorf("%s has no repository after the start (%v)", key, err)
		}
	}
}
