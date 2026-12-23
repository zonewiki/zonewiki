package pages

import (
	"context"
	"errors"
	"path/filepath"
	"reflect"
	"testing"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"
)

// The users' folders held are those with a page or a file below; an empty
// one is none.
func TestUserFoldersHeldAreThoseWithSomethingIn(t *testing.T) {
	t.Parallel()
	cn := testPages(t, map[string]string{"main/notes": "# Notes\n"})
	withUsers(t, cn, "bob", "carol")
	storetest.GitOn(t, cn.Store, "~/bob/home", "~/carol/home") // each a repository: a store; carol's empty
	writePages(t, cn, layouttest.Own("bob", "diary"))
	held, err := cn.UserFoldersHeld(context.Background())
	if want := map[string]bool{layouttest.Own("bob"): true}; err != nil || !reflect.DeepEqual(held, want) {
		t.Errorf("held: %v, %v; want %v", held, err, want)
	}
}

// A store that couldn't be opened answers its error, never "none held".
// Not parallel: storetest.OpenerInUse() is the process's.
func TestUserFoldersHeldOnAStoreNotOpenedIsAnError(t *testing.T) {
	cn := testPages(t, map[string]string{"main/notes": "# Notes\n"})
	withUsers(t, cn, "bob")
	storetest.GitOn(t, cn.Store, "~/bob/home")
	writePages(t, cn, layouttest.Own("bob", "diary"))
	before := storetest.OpenerInUse()
	storetest.UseStore(&store.Opener{Open: func(string, storage.NameRules, bool) (storage.Store, error) {
		return nil, errors.New("no database")
	}})
	t.Cleanup(func() { storetest.UseStore(before) })
	cn.Cfg.Data += string(filepath.Separator) // the same folder by another name: its stores opened again, refused
	if held, err := cn.UserFoldersHeld(context.Background()); err == nil {
		t.Errorf("held %v and no error on a store not opened", held)
	}
}
