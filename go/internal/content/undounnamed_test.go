package content

import (
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared/sharedtest"
)

// undoUnnamedTasks: a task file's text: the tasks without an id of the
// titles unnamed, and one with an id, titled named.
func undoUnnamedTasks(named string, unnamed ...string) string {
	text := `[{"id":"0a1b2c3d-0000-4000-8000-0000000000a1","title":"` + named + `","list":"team","created_at":"2026-01-03T00:00:00Z"}`
	for _, title := range unnamed {
		text += `,{"title":"` + title + `","list":"team","created_at":"2026-01-01T00:00:00Z"}`
	}
	return text + "]\n"
}

// A change of a page and of tasks, one of them without an id, isn't
// undone at all: the page stays too, byte for byte, and nothing is
// committed; asked again (CheckUndo) it says the same. Where the change
// left the tasks without an id alone, the page and the task with an id
// go back.
func TestAnUndoOfAPageAndUnnamedTasks(t *testing.T) {
	t.Parallel()
	for name, after := range map[string]struct {
		unnamed []string
		refused bool
	}{
		"one removed":      {[]string{"B"}, true},
		"in another order": {[]string{"B", "A"}, false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			cn, _, _ := tagUndoLandingWiki(t) // the list team, with a task
			tasksRel, pageRel := layouttest.TasksFile(layouttest.Main, "team"), "main/garden.md"
			text := func(rel string) string {
				return accesstest.File(t, cn.Access, filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel)))
			}
			land := func(page, tasks string) string {
				return accesstest.Land(t, cn.Access, "alice", "Change both", map[string]*string{pageRel: &page, tasksRel: &tasks})
			}
			land("# Garden\n", undoUnnamedTasks("N", "A", "B"))
			land("# Garden changed\n", undoUnnamedTasks("N changed", after.unnamed...))
			sha, page, tasks := accesstest.Head(t, cn.Access), text(pageRel), text(tasksRel)
			alice, versions, ph := access.AsUser("alice"), versionAtMain(t, cn, sha), sharedtest.HoldPages(t, cn)
			_, err := cn.UndoChangesOp(ph, alice, versions, "", nil)
			if !after.refused {
				if now := text(tasksRel); err != nil || text(pageRel) != "# Garden\n" || strings.Contains(now, "N changed") ||
					!strings.Contains(now, `"A"`) || !strings.Contains(now, `"B"`) {
					t.Errorf("the undo: %v; the page %q, the tasks %s", err, text(pageRel), now)
				}
				return
			}
			r, ok := refusal.RefusalOf(err)
			if !ok || r.Kind != refusal.RefusedConflict || !strings.Contains(err.Error(), "changed tasks that have no id") {
				t.Errorf("the undo: %v; want it refused for the tasks without an id", err)
			}
			if again := cn.CheckUndo(alice, versions); again == nil || err != nil && again.Error() != err.Error() {
				t.Errorf("asked again: %v; want %v", again, err)
			}
			if text(pageRel) != page || text(tasksRel) != tasks || accesstest.Head(t, cn.Access) != sha {
				t.Errorf("written though refused: the page %q, the tasks %s", text(pageRel), text(tasksRel))
			}
		})
	}
}
