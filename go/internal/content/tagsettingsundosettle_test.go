package content

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
)

// An undo refused once its tasks are planned, as what a hand left in a
// registry can't be committed, writes nothing: no registry, and no task of it.
func TestATagRenamesUndoNotCaughtUpWritesNothing(t *testing.T) {
	cn := tagSettingsUndoWiki(t)
	ph := sharedtest.HoldPages(t, cn)
	tasks, reg := "main"+tagSettingsUndoTasks, tagRenameSettingsRegs[0]
	one := tagRenameSettingsText(t, cn, tasks)
	two := strings.TrimSuffix(strings.TrimSpace(one), "]") + `, {"id": "t-x", "list": "l", "title": "Do x", "created_at": "2026-01-02T10:00:00"}]`
	tagSettingsUndoLand(t, cn, tasks, two, "Add task")
	gone := tagSettingsUndoLand(t, cn, tasks, one, "Delete task")
	renamed := tagSettingsUndoRename(t, ph, cn, "old", "new")[0]
	stop := errors.New("the draft can't be committed")
	cn.TaskFiles.CatchUp = func(paths []string) error {
		if slices.ContainsFunc(paths, func(p string) bool { return strings.HasSuffix(p, "lists.json") }) {
			return stop
		}
		return nil
	}
	before := tagRenameSettingsText(t, cn, reg) + tagRenameSettingsText(t, cn, tasks)
	if _, err := cn.UndoChangesOp(ph, access.AsUser("alice"), []storage.VersionAt{renamed, gone}, "", nil); !errors.Is(err, stop) {
		t.Fatalf("the undo: %v", err)
	}
	if tagRenameSettingsText(t, cn, reg)+tagRenameSettingsText(t, cn, tasks) != before {
		t.Error("refused, and written")
	}
}

// Changes says nothing of a commit in an undo's words that changed more of
// a registry than a tag's name, rather than its pages alone.
func TestUndoneSaysNothingOfMoreThanATagsNameInAList(t *testing.T) {
	cn := tagSettingsUndoWiki(t)
	reg := tagRenameSettingsRegs[0]
	for _, owner := range []string{"alice", "bob"} { // bob: another owner now
		page := "# A by " + owner + "\n"
		lists := `{"lists": [{"name": "l", "owners": ["` + owner + `"], "tabs": [{"name": "T", "filter": "#` + owner + `"}]}]}`
		if _, err := cn.LandWrites(context.Background(), store.Landing{User: "alice", Message: "Undo 1a2b3c4: Rename tag #a to #b",
			Writes: []storage.Write{{Rel: "main/a.md", Text: &page}, {Rel: reg, Text: &lists}}}); err != nil {
			t.Fatal(err)
		}
		if said := cn.UndoneSaid(access.AsUser("alice"), tagSettingsUndoAt(t, cn, reg).String()); (said != "") != (owner == "alice") {
			t.Errorf("%s the owner: %q", owner, said)
		}
	}
}
