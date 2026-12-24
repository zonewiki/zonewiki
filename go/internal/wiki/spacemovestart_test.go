package wiki_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/people"
	"zonewiki/internal/plaintest"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/wiki/wikitest"
)

// A start finishes a space's deletion left open by an earlier run
// (MakeReady), whose name stays taken.
func TestAStartFinishesAnOpenDeletion(t *testing.T) {
	wk, _ := wikitest.ConfigWikiSpaces(t, "[user alice]\npassword = "+people.HashPassword("pw")+"\nrole = editor\n",
		map[string]string{"dev": "title = Dev\nmembers = alice:owns\nended = yes\n"})
	if _, err := wk.Store.WriteSpaceIntent(store.SpaceIntent{User: "alice", Key: "dev", Direction: store.SpaceErase, Erase: &store.SpaceErased{Lists: []string{"todo"}}}); err != nil {
		t.Fatal(err)
	}
	if _, err := wk.Store.CheckWikiFormat(); err != nil {
		t.Fatal(err)
	}
	wk.MakeReady(store.Named)
	if open, err := wk.Store.OpenSpaceIntents(); err != nil || len(open) != 0 {
		t.Errorf("open after the start: %+v, %v", open, err)
	}
	if b, err := os.ReadFile(filepath.Join(wk.Store.StatePath(people.SpaceFilesDir), "dev")); err != nil || string(b) != "ended = erased\nlists = todo\n" {
		t.Errorf("its file: %q, %v", b, err)
	}
	if !wk.Spaces.SpaceNameTaken("dev") {
		t.Error("its name is free")
	}
}

// The start commits what a power cut took after it finished the deletions
// left open: the space being deleted is gone then, not one whose texts
// can't be committed.
func TestAStartRepairsAfterTheOpenDeletions(t *testing.T) {
	wk, _ := wikitest.ConfigWikiSpaces(t, "[user alice]\npassword = "+people.HashPassword("pw")+"\nrole = editor\n",
		map[string]string{"dev": "title = Dev\nmembers = alice:owns\nended = yes\n"})
	wk.Store.Cfg.Caps.History, wk.Store.Cfg.Sync = true, true // or no saved note
	if err := wk.Store.TakeFolderLock(); err != nil {
		t.Fatal(err)
	}
	storetest.GitOn(t, wk.Store)
	wk.Access.HistoryKeys() // the pages' store opened
	for _, text := range []string{"# 1\n", "# 2\n"} {
		if _, err := wk.Store.Land(store.Landing{User: "alice", Message: "Save", AsksNoRoom: true, Writes: []storage.Write{{Rel: "dev/p.md", Text: &text}}}); err != nil {
			t.Fatal(err)
		}
	}
	if r := storetest.GitIn(t, wk.Store, "dev", "update-ref", "HEAD", "HEAD~1"); r.Code != 0 {
		t.Fatal(r.Stderr)
	}
	if _, err := wk.Store.WriteSpaceIntent(store.SpaceIntent{User: "alice", Key: "dev", Direction: store.SpaceErase, Erase: &store.SpaceErased{}}); err != nil {
		t.Fatal(err)
	}
	log := plaintest.StderrOf(t, func() {
		_, _ = wk.Store.StartKind() // the check, whatever it says of the format
		wk.MakeReady(store.Named)
	})
	if _, err := os.Stat(filepath.Join(wk.Store.Cfg.Data, "dev")); !os.IsNotExist(err) || !strings.Contains(log, "checking the histories") || strings.Contains(log, "may not all be committed") {
		t.Errorf("dev: %v; log %s", err, log)
	}
}
