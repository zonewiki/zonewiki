package access

// What access asks of a wiki kept whole in one store (SQLite): the
// folders an asker sees, the strays and the store an owner's task files
// lie in, told by the database, where no store has a folder on disk.

import (
	"errors"
	"path/filepath"
	"slices"
	"testing"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/taskmodel"
)

// seenStoresWiki: a SQLite wiki of alice, in dev, with a private space
// journal and her spaces gone (ended), kept (ended by Make private) and
// old (archived), and bob, in no space but main: a page in each of their
// places, in attic and ~/alice/trips (no space's file), in ghost's folder
// (no user's), and, by hand, in folders spelled as no space's is. Skipped
// in the build without the tag sqlitestore.
func seenStoresWiki(t *testing.T) *Access {
	t.Helper()
	if store.OpenerInUse() == nil {
		t.Skip("the SQLite store is in the build with the tag sqlitestore alone")
	}
	ac := testAccess(t, map[string]string{"main/a": "# A\n", "main/notes/b": "# B\n", "dev/a": "# A\n", "attic/a": "# A\n",
		"gone/a": "# A\n", "kept/a": "# A\n", "old/a": "# A\n",
		"~/alice/home/a": "# A\n", "~/alice/journal/a": "# A\n", "~/alice/trips/a": "# A\n", "~/bob/home/a": "# A\n", "~/ghost/home/a": "# A\n"})
	withGroups(t, ac, nil, "alice:dev", "bob")
	writeSpace(t, ac, "~alice/journal", "title = Journal\n")
	writeSpace(t, ac, "gone", "members = alice:owns\nended = yes\n")
	writeSpace(t, ac, "kept", "members = alice:owns\nended = private\n")
	writeSpace(t, ac, "old", "members = alice:owns\narchived = yes\n")
	for _, rel := range []string{"Dev/x.md", "~/Alice/home/x.md", "loose.md"} {
		writeTestPage(t, ac, rel)
	}
	return ac
}

// seenStoresUnopened: the store can't be opened from now on: ac's wiki in
// another folder, its opener failing.
func seenStoresUnopened(t *testing.T, ac *Access) {
	t.Helper()
	before := store.OpenerInUse()
	store.UseStore(&store.Opener{Caps: before.Caps, Open: func(string, storage.NameRules, bool) (storage.Store, error) {
		return nil, errors.New("can't be opened")
	}})
	t.Cleanup(func() { store.UseStore(before) })
	ac.Cfg.Data = t.TempDir()
}

// The folders an asker sees are the database's, those of the places they
// see and no other: never a space's they are not in, another user's, one
// of no space or no user, nor one spelled otherwise. The scope a grep and
// a tag's rename read is those alone.
func TestSQLiteSeenFoldersAreThoseOfTheAskersPlaces(t *testing.T) {
	ac := seenStoresWiki(t)
	mainOnly := AsUser("alice").WithSpaces([]string{"main"})
	mainOnly.NoPrivate = true
	for _, c := range []struct {
		who  string
		user Asker
		want []string
	}{
		{"alice", AsUser("alice"), []string{"dev", "gone", "kept", "main", "old", "~/alice/home", "~/alice/journal"}},
		{"bob", AsUser("bob"), []string{"main", "~/bob/home"}},
		{"alice for main", mainOnly, []string{"main"}},
		{"a visitor", AsUser(store.Visitor), []string{"main"}},
		{"ghost, no user", AsUser("ghost"), []string{"main"}},
	} {
		got, err := ac.SeenFolders(c.user)
		slices.Sort(got)
		if err != nil || !slices.Equal(got, c.want) {
			t.Errorf("%s sees %q, %v; want %q", c.who, got, err, c.want)
		}
		in, err := ac.SeenScope(c.user)
		if err != nil {
			t.Fatal(err)
		}
		for _, top := range []string{"main", "dev", "gone", "kept", "old", "attic", "Dev", "~/alice/home", "~/alice/journal", "~/alice/trips", "~/Alice/home", "~/bob/home", "~/ghost/home"} {
			if in.Covers(top+"/a") != slices.Contains(c.want, top) {
				t.Errorf("%s: %s/a covered: %v", c.who, top, !slices.Contains(c.want, top))
			}
		}
		if in.Covers("loose") {
			t.Errorf("%s: loose, at the top, in no space, is covered", c.who)
		}
	}
}

// A database that can't be listed is the error, never no folder (the grep
// would answer no hits, the tag's rename no page).
func TestSQLiteSeenFoldersUnlistedIsAnError(t *testing.T) {
	ac := seenStoresWiki(t)
	seenStoresUnopened(t, ac)
	if got, err := ac.SeenFolders(AsUser("alice")); err == nil {
		t.Errorf("SeenFolders: %q, no error", got)
	}
	if in, err := ac.SeenScope(AsUser("alice")); err == nil || !in.Empty() {
		t.Errorf("SeenScope: %v, %v", in, err)
	}
}

// The strays are the database's: a made space's folder with no space's
// file, a folder in ~ of no user, one spelled as no user's is (~/Alice)
// too, which on disk the scan of the folders logs; never a user's private space, with its
// file or without (~/alice/trips). A database that can't be listed is the
// error, never none stray.
func TestSQLiteStraysAreTheDatabases(t *testing.T) {
	ac := seenStoresWiki(t)
	if got, err := ac.StraySpaces(); err != nil || !slices.Equal(got, []string{"attic"}) {
		t.Errorf("StraySpaces = %q, %v; want attic", got, err)
	}
	if got, err := ac.StrayPrivate(); err != nil || !slices.Equal(got, []string{"~/Alice", "~/ghost"}) {
		t.Errorf("StrayPrivate = %q, %v; want ~/Alice and ~/ghost", got, err)
	}
	seenStoresUnopened(t, ac)
	if got, err := ac.StraySpaces(); err == nil {
		t.Errorf("StraySpaces: %q, no error", got)
	}
	if got, err := ac.StrayPrivate(); err == nil {
		t.Errorf("StrayPrivate: %q, no error", got)
	}
}

// Every owner's task files lie in the one store the history is kept in,
// so a start that has that store to check finds its owners.
func TestSQLiteTaskFilesLieInTheOneStore(t *testing.T) {
	ac := seenStoresWiki(t)
	keys := ac.HistoryKeys()
	for _, o := range []Owner{taskmodel.SharedOwner(), taskmodel.SpaceOwner("dev"), taskmodel.UserOwner("alice"), taskmodel.PrivateSpaceOwner("alice", "journal")} {
		key, err := ac.TaskFiles.OwnerStore(o)
		if err != nil || !slices.Contains(keys, key) {
			t.Errorf("the store of %s's task files (%s): %q, %v; want one of %q", o, filepath.Base(ac.TaskFiles.Dir(o)), key, err, keys)
		}
	}
}
