package access

import (
	"slices"
	"testing"
	"zonewiki/internal/place"
	"zonewiki/internal/store"
	"zonewiki/internal/taskmodel"
)

// Whose a path, a task's files and a page's lists are, where it can't be
// told, is no one's, never the main space's, in both stores (the names'
// "SQLite" has the gate run them there): what would read as main's is seen
// by everyone.

// whoseClosedAccess: placeSpacedAccess with a store of every owner, its
// task files read whole, and dev's task t1.
func whoseClosedAccess(t *testing.T) *Access {
	t.Helper()
	ac := placeSpacedAccess(t)
	layoutRulesEveryStore(t, ac)
	tasks := oneTaskJSON
	accessByHand(t, ac, "dev/_tasks/tasks.json", &tasks)
	if !ac.SeesTaskCopy(AsUser("alice"), "t1", taskmodel.SpaceOwner("dev")) {
		t.Fatal("alice doesn't see the files of dev's t1")
	}
	return ac
}

// An id no task has is a new task's, its files its claimant's, only where
// the files the task store reads are all the wiki's task files: while it
// reads dev's elsewhere, or can't read them, the files are no one's, as
// dev's task's are.
func TestAnAbsentTaskIsNoFreeIDOnSQLiteToo(t *testing.T) {
	const claimed = "0a1b2c3d-0000-4000-8000-00000000aaaa"
	ac := whoseClosedAccess(t)
	alice, dev := AsUser("alice"), taskmodel.SpaceOwner("dev")
	if !ac.ClaimUnsaved(alice, claimed) || !ac.SeesTaskCopy(alice, claimed, taskmodel.UserOwner("alice")) {
		t.Fatal("alice's claimed files aren't hers")
	}
	noOnes := func(when string) {
		t.Helper()
		for id, owner := range map[string]Owner{"t1": dev, claimed: taskmodel.UserOwner("alice")} {
			if ac.SeesTaskCopy(alice, id, owner) || ac.SeesTaskFiles(alice, id) {
				t.Errorf("%s: alice sees the files of %s", when, id)
			}
		}
	}
	own := ac.TaskFiles.Folder
	ac.TaskFiles.Folder = func(o Owner) string {
		if o == dev {
			return "design" // a store there is, without t1
		}
		return own(o)
	}
	noOnes("dev's tasks read elsewhere")
	ac.TaskFiles.Folder = own
	broken := "{"
	accessByHand(t, ac, "dev/_tasks/tasks.json", &broken)
	noOnes("dev's tasks unread")
}

// A claimed id's files are kept in no folder while the task store keeps
// its claimant's files elsewhere than the layout, though it reads no owner
// so (taskOwnerOnLayout); nor are those of an owner no store keeps.
func TestTaskFilesOfAnOwnerOffTheLayoutKeptNowhereOnSQLiteToo(t *testing.T) {
	const claimed = "0a1b2c3d-0000-4000-8000-00000000dddd"
	ac := whoseClosedAccess(t)
	if folder, ok := ac.KeptFolder(place.PlaceOfTask(claimed, taskmodel.UserOwner("alice"))); !ok || folder != "~/alice/home/_tasks/files/"+claimed+"/_assets" {
		t.Fatalf("alice's claimed id is kept in %q %v", folder, ok)
	}
	users, own := ac.TaskFiles.Users, ac.TaskFiles.Folder
	ac.TaskFiles.Users = func() []string { return slices.DeleteFunc(users(), func(u string) bool { return u == "alice" }) }
	ac.TaskFiles.Folder = func(o Owner) string {
		if o == taskmodel.UserOwner("alice") {
			return "design"
		}
		return own(o)
	}
	if folder, ok := ac.KeptFolder(place.PlaceOfTask(claimed, taskmodel.UserOwner("alice"))); ok {
		t.Errorf("kept in %q while the task store keeps alice's files elsewhere", folder)
	}
	for _, owner := range []Owner{taskmodel.UserOwner(store.Visitor), taskmodel.PrivateSpaceOwner("alice", "home"), {}} {
		if folder, ok := taskFilesKept(owner, claimed); ok || folder != "" {
			t.Errorf("the files of %q, whom no store keeps, are kept in %q", owner, folder)
		}
	}
}

// A page of no one's names no one's lists, never the shared ones, and a
// rel no store holds counts as in the tasks' folder, which no visitor sees.
func TestAPathOfNoOnesNamesNoListsOnSQLiteToo(t *testing.T) {
	ac := whoseClosedAccess(t)
	if ac.ListsOwnerAt("main/x") != taskmodel.SharedOwner() || ac.inTasksFolder("main/x") {
		t.Fatal("main's page: not the shared lists', or in the tasks' folder")
	}
	writeSpace(t, ac, "~alice/journal", "title = \"broken\n[\n")
	for _, rel := range []string{"x", "main//x", "Main/x", "spaces/dev/x", "~/ghost/home/x", "~/alice/trips/x", "~/alice/journal/x"} {
		if got := ac.ListsOwnerAt(rel); got != (Owner{}) {
			t.Errorf("%s names the lists of %q, want no one's", rel, got)
		}
	}
	for _, rel := range []string{"x", "main//x", "Main/x", "spaces/dev/x", "_tasks/tasks.json", "main/_tasks/tasks.json"} {
		if !ac.inTasksFolder(rel) {
			t.Errorf("%s: outside the tasks' folder", rel)
		}
	}
}

// The watch keys no place has are spaces/ (in any case) and spaces/~/, as
// addresses spell them: the watch says there only what its user sees.
func TestTheSpacesFolderKeysOfAWatch(t *testing.T) {
	t.Parallel()
	for key, want := range map[string]bool{
		"spaces/": true, "Spaces/": true, "ſpaces/": true, "spaces/~/": true, "Spaces/~/": true,
		"spaces": false, "spaces/~": false, "spaces//": false, "spaces/dev/": false, "spaces/~/alice/": false,
		"~/": false, "/": false, "": false, "dev/": false, "main/": false,
	} {
		if got := SpacesFolderKey(key); got != want {
			t.Errorf("SpacesFolderKey(%q) = %v, want %v", key, got, want)
		}
	}
}
