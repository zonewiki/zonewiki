package wiki

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"zonewiki/internal/settingsfile"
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

// Until a private space has lists of its own (P2a), a plain list name on
// one of its pages means its user's own list, as before: the list an embed
// shows, the one a plain name makes, the address the editor offers, a
// rename of that list rewriting it, and a move of the page from the
// personal space leaving it as it is.
func TestAPlainListNameInAPrivateSpaceIsStillTheUsersOwn(t *testing.T) {
	t.Parallel()
	wk := testWiki(t, map[string]string{
		"spaces/~/alice/journal/day": "# Day\n\n[[tasks: list=todo]]\n",
		"spaces/~/alice/note":        "# Note\n\n[[tasks: list=todo]]\n",
	})
	withUsers(t, wk, "alice", "bob")
	writeSpace(t, wk, "~alice/journal", "title = Journal\n")
	mustList(t, wk, "alice", "todo", true)
	alice, day := AsUser("alice"), "spaces/~/alice/journal/day"
	lists := wk.TaskLists(alice)
	if l, ok := wk.ListOnPage("todo", day, lists); !ok || l.Owner != taskmodel.UserOwner("alice") {
		t.Errorf("the embed shows %+v %v", l, ok)
	}
	if !slices.Contains(wk.ListRefsOn(day, lists), "todo") {
		t.Errorf("the editor offers %v", wk.ListRefsOn(day, lists))
	}
	if _, private, _, ok := wk.NewListAt(alice, "errands", day); !ok || !private {
		t.Errorf("a plain name makes no list of hers: %v %v", private, ok)
	}
	wk.PagesMu.Lock()
	defer wk.PagesMu.Unlock()
	if _, err := wk.RenameListOp(alice, "private/todo", "chores", ""); err != nil {
		t.Fatal(err)
	}
	if text, _ := ReadText(wk.SafePath(day)); !strings.Contains(text, "[[tasks: list=chores]]") {
		t.Errorf("the rename left the journal's page: %s", text)
	}
	if _, _, err := wk.RenamePageOp(alice, "spaces/~/alice/note", "spaces/~/alice/journal/note", "", ""); err != nil {
		t.Fatal(err)
	}
	if text, _ := ReadText(wk.SafePath("spaces/~/alice/journal/note")); !strings.Contains(text, "[[tasks: list=chores]]") {
		t.Errorf("the move rewrote the page: %s", text)
	}
}
