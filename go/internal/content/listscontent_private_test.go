package content

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/people"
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
	writeSpace(t, cn, "~alice/journal", "title = Journal\n")
	listsContentJournalList(t, cn, "todo")
	mustList(t, cn, "alice", "todo", true)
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
			writeSpace(t, cn, "~alice/journal", *text)
		}
		noList(alice, name)
		if _, ok := tasksyntax.ResolveList("private/todo", cn.TaskLists(alice)); !ok {
			t.Errorf("%s: alice's own todo is gone", name)
		}
	}
}

// On a page of a private space a plain list name means the space's own
// list: the list an embed shows and the address it is keyed by, the
// address the editor offers, a rename of the space's list rewriting it
// (and one of her personal list of the name not), and a move of a page
// between the space and her personal space keeping what it shows. Where
// the space's file is gone the folder is her personal space's again, and
// so are its plain names.
func TestAPlainListNameInAPrivateSpaceIsTheSpaces(t *testing.T) {
	t.Parallel()
	cn := testContent(t, map[string]string{
		"spaces/~/alice/journal/day":  "# Day\n\n[[tasks: list=todo]]\n",
		"spaces/~/alice/journal/away": "# Away\n\n[[tasks: list=todo]]\n",
		"spaces/~/alice/note":         "# Note\n\n[[tasks: list=todo]]\n",
	})
	withUsers(t, cn, "alice", "bob")
	writeSpace(t, cn, "~alice/journal", "title = Journal\n")
	mustList(t, cn, "alice", "todo", true)
	listsContentJournalList(t, cn, "todo")
	alice, day := access.AsUser("alice"), "spaces/~/alice/journal/day"
	lists := cn.TaskLists(alice)
	if l, ok := cn.ListOnPage("todo", day, lists); !ok || l.Owner != listsContentJournalOwner {
		t.Errorf("the embed shows %+v %v", l, ok)
	}
	if got := tasksyntax.ListRefIn("todo", cn.ListsHome(day)); got != "private/journal/todo" {
		t.Errorf("the embed's plain name is keyed %q", got)
	}
	if got := cn.ListHomeOf(day); got != "private/journal" {
		t.Errorf("ListHomeOf: %q", got)
	}
	if refs := cn.ListRefsOn(day, lists); !slices.Contains(refs, "todo") || !slices.Contains(refs, "private/todo") {
		t.Errorf("the editor offers %v", refs)
	}
	if name, private, space, ok := cn.NewListAt(alice, "errands", day); !ok || name != "errands" || !private || space != "journal" {
		t.Errorf("a plain name on a private space's page makes %q %v %q %v, not the space's list", name, private, space, ok)
	}
	cn.PagesMu.Lock()
	defer cn.PagesMu.Unlock()
	if _, err := cn.RenameListOp(alice, "private/todo", "chores", ""); err != nil {
		t.Fatal(err)
	}
	if text, _ := pagefiles.ReadText(cn.SafePath(day)); !strings.Contains(text, "[[tasks: list=todo]]") {
		t.Errorf("a rename of her own list rewrote the journal's page: %s", text)
	}
	if text, _ := pagefiles.ReadText(cn.SafePath("spaces/~/alice/note")); !strings.Contains(text, "[[tasks: list=chores]]") {
		t.Errorf("a rename of her own list left her own page: %s", text)
	}
	if _, err := cn.RenameListOp(alice, "private/journal/todo", "days", ""); err != nil {
		t.Fatal(err)
	}
	if text, _ := pagefiles.ReadText(cn.SafePath(day)); !strings.Contains(text, "[[tasks: list=days]]") {
		t.Errorf("a rename of the journal's list left its page: %s", text)
	}
	if _, _, err := cn.RenamePageOp(alice, "spaces/~/alice/note", "spaces/~/alice/journal/note", "", ""); err != nil {
		t.Fatal(err)
	}
	if text, _ := pagefiles.ReadText(cn.SafePath("spaces/~/alice/journal/note")); !strings.Contains(text, "[[tasks: list=private/chores]]") {
		t.Errorf("a move into the journal: %s", text)
	}
	if _, _, err := cn.RenamePageOp(alice, day, "spaces/~/alice/day", "", ""); err != nil {
		t.Fatal(err)
	}
	if text, _ := pagefiles.ReadText(cn.SafePath("spaces/~/alice/day")); !strings.Contains(text, "[[tasks: list=private/journal/days]]") {
		t.Errorf("a move out of the journal: %s", text)
	}
	if err := os.Remove(cn.StatePath(people.SpaceFilesDir, "~alice/journal")); err != nil {
		t.Fatal(err)
	}
	cn.TakeSpacesNow()
	if l, ok := cn.ListOnPage("chores", "spaces/~/alice/journal/away", cn.TaskLists(alice)); !ok || l.Owner != taskmodel.UserOwner("alice") {
		t.Errorf("without the space's file its folder's plain name: %+v %v", l, ok)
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

// A user's folder of space files that couldn't be listed and can again,
// empty now, is read anew: her space folders are hers again, a plain name
// there her own list, though the count of files is the same (none).
func TestAPrivateSpacesFolderReadableAgainGivesBackPlainNames(t *testing.T) {
	t.Parallel()
	cn := testContent(t, map[string]string{"spaces/~/alice/journal/day": "# Day\n\n[[tasks: list=todo]]\n"})
	withUsers(t, cn, "alice", "bob")
	mustList(t, cn, "alice", "todo", true)
	writeSpace(t, cn, "~alice/journal", "title = Journal\n")
	file := cn.StatePath(people.SpaceFilesDir, "~alice/journal")
	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}
	listsContentUnreadable(t, filepath.Dir(file))
	cn.TakeSpacesNow()
	alice, day := access.AsUser("alice"), "spaces/~/alice/journal/day"
	if l, ok := cn.ListOnPage("todo", day, cn.TaskLists(alice)); ok {
		t.Fatalf("unreadable: the plain name is %+v", l)
	}
	if err := os.Chmod(filepath.Dir(file), 0o700); err != nil {
		t.Fatal(err)
	}
	cn.TakeSpacesNow()
	if l, ok := cn.ListOnPage("todo", day, cn.TaskLists(alice)); !ok || l.Owner != taskmodel.UserOwner("alice") {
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
	writeSpace(t, cn, "~alice/journal", "title = Journal\n")
	alice := access.AsUser("alice")
	ref, err := cn.CreateListOp(alice, "errands", true, false, "journal", "")
	if err != nil || ref != "private/journal/errands" {
		t.Fatalf("CreateListOp: %q %v", ref, err)
	}
	if l, ok := cn.TaskLists(alice)[ref]; !ok || l.Owner != listsContentJournalOwner {
		t.Errorf("the new list: %+v %v", l, ok)
	}
	if _, err := os.Stat(filepath.Join(cn.Cfg.Data, "spaces/~/alice/journal/_tasks/lists.json")); err != nil {
		t.Errorf("not kept in the journal's folder: %v", err)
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
		if _, err := cn.CreateListOp(who, "stolen", true, false, space, ""); err == nil {
			t.Errorf("%s: CreateListOp(%q) made a list", why, space)
		}
		if tasksyntax.RegTaken(cn.TaskFiles.ReadLists(listsContentJournalOwner), "stolen") || len(cn.TaskFiles.ReadLists(taskmodel.UserOwner("alice")).Lists) != len(before.Lists) {
			t.Errorf("%s: written for %q", why, space)
		}
		for _, folder := range []string{"spaces/~/alice/" + space + "/_tasks", "spaces/~/" + who.Name + "/" + space + "/_tasks"} {
			if _, err := os.Stat(filepath.Join(cn.Cfg.Data, folder)); err == nil && space != "journal" {
				t.Errorf("%s: %s made", why, folder)
			}
		}
	}
	for _, who := range []access.Asker{access.AsUser("bob"), access.AsUser("dana"), access.AsUser(store.Visitor), {Name: "alice", NoPrivate: true}} {
		refused(who, "journal", who.Name)
	}
	for _, space := range []string{"nospace", "../alice", "journal/x", "_tasks", "@dev", "dev"} {
		refused(alice, space, "alice")
	}
	writeSpace(t, cn, "~alice/journal", "[[[\n")
	refused(alice, "journal", "unreadable")
	if err := os.Remove(cn.StatePath(people.SpaceFilesDir, "~alice/journal")); err != nil {
		t.Fatal(err)
	}
	cn.TakeSpacesNow()
	refused(alice, "journal", "removed")
	// A removed space that never had a list gets no _tasks/ folder.
	writeSpace(t, cn, "~alice/diary", "title = Diary\n")
	if err := os.Remove(cn.StatePath(people.SpaceFilesDir, "~alice/diary")); err != nil {
		t.Fatal(err)
	}
	cn.TakeSpacesNow()
	refused(alice, "diary", "removed diary")
}

// A private space's tasks are its user's own as her personal ones are:
// in her My tasks, "me" to her (an embed's assignee=me) and to no one
// else, and a rename of a tag of hers reaches them.
func TestAPrivateSpacesTasksAreItsUsersOwn(t *testing.T) {
	t.Parallel()
	cn := spacesWiki(t)
	writeSpace(t, cn, "~alice/journal", "title = Journal\n")
	listsContentJournalList(t, cn, "todo")
	alice := access.AsUser("alice")
	var task *access.Task
	for _, x := range cn.TaskFiles.All(alice) {
		if x.ID == "j-todo" {
			task = x
		}
	}
	if task == nil || !cn.MineFilter(alice, cn.TaskLists(alice))(task) {
		t.Fatalf("not in alice's My tasks: %+v", task)
	}
	if !cn.AssigneeParamMatches(task, "me", alice) {
		t.Error("a journal task isn't \"me\" to alice")
	}
	if cn.AssigneeParamMatches(task, "me", access.AsUser("bob")) || cn.AssigneeParamMatches(task, "none", alice) {
		t.Error("a journal task is someone else's or no one's")
	}
	if !slices.Contains(cn.TagOwners(alice, false), listsContentJournalOwner) {
		t.Errorf("a rename of alice's tag misses her journal: %v", cn.TagOwners(alice, false))
	}
	for _, who := range []access.Asker{access.AsUser("bob"), {Name: "alice", NoPrivate: true}} {
		if slices.Contains(cn.TagOwners(who, false), listsContentJournalOwner) || slices.Contains(cn.TagOwners(who, true), listsContentJournalOwner) {
			t.Errorf("%+v renames tags in alice's journal", who)
		}
	}
}
