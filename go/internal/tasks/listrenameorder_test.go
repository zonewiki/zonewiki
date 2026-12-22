package tasks

import (
	"path"
	"slices"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/store"
)

// A list's rename inside its space lands its tasks' new file first, then
// lists.json, then takes the old file away: a kill before lists.json is
// written leaves the list with its tasks under its old name.
func TestListRenamePutsTheTasksBeforeTheRegistry(t *testing.T) {
	tk := listMove4g2Tasks(t)
	ph := sharedtest.HoldPages(t, tk)
	listMove4g2Board(t, ph, tk)
	var writes []string
	tk.Steps = func(step store.Step, l store.Landing) error {
		if step == store.StepSync {
			for _, w := range l.Writes {
				say := "put "
				if w.Removes() {
					say = "take "
				}
				writes = append(writes, say+path.Join(path.Base(path.Dir(w.Rel)), path.Base(w.Rel)))
			}
		}
		return nil
	}
	if _, err := tk.RenameListOp(ph, access.AsUser("alice"), "board", "renamed", ""); err != nil {
		t.Fatal(err)
	}
	if want := []string{"put renamed/tasks.json", "put _tasks/lists.json", "take board/tasks.json"}; !slices.Equal(writes, want) {
		t.Errorf("the rename writes %q, want %q", writes, want)
	}
}
