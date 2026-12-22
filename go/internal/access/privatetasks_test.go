package access

import (
	"fmt"
	"path"
	"slices"
	"testing"
	"zonewiki/internal/place"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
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
	ac := spacesWiki(t)
	writeSpace(t, ac, "~alice/journal", "title = Journal\n")
	if got := place.OneStore.OwnerFolder(journalOwner); got != "spaces/~/alice/journal" { // the one tree's folder
		t.Fatalf("OwnerFolder: %q", got)
	}
	want := place.Place{Kind: place.OfUser, Name: "alice", Space: "journal"}
	if got := ac.OwnerPlace(journalOwner); got != want {
		t.Errorf("OwnerPlace: %+v", got)
	}
	if got, ok := want.TasksOwner(); got != journalOwner || !ok {
		t.Errorf("tasksOwner of the journal's place: %q %v", got, ok)
	}
	if got, ok := ac.PlaceOf("~/alice/journal/_tasks/tasks.json").TasksOwner(); got != journalOwner || !ok {
		t.Errorf("tasksOwner of the journal's task file: %q %v", got, ok)
	}
	if got, ok := ac.TaskFiles.FileOwner("~/alice/journal/_tasks/tasks.json"); got != journalOwner || !ok {
		t.Errorf("FileOwner: %q %v", got, ok)
	}
	alice := AsUser("alice")
	ac.TaskFiles.Lock()
	err := ac.TaskFiles.WriteOpenLocked(alice, []*Task{{ID: "j1", Title: "day", Owner: journalOwner}}, "Add day")
	ac.TaskFiles.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	if err := accessStat(ac, "~/alice/journal/_tasks/tasks.json"); err != nil {
		t.Errorf("not written in the journal's folder: %v", err)
	}
	if err := accessStat(ac, "~/alice/home/_tasks/tasks.json"); err == nil {
		t.Error("written into alice's personal _tasks/")
	}
}

// An owner whose user or space part is no valid name gets no folder in
// any place (OwnerFolder: only the one no one sees) and no place anyone
// sees, so it round-trips with FolderOwner for valid names alone and never
// falls back to alice's own folder.
func TestABadlySpelledPrivateSpaceOwnerHasNoFolder(t *testing.T) {
	t.Parallel()
	ac := spacesWiki(t)
	writeSpace(t, ac, "~alice/journal", "title = Journal\n")
	for _, o := range []Owner{
		taskmodel.ParseOwner("alice/../x"), taskmodel.PrivateSpaceOwner("alice", ".."), taskmodel.PrivateSpaceOwner("alice", "_tasks"), taskmodel.PrivateSpaceOwner("alice", ".zone"), taskmodel.PrivateSpaceOwner("alice", "Journal"), taskmodel.ParseOwner("alice/a/b"), taskmodel.ParseOwner("../alice/j"),
		taskmodel.PrivateSpaceOwner("alice", "index"), taskmodel.ParseOwner("alice/"), taskmodel.ParseOwner("alice/journal/"), taskmodel.ParseOwner("alice//journal"), taskmodel.PrivateSpaceOwner("Alice", "journal"), taskmodel.PrivateSpaceOwner("_visitor", "journal"),
	} {
		if got := place.OneStore.OwnerFolder(o); got != place.NoOwnersFolder {
			t.Errorf("OwnerFolder(%q): %q", o, got)
		}
		if p := ac.OwnerPlace(o); p.Kind != place.OfNoOne {
			t.Errorf("OwnerPlace(%q): %+v", o, p)
		}
		if ac.CanSeeTask(AsUser("alice"), &Task{Owner: o}) || slices.Contains(ac.TaskFiles.Owners(AsUser("alice")), o) {
			t.Errorf("alice has the tasks of %q", o)
		}
	}
	if p := ac.PlaceOf(place.NoOwnersFolder + "/_tasks/tasks.json"); p.Kind != place.OfNoOne {
		t.Errorf("the no one's folder is seen: %+v", p)
	}
	if got, ok := place.OneStore.FolderOwner(place.NoOwnersFolder); ok {
		t.Errorf("FolderOwner of the no one's folder: %q", got)
	}
	for _, o := range []Owner{journalOwner, taskmodel.UserOwner("alice"), taskmodel.SpaceOwner("dev")} {
		if back, ok := place.OneStore.FolderOwner(place.OneStore.OwnerFolder(o)); back != o || !ok {
			t.Errorf("%q doesn't round-trip: %q %v", o, back, ok)
		}
	}
}

// Alice alone has her private space's tasks among hers: not bob, not an
// admin, not a visitor, not her connection without Private; and none of
// them sees a task kept there.
func TestAPrivateSpacesTasksAreItsUsersAlone(t *testing.T) {
	t.Parallel()
	ac := spacesWiki(t)
	writeSpace(t, ac, "~alice/journal", "title = Journal\n")
	task := &Task{ID: "j1", Owner: journalOwner}
	if !slices.Contains(ac.TaskFiles.Owners(AsUser("alice")), journalOwner) || !ac.CanSeeTask(AsUser("alice"), task) {
		t.Fatal("alice hasn't her journal's tasks")
	}
	for _, who := range []Asker{AsUser("bob"), AsUser("dana"), AsUser(store.Visitor), {Name: "alice", NoPrivate: true}} {
		if slices.Contains(ac.TaskFiles.Owners(who), journalOwner) {
			t.Errorf("%+v has alice's journal among its owners", who)
		}
		if ac.CanSeeTask(who, task) {
			t.Errorf("%+v sees a task of alice's journal", who)
		}
	}
	spellings := []Owner{journalOwner, taskmodel.PrivateSpaceOwner("alice", "Journal"), taskmodel.PrivateSpaceOwner("Alice", "journal"), taskmodel.ParseOwner("alice/journal/x"), taskmodel.ParseOwner("alice/../alice/journal"), taskmodel.ParseOwner("alice//journal"), taskmodel.ParseOwner("alice/journal/"), taskmodel.ParseOwner("alice/journal/_tasks")}
	for _, who := range []Asker{AsUser("bob"), AsUser("dana"), AsUser(store.Visitor), {Name: "alice", NoPrivate: true}} {
		for _, o := range spellings {
			if ac.CanSeeTask(who, &Task{Owner: o}) {
				t.Errorf("%+v sees a task of %q", who, o)
			}
		}
	}
	for _, o := range spellings[1:] {
		if ac.CanSeeTask(AsUser("alice"), &Task{Owner: o}) {
			t.Errorf("alice sees a task of %q, no space of hers", o)
		}
	}
	if !slices.Contains(ac.TaskFiles.EveryOwner(), journalOwner) {
		t.Error("EveryOwner misses alice's journal")
	}
}

// Without the space's file, or with one that can't be read, the owner is
// no one's: not among alice's, not seen, not in EveryOwner, and its files
// are left as they are (never read as her personal ones).
func TestAPrivateSpaceWithoutItsFileHasNoTasks(t *testing.T) {
	t.Parallel()
	for name, text := range map[string]*string{"no file": nil, "empty": ptr(""), "unreadable": ptr("[[[\n")} {
		ac := spacesWiki(t)
		if text != nil {
			writeSpace(t, ac, "~alice/journal", *text)
		}
		writeTasks(t, ac, journalOwner, &Task{ID: "j1", Title: "kept"})
		alice := AsUser("alice")
		if slices.Contains(ac.TaskFiles.Owners(alice), journalOwner) || slices.Contains(ac.TaskFiles.EveryOwner(), journalOwner) {
			t.Errorf("%s: the journal is an owner", name)
		}
		if ac.SeesTasksAt(alice, ac.OwnerPlace(journalOwner)) || ac.CanSeeTask(alice, &Task{Owner: journalOwner}) {
			t.Errorf("%s: alice sees the journal's tasks", name)
		}
		for _, task := range ac.TaskFiles.All(alice) {
			if task.ID == "j1" {
				t.Errorf("%s: the journal's task is read as %q's", name, task.Owner)
			}
		}
		kept := 0 // on git no store of the space to read them from
		if store.OpenerInUse() != nil {
			kept = 1 // the one database holds the file still, left as it is
		}
		if err := accessStat(ac, "~/alice/journal/_tasks/tasks.json"); err != nil {
			t.Errorf("%s: the journal's file isn't left as it was: %v", name, err)
		}
		if got := ac.TaskFiles.OpenOf(journalOwner); len(got) != kept {
			t.Errorf("%s: the journal's file holds %d tasks, want %d", name, len(got), kept)
		}
	}
}

// A made space whose file is written in a request is among that request's
// owners (Groups under the settings it runs under).
func TestASpaceMadeInARequestIsItsOwnerThere(t *testing.T) {
	t.Parallel()
	ac := spacesWiki(t)
	whileHeld(t, ac, func() {
		writeSpaceFile(t, ac, "garden", "members = alice:owns\n")
	}, func() {
		under := AsUser("alice")
		under.Under = ac.LatestSettings()
		if !slices.Contains(ac.TaskFiles.Owners(under), taskmodel.SpaceOwner("garden")) {
			t.Error("the request that made garden hasn't its tasks")
		}
		if slices.Contains(ac.TaskFiles.Owners(AsUser("alice")), taskmodel.SpaceOwner("garden")) {
			t.Error("another request has garden before the change is in effect")
		}
	})
}

func ptr[T any](v T) *T { return &v }

// The task files of every owner the task store reads for anyone (the main
// space's, a user's, a group's, a private space's) are files the store
// names and the task store takes for its own (taskfiles.TaskRel of its
// FolderOwner, storage.CleanRel, the file rule): else every strict read of that
// owner's tasks is refused, and a registry read of it drops every list.
func TestEveryOwnersTaskFilesAreTheStores(t *testing.T) {
	t.Parallel()
	ac := spacesWiki(t)
	writeSpace(t, ac, "~alice/journal", "title = Journal\n")
	kinds := map[string]bool{}
	for _, owners := range [][]Owner{ac.TaskFiles.Owners(AsUser("alice")), ac.TaskFiles.Owners(AsUser("bob")), ac.TaskFiles.Owners(AsUser("carol")), ac.TaskFiles.EveryOwner()} {
		for _, o := range owners {
			_, group := o.Group()
			_, spaced := o.Space()
			_, user := o.User()
			kinds[fmt.Sprint(o == taskmodel.SharedOwner(), group, spaced, user)] = true
			for _, name := range []string{"tasks.json", "closed-2025-01.json", "lists.json", "lists/shop/tasks.json"} {
				rel := path.Join(ac.TaskFiles.Folder(o), taskfiles.DirName, name)
				if !storage.CleanRel(rel) || !taskfiles.TaskRel(rel, ac.TaskFiles.FolderOwner) || !ac.pageRules().FileOK(rel) {
					t.Errorf("%q's %s: %q isn't a task file the store names", o, name, rel)
				}
			}
		}
	}
	if len(kinds) != 4 {
		t.Errorf("owner kinds seen: %v; want the main space's, a user's, a group's, a private space's", kinds)
	}
}

// A task's files are kept in its folder of its space's _tasks/files; an id
// that is no folder's name (place.TaskFolderRE) keeps none: "../lists"
// would make its uploads folder a list's folder, "_assets".
func TestATaskIdThatIsNoFolderKeepsNoFiles(t *testing.T) {
	t.Parallel()
	ac := spacesWiki(t)
	if got, ok := ac.KeptFolder(place.PlaceOfTask("t1")); !ok || got != "main/_tasks/files/t1/_assets" {
		t.Errorf("t1: %q %v", got, ok)
	}
	for _, id := range []string{"..", "../lists", "x/../../lists", ""} {
		if got, ok := ac.KeptFolder(place.PlaceOfTask(id)); ok {
			t.Errorf("%q keeps files in %q", id, got)
		}
	}
}
