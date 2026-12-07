package wiki

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"zonewiki/internal/settingsfile"
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/taskmodel"
)

// journalOwner: alice's private space journal's tasks and lists.
var journalOwner = taskmodel.PrivateSpaceOwner("alice", "journal")

// A private space's tasks are kept in its own folder, never in its user's
// personal _tasks/ (as the text alice/journal would be read as a user's),
// and their place is the private space's: the same both ways.
func TestAPrivateSpacesTasksAreKeptInItsFolder(t *testing.T) {
	t.Parallel()
	wk := spacesWiki(t)
	writeSpace(t, wk, "~alice/journal", "title = Journal\n")
	if got := OwnerFolder(journalOwner); got != "spaces/~/alice/journal" {
		t.Fatalf("OwnerFolder: %q", got)
	}
	want := Place{Kind: OfUser, Name: "alice", Space: "journal"}
	if got := wk.OwnerPlace(journalOwner); got != want {
		t.Errorf("OwnerPlace: %+v", got)
	}
	if got, ok := want.tasksOwner(); got != journalOwner || !ok {
		t.Errorf("tasksOwner of the journal's place: %q %v", got, ok)
	}
	if got, ok := wk.PlaceOf("spaces/~/alice/journal/_tasks/tasks.json").tasksOwner(); got != journalOwner || !ok {
		t.Errorf("tasksOwner of the journal's task file: %q %v", got, ok)
	}
	if got, ok := wk.TaskFiles.FileOwner("spaces/~/alice/journal/_tasks/tasks.json"); got != journalOwner || !ok {
		t.Errorf("FileOwner: %q %v", got, ok)
	}
	alice := AsUser("alice")
	wk.TaskFiles.Lock()
	err := wk.TaskFiles.WriteOpenLocked(alice, []*Task{{ID: "j1", Title: "day", Owner: journalOwner}}, "Add day")
	wk.TaskFiles.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(wk.Cfg.Data, "spaces/~/alice/journal/_tasks/tasks.json")); err != nil {
		t.Errorf("not written in the journal's folder: %v", err)
	}
	if _, err := os.Stat(filepath.Join(wk.Cfg.Data, "spaces/~/alice/_tasks/tasks.json")); err == nil {
		t.Error("written into alice's personal _tasks/")
	}
}

// An owner whose user or space part is no valid name gets no folder in
// any place (OwnerFolder: only the one no one sees) and no place anyone
// sees, so it round-trips with FolderOwner for valid names alone and never
// falls back to alice's own folder.
func TestABadlySpelledPrivateSpaceOwnerHasNoFolder(t *testing.T) {
	t.Parallel()
	wk := spacesWiki(t)
	writeSpace(t, wk, "~alice/journal", "title = Journal\n")
	for _, o := range []Owner{
		"alice/../x", "alice/..", "alice/_tasks", "alice/.zone", "alice/Journal", "alice/a/b", "../alice/j",
		"alice/index", "alice/", "alice/journal/", "alice//journal", "Alice/journal", "_visitor/journal",
	} {
		if got := OwnerFolder(o); got != noOnesFolder {
			t.Errorf("OwnerFolder(%q): %q", o, got)
		}
		if p := wk.OwnerPlace(o); p.Kind != OfNoOne {
			t.Errorf("OwnerPlace(%q): %+v", o, p)
		}
		if wk.CanSeeTask(AsUser("alice"), &Task{Owner: o}) || slices.Contains(wk.TaskFiles.Owners(AsUser("alice")), o) {
			t.Errorf("alice has the tasks of %q", o)
		}
	}
	if p := wk.PlaceOf(noOnesFolder + "/_tasks/tasks.json"); p.Kind != OfNoOne {
		t.Errorf("the no one's folder is seen: %+v", p)
	}
	if got, ok := FolderOwner(noOnesFolder); ok {
		t.Errorf("FolderOwner of the no one's folder: %q", got)
	}
	for _, o := range []Owner{journalOwner, taskmodel.UserOwner("alice"), taskmodel.SpaceOwner("dev")} {
		if back, ok := FolderOwner(OwnerFolder(o)); back != o || !ok {
			t.Errorf("%q doesn't round-trip: %q %v", o, back, ok)
		}
	}
}

// FolderOwner reads back exactly spaces/~/<user>/<space>, as spelled: no
// other case, no deeper folder, no space named index, nothing around "..".
func TestFolderOwnerReadsAPrivateSpaceBack(t *testing.T) {
	t.Parallel()
	for folder, want := range map[string]Owner{
		"spaces/~/alice/journal": journalOwner,
		"spaces/~/bob/plans-2":   taskmodel.PrivateSpaceOwner("bob", "plans-2"),
	} {
		if got, ok := FolderOwner(folder); got != want || !ok {
			t.Errorf("FolderOwner(%q): %q %v", folder, got, ok)
		}
	}
	for _, folder := range []string{
		"spaces/~/alice/a/b", "spaces/~/Alice/journal", "spaces/~/alice/Journal", "spaces/~/alice/index",
		"spaces/~/alice/..", "spaces/~/alice/../bob", "spaces/~/../alice/journal", "spaces/~/alice//journal",
		"spaces/~/alice/journal/", "spaces/~/alice/", "spaces/~/@dev/journal", "spaces/~/_visitor/journal",
		"spaces/~/alice/_tasks", "spaces/~/alice/.zone", "spaces/~alice/journal", "spaces/dev/journal",
	} {
		if got, ok := FolderOwner(folder); ok {
			t.Errorf("FolderOwner(%q): %q", folder, got)
		}
	}
}

// Alice alone has her private space's tasks among hers: not bob, not an
// admin, not a visitor, not her connection without Private; and none of
// them sees a task kept there.
func TestAPrivateSpacesTasksAreItsUsersAlone(t *testing.T) {
	t.Parallel()
	wk := spacesWiki(t)
	writeSpace(t, wk, "~alice/journal", "title = Journal\n")
	task := &Task{ID: "j1", Owner: journalOwner}
	if !slices.Contains(wk.TaskFiles.Owners(AsUser("alice")), journalOwner) || !wk.CanSeeTask(AsUser("alice"), task) {
		t.Fatal("alice hasn't her journal's tasks")
	}
	for _, who := range []Asker{AsUser("bob"), AsUser("dana"), AsUser(Visitor), {Name: "alice", NoPrivate: true}} {
		if slices.Contains(wk.TaskFiles.Owners(who), journalOwner) {
			t.Errorf("%+v has alice's journal among its owners", who)
		}
		if wk.CanSeeTask(who, task) {
			t.Errorf("%+v sees a task of alice's journal", who)
		}
	}
	spellings := []Owner{journalOwner, "alice/Journal", "Alice/journal", "alice/journal/x", "alice/../alice/journal", "alice//journal", "alice/journal/", "alice/journal/_tasks"}
	for _, who := range []Asker{AsUser("bob"), AsUser("dana"), AsUser(Visitor), {Name: "alice", NoPrivate: true}} {
		for _, o := range spellings {
			if wk.CanSeeTask(who, &Task{Owner: o}) {
				t.Errorf("%+v sees a task of %q", who, o)
			}
		}
	}
	for _, o := range spellings[1:] {
		if wk.CanSeeTask(AsUser("alice"), &Task{Owner: o}) {
			t.Errorf("alice sees a task of %q, no space of hers", o)
		}
	}
	if !slices.Contains(wk.TaskFiles.EveryOwner(), journalOwner) {
		t.Error("EveryOwner misses alice's journal")
	}
}

// Without the space's file, or with one that can't be read, the owner is
// no one's: not among alice's, not seen, not in EveryOwner, and its files
// are left as they are (never read as her personal ones).
func TestAPrivateSpaceWithoutItsFileHasNoTasks(t *testing.T) {
	t.Parallel()
	for name, text := range map[string]*string{"no file": nil, "empty": ptr(""), "unreadable": ptr("[[[\n")} {
		wk := spacesWiki(t)
		if text != nil {
			writeSpace(t, wk, "~alice/journal", *text)
		}
		writeTasks(t, wk, journalOwner, &Task{ID: "j1", Title: "kept"})
		alice := AsUser("alice")
		if slices.Contains(wk.TaskFiles.Owners(alice), journalOwner) || slices.Contains(wk.TaskFiles.EveryOwner(), journalOwner) {
			t.Errorf("%s: the journal is an owner", name)
		}
		if wk.seesTasksAt(alice, wk.OwnerPlace(journalOwner)) || wk.CanSeeTask(alice, &Task{Owner: journalOwner}) {
			t.Errorf("%s: alice sees the journal's tasks", name)
		}
		for _, task := range wk.TaskFiles.All(alice) {
			if task.ID == "j1" {
				t.Errorf("%s: the journal's task is read as %q's", name, task.Owner)
			}
		}
		if got := wk.TaskFiles.OpenOf(journalOwner); len(got) != 1 {
			t.Errorf("%s: the journal's file holds %d tasks", name, len(got))
		}
	}
}

// A space made in a request is an owner to that request (its asker under
// the settings it wrote), and to no other until the change is in effect.
func TestAPrivateSpaceMadeInARequestIsItsOwnerThere(t *testing.T) {
	t.Parallel()
	wk := spacesWiki(t)
	whileHeld(t, wk, func() {
		if err := wk.setPrivateTitle("alice", "journal", "Journal", func(*settingsfile.File) bool { return true }); err != nil {
			t.Fatal(err)
		}
	}, func() {
		under := AsUser("alice")
		under.Under = wk.LatestSettings()
		if !slices.Contains(wk.TaskFiles.Owners(under), journalOwner) || !wk.CanSeeTask(under, &Task{Owner: journalOwner}) {
			t.Error("the request that made the journal hasn't its tasks")
		}
		if slices.Contains(wk.TaskFiles.Owners(AsUser("alice")), journalOwner) {
			t.Error("another request has the journal before the change is in effect")
		}
	})
}

// A made space whose file is written in a request is among that request's
// owners (Groups under the settings it runs under).
func TestASpaceMadeInARequestIsItsOwnerThere(t *testing.T) {
	t.Parallel()
	wk := spacesWiki(t)
	whileHeld(t, wk, func() {
		writeSpace(t, wk, "garden", "members = alice:owns\n")
	}, func() {
		under := AsUser("alice")
		under.Under = wk.LatestSettings()
		if !slices.Contains(wk.TaskFiles.Owners(under), taskmodel.SpaceOwner("garden")) {
			t.Error("the request that made garden hasn't its tasks")
		}
		if slices.Contains(wk.TaskFiles.Owners(AsUser("alice")), taskmodel.SpaceOwner("garden")) {
			t.Error("another request has garden before the change is in effect")
		}
	})
}

func ptr[T any](v T) *T { return &v }

// journalList: alice's private space journal with the list name of its
// own (written past Zonewiki: no door makes one yet), a task in it.
func journalList(t *testing.T, wk *Wiki, name string) {
	t.Helper()
	wk.TaskFiles.Lock()
	defer wk.TaskFiles.Unlock()
	reg := &taskfiles.Registry{Lists: []*taskfiles.List{{Name: name, Owner: journalOwner}}}
	if _, err := wk.TaskFiles.WriteListsLocked(AsUser("alice"), journalOwner, reg); err != nil {
		t.Fatal(err)
	}
	writeTasks(t, wk, journalOwner, &Task{ID: "j-" + name, Title: "day", List: name, Owner: journalOwner})
}

// A private space's list is addressed private/<space>/<list> by its user:
// alice reaches journal's todo by it, among her lists and as the space a
// word names; to bob, an admin, a visitor and her connection without
// Private it is no list, as one of a space there is none of, and so it is
// to alice too once the space's file is gone or can't be read: never her
// personal list todo instead.
func TestAPrivateSpacesListIsAddressedByItsUserAlone(t *testing.T) {
	t.Parallel()
	wk := spacesWiki(t)
	writeSpace(t, wk, "~alice/journal", "title = Journal\n")
	journalList(t, wk, "todo")
	mustList(t, wk, "alice", "todo", true)
	alice := AsUser("alice")
	if l, ok := ResolveList("private/journal/todo", wk.TaskLists(alice)); !ok || l.Owner != journalOwner || l.Ref != "private/journal/todo" {
		t.Fatalf("alice doesn't reach her journal's list: %+v %v", l, ok)
	}
	if o, ok := wk.ListSpaceOwner(alice, "private/journal"); !ok || o != journalOwner {
		t.Errorf("ListSpaceOwner(private/journal): %q %v", o, ok)
	}
	noList := func(who Asker, why string) {
		t.Helper()
		lists := wk.TaskLists(who)
		for _, ref := range []string{"private/journal/todo", "private/Journal/todo", "private/nospace/todo"} {
			if l, ok := ResolveList(ref, lists); ok {
				t.Errorf("%s: %q is %+v", why, ref, l)
			}
		}
		for _, word := range []string{"private/journal", "private/nospace", "private/journal/x", "private/../alice"} {
			if _, ok := wk.ListSpaceOwner(who, word); ok {
				t.Errorf("%s: ListSpaceOwner(%q) reached", why, word)
			}
		}
	}
	for _, who := range []Asker{AsUser("bob"), AsUser("dana"), AsUser(Visitor), {Name: "alice", NoPrivate: true}} {
		noList(who, who.Name)
	}
	for name, text := range map[string]*string{"removed": nil, "unreadable": ptr("[[[\n")} {
		if text == nil {
			if err := os.Remove(wk.StatePath(spaceFilesDir, "~alice/journal")); err != nil {
				t.Fatal(err)
			}
			wk.takeSpacesNow()
		} else {
			writeSpace(t, wk, "~alice/journal", *text)
		}
		noList(alice, name)
		if _, ok := ResolveList("private/todo", wk.TaskLists(alice)); !ok {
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
	wk := testWiki(t, map[string]string{
		"spaces/~/alice/journal/day":  "# Day\n\n[[tasks: list=todo]]\n",
		"spaces/~/alice/journal/away": "# Away\n\n[[tasks: list=todo]]\n",
		"spaces/~/alice/note":         "# Note\n\n[[tasks: list=todo]]\n",
	})
	withUsers(t, wk, "alice", "bob")
	writeSpace(t, wk, "~alice/journal", "title = Journal\n")
	mustList(t, wk, "alice", "todo", true)
	journalList(t, wk, "todo")
	alice, day := AsUser("alice"), "spaces/~/alice/journal/day"
	lists := wk.TaskLists(alice)
	if l, ok := wk.ListOnPage("todo", day, lists); !ok || l.Owner != journalOwner {
		t.Errorf("the embed shows %+v %v", l, ok)
	}
	if got := ListRefIn("todo", wk.listsHome(day)); got != "private/journal/todo" {
		t.Errorf("the embed's plain name is keyed %q", got)
	}
	if got := wk.ListHomeOf(day); got != "private/journal" {
		t.Errorf("ListHomeOf: %q", got)
	}
	if refs := wk.ListRefsOn(day, lists); !slices.Contains(refs, "todo") || !slices.Contains(refs, "private/todo") {
		t.Errorf("the editor offers %v", refs)
	}
	if name, private, space, ok := wk.NewListAt(alice, "errands", day); !ok || name != "errands" || !private || space != "journal" {
		t.Errorf("a plain name on a private space's page makes %q %v %q %v, not the space's list", name, private, space, ok)
	}
	wk.PagesMu.Lock()
	defer wk.PagesMu.Unlock()
	if _, err := wk.RenameListOp(alice, "private/todo", "chores", ""); err != nil {
		t.Fatal(err)
	}
	if text, _ := ReadText(wk.SafePath(day)); !strings.Contains(text, "[[tasks: list=todo]]") {
		t.Errorf("a rename of her own list rewrote the journal's page: %s", text)
	}
	if text, _ := ReadText(wk.SafePath("spaces/~/alice/note")); !strings.Contains(text, "[[tasks: list=chores]]") {
		t.Errorf("a rename of her own list left her own page: %s", text)
	}
	if _, err := wk.RenameListOp(alice, "private/journal/todo", "days", ""); err != nil {
		t.Fatal(err)
	}
	if text, _ := ReadText(wk.SafePath(day)); !strings.Contains(text, "[[tasks: list=days]]") {
		t.Errorf("a rename of the journal's list left its page: %s", text)
	}
	if _, _, err := wk.RenamePageOp(alice, "spaces/~/alice/note", "spaces/~/alice/journal/note", "", ""); err != nil {
		t.Fatal(err)
	}
	if text, _ := ReadText(wk.SafePath("spaces/~/alice/journal/note")); !strings.Contains(text, "[[tasks: list=private/chores]]") {
		t.Errorf("a move into the journal: %s", text)
	}
	if _, _, err := wk.RenamePageOp(alice, day, "spaces/~/alice/day", "", ""); err != nil {
		t.Fatal(err)
	}
	if text, _ := ReadText(wk.SafePath("spaces/~/alice/day")); !strings.Contains(text, "[[tasks: list=private/journal/days]]") {
		t.Errorf("a move out of the journal: %s", text)
	}
	if err := os.Remove(wk.StatePath(spaceFilesDir, "~alice/journal")); err != nil {
		t.Fatal(err)
	}
	wk.takeSpacesNow()
	if l, ok := wk.ListOnPage("chores", "spaces/~/alice/journal/away", wk.TaskLists(alice)); !ok || l.Owner != taskmodel.UserOwner("alice") {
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
		t.Run(how, func(t *testing.T) { plainNameUnderABrokenFile(t, how) })
	}
}

func plainNameUnderABrokenFile(t *testing.T, how string) {
	{
		wk := testWiki(t, map[string]string{"spaces/~/alice/journal/day": "# Day\n\n[[tasks: list=todo]]\n"})
		withUsers(t, wk, "alice", "bob")
		mustList(t, wk, "alice", "todo", true)
		writeSpace(t, wk, "~alice/journal", "title = Journal\n")
		file := wk.StatePath(spaceFilesDir, "~alice/journal")
		switch how {
		case "unparsable":
			writeSpace(t, wk, "~alice/journal", "[[[\n")
		case "file unreadable":
			unreadable(t, file)
		case "folder unreadable":
			unreadable(t, filepath.Dir(file))
		case "empty folder made unreadable": // as read before, empty: the same count
			if err := os.Remove(file); err != nil {
				t.Fatal(err)
			}
			wk.takeSpacesNow()
			unreadable(t, filepath.Dir(file))
		case "spaces' folder unreadable":
			unreadable(t, wk.StatePath(spaceFilesDir))
		}
		wk.takeSpacesNow()
		alice, day := AsUser("alice"), "spaces/~/alice/journal/day"
		if l, ok := wk.ListOnPage("todo", day, wk.TaskLists(alice)); ok {
			t.Errorf("%s: the plain name is %+v", how, l)
		}
		if refs := wk.ListRefsOn(day, wk.TaskLists(alice)); slices.Contains(refs, "todo") {
			t.Errorf("%s: the editor offers %v", how, refs)
		}
		if _, _, _, ok := wk.NewListAt(alice, "errands", day); ok {
			t.Errorf("%s: a plain name makes a list", how)
		}
		if _, err := wk.CreateListOp(alice, "errands", true, false, "journal", ""); err == nil {
			t.Errorf("%s: a list is made in the space", how)
		}
		if _, err := os.Stat(filepath.Join(wk.Cfg.Data, "spaces/~/alice/journal/_tasks")); err == nil {
			t.Errorf("%s: written into the space's folder", how)
		}
		if l, ok := wk.ListOnPage("todo", "spaces/~/alice/note", wk.TaskLists(alice)); !ok || l.Owner != taskmodel.UserOwner("alice") {
			t.Errorf("%s: her own page's plain name: %+v %v", how, l, ok)
		}
	}
}

// A user's folder of space files that couldn't be listed and can again,
// empty now, is read anew: her space folders are hers again, a plain name
// there her own list, though the count of files is the same (none).
func TestAPrivateSpacesFolderReadableAgainGivesBackPlainNames(t *testing.T) {
	t.Parallel()
	wk := testWiki(t, map[string]string{"spaces/~/alice/journal/day": "# Day\n\n[[tasks: list=todo]]\n"})
	withUsers(t, wk, "alice", "bob")
	mustList(t, wk, "alice", "todo", true)
	writeSpace(t, wk, "~alice/journal", "title = Journal\n")
	file := wk.StatePath(spaceFilesDir, "~alice/journal")
	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}
	unreadable(t, filepath.Dir(file))
	wk.takeSpacesNow()
	alice, day := AsUser("alice"), "spaces/~/alice/journal/day"
	if l, ok := wk.ListOnPage("todo", day, wk.TaskLists(alice)); ok {
		t.Fatalf("unreadable: the plain name is %+v", l)
	}
	if err := os.Chmod(filepath.Dir(file), 0o700); err != nil {
		t.Fatal(err)
	}
	wk.takeSpacesNow()
	if l, ok := wk.ListOnPage("todo", day, wk.TaskLists(alice)); !ok || l.Owner != taskmodel.UserOwner("alice") {
		t.Errorf("readable again: the plain name is %+v %v", l, ok)
	}
}

// unreadable: path made unreadable for the test (back at its end); skips
// where the process reads it anyway (root keeping DAC_OVERRIDE).
func unreadable(t *testing.T, path string) {
	t.Helper()
	if err := os.Chmod(path, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(path, 0o700) })
	if _, err := os.ReadFile(path); err == nil {
		t.Skip("the process reads what it may not (root): drop DAC_OVERRIDE and DAC_READ_SEARCH")
	} else if _, err := os.ReadDir(path); err == nil {
		t.Skip("the process reads what it may not (root): drop DAC_OVERRIDE and DAC_READ_SEARCH")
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
	wk := spacesWiki(t)
	writeSpace(t, wk, "~alice/journal", "title = Journal\n")
	alice := AsUser("alice")
	ref, err := wk.CreateListOp(alice, "errands", true, false, "journal", "")
	if err != nil || ref != "private/journal/errands" {
		t.Fatalf("CreateListOp: %q %v", ref, err)
	}
	if l, ok := wk.TaskLists(alice)[ref]; !ok || l.Owner != journalOwner {
		t.Errorf("the new list: %+v %v", l, ok)
	}
	if _, err := os.Stat(filepath.Join(wk.Cfg.Data, "spaces/~/alice/journal/_tasks/lists.json")); err != nil {
		t.Errorf("not kept in the journal's folder: %v", err)
	}
	if regTaken(wk.TaskFiles.ReadLists(taskmodel.UserOwner("alice")), "errands") {
		t.Error("made among alice's personal lists too")
	}
	refused := func(who Asker, space, why string) {
		t.Helper()
		before := wk.TaskFiles.ReadLists(taskmodel.UserOwner("alice"))
		if err := wk.CheckNewList(who, "stolen", true, space); err == nil {
			t.Errorf("%s: CheckNewList(%q) passes", why, space)
		}
		if _, err := wk.CreateListOp(who, "stolen", true, false, space, ""); err == nil {
			t.Errorf("%s: CreateListOp(%q) made a list", why, space)
		}
		if regTaken(wk.TaskFiles.ReadLists(journalOwner), "stolen") || len(wk.TaskFiles.ReadLists(taskmodel.UserOwner("alice")).Lists) != len(before.Lists) {
			t.Errorf("%s: written for %q", why, space)
		}
		for _, folder := range []string{"spaces/~/alice/" + space + "/_tasks", "spaces/~/" + who.Name + "/" + space + "/_tasks"} {
			if _, err := os.Stat(filepath.Join(wk.Cfg.Data, folder)); err == nil && space != "journal" {
				t.Errorf("%s: %s made", why, folder)
			}
		}
	}
	for _, who := range []Asker{AsUser("bob"), AsUser("dana"), AsUser(Visitor), {Name: "alice", NoPrivate: true}} {
		refused(who, "journal", who.Name)
	}
	for _, space := range []string{"nospace", "../alice", "journal/x", "_tasks", "@dev", "dev"} {
		refused(alice, space, "alice")
	}
	writeSpace(t, wk, "~alice/journal", "[[[\n")
	refused(alice, "journal", "unreadable")
	if err := os.Remove(wk.StatePath(spaceFilesDir, "~alice/journal")); err != nil {
		t.Fatal(err)
	}
	wk.takeSpacesNow()
	refused(alice, "journal", "removed")
	// A removed space that never had a list gets no _tasks/ folder.
	writeSpace(t, wk, "~alice/diary", "title = Diary\n")
	if err := os.Remove(wk.StatePath(spaceFilesDir, "~alice/diary")); err != nil {
		t.Fatal(err)
	}
	wk.takeSpacesNow()
	refused(alice, "diary", "removed diary")
}

// A private space's tasks are its user's own as her personal ones are:
// in her My tasks, "me" to her (an embed's assignee=me) and to no one
// else, and a rename of a tag of hers reaches them.
func TestAPrivateSpacesTasksAreItsUsersOwn(t *testing.T) {
	t.Parallel()
	wk := spacesWiki(t)
	writeSpace(t, wk, "~alice/journal", "title = Journal\n")
	journalList(t, wk, "todo")
	alice := AsUser("alice")
	var task *Task
	for _, x := range wk.TaskFiles.All(alice) {
		if x.ID == "j-todo" {
			task = x
		}
	}
	if task == nil || !wk.MineFilter(alice, wk.TaskLists(alice))(task) {
		t.Fatalf("not in alice's My tasks: %+v", task)
	}
	if !wk.AssigneeParamMatches(task, "me", alice) {
		t.Error("a journal task isn't \"me\" to alice")
	}
	if wk.AssigneeParamMatches(task, "me", AsUser("bob")) || wk.AssigneeParamMatches(task, "none", alice) {
		t.Error("a journal task is someone else's or no one's")
	}
	if !slices.Contains(wk.tagOwners(alice, false), journalOwner) {
		t.Errorf("a rename of alice's tag misses her journal: %v", wk.tagOwners(alice, false))
	}
	for _, who := range []Asker{AsUser("bob"), {Name: "alice", NoPrivate: true}} {
		if slices.Contains(wk.tagOwners(who, false), journalOwner) || slices.Contains(wk.tagOwners(who, true), journalOwner) {
			t.Errorf("%+v renames tags in alice's journal", who)
		}
	}
}
