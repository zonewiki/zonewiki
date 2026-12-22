package spaces

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/refusal"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"

	"zonewiki/internal/access"
	"zonewiki/internal/settingsfile"
	"zonewiki/internal/shared/sharedtest"
)

// embedListRE: the list= of a page's first embed, as the test reads it back.
var embedListRE = regexp.MustCompile(`\[\[tasks: list=([^\]\s]+)`)

// shownList: the list the embed list=<ref> on page shows alice, "" for none.
func shownList(wk *spacesTestWiki, ref, page string) string {
	l, ok := wk.ListOnPage(ref, page, wk.TaskLists(access.AsUser("alice")))
	if !ok {
		return ""
	}
	return l.Owner.String() + ":" + l.Name
}

// listNamesWiki: a wiki with git, alice and bob, the pages committed.
func listNamesWiki(t *testing.T, pages map[string]string) *spacesTestWiki {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	wk := testSpaces(t, pages)
	spacesWithUsers(t, wk, "alice", "bob")
	var also []storage.StoreKey
	for rel := range pages {
		key, _, _ := place.StoreOf(wk.Layout(), rel)
		also = append(also, storage.StoreKey(key))
	}
	storetest.GitOn(t, wk.Store, also...)
	if store.OpenerInUse() != nil { // testSpaces put them on disk, where SQLite keeps none
		for rel, text := range pages {
			spacesByHand(t, wk, rel+".md", text)
		}
		return wk
	}
	for _, key := range also {
		if r := storetest.GitIn(t, wk.Store, string(key), "status", "--porcelain"); r.Code != 0 || r.Stdout != "" {
			t.Fatalf("the pages aren't committed: %q %s", r.Stdout, r.Stderr)
		}
	}
	return wk
}

// After a Remove the folder's own _tasks/ keeps the space's lists: Only me
// of it again leaves a plain name of one of them plain (it meant the
// space's list before the Remove), even where alice has a personal list
// of the name. A folder with no pages, and one whose pages name no list,
// write no commit.
func TestOnlyMeLeavesTheFoldersOwnListsAndWritesNothingWithoutPages(t *testing.T) {
	t.Parallel()
	wk := listNamesWiki(t, map[string]string{
		layouttest.Private("alice", "journal", "day"): "# Day\n\n[[tasks: list=todo]]\n",
		layouttest.Own("alice", "plain/day"):          "# Day\n\n[[tasks: list=x]]\n",
	})
	ph := sharedtest.HoldPages(t, wk)
	alice := access.AsUser("alice")
	spacesMustList(ph, t, wk, "alice", "todo", true)
	spacesWriteSpace(t, wk, "~alice/journal", "title = Journal\n")
	journalList(t, wk, "todo")
	if err := wk.RemovePrivateSpaceOp(ph, alice, "journal", removeYes(ph, wk, alice, "journal")); err != nil {
		t.Fatal(err)
	}
	head := storetest.HeadSHA(t, wk.Store, "~/alice/journal")
	for _, name := range []string{"journal", "fresh", "plain"} {
		if _, err := wk.MakePrivateSpaceOp(ph, alice, name, ""); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
	}
	if text, _ := spacesPageText(t, wk, layouttest.Private("alice", "journal", "day")); !strings.Contains(text, "[[tasks: list=todo]]") {
		t.Errorf("the space's own todo was rewritten: %s", text)
	}
	if got := shownList(wk, "todo", layouttest.Private("alice", "journal", "day")); got != journalOwner.String()+":todo" {
		t.Errorf("the embed shows %q", got)
	}
	if again := storetest.HeadSHA(t, wk.Store, "~/alice/journal"); again != head {
		t.Error("a commit where nothing changed")
	}
}

// A page or a registry Only me can't read refuses it, naming the file,
// with nothing written: no page, no space's file.
func TestOnlyMeRefusesWhatItCantRead(t *testing.T) {
	spacesOnDiskOnly(t, "a file or folder whose mode keeps it from being read")
	t.Parallel()
	wk := listNamesWiki(t, map[string]string{
		layouttest.Private("alice", "journal", "day"):  "# Day\n\n[[tasks: list=todo]]\n",
		layouttest.Private("alice", "journal", "shut"): "# Shut\n\n[[tasks: list=todo]]\n",
		layouttest.Own("alice", "notes/day"):           "# Day\n\n[[tasks: list=todo]]\n",
	})
	ph := sharedtest.HoldPages(t, wk)
	alice := access.AsUser("alice")
	spacesMustList(ph, t, wk, "alice", "todo", true)
	nothingMade := func(name, page, says string, err error) {
		t.Helper()
		if _, refused := refusal.RefusalOf(err); !refused || !strings.Contains(err.Error(), says) {
			t.Errorf("%s: %v", name, err)
		}
		if text, _ := spacesPageText(t, wk, page); !strings.Contains(text, "[[tasks: list=todo]]") {
			t.Errorf("%s: %s was rewritten", name, page)
		}
		if spacesExists(t, wk, wk.StatePath(people.SpaceFilesDir, "~alice", name)) {
			t.Errorf("%s: its file was written", name)
		}
	}
	shut := filepath.Join(wk.Cfg.Data, layouttest.Private("alice", "journal", "shut.md"))
	if err := os.Chmod(shut, 0); err != nil {
		t.Fatal(err)
	}
	if _, err := spacesReadFile(t, wk, shut); err == nil {
		t.Log("the page is readable here (root): only the registry is tried")
	} else {
		_, err := wk.MakePrivateSpaceOp(ph, alice, "journal", "")
		nothingMade("journal", layouttest.Private("alice", "journal", "day"), "~/alice/journal/shut.md can't be read", err)
	}
	if err := os.Chmod(shut, 0o644); err != nil {
		t.Fatal(err)
	}
	spacesPathByHand(t, wk, filepath.Join(wk.Cfg.Data, layouttest.ListsFile(layouttest.Own("alice"))), "[[[", 0o644)
	_, err := wk.MakePrivateSpaceOp(ph, alice, "notes", "")
	nothingMade("notes", layouttest.Own("alice", "notes/day"), "~/alice/home/_tasks/lists.json can't be read", err)
}

// Only me refuses whatever the space's file would refuse before it
// rewrites a page: a title no space may have, and a file in the way that
// can't be read as one (a folder, a file with a section),
// each with the words writing the file gives, the pages unchanged and no
// commit.
func TestOnlyMeRefusesWhatTheFileWouldBeforeAnyPage(t *testing.T) {
	t.Parallel()
	wk := listNamesWiki(t, map[string]string{layouttest.Private("alice", "journal", "day"): "# Day\n\n[[tasks: list=todo]]\n"})
	ph := sharedtest.HoldPages(t, wk)
	alice, day := access.AsUser("alice"), layouttest.Private("alice", "journal", "day")
	spacesMustList(ph, t, wk, "alice", "todo", true)
	head := storetest.HeadSHA(t, wk.Store, "~/alice/journal")
	unchanged := func(when string, err error) {
		t.Helper()
		if err == nil {
			t.Errorf("%s: made", when)
		}
		if text, _ := spacesPageText(t, wk, day); !strings.Contains(text, "[[tasks: list=todo]]") {
			t.Errorf("%s: the page was rewritten", when)
		}
		if storetest.HeadSHA(t, wk.Store, "~/alice/journal") != head {
			t.Errorf("%s: a commit", when)
		}
	}
	_, err := wk.MakePrivateSpaceOp(ph, alice, "journal", "two\nlines")
	unchanged("a bad title", err)
	file := wk.StatePath(people.SpaceFilesDir, "~alice", "journal")
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		when string
		make func() error
	}{
		{"a folder", func() error { return os.Mkdir(file, 0o700) }},
		{"a bad file", func() error { return os.WriteFile(file, []byte("[section]\nx = y\n"), 0o600) }},
	} {
		when := c.when
		if err := c.make(); err != nil {
			t.Fatal(err)
		}
		want := wk.setPrivateTitle("alice", "journal", "", func(f *settingsfile.File) bool { return false })
		_, err := wk.MakePrivateSpaceOp(ph, alice, "journal", "")
		unchanged(when, err)
		if err == nil || want == nil || err.Error() != want.Error() {
			t.Errorf("%s: %v, not as writing the file says: %v", when, err, want)
		}
		if err := os.Remove(file); err != nil {
			t.Fatal(err)
		}
	}
}

// Only me of a folder takes its pages as they lie, edits a hand made and
// git doesn't have yet among them (one of a page, a page new to it): none
// is written over, and none left out, the space's next commit of what is
// pending taking both.
func TestOnlyMeKeepsAHandEditAfterItsRead(t *testing.T) {
	spacesOnDiskOnly(t, "an edit by hand not yet in the history")
	t.Parallel()
	day, two := layouttest.Private("alice", "journal", "day"), layouttest.Private("alice", "journal", "two")
	wk := listNamesWiki(t, map[string]string{day: "# Day\n\n[[tasks: list=todo]]\n"})
	ph := sharedtest.HoldPages(t, wk)
	alice := access.AsUser("alice")
	spacesMustList(ph, t, wk, "alice", "todo", true)
	hand := map[string]string{day: "# Day by hand\n\n[[tasks: list=todo]]\n", two: "# Two by hand\n\n[[tasks: list=todo]]\n"}
	for slug, text := range hand {
		spacesByHand(t, wk, slug+".md", text)
	}
	if _, err := wk.MakePrivateSpaceOp(ph, alice, "journal", ""); err != nil {
		t.Fatal(err)
	}
	for slug, text := range hand {
		if got, _, err := wk.PageStore().Read(context.Background(), slug); err != nil || got != text || !wk.CanSee(alice, slug) {
			t.Errorf("%s after Only me: %q, %v", slug, got, err)
		}
	}
	paths := []string{filepath.Join(wk.Cfg.Data, day+".md"), filepath.Join(wk.Cfg.Data, two+".md")}
	if _, err := wk.KeepPendingPages(ph, paths, "the journal's pages"); err != nil {
		t.Fatal(err)
	}
	for slug, text := range hand {
		if got := spacesGitIn(t, wk, "~/alice/journal", "show", "HEAD:"+filepath.Base(slug)+".md"); got != strings.TrimSpace(text) {
			t.Errorf("%s in the history: %q", slug, got)
		}
	}
}
