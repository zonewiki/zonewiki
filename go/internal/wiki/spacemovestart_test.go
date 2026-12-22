package wiki_test

import (
	"os"
	"path/filepath"
	"testing"
	"zonewiki/internal/people"
	"zonewiki/internal/store"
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
