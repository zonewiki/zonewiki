package access

import (
	"errors"
	"os"
	"testing"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"
)

// Who reads a store whole, whatever the host says of clones: who finds its
// place, sees its tasks and has an account. Anyone else, and any key that
// is no place's store, not; in a wiki kept in another store, no one.
func TestReadsStoreIsWhoSeesItsPagesAndTasks(t *testing.T) {
	ac := cloneJudgeAccess(t)
	ac.Settings().Clone = false
	alice := AsUser("alice")
	for _, c := range []struct {
		who  string
		user Asker
		key  storage.StoreKey
		want bool
	}{
		{"a user of main", AsUser("bob"), "main", true},
		{"a viewer of main", AsUser("vera"), "main", true},
		{"an owner", alice, "dev", true},
		{"a reader", AsUser("frank"), "dev", true},
		{"the user's own", alice, "~/alice/home", true},
		{"the user's private space", alice, "~/alice/journal", true},
		{"a connection with the space", alice.WithSpaces([]string{"dev"}), "dev", true},
		{"an admin outside", AsUser("dana"), "dev", false},
		{"another's own", AsUser("bob"), "~/alice/home", false},
		{"another's private space", AsUser("dana"), "~/alice/journal", false},
		{"a visitor", AsUser(store.Visitor), "main", false},
		{"a member of an ended space", alice, "garden", false},
		{"a broken space file", alice, "broken", false},
		{"a connection without the space", alice.WithSpaces([]string{"main"}), "dev", false},
		{"a connection without private", Asker{Name: "alice", NoPrivate: true}, "~/alice/home", false},
		{"a disabled user at main", AsUser("carol"), "main", false},
		{"a disabled user's own", AsUser("carol"), "~/carol/home", false},
		{"no user", AsUser("stranger"), "main", false},
		{"Zonewiki itself", Asker{}, "main", false},
		{"no key", alice, "", false},
		{"a key in another case", alice, "Dev", false},
		{"no one's key", alice, "~/ghost/home", false},
	} {
		if got := ac.PastSeer(c.user).ReadsStore(c.key); got != (c.want && !storetest.KeptWhole()) {
			t.Errorf("%s at %q: %v, want %v", c.who, c.key, got, c.want)
		}
	}
}

// Once the settings change, what a reader reads whole is asked anew: a user
// removed, a private space's file gone, main narrowed (who reads its guide
// alone isn't in it), no settings.
func TestReadsStoreFollowsTheSettings(t *testing.T) {
	ac := cloneJudgeAccess(t)
	reads := func(user string, key storage.StoreKey, want bool, when string) {
		t.Helper()
		if got := ac.PastSeer(AsUser(user)).ReadsStore(key); got != (want && !storetest.KeptWhole()) {
			t.Errorf("%s: %s at %q: %v, want %v", when, user, key, got, want)
		}
	}
	mustDo(t, os.Remove(ac.StatePath(people.SpaceFilesDir, "~alice/journal")))
	ac.TakeSpacesNow()
	reads("alice", "~/alice/journal", false, "its file gone")
	writeSpace(t, ac, place.MainSpaceFile, "members = alice, frank:owns\n")
	reads("alice", "main", true, "main narrowed")
	reads("bob", "main", false, "main narrowed")
	reads("dana", "main", false, "main narrowed")
	delete(ac.Settings().Users, "bob")
	reads("bob", "main", false, "removed")
	reads("bob", "dev", false, "removed")
	if ac.PastSeer(Asker{Name: "alice", Under: (*people.Settings)(nil)}).ReadsStore("main") {
		t.Error("under no settings, alice reads main whole")
	}
}

// A wiki kept in another store has no store anyone reads whole, nor is the
// wiki's whole folder ("") or one of no space such a store. Not parallel: the opener is the process's.
func TestReadsStoreOnlyWithARepositoryPerSpace(t *testing.T) {
	ac := cloneJudgeAccess(t)
	before := storetest.OpenerInUse()
	t.Cleanup(func() { storetest.UseStore(before) })
	storetest.UseStore(&store.Opener{Open: func(string, storage.NameRules, bool) (storage.Store, error) {
		return nil, errors.New("not opened")
	}})
	if ac.PastSeer(AsUser("alice")).ReadsStore("dev") {
		t.Error("kept in another store, alice reads dev whole")
	}
	storetest.UseStore(before)
	for _, key := range []storage.StoreKey{"", "spaces/dev", "Dev"} {
		if ac.PastSeer(AsUser("alice")).ReadsStore(key) {
			t.Errorf("no space's store, alice reads %q whole", key)
		}
	}
}
