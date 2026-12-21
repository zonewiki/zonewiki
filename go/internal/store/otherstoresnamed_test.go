package store

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"zonewiki/internal/history"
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

// landReplacedSubject: the message of main's last commit after st lands
// l in it, and what the log said.
func landReplacedSubject(t *testing.T, st *Store, main *repo, l Landing) (message, logged string) {
	t.Helper()
	var err error
	logged = openStoreStderr(t, func() { _, err = st.LandWrites(t.Context(), l) })
	if err != nil {
		t.Fatalf("%q: %v", l.Message, err)
	}
	return strings.TrimSpace(main.RunGit("log", "-1", "--format=%B").Stdout), logged
}

// On a wiki of several stores not split by a test (as production's will
// be), a summary naming another store's page lands with the name
// replaced as the read side shows it to who sees main alone (a rel,
// "~/u/x", "%7E/u/x"), and the log says what was replaced.
func TestLandReplacesOtherStorePath(t *testing.T) {
	st, main, _, _ := routedStore(t)
	for _, c := range []struct{ message, want string }{
		{"Edit main/a: as dev/x", "Edit main/a: as a group's page"},
		{"Edit main/a: from ~/alice/home/salary", "Edit main/a: from a private page"},
		{"Edit main/a: from %7E/alice/home/salary", "Edit main/a: from a private page"},
	} {
		got, logged := landReplacedSubject(t, st, main, Landing{User: "alice", Message: c.message, Writes: []storage.Write{routedText("main/a.md", c.message)}})
		if got != c.want {
			t.Errorf("%q landed as %q, want %q", c.message, got, c.want)
		}
		if !strings.Contains(logged, `commit in the store "main": another store's words replaced, the first`) {
			t.Errorf("%q: logged %q", c.message, logged)
		}
	}
}

// The Source trailer an assistant's write carries lands with another
// store's page in it replaced too, a URL of one hidden whole, so the
// history's mark reads it so (CommitMarkOfMessage).
func TestLandReplacesSourceTrailer(t *testing.T) {
	st, main, _, _ := routedStore(t)
	message := "Edit main/a" + history.CommitTrailers("claude", "https://zone.example/dev/plan")
	got, _ := landReplacedSubject(t, st, main, Landing{User: "alice", Message: message, Writes: []storage.Write{routedText("main/a.md", "a\n")}})
	if source := history.CommitMarkOfMessage(got).Source; source != "https://a group's page" {
		t.Errorf("Source %q in %q", source, got)
	}
}

// A message naming main's own pages, one read from within too
// ("main/dev/x"), and a URL naming no store lands as written, nothing
// logged.
func TestLandKeepsOwnStoreNames(t *testing.T) {
	st, main, _, _ := routedStore(t)
	for _, message := range []string{"Edit main/a", "Edit main/dev/x", "Edit main/a from https://en.wikipedia.org/wiki/x"} {
		got, logged := landReplacedSubject(t, st, main, Landing{User: "alice", Message: message, Writes: []storage.Write{routedText("main/a.md", message)}})
		if got != message || logged != "" {
			t.Errorf("%q landed as %q, logged %q", message, got, logged)
		}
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
