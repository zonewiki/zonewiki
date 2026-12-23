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
	if folder, ok := ac.KeptFolder(place.PlaceOfTask("t1")); !ok || folder != "dev/_tasks/files/t1/_assets" {
		t.Fatalf("t1's files are kept in %q %v, want dev's folder", folder, ok)
	}
	return ac
}

// A task missing from the files the task store reads is a free id, its
// files main's, only where those are all the wiki's task files: while the
// store reads dev's elsewhere, or can't read one, no folder keeps any.
func TestAnAbsentTaskIsNoFreeIDOnSQLiteToo(t *testing.T) {
	const free = "0a1b2c3d-0000-4000-8000-00000000aaaa"
	ac := whoseClosedAccess(t)
	if folder, ok := ac.KeptFolder(place.PlaceOfTask(free)); !ok || folder != "main/_tasks/files/"+free+"/_assets" {
		t.Fatalf("a free id's files are kept in %q %v, want main's folder", folder, ok)
	}
	own := ac.TaskFiles.Folder
	ac.TaskFiles.Folder = func(o Owner) string {
		if o == taskmodel.SpaceOwner("dev") {
			return "design" // a store there is, without t1
		}
		return own(o)
	}
	for _, id := range []string{"t1", free} {
		if folder, ok := ac.KeptFolder(place.PlaceOfTask(id)); ok {
			t.Errorf("%s: kept in %q while dev's tasks are read elsewhere", id, folder)
		}
	}
	ac.TaskFiles.Folder = own
	broken := "{"
	accessByHand(t, ac, "dev/_tasks/tasks.json", &broken)
	for _, id := range []string{"t1", free} {
		if folder, ok := ac.KeptFolder(place.PlaceOfTask(id)); ok {
			t.Errorf("%s: kept in %q while dev's tasks can't be read", id, folder)
		}
	}
}

// A claimed id's files are kept in no folder while the task store keeps
// its claimant's files elsewhere than the layout, though it reads no owner
// so (taskOwnerOnLayout); nor are those of an owner no store keeps.
func TestTaskFilesOfAnOwnerOffTheLayoutKeptNowhereOnSQLiteToo(t *testing.T) {
	const claimed = "0a1b2c3d-0000-4000-8000-00000000dddd"
	ac := whoseClosedAccess(t)
	if !ac.ClaimUnsaved(AsUser("alice"), claimed) {
		t.Fatal("a free id isn't claimed")
	}
	if folder, ok := ac.KeptFolder(place.PlaceOfTask(claimed)); !ok || folder != "~/alice/home/_tasks/files/"+claimed+"/_assets" {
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
	if folder, ok := ac.KeptFolder(place.PlaceOfTask(claimed)); ok {
		t.Errorf("kept in %q while the task store keeps alice's files elsewhere", folder)
	}
	for _, owner := range []Owner{taskmodel.UserOwner(store.Visitor), taskmodel.PrivateSpaceOwner("alice", "home"), {}} {
		if folder, ok := taskFilesKept(ac.Layout(), owner, claimed); ok || folder != "" {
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
