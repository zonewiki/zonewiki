package store

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"zonewiki/internal/history"
	"zonewiki/internal/people"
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
// landHideStore: a wiki of several stores as production's (firstWriteStore:
// dev, plans and alice's journal listed, the users alice and carol), plans
// made by a first write; dev and the journal listed, not made.
func landHideStore(t *testing.T) *Store {
	t.Helper()
	st := firstWriteStore(t, true)
	if _, err := firstWriteLand(t, st, "plans/p.md", "# p\n"); err != nil {
		t.Fatal(err)
	}
	return st
}

// landHideSubject: l landed (LandWrites) in plans of st, the message of
// plans' last commit and the log meanwhile.
func landHideSubject(t *testing.T, st *Store, l Landing) (message, logged string) {
	t.Helper()
	var err error
	logged = openStoreStderr(t, func() { _, err = st.LandWrites(t.Context(), l) })
	if err != nil {
		t.Fatalf("%q: %v", l.Message, err)
	}
	return firstWriteGit(t, st, "plans", "log", "-1", "--format=%B"), logged
}

// On a wiki of several stores not split by a test (as production's will
// be), a summary naming a page of a place the settings name other than
// plans lands with the name replaced as the read side shows it to who
// sees plans alone: a rel of a space made or not yet (dev), "~/u/x" of a
// private space or a user's folder, "%7E/u/x", a path read cleaned
// ("plans/../dev/x"), one inside plans' own ("plans/notes/~/alice/…"),
// a user's folder alone ("~/carol"), a URL of a space not made yet. The
// log names the store, not the words.
func TestLandReplacesOtherStorePath(t *testing.T) {
	st := landHideStore(t)
	for _, c := range []struct{ message, want, store string }{
		{"Edit plans/a: as dev/x", "Edit plans/a: as a group's page", "dev"},
		{"Edit plans/a: from ~/alice/journal/salary", "Edit plans/a: from a private page", "~/alice/journal"},
		{"Edit plans/a: from ~/alice/home/salary", "Edit plans/a: from a private page", "~/alice"},
		{"Edit plans/a: from %7E/alice/journal/salary", "Edit plans/a: from a private page", "~/alice/journal"},
		{"Edit plans/a: see plans/../dev/salary", "Edit plans/a: see a group's page", "dev"},
		{"Edit plans/a: see plans/notes/~/alice/journal/salary", "Edit plans/a: see a group's page", "~/alice/journal"},
		{"Edit plans/a: ask ~/carol", "Edit plans/a: ask a private page", "~/carol"},
		{"Edit plans/a: see https://zone.example/dev/salary", "Edit plans/a: see https://a group's page", "dev"},
	} {
		got, logged := landHideSubject(t, st, Landing{User: "alice", Message: c.message, Writes: []storage.Write{routedText("plans/a.md", c.message)}})
		if got != c.want {
			t.Errorf("%q landed as %q, want %q", c.message, got, c.want)
		}
		if !strings.Contains(logged, fmt.Sprintf(`commit in the store "plans": a path of %q replaced`, c.store)) ||
			strings.Contains(logged, "salary") {
			t.Errorf("%q: logged %q", c.message, logged)
		}
	}
}

// A file the commit itself writes, moves from or commits from disk is
// plans' own, though its folder is called as another space is: its name
// hides, the words after it land. The same words in a commit without
// that file land up to the name, and so does an odd name of dev's page,
// whose trailer leaves the next one whole.
func TestLandOddNamesAndItsOwnFiles(t *testing.T) {
	st := landHideStore(t)
	disk := firstWriteFile(t, st, "plans/dev/disk.md", "# disk\n")
	co := "\nCo-authored-by: Carl <carl@example.com>"
	for _, c := range []struct {
		l    Landing
		want string
	}{
		{Landing{Message: "Edit plans/dev/x: fixed (a)", Writes: []storage.Write{routedText("plans/dev/x.md", "x\n")}}, "Edit a group's page: fixed (a)"},
		{Landing{Message: "Edit plans/dev/x: fixed (a)", Writes: []storage.Write{routedText("plans/a.md", "a\n")}}, "Edit a group's page"},
		{Landing{Message: "Rename plans/dev/x (3 links)", Writes: []storage.Write{{Rel: "plans/y.md", From: "plans/dev/x.md"}}}, "Rename a group's page (3 links)"},
		{Landing{Message: "Add plans/dev/disk: by hand", Paths: []string{disk}}, "Add a group's page: by hand"},
		{Landing{Message: "Edit plans/a: from dev/Plan (wombat) (MCP)\n\nSource: dev/Big plan (wombat)" + co,
			Writes: []storage.Write{routedText("plans/a.md", "b\n")}}, "Edit plans/a: from a group's page\n\nSource: a group's page" + co},
	} {
		c.l.User = "alice"
		if _, err := st.Land(c.l); err != nil {
			t.Fatalf("%q: %v", c.l.Message, err)
		}
		if got := firstWriteGit(t, st, "plans", "log", "-1", "--format=%B"); strings.TrimSpace(got) != c.want {
			t.Errorf("%q landed as %q, want %q", c.l.Message, got, c.want)
		}
	}
}

// The Source trailer an assistant's write carries lands with another
// space's page in it replaced too, a URL of one hidden whole, so the
// history's mark reads it so (CommitMarkOfMessage).
func TestLandReplacesSourceTrailer(t *testing.T) {
	st := landHideStore(t)
	message := "Edit plans/a" + history.CommitTrailers("claude", "https://zone.example/dev/plan")
	got, _ := landHideSubject(t, st, Landing{User: "alice", Message: message, Writes: []storage.Write{routedText("plans/a.md", "a\n")}})
	if source := history.CommitMarkOfMessage(got).Source; source != "https://a group's page" {
		t.Errorf("Source %q in %q", source, got)
	}
}

// A message naming plans' own pages, a URL naming no place, words of no
// space or user the settings name ("client/server", "and/or", "ops/plan",
// "~/ghost") and trailers holding no such path (an Assistant's
// "claude/web", a Co-authored-by) land as written, nothing logged.
func TestLandKeepsWordsOfNoPlace(t *testing.T) {
	st := landHideStore(t)
	for _, message := range []string{
		"Edit plans/a", "Edit plans/ops/x", "Edit plans/a from https://en.wikipedia.org/wiki/x",
		"Fix client/server bug and/or TCP/IP", "Edit ops/plan, ask ~/ghost",
		"Edit plans/a\n\nAssistant: claude/web\nCo-authored-by: Bob <bob@example.com>",
	} {
		got, logged := landHideSubject(t, st, Landing{User: "alice", Message: message, Writes: []storage.Write{routedText("plans/a.md", message)}})
		if got != message || logged != "" {
			t.Errorf("%q landed as %q, logged %q", message, got, logged)
		}
	}
}

// A commit of files on disk (landPaths) lands its message replaced as
// LandWrites does.
func TestLandPathsReplacesOtherStorePath(t *testing.T) {
	st := landHideStore(t)
	q := firstWriteFile(t, st, "plans/q.md", "# q\n")
	if _, err := st.Land(Landing{User: "alice", Message: "Add q from ~/alice/journal/salary", Paths: []string{q}}); err != nil {
		t.Fatal(err)
	}
	if got := firstWriteGit(t, st, "plans", "log", "-1", "--format=%B"); got != "Add q from a private page" {
		t.Errorf("landed as %q", got)
	}
}

// Where the settings can't tell the places (no spaces' files read, or
// their folder a link that leads nowhere), a message naming another
// store's path is refused, nothing landed, never landed raw; one naming
// plans' own alone lands.
func TestLandRefusesHidingWithoutSettings(t *testing.T) {
	for name, untold := range map[string]func(t *testing.T, st *Store) *Settings{
		"no spaces' files read": func(_ *testing.T, st *Store) *Settings { return st.Settings().WithSpaceBook(nil) },
		"their folder's disk not mounted": func(t *testing.T, st *Store) *Settings {
			away := filepath.Join(t.TempDir(), "spaces")
			if err := os.Symlink(away+"-gone", away); err != nil {
				t.Fatal(err)
			}
			return st.Settings().WithSpaceBook(people.LoadSpaceBook(away, nil))
		},
	} {
		t.Run(name, func(t *testing.T) {
			st := landHideStore(t)
			head := firstWriteGit(t, st, "plans", "rev-parse", "HEAD")
			st.Current.Store(untold(t, st))
			_, err := st.LandWrites(t.Context(), Landing{User: "alice", Message: "Edit plans/a from dev/x", Writes: []storage.Write{routedText("plans/a.md", "a\n")}})
			if err == nil || !strings.Contains(err.Error(), "can't be told") || strings.Contains(err.Error(), "dev/x") {
				t.Errorf("err %v, want the places can't be told, not the message", err)
			}
			if got := firstWriteGit(t, st, "plans", "rev-parse", "HEAD"); got != head {
				t.Errorf("HEAD %q, want %q", got, head)
			}
			if _, err := st.LandWrites(t.Context(), Landing{User: "alice", Message: "Edit plans/a", Writes: []storage.Write{routedText("plans/a.md", "a\n")}}); err != nil {
				t.Error(err)
			}
		})
	}
}

// Under one store the rule reads nothing: a message naming any space's
// path lands as before, nothing logged.
func TestLandWritesOneStoreNamesAnything(t *testing.T) {
	st := gitUnstartedRepo(t)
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
