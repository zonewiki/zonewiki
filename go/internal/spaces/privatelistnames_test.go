package spaces

import (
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

// Only me of a name at whose place a folder lies that no space keeps is
// refused as taken, naming the folder, whether what is in it can be read
// or not: nothing in it is looked at, no page changed, no space's file
// written. So is one on the list of those Zonewiki made, as a version that
// removed private spaces left it.
func TestOnlyMeRefusesWhatItCantRead(t *testing.T) {
	spacesOnDiskOnly(t, "a file whose mode keeps it from being read")
	t.Parallel()
	day := layouttest.Private("alice", "journal", "day")
	wk := listNamesWiki(t, map[string]string{layouttest.Own("alice", "x"): "# X\n"})
	adoptPut(t, wk, day+".md", "# Day\n\n[[tasks: list=todo]]\n")
	adoptPut(t, wk, layouttest.Private("alice", "journal", "shut.md"), "# Shut\n")
	ph := sharedtest.HoldPages(t, wk)
	alice := access.AsUser("alice")
	spacesMustList(ph, t, wk, "alice", "todo", true)
	shut := filepath.Join(wk.Cfg.Data, layouttest.Private("alice", "journal", "shut.md"))
	for _, mode := range []os.FileMode{0, 0o644} {
		if err := os.Chmod(shut, mode); err != nil {
			t.Fatal(err)
		}
		_, err := wk.MakePrivateSpaceOp(ph, alice, "journal", "")
		if !spacesRefusedWith(err, refusal.RefusedExists) || !strings.Contains(err.Error(), "something lies at ~/alice/journal that belongs to no space") {
			t.Errorf("shut.md with mode %o: %v", mode, err)
		}
		if text := spacesFileText(t, wk, filepath.Join(wk.Cfg.Data, day+".md")); !strings.Contains(text, "[[tasks: list=todo]]") {
			t.Errorf("the page was rewritten: %s", text)
		}
		if spacesExists(t, wk, wk.StatePath(people.SpaceFilesDir, "~alice", "journal")) {
			t.Error("the space's file was written")
		}
	}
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
		want := wk.setPrivateTitle("alice", "journal", "", func(*settingsfile.File, people.Space) bool { return false })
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
