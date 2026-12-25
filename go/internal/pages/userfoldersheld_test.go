package pages

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"zonewiki/internal/access/accesstest"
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
	accesstest.Users(t, cn.Access, "bob", "carol")
	storetest.GitOn(t, cn.Store, "~/bob/home", "~/carol/home") // each a repository: a store; carol's empty
	accesstest.WritePages(t, cn.Access, layouttest.Own("bob", "diary"))
	held, unread, err := cn.UserFoldersHeld(context.Background())
	if want := map[string]bool{"bob": true}; err != nil || len(unread) > 0 || !reflect.DeepEqual(held, want) {
		t.Errorf("held: %v, unread %v, %v; want %v", held, unread, err, want)
	}
}

// A store that couldn't be opened is its user's unread or an error, never "none held".
// Not parallel: storetest.OpenerInUse() is the process's.
func TestUserFoldersHeldOnAStoreNotOpenedIsAnError(t *testing.T) {
	cn := testPages(t, map[string]string{"main/notes": "# Notes\n"})
	accesstest.Users(t, cn.Access, "bob")
	storetest.GitOn(t, cn.Store, "~/bob/home")
	accesstest.WritePages(t, cn.Access, layouttest.Own("bob", "diary"))
	before := storetest.OpenerInUse()
	storetest.UseStore(&store.Opener{Open: func(string, storage.NameRules, bool) (storage.Store, error) {
		return nil, errors.New("no database")
	}})
	t.Cleanup(func() { storetest.UseStore(before) })
	cn.Cfg.Data += string(filepath.Separator) // the same folder by another name: its stores opened again, refused
	if held, unread, err := cn.UserFoldersHeld(context.Background()); err == nil && (len(held) > 0 || !unread["bob"]) {
		t.Errorf("held %v, unread %v and no error on a store not opened", held, unread)
	}
}

// bob's home closed, a file at its place: whether he has anything can't be
// told, of him alone.
func TestAClosedHomeIsUnreadOfItsUserAlone(t *testing.T) {
	storeOnDiskOnly(t, "a file at a store's place")
	cn := testPages(t, map[string]string{"main/notes": "# Notes\n"})
	accesstest.Users(t, cn.Access, "alice", "bob", "carol")
	storetest.GitOn(t, cn.Store, "~/alice/home", "~/bob/home", "~/carol/home")
	accesstest.WritePages(t, cn.Access, layouttest.Own("alice", "diary"))
	storetest.Unmade(t, cn.Store, "~/bob/home")
	if err := errors.Join(os.MkdirAll(filepath.Join(cn.Cfg.Data, "~", "bob"), 0o777),
		os.WriteFile(filepath.Join(cn.Cfg.Data, "~", "bob", "home"), nil, 0o666)); err != nil {
		t.Fatal(err)
	}
	storetest.ReadAgain(cn.Store)
	held, unread, err := cn.UserFoldersHeld(context.Background())
	if err != nil || !reflect.DeepEqual(held, map[string]bool{"alice": true}) || !reflect.DeepEqual(unread, map[string]bool{"bob": true}) {
		t.Errorf("held %v, unread %v, %v; want alice's held and bob's unread", held, unread, err)
	}
}
