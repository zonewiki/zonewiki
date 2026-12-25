package tasks

import (
	"context"
	"os"
	"reflect"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/history"
	"zonewiki/internal/refusal"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"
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
// one with nothing left to put back, as does one whose setting was changed
// since; one already as before is left alone.
func TestTagSettingsUndoOfARegistryNotThere(t *testing.T) {
	t.Parallel()
	cn := tagSettingsWiki(t)
	bob, own := access.AsUser("bob"), taskmodel.UserOwner("bob")
	undo := tagSettingsUndoOf(own, tasksyntax.TagSetting{Key: "mine_tabs", Tab: "T"})
	for _, text := range []string{`{"lists": [`, "[]", "", `{"lists": [], "mine_tabs": [{"name": "T", "filter": "#since"}]}`, `{"lists": [], "mine_tabs": [{"name": "T", "filter": "#before"}]}`} {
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
	// A history that can't be read says that, not that they are too old.
	gone := storage.VersionAt{Store: "nosuch", ID: v.ID}
	plan, err = tk.TagSettingsUndoPlan([]storage.VersionAt{gone, {Store: "nosuch", ID: old.ID}}, nil)
	if _, refused := refusal.RefusalOf(err); err == nil || refused {
		t.Errorf("no such store: %v, %v", plan, err)
	}
}

// tagSettingsLand: text landed as owner's registry ("": removed), its
// version, whose files go into files.
func tagSettingsLand(t *testing.T, tk *Tasks, files map[storage.VersionAt][]history.FileChange, owner access.Owner, text string) storage.VersionAt {
	t.Helper()
	rel, to := accesstest.Rel(tk.Access, tk.TaskFiles.ListsPath(owner)), &text
	if text == "" {
		to = nil
	}
	accesstest.Land(t, tk.Access, "alice", "Change lists", map[string]*string{rel: to})
	key, h, err := tk.HistoryOfRel(rel)
	if err != nil {
		t.Fatal(err)
	}
	id, err := h.Head(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	c, err := h.Change(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	v := storage.VersionAt{Store: key, ID: id}
	files[v] = store.FilesOf(c)
	return v
}

// The undo of several changes takes each setting from before the first of
// them to what the last left, in whatever order they are named; refused
// where one not among them came between, where one did more than rename,
// and where a registry can't be read before or after one: never read as
// one without settings.
func TestTagSettingsUndoPlanOfSeveralChanges(t *testing.T) {
	t.Parallel()
	tk := taskMoveWiki(t)
	storetest.GitOn(t, tk.Store)
	files, main, garden := map[storage.VersionAt][]history.FileChange{}, taskmodel.SharedOwner(), taskmodel.SpaceOwner("garden")
	land := func(owner access.Owner, text string) storage.VersionAt {
		t.Helper()
		return tagSettingsLand(t, tk, files, owner, text)
	}
	reg := func(tab, tags string) string {
		return `{"lists": [{"name": "board", "owners": ["alice"], "new": "` + tags + `", "tabs": [{"name": "T", "filter": "#` + tab + `"}]}]}`
	}
	land(main, reg("a", "a"))
	land(garden, reg("a", "a"))
	tabB, tabC, tagsB := land(main, reg("b", "a")), land(main, reg("c", "a")), land(main, reg("c", "b"))
	tabD, gardenB := land(main, reg("d", "b")), land(garden, reg("b", "a"))
	more := land(main, strings.Replace(reg("e", "b"), `["alice"]`, `["bob"]`, 1))
	broken, mended := land(main, `{"lists": [`), land(main, reg("e", "b"))
	removed := land(main, "")
	noVersion, noStore := storage.VersionAt{Store: tabB.Store, ID: storage.Version(strings.Repeat("0", 40))}, storage.VersionAt{Store: "nosuch", ID: tabB.ID}
	files[noVersion], files[noStore] = files[tabB], files[tabB]

	tab, tags := tasksyntax.TagSetting{Key: "tabs", List: "board", Tab: "T"}, tasksyntax.TagSetting{Key: "new", List: "board"}
	type back = map[tasksyntax.TagSetting]tasksyntax.TagTextChange
	unreadable := func(v storage.VersionAt) string { return msgUndoListsUnreadable.With(v.Short()).String() }
	for name, c := range map[string]struct {
		undo    []storage.VersionAt
		want    map[access.Owner]back
		refused string
	}{
		"oldest first":           {[]storage.VersionAt{tabB, tabC}, map[access.Owner]back{main: {tab: {To: "#a", Left: "#c"}}}, ""},
		"newest first":           {[]storage.VersionAt{tabC, tabB}, map[access.Owner]back{main: {tab: {To: "#a", Left: "#c"}}}, ""},
		"two settings":           {[]storage.VersionAt{tagsB, tabC}, map[access.Owner]back{main: {tab: {To: "#b", Left: "#c"}, tags: {To: "a", Left: "b"}}}, ""},
		"two registries":         {[]storage.VersionAt{gardenB, tabB}, map[access.Owner]back{main: {tab: {To: "#a", Left: "#b"}}, garden: {tab: {To: "#a", Left: "#b"}}}, ""},
		"one between left out":   {[]storage.VersionAt{tabB, tabD}, nil, msgUndoSettingsBetween.With().String()},
		"one gave a list away":   {[]storage.VersionAt{tabD, more}, nil, msgUndoListsMore.With(more.Short()).String()},
		"unreadable after it":    {[]storage.VersionAt{broken}, nil, unreadable(broken)},
		"unreadable before it":   {[]storage.VersionAt{tabB, mended}, nil, unreadable(mended)},
		"the registry removed":   {[]storage.VersionAt{removed}, nil, unreadable(removed)},
		"a change no store has":  {[]storage.VersionAt{noVersion}, nil, unreadable(noVersion)},
		"a change of no store's": {[]storage.VersionAt{noStore}, nil, unreadable(noStore)},
	} {
		plan, err := tk.TagSettingsUndoPlan(c.undo, files)
		if c.refused != "" {
			if rf, ok := refusal.RefusalOf(err); !ok || rf.Text() != c.refused || plan != nil {
				t.Errorf("%s: %+v, %v; want %q", name, plan, err, c.refused)
			}
			continue
		}
		got := map[access.Owner]back{}
		for _, u := range plan {
			got[u.Owner] = u.Back
		}
		if err != nil || len(plan) != len(c.want) || !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: %+v, %v; want %+v", name, got, err, c.want)
		}
	}
}

// What is told of an undo counts only the settings its reader sees now:
// none of a list that is gone or that they don't see, of another's own
// tabs, or of what a connection wasn't given; one they may not change
// counts, as they see it.
func TestTagSettingsSeenCountsNothingUnseen(t *testing.T) {
	t.Parallel()
	cn := tagSettingsWiki(t)
	mine := tasksyntax.TagSetting{Key: "mine_tabs", Tab: "T"}
	ownOf := func(list string) tasksyntax.TagSetting {
		return tasksyntax.TagSetting{Key: "list_tabs", List: list, Tab: "T"}
	}
	bobs := tagSettingsUndoOf(taskmodel.UserOwner("bob"), mine, ownOf("todo"), ownOf("dev/d1"), ownOf("read/r"), ownOf("hid/h"), ownOf("gone"))
	hid := tagSettingsUndoOf(taskmodel.SpaceOwner("hid"), tasksyntax.TagSetting{Key: "tabs", List: "h", Tab: "T"})
	dev := tagSettingsUndoOf(taskmodel.SpaceOwner("dev"), tasksyntax.TagSetting{Key: "tabs", List: "d1", Tab: "T"}, tasksyntax.TagSetting{Key: "new", List: "d2"})
	bob, alice := access.AsUser("bob"), access.AsUser("alice")
	for name, c := range map[string]struct {
		user access.Asker
		undo []*tasklogic.TagSettingsUndo
		n    int
	}{
		"bob's own":                      {bob, bobs, 4},
		"alice of bob's own":             {alice, bobs, 0},
		"bob of a space he isn't in":     {bob, hid, 0},
		"alice of hers":                  {alice, hid, 1},
		"bob of all":                     {bob, append(append(dev, hid...), bobs...), 6},
		"bob's connection not given dev": {access.Asker{Name: "bob", OnlySpaces: true, Spaces: []string{"main"}}, dev, 0},
	} {
		if n := cn.TagSettingsSeen(c.user, c.undo); n != c.n {
			t.Errorf("%s: %d, want %d", name, n, c.n)
		}
	}
}
