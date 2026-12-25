package content

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/history"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/taskfiles"
)

// An undo refused once its tasks are planned, as what a hand left in a
// registry can't be committed, takes back what the plan noted of them: a
// task put back where an open move took it from is noted no longer so.
func TestATagRenamesUndoNotCaughtUpGivesNoTaskBack(t *testing.T) {
	cn := tagSettingsUndoWiki(t)
	ph := sharedtest.HoldPages(t, cn)
	tasks, reg := "main"+tagSettingsUndoTasks, tagRenameSettingsRegs[0]
	one := tagRenameSettingsText(t, cn, tasks)
	two := strings.TrimSuffix(strings.TrimSpace(one), "]") + `, {"id": "t-x", "list": "l", "title": "Do x", "created_at": "2026-01-02T10:00:00"}]`
	tagSettingsUndoLand(t, cn, tasks, two, "Add task")
	gone := tagSettingsUndoLand(t, cn, tasks, one, "Delete task")
	renamed := tagSettingsUndoRename(t, ph, cn, "old", "new")[0]
	cn.TaskFiles.OpenMoves = func() ([]taskfiles.OpenMove, error) {
		return []taskfiles.OpenMove{{ID: "s1", Placed: []string{"dev/_tasks/tasks.json"}, Open: []string{tasks}, Moved: []string{"t-x"}}}, nil
	}
	var noted []string
	cn.TaskFiles.GiveBack = func(id string, ids []string, given bool) error {
		noted = append(noted, fmt.Sprint(id, ids, given))
		return nil
	}
	stop := errors.New("the draft can't be committed")
	cn.TaskFiles.CatchUp = func(paths []string) error {
		if slices.ContainsFunc(paths, func(p string) bool { return strings.HasSuffix(p, "lists.json") }) {
			return stop
		}
		return nil
	}
	before := tagRenameSettingsText(t, cn, reg)
	if _, err := cn.UndoChangesOp(ph, access.AsUser("alice"), []storage.VersionAt{renamed, gone}, "", nil); !errors.Is(err, stop) {
		t.Fatalf("the undo: %v", err)
	}
	if want := []string{"s1[t-x] true", "s1[t-x] false"}; !slices.Equal(noted, want) {
		t.Errorf("noted %q, want %q", noted, want)
	}
	if tagRenameSettingsText(t, cn, reg) != before {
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
		if said := cn.UndoneSaid(access.AsUser("alice"), history.UndoRest(""), tagSettingsUndoAt(t, cn, reg).String()); (said != "") != (owner == "alice") {
			t.Errorf("%s the owner: %q", owner, said)
		}
	}
}
