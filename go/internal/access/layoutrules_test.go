package access

import (
	"os"
	"path/filepath"
	"testing"
	"zonewiki/internal/place"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/taskmodel"
)

// The name rules the store keeps from its first open read the layout on
// every call, as Access.SafeSlug does: the rules handed before a flip
// name nothing under a layout that is neither, and a space's paths again
// once it is SpaceStores.
func TestLayoutRulesFollowAFlipAfterTheFirstOpen(t *testing.T) {
	ac := spacesWiki(t)
	ac.PageStore() // the first OpenPages
	rules := ac.pageRules()
	check := func(when string, want map[string]bool) {
		t.Helper()
		for slug, ok := range want {
			if got := rules.PageOK(slug); got != ok {
				t.Errorf("%s: PageOK(%q) = %v", when, slug, got)
			}
			if _, got := ac.SafeSlug(slug); got != ok {
				t.Errorf("%s: SafeSlug(%q) = %v", when, slug, got)
			}
			if got := rules.FileOK(slug + ".md"); got != ok {
				t.Errorf("%s: FileOK(%q) = %v", when, slug+".md", got)
			}
		}
	}
	spaced := map[string]bool{"spaces/~/alice/x": false, "~/alice/home/x": true, "main/index": true}
	check("SpaceStores", spaced)
	ac.SplitStores(place.StoreLayout(9), nil)
	if rules.PageOK("~/alice/home/x") || rules.PageOK("spaces/~/alice/x") {
		t.Error("a layout that is neither: a user's page named")
	}
	for _, rel := range []string{"_tasks/tasks.json", "main/_tasks/tasks.json", "spaces/~/_tasks/tasks.json", "_assets/x.png"} {
		if rules.FileOK(rel) {
			t.Errorf("a layout that is neither: FileOK(%q)", rel)
		}
	}
	ac.SplitStores(place.SpaceStores, []storage.StoreKey{"main", "dev", "~/alice/home"})
	check("SpaceStores again", spaced)
}

// _tasks/ at the top is the shared owner's under OneStore alone: under
// SpaceStores it is no one's, and main/_tasks/ is shared; at the task
// store (FileOwner, ListsOwner), and at the file rule.
func TestLayoutRulesTopTasksAreMainsFolders(t *testing.T) {
	ac := placeSpacedAccess(t)
	rules := ac.pageRules()
	shared := taskmodel.SharedOwner()
	for rel, want := range map[string]bool{
		"_tasks/tasks.json": false, "_tasks/lists.json": false, "_tasks/lists/x/tasks.json": false,
		"main/_tasks/tasks.json": true, "main/_tasks/lists.json": true, "main/_tasks/lists/x/closed.json": true,
		"/_tasks/tasks.json": false, "main//_tasks/tasks.json": false, "spaces/~/_tasks/tasks.json": false,
	} {
		file, fok := ac.TaskFiles.FileOwner(rel)
		list, lok := ac.TaskFiles.ListsOwner(rel)
		if got := fok && file == shared || lok && list == shared; got != want {
			t.Errorf("SpaceStores: %q shared %v (file %q %v, lists %q %v)", rel, got, file, fok, list, lok)
		}
		if !want && (fok || lok) {
			t.Errorf("SpaceStores: %q has an owner", rel)
		}
		if got := rules.FileOK(rel); got != want {
			t.Errorf("SpaceStores: FileOK(%q) = %v", rel, got)
		}
	}
	if o, ok := ac.TaskFiles.FileOwner("dev/_tasks/tasks.json"); !ok || o != taskmodel.SpaceOwner("dev") {
		t.Errorf("dev's task file: %q %v", o, ok)
	}
	ac.SplitStores(place.OneStore, nil)
	for _, rel := range []string{"_tasks/tasks.json", "_tasks/lists.json"} {
		file, fok := ac.TaskFiles.FileOwner(rel)
		list, lok := ac.TaskFiles.ListsOwner(rel)
		if !(fok && file == shared || lok && list == shared) || !rules.FileOK(rel) {
			t.Errorf("OneStore: %q isn't the shared owner's", rel)
		}
	}
	for _, rel := range []string{"main/_tasks/tasks.json", "/_tasks/tasks.json", "/_tasks/lists.json", "spaces/~/_tasks/tasks.json"} {
		_, fok := ac.TaskFiles.FileOwner(rel)
		_, lok := ac.TaskFiles.ListsOwner(rel)
		if fok || lok || rules.FileOK(rel) {
			t.Errorf("OneStore: %q has an owner", rel)
		}
	}
}

// Under SpaceStores an upload's folder is a store's: spaces/_assets/x and
// the top's _assets are refused, main's, dev's and a user's taken.
func TestLayoutRulesRefuseUploadsInNoStore(t *testing.T) {
	ac := placeSpacedAccess(t)
	rules := ac.pageRules()
	for rel, want := range map[string]bool{
		"spaces/_assets/x": false, "spaces/_assets/x.png": false, "_assets/x.png": false, "spaces/dev/_assets/x.png": false,
		"Dev/_assets/x.png": false, "dev/../main/_assets/x.png": false,
		"main/_assets/x.png": true, "dev/_assets/x.png": true, "~/alice/home/_assets/x.png": true,
		"main/_tasks/files/t1/_assets/x.png": true, "dev/_tasks/files/-t/_assets/x.png": false,
	} {
		if got := rules.FileOK(rel); got != want {
			t.Errorf("FileOK(%q) = %v, want %v", rel, got, want)
		}
	}
}

// The task store keeps its files where the layout says (Folder): under
// SpaceStores dev's in dev/_tasks, so its tasks' folder is judged by who
// sees its tasks (inPlaceTasks, SeesTasksAt): never by the place
// alone; a closed space's owner reads none of it, nor its page.
func TestLayoutRulesTaskFolderIsTheLayouts(t *testing.T) {
	ac := placeSpacedAccess(t)
	dev := place.Place{Kind: place.OfSpace, Name: "dev"}
	if got, want := ac.TaskFiles.Dir(taskmodel.SpaceOwner("dev")), filepath.Join(ac.Cfg.Data, "dev", "_tasks"); got != want {
		t.Errorf("dev's tasks in %q, want %q", got, want)
	}
	if got, want := ac.TaskFiles.Dir(taskmodel.SharedOwner()), filepath.Join(ac.Cfg.Data, "main", "_tasks"); got != want {
		t.Errorf("the shared tasks in %q, want %q", got, want)
	}
	if !ac.inPlaceTasks("dev/_tasks/tasks.json", dev) || ac.inPlaceTasks("spaces/dev/_tasks/tasks.json", dev) {
		t.Error("dev's task folder isn't dev/_tasks")
	}
	for _, ended := range []bool{false, true} {
		text := "title = Dev\nmembers = alice:owns\n"
		if ended {
			text += "ended = true\n"
		}
		writeSpace(t, ac, "dev", text)
		if got := ac.CanSeePath(AsUser("alice"), "dev/_tasks/tasks.json"); got == ended {
			t.Errorf("ended %v: alice sees dev's task file: %v", ended, got)
		}
		if got := ac.CanSeePath(AsUser("alice"), "dev/x.md"); got == ended {
			t.Errorf("ended %v: alice sees dev's page: %v", ended, got)
		}
	}
}

// A task's files under SpaceStores are seen in its own space's folder
// alone: a main task's files in dev's folder are no one's, to a member of
// both too; in main's they are.
func TestLayoutRulesAnotherSpacesTaskFilesInDevAreNoOnes(t *testing.T) {
	ac := placeSpacedAccess(t)
	layoutRulesEveryStore(t, ac)
	const id = "0b6e4f2a-1c3d-4e5f-8a9b-0c1d2e3f4a5b"
	writeTasks(t, ac, taskmodel.SharedOwner(), &Task{ID: id, Title: "Main's", Owner: taskmodel.SharedOwner()})
	alice := AsUser("alice")
	dev := place.Place{Kind: place.OfSpace, Name: "dev"}
	if !ac.SeesTaskFiles(alice, id) {
		t.Fatal("alice doesn't see main's task")
	}
	if ac.seesTaskFilesAt(alice, id, dev) || ac.CanSeePath(alice, "dev/_tasks/files/"+id+"/_assets/a.png") {
		t.Error("alice sees main's task's files in dev's folder")
	}
	if !ac.seesTaskFilesAt(alice, id, place.Everyone()) || !ac.CanSeePath(alice, "main/_tasks/files/"+id+"/_assets/a.png") {
		t.Error("alice doesn't see main's task's files in main's folder")
	}
}

// layoutRulesEveryStore: ac (placeSpacedAccess) split again with a store
// of every owner membersWiki has, each folder made, so a strict read of
// every task file (FindStrict) finds each store there; a wiki kept whole in
// another store, never split, on its one store "" again, as TakeFolder has it.
func layoutRulesEveryStore(t *testing.T, ac *Access) {
	t.Helper()
	if store.OpenerInUse() != nil {
		ac.SplitStores(place.SpaceStores, []storage.StoreKey{""})
		return
	}
	keys := []storage.StoreKey{"main", "~/alice/journal", "dev", "ops", "design", "product", "old"}
	for _, u := range []string{"alice", "bob", "carol", "dana", "vera", "erin", "frank"} {
		keys = append(keys, storage.StoreKey("~/"+u+"/home"))
	}
	for _, k := range keys {
		if err := os.MkdirAll(filepath.Join(ac.Cfg.Data, filepath.FromSlash(string(k))), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	ac.SplitStores(place.SpaceStores, keys)
}
