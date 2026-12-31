package tasks

import (
	"encoding/json"
	"errors"
	"os"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/place"
	"zonewiki/internal/plaintest"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/tasklogic"
	"zonewiki/internal/taskmodel"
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
	if plan.got.Skipped != 1 || len(plan.got.IDs) != 2 || plan.got.Unassigned != 0 {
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
	accesstest.Users(t, cn.Access, "alice")
	for _, ref := range []string{"inbox", "none"} {
		if _, err := cn.importTargetOf(access.Asker{}, ref); err == nil || err.Error() != MsgTaskNoInbox.With().String() {
			t.Errorf("a nameless import into %q: %v", ref, err)
		}
	}
	if to, err := cn.importTargetOf(access.AsUser("alice"), "inbox"); err != nil || !to.inbox {
		t.Errorf("alice's import into her Inbox: %+v, %v", to, err)
	}
}

// An import asks where a task would go before its id: frank, who reads
// garden, is refused a task of its list in the same words whether garden has one of
// the id or not. Where the importer may put it, one whose id is there is
// skipped, and an import that adds nothing writes nothing.
func TestAnImportAsksWhereBeforeWhichID(t *testing.T) {
	cn := newGeneralContent(t)
	ph := sharedtest.HoldPages(t, cn)
	file := func(id string) json.RawMessage {
		return json.RawMessage(`[{"id": "` + id + `", "title": "Weed", "list": "garden/beds"}]`)
	}
	importInboxReader(t, ph, cn)
	bob, frank := access.AsUser("bob"), access.AsUser("frank")
	weed := tasklogic.UUID4()
	if got, err := cn.ImportTasksOp(ph, bob, file(weed), "", "", "", ""); err != nil || !slices.Equal(got.IDs, []string{weed}) {
		t.Fatalf("bob's task in garden: %+v, %v", got, err)
	}
	sha := headSHA(t, cn, "garden")
	there, errThere := cn.ImportTasksOp(ph, frank, file(weed), "", "", "", "")
	fresh, errFresh := cn.ImportTasksOp(ph, frank, file(tasklogic.UUID4()), "", "", "", "")
	if _, ok := refusal.RefusalOf(errThere); !ok || errFresh == nil || errThere.Error() != errFresh.Error() || there.IDs != nil || fresh.IDs != nil || there.Skipped != 0 {
		t.Errorf("frank's import: %+v, %v / %+v, %v", there, errThere, fresh, errFresh)
	}
	if got, err := cn.ImportTasksOp(ph, bob, file(weed), "", "", "", ""); err != nil || len(got.IDs) != 0 || got.Skipped != 1 {
		t.Errorf("bob's import of a task that is there: %+v, %v", got, err)
	}
	if headSHA(t, cn, "garden") != sha {
		t.Error("an import that added nothing committed")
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

// An import is refused while a task file of any owner can't
// be read (here bob's, not JSON), never taken as no task there: whether an
// id is free can't be told. Nothing is written.
func TestAnImportRefusesAnUnreadTaskFile(t *testing.T) {
	cn := importOpContent(t)
	ph := sharedtest.HoldPages(t, cn)
	newTestTask(t, ph, cn, "bob", "His own", true) // bob's store made by its first write
	accesstest.ByHandAt(t, cn.Access, cn.TaskFiles.OpenPath(taskmodel.UserOwner("bob")), "not JSON")
	sha := headSHA(t, cn, "~/alice/home")
	alice := access.AsUser("alice")
	task := `{"id": "` + tasklogic.UUID4() + `", "title": "Sow the beans"}`
	if got, err := cn.ImportTasksOp(ph, alice, json.RawMessage(`[`+task+`]`), "", "", "", ""); !errors.Is(err, taskfiles.ErrCorrupt) || got.IDs != nil {
		t.Errorf("the import: %v, %v", got.IDs, err)
	}
	if headSHA(t, cn, "~/alice/home") != sha {
		t.Error("a refused import committed")
	}
}

// An import files a closed task as closed, at the time it was.
func TestAnImportKeepsAClosedTasksTime(t *testing.T) {
	cn := importOpContent(t)
	ph := sharedtest.HoldPages(t, cn)
	mustList(t, ph, cn, "alice", "shop", false)
	alice, eggs := access.AsUser("alice"), tasklogic.UUID4()
	file := json.RawMessage(`[{"id": "` + eggs + `", "title": "Eggs", "list": "shop", "closed_at": "2026-01-02T10:00:00"}]`)
	if got, err := cn.ImportTasksOp(ph, alice, file, "", "", "", ""); err != nil || !slices.Equal(got.IDs, []string{eggs}) {
		t.Fatalf("import: %+v, %v", got, err)
	}
	closed, _ := cn.TaskFiles.ClosedInYear(alice, "2026")
	if openByID(cn, "alice")[eggs] != nil || len(closed) != 1 || closed[0].ID != eggs || closed[0].List != "shop" || closed[0].ClosedAt != "2026-01-02T10:00:00" {
		t.Errorf("eggs: %+v", closed)
	}
}

// An import adds the file's tasks to the list it names, with the import's
// tags, in one commit; the same file a second time adds nothing.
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
	if got := storetest.GitIn(t, cn.Store, "main", "rev-list", "--count", sha+"..HEAD").Stdout; strings.TrimSpace(got) != "1" {
		t.Errorf("commits: %q", got)
	}
	again, err := cn.ImportTasksOp(ph, alice, file, "shop", "", "food", "")
	if err != nil || len(again.IDs) != 1 || again.Skipped != 1 {
		t.Errorf("again: %+v, %v", again, err)
	}
}

// A task alice, no admin, imports is hers, also one just deleted here that
// comes back word for word: she made it and may delete it, no other name is
// on it, its comments or its history, also not by an undo that sends the
// deleted one's, and it is in no series. That gives no right over another
// owner's task of its id that comes later (a file copied by hand, a pull).
func TestAnImportIsItsSenders(t *testing.T) {
	cn := importOpContent(t)
	ph := sharedtest.HoldPages(t, cn)
	mustList(t, ph, cn, "alice", "shop", false)
	alice, bob := access.AsUser("alice"), access.AsUser("bob")
	made := newTestTask(t, ph, cn, "bob", "Bread", false, "list", "shop", "assignee", "alice")
	if _, err := cn.AddComment(alice, made.ID, "Rye", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := cn.UpdateTask(bob, made.ID, changeTaskData(`{"assignee": "bob"}`), ""); err != nil {
		t.Fatal(err)
	}
	said, err := cn.AddComment(bob, made.ID, "Two loaves", "")
	if err != nil {
		t.Fatal(err)
	}
	snap := said.Clone()
	snap.SpawnedFrom = tasklogic.UUID4()
	file, err := json.Marshal([]any{cn.APITaskFor(alice, snap).Full()}) // as the API answers it: it keeps its id
	if err != nil {
		t.Fatal(err)
	}
	near := &access.Task{ID: made.ID + "0", History: said.History}
	cn.rememberBy(near)
	if err := cn.DeleteTask(bob, made.ID, ""); err != nil {
		t.Fatal(err)
	}
	if got, err := cn.ImportTasksOp(ph, alice, file, "shop", "", "", ""); err != nil || !slices.Equal(got.IDs, []string{made.ID}) {
		t.Fatalf("import: %+v, %v", got, err)
	}
	mine := openByID(cn, "alice")[made.ID]
	if mine == nil || mine.CreatedBy != "alice" || mine.SpawnedFrom != "" || !cn.MayDeleteTask(alice, mine) || cn.MayDeleteTask(bob, mine) {
		t.Fatalf("not alice's: %+v", mine)
	}
	if now := commentsHeld(t, cn, made.ID); !strings.Contains(now, " alice: Rye|") || !strings.HasSuffix(now, " : Two loaves") {
		t.Errorf("comments: %s", now)
	}
	var events []string
	for _, e := range mine.History {
		events = append(events, e.Event+" "+e.By+":"+e.From+">"+e.To)
	}
	if !slices.Contains(events, "assigned :alice>") || strings.Contains(strings.Join(events, "|"), "bob") {
		t.Errorf("history: %q", events)
	}
	old, err := json.Marshal(said.History)
	if err != nil {
		t.Fatal(err)
	}
	mine, err = cn.UpdateTask(alice, made.ID, changeTaskData(`{"history": `+string(old)+`}`), "")
	if err != nil {
		t.Fatal(err)
	}
	if slices.ContainsFunc(mine.History, func(e HistoryEntry) bool { return e.By == "bob" || e.From == "bob" || e.To == "bob" }) {
		t.Errorf("the deleted task's history, sent as an undo: %+v", mine.History)
	}
	near.History = nil
	if got := cn.knownHistory("alice", near, slices.Clone(said.History)); !slices.Equal(got, said.History) {
		t.Errorf("a task whose id begins the same: %+v, want %+v", got, said.History)
	}
	other := &access.Task{ID: made.ID, Title: "Another", Owner: taskmodel.SpaceOwner("dev"), CreatedBy: "bob"}
	if cn.MayDeleteTask(alice, other) {
		t.Error("alice may delete bob's task of that id in dev")
	}
}

// An import is Kept where its importer may not delete all it added again:
// an admin's, which keeps the file's makers, into a space they write in but
// don't own. The delete by its ids says the same.
func TestAnImportSaysWhetherItsImporterMayDeleteIt(t *testing.T) {
	cn := newGeneralContent(t)
	ph := sharedtest.HoldPages(t, cn)
	accesstest.WriteSpace(t, cn.Access, "garden", "members = alice:owns, bob:writes, dana:writes\n")
	if _, err := cn.CreateListOp(ph, access.AsUser("alice"), "beds", false, false, "garden", ""); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		what, user, makers string
		kept               bool
	}{
		{"an admin's, all others' tasks", "dana", "bob bob", true},
		{"an admin's, one of them another's", "dana", "dana bob", true},
		{"an admin's, all their own", "dana", "dana dana", false},
		{"an owner's", "alice", "bob bob", false},
		{"a writer's, theirs whoever the file names", "bob", "alice alice", false},
	} {
		first, second, _ := strings.Cut(c.makers, " ")
		file := json.RawMessage(`[{"title": "Sow", "created_by": "` + first + `"}, {"title": "Weed", "created_by": "` + second + `"}]`)
		got, err := cn.ImportTasksOp(ph, access.AsUser(c.user), file, "garden/beds", "", "", "")
		if err != nil || len(got.IDs) != 2 || got.Kept != c.kept {
			t.Errorf("%s: %+v, %v; want kept %v", c.what, got, err, c.kept)
			continue
		}
		if err := cn.DeleteTasks(access.AsUser(c.user), got.IDs, "Delete"); errors.Is(err, tasklogic.ErrNotYours) != c.kept || !c.kept && err != nil {
			t.Errorf("%s, deleted again: %v", c.what, err)
		}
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
	accesstest.ByHand(t, cn.Access, layouttest.Uploads(layouttest.TaskFiles(place.OwnerFolder(taskmodel.SpaceOwner("dev")), left), "x.png"), plaintest.TextPtr("x"))
	file := json.RawMessage(`[{"id": "` + milk.ID + `", "title": "Milk"}, {"id": "` + left + `", "title": "Bread"}, {"title": "Jam"}]`)
	got, err := cn.ImportTasksOp(ph, access.AsUser("alice"), file, "shop", "", "", "")
	if err != nil || len(got.IDs) != 1 || got.Skipped != 1 || got.Elsewhere != 1 {
		t.Errorf("import: %+v, %v; want one added, one here, one with files elsewhere", got, err)
	}
}

// An import into no list puts a task where its own list says, and only
// where the importer may put one: frank, who only reads garden, is refused
// a task of its list, and nothing is written.
func TestAnImportAsksWhereEachTaskGoes(t *testing.T) {
	cn := newGeneralContent(t)
	ph := sharedtest.HoldPages(t, cn)
	want := importInboxReader(t, ph, cn)
	sha := headSHA(t, cn, "garden")
	file := json.RawMessage(`[{"title": "Weed", "list": "garden/beds"}]`)
	frank := access.AsUser("frank")
	got, err := cn.ImportTasksOp(ph, frank, file, "", "", "", "")
	if _, ok := refusal.RefusalOf(err); !ok || err.Error() != want.Error() || got.IDs != nil {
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
// file of a task frank may put and one of garden's list, which he only
// reads, is refused as a
// whole, and nothing is written. A garden task whose id is there already is
// refused the same, not skipped: frank learns nothing of garden's ids.
func TestAnImportAsksWhereEveryTaskGoes(t *testing.T) {
	cn := newGeneralContent(t)
	storetest.GitOn(t, cn.Store, "~/frank/home") // a repository to ask
	frank := access.AsUser("frank")
	ph := sharedtest.HoldPages(t, cn)
	want := importInboxReader(t, ph, cn)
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
	refused("his task, then garden's", json.RawMessage(`[{"title": "Mine"}, {"title": "Weed", "list": "garden/beds"}]`))
	weed := json.RawMessage(`[{"id": "` + tasklogic.UUID4() + `", "title": "Weed", "list": "garden/beds"}]`)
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
// all the same.
func TestImportLeavesOutPrivateTasksOfOneWithNoPrivateFolder(t *testing.T) {
	t.Parallel()
	cn := testTasks(t, nil)
	ph := sharedtest.HoldPages(t, cn)
	mustList(t, ph, cn, "alice", "shop", false)
	file := json.RawMessage(`[{"title": "Milk", "list": "shop"}, {"title": "Diary", "private": true}, {"title": "Gift", "list": "shop", "private": true}, {"title": "Bread", "list": "shop"}]`)
	got, err := cn.ImportTasksOp(ph, access.AsUser(""), file, "", "", "", "")
	if err != nil || len(got.IDs) != 2 || got.Private != 2 || got.Skipped != 0 {
		t.Fatalf("the import: %+v, %v; want Milk and Bread, two private ones left out", got, err)
	}
	open := openByID(cn, "")
	if m := open[got.IDs[0]]; m == nil || m.Title != "Milk" || m.List != "shop" || m.Private() {
		t.Errorf("milk: %+v", m)
	}
	if b := open[got.IDs[1]]; b == nil || b.Title != "Bread" || b.List != "shop" || b.Private() {
		t.Errorf("bread: %+v", b)
	}
	// Into a shared list too: the private ones are left out all the same,
	// though for one with an Inbox they would go there.
	if got, err := cn.ImportTasksOp(ph, access.AsUser(""), file, "shop", "", "", ""); err != nil || len(got.IDs) != 2 || got.Private != 2 {
		t.Errorf("the import into shop: %+v, %v; want two private ones left out", got, err)
	}
}
