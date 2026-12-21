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
	"zonewiki/internal/store/storetest"

	"zonewiki/internal/access"
	"zonewiki/internal/settingsfile"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/store"
	"zonewiki/internal/taskmodel"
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
	for _, key := range also {
		if r := storetest.GitIn(t, wk.Store, string(key), "status", "--porcelain"); r.Code != 0 || r.Stdout != "" {
			t.Fatalf("the pages aren't committed: %q %s", r.Stdout, r.Stderr)
		}
	}
	return wk
}

// Only me of an existing folder keeps what its pages show: a plain name
// that named one of alice's personal lists becomes private/<list> (any
// case of it), in one commit by alice, before the folder is a space, and
// the embed shows the same list before and after; a name that named no
// list, a name already addressed, a page outside the folder, code and a
// link stay. A second Only me after Remove rewrites nothing more.
func TestOnlyMeKeepsWhatAFoldersPlainListNamesShow(t *testing.T) {
	t.Parallel()
	wk := listNamesWiki(t, map[string]string{
		layouttest.Private("alice", "journal", "day"):     "# Day\n\n[[tasks: list=todo]]\n\n[[tasks: list=Todo]]\n\n[[tasks: list=x]]\n\n[[tasks: list=main/todo]]\n\n`[[tasks: list=todo]]`\n\n[todo](/tasks?list=todo)\n",
		layouttest.Private("alice", "journal", "sub/two"): "# Two\n\n[[tasks: list=todo]]\n",
		layouttest.Own("alice", "note"):                   "# Note\n\n[[tasks: list=todo]]\n",
	})
	ph := sharedtest.HoldPages(t, wk)
	alice, day, two := access.AsUser("alice"), layouttest.Private("alice", "journal", "day"), layouttest.Private("alice", "journal", "sub/two")
	spacesMustList(ph, t, wk, "alice", "todo", true)
	spacesWriteTasks(t, wk, taskmodel.UserOwner("alice"), &access.Task{ID: "t-todo", Title: "mine", List: "todo", Owner: taskmodel.UserOwner("alice")})
	before := shownList(wk, "todo", day)
	if before != "alice:todo" {
		t.Fatalf("before: the embed shows %q", before)
	}
	if _, err := wk.MakePrivateSpaceOp(ph, alice, "journal", ""); err != nil {
		t.Fatal(err)
	}
	text, _ := spacesPageText(t, wk, day)
	want := "# Day\n\n[[tasks: list=private/todo]]\n\n[[tasks: list=private/todo]]\n\n[[tasks: list=x]]\n\n[[tasks: list=main/todo]]\n\n`[[tasks: list=todo]]`\n\n[todo](/tasks?list=todo)\n"
	if text != want {
		t.Errorf("day:\n%s", text)
	}
	for _, page := range []string{day, two} {
		text, _ := spacesPageText(t, wk, page)
		ref := embedListRE.FindStringSubmatch(text)
		if ref == nil || ref[1] != "private/todo" || shownList(wk, ref[1], page) != before {
			t.Errorf("%s shows %v, %q", page, ref, shownList(wk, ref[1], page))
		}
	}
	if text, _ := spacesPageText(t, wk, layouttest.Own("alice", "note")); !strings.Contains(text, "list=todo]]") {
		t.Errorf("a page outside the folder was rewritten: %s", text)
	}
	if store.OpenerInUse() == nil { // the commit as git has it
		subject, files := spacesHeadCommit(t, wk, "~/alice/journal")
		if subject != "Re-point embeds to your own lists before making the space journal" || len(files) != 2 {
			t.Errorf("the commit: %q %v", subject, files)
		}
		if by := spacesGitIn(t, wk, "~/alice/journal", "log", "-1", "--format=%an"); by != "alice" {
			t.Errorf("committed by %q", by)
		}
	}
	if err := wk.RemovePrivateSpaceOp(ph, alice, "journal", removeYes(ph, wk, alice, "journal")); err != nil {
		t.Fatal(err)
	}
	head := storetest.HeadSHA(t, wk.Store, "~/alice/journal")
	if _, err := wk.MakePrivateSpaceOp(ph, alice, "journal", ""); err != nil {
		t.Fatal(err)
	}
	if again := storetest.HeadSHA(t, wk.Store, "~/alice/journal"); again != head {
		t.Error("Only me again wrote a commit")
	}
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
	for when, make := range map[string]func() error{
		"a folder":   func() error { os.Remove(file); return os.Mkdir(file, 0o700) },
		"a bad file": func() error { os.Remove(file); return os.WriteFile(file, []byte("[section]\nx = y\n"), 0o600) },
	} {
		if err := make(); err != nil {
			t.Fatal(err)
		}
		want := wk.setPrivateTitle("alice", "journal", "", func(f *settingsfile.File) bool { return false })
		_, err := wk.MakePrivateSpaceOp(ph, alice, "journal", "")
		unchanged(when, err)
		if err == nil || want == nil || err.Error() != want.Error() {
			t.Errorf("%s: %v, not as writing the file says: %v", when, err, want)
		}
	}
}

// A page of the folder edited by hand after Only me read it is not
// written over: its write expects the stamp of that read, so Only me is
// refused as the page changed meanwhile, nothing written, the space not
// made; the edit stays. (The edit is made when Only me commits another
// page's text not yet in git, before it writes.)
func TestOnlyMeKeepsAHandEditAfterItsRead(t *testing.T) {
	spacesOnDiskOnly(t, "a hand edit between a landing and the next, from its Committed hook: a SQLite store holds its writer through the hook")
	t.Parallel()
	wk := listNamesWiki(t, map[string]string{
		layouttest.Private("alice", "journal", "day"): "# Day\n\n[[tasks: list=todo]]\n",
		layouttest.Private("alice", "journal", "two"): "# Two\n\n[[tasks: list=todo]]\n",
	})
	ph := sharedtest.HoldPages(t, wk)
	alice, day := access.AsUser("alice"), layouttest.Private("alice", "journal", "day")
	spacesMustList(ph, t, wk, "alice", "todo", true)
	spacesByHand(t, wk, "~/alice/journal/two"+".md", "# Two, edited\n\n[[tasks: list=todo]]\n")
	const hand = "# Day by hand\n\n[[tasks: list=todo]]\n"
	was, done := wk.Committed, false
	wk.Committed = func(c store.Commit) {
		was(c)
		if !done {
			done = true
			if err := os.WriteFile(wk.SafePath(day), []byte(hand), 0o644); err != nil {
				t.Error(err)
			}
		}
	}
	_, err := wk.MakePrivateSpaceOp(ph, alice, "journal", "")
	if r, ok := refusal.RefusalOf(err); !ok || r.Kind != refusal.RefusedConflict {
		t.Errorf("Only me: %v", err)
	}
	if text, _ := spacesPageText(t, wk, day); text != hand {
		t.Errorf("Only me wrote over the hand edit: %q", text)
	}
	for _, sp := range wk.PrivateSpaces(alice) {
		if sp.Name == "journal" {
			t.Error("the space was made")
		}
	}
}
