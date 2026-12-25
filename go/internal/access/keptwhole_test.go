package access

// What access decides by whether one store keeps the wiki whole
// (store.Store.KeptWhole), held on git and on SQLite: a caller that asked
// the question the wrong way round is red on both.

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"testing"
	"zonewiki/internal/people"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"
)

// A space's history is cloned, and read whole, by who reads the space
// where git keeps a repository of it; where one store keeps every space
// (SQLite) nobody clones or reads whole any store, its one ("") too,
// though the settings name the space and its key were listed.
func TestAStoreIsClonedAndReadWholeOnGitAloneOnSQLiteToo(t *testing.T) {
	ac := cloneSpacesAccess(t)
	git := !storetest.KeptWhole()
	for _, c := range []struct {
		who  string
		user Asker
		key  storage.StoreKey
		want bool // on git
	}{
		{"a member", AsUser("alice"), "dev", true},
		{"a user of main", AsUser("alice"), "main", true},
		{"the user's own", AsUser("alice"), "~/alice/home", true},
		{"an admin outside", AsUser("dana"), "dev", false},
		{"a visitor", AsUser(store.Visitor), "main", false},
		{"the whole wiki", AsUser("alice"), "", false},
	} {
		if got := ac.clonesStore(c.user, c.key).Verdict == Clones; got != (c.want && git) {
			t.Errorf("%s clones %q: %v, want %v", c.who, c.key, got, c.want && git)
		}
		if got := ac.PastSeer(c.user).ReadsStore(c.key); got != (c.want && git) {
			t.Errorf("%s reads %q whole: %v, want %v", c.who, c.key, got, c.want && git)
		}
	}
}

// The folders of a wiki's parts and those an asker sees are, on git, its
// stores': a space whose store isn't made yet has none. Where one store
// keeps every space they are the places the settings name, a page there or
// not. In both, a space the asker isn't in is never among those they see.
func TestTheFoldersOfASpaceWithNoStoreYetOnSQLiteToo(t *testing.T) {
	ac := spacesWiki(t)
	accessByHand(t, ac, "garden/a.md", ptr("# A\n"))
	writeSpace(t, ac, "garden", "members = bob:owns\n")
	writeSpaceFile(t, ac, "yard", "members = alice:owns\n")
	storetest.Unmade(t, ac.Store, "yard")
	whole := storetest.KeptWhole()
	parts, err := ac.EveryPart()
	if err != nil || slices.Contains(parts, "yard") != whole || !slices.Contains(parts, "garden") {
		t.Errorf("the parts: %q, %v; want garden, and yard: %v", parts, err, whole)
	}
	seen, err := ac.SeenFolders(AsUser("alice"))
	if err != nil || slices.Contains(seen, "yard") != whole || slices.Contains(seen, "garden") || !slices.Contains(seen, "main") {
		t.Errorf("alice sees: %q, %v; want main, not garden, and yard: %v", seen, err, whole)
	}
}

// A git wiki whose table of stores refuses (its folder taken, not scanned
// yet) names its stores as the one "", as a wiki kept whole does, but is
// none: nothing is cloned, the parts and the seen folders are errors,
// never those the settings name, and a URL is hidden as any word is.
func TestAGitWikiWhoseStoresCantBeToldIsNotWhole(t *testing.T) {
	ac := cloneJudgeAccess(t)
	mustDo(t, os.WriteFile(filepath.Join(ac.Cfg.Data, store.FormatFileName), []byte(strconv.Itoa(store.ReposFormat)+"\n"), 0o666))
	mustDo(t, ac.TakeFolder(ac.Cfg))
	if keys := ac.HistoryKeys(); !slices.Equal(keys, []storage.StoreKey{""}) {
		t.Fatalf("the stores of a table that refuses: %q, want the one \"\"", keys)
	}
	if ac.KeptWhole() {
		t.Error("the wiki reads as kept whole")
	}
	alice := AsUser("alice")
	for _, key := range []storage.StoreKey{"", "main", "dev"} {
		if got := ac.clonesStore(alice, key); got.Verdict == Clones {
			t.Errorf("%q is cloned", key)
		}
	}
	if parts, err := ac.EveryPart(); err == nil {
		t.Errorf("the parts: %q, no error", parts)
	}
	if seen, err := ac.SeenFolders(alice); err == nil {
		t.Errorf("alice sees %q, no error", seen)
	}
	if url := "https://en.example.org/wiki/Foo"; ac.HideSourceNames(alice, url) == url {
		t.Error("a URL is shown, though which of its words are a store's can't be told")
	}
}

// The parts of a wiki kept whole, as its settings name them: an error
// where the spaces' files, or one user's private spaces', can't be listed,
// never the parts that could be.
func TestThePartsTheSettingsNameAreAllOrAnError(t *testing.T) {
	t.Parallel()
	users := map[string]*people.User{"bob": {Name: "bob"}}
	parts := func(dir string, users map[string]*people.User) ([]string, error) {
		s := &people.Settings{Users: users}
		return settingsParts(s.WithSpaceBook(people.LoadSpaceBook(dir, nil)))
	}
	dir := t.TempDir()
	mustDo(t, os.WriteFile(filepath.Join(dir, "garden"), []byte("members = bob:owns\n"), 0o600))
	if got, err := parts(dir, users); err != nil || !slices.Equal(got, []string{"garden", "main", "~/bob/home"}) {
		t.Errorf("all read: %q, %v", got, err)
	}
	// No users: bob's private spaces, unlisted too, would hide a missing refusal.
	if got, err := parts(filepath.Join(dir, "garden"), nil); err == nil {
		t.Errorf("the spaces' files not listed: %q, no error", got)
	}
	mustDo(t, os.Symlink(filepath.Join(dir, "away"), filepath.Join(dir, "~bob")))
	if got, err := parts(dir, users); err == nil {
		t.Errorf("bob's private spaces not listed: %q, no error", got)
	}
}
