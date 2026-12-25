package search

import (
	"testing"
	"zonewiki/internal/content"
	"zonewiki/internal/people"
	"zonewiki/internal/store"
	"zonewiki/internal/tasks"
)

// What the index's docs are split by (placesKey, IndexCache.View) is never
// "" while there are settings, even once every user is gone from them:
// else a change of the settings would split nothing again. On a content of
// its own, as search's tests make one: placesKey reads nothing of a wiki.
func TestSearchsPlacesKeyIsKeptWithoutUsers(t *testing.T) {
	t.Parallel()
	cn, err := content.NewIn(t.TempDir(), nil, "", func(store.Commit) {}, func(_, _ *store.Settings) {}, func() {},
		tasks.Hooks{TaskWritten: func(...tasks.TaskWrite) {}})
	if err != nil {
		t.Fatal(err)
	}
	if err := cn.StartFolder(cn.Settings()); err != nil {
		t.Fatal(err)
	}
	sr := New(cn)
	cn.Settings().Users = map[string]*people.User{"alice": {Name: "alice"}}
	if sr.placesKey() == "" {
		t.Fatal("placesKey with alice: \"\", so the test asks nothing")
	}
	cn.Settings().Users = nil
	if sr.placesKey() == "" {
		t.Error("placesKey without users: \"\", so a change of the settings splits nothing again")
	}
}
