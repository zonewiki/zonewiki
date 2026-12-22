package wiki_test

import (
	"testing"
	"zonewiki/internal/people"
	"zonewiki/internal/store"
	"zonewiki/internal/wiki/wikitest"
)

// A start with a space's operation left open keeps it and goes on
// (MakeReady).
func TestAStartKeepsAnOpenSpaceIntent(t *testing.T) {
	wk, _ := wikitest.ConfigWikiSpaces(t, "[user alice]\npassword = "+people.HashPassword("pw")+"\nrole = editor\n",
		map[string]string{"dev": "title = Dev\nmembers = alice:owns\n"})
	if _, err := wk.Store.WriteSpaceIntent(store.SpaceIntent{User: "alice", Key: "dev", Direction: store.SpaceErase, Erase: &store.SpaceErased{}}); err != nil {
		t.Fatal(err)
	}
	if _, err := wk.Store.CheckWikiFormat(); err != nil {
		t.Fatal(err)
	}
	wk.MakeReady(store.Named)
	if open, err := wk.Store.OpenSpaceIntents(); err != nil || len(open) != 1 || open[0].Stage != store.SpaceStageStart {
		t.Errorf("the intent after the start: %+v, %v", open, err)
	}
	if !wk.Spaces.SpaceNameTaken("dev") {
		t.Error("its name is free")
	}
}
