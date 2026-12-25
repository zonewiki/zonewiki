package tasks

import (
	"os"
	"path/filepath"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/modetest"
	"zonewiki/internal/people"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/store"
	"zonewiki/internal/taskmodel"
	"zonewiki/internal/tasksyntax"
)

// A private space's list is addressed private/<space>/<list> by its user:
// alice reaches journal's todo by it, among her lists and as the space a
// word names; to bob, an admin, a visitor and her connection without
// Private it is no list, as one of a space there is none of, and so it is
// to alice too once the space's file is gone or can't be read: never her
// personal list todo instead.
func TestAPrivateSpacesListIsAddressedByItsUserAlone(t *testing.T) {
	t.Parallel()
	cn := spacesWiki(t)
	accesstest.WriteSpace(t, cn.Access, "~alice/journal", "title = Journal\n")
	listsContentJournalList(t, cn, "todo")
	ph := sharedtest.HoldPages(t, cn)
	mustList(t, ph, cn, "alice", "todo", true)
	alice := access.AsUser("alice")
	if l, ok := tasksyntax.ResolveList("private/journal/todo", cn.TaskLists(alice)); !ok || l.Owner != listsContentJournalOwner || l.Ref != "private/journal/todo" {
		t.Fatalf("alice doesn't reach her journal's list: %+v %v", l, ok)
	}
	if o, ok := cn.ListSpaceOwner(alice, "private/journal"); !ok || o != listsContentJournalOwner {
		t.Errorf("ListSpaceOwner(private/journal): %q %v", o, ok)
	}
	noList := func(who access.Asker, why string) {
		t.Helper()
		lists := cn.TaskLists(who)
		for _, ref := range []string{"private/journal/todo", "private/Journal/todo", "private/nospace/todo"} {
			if l, ok := tasksyntax.ResolveList(ref, lists); ok {
				t.Errorf("%s: %q is %+v", why, ref, l)
			}
		}
		for _, word := range []string{"private/journal", "private/nospace", "private/journal/x", "private/../alice"} {
			if _, ok := cn.ListSpaceOwner(who, word); ok {
				t.Errorf("%s: ListSpaceOwner(%q) reached", why, word)
			}
		}
	}
	for _, who := range []access.Asker{access.AsUser("bob"), access.AsUser("dana"), access.AsUser(store.Visitor), {Name: "alice", NoPrivate: true}} {
		noList(who, who.Name)
	}
	for name, text := range map[string]*string{"removed": nil, "unreadable": listsContentPtr("[[[\n")} {
		if text == nil {
			if err := os.Remove(cn.StatePath(people.SpaceFilesDir, "~alice/journal")); err != nil {
				t.Fatal(err)
			}
			cn.TakeSpacesNow()
		} else {
			accesstest.WriteSpace(t, cn.Access, "~alice/journal", *text)
		}
		noList(alice, name)
		if _, ok := tasksyntax.ResolveList("private/todo", cn.TaskLists(alice)); !ok {
			t.Errorf("%s: alice's own todo is gone", name)
		}
	}
}

// A private space whose file is there and can't be read, or whose user's
// files can't be listed, is no personal folder: a plain list name on its
// pages names no list (and offers none to make) until the file can be
// read, never its user's own list of the name. Only a file that isn't
// there makes the folder hers again (TestAPlainListNameInAPrivateSpaceIsTheSpaces).
func TestAPlainListNameInAPrivateSpaceWithAnUnreadableFileIsNoList(t *testing.T) {
	t.Parallel()
	for _, how := range []string{"unparsable", "file unreadable", "folder unreadable", "empty folder made unreadable", "spaces' folder unreadable"} {
		t.Run(how, func(t *testing.T) { listsContentPlainNameUnderABrokenFile(t, how) })
	}
}

// A user's folder of space files that couldn't be listed and can again is
// read anew: her private space is there again, a plain name on its page
// its own list, though the count of files is the same.
func TestAPrivateSpacesFolderReadableAgainGivesBackPlainNames(t *testing.T) {
	t.Parallel()
	cn := testTasks(t, map[string]string{layouttest.Private("alice", "journal", "day"): "# Day\n\n[[tasks: list=todo]]\n"})
	accesstest.Users(t, cn.Access, "alice", "bob")
	ph := sharedtest.HoldPages(t, cn)
	mustList(t, ph, cn, "alice", "todo", true)
	accesstest.WriteSpace(t, cn.Access, "~alice/journal", "title = Journal\n")
	listsContentJournalList(t, cn, "todo")
	files := cn.StatePath(people.SpaceFilesDir, "~alice")
	modetest.Unreadable(t, files)
	cn.TakeSpacesNow()
	alice, day := access.AsUser("alice"), layouttest.Private("alice", "journal", "day")
	if l, ok := cn.ListOnPage("todo", day, cn.TaskLists(alice)); ok {
		t.Fatalf("unreadable: the plain name is %+v", l)
	}
	if err := os.Chmod(files, 0o700); err != nil {
		t.Fatal(err)
	}
	cn.TakeSpacesNow()
	if l, ok := cn.ListOnPage("todo", day, cn.TaskLists(alice)); !ok || l.Owner != listsContentJournalOwner {
		t.Errorf("readable again: the plain name is %+v %v", l, ok)
	}
}

// alice makes a list in her private space journal (CreateListOp's private
// with the space's name): kept in its folder, addressed
// private/journal/<name>, never among her personal lists. Bob, an admin,
// a visitor and her connection without Private make none there, nor
// does alice in a space she hasn't, one of another spelling, or one whose
// file is gone or can't be read: each refused before anything is
// written, and never made among her personal lists instead.
func TestAListIsMadeInAPrivateSpaceByItsUserAlone(t *testing.T) {
	t.Parallel()
	cn := spacesWiki(t)
	accesstest.WriteSpace(t, cn.Access, "~alice/journal", "title = Journal\n")
	alice := access.AsUser("alice")
	ph := sharedtest.HoldPages(t, cn)
	ref, err := cn.CreateListOp(ph, alice, "errands", true, false, "journal", "")
	if err != nil || ref != "private/journal/errands" {
		t.Fatalf("CreateListOp: %q %v", ref, err)
	}
	if l, ok := cn.TaskLists(alice)[ref]; !ok || l.Owner != listsContentJournalOwner {
		t.Errorf("the new list: %+v %v", l, ok)
	}
	if !accesstest.Has(cn.Access, filepath.Join(cn.Cfg.Data, layouttest.ListsFile(layouttest.Private("alice", "journal")))) {
		t.Error("not kept in the journal's folder")
	}
	if tasksyntax.RegTaken(cn.TaskFiles.ReadLists(taskmodel.UserOwner("alice")), "errands") {
		t.Error("made among alice's personal lists too")
	}
	refused := func(who access.Asker, space, why string) {
		t.Helper()
		before := cn.TaskFiles.ReadLists(taskmodel.UserOwner("alice"))
		if err := cn.CheckNewList(who, "stolen", true, space); err == nil {
			t.Errorf("%s: CheckNewList(%q) passes", why, space)
		}
		if _, err := cn.CreateListOp(ph, who, "stolen", true, false, space, ""); err == nil {
			t.Errorf("%s: CreateListOp(%q) made a list", why, space)
		}
		if tasksyntax.RegTaken(cn.TaskFiles.ReadLists(listsContentJournalOwner), "stolen") || len(cn.TaskFiles.ReadLists(taskmodel.UserOwner("alice")).Lists) != len(before.Lists) {
			t.Errorf("%s: written for %q", why, space)
		}
		for _, folder := range []string{layouttest.Tasks(layouttest.Own("alice", space)), layouttest.Tasks(layouttest.Own(who.Name, space))} {
			if x1FolderMade(cn, folder) && space != "journal" {
				t.Errorf("%s: %s made", why, folder)
			}
		}
	}
	for _, who := range []access.Asker{access.AsUser("bob"), access.AsUser("dana"), access.AsUser(store.Visitor), {Name: "alice", NoPrivate: true}} {
		refused(who, "journal", who.Name)
	}
	for _, space := range []string{"nospace", "../alice", "journal/x", layouttest.Tasks(layouttest.Main), "@dev", "dev"} {
		refused(alice, space, "alice")
	}
	accesstest.WriteSpace(t, cn.Access, "~alice/journal", "[[[\n")
	refused(alice, "journal", "unreadable")
	if err := os.Remove(cn.StatePath(people.SpaceFilesDir, "~alice/journal")); err != nil {
		t.Fatal(err)
	}
	cn.TakeSpacesNow()
	refused(alice, "journal", "removed")
	// A removed space that never had a list gets no _tasks/ folder.
	accesstest.WriteSpace(t, cn.Access, "~alice/diary", "title = Diary\n")
	if err := os.Remove(cn.StatePath(people.SpaceFilesDir, "~alice/diary")); err != nil {
		t.Fatal(err)
	}
	cn.TakeSpacesNow()
	refused(alice, "diary", "removed diary")
}
