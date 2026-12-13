package main

import (
	"errors"
	"testing"
	"zonewiki/internal/store"
	"zonewiki/internal/wiki"
)

// The store the build picks (pickStore) is the wiki's (wiki.UseStore),
// and its error stops the start; without pickStore (Zonewiki's own
// build) the git store stays.
func TestUseStoreHandsThePickedStoreToTheWiki(t *testing.T) {
	old := pickStore
	t.Cleanup(func() { pickStore = old; wiki.UseStore(nil) })
	pickStore = nil
	if err := useStore(nil); err != nil || store.OpenStore != nil {
		t.Errorf("no pickStore: %v, opener %v", err, store.OpenStore)
	}
	o, refused := &wiki.Opener{}, errors.New("refused")
	pickStore = func(func(string) string) (*wiki.Opener, error) { return o, refused }
	if err := useStore(func(string) string { return "" }); err != refused || store.OpenStore != o {
		t.Errorf("picked: %v, opener %v", err, store.OpenStore)
	}
}
