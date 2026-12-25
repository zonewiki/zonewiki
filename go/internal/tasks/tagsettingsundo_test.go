package tasks

import (
	"os"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/refusal"
	"zonewiki/internal/storage"
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/tasklogic"
	"zonewiki/internal/taskmodel"
	"zonewiki/internal/tasksyntax"
)

// tagSettingsUndoOf: an undo of old to before for each of settings in
// owner's registry (tagSettingsWiki's, where each says old).
func tagSettingsUndoOf(owner access.Owner, settings ...tasksyntax.TagSetting) []*tasklogic.TagSettingsUndo {
	u := &tasklogic.TagSettingsUndo{Owner: owner, Back: map[tasksyntax.TagSetting]tasksyntax.TagTextChange{}}
	for _, s := range settings {
		u.Back[s] = tasksyntax.TagTextChange{To: "#before", Left: "#old"}
		if s.Key == tasksyntax.NewTasksKey {
			u.Back[s] = tasksyntax.TagTextChange{To: "before", Left: "old"}
		}
	}
	return []*tasklogic.TagSettingsUndo{u}
}

// An undo puts a setting back only where its user may change it today, as
// the setting's own save asks; else the whole of it is refused: in one and
// the same words for what they see and may not change and for what they
// don't see (their own tabs of a list that isn't theirs to see, another's
// own tabs), and as read only where they don't write tasks at all.
func TestTagSettingsUndoAsksEachSetting(t *testing.T) {
	t.Parallel()
	cn := tagSettingsWiki(t)
	bob, main, dev, own := access.AsUser("bob"), taskmodel.SharedOwner(), taskmodel.SpaceOwner("dev"), taskmodel.UserOwner("bob")
	d1 := tasksyntax.TagSetting{Key: "tabs", List: "d1", Tab: "T"}
	d2 := tasksyntax.TagSetting{Key: "new", List: "d2"}
	mine := tasksyntax.TagSetting{Key: "mine_tabs", Tab: "T"}
	ownOf := func(list string) tasksyntax.TagSetting {
		return tasksyntax.TagSetting{Key: "list_tabs", List: list, Tab: "T"}
	}
	conflict, readOnly := refusal.RefusedConflict, refusal.RefusedReadOnly
	for name, c := range map[string]struct {
		undo []*tasklogic.TagSettingsUndo
		kind refusal.Refusal // where refused
		n    int             // else how many go back
	}{
		"his list":              {tagSettingsUndoOf(dev, d1), 0, 1},
		"his own":               {tagSettingsUndoOf(own, mine, ownOf("todo"), ownOf("dev/d1")), 0, 3},
		"alice's list":          {tagSettingsUndoOf(dev, d1, d2), conflict, 0},
		"alice's list in main":  {tagSettingsUndoOf(main, tasksyntax.TagSetting{Key: "tabs", List: "todo", Tab: "T"}), conflict, 0},
		"a list he only reads":  {tagSettingsUndoOf(own, mine, ownOf("read/r")), conflict, 0},
		"a list he doesn't see": {tagSettingsUndoOf(own, mine, ownOf("hid/h")), conflict, 0},
		"a list that is gone":   {tagSettingsUndoOf(own, ownOf("gone")), conflict, 0},
		"no such tab":           {tagSettingsUndoOf(own, tasksyntax.TagSetting{Key: "mine_tabs", Tab: "U"}), conflict, 0},
		"a space he only reads": {tagSettingsUndoOf(taskmodel.SpaceOwner("read"), tasksyntax.TagSetting{Key: "tabs", List: "r", Tab: "T"}), readOnly, 0},
	} {
		cn.TaskFiles.Lock()
		undo, err := cn.TagSettingsUndoLocked(bob, c.undo)
		cn.TaskFiles.Unlock()
		if c.n > 0 {
			if err != nil || undo.Changed != c.n || undo.ChangedOf(c.undo[0].Owner) != c.n || undo.ChangedOf(taskmodel.UserOwner("alice")) != 0 {
				t.Errorf("%s: %+v, %v", name, undo, err)
			} else if n := strings.Count(undo.regs[0].reg.Encode(), "#before"); n != c.n {
				t.Errorf("%s: %d put back:\n%s", name, n, undo.regs[0].reg.Encode())
			}
			continue
		}
		pe, ok := refusal.RefusalOf(err)
		if !ok || pe.Kind != c.kind || c.kind == conflict && pe.Text() != msgUndoSettingsSince.With().String() {
			t.Errorf("%s: %+v, %v", name, undo, err)
		}
	}
}

// A registry that is gone or can't be read refuses the undo, never read as
// one with nothing left to put back; one already as before is left alone.
func TestTagSettingsUndoOfARegistryNotThere(t *testing.T) {
	t.Parallel()
	cn := tagSettingsWiki(t)
	bob, own := access.AsUser("bob"), taskmodel.UserOwner("bob")
	undo := tagSettingsUndoOf(own, tasksyntax.TagSetting{Key: "mine_tabs", Tab: "T"})
	for _, text := range []string{`{"lists": [`, "[]", "", `{"lists": [], "mine_tabs": [{"name": "T", "filter": "#before"}]}`} {
		writeRegistry(t, cn, own, text)
		if text == "" {
			if err := os.Remove(cn.TaskFiles.ListsPath(own)); err != nil {
				t.Fatal(err)
			}
		}
		cn.TaskFiles.Lock()
		got, err := cn.TagSettingsUndoLocked(bob, undo)
		cn.TaskFiles.Unlock()
		if already := strings.Contains(text, "#before"); already != (err == nil) || already && (got.Changed != 0 || len(got.regs) != 0) {
			t.Errorf("%q: %+v, %v", text, got, err)
		}
	}
	reg, _ := taskfiles.ParseRegistry([]byte(`{"lists": [], "mine_tabs": [{"name": "T", "filter": "#old"}, {"name": "T", "filter": "#before"}]}`))
	writeRegistry(t, cn, own, reg.Encode())
	cn.TaskFiles.Lock()
	defer cn.TaskFiles.Unlock()
	if got, err := cn.TagSettingsUndoLocked(bob, undo); err == nil {
		t.Errorf("two tabs of the name: %+v", got)
	}
}

// Of several changes one the store's undo window doesn't hold refuses the
// undo: where it stands among them isn't known, so neither is which came first.
func TestTagSettingsUndoOfAChangeOutsideTheWindow(t *testing.T) {
	const rel = "main/_tasks/lists/board/tasks.json"
	tk, v, _ := undoUnnamedWiki(t, map[string]string{rel: undoUnnamedList(undoUnnamedA)}, map[string]string{rel: undoUnnamedList(undoUnnamedB)})
	old := storage.VersionAt{Store: v.Store, ID: storage.Version(strings.Repeat("0", 40))}
	plan, err := tk.TagSettingsUndoPlan([]storage.VersionAt{v, old}, nil)
	if rf, ok := refusal.RefusalOf(err); !ok || rf.Text() != msgUndoTaskTooFarBack.With(old.Short()).String() {
		t.Errorf("%v, %v", plan, err)
	}
}
