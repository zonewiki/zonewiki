package tasks

import (
	"encoding/json"
	"errors"
	"os"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/place"
	"zonewiki/internal/plaintest"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/tasklogic"
	"zonewiki/internal/taskmodel"
	"zonewiki/internal/tasksyntax"
)

// An import is worked out before anything is written: which of the file's
// tasks it adds and where each goes, which it skips. Into a shared list a
// task goes there with the import's tags; one exported private stays
// private, in the importer's Inbox; one whose id is here already is
// skipped.
func TestAnImportsPlanWritesNothing(t *testing.T) {
	cn := importOpContent(t)
	ph := sharedtest.HoldPages(t, cn)
	mustList(t, ph, cn, "alice", "shop", false)
	milk := newTestTask(t, ph, cn, "alice", "Milk", false, "list", "shop")
	alice := access.AsUser("alice")
	file := json.RawMessage(`{"zone_tasks": 1, "tasks": [
		{"id": "` + milk.ID + `", "title": "Milk"},
		{"title": "Bread", "tags": ["food"]},
		{"title": "Diary", "private": true}]}`)
	snaps, add, err := importAsked(file, "", "", "moved")
	if err != nil || len(snaps) != 3 || !slices.Contains(add, "moved") {
		t.Fatalf("asked: %d tasks, tags %v, %v", len(snaps), add, err)
	}
	shared, own := cn.TaskFiles.OpenPath(taskmodel.SharedOwner()), cn.TaskFiles.OpenPath(taskmodel.UserOwner("alice"))
	before, ownBefore, sha := plaintest.FileText(t, shared), "", headSHA(t, cn, "main", "~/alice/home")
	if _, err := os.Stat(own); err == nil {
		ownBefore = plaintest.FileText(t, own)
	}

	cn.TaskFiles.Lock()
	defer cn.TaskFiles.Unlock()
	if _, err := cn.importTargetOf(alice, "garden"); err == nil || err.Error() != "No list #garden" {
		t.Errorf("into a list that isn't there: %v", err)
	}
	to, err := cn.importTargetOf(alice, "shop")
	if err != nil || to.list == nil || to.list.Name != "shop" || to.inbox {
		t.Fatalf("into shop: %+v, %v", to, err)
	}
	plan, err := cn.planImport(alice, snaps, add, to)
	if err != nil {
		t.Fatal(err)
	}
	if plan.got.Skipped != 1 || len(plan.got.IDs) != 2 || len(plan.generals) != 0 || plan.got.Unassigned != 0 {
		t.Fatalf("plan: %+v", plan)
	}
	byTitle := map[string]*access.Task{}
	for _, task := range plan.active {
		if slices.Contains(plan.got.IDs, task.ID) {
			byTitle[task.Title] = task
		}
	}
	if b := byTitle["Bread"]; b == nil || b.List != "shop" || b.Private() || !slices.Contains(b.Tags, "food") || !slices.Contains(b.Tags, "moved") {
		t.Errorf("bread: %+v", b)
	}
	if d := byTitle["Diary"]; d == nil || d.List != "" || !d.Private() || d.Owner != taskmodel.UserOwner("alice") {
		t.Errorf("the private task: %+v", d)
	}
	// Nothing is written yet.
	ownAfter := ""
	if _, err := os.Stat(own); err == nil {
		ownAfter = plaintest.FileText(t, own)
	}
	if plaintest.FileText(t, shared) != before || ownAfter != ownBefore || headSHA(t, cn, "main", "~/alice/home") != sha {
		t.Error("planning the import wrote something")
	}
}

// An import into the Inbox by one with no private folder is refused: there
// is no shared Inbox for its tasks to go to.
func TestANamelessImportHasNoInbox(t *testing.T) {
	cn := testTasks(t, nil)
	withUsers(t, cn, "alice")
	for _, ref := range []string{"inbox", "none"} {
		if _, err := cn.importTargetOf(access.Asker{}, ref); err == nil || err.Error() != MsgTaskNoInbox.With().String() {
			t.Errorf("a nameless import into %q: %v", ref, err)
		}
	}
	if to, err := cn.importTargetOf(access.AsUser("alice"), "inbox"); err != nil || !to.inbox {
		t.Errorf("alice's import into her Inbox: %+v, %v", to, err)
	}
}

// A restore puts a task back only where its user may put one, asked
// before its id: a viewer is refused the same whether a task of the id is
// there or not, and nothing is written. Where the user may, a task whose
// id is there already is skipped, and nothing is written either.
func TestARestoreAsksWhereBeforeWhichID(t *testing.T) {
	cn := importOpContent(t)
	ph := sharedtest.HoldPages(t, cn)
	mustList(t, ph, cn, "alice", "shop", false)
	milk := newTestTask(t, ph, cn, "alice", "Milk", false, "list", "shop")
	snap := func(id string) []json.RawMessage {
		return []json.RawMessage{json.RawMessage(`{"id": "` + id + `", "title": "Milk", "list": "shop"}`)}
	}
	sha := headSHA(t, cn, "main")
	there, errThere := cn.RestoreTasksOp(ph, access.AsUser("vera"), snap(milk.ID))
	fresh, errFresh := cn.RestoreTasksOp(ph, access.AsUser("vera"), snap(tasklogic.UUID4()))
	if _, ok := refusal.RefusalOf(errThere); !ok || errFresh == nil || errThere.Error() != errFresh.Error() || there != nil || fresh != nil {
		t.Errorf("a viewer's restore: %v / %v", errThere, errFresh)
	}
	restored, err := cn.RestoreTasksOp(ph, access.AsUser("alice"), snap(milk.ID))
	if err != nil || len(restored) != 0 {
		t.Errorf("a restore of a task that is there: %v, %v", restored, err)
	}
	if headSHA(t, cn, "main") != sha {
		t.Error("a restore that put nothing back committed")
	}
}

// An import is refused to one who may write no tasks before its file is
// looked at, and a file that isn't an export is refused as such; neither
// writes anything.
func TestAnImportAsksWhoBeforeWhat(t *testing.T) {
	cn := importOpContent(t)
	sha := headSHA(t, cn, "main", "~/alice/home", "~/vera/home")
	notAFile := json.RawMessage(`"no tasks"`)
	vera := access.AsUser("vera")
	want := cn.MayWriteTasks(vera)
	ph := sharedtest.HoldPages(t, cn)
	_, err := cn.ImportTasksOp(ph, vera, notAFile, "", "", "", "")
	if rf, ok := refusal.RefusalOf(err); !ok || rf.Kind != refusal.RefusedReadOnly || want == nil || err.Error() != want.Error() {
		t.Errorf("a viewer's import: %v, want %v", err, want)
	}
	if _, err := cn.ImportTasksOp(ph, access.AsUser("alice"), notAFile, "", "", "", ""); err == nil || err.Error() != msgTaskNotExport.With().String() {
		t.Errorf("an import of no export: %v", err)
	}
	if headSHA(t, cn, "main", "~/alice/home", "~/vera/home") != sha {
		t.Error("a refused import committed")
	}
}

// A restore or an import is refused while a task file of any owner can't
// be read (here bob's, not JSON), never taken as no task there: whether an
// id is free can't be told. Nothing is written.
func TestARestoreOrImportRefusesAnUnreadTaskFile(t *testing.T) {
	cn := importOpContent(t)
	ph := sharedtest.HoldPages(t, cn)
	newTestTask(t, ph, cn, "bob", "His own", true) // bob's store made by its first write
	storeByHandAt(t, cn, cn.TaskFiles.OpenPath(taskmodel.UserOwner("bob")), "not JSON")
	sha := headSHA(t, cn, "~/alice/home")
	alice := access.AsUser("alice")
	task := `{"id": "` + tasklogic.UUID4() + `", "title": "Sow the beans"}`
	if restored, err := cn.RestoreTasksOp(ph, alice, []json.RawMessage{json.RawMessage(task)}); !errors.Is(err, taskfiles.ErrCorrupt) || restored != nil {
		t.Errorf("the restore: %v, %v", restored, err)
	}
	if got, err := cn.ImportTasksOp(ph, alice, json.RawMessage(`[`+task+`]`), "", "", "", ""); !errors.Is(err, taskfiles.ErrCorrupt) || got.IDs != nil {
		t.Errorf("the import: %v, %v", got.IDs, err)
	}
	if headSHA(t, cn, "~/alice/home") != sha {
		t.Error("a refused restore or import committed")
	}
}

// A restore puts back each snapshot that is a task, open or closed, with
// its id, in its list, in one commit; what isn't an object or a task is
// left out.
func TestARestorePutsTasksBackInOneCommit(t *testing.T) {
	cn := importOpContent(t)
	ph := sharedtest.HoldPages(t, cn)
	mustList(t, ph, cn, "alice", "shop", false)
	bread, eggs := tasklogic.UUID4(), tasklogic.UUID4()
	sha := headSHA(t, cn, "main")
	restored, err := cn.RestoreTasksOp(ph, access.AsUser("alice"), []json.RawMessage{
		json.RawMessage(`5`), json.RawMessage(`{"title": " "}`),
		json.RawMessage(`{"id": "` + bread + `", "title": "Bread", "list": "shop"}`),
		json.RawMessage(`{"id": "` + eggs + `", "title": "Eggs", "list": "shop", "closed_at": "2026-01-02T10:00:00"}`),
	})
	if err != nil || len(restored) != 2 || restored[0].ID != bread || restored[1].ID != eggs || restored[1].IsOpen() {
		t.Fatalf("restored %+v, %v", restored, err)
	}
	if b := openByID(cn, "alice")[bread]; b == nil || b.List != "shop" {
		t.Errorf("bread back: %+v", b)
	}
	// The closed one is closed again, at the time it was.
	closed := cn.TaskFiles.ClosedInYear(access.AsUser("alice"), "2026")
	if openByID(cn, "alice")[eggs] != nil || len(closed) != 1 || closed[0].ID != eggs || closed[0].ClosedAt != "2026-01-02T10:00:00" {
		t.Errorf("eggs back: %+v", closed)
	}
	if got := storetest.GitIn(t, cn.Store, "main", "rev-list", "--count", sha+"..HEAD").Stdout; strings.TrimSpace(got) != "1" {
		t.Errorf("commits: %q", got)
	}
}

// An import adds the file's tasks to the list it names, with the import's
// tags, in one commit, and notes them as the importer's to delete again;
// the same file a second time adds nothing.
func TestAnImportAddsItsTasksOnce(t *testing.T) {
	cn := importOpContent(t)
	ph := sharedtest.HoldPages(t, cn)
	mustList(t, ph, cn, "alice", "shop", false)
	alice := access.AsUser("alice")
	file := json.RawMessage(`[{"id": "` + tasklogic.UUID4() + `", "title": "Bread"}, {"title": "Jam", "assignee": "nobody-here"}]`)
	sha := headSHA(t, cn, "main")
	got, err := cn.ImportTasksOp(ph, alice, file, "shop", "", "food", "")
	if err != nil || len(got.IDs) != 2 || got.Skipped != 0 || got.Unassigned != 1 {
		t.Fatalf("import: %+v, %v", got, err)
	}
	if b := openByID(cn, "alice")[got.IDs[0]]; b == nil || b.List != "shop" || !slices.Contains(b.Tags, "food") {
		t.Errorf("bread: %+v", b)
	}
	cn.Brought.Lock()
	by := cn.Brought.By[broughtTask{got.IDs[1], taskmodel.SharedOwner()}]
	cn.Brought.Unlock()
	if by != "alice" {
		t.Errorf("jam brought by %q", by)
	}
	if got := storetest.GitIn(t, cn.Store, "main", "rev-list", "--count", sha+"..HEAD").Stdout; strings.TrimSpace(got) != "1" {
		t.Errorf("commits: %q", got)
	}
	again, err := cn.ImportTasksOp(ph, alice, file, "shop", "", "food", "")
	if err != nil || len(again.IDs) != 1 || again.Skipped != 1 {
		t.Errorf("again: %+v, %v", again, err)
	}
}

// What an import lets its importer delete is the task it added, not another
// owner's of the same id that comes later (a file copied by hand, a pull).
func TestAnImportGivesNoRightOverAnotherOwnersTask(t *testing.T) {
	cn := importOpContent(t)
	ph := sharedtest.HoldPages(t, cn)
	mustList(t, ph, cn, "alice", "shop", false)
	alice, id := access.AsUser("alice"), tasklogic.UUID4()
	if got, err := cn.ImportTasksOp(ph, alice, json.RawMessage(`[{"id": "`+id+`", "title": "Bread", "created_by": "bob"}]`), "shop", "", "", ""); err != nil || len(got.IDs) != 1 {
		t.Fatalf("import: %+v, %v", got, err)
	}
	mine := openByID(cn, "alice")[id]
	if mine == nil || !cn.MayDeleteTask(alice, mine) {
		t.Errorf("alice may not delete what she imported: %+v", mine)
	}
	other := &access.Task{ID: id, Title: "Another", Owner: taskmodel.SpaceOwner("dev"), CreatedBy: "bob"}
	if cn.MayDeleteTask(alice, other) {
		t.Error("alice may delete bob's task of that id in dev")
	}
}

// A task whose id's files are in another space's folder is left out, and
// counted apart from one that is here: it isn't.
func TestAnImportCountsATaskWithFilesElsewhereApart(t *testing.T) {
	cn := importOpContent(t)
	ph := sharedtest.HoldPages(t, cn)
	mustList(t, ph, cn, "alice", "shop", false)
	milk := newTestTask(t, ph, cn, "alice", "Milk", false, "list", "shop")
	left := tasklogic.UUID4()
	storeByHand(t, cn, layouttest.Uploads(layouttest.TaskFiles(place.OwnerFolder(taskmodel.SpaceOwner("dev")), left), "x.png"), plaintest.TextPtr("x"))
	file := json.RawMessage(`[{"id": "` + milk.ID + `", "title": "Milk"}, {"id": "` + left + `", "title": "Bread"}, {"title": "Jam"}]`)
	got, err := cn.ImportTasksOp(ph, access.AsUser("alice"), file, "shop", "", "", "")
	if err != nil || len(got.IDs) != 1 || got.Skipped != 1 || got.Elsewhere != 1 {
		t.Errorf("import: %+v, %v; want one added, one here, one with files elsewhere", got, err)
	}
}

// An import into no list puts a task where its own place says, and only
// where the importer may put one: frank, in no space, is refused a task
// of the space garden, and nothing is written.
func TestAnImportAsksWhereEachTaskGoes(t *testing.T) {
	cn := newGeneralContent(t)
	sha := headSHA(t, cn, "garden")
	file := json.RawMessage(`[{"title": "Weed", "space": "garden"}]`)
	frank := access.AsUser("frank")
	want := cn.MayPutAt(frank, taskmodel.SpaceOwner("garden"))
	ph := sharedtest.HoldPages(t, cn)
	got, err := cn.ImportTasksOp(ph, frank, file, "", "", "", "")
	if _, ok := refusal.RefusalOf(err); !ok || want == nil || err.Error() != want.Error() || got.IDs != nil {
		t.Errorf("frank's import into garden: %v, %v (want %v)", got.IDs, err, want)
	}
	if headSHA(t, cn, "garden") != sha {
		t.Error("a refused import committed")
	}
	// bob, who writes in garden, may.
	if got, err := cn.ImportTasksOp(ph, access.AsUser("bob"), file, "", "", "", ""); err != nil || len(got.IDs) != 1 {
		t.Errorf("bob's import into garden: %v, %v", got.IDs, err)
	}
}

// Every task of an import is asked where it goes, not only the first: a
// file of a task frank may put and one of the space garden is refused as a
// whole, and nothing is written. A garden task whose id is there already is
// refused the same, not skipped: frank learns nothing of garden's ids.
func TestAnImportAsksWhereEveryTaskGoes(t *testing.T) {
	cn := newGeneralContent(t)
	storetest.GitOn(t, cn.Store, "~/frank/home") // a repository to ask
	frank := access.AsUser("frank")
	want := cn.MayPutAt(frank, taskmodel.SpaceOwner("garden"))
	if want == nil {
		t.Fatal("frank may put a task in garden")
	}
	ph := sharedtest.HoldPages(t, cn)
	refused := func(what string, file json.RawMessage) {
		t.Helper()
		sha := headSHA(t, cn, "garden", "~/frank/home")
		got, err := cn.ImportTasksOp(ph, frank, file, "", "", "", "")
		if _, ok := refusal.RefusalOf(err); !ok || err.Error() != want.Error() || got.IDs != nil || got.Skipped != 0 {
			t.Errorf("%s: %v, %d skipped, %v (want %v)", what, got.IDs, got.Skipped, err, want)
		}
		if headSHA(t, cn, "garden", "~/frank/home") != sha {
			t.Errorf("%s: a refused import committed", what)
		}
	}
	refused("his task, then garden's", json.RawMessage(`[{"title": "Mine"}, {"title": "Weed", "space": "garden"}]`))
	weed := json.RawMessage(`[{"id": "` + tasklogic.UUID4() + `", "title": "Weed", "space": "garden"}]`)
	if got, err := cn.ImportTasksOp(ph, access.AsUser("bob"), weed, "", "", "", ""); err != nil || len(got.IDs) != 1 {
		t.Fatalf("bob's import into garden: %v, %v", got.IDs, err)
	}
	refused("garden's task already there", weed)
	// His own task alone he may import: the first refusal was garden's.
	if got, err := cn.ImportTasksOp(ph, frank, json.RawMessage(`[{"title": "Mine"}]`), "", "", "", ""); err != nil || len(got.IDs) != 1 {
		t.Errorf("frank's own task: %v, %v", got.IDs, err)
	}
}

// A private task in an import for one with no private folder (a nameless
// asker) is left out and counted; the batch's shared tasks are imported
// all the same, one with no list into its place's general.
func TestImportLeavesOutPrivateTasksOfOneWithNoPrivateFolder(t *testing.T) {
	t.Parallel()
	cn := testTasks(t, nil)
	ph := sharedtest.HoldPages(t, cn)
	mustList(t, ph, cn, "alice", "shop", false)
	file := json.RawMessage(`[{"title": "Milk", "list": "shop"}, {"title": "Diary", "private": true}, {"title": "Gift", "list": "shop", "private": true}, {"title": "Bread"}]`)
	got, err := cn.ImportTasksOp(ph, access.AsUser(""), file, "", "", "", "")
	if err != nil || len(got.IDs) != 2 || got.Private != 2 || got.Skipped != 0 {
		t.Fatalf("the import: %+v, %v; want Milk and Bread, two private ones left out", got, err)
	}
	open := openByID(cn, "")
	if m := open[got.IDs[0]]; m == nil || m.Title != "Milk" || m.List != "shop" || m.Private() {
		t.Errorf("milk: %+v", m)
	}
	if b := open[got.IDs[1]]; b == nil || b.Title != "Bread" || b.List != tasksyntax.GeneralListName || b.Private() {
		t.Errorf("bread: %+v", b)
	}
	// Into a shared list too: the private ones are left out all the same,
	// though for one with an Inbox they would go there.
	if got, err := cn.ImportTasksOp(ph, access.AsUser(""), file, "shop", "", "", ""); err != nil || len(got.IDs) != 2 || got.Private != 2 {
		t.Errorf("the import into shop: %+v, %v; want two private ones left out", got, err)
	}
}
