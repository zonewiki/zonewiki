package store

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"zonewiki/internal/place"
	"zonewiki/internal/storage"
)

// otherStoresNamedSplit: routedStore's main and dev, split as a test
// splits a wiki (SplitStores): another store's name refused.
func otherStoresNamedSplit(t *testing.T) (st *Store, main, dev *repo) {
	t.Helper()
	st, main, dev, _ = routedStore(t)
	st.SplitStores(place.SpaceStores, []storage.StoreKey{"main", "dev"})
	st.OpenPages(storage.NameRules{Page: func(string) bool { return true }, File: func(string) bool { return true }})
	return st, main, dev
}

// On a wiki a test split, a landing in main whose message names a rel of
// dev or of alice's home is refused, nothing written in either store,
// also one of files on disk (landPaths); main's own names, one read
// from within too ("main/dev/x"), land.
func TestLandWritesRefusesOtherStoresNameInTests(t *testing.T) {
	st, main, dev := otherStoresNamedSplit(t)
	loose := filepath.Join(main.dir(), "loose.md")
	if err := os.WriteFile(loose, []byte("by hand\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	befores := []string{routedRepoState(t, main), routedRepoState(t, dev)}
	writes := []storage.Write{routedText("main/a.md", "a\n")}
	for _, l := range []Landing{
		{User: "alice", Message: "Edit dev/x", Writes: writes},
		{User: "alice", Message: "Edit main/a\n\nfrom ~/alice/home/x", Writes: writes},
		{User: "alice", Message: "Add main/loose then dev/x", Paths: []string{loose}},
	} {
		if _, err := st.LandWrites(t.Context(), l); err == nil || !strings.Contains(err.Error(), "another store's name, nothing written") {
			t.Errorf("%q: %v, want refused", l.Message, err)
		}
	}
	for i, r := range []*repo{main, dev} {
		if after := routedRepoState(t, r); after != befores[i] {
			t.Errorf("%s changed:\n%s\nwas\n%s", r.key, after, befores[i])
		}
	}
	for _, l := range []Landing{
		{User: "alice", Message: "Edit main/a", Writes: writes},
		{User: "alice", Message: "Edit main/dev/x", Writes: []storage.Write{routedText("main/dev/x.md", "x\n")}},
		{User: "alice", Message: "Add main/loose", Paths: []string{loose}},
	} {
		if _, err := st.LandWrites(t.Context(), l); err != nil {
			t.Errorf("%q: %v, want landed", l.Message, err)
		}
	}
	if log := main.RunGit("log", "--format=%s").Stdout; !strings.Contains(log, "Edit main/dev/x") || !strings.Contains(log, "Add main/loose") {
		t.Errorf("main's log:\n%s", log)
	}
}

// On a wiki of several stores not split by a test (as production's will
// be), a message naming another store's rel lands and the log says so.
func TestLandWritesOtherStoresNameLoggedInProduction(t *testing.T) {
	st, main, _, _ := routedStore(t)
	var err error
	logged := openStoreStderr(t, func() {
		_, err = st.LandWrites(t.Context(), Landing{User: "alice", Message: "Edit dev/x", Writes: []storage.Write{routedText("main/a.md", "a\n")}})
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(logged, `names "dev/x", a rel of the store "dev": another store's name, landed`) {
		t.Errorf("logged %q", logged)
	}
	if log := main.RunGit("log", "-1", "--format=%s").Stdout; strings.TrimSpace(log) != "Edit dev/x" {
		t.Errorf("main's last commit %q", log)
	}
}

// Under one store the rule reads nothing: a message naming any space's
// path lands as before, nothing logged.
func TestLandWritesOneStoreNamesAnything(t *testing.T) {
	st := gitStoreRepo(t)
	st.OpenPages(storage.NameRules{Page: func(string) bool { return true }})
	var err error
	logged := openStoreStderr(t, func() {
		_, err = st.LandWrites(t.Context(), Landing{User: "alice", Message: "Edit dev/x and ~/alice/home/y", Writes: []storage.Write{routedText("a.md", "a\n")}})
	})
	if err != nil || logged != "" {
		t.Errorf("%v, logged %q", err, logged)
	}
}

// A sequence whose later part names another store's rel is refused
// whole before its first part lands, on a wiki a test split: neither
// store changed, no intent left.
func TestLandSequenceRefusesOtherStoresNameBeforeAnyPart(t *testing.T) {
	st, main, dev := otherStoresNamedSplit(t)
	befores := []string{routedRepoState(t, main), routedRepoState(t, dev)}
	seq := sequenceSays(SequenceMove)
	seq.Say = func(p SequencePart) string { // dev's gain first, clean; main's loss names dev's
		if p.Loses() {
			return "Move main/index to dev/x"
		}
		return "Move dev/x in"
	}
	_, err := st.LandSequence(t.Context(), Landing{User: "alice", Writes: []storage.Write{
		routedText("dev/x.md", "x\n"), {Rel: "main/index.md"},
	}}, seq)
	if err == nil || !strings.Contains(err.Error(), "another store's name, nothing written") {
		t.Errorf("%v, want refused", err)
	}
	for i, r := range []*repo{main, dev} {
		if after := routedRepoState(t, r); after != befores[i] {
			t.Errorf("%s changed:\n%s\nwas\n%s", r.key, after, befores[i])
		}
	}
	if dirs := sequenceIntentDirs(t, st); len(dirs) != 0 {
		t.Errorf("intents %v, want none", dirs)
	}
}
