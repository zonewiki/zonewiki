package main

import (
	"errors"
	"testing"
	"zonewiki/internal/store"
)

// The store the build picks (pickStore) is the wiki's (store.UseStore),
// and its error stops the start; without pickStore (Zonewiki's own
// build) the git store stays.
func TestUseStoreHandsThePickedStoreToTheWiki(t *testing.T) {
	old := pickStore
	t.Cleanup(func() { pickStore = old; store.UseStore(nil) })
	pickStore = nil
	if err := useStore(nil); err != nil || store.OpenerInUse() != nil {
		t.Errorf("no pickStore: %v, opener %v", err, store.OpenerInUse())
	}
	o, refused := &store.Opener{}, errors.New("refused")
	pickStore = func(func(string) string) (*store.Opener, error) { return o, refused }
	if err := useStore(func(string) string { return "" }); err != refused || store.OpenerInUse() != o {
		t.Errorf("picked: %v, opener %v", err, store.OpenerInUse())
	}
}
