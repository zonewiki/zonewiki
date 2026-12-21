package tasks

import (
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/shared"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/taskmodel"
)

// spaceRenamedRun: SpaceRenamedTasksLocked of owner for user, the list
// beds noted as the private space's, landed alone under the task lock,
// the page lock held (ph); how many writes it planned.
func spaceRenamedRun(t *testing.T, ph shared.PagesHeld, cn *Tasks, user access.Asker, owner access.Owner) int {
	t.Helper()
	return spaceRenamedRunOf(t, ph, cn, user, owner, []string{"beds"}, nil)
}

// spaceRenamedRunOf: spaceRenamedRun with the lists noted and rewrite
// given.
func spaceRenamedRunOf(t *testing.T, ph shared.PagesHeld, cn *Tasks, user access.Asker, owner access.Owner, lists []string, rewrite func(string) string) int {
	t.Helper()
	cn.TaskFiles.Lock()
	defer cn.TaskFiles.Unlock()
	tl, err := cn.SpaceRenamedTasksLocked(user, owner, lists, rewrite)
	if err != nil {
		t.Fatal(err)
	}
	if len(tl.Writes) == 0 {
		return 0
	}
	_, landed, err := cn.LandFiles(ph, user, nil, shared.FileWrites{Tasks: tl}, store.Landing{User: user.Name, Message: "Share this space"})
	if tl.Settle != nil {
		tl.Settle(landed.D, landed.Err)
	}
	if err != nil {
		t.Fatal(err)
	}
	return len(tl.Writes)
}

// spaceRenamedSetUp: owner's registry with the list beds (owners: its
// owners), and the task bed-1 in it as given.
func spaceRenamedSetUp(t *testing.T, cn *Tasks, owner access.Owner, owners []string, task *access.Task) {
	t.Helper()
	cn.TaskFiles.Lock()
	l := &taskfiles.List{Name: "beds", Owner: owner}
	l.SetOwners(owners)
	if _, err := pendingListsLanded(cn.TaskFiles, owner, &taskfiles.Registry{Lists: []*taskfiles.List{l}}); err != nil {
		t.Fatal(err)
	}
	cn.TaskFiles.Unlock()
	task.ID, task.Title, task.List, task.Owner = "bed-1", "Dig", "beds", owner
	listsContentWriteTasks(t, cn, owner, task)
}

func spaceRenamedTask(t *testing.T, cn *Tasks, owner access.Owner) (*access.Task, []string) {
	t.Helper()
	open, _, err := cn.TaskFiles.OwnerTasksStrict(owner)
	if err != nil || len(open) != 1 {
		t.Fatalf("%s's tasks: %v, %v", owner, open, err)
	}
	return open[0], cn.TaskFiles.ReadLists(owner).Find("beds").Owners()
}

// A private space's tasks after Share… renamed it into the made space
// garden: the list is alice's, the task shared by her and hers; a second
// run plans nothing.
func TestSpaceRenamedTasksAreSharedOnce(t *testing.T) {
	cn := listsContentOpsWiki(t)
	owner := taskmodel.SpaceOwner("garden")
	spaceRenamedSetUp(t, cn, owner, nil, &access.Task{})
	alice, ph := access.AsUser("alice"), sharedtest.HoldPages(t, cn)
	if n := spaceRenamedRun(t, ph, cn, alice, owner); n == 0 {
		t.Fatal("the first run planned nothing")
	}
	task, owners := spaceRenamedTask(t, cn, owner)
	shares := 0
	for _, h := range task.History {
		if h.Event == "shared" && h.By == "alice" {
			shares++
		}
	}
	if task.Assignee != "alice" || shares != 1 || !slices.Equal(owners, []string{"alice"}) {
		t.Fatalf("after Share: assignee %q, %d shared events, list owners %v", task.Assignee, shares, owners)
	}
	if n := spaceRenamedRun(t, ph, cn, alice, owner); n != 0 {
		t.Fatalf("a second run planned %d writes", n)
	}
}

// Share… shares only the lists its intent noted as the private space's:
// a list with no owners made in the made space after the rename (general,
// by a member's task) keeps no owners and its tasks no one's; the space's
// own addresses in a task's title are re-pointed all the same.
func TestSpaceRenamedShareLeavesListsNotNoted(t *testing.T) {
	cn := listsContentOpsWiki(t)
	owner := taskmodel.SpaceOwner("garden")
	spaceRenamedSetUp(t, cn, owner, nil, &access.Task{})
	alice, ph := access.AsUser("alice"), sharedtest.HoldPages(t, cn)
	repoint := func(s string) string { return strings.ReplaceAll(s, "Dig", "Dig deeper") }
	if n := spaceRenamedRunOf(t, ph, cn, alice, owner, []string{"general"}, repoint); n == 0 {
		t.Fatal("the title's re-pointing planned nothing")
	}
	task, owners := spaceRenamedTask(t, cn, owner)
	if task.Assignee != "" || len(owners) != 0 || task.Title != "Dig deeper" {
		t.Fatalf("a list not noted: assignee %q, list owners %v, title %q", task.Assignee, owners, task.Title)
	}
	for _, h := range task.History {
		if h.Event == "shared" {
			t.Fatalf("a task of a list not noted was shared: %+v", task.History)
		}
	}
}

// A made space's tasks after Make private renamed it into alice's private
// space: no list owners, no one's to do or follow; a second run plans
// nothing.
func TestSpaceRenamedTasksAreMadePrivateOnce(t *testing.T) {
	cn := listsContentOpsWiki(t)
	writeSpace(t, cn, "~alice/garden", "title = Garden\n")
	owner := taskmodel.PrivateSpaceOwner("alice", "garden")
	spaceRenamedSetUp(t, cn, owner, []string{"alice", "bob"}, &access.Task{Assignee: "bob", Followers: []string{"bob", "alice"}})
	alice, ph := access.AsUser("alice"), sharedtest.HoldPages(t, cn)
	if n := spaceRenamedRun(t, ph, cn, alice, owner); n == 0 {
		t.Fatal("the first run planned nothing")
	}
	task, owners := spaceRenamedTask(t, cn, owner)
	if task.Assignee != "" || len(task.Followers) != 0 || len(owners) != 0 {
		t.Fatalf("after Make private: assignee %q, followers %v, list owners %v", task.Assignee, task.Followers, owners)
	}
	if n := spaceRenamedRun(t, ph, cn, alice, owner); n != 0 {
		t.Fatalf("a second run planned %d writes", n)
	}
}

// The mark of the task files follows the store's new key, its commit
// kept, the other lines as they were; a mark without the old key's line
// is left as it is.
func TestTasksMarkIsRekeyed(t *testing.T) {
	cn := membersWiki(t)
	mark := TasksCheckedMark(map[storage.StoreKey]storage.Version{"main": "aaa", "~alice/journal": "bbb"})
	if err := os.WriteFile(cn.TasksCheckedPath(), []byte(mark), 0o666); err != nil {
		t.Fatal(err)
	}
	cn.RekeyTasksMark("~alice/journal", "journal")
	b, _ := os.ReadFile(cn.TasksCheckedPath())
	if want := TasksCheckedMark(map[storage.StoreKey]storage.Version{"main": "aaa", "journal": "bbb"}); string(b) != want {
		t.Fatalf("the mark says %q, want %q", b, want)
	}
	cn.RekeyTasksMark("~alice/journal", "other")
	if again, _ := os.ReadFile(cn.TasksCheckedPath()); string(again) != string(b) {
		t.Fatalf("a mark without the old line changed: %q", again)
	}
}

// A space's lists followed after its rename: by who sees it there, under
// its new owner; anyone else lets go of them.
func TestSpaceListFollowsStayWithWhoSeesTheSpace(t *testing.T) {
	cn := listsContentOpsWiki(t)
	from, to := taskmodel.SpaceOwner("garden"), taskmodel.PrivateSpaceOwner("alice", "garden")
	other := shared.ListFollowKey(taskmodel.SpaceOwner("dev"), "beds")
	for _, user := range []string{"alice", "bob"} {
		cn.ChangeWatches(user, func(w *shared.Watched) bool {
			w.Lists = map[string]string{shared.ListFollowKey(from, "beds"): "2026-01-01", other: "2026-01-02"}
			return true
		})
	}
	if !cn.SpaceListFollowsMoved(from, to) {
		t.Error("the follows moved answer not all carried")
	}
	want := map[string]map[string]string{
		"alice": {shared.ListFollowKey(to, "beds"): "2026-01-01", other: "2026-01-02"},
		"bob":   {other: "2026-01-02"},
	}
	for user, lists := range want {
		if got := cn.WatchesOf(user).Lists; !maps.Equal(got, lists) {
			t.Errorf("%s follows %v, want %v", user, got, lists)
		}
	}
}

// A mark of the task files that can't be read is taken away (the next
// start reads every task file again), never kept beside a rekeyed store.
func TestTasksMarkUnreadableIsRemoved(t *testing.T) {
	cn := membersWiki(t)
	if err := os.Mkdir(cn.TasksCheckedPath(), 0o777); err != nil {
		t.Fatal(err)
	}
	cn.RekeyTasksMark("~alice/journal", "journal")
	if _, err := os.Lstat(cn.TasksCheckedPath()); !os.IsNotExist(err) {
		t.Fatalf("an unreadable mark is still there: %v", err)
	}
}

// Share… leaves a noted list that has owners already as it is: its
// owners kept, its tasks not shared again.
func TestSpaceRenamedShareLeavesAnOwnedList(t *testing.T) {
	cn := listsContentOpsWiki(t)
	owner := taskmodel.SpaceOwner("garden")
	spaceRenamedSetUp(t, cn, owner, []string{"bob"}, &access.Task{Assignee: "bob"})
	alice, ph := access.AsUser("alice"), sharedtest.HoldPages(t, cn)
	if n := spaceRenamedRun(t, ph, cn, alice, owner); n != 0 {
		t.Fatalf("an owned list planned %d writes", n)
	}
	task, owners := spaceRenamedTask(t, cn, owner)
	if task.Assignee != "bob" || !slices.Equal(owners, []string{"bob"}) {
		t.Fatalf("an owned list: assignee %q, list owners %v", task.Assignee, owners)
	}
	for _, h := range task.History {
		if h.Event == "shared" {
			t.Fatalf("a task of an owned list was shared: %+v", task.History)
		}
	}
}

// After Share… the private space's lists followed by its user are
// followed in the made space under its owner; a list of another space
// stays as it is.
func TestSpaceListFollowsMoveIntoTheMadeSpace(t *testing.T) {
	cn := listsContentOpsWiki(t)
	writeSpace(t, cn, "garden", "members = alice:owns, bob\n")
	from, to := taskmodel.PrivateSpaceOwner("alice", "garden"), taskmodel.SpaceOwner("garden")
	other := shared.ListFollowKey(taskmodel.SpaceOwner("dev"), "beds")
	cn.ChangeWatches("alice", func(w *shared.Watched) bool {
		w.Lists = map[string]string{shared.ListFollowKey(from, "beds"): "2026-01-01", other: "2026-01-02"}
		return true
	})
	cn.SpaceListFollowsMoved(from, to)
	want := map[string]string{shared.ListFollowKey(to, "beds"): "2026-01-01", other: "2026-01-02"}
	if got := cn.WatchesOf("alice").Lists; !maps.Equal(got, want) {
		t.Errorf("alice follows %v, want %v", got, want)
	}
}

// A user whose follows can't be written keeps them, and the move of the
// lists' follows answers not all carried (its space's move stays open).
func TestSpaceListFollowsNotWrittenAnswerLeft(t *testing.T) {
	cn := listsContentOpsWiki(t)
	from, to := taskmodel.SpaceOwner("garden"), taskmodel.PrivateSpaceOwner("alice", "garden")
	cn.ChangeWatches("bob", func(w *shared.Watched) bool {
		w.Lists = map[string]string{shared.ListFollowKey(from, "beds"): "2026-01-01"}
		return true
	})
	bobs := cn.WatchPath("bob")
	if err := os.Remove(bobs); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(bobs, "x"), 0o777); err != nil { // no file can be written there
		t.Fatal(err)
	}
	if cn.SpaceListFollowsMoved(from, to) {
		t.Error("bob's follows not written, and the move answers all carried")
	}
}
