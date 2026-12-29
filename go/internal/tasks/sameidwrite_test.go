package tasks

import (
	"errors"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/place"
	"zonewiki/internal/plaintest"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/tasklogic"
	"zonewiki/internal/taskmodel"
	"zonewiki/internal/tasksyntax"
)

const sameIDWritten = "0a1b2c3d-0000-4000-8000-0000000000e5"

// sameIDHeld: owner's tasks of the id, open and closed, as their files hold
// them: each its title and state.
func sameIDHeld(t *testing.T, cn *Tasks, owner access.Owner) string {
	t.Helper()
	open, closed, err := cn.TaskFiles.OwnerTasksStrict(owner)
	if err != nil {
		t.Fatal(err)
	}
	var held []string
	for _, x := range append(open, closed...) {
		if x.ID == sameIDWritten {
			held = append(held, x.Title+map[bool]string{true: " open", false: " closed"}[x.IsOpen()])
		}
	}
	return strings.Join(held, ", ")
}

// sameIDUpdate: alice's write of the task by its id, a move's question said
// yes to.
func sameIDUpdate(cn *Tasks, key string, value any) error {
	data := jsonobj.Obj{}
	data.Set(key, value)
	_, err := cn.UpdateTask(access.AsUser("alice"), sameIDWritten, data, "")
	if ask := (*shared.AskError)(nil); errors.As(err, &ask) {
		data.Set("confirm", ask.Yes())
		_, err = cn.UpdateTask(access.AsUser("alice"), sameIDWritten, data, "")
	}
	return err
}

// What a write by an id takes out of the open or the closed tasks is the
// one it changes: another owner's task of that id stays as it is.
func TestAWriteByAnIDKeepsTheOtherOwnersTask(t *testing.T) { sameIDWriteKeepsTheOther(t) }

func TestSQLiteAWriteByAnIDKeepsTheOtherOwnersTask(t *testing.T) {
	storetest.OnSQLite(t, writersSQLiteOpen, "TestAWriteByAnIDKeepsTheOtherOwnersTask")
	sameIDWriteKeepsTheOther(t)
}

func sameIDWriteKeepsTheOther(t *testing.T) {
	main, garden := taskmodel.SharedOwner(), taskmodel.SpaceOwner("garden")
	inbox, journal := taskmodel.UserOwner("alice"), taskmodel.PrivateSpaceOwner("alice", "journal")
	const repeats = `,"due_date":"2026-01-05","recurrence":{"type":"daily"}`
	update := func(key string) func(cn *Tasks) error {
		return func(cn *Tasks) error { return sameIDUpdate(cn, key, true) }
	}
	for op, c := range map[string]struct {
		file, more, after string
		do                func(cn *Tasks) error
	}{
		"done":      {"tasks", "", " closed", update("completed")},
		"won't do":  {"tasks", "", " closed", update("wont_do")},
		"skip":      {"tasks", repeats, " closed", update("skip")},
		"reopen":    {"closed", `,"closed_at":"2099-01-01T00:00:00Z"`, " open", func(cn *Tasks) error { return sameIDUpdate(cn, "completed", false) }},
		"not won't": {"closed", `,"closed_at":"2099-01-01T00:00:00Z","wont_do":true`, " open", func(cn *Tasks) error { return sameIDUpdate(cn, "wont_do", false) }},
	} {
		for pair, owners := range map[string][2]access.Owner{"main and garden": {main, garden}, "main and Inbox": {main, inbox}, "Inbox and a private space": {inbox, journal}} {
			t.Run(op+", "+pair, func(t *testing.T) {
				var puts []sameIDPut
				for _, o := range owners {
					puts = append(puts, sameIDPut{o, c.file, sameIDWritten, `,"created_at":"2026-01-01T00:00:00Z"` + c.more})
				}
				cn := sameIDWiki(t, puts)
				_, _, first, err := findForWriteSameID(cn, access.AsUser("alice"), sameIDWritten)
				if err != nil {
					t.Fatal(err)
				}
				other := owners[0]
				if first.Owner == other {
					other = owners[1]
				}
				before := sameIDHeld(t, cn, other)
				if err := c.do(cn); err != nil {
					t.Fatal(err)
				}
				if got := sameIDHeld(t, cn, other); got != before || got == "" {
					t.Errorf("%s's is %q, was %q", other, got, before)
				}
				if got, want := sameIDHeld(t, cn, first.Owner), "of "+first.Owner.String()+c.after; got != want {
					t.Errorf("%s's is %q, want %q", first.Owner, got, want)
				}
			})
		}
	}
}

// A delete by an id alone that alice sees in two places is refused, wherever
// the two are kept, with both names, and deletes nothing, not what else it
// names either. One beside a copy she doesn't see, or a file that can't be read,
// deletes the one she sees, and tells nothing of another.
func TestADeleteByAnIDThereTwiceIsRefused(t *testing.T) {
	alice, inbox, garden := access.AsUser("alice"), taskmodel.UserOwner("alice"), taskmodel.SpaceOwner("garden")
	attic, bobs := taskmodel.SpaceOwner("attic"), taskmodel.UserOwner("bob")
	const old = `,"closed_at":"2020-01-05T10:00:00"`
	deletes := map[string]func(cn *Tasks, ids ...string) error{
		"one":     func(cn *Tasks, ids ...string) error { return cn.DeleteTask(alice, ids[0], "Delete task") },
		"several": func(cn *Tasks, ids ...string) error { return cn.DeleteTasks(alice, ids, "Delete tasks") },
	}
	for name, c := range map[string]struct {
		other  sameIDPut
		unread bool
		named  string // the other's space, where the delete is refused
	}{
		"both open":                         {sameIDPut{garden, "tasks", sameIDWritten, ""}, false, "garden"},
		"one in an archive":                 {sameIDPut{garden, "closed-2020-01", sameIDWritten, old}, false, "garden"},
		"one where she only reads":          {sameIDPut{attic, "tasks", sameIDWritten, ""}, false, "attic"},
		"both open beside an unread file":   {sameIDPut{garden, "tasks", sameIDWritten, ""}, true, "garden"},
		"one she doesn't see":               {sameIDPut{bobs, "tasks", sameIDWritten, ""}, false, ""},
		"another id":                        {sameIDPut{garden, "tasks", "0a1b2c3d-0000-4000-8000-0000000000e6", ""}, false, ""},
		"another id beside an unread file":  {sameIDPut{garden, "tasks", "0a1b2c3d-0000-4000-8000-0000000000e6", ""}, true, ""},
		"one she doesn't see, unread files": {sameIDPut{bobs, "tasks", sameIDWritten, ""}, true, ""},
	} {
		for how, del := range deletes {
			t.Run(name+", "+how, func(t *testing.T) {
				cn := sameIDWiki(t, []sameIDPut{{inbox, "tasks", sameIDWritten, ""}, c.other})
				also := newTestTaskID(t, cn, "alice")
				if c.unread {
					accesstest.ByHandAt(t, cn.Access, filepath.Join(filepath.Dir(cn.TaskFiles.OpenPath(garden)), "closed-2019-01.json"), "not json")
				}
				before := copyText(t, cn, inbox)
				theirs := cn.TaskFiles.OpenPath(c.other.owner)
				others := plaintest.FileText(t, theirs)
				err := del(cn, sameIDWritten, also)
				if c.named == "" {
					if err != nil || copyText(t, cn, inbox) != "" {
						t.Errorf("answered %v, hers is %q", err, copyText(t, cn, inbox))
					}
				} else if rf, refused := refusal.RefusalOf(err); !refused || rf.Kind != refusal.RefusedConflict ||
					!strings.Contains(rf.Text(), sameIDWritten+"@"+c.named) || !strings.Contains(rf.Text(), sameIDWritten+"@~/alice/home") {
					t.Errorf("answered %v", err)
				} else if copyText(t, cn, inbox) != before || cn.TaskFiles.Find(also) == nil {
					t.Error("refused, but one of hers is changed")
				}
				if plaintest.FileText(t, theirs) != others {
					t.Error("the other's file changed")
				}
			})
		}
	}
}

// copyText: owner's tasks of the id as their files hold them, whole.
func copyText(t *testing.T, cn *Tasks, owner access.Owner) string {
	t.Helper()
	open, closed, err := cn.TaskFiles.OwnerTasksStrict(owner)
	if err != nil {
		t.Fatal(err)
	}
	var held []string
	for _, x := range append(open, closed...) {
		if x.ID == sameIDWritten {
			b, err := x.JSON(true)
			if err != nil {
				t.Fatal(err)
			}
			held = append(held, string(b))
		}
	}
	return strings.Join(held, "\n")
}

// copyFile: the bytes of owner's task file (sameIDPut's).
func copyFile(t *testing.T, cn *Tasks, owner access.Owner, file string) string {
	t.Helper()
	rel, _ := cn.WikiRel(filepath.Join(filepath.Dir(cn.TaskFiles.OpenPath(owner)), file+".json"))
	text, ok := cn.taskFileNow(rel)
	if !ok || !strings.Contains(text, sameIDWritten) {
		t.Fatalf("%s holds %q", rel, text)
	}
	return text
}

// copyWrites: alice's writes of the task ref names, by what they do; open:
// for an open task, else for a closed one.
func copyWrites(open bool) map[string]func(cn *Tasks, ref string) error {
	alice := access.AsUser("alice")
	change := func(text string) func(cn *Tasks, ref string) error {
		return func(cn *Tasks, ref string) error {
			_, err := cn.UpdateTask(alice, ref, changeTaskData(text), "")
			return err
		}
	}
	complete := func(st tasklogic.Status) func(cn *Tasks, ref string) error {
		return func(cn *Tasks, ref string) error {
			_, err := cn.CompleteTasks(alice, []string{ref}, st, jsonobj.Obj{}, nil)
			return err
		}
	}
	writes := map[string]func(cn *Tasks, ref string) error{
		"title":  change(`{"title": "New"}`),
		"delete": func(cn *Tasks, ref string) error { return cn.DeleteTask(alice, ref, "Delete task") },
		"delete several": func(cn *Tasks, ref string) error {
			return cn.DeleteTasks(alice, []string{ref}, "Delete tasks")
		},
		"tag": func(cn *Tasks, ref string) error {
			_, _, err := cn.TagTasks(alice, []string{ref}, []string{"new"}, nil, "Tag", nil)
			return err
		},
		"comment": func(cn *Tasks, ref string) error {
			_, err := cn.AddComment(alice, ref, "Hello", "Comment")
			return err
		},
		"change several": func(cn *Tasks, ref string) error {
			data := changeTaskData(`{"title": "New"}`)
			data.Set("id", ref)
			_, _, err := cn.ChangeTasks(alice, []jsonobj.Obj{data}, nil)
			return err
		},
	}
	if !open {
		writes["reopen"], writes["reopen several"] = change(`{"completed": false}`), complete(tasklogic.StatusOpen)
		return writes
	}
	writes["done"], writes["done several"] = change(`{"completed": true}`), complete(tasklogic.StatusDone)
	writes["order"] = func(cn *Tasks, ref string) error {
		_, err := cn.ReorderTasks(alice, []string{ref}, tasklogic.OrderPos{At: "top"}, "Order")
		return err
	}
	writes["place"] = func(cn *Tasks, ref string) error {
		return cn.PlaceTasks(alice, []tasksyntax.TaskMove{{ID: ref}})
	}
	writes["position"] = change(`{"title": "New", "position": "top"}`)
	return writes
}

// A write by a copy's name changes that copy, whichever of the two is open,
// and leaves the other's file byte for byte; one by the name of a copy in a space alice
// doesn't see, or that there is none of, is answered as one of no task's id,
// and writes nothing.
func TestAWriteByACopysNameKeepsTheOther(t *testing.T) { sameIDCopyWrites(t) }

func TestSQLiteAWriteByACopysNameKeepsTheOther(t *testing.T) {
	storetest.OnSQLite(t, writersSQLiteOpen, "TestAWriteByACopysNameKeepsTheOther")
	sameIDCopyWrites(t)
}

func sameIDCopyWrites(t *testing.T) {
	main, inbox, journal := taskmodel.SharedOwner(), taskmodel.UserOwner("alice"), taskmodel.PrivateSpaceOwner("alice", "journal")
	carols := taskmodel.UserOwner("carol")
	const closed = `,"closed_at":"2099-01-01T00:00:00Z"`
	const archived = `,"closed_at":"2020-01-05T10:00:00"`
	more := map[string]string{"tasks": "", "closed": closed, "closed-2020-01": archived}
	for _, files := range [][2]string{{"tasks", "tasks"}, {"closed", "tasks"}, {"tasks", "closed"}, {"closed-2020-01", "tasks"}, {"closed-2020-01", "closed-2020-01"}} {
		pairs := [][2]access.Owner{{inbox, main}} // the one named, where a bare id takes main's
		if files == [2]string{"tasks", "tasks"} {
			pairs = append(pairs, [2]access.Owner{main, inbox}, [2]access.Owner{journal, inbox})
		}
		for _, owners := range pairs {
			for op, write := range copyWrites(files[0] == "tasks") {
				t.Run(op+", "+files[0]+" of "+owners[0].String()+", "+files[1]+" of "+owners[1].String(), func(t *testing.T) {
					puts := []sameIDPut{{carols, "tasks", sameIDWritten, ""}}
					for i, o := range owners {
						puts = append(puts, sameIDPut{o, files[i], sameIDWritten, `,"created_at":"2026-01-01T00:00:00Z"` + more[files[i]]})
					}
					cn := sameIDWiki(t, puts)
					all := func() string {
						return copyText(t, cn, owners[0]) + "|" + copyText(t, cn, owners[1]) + "|" + copyText(t, cn, carols)
					}
					before := all()
					none := write(cn, "0a1b2c3d-0000-4000-8000-0000000000ff")
					for _, space := range []string{"~/carol/home", "nowhere", "~/nobody/home", ""} {
						if err := write(cn, sameIDWritten+"@"+space); (err == nil) != (none == nil) || err != nil && err.Error() != none.Error() {
							t.Errorf("of the space %q: %v, of no task %v", space, err, none)
						}
					}
					if got := all(); got != before {
						t.Errorf("a write of no task changed\n%s\nto\n%s", before, got)
					}
					named, other := copyText(t, cn, owners[0]), copyFile(t, cn, owners[1], files[1])
					if err := write(cn, place.TaskRefText(sameIDWritten, owners[0])); err != nil {
						t.Fatal(err)
					}
					if got := copyFile(t, cn, owners[1], files[1]); got != other {
						t.Errorf("the other is\n%s\nwas\n%s", got, other)
					}
					if copyText(t, cn, owners[0]) == named {
						t.Error("the one named is as it was")
					}
				})
			}
		}
	}
}

// A batch takes both copies where both are named, one named twice is refused,
// and the order of My tasks, kept by the id, takes either's name.
func TestABatchTakesEachCopyNamed(t *testing.T) {
	alice, inbox := access.AsUser("alice"), taskmodel.UserOwner("alice")
	cn := sameIDWiki(t, []sameIDPut{{taskmodel.SharedOwner(), "tasks", sameIDWritten, ""}, {inbox, "tasks", sameIDWritten, ""}})
	both := []string{sameIDWritten + "@main", sameIDWritten + "@~/alice/home"}
	if got, changed, err := cn.TagTasks(alice, both, []string{"new"}, nil, "Tag", nil); err != nil || len(got) != 2 || changed != 2 {
		t.Errorf("tagged %d, changed %d: %v", len(got), changed, err)
	}
	var titles []jsonobj.Obj
	for _, ref := range both {
		data := changeTaskData(`{"title": "Both"}`)
		data.Set("id", ref)
		titles = append(titles, data)
	}
	undos := tasklogic.Undos{}
	got, _, err := cn.ChangeTasks(alice, titles, undos)
	if err != nil || len(got) != 2 {
		t.Fatalf("changed %d: %v", len(got), err)
	}
	for _, x := range got {
		if u := undos.Of(x).Undo; u == nil || string(u.Fields["title"].Back) != strconv.Quote("of "+x.Owner.String()) {
			t.Errorf("the undo of %s's is %+v", x.Owner, u)
		}
	}
	if got, _, err := cn.TagTasks(alice, []string{sameIDWritten}, []string{"one"}, nil, "Tag", nil); err != nil || len(got) != 1 || !got[0].Owner.Shared() {
		t.Errorf("by the id alone: %v, %v", got, err)
	}
	var changes []jsonobj.Obj
	for _, ref := range []string{sameIDWritten, both[0]} {
		data := changeTaskData(`{"title": "New"}`)
		data.Set("id", ref)
		changes = append(changes, data)
	}
	if _, _, err := cn.ChangeTasks(alice, changes, nil); err == nil || err.Error() != refusal.Refuse(msgTaskBatchTwice).Error() {
		t.Errorf("one task named twice: %v", err)
	}
	other := newTestTaskID(t, cn, "alice")
	place := func(m tasksyntax.TaskMove) []string {
		t.Helper()
		if err := cn.ReorderMine(alice, "Order", func([]string) ([]tasksyntax.TaskMove, error) { return []tasksyntax.TaskMove{m}, nil }); err != nil {
			t.Fatal(err)
		}
		return cn.MineOrder(alice)
	}
	for _, c := range []struct {
		move tasksyntax.TaskMove
		want []string
	}{
		{tasksyntax.TaskMove{ID: other, After: both[1]}, []string{sameIDWritten, other}},
		{tasksyntax.TaskMove{ID: both[1], After: other}, []string{other, sameIDWritten}},
		{tasksyntax.TaskMove{ID: both[1], After: both[0], Before: other}, []string{other, sameIDWritten}},
		{tasksyntax.TaskMove{ID: sameIDWritten + "@nowhere", Before: other}, []string{other, sameIDWritten}},
	} {
		if got := place(c.move); !slices.Equal(got, c.want) {
			t.Errorf("%+v: %v, want %v", c.move, got, c.want)
		}
	}
}

// newTestTaskID: the id of a new task in user's Inbox.
func newTestTaskID(t *testing.T, cn *Tasks, user string) string {
	t.Helper()
	made, err := cn.CreateTask(access.AsUser(user), changeTaskData(`{"title": "Other"}`), "Add")
	if err != nil {
		t.Fatal(err)
	}
	return made.ID
}

// Who sees an id in two places is told each copy's space with it, open or
// closed; who sees one of the two, never. While a file of theirs that was
// never read can't be, each of their tasks is named so, in the order of My tasks
// too, as another may be there; for who doesn't see that file nothing changes.
func TestATaskSeenInTwoPlacesIsNamedWithItsSpace(t *testing.T) {
	garden, inbox := taskmodel.SpaceOwner("garden"), taskmodel.UserOwner("alice")
	for file, more := range map[string]string{"tasks": "", "closed": `,"closed_at":"2099-01-01T00:00:00Z"`, "closed-2020-01": `,"closed_at":"2020-01-05T10:00:00"`} {
		cn := sameIDWiki(t, []sameIDPut{{garden, "tasks", sameIDWritten, ""}, {inbox, file, sameIDWritten, more}})
		for _, c := range []struct {
			who  string
			of   access.Owner
			want string
		}{
			{"alice", garden, sameIDWritten + "@garden"}, {"alice", inbox, sameIDWritten + "@~/alice/home"}, {"bob", garden, sameIDWritten},
		} {
			if got := cn.TaskNames(access.AsUser(c.who)).Of(&access.Task{ID: sameIDWritten, Owner: c.of}); got != c.want {
				t.Errorf("%s, the other in %s: %q, want %q", c.who, file, got, c.want)
			}
		}
	}
	cn := sameIDWiki(t, []sameIDPut{{garden, "tasks", sameIDWritten, ""}})
	alice, own := access.AsUser("alice"), newTestTaskID(t, cn, "alice")
	accesstest.ByHandAt(t, cn.Access, filepath.Join(filepath.Dir(cn.TaskFiles.OpenPath(inbox)), "closed-2020-01.json"), "not json")
	hers, shared := cn.TaskNames(alice), &access.Task{ID: sameIDWritten, Owner: garden}
	if got := hers.Of(shared); got != sameIDWritten+"@garden" {
		t.Errorf("a file of alice's can't be read: %q", got)
	}
	if got := hers.Of(&access.Task{ID: "made since", Owner: inbox}); got != "made since@~/alice/home" {
		t.Errorf("a task made since: %q", got)
	}
	if err := cn.PositionMine(alice, []string{own}, tasklogic.OrderPos{At: "top"}, "Order"); err != nil {
		t.Fatal(err)
	}
	if got := cn.MinePlacesNamed(alice, hers); !slices.Equal(got, []string{own + "@~/alice/home"}) {
		t.Errorf("the order of My tasks: %q", got)
	}
	if len(hers.Copies(sameIDWritten)) != 1 {
		t.Errorf("told of two: %q", hers.Copies(sameIDWritten))
	}
	if got := cn.TaskNames(access.AsUser("bob")).Of(shared); got != sameIDWritten {
		t.Errorf("bob, who doesn't see that file: %q", got)
	}
}

// A list deleted with its open tasks closed closes its own, and keeps a
// task of the same id in the Inbox.
func TestAListsDeleteKeepsTheOtherOwnersTask(t *testing.T) { sameIDListDelete(t) }

func TestSQLiteAListsDeleteKeepsTheOtherOwnersTask(t *testing.T) {
	storetest.OnSQLite(t, writersSQLiteOpen, "TestAListsDeleteKeepsTheOtherOwnersTask")
	sameIDListDelete(t)
}

func sameIDListDelete(t *testing.T) {
	inbox := taskmodel.UserOwner("alice")
	cn := sameIDWiki(t, []sameIDPut{{inbox, "tasks", sameIDWritten, ""}})
	sameIDOn(t, cn, taskmodel.SharedOwner(), "board", "tasks.json", "")
	cn.WithPagesLocked(func(ph shared.PagesHeld) {
		if _, err := cn.DeleteListOp(ph, access.AsUser("alice"), "board", "later", true, "", ""); err != nil {
			t.Fatal(err)
		}
	})
	if got := sameIDHeld(t, cn, inbox); got != "of "+inbox.String()+" open" {
		t.Errorf("the Inbox's is %q", got)
	}
	if got := sameIDHeld(t, cn, taskmodel.SharedOwner()); got != "On board closed" {
		t.Errorf("the list's is %q", got)
	}
}

// sameIDOn: the task of the id "On <list>" in file of owner's list, closed
// at that time ("": open).
func sameIDOn(t *testing.T, cn *Tasks, owner access.Owner, list, file, closed string) {
	t.Helper()
	storeTasksByHand(t, cn, cn.TaskFiles.PathIn(owner, list, file), &access.Task{ID: sameIDWritten, Title: "On " + list, List: list, Owner: owner, CreatedAt: "2026-01-01T00:00:00Z", ClosedAt: closed})
}

// A repeating task reopened takes its own next copy away, not the one of
// another owner's task of its id.
func TestAReopenKeepsTheOtherOwnersNextCopy(t *testing.T) { sameIDReopen(t) }

func TestSQLiteAReopenKeepsTheOtherOwnersNextCopy(t *testing.T) {
	storetest.OnSQLite(t, writersSQLiteOpen, "TestAReopenKeepsTheOtherOwnersNextCopy")
	sameIDReopen(t)
}

func sameIDReopen(t *testing.T) {
	owners := []access.Owner{taskmodel.SharedOwner(), taskmodel.UserOwner("alice")}
	cn := sameIDWiki(t, nil)
	rec := &taskmodel.Recurrence{Type: "daily"}
	for i, o := range owners {
		x := &access.Task{ID: sameIDWritten, Title: "Water", Owner: o, CreatedAt: "2026-01-01T00:00:00Z", ClosedAt: "2099-01-01T00:00:00Z", Recurrence: rec}
		next := &access.Task{ID: strings.Replace(sameIDWritten, "e5", []string{"f1", "f2"}[i], 1), Title: "Water", Owner: o, CreatedAt: "2026-01-02T00:00:00Z", Recurrence: rec,
			SpawnedFrom: sameIDWritten, History: []taskmodel.HistoryEntry{{At: "2026-01-02T00:00:00", Event: "repeat"}}}
		storeTasksByHand(t, cn, strings.Replace(cn.TaskFiles.OpenPath(o), "tasks.json", "closed.json", 1), x)
		storeTasksByHand(t, cn, cn.TaskFiles.OpenPath(o), next)
	}
	if err := sameIDUpdate(cn, "completed", false); err != nil {
		t.Fatal(err)
	}
	for i, want := range []string{sameIDWritten, strings.Replace(sameIDWritten, "e5", "f2", 1)} {
		open, _, err := cn.TaskFiles.OwnerTasksStrict(owners[i])
		if err != nil || len(open) != 1 || open[0].ID != want {
			t.Errorf("%s's open tasks: %+v %v, want %s alone", owners[i], open, err, want)
		}
	}
}

// A closed repeating task that went to another space takes its untouched next
// copy away when it is reopened there, or on its way there; not where
// another owner has a task of its id, also one in an archive, nor where she only reads.
func TestAReopenTakesTheNextCopyLeftInAnotherSpace(t *testing.T) { sameIDReopenMoved(t) }

func TestSQLiteAReopenTakesTheNextCopyLeftInAnotherSpace(t *testing.T) {
	storetest.OnSQLite(t, writersSQLiteOpen, "TestAReopenTakesTheNextCopyLeftInAnotherSpace")
	sameIDReopenMoved(t)
}

func sameIDReopenMoved(t *testing.T) {
	main, garden := taskmodel.SharedOwner(), taskmodel.SpaceOwner("garden")
	rec := &taskmodel.Recurrence{Type: "daily"}
	water := func(o access.Owner, list, closed string) *access.Task {
		return &access.Task{ID: sameIDWritten, Title: "Water", List: list, Owner: o, DueDate: "2026-01-05", CreatedAt: "2026-01-01T00:00:00Z", ClosedAt: closed, Recurrence: rec}
	}
	open := func(cn *Tasks, o access.Owner) (ids []string) {
		tasks, _, err := cn.TaskFiles.OwnerTasksStrict(o)
		if err != nil {
			t.Fatal(err)
		}
		for _, x := range tasks {
			ids = append(ids, x.ID)
		}
		return ids
	}
	write := func(cn *Tasks, data jsonobj.Obj) error {
		_, err := cn.UpdateTask(access.AsUser("alice"), sameIDWritten, data, "")
		if ask := (*shared.AskError)(nil); errors.As(err, &ask) {
			data.Set("confirm", ask.Yes())
			_, err = cn.UpdateTask(access.AsUser("alice"), sameIDWritten, data, "")
		}
		return err
	}
	for name, steps := range map[string][]jsonobj.Obj{
		"moved, then reopened": {{"list": []byte(`"garden/beds"`)}, {"completed": []byte("false")}},
		"reopened on its way":  {{"list": []byte(`"garden/beds"`), "completed": []byte("false")}},
	} {
		t.Run(name, func(t *testing.T) {
			cn := sameIDWiki(t, nil)
			storeTasksByHand(t, cn, cn.TaskFiles.PathIn(main, "board", "tasks.json"), water(main, "board", ""))
			if err := sameIDUpdate(cn, "completed", true); err != nil || len(open(cn, main)) != 1 {
				t.Fatalf("no next copy on the board: %v", err)
			}
			for _, data := range steps {
				if err := write(cn, data); err != nil {
					t.Fatal(err)
				}
			}
			if got := open(cn, main); len(got) != 0 {
				t.Errorf("the next copy stays on the board: %v", got)
			}
			if got := open(cn, garden); len(got) != 1 || got[0] != sameIDWritten {
				t.Errorf("open in garden: %v", got)
			}
		})
	}
	// The board's own next copy, untouched, went to the yard; garden's closed
	// task of the id is the one a write by it takes.
	t.Run("another's copy in a third space", func(t *testing.T) {
		cn := sameIDWiki(t, nil)
		yard := taskmodel.SpaceOwner("yard")
		storeTasksByHand(t, cn, cn.TaskFiles.PathIn(main, "board", "closed-2020-01.json"), water(main, "board", "2020-01-05T10:00:00"))
		storeTasksByHand(t, cn, cn.TaskFiles.PathIn(garden, "beds", "closed.json"), water(garden, "beds", "2099-01-01T00:00:00Z"))
		next := water(yard, "plots", "")
		next.ID, next.SpawnedFrom, next.History = strings.Replace(sameIDWritten, "e5", "f2", 1), sameIDWritten, []taskmodel.HistoryEntry{{At: "2026-01-02T00:00:00", Event: "repeat"}}
		storeTasksByHand(t, cn, cn.TaskFiles.PathIn(yard, "plots", "tasks.json"), next)
		if err := sameIDUpdate(cn, "completed", false); err != nil {
			t.Fatal(err)
		}
		if got := open(cn, garden); len(got) != 1 || got[0] != sameIDWritten {
			t.Errorf("open in garden: %v", got)
		}
		if got := open(cn, yard); len(got) != 1 || got[0] != next.ID {
			t.Errorf("open in the yard: %v, want the board's next copy", got)
		}
	})
	t.Run("a copy where she only reads", func(t *testing.T) {
		cn := sameIDWiki(t, nil)
		attic := taskmodel.SpaceOwner("attic")
		storeTasksByHand(t, cn, cn.TaskFiles.PathIn(garden, "beds", "closed.json"), water(garden, "beds", "2099-01-01T00:00:00Z"))
		next := water(attic, "", "")
		next.ID, next.SpawnedFrom, next.History = strings.Replace(sameIDWritten, "e5", "f2", 1), sameIDWritten, []taskmodel.HistoryEntry{{At: "2026-01-02T00:00:00", Event: "repeat"}}
		storeTasksByHand(t, cn, cn.TaskFiles.OpenPath(attic), next)
		if err := sameIDUpdate(cn, "completed", false); err != nil {
			t.Fatal(err)
		}
		if got := open(cn, attic); len(got) != 1 {
			t.Errorf("open in the attic: %v", got)
		}
	})
	t.Run("another's archived", func(t *testing.T) {
		cn := sameIDWiki(t, nil)
		storeTasksByHand(t, cn, cn.TaskFiles.PathIn(main, "board", "closed.json"), water(main, "board", "2099-01-01T00:00:00Z"))
		storeTasksByHand(t, cn, cn.TaskFiles.PathIn(garden, "beds", "closed-2020-01.json"), water(garden, "beds", "2020-01-05T10:00:00"))
		next := water(garden, "beds", "")
		next.ID, next.SpawnedFrom, next.History = strings.Replace(sameIDWritten, "e5", "f2", 1), sameIDWritten, []taskmodel.HistoryEntry{{At: "2026-01-02T00:00:00", Event: "repeat"}}
		storeTasksByHand(t, cn, cn.TaskFiles.PathIn(garden, "beds", "tasks.json"), next)
		if err := sameIDUpdate(cn, "completed", false); err != nil {
			t.Fatal(err)
		}
		if got := open(cn, garden); len(got) != 1 || got[0] != next.ID {
			t.Errorf("open in garden: %v, want its own next copy", got)
		}
		if got := open(cn, main); len(got) != 1 || got[0] != sameIDWritten {
			t.Errorf("open on the board: %v", got)
		}
	})
}
