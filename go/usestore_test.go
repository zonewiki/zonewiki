package main

import (
	"errors"
	"testing"
	"zonewiki/internal/store"
	"zonewiki/internal/wiki"
)

// The store the build picks (pickStore) is the wiki's (store.UseStore),
// and its error stops the start; without pickStore (Zonewiki's own
// build) the git store stays.
func TestUseStoreHandsThePickedStoreToTheWiki(t *testing.T) {
	old := pickStore
	t.Cleanup(func() { pickStore = old; store.UseStore(nil) })
	whole := wiki.NewWiki().Store.KeptWhole
	pickStore = nil
	if err := useStore(nil); err != nil || whole() {
		t.Errorf("no pickStore: %v, kept whole %v; want git's store", err, whole())
	}
	o, refused := &store.Opener{}, errors.New("refused")
	pickStore = func(func(string) string) (*store.Opener, error) { return o, refused }
	if err := useStore(func(string) string { return "" }); err != refused || !whole() {
		t.Errorf("picked: %v, kept whole %v; want the store picked", err, whole())
	}
}
