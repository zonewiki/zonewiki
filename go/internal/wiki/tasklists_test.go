package wiki

import (
	"os"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/people"
	"zonewiki/internal/shared"
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/taskmodel"
)

// writeTasks writes owner's open tasks as a file edited by hand has them.
func writeTasks(t *testing.T, wk *Wiki, owner access.Owner, tasks ...*access.Task) {
	t.Helper()
	if err := taskfiles.Write(wk.Access.TaskFiles.OpenPath(owner), tasks, false); err != nil {
		t.Fatal(err)
	}
}

func oldTask(id, title string, tags ...string) *access.Task {
	return &access.Task{ID: id, Title: title, Tags: tags, CreatedAt: "2026-01-01T10:00:00"}
}

// writeRegistry writes owner's lists.json as written by hand.
func writeRegistry(t *testing.T, wk *Wiki, owner access.Owner, text string) {
	t.Helper()
	if err := os.MkdirAll(wk.Access.TaskFiles.Dir(owner), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(wk.Access.TaskFiles.ListsPath(owner), []byte(text), 0o666); err != nil {
		t.Fatal(err)
	}
}

// taskFilesText: every owner's task files and registries, to see whether a
// start changed any.
func taskFilesText(t *testing.T, wk *Wiki) string {
	t.Helper()
	out := ""
	for _, o := range wk.Access.TaskFiles.EveryOwner() {
		out += fileText(t, wk.Access.TaskFiles.OpenPath(o)) + fileText(t, wk.Access.TaskFiles.ClosedPath(o)) + fileText(t, wk.Access.TaskFiles.ListsPath(o))
	}
	return out
}

// A made space's lists are named in a commit message only to who sees that
// space's tasks, whatever the groups are called: the space dev keeps its
// lists when the group dev is renamed. A space with no file is no one's,
// its lists' names hidden from everyone, its owner of before too. And a
// shared list can't take a name a made space's list has, after the rename
// too.
func TestAMadeSpacesListsAreNamedOnlyToWhoSeesThem(t *testing.T) {
	t.Parallel()
	wk, _ := configWiki(t, entriesUser("owner", "groups = dev\n")+entriesUser("outsider", "")+"[group dev]\nowners = owner\n")
	writeSpace(t, wk, "dev", "members = @dev:writes, owner:owns\n")
	writeSpace(t, wk, "lone", "members = owner:owns\n")
	owner, outsider := access.AsUser("owner"), access.AsUser("outsider")
	wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) {
		if _, err := wk.Tasks.CreateListOp(ph, owner, "secretplan", false, false, "dev", ""); err != nil {
			t.Fatal(err)
		}
	})
	lists := &taskfiles.Registry{Lists: []*taskfiles.List{{Name: "lonelist", Settings: map[string]string{}}}}
	if _, err := pendingListsLanded(wk.Access.TaskFiles, taskmodel.SpaceOwner("lone"), lists); err != nil {
		t.Fatal(err)
	}
	msg := "Add a task to #secretplan"
	if got := wk.Access.HideNames(outsider, msg, nil); got == msg {
		t.Fatalf("not hidden even before: %q", got)
	}
	if _, err := wk.Spaces.RenameGroupOp(owner, "dev", "core"); err != nil {
		t.Fatal(err)
	}
	wk.Spaces.ReloadSettings()
	if got := wk.Access.HideNames(outsider, msg, nil); got == msg {
		t.Errorf("after the rename the space dev's list name is shown to an outsider: %q", got)
	}
	if got := wk.Access.HideNames(owner, msg, nil); got != msg {
		t.Errorf("hidden from the space's owner: %q", got)
	}
	// A name is one list's in its space only: the main space's may have it
	// too, and its refusal would tell the outsider of dev's.
	wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) {
		if _, err := wk.Tasks.CreateListOp(ph, outsider, "SecretPlan", false, false, "", ""); err != nil {
			t.Errorf("the name of the space dev's list refused in the main space: %v", err)
		}
	})
	// The space lone's file gone: no one's.
	lone := "Rename #lonelist to x"
	if got := wk.Access.HideNames(owner, lone, nil); got != lone {
		t.Fatalf("hidden from lone's owner: %q", got)
	}
	if err := os.Remove(wk.Store.StatePath(people.SpaceFilesDir, "lone")); err != nil {
		t.Fatal(err)
	}
	wk.Access.TakeSpacesNow()
	if got := wk.Access.HideNames(owner, lone, nil); got == lone {
		t.Errorf("a space with no file: its list's name shown: %q", got)
	}
}
